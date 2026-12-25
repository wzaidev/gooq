package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wzaidev/gooq/common"
)

func TestSessionSavePrivateFileAndRestartLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := session.UpdateCredentials([]byte{0xa1}, []byte{0xa2}, []byte{0xd2}, bytes.Repeat([]byte{4}, 16)); err != nil {
		t.Fatal(err)
	}
	session.KeySig = []byte{0x51}
	session.ExchangeKey = []byte{0x52}
	cookie := "transient-cookie"
	session.UnusualCookies = &cookie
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

	loaded, err := loadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(loaded.EncryptedA1, session.EncryptedA1) ||
		!bytes.Equal(loaded.A2, session.A2) || !bytes.Equal(loaded.D2, session.D2) ||
		!bytes.Equal(loaded.D2Key, session.D2Key) {
		t.Fatal("restart did not restore persistent credentials")
	}
	if loaded.KeySig != nil || loaded.ExchangeKey != nil || loaded.UnusualCookies != nil {
		t.Fatal("PC restart unexpectedly restored transient key-exchange state")
	}

	if err := os.Mkdir(path+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := session.UpdateCredentials([]byte{9}, []byte{9}, []byte{9}, bytes.Repeat([]byte{9}, 16)); err != nil {
		t.Fatal(err)
	}
	if err := saveSession(path, session); err == nil {
		t.Fatal("save unexpectedly succeeded with a directory at the temporary path")
	}
	loaded, err = loadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(loaded.EncryptedA1, []byte{0xa1}) || !bytes.Equal(loaded.A2, []byte{0xa2}) {
		t.Fatal("failed save damaged the previous recoverable session")
	}
}
