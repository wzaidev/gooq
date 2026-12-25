package signer

import (
	"context"
	"errors"
	"fmt"
	"runtime"
)

// Signature contains the three byte strings produced by the native module.
// Sign must be non-empty; Token and Extra may be empty.
type Signature struct {
	Sign  []byte
	Token []byte
	Extra []byte
}

// Backend is the native signing boundary used by the HTTP server. Tests can
// supply a strict stub without substituting signatures in production builds.
// Callers retain ownership of body and must not modify it until Sign returns;
// implementations are not required to take an invocation-time snapshot.
type Backend interface {
	Sign(command string, sequence int32, body []byte) (Signature, error)
	Version() string
	ModuleSHA256() string
}

// ContextBackend is an optional extension for backends that can cancel work
// while queued. The native backend keeps its existing non-interruptible call
// semantics and therefore does not claim this interface.
type ContextBackend interface {
	SignContext(ctx context.Context, command string, sequence int32, body []byte) (Signature, error)
}

// ReadinessBackend optionally verifies that a backend can enter its signing
// path now. Backends without this interface retain the legacy health contract.
type ReadinessBackend interface {
	CheckReady(ctx context.Context) error
}

var (
	// ErrUnsupported is matched by UnsupportedError when native signing is not
	// available on the current build target.
	ErrUnsupported = errors.New("signer: native backend unsupported")
	// ErrSignatureUnavailable indicates a native signing failure. HTTP responses
	// deliberately do not expose native error details.
	ErrSignatureUnavailable = errors.New("signer: signature unavailable")
)

// UnsupportedError reports that this executable cannot load the pinned Linux
// x86-64 module. OpenNative never substitutes a software or fake signature.
type UnsupportedError struct {
	GOOS   string
	GOARCH string
}

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("%s on %s/%s: requires Linux x86-64 with cgo", ErrUnsupported, e.GOOS, e.GOARCH)
}

func (e *UnsupportedError) Unwrap() error { return ErrUnsupported }

func unsupportedError() error {
	return &UnsupportedError{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH}
}
