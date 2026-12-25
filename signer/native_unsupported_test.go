//go:build !linux || !cgo || !amd64

package signer

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestNativeBridgeExportsRegistrationSymbol(t *testing.T) {
	source, err := os.ReadFile("native_linux.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "-Wl,--export-dynamic") {
		t.Fatal("native bridge must export qq_magic_napi_register to the official module")
	}
}

func TestOpenNativeReturnsTypedUnsupportedError(t *testing.T) {
	backend, err := OpenNative("directory-does-not-need-to-exist", DefaultVersion)
	if backend != nil {
		t.Fatal("unsupported build returned a backend")
	}
	var unsupported *UnsupportedError
	if !errors.As(err, &unsupported) || !errors.Is(err, ErrUnsupported) {
		t.Fatalf("error = %T %v, want UnsupportedError", err, err)
	}
}
