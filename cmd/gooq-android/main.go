// gooq-android is a pure-protocol Android QQ client.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/wzaidev/gooq/client/androidlogin"
	"github.com/wzaidev/gooq/common/android"
	androidsign "github.com/wzaidev/gooq/common/sign/android"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/protocol/system"
)

type options struct {
	app         string
	uin         int64
	password    string
	sessionPath string
	once        bool
	exitMode    string
	signURL     string
}

func main() {
	var config options
	flag.StringVar(&config.app, "app", "phone", "Android profile: phone, pad, harmony")
	flag.Int64Var(&config.uin, "uin", 0, "QQ number for a new session")
	flag.StringVar(&config.password, "password", "", "password for a new session or to override the saved value")
	flag.StringVar(&config.sessionPath, "session", "gooq-android-session.json", "Android session JSON path")
	flag.BoolVar(&config.once, "once", false, "login and exit instead of waiting for a signal (see -exit-mode)")
	flag.StringVar(&config.exitMode, "exit-mode", "disconnect", "normal exit behavior: disconnect (close transport without UnRegister; resumable session) or offline (clean UnRegister)")
	flag.StringVar(&config.signURL, "sign-url", "", "optional Android sign service base URL")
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
	if config.signURL == "" {
		return errors.New("sign: -sign-url is required for the fail-closed live CLI")
	}
	profile, err := appInfo(config.app)
	if err != nil {
		return err
	}
	session, err := loadSession(config.sessionPath, config.uin, config.password)
	if err != nil {
		return err
	}
	if config.password != "" {
		session.Password = config.password
	}
	var signer androidsign.SignProvider
	if config.signURL != "" {
		signer, err = androidsign.NewUrlSignProvider(config.signURL)
		if err != nil {
			return err
		}
	}
	var saveErr error
	offlineReason := make(chan string, 1)
	bot, err := androidlogin.NewAndroidBot(ctx, profile, session, signer, androidlogin.Options{
		OnSessionUpdated: func(snapshot *android.SessionStore) {
			if err := saveSession(config.sessionPath, snapshot); err != nil && saveErr == nil {
				saveErr = err
			}
		},
		OnEvent: func(value event.Event) {
			if offline, ok := value.(event.BotOfflineEvent); ok {
				fmt.Printf("离线: %s\n", offline.Reason)
				select {
				case offlineReason <- offline.Reason:
				default:
				}
			}
		},
	})
	if err != nil {
		return err
	}
	// Preserve fresh device identity even if the first login is cancelled or fails.
	if err := saveSession(config.sessionPath, session); err != nil {
		return err
	}
	if err := bot.Start(); err != nil {
		return err
	}
	reader := bufio.NewReader(os.Stdin)
	loginErr := bot.Login(ctx,
		func(_ context.Context, url string) (string, error) {
			fmt.Printf("请完成验证码后输入 ticket: %s\n", url)
			return readLine(reader, "ticket")
		},
		func(_ context.Context, countryCode, phone, url string) (string, error) {
			fmt.Printf("请查收 %s %s 的短信并输入验证码（直接回车重新获取）: %s\n", countryCode, phone, url)
			return readLine(reader, "SMS code")
		},
	)
	if loginErr != nil {
		closeErr := bot.Close(context.Background())
		return errors.Join(loginErr, closeErr, saveErr)
	}
	if saveErr != nil {
		_ = bot.Close(context.Background())
		return saveErr
	}
	if err := saveSession(config.sessionPath, session); err != nil {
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

func readLine(reader *bufio.Reader, prompt string) (string, error) {
	fmt.Printf("%s: ", prompt)
	line, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func appInfo(name string) (android.AppInfo, error) {
	switch strings.ToLower(name) {
	case "phone":
		return android.AppInfoAndroidPhone, nil
	case "pad":
		return android.AppInfoAndroidPad, nil
	case "harmony":
		return android.AppInfoHarmony, nil
	default:
		return android.AppInfo{}, fmt.Errorf("unknown Android application profile %q", name)
	}
}

func loadSession(path string, uin int64, password string) (*android.SessionStore, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return android.EmptySessionStore(uin, password)
	}
	if err != nil {
		return nil, err
	}
	return android.SessionStoreFromJSON(string(data))
}

func saveSession(path string, session *android.SessionStore) error {
	encoded, err := session.ToJSON()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writePrivateFile(path, []byte(encoded))
}

// writePrivateFile replaces path only after a complete, synced temporary file
// is closed. Chmod also repairs permissions on a pre-existing .tmp file. The
// JSON format is intentionally unchanged and remains secret-bearing plaintext.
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
