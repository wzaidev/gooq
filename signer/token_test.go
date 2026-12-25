package signer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadTokenFile(t *testing.T) {
	token := strings.Repeat("a1", 32)
	path := filepath.Join(t.TempDir(), "signer.token")
	if err := os.WriteFile(path, []byte(" \n"+token+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadTokenFile(path)
	if err != nil || loaded != token {
		t.Fatalf("LoadTokenFile = %q, %v", loaded, err)
	}
}

func TestLoadTokenFileRejectsInvalidTokens(t *testing.T) {
	tests := []string{
		"",
		strings.Repeat("a", 63),
		strings.Repeat("a", 65),
		strings.Repeat("A", 64),
		strings.Repeat("g", 64),
		strings.Repeat("a", 63) + " ",
		strings.Repeat("a", 32) + "\n" + strings.Repeat("b", 32),
		strings.Repeat("a", 4096),
	}
	for _, token := range tests {
		path := filepath.Join(t.TempDir(), "signer.token")
		if err := os.WriteFile(path, []byte(token), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadTokenFile(path); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("token length %d error = %v, want ErrInvalidToken", len(token), err)
		}
	}
}
