package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/signer"
)

func TestRunValidatesConfigurationBeforeNativeInitialization(t *testing.T) {
	if err := run(context.Background(), options{}, &bytes.Buffer{}); err == nil {
		t.Fatal("missing directory was accepted")
	}
	if err := run(context.Background(), options{directory: "module", tokenFile: "token", listen: "0.0.0.0:8080"}, &bytes.Buffer{}); err == nil {
		t.Fatal("non-loopback listener was accepted")
	}
	if err := run(context.Background(), options{directory: "module", tokenFile: "token", listen: signer.DefaultListenAddress, version: "9.9.9-1"}, &bytes.Buffer{}); !errors.Is(err, signer.ErrUnsupportedProfile) {
		t.Fatalf("unknown profile error = %v", err)
	}
}

func TestRunRejectsInvalidTokenBeforeNativeInitialization(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signer.token")
	if err := os.WriteFile(path, []byte("not-a-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := options{directory: "unused", tokenFile: path, listen: signer.DefaultListenAddress}
	if err := run(context.Background(), config, &bytes.Buffer{}); !errors.Is(err, signer.ErrInvalidToken) {
		t.Fatalf("error = %v, want ErrInvalidToken", err)
	}
}

func TestWorkerIsolationValidationAndInternalModeBoundary(t *testing.T) {
	if err := run(context.Background(), options{internalWorker: true}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "cannot start the HTTP service") {
		t.Fatalf("internal worker run error = %v", err)
	}
	for name, invalid := range map[string]options{
		"missing directory": {},
		"listener":          {directory: "module", listen: "127.0.0.1:8080"},
		"client token file": {directory: "module", tokenFile: "client.token"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := runInternalWorker(invalid, bytes.NewReader(nil), &bytes.Buffer{}); err == nil {
				t.Fatal("invalid internal worker configuration accepted")
			}
		})
	}
	// The worker does not require a client token file: with no token field it
	// proceeds to native module verification and fails before any ready frame.
	missingModule := options{directory: t.TempDir(), version: signer.Version54395}
	if err := runInternalWorker(missingModule, bytes.NewReader(nil), &bytes.Buffer{}); err == nil {
		t.Fatal("worker accepted a directory without a verified module")
	}
}

func TestRunRequiresNativeDirectory(t *testing.T) {
	err := run(context.Background(), options{}, &bytes.Buffer{})
	if err == nil || err.Error() != "signer: -directory is required" {
		t.Fatalf("error = %v, want native directory requirement", err)
	}
}
