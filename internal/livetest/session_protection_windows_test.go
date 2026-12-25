//go:build windows

package livetest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/common"
)

const (
	testWindowsCurrentUserSID = "S-1-5-21-100-200-300-1000"
	testWindowsOtherUserSID   = "S-1-5-21-100-200-300-1001"
)

const (
	windowsTestReadDACLScript = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
try {
    Import-Module Microsoft.PowerShell.Security
    $acl = Get-Acl -LiteralPath $env:ACIDIFY_LIVETEST_SESSION_PATH
    $sections = [System.Security.AccessControl.AccessControlSections]::Owner -bor [System.Security.AccessControl.AccessControlSections]::Access
    [Console]::Out.Write($acl.GetSecurityDescriptorSddlForm($sections))
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}
`
	windowsTestAddEveryoneScript = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
try {
    Import-Module Microsoft.PowerShell.Security
    $acl = Get-Acl -LiteralPath $env:ACIDIFY_LIVETEST_SESSION_PATH
    $sid = [System.Security.Principal.SecurityIdentifier]::new('S-1-1-0')
    $rule = [System.Security.AccessControl.FileSystemAccessRule]::new(
        $sid,
        [System.Security.AccessControl.FileSystemRights]::FullControl,
        [System.Security.AccessControl.AccessControlType]::Allow
    )
    $acl.AddAccessRule($rule)
    Set-Acl -LiteralPath $env:ACIDIFY_LIVETEST_SESSION_PATH -AclObject $acl
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}
`
	windowsTestSetCurrentOwnerScript = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
try {
    Import-Module Microsoft.PowerShell.Security
    $acl = Get-Acl -LiteralPath $env:ACIDIFY_LIVETEST_SESSION_PATH
    $identity = [System.Security.Principal.WindowsIdentity]::GetCurrent()
    $acl.SetOwner($identity.User)
    Set-Acl -LiteralPath $env:ACIDIFY_LIVETEST_SESSION_PATH -AclObject $acl
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}
`
	windowsTestRestoreDACLScript = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
try {
    Import-Module Microsoft.PowerShell.Security
    $original = $env:ACIDIFY_LIVETEST_ORIGINAL_SECURITY
    if ([string]::IsNullOrEmpty($original)) { throw 'missing original security descriptor' }
    $sections = [System.Security.AccessControl.AccessControlSections]::Owner -bor [System.Security.AccessControl.AccessControlSections]::Access
    $acl = Get-Acl -LiteralPath $env:ACIDIFY_LIVETEST_SESSION_PATH
    $acl.SetSecurityDescriptorSddlForm($original, $sections)
    Set-Acl -LiteralPath $env:ACIDIFY_LIVETEST_SESSION_PATH -AclObject $acl
    $restored = (Get-Acl -LiteralPath $env:ACIDIFY_LIVETEST_SESSION_PATH).GetSecurityDescriptorSddlForm($sections)
    # Set-Acl can normalize D: to D:AI (auto-inherited). That control bit
    # grants no rights; compare the owner and complete ACE list exactly.
    $originalComparable = $original -replace 'D:[A-Z]*(?=\()', 'D:'
    $restoredComparable = $restored -replace 'D:[A-Z]*(?=\()', 'D:'
    if ($restoredComparable -cne $originalComparable) { throw "restored owner or ACEs differ: expected $original actual $restored" }
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}
`
)

func TestParseWindowsSessionACLSingletonAndArray(t *testing.T) {
	singleton := `{
		"currentUserSid":"S-1-5-21-100-200-300-1000",
		"ownerSid":"S-1-5-21-100-200-300-1000",
		"isRegularFile":true,
		"isReparsePoint":false,
		"access":{
			"securityIdentifier":"S-1-5-21-100-200-300-1000",
			"fileSystemRights":"FullControl",
			"accessControlType":"Allow"
		}
	}`
	acl, err := parseWindowsSessionACL([]byte(singleton))
	if err != nil {
		t.Fatalf("singleton ACE was rejected: %v", err)
	}
	if len(acl.Access) != 1 || acl.Access[0].SecurityIdentifier != testWindowsCurrentUserSID {
		t.Fatalf("singleton ACE decoded incorrectly: %+v", acl.Access)
	}
	if err := verifyWindowsSessionACL(acl); err != nil {
		t.Fatalf("valid singleton DACL was rejected: %v", err)
	}

	array := `{
		"currentUserSid":"S-1-5-21-100-200-300-1000",
		"ownerSid":"S-1-5-21-100-200-300-1000",
		"isRegularFile":true,
		"isReparsePoint":false,
		"access":[
			{"securityIdentifier":"S-1-5-21-100-200-300-1000","fileSystemRights":"FullControl","accessControlType":"Allow"},
			{"securityIdentifier":"S-1-5-18","fileSystemRights":"FullControl","accessControlType":"Allow"},
			{"securityIdentifier":"S-1-5-32-544","fileSystemRights":"FullControl","accessControlType":"Allow"}
		]
	}`
	acl, err = parseWindowsSessionACL([]byte(array))
	if err != nil {
		t.Fatalf("ACE array was rejected: %v", err)
	}
	if len(acl.Access) != 3 {
		t.Fatalf("ACE array length = %d, want 3", len(acl.Access))
	}
	if err := verifyWindowsSessionACL(acl); err != nil {
		t.Fatalf("valid ACE array was rejected: %v", err)
	}

	empty := strings.Replace(array, `[
			{"securityIdentifier":"S-1-5-21-100-200-300-1000","fileSystemRights":"FullControl","accessControlType":"Allow"},
			{"securityIdentifier":"S-1-5-18","fileSystemRights":"FullControl","accessControlType":"Allow"},
			{"securityIdentifier":"S-1-5-32-544","fileSystemRights":"FullControl","accessControlType":"Allow"}
		]`, `[]`, 1)
	acl, err = parseWindowsSessionACL([]byte(empty))
	if err != nil || acl.Access == nil || len(acl.Access) != 0 {
		t.Fatalf("empty ACE array decoded incorrectly: nil=%t len=%d err=%v", acl.Access == nil, len(acl.Access), err)
	}
}

func TestParseWindowsSessionACLRejectsMalformedShapes(t *testing.T) {
	valid := `{"currentUserSid":"S-1-5-21-100-200-300-1000","ownerSid":"S-1-5-21-100-200-300-1000","isRegularFile":true,"isReparsePoint":false,"access":[]}`
	tests := map[string]string{
		"null access":       strings.Replace(valid, `"access":[]`, `"access":null`, 1),
		"missing access":    strings.Replace(valid, `,"access":[]`, ``, 1),
		"scalar access":     strings.Replace(valid, `"access":[]`, `"access":"FullControl"`, 1),
		"unknown ACE field": strings.Replace(valid, `"access":[]`, `"access":{"securityIdentifier":"S-1-5-18","fileSystemRights":"FullControl","accessControlType":"Allow","extra":true}`, 1),
		"unknown top field": strings.Replace(valid, `"access":[]`, `"access":[],"extra":true`, 1),
		"trailing value":    valid + `{}`,
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := parseWindowsSessionACL([]byte(input)); err == nil {
				t.Fatal("malformed DACL JSON was accepted")
			}
		})
	}
}

func TestWindowsSessionACLDecisionTable(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*windowsSessionACL)
		wantErr bool
	}{
		{name: "current user full control"},
		{name: "SYSTEM and administrators full control", mutate: func(acl *windowsSessionACL) {
			acl.Access = append(acl.Access,
				windowsSessionACLRule{SecurityIdentifier: windowsSystemSID, FileSystemRights: "FullControl", AccessControlType: "Allow"},
				windowsSessionACLRule{SecurityIdentifier: windowsAdminsSID, FileSystemRights: "FullControl", AccessControlType: "Allow"},
			)
		}},
		{name: "deny entries remain restrictive", mutate: func(acl *windowsSessionACL) {
			acl.Access = append(acl.Access, windowsSessionACLRule{
				SecurityIdentifier: "S-1-1-0", FileSystemRights: "FullControl", AccessControlType: "Deny",
			})
		}},
		{name: "not regular", mutate: func(acl *windowsSessionACL) { acl.IsRegularFile = false }, wantErr: true},
		{name: "reparse point", mutate: func(acl *windowsSessionACL) { acl.IsReparsePoint = true }, wantErr: true},
		{name: "owner is another user", mutate: func(acl *windowsSessionACL) { acl.OwnerSID = testWindowsOtherUserSID }, wantErr: true},
		{name: "missing current user", mutate: func(acl *windowsSessionACL) { acl.CurrentUserSID = "" }, wantErr: true},
		{name: "missing owner", mutate: func(acl *windowsSessionACL) { acl.OwnerSID = "" }, wantErr: true},
		{name: "missing access list", mutate: func(acl *windowsSessionACL) { acl.Access = nil }, wantErr: true},
		{name: "unsupported access type", mutate: func(acl *windowsSessionACL) {
			acl.Access[0].AccessControlType = "Audit"
		}, wantErr: true},
		{name: "current user read only", mutate: func(acl *windowsSessionACL) {
			acl.Access[0].FileSystemRights = "ReadAndExecute, Synchronize"
		}, wantErr: true},
		{name: "current user excess rights", mutate: func(acl *windowsSessionACL) {
			acl.Access[0].FileSystemRights = "FullControl, TakeOwnership"
		}, wantErr: true},
		{name: "SYSTEM incomplete rights", mutate: func(acl *windowsSessionACL) {
			acl.Access = append(acl.Access, windowsSessionACLRule{
				SecurityIdentifier: windowsSystemSID, FileSystemRights: "Read", AccessControlType: "Allow",
			})
		}, wantErr: true},
		{name: "administrators incomplete rights", mutate: func(acl *windowsSessionACL) {
			acl.Access = append(acl.Access, windowsSessionACLRule{
				SecurityIdentifier: windowsAdminsSID, FileSystemRights: "Modify, Synchronize", AccessControlType: "Allow",
			})
		}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			acl := validTestWindowsSessionACL()
			if test.mutate != nil {
				test.mutate(&acl)
			}
			err := verifyWindowsSessionACL(acl)
			if (err != nil) != test.wantErr {
				t.Fatalf("verifyWindowsSessionACL() error = %v, wantErr %t", err, test.wantErr)
			}
		})
	}
}

func TestWindowsSessionACLRejectsBroadAllowPrincipals(t *testing.T) {
	principals := map[string]string{
		"Everyone":            "S-1-1-0",
		"Users":               "S-1-5-32-545",
		"Authenticated Users": "S-1-5-11",
		"Public":              "S-1-5-21-100-200-300-1100",
		"Domain Users":        "S-1-5-21-100-200-300-513",
		"extra user":          testWindowsOtherUserSID,
	}
	for name, sid := range principals {
		t.Run(name, func(t *testing.T) {
			acl := validTestWindowsSessionACL()
			acl.Access = append(acl.Access, windowsSessionACLRule{
				SecurityIdentifier: sid, FileSystemRights: "FullControl", AccessControlType: "Allow",
			})
			if err := verifyWindowsSessionACL(acl); err == nil || !strings.Contains(err.Error(), "unexpected allow principal") {
				t.Fatalf("broad allow principal was not rejected precisely: %v", err)
			}
		})
	}
}

func TestWindowsProtectedSessionTempFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session ; $(whoami) & '.json")
	writeWindowsTestSession(t, path)
	restore := prepareWindowsTestFile(t, path)
	loaded, err := LoadProtectedSession(path)
	if err != nil || loaded == nil || loaded.UIN != 10001 {
		t.Fatalf("protected Windows temporary session did not load: loaded=%t err=%v", loaded != nil, err)
	}
	restore()
}

func TestWindowsProtectedSessionRejectsTemporaryEveryoneAllow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	writeWindowsTestSession(t, path)
	restore := prepareWindowsTestFile(t, path)

	runWindowsACLTestScript(t, path, windowsTestAddEveryoneScript, nil)
	broadACL, err := inspectWindowsSessionACL(path)
	if err != nil {
		t.Fatalf("inspect broadened temporary-file DACL: %v", err)
	}
	everyoneFound := false
	for _, rule := range broadACL.Access {
		if rule.SecurityIdentifier == "S-1-1-0" && rule.AccessControlType == "Allow" && rule.FileSystemRights == "FullControl" {
			everyoneFound = true
			break
		}
	}
	if !everyoneFound {
		t.Fatal("temporary ACL mutation did not add Everyone/FullControl")
	}
	loaded, err := LoadProtectedSession(path)
	if err == nil || loaded != nil || !strings.Contains(err.Error(), "unexpected allow principal") {
		t.Fatalf("Everyone/FullControl session was not rejected precisely: loaded=%t err=%v", loaded != nil, err)
	}

	// Restore explicitly on success; Cleanup repeats restoration after any
	// assertion failure, including a failure in the mutation itself.
	restore()
}

// prepareWindowsTestFile establishes the required current-user ownership when
// an elevated test process creates files owned by Administrators. The rest of
// the current profile DACL must already satisfy policy. The returned function
// restores the original owner and DACL; Cleanup is a fallback on every failure.
func prepareWindowsTestFile(t *testing.T, path string) func() {
	t.Helper()
	acl, err := inspectWindowsSessionACL(path)
	if err != nil {
		t.Fatalf("inspect real temporary-file DACL: %v", err)
	}
	setCurrentOwner := false
	if policyErr := verifyWindowsSessionACL(acl); policyErr != nil {
		probe := acl
		probe.OwnerSID = probe.CurrentUserSID
		if err := verifyWindowsSessionACL(probe); err != nil {
			t.Skipf("current temporary-directory profile DACL is not a permitted protected-session DACL: %v", policyErr)
		}
		setCurrentOwner = true
	}

	originalSecurity := strings.TrimSpace(runWindowsACLTestScript(t, path, windowsTestReadDACLScript, nil))
	if originalSecurity == "" {
		t.Fatal("captured an empty original security descriptor")
	}
	// Windows environment values are bounded. Do not begin a mutation unless
	// its complete restoration descriptor can be passed back safely.
	if len(originalSecurity) > 16000 {
		t.Skipf("temporary-file security descriptor is too large for the restoration test (%d bytes)", len(originalSecurity))
	}
	restored := false
	restore := func() {
		runWindowsACLTestScript(t, path, windowsTestRestoreDACLScript, map[string]string{
			"ACIDIFY_LIVETEST_ORIGINAL_SECURITY": originalSecurity,
		})
	}
	t.Cleanup(func() {
		if !restored {
			restore()
		}
	})

	if setCurrentOwner {
		runWindowsACLTestScript(t, path, windowsTestSetCurrentOwnerScript, nil)
		acl, err = inspectWindowsSessionACL(path)
		if err != nil {
			t.Fatalf("inspect current-user-owned temporary-file DACL: %v", err)
		}
		if err := verifyWindowsSessionACL(acl); err != nil {
			t.Fatalf("current-user ownership did not establish a valid test baseline: %v", err)
		}
	}
	return func() {
		restore()
		restored = true
	}
}

func validTestWindowsSessionACL() windowsSessionACL {
	return windowsSessionACL{
		CurrentUserSID: testWindowsCurrentUserSID,
		OwnerSID:       testWindowsCurrentUserSID,
		IsRegularFile:  true,
		Access: windowsSessionACLRuleList{{
			SecurityIdentifier: testWindowsCurrentUserSID,
			FileSystemRights:   "FullControl",
			AccessControlType:  "Allow",
		}},
	}
}

func writeWindowsTestSession(t *testing.T, path string) {
	t.Helper()
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = 10001
	session.UID = "uid-not-secret-for-test"
	session.A2 = []byte{1}
	session.D2 = []byte{2}
	encoded, err := session.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(encoded), 0o600); err != nil {
		t.Fatal(err)
	}
}

func runWindowsACLTestScript(t *testing.T, path, script string, extraEnvironment map[string]string) string {
	t.Helper()
	environment := map[string]string{windowsSessionPathEnv: path}
	for key, value := range extraEnvironment {
		environment[key] = value
	}
	ctx, cancel := context.WithTimeout(context.Background(), windowsPowerShellTimeout)
	defer cancel()
	output, err := runWindowsPowerShell(ctx, script, environment)
	if err != nil {
		t.Fatalf("Windows ACL test script failed: %v", err)
	}
	return string(output)
}
