//go:build windows

package livetest

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	windowsPowerShellTimeout = 10 * time.Second
	windowsACLOutputLimit    = 1 << 20
	windowsACLErrorLimit     = 64 << 10

	windowsSessionPathEnv = "ACIDIFY_LIVETEST_SESSION_PATH"
	windowsSystemSID      = "S-1-5-18"
	windowsAdminsSID      = "S-1-5-32-544"
)

// The path is passed through the environment, never interpolated into script
// source or a command line. The fixed script is UTF-16LE encoded for PowerShell,
// so session paths containing PowerShell metacharacters remain literal.
const windowsSessionACLScript = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
try {
    Import-Module Microsoft.PowerShell.Security
    $path = $env:ACIDIFY_LIVETEST_SESSION_PATH
    if ([string]::IsNullOrEmpty($path)) { throw 'missing session path' }
    $item = Get-Item -LiteralPath $path -Force
    $acl = Get-Acl -LiteralPath $path
    $identity = [System.Security.Principal.WindowsIdentity]::GetCurrent()
    $rules = @(
        foreach ($rule in $acl.Access) {
            $sid = ''
            try {
                $sid = $rule.IdentityReference.Translate([System.Security.Principal.SecurityIdentifier]).Value
            } catch {
                # An unresolved allow principal is rejected by the caller. An
                # unresolved deny entry cannot grant access and remains in force.
                $sid = ''
            }
            [PSCustomObject]@{
                SecurityIdentifier = $sid
                FileSystemRights = $rule.FileSystemRights.ToString()
                AccessControlType = $rule.AccessControlType.ToString()
            }
        }
    )
    $result = [PSCustomObject]@{
        CurrentUserSID = $identity.User.Value
        OwnerSID = $acl.GetOwner([System.Security.Principal.SecurityIdentifier]).Value
        IsRegularFile = ($item -is [System.IO.FileInfo] -and -not $item.PSIsContainer)
        IsReparsePoint = (($item.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0)
        Access = $rules
    }
    [Console]::Out.Write(($result | ConvertTo-Json -Depth 4 -Compress))
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}
`

type windowsSessionACL struct {
	CurrentUserSID string                    `json:"currentUserSid"`
	OwnerSID       string                    `json:"ownerSid"`
	IsRegularFile  bool                      `json:"isRegularFile"`
	IsReparsePoint bool                      `json:"isReparsePoint"`
	Access         windowsSessionACLRuleList `json:"access"`
}

type windowsSessionACLRule struct {
	SecurityIdentifier string `json:"securityIdentifier"`
	FileSystemRights   string `json:"fileSystemRights"`
	AccessControlType  string `json:"accessControlType"`
}

// windowsSessionACLRuleList accepts both shapes emitted by ConvertTo-Json:
// a single ACE is an object, while multiple ACEs are an array.
type windowsSessionACLRuleList []windowsSessionACLRule

func (rules *windowsSessionACLRuleList) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return errors.New("empty Windows DACL access value")
	}

	var decoded []windowsSessionACLRule
	switch trimmed[0] {
	case '[':
		if err := decodeWindowsACLJSON(trimmed, &decoded); err != nil {
			return err
		}
		if decoded == nil {
			decoded = make([]windowsSessionACLRule, 0)
		}
	case '{':
		var rule windowsSessionACLRule
		if err := decodeWindowsACLJSON(trimmed, &rule); err != nil {
			return err
		}
		decoded = []windowsSessionACLRule{rule}
	default:
		return errors.New("Windows DACL access must be an object or array")
	}
	*rules = decoded
	return nil
}

func verifySessionFileProtection(path string, info os.FileInfo) error {
	if info == nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return errors.New("livetest: protected session must be a regular non-symlink file")
	}
	acl, err := inspectWindowsSessionACL(path)
	if err != nil {
		return err
	}
	return verifyWindowsSessionACL(acl)
}

func inspectWindowsSessionACL(path string) (windowsSessionACL, error) {
	ctx, cancel := context.WithTimeout(context.Background(), windowsPowerShellTimeout)
	defer cancel()
	output, err := runWindowsPowerShell(ctx, windowsSessionACLScript, map[string]string{
		windowsSessionPathEnv: path,
	})
	if err != nil {
		return windowsSessionACL{}, fmt.Errorf("livetest: cannot inspect protected session NTFS DACL: %w", err)
	}
	acl, err := parseWindowsSessionACL(output)
	if err != nil {
		return windowsSessionACL{}, fmt.Errorf("livetest: decode protected session NTFS DACL: %w", err)
	}
	return acl, nil
}

func parseWindowsSessionACL(data []byte) (windowsSessionACL, error) {
	if len(data) == 0 || len(data) > windowsACLOutputLimit {
		return windowsSessionACL{}, errors.New("Windows DACL JSON size is invalid")
	}
	var acl windowsSessionACL
	if err := decodeWindowsACLJSON(data, &acl); err != nil {
		return windowsSessionACL{}, err
	}
	if acl.Access == nil {
		return windowsSessionACL{}, errors.New("Windows DACL access list is missing")
	}
	return acl, nil
}

func decodeWindowsACLJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("multiple Windows DACL JSON values")
		}
		return err
	}
	return nil
}

func verifyWindowsSessionACL(acl windowsSessionACL) error {
	if !acl.IsRegularFile || acl.IsReparsePoint {
		return errors.New("livetest: protected session must be an existing regular non-reparse-point file")
	}
	if acl.CurrentUserSID == "" || acl.OwnerSID == "" ||
		!strings.EqualFold(acl.OwnerSID, acl.CurrentUserSID) {
		return errors.New("livetest: protected session file must be owned by the current user")
	}
	if acl.Access == nil {
		return errors.New("livetest: protected session DACL access list is missing")
	}
	for _, rule := range acl.Access {
		switch rule.AccessControlType {
		case "Deny":
			// A deny ACE grants nothing. Leave it in effect; the existing Windows
			// open/read checks still reject a session denied to the current user.
			continue
		case "Allow":
			// Checked below.
		default:
			return errors.New("livetest: protected session DACL has an unsupported access control type")
		}
		if !windowsSessionAllowSID(rule.SecurityIdentifier, acl.CurrentUserSID) {
			return fmt.Errorf("livetest: protected session DACL has unexpected allow principal %q", rule.SecurityIdentifier)
		}
		if rule.FileSystemRights != "FullControl" {
			return fmt.Errorf("livetest: protected session DACL allow entry for %q must grant exactly FullControl", rule.SecurityIdentifier)
		}
	}
	return nil
}

func windowsSessionAllowSID(sid, currentUserSID string) bool {
	return strings.EqualFold(sid, currentUserSID) && sid != "" ||
		strings.EqualFold(sid, windowsSystemSID) ||
		strings.EqualFold(sid, windowsAdminsSID)
}

func runWindowsPowerShell(ctx context.Context, script string, environment map[string]string) ([]byte, error) {
	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" || !filepath.IsAbs(systemRoot) {
		return nil, errors.New("SystemRoot is not an absolute path")
	}
	powerShell := filepath.Join(systemRoot, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, powerShell,
		"-NoLogo",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-EncodedCommand", encodeWindowsPowerShellScript(script),
	)
	commandEnvironment := make(map[string]string, len(environment)+1)
	for key, value := range environment {
		commandEnvironment[key] = value
	}
	// Do not inherit PowerShell 7 or user module paths into Windows PowerShell
	// 5.1: mixed module/type-data paths can make Get-Acl fail or load unrelated code.
	commandEnvironment["PSModulePath"] = filepath.Join(systemRoot, "System32", "WindowsPowerShell", "v1.0", "Modules")
	cmd.Env = windowsPowerShellEnvironment(commandEnvironment)
	cmd.WaitDelay = time.Second
	stdout := &windowsLimitedBuffer{limit: windowsACLOutputLimit}
	stderr := &windowsLimitedBuffer{limit: windowsACLErrorLimit}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("Windows PowerShell timed out or was canceled: %w", ctxErr)
		}
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return nil, fmt.Errorf("Windows PowerShell failed: %s", detail)
		}
		return nil, fmt.Errorf("Windows PowerShell failed: %w", err)
	}
	return stdout.Bytes(), nil
}

func encodeWindowsPowerShellScript(script string) string {
	codeUnits := utf16.Encode([]rune(script))
	utf16LE := make([]byte, len(codeUnits)*2)
	for index, codeUnit := range codeUnits {
		binary.LittleEndian.PutUint16(utf16LE[index*2:], codeUnit)
	}
	return base64.StdEncoding.EncodeToString(utf16LE)
}

func windowsPowerShellEnvironment(overrides map[string]string) []string {
	environment := os.Environ()
	for key, value := range overrides {
		prefix := strings.ToUpper(key) + "="
		filtered := environment[:0]
		for _, entry := range environment {
			if !strings.HasPrefix(strings.ToUpper(entry), prefix) {
				filtered = append(filtered, entry)
			}
		}
		environment = append(filtered, key+"="+value)
	}
	return environment
}

type windowsLimitedBuffer struct {
	bytes.Buffer
	limit int
}

func (buffer *windowsLimitedBuffer) Write(data []byte) (int, error) {
	if len(data) > buffer.limit-buffer.Len() {
		return 0, errors.New("Windows PowerShell output exceeds its limit")
	}
	return buffer.Buffer.Write(data)
}
