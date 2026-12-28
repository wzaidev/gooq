package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wzaidev/gooq/common/android"
)

func TestLiveCLIRequiresSignProvider(t *testing.T) {
	if err := run(context.Background(), options{}); err == nil {
		t.Fatal("live CLI started without a signing provider")
	}
}

func TestExitModeValidation(t *testing.T) {
	if err := run(context.Background(), options{exitMode: "bogus"}); err == nil {
		t.Fatal("invalid exit mode was accepted")
	}
}

func TestAppInfoProfiles(t *testing.T) {
	for _, name := range []string{"phone", "pad", "harmony"} {
		if _, err := appInfo(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := appInfo("linux"); err == nil {
		t.Fatal("accepted a PC profile for Android")
	}
}

func TestSessionSaveLoad(t *testing.T) {
	session, err := android.EmptySessionStore(10001, "secret")
	if err != nil {
		t.Fatal(err)
	}
	session.UID = "uid"
	session.WLoginSigs.A1 = []byte{0, 0xff}
	session.WLoginSigs.A2 = []byte{0xa2}
	session.WLoginSigs.D2 = []byte{0xd2}
	session.WLoginSigs.D2Key = bytes.Repeat([]byte{4}, 16)
	session.State.KeyExchangeSession = &android.KeyExchangeSession{
		SessionTicket: []byte{0x51}, SessionKey: []byte{0x52},
	}
	cookie := "session=restart-cookie"
	session.State.Cookie = &cookie
	path := filepath.Join(t.TempDir(), "android.json")
	if err := saveSession(path, session); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSession(path, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.UIN != 10001 || loaded.UID != "uid" || loaded.Password != "secret" || !bytes.Equal(loaded.WLoginSigs.A1, []byte{0, 0xff}) {
		t.Fatalf("loaded session = %#v", loaded)
	}
	if !bytes.Equal(loaded.WLoginSigs.A2, session.WLoginSigs.A2) ||
		!bytes.Equal(loaded.WLoginSigs.D2, session.WLoginSigs.D2) ||
		!bytes.Equal(loaded.WLoginSigs.D2Key, session.WLoginSigs.D2Key) ||
		loaded.State.KeyExchangeSession == nil ||
		!bytes.Equal(loaded.State.KeyExchangeSession.SessionTicket, []byte{0x51}) ||
		!bytes.Equal(loaded.State.KeyExchangeSession.SessionKey, []byte{0x52}) ||
		loaded.State.Cookie == nil || *loaded.State.Cookie != cookie {
		t.Fatal("restart did not restore the compatible ticket/key/cookie state")
	}
}

func TestSessionSaveUsesPrivateTemporaryFileAndKeepsOldFileOnFailure(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "android.json")
	session, err := android.EmptySessionStore(10001, "first-secret")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".tmp", []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path+".tmp", 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveSession(path, session); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("session mode = %o, want 600", info.Mode().Perm())
		}
	}

	// An unusable temporary path must not truncate the last recoverable session.
	if err := os.Mkdir(path+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	session.Password = "must-not-replace-old-file"
	if err := saveSession(path, session); err == nil {
		t.Fatal("save unexpectedly succeeded with a directory at the temporary path")
	}
	loaded, err := loadSession(path, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Password != "first-secret" {
		t.Fatalf("failed save damaged previous session: password=%q", loaded.Password)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("failed save removed the previous session: %v", err)
	}
}

func TestLoadMissingSession(t *testing.T) {
	session, err := loadSession(filepath.Join(t.TempDir(), "missing.json"), 10001, "secret")
	if err != nil {
		t.Fatal(err)
	}
	if session.UIN != 10001 || session.Password != "secret" || len(session.GUID) != 16 {
		t.Fatalf("empty session = %#v", session)
	}
}
