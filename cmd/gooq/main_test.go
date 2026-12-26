package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/client"
	loginservice "github.com/wzaidev/gooq/client/login"
	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/sign"
	"github.com/wzaidev/gooq/signer"
)

func TestAppInfoProfiles(t *testing.T) {
	for _, name := range []string{"linux", "linux-46494", "linux-54395", "mac", "mac-52194"} {
		if _, err := appInfo(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := appInfo("android"); err == nil {
		t.Fatal("accepted an unknown PC profile")
	}
}

func TestSessionSaveLoadRoundTrip(t *testing.T) {
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = 10001
	session.UID = "uid"
	if err := session.UpdateCredentials([]byte{0, 0xff}, []byte{2, 0x80}, []byte{3, 0x81}, bytes.Repeat([]byte{4}, 16)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "nested", "session.json")
	if err := saveSession(path, session); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("session mode = %o", info.Mode().Perm())
	}
	loaded, err := loadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.UIN != session.UIN || loaded.UID != session.UID || !bytes.Equal(loaded.EncryptedA1, session.EncryptedA1) || !bytes.Equal(loaded.D2Key, session.D2Key) {
		t.Fatalf("loaded session = %#v", loaded)
	}
}

func TestSignProviderSecretSourcesAndFormats(t *testing.T) {
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = 10001
	info := common.AppInfoLinux39038

	t.Run("legacy token from environment", func(t *testing.T) {
		t.Setenv("GOOQ_TEST_SIGN_TOKEN", "private-environment-token")
		provider, err := newSignProvider(options{
			signURL: "https://example.com/sign", signFormat: "legacy", signTokenEnv: "GOOQ_TEST_SIGN_TOKEN",
		}, info, session)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := provider.(*sign.AuthenticatedLegacySignProvider); !ok {
			t.Fatalf("provider = %T, want authenticated legacy", provider)
		}
	})

	t.Run("GOOQ v1 format uses new provider", func(t *testing.T) {
		t.Setenv("GOOQ_TEST_SIGN_TOKEN", "private-environment-token")
		provider, err := newSignProvider(options{
			signURL: "https://example.com", signFormat: "gooq-v1",
			signTokenEnv: "GOOQ_TEST_SIGN_TOKEN",
		}, info, session)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := provider.(*loginservice.DynamicSignProvider); !ok {
			t.Fatalf("provider = %T, want dynamic GOOQ v1", provider)
		}
	})

	t.Run("compat V2 token from file", func(t *testing.T) {
		const unsetEnvironment = "GOOQ_TEST_DEFINITELY_UNSET_SIGN_TOKEN"
		old, present := os.LookupEnv(unsetEnvironment)
		if err := os.Unsetenv(unsetEnvironment); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if present {
				_ = os.Setenv(unsetEnvironment, old)
			} else {
				_ = os.Unsetenv(unsetEnvironment)
			}
		})
		path := filepath.Join(t.TempDir(), "signer.token")
		if err := os.WriteFile(path, []byte("private-file-token\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		provider, err := newSignProvider(options{
			signURL: "https://example.com", signFormat: "compat-v2",
			signTokenEnv: unsetEnvironment, signTokenFile: path,
		}, info, session)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := provider.(*loginservice.DynamicSignProvider); !ok {
			t.Fatalf("provider = %T, want dynamic compat V2", provider)
		}
	})

	t.Run("legacy requires token", func(t *testing.T) {
		t.Setenv("GOOQ_TEST_EMPTY_SIGN_TOKEN", "")
		provider, err := newSignProvider(options{
			signURL: "https://example.com/sign", signFormat: "legacy", signTokenEnv: "GOOQ_TEST_EMPTY_SIGN_TOKEN",
		}, info, session)
		if err == nil || provider != nil {
			t.Fatalf("provider = %T, %v; want missing-token error", provider, err)
		}
	})

	t.Run("conflicting sources are redacted", func(t *testing.T) {
		t.Setenv("GOOQ_TEST_CONFLICT_SIGN_TOKEN", "private-environment-token")
		path := filepath.Join(t.TempDir(), "signer.token")
		if err := os.WriteFile(path, []byte("private-file-token"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := loadSignToken(options{signTokenEnv: "GOOQ_TEST_CONFLICT_SIGN_TOKEN", signTokenFile: path})
		if err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatalf("error = %v, want redacted source conflict", err)
		}
	})

	t.Run("no URL fails before network startup", func(t *testing.T) {
		provider, err := newSignProvider(options{}, info, session)
		if err == nil || provider != nil {
			t.Fatalf("provider = %T, %v; want missing-provider error", provider, err)
		}
	})
}

func TestSignProviderPureEmbedded(t *testing.T) {
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = 10001
	info := common.AppInfoLinux54395

	provider, err := newSignProvider(options{signFormat: "pure"}, info, session)
	if runtime.GOOS != "linux" {
		if provider != nil || !errors.Is(err, signer.ErrUnsupportedPureEnvironment) {
			t.Fatalf("provider = %T, error = %v; want guarded platform rejection", provider, err)
		}
	} else if err != nil {
		if errors.Is(err, signer.ErrUnsupportedPureEnvironment) {
			t.Skipf("host has a known unsupported environment modifier: %v", err)
		}
		t.Fatal(err)
	} else if _, ok := provider.(*sign.PureSignProvider); !ok {
		t.Fatalf("provider = %T, want embedded pure provider", provider)
	}

	provider, err = newSignProvider(options{signFormat: "pure", signURL: "https://example.com"}, info, session)
	if err == nil || provider != nil {
		t.Fatalf("provider = %T, %v; want sign-url rejection with pure format", provider, err)
	}
}

func TestLoadMissingSession(t *testing.T) {
	session, err := loadSession(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(session.GUID) != 16 || len(session.D2Key) != 16 {
		t.Fatalf("empty session is invalid: %#v", session)
	}
}

func TestExpectedAccountRequiresFreshUIN(t *testing.T) {
	fresh, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := expectedAccount(0, fresh); err == nil {
		t.Fatal("fresh UIN-zero session was accepted without -uin")
	}
	fresh.UIN = 10001
	if got, err := expectedAccount(0, fresh); err != nil || got != 10001 {
		t.Fatalf("inherited UIN = %d, %v", got, err)
	}
	if _, err := expectedAccount(20002, fresh); err == nil {
		t.Fatal("mismatched existing account was accepted")
	}
}

func TestFreshDevicePolicyDoesNotRenameExistingSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	fresh, err := loadSession(path, "Custom-Device")
	if err != nil {
		t.Fatal(err)
	}
	if fresh.DeviceName != "Custom-Device" {
		t.Fatalf("fresh device name = %q", fresh.DeviceName)
	}
	fresh.DeviceName = "Legacy-Device"
	if err := saveSession(path, fresh); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSession(path, "Another-Device")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DeviceName != "Legacy-Device" {
		t.Fatalf("existing device was renamed: %q", loaded.DeviceName)
	}
}

func TestMaintenanceErrorReasonIsRedacted(t *testing.T) {
	if got := maintenanceErrorReason(&client.SessionMaintenanceError{Code: "SESSION_RENEWAL_TIMEOUT", Err: errors.New("private-ticket")}); got != "SESSION_RENEWAL_TIMEOUT" {
		t.Fatalf("maintenance reason = %q", got)
	}
	if got := maintenanceErrorReason(errors.New("private-ticket")); got != "SESSION_MAINTENANCE_FAILED" || strings.Contains(got, "private") {
		t.Fatalf("generic maintenance reason = %q", got)
	}
}

func TestAppInfoSidecarRoundTrip(t *testing.T) {
	path := appInfoSidecarPath(filepath.Join(t.TempDir(), "session.json"))
	if err := saveAppInfo(path, common.AppInfoLinux54395); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadBoundAppInfo(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil || *loaded != common.AppInfoLinux54395 {
		t.Fatalf("bound AppInfo = %#v", loaded)
	}
	missing, err := loadBoundAppInfo(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil || missing != nil {
		t.Fatalf("missing binding = %#v, %v", missing, err)
	}
}
