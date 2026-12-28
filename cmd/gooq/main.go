// gooq is a pure-protocol QQ PC client. It never attaches to or injects into a
// QQ process.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/wzaidev/gooq/client"
	loginservice "github.com/wzaidev/gooq/client/login"
	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/sign"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/protocol/system"
)

const defaultSignTokenEnvironment = "GOOQ_SIGN_TOKEN"

type options struct {
	app           string
	sessionPath   string
	expectedUIN   int64
	deviceName    string
	preload       bool
	once          bool
	exitMode      string
	signURL       string
	signFormat    string
	signTokenEnv  string
	signTokenFile string

	sessionRenewal             bool
	sessionRenewalInterval     time.Duration
	sessionRenewalJitter       time.Duration
	sessionRenewalDrainTimeout time.Duration
	sessionRenewalTimeout      time.Duration
	sessionVerificationTimeout time.Duration
}

func main() {
	var config options
	flag.StringVar(&config.app, "app", "linux", "PC application profile: linux, linux-46494, linux-54395, mac, mac-52194")
	flag.StringVar(&config.sessionPath, "session", "gooq-session.json", "session JSON path")
	flag.Int64Var(&config.expectedUIN, "uin", 0, "expected QQ account UIN (required for a fresh session)")
	flag.StringVar(&config.deviceName, "device-name", "", "fresh-session device name (existing sessions are not renamed)")
	flag.BoolVar(&config.preload, "preload", false, "preload friends, groups and group members after login")
	flag.BoolVar(&config.once, "once", false, "login and exit instead of waiting for a signal (see -exit-mode)")
	flag.StringVar(&config.exitMode, "exit-mode", "disconnect", "normal exit behavior: disconnect (close transport without UnRegister; resumable session) or offline (clean UnRegister)")
	flag.BoolVar(&config.sessionRenewal, "session-renewal", false, "opt in to coordinated credential renewal and unusual-device verification")
	flag.DurationVar(&config.sessionRenewalInterval, "renewal-interval", 0, "renewal interval (default 2h; early-only jitter is subtracted)")
	flag.DurationVar(&config.sessionRenewalJitter, "renewal-jitter", 0, "maximum early-only renewal jitter (default 10m)")
	flag.DurationVar(&config.sessionRenewalDrainTimeout, "renewal-drain-timeout", 0, "active-operation drain timeout (default 30s)")
	flag.DurationVar(&config.sessionRenewalTimeout, "renewal-timeout", 0, "renewal operation timeout (default 90s)")
	flag.DurationVar(&config.sessionVerificationTimeout, "verification-timeout", 0, "unusual-device QR confirmation timeout (default 3m)")
	flag.StringVar(&config.signURL, "sign-url", "", "sign service URL (required by fail-closed signing)")
	flag.StringVar(&config.signFormat, "sign-format", "gooq-v1", "sign service format: gooq-v1, compat-v2, or legacy")
	flag.StringVar(&config.signTokenEnv, "sign-token-env", defaultSignTokenEnvironment, "environment variable containing the sign service bearer token")
	flag.StringVar(&config.signTokenFile, "sign-token-file", "", "file containing the sign service bearer token (instead of the environment)")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, config); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, config options) error {
	exitMode := config.exitMode
	if exitMode == "" {
		exitMode = "disconnect"
	}
	if exitMode != "disconnect" && exitMode != "offline" {
		return errors.New("client: -exit-mode must be disconnect or offline")
	}
	appInfo, err := appInfo(config.app)
	if err != nil {
		return err
	}
	session, err := loadSession(config.sessionPath, config.deviceName)
	if err != nil {
		return err
	}
	expectedUIN, err := expectedAccount(config.expectedUIN, session)
	if err != nil {
		return err
	}
	signer, err := newSignProvider(config, appInfo, session, expectedUIN)
	if err != nil {
		return err
	}
	boundAppInfo, err := loadBoundAppInfo(appInfoSidecarPath(config.sessionPath))
	if err != nil {
		return err
	}
	var saveMu sync.Mutex
	var saveErr error
	recordSave := func() {
		saveMu.Lock()
		defer saveMu.Unlock()
		if err := saveSession(config.sessionPath, session); err != nil && saveErr == nil {
			saveErr = err
		}
	}
	offlineReason := make(chan string, 1)
	maintenance := client.SessionMaintenanceOptions{
		Enabled: config.sessionRenewal, Interval: config.sessionRenewalInterval,
		Jitter: config.sessionRenewalJitter, DrainTimeout: config.sessionRenewalDrainTimeout,
		RenewalTimeout: config.sessionRenewalTimeout, VerificationTimeout: config.sessionVerificationTimeout,
	}
	bot, err := client.NewPC(ctx, appInfo, session, signer, client.PCOptions{
		SessionMaintenance: maintenance, RenewalTimeout: config.sessionRenewalTimeout,
		OnSessionMaintenanceError: func(err error) {
			select {
			case offlineReason <- maintenanceErrorReason(err):
			default:
			}
		},
		OnEvent: func(value event.Event) {
			switch value := value.(type) {
			case event.QRCodeGeneratedEvent:
				fmt.Printf("请使用 QQ 扫描二维码: %s\n", value.URL)
			case event.QRCodeStateQueryEvent:
				fmt.Printf("二维码状态: %v\n", value.State)
			case event.BotOfflineEvent:
				fmt.Printf("离线: %s\n", value.Reason)
				select {
				case offlineReason <- value.Reason:
				default:
				}
			case event.SessionStoreUpdatedEvent:
				recordSave()
			}
		},
	})
	if err != nil {
		return err
	}
	if err := bot.LoginClient.SetExpectedUIN(expectedUIN); err != nil {
		return err
	}
	if err := bot.LoginClient.ConfigureSessionPersistence(boundAppInfo, func(snapshot loginservice.SessionSnapshot) error {
		if snapshot.Session == nil {
			return errors.New("client: cannot persist a nil session snapshot")
		}
		if err := saveAppInfo(appInfoSidecarPath(config.sessionPath), snapshot.AppInfo); err != nil {
			return err
		}
		return saveSession(config.sessionPath, snapshot.Session)
	}); err != nil {
		return err
	}
	if err := bot.Start(); err != nil {
		return err
	}
	loginErr := bot.Login(ctx, client.LoginOptions{PreloadContacts: config.preload, ExpectedUIN: expectedUIN})
	if loginErr != nil {
		closeErr := bot.Close(context.Background())
		return errors.Join(loginErr, closeErr, saveErr)
	}
	recordSave()
	saveMu.Lock()
	err = saveErr
	saveMu.Unlock()
	if err != nil {
		_ = bot.Close(context.Background())
		return err
	}
	if !config.once {
		select {
		case <-ctx.Done():
		case reason := <-offlineReason:
			cleanupErr := bot.Offline(context.Background())
			return errors.Join(fmt.Errorf("%w: %s", system.ErrForcedOffline, reason), cleanupErr)
		}
	}
	if exitMode == "offline" {
		return bot.Offline(context.Background())
	}
	return bot.Disconnect(context.Background())
}

func newSignProvider(config options, info common.AppInfo, session *common.SessionStore, expectedUINs ...int64) (sign.SignProvider, error) {
	if session == nil {
		return nil, errors.New("sign: session is required")
	}
	if len(expectedUINs) > 1 {
		return nil, errors.New("sign: multiple expected UIN values")
	}
	expectedUIN := session.UIN
	if len(expectedUINs) == 1 {
		expectedUIN = expectedUINs[0]
	}
	if err := session.ValidateExpectedUIN(expectedUIN); err != nil {
		return nil, err
	}
	qua, err := client.QUA(info)
	if err != nil {
		return nil, err
	}
	if config.signURL == "" {
		return nil, errors.New("sign: -sign-url is required")
	}
	token, err := loadSignToken(config)
	if err != nil {
		return nil, err
	}
	switch config.signFormat {
	case "", "gooq-v1":
		if token == "" {
			return nil, errors.New("sign: gooq-v1 format requires a bearer token from the environment or a file")
		}
		return loginservice.NewDynamicSignProvider(session, expectedUIN, func(uin int64, guid string) (sign.SignProvider, error) {
			return sign.NewGooqSignerProvider(config.signURL, token, uin, guid, qua)
		})
	case "compat-v2":
		return loginservice.NewDynamicSignProvider(session, expectedUIN, func(uin int64, guid string) (sign.SignProvider, error) {
			return sign.NewLagrangeUrlSignProvider(config.signURL, token, uin, guid, qua)
		})
	case "legacy":
		if token == "" {
			return nil, errors.New("sign: legacy format requires a bearer token from the environment or a file")
		}
		return sign.NewAuthenticatedLegacySignProvider(config.signURL, token, info.CurrentVersion, qua)
	default:
		return nil, errors.New("sign: format must be gooq-v1, compat-v2, or legacy")
	}
}

func expectedAccount(expected int64, session *common.SessionStore) (int64, error) {
	if session == nil {
		return 0, errors.New("client: session is required")
	}
	if expected == 0 {
		expected = session.UIN
	}
	if expected == 0 {
		return 0, errors.New("client: -uin is required for a fresh session")
	}
	if err := session.ValidateExpectedUIN(expected); err != nil {
		return 0, err
	}
	return expected, nil
}

func maintenanceErrorReason(err error) string {
	var maintenanceErr *client.SessionMaintenanceError
	if errors.As(err, &maintenanceErr) && maintenanceErr.Code != "" {
		return maintenanceErr.Code
	}
	return "SESSION_MAINTENANCE_FAILED"
}

func loadSignToken(config options) (string, error) {
	if config.signTokenFile != "" {
		environment := config.signTokenEnv
		if environment == "" {
			environment = defaultSignTokenEnvironment
		}
		if _, configured := os.LookupEnv(environment); configured {
			return "", errors.New("sign: use either the bearer token environment variable or a token file, not both")
		}
		file, err := os.Open(config.signTokenFile)
		if err != nil {
			return "", fmt.Errorf("sign: open token file: %w", err)
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, 4097))
		if err != nil {
			return "", errors.New("sign: read token file failed")
		}
		if len(data) > 4096 {
			return "", errors.New("sign: token file exceeds 4096 bytes")
		}
		return strings.TrimSpace(string(data)), nil
	}
	environment := config.signTokenEnv
	if environment == "" {
		environment = defaultSignTokenEnvironment
	}
	return strings.TrimSpace(os.Getenv(environment)), nil
}

func appInfo(name string) (common.AppInfo, error) {
	switch strings.ToLower(name) {
	case "linux", "linux-39038":
		return common.AppInfoLinux39038, nil
	case "linux-46494":
		return common.AppInfoLinux46494, nil
	case "linux-54395":
		return common.AppInfoLinux54395, nil
	case "mac", "mac-52892":
		return common.AppInfoMac52892, nil
	case "mac-52194":
		return common.AppInfoMac52194, nil
	default:
		return common.AppInfo{}, fmt.Errorf("unknown PC application profile %q", name)
	}
}

func loadSession(path string, deviceNames ...string) (*common.SessionStore, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if len(deviceNames) > 1 {
			return nil, errors.New("client: multiple fresh-session device names")
		}
		return common.EmptySessionStoreWithOptions(common.EmptySessionOptions{DeviceName: firstString(deviceNames)})
	}
	if err != nil {
		return nil, err
	}
	return common.SessionStoreFromJSON(string(data))
}

func firstString(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func saveSession(path string, session *common.SessionStore) error {
	encoded, err := session.ToJSON()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writePrivateFile(path, []byte(encoded))
}

func appInfoSidecarPath(sessionPath string) string { return sessionPath + ".appinfo.json" }

func loadBoundAppInfo(path string) (*common.AppInfo, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	info, err := common.AppInfoFromJSON(string(data))
	if err != nil {
		return nil, err
	}
	return &info, nil
}

func saveAppInfo(path string, info common.AppInfo) error {
	encoded, err := info.ToJSON()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writePrivateFile(path, []byte(encoded))
}

// writePrivateFile preserves the last complete file on write/sync/close/rename
// failure and forces 0600 even when a stale temporary file already exists.
// Directory-entry durability after a host crash remains filesystem-dependent.
func writePrivateFile(path string, data []byte) error {
	temporary := path + ".tmp"
	file, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	removeTemporary := true
	defer func() {
		if removeTemporary {
			_ = os.Remove(temporary)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporary, path); err != nil {
		return err
	}
	removeTemporary = false
	return nil
}
