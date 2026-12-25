//go:build !linux || !cgo || !amd64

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

func TestRunFailsClosedWhenNativeIsUnsupported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signer.token")
	if err := os.WriteFile(path, []byte(strings.Repeat("0123456789abcdef", 4)), 0o600); err != nil {
		t.Fatal(err)
	}
	config := options{directory: "not-inspected-on-unsupported-builds", tokenFile: path, listen: signer.DefaultListenAddress}
	var output bytes.Buffer
	err := run(context.Background(), config, &output)
	var unsupported *signer.UnsupportedError
	if !errors.As(err, &unsupported) || !errors.Is(err, signer.ErrUnsupported) {
		t.Fatalf("error = %T %v, want UnsupportedError", err, err)
	}
	if output.Len() != 0 {
		t.Fatalf("unsupported server announced readiness: %s", output.String())
	}
}
