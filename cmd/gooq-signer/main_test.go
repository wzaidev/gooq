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

func TestRunRejectsInvalidBackendBeforeTokenOrBackendInitialization(t *testing.T) {
	config := options{
		backend:   "automatic",
		tokenFile: filepath.Join(t.TempDir(), "missing.token"),
		listen:    signer.DefaultListenAddress,
	}
	var output bytes.Buffer
	err := run(context.Background(), config, &output)
	if err == nil || !strings.Contains(err.Error(), "invalid -backend") {
		t.Fatalf("error = %v, want invalid backend rejection", err)
	}
	if output.Len() != 0 {
		t.Fatalf("invalid backend announced readiness: %s", output.String())
	}
}

func TestRunPureRequiresFixedVersion(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		config := options{
			backend:   backendPure,
			tokenFile: filepath.Join(t.TempDir(), "missing.token"),
			listen:    signer.DefaultListenAddress,
		}
		err := run(context.Background(), config, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "-version 3.2.35-54395 is required") {
			t.Fatalf("error = %v, want fixed-version requirement", err)
		}
	})

	for _, version := range []string{signer.Version39038, "9.9.9-1"} {
		t.Run(version, func(t *testing.T) {
			config := options{
				backend:   backendPure,
				tokenFile: filepath.Join(t.TempDir(), "missing.token"),
				version:   version,
				listen:    signer.DefaultListenAddress,
			}
			err := run(context.Background(), config, &bytes.Buffer{})
			if !errors.Is(err, signer.ErrUnsupportedProfile) {
				t.Fatalf("error = %v, want ErrUnsupportedProfile", err)
			}
		})
	}
}

func TestRunPureDoesNotRequireDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signer.token")
	if err := os.WriteFile(path, []byte("not-a-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := options{
		backend:   backendPure,
		tokenFile: path,
		version:   signer.Version54395,
		listen:    signer.DefaultListenAddress,
	}
	if err := run(context.Background(), config, &bytes.Buffer{}); !errors.Is(err, signer.ErrInvalidToken) {
		t.Fatalf("error = %v, want ErrInvalidToken after directory-free validation", err)
	}
}

func TestWorkerIsolationValidationAndInternalModeBoundary(t *testing.T) {
	config := options{backend: backendPure, workerIsolate: true, tokenFile: filepath.Join(t.TempDir(), "missing.token"), listen: signer.DefaultListenAddress}
	if err := run(context.Background(), config, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "supports only the native backend") {
		t.Fatalf("pure worker isolation error = %v", err)
	}
	if err := run(context.Background(), options{internalWorker: true}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "cannot start the HTTP service") {
		t.Fatalf("internal worker run error = %v", err)
	}
	for name, invalid := range map[string]options{
		"missing directory": {},
		"pure backend":      {backend: backendPure, directory: "module"},
		"listener":          {directory: "module", listen: "127.0.0.1:8080"},
		"fixture entropy":   {directory: "module", entropyFile: "fixed.bin"},
		"fixture time":      {directory: "module", timeFile: "fixed.time"},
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

func TestRunDefaultsToNativeBackend(t *testing.T) {
	err := run(context.Background(), options{}, &bytes.Buffer{})
	if err == nil || err.Error() != "signer: -directory is required" {
		t.Fatalf("error = %v, want native directory requirement", err)
	}
}

func TestRunEntropyFileRequiresPureBackend(t *testing.T) {
	config := options{directory: "module", tokenFile: filepath.Join(t.TempDir(), "missing.token"), entropyFile: "fixture.bin", listen: signer.DefaultListenAddress}
	if err := run(context.Background(), config, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "-entropy-file requires the pure backend") {
		t.Fatalf("error = %v, want native entropy-file rejection", err)
	}
}

func TestRunTimeFileRequiresPureBackend(t *testing.T) {
	config := options{directory: "module", tokenFile: filepath.Join(t.TempDir(), "missing.token"), timeFile: "time.txt", listen: signer.DefaultListenAddress}
	if err := run(context.Background(), config, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "-time-file requires the pure backend") {
		t.Fatalf("error = %v, want native time-file rejection", err)
	}
}

func TestRunPureTimeFileFailures(t *testing.T) {
	config := options{backend: backendPure, tokenFile: filepath.Join(t.TempDir(), "missing.token"), version: signer.Version54395, timeFile: filepath.Join(t.TempDir(), "missing.time"), listen: signer.DefaultListenAddress}
	err := run(context.Background(), config, &bytes.Buffer{})
	if !pureFixturesCompiled {
		if err == nil || !strings.Contains(err.Error(), "-tags purefixtures") {
			t.Fatalf("error = %v, want production-build fixture rejection", err)
		}
		return
	}
	if err == nil || !os.IsNotExist(err) {
		t.Fatalf("error = %v, want missing time fixture failure", err)
	}
}

func TestRunPureEntropyFileFailures(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "signer.token")
	if err := os.WriteFile(tokenPath, []byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := options{backend: backendPure, tokenFile: tokenPath, version: signer.Version54395, entropyFile: filepath.Join(t.TempDir(), "missing.bin"), listen: signer.DefaultListenAddress}
	err := run(context.Background(), config, &bytes.Buffer{})
	if !pureFixturesCompiled {
		if err == nil || !strings.Contains(err.Error(), "-tags purefixtures") {
			t.Fatalf("error = %v, want production-build fixture rejection", err)
		}
		return
	}
	if err == nil || !os.IsNotExist(err) {
		t.Fatalf("error = %v, want missing entropy fixture failure", err)
	}
}
