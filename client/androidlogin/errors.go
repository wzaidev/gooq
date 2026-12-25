package androidlogin

import (
	"errors"
	"fmt"

	"github.com/wzaidev/gooq/protocol/tlv"
)

// WtLoginError and UnstableNetworkError are returned for server-side Android
// wtlogin failures. They alias the protocol errors so errors.As works across
// the service and client layers.
type WtLoginError = tlv.WtLoginError
type UnstableNetworkError = tlv.UnstableNetworkError

var (
	// ErrIncompleteCredentials is returned when NTLogin succeeds without a
	// complete A1/A2/D2/D2Key credential set.
	ErrIncompleteCredentials = errors.New("Incomplete login credentials")
	// ErrTransportUnavailable indicates that a client was not fully initialized
	// with an online/reconnect-capable transport.
	ErrTransportUnavailable = errors.New("androidlogin: transport is not initialized")
	// ErrAuthenticationNotPerformed prevents a broken transport from reporting
	// renewal success without running KeyExchange and committing NTLogin tickets.
	ErrAuthenticationNotPerformed = errors.New("androidlogin: transport completed without performing NTLogin authentication")
)

// SessionRenewalError preserves Acidify's SessionRenewalException fields.
// UnusualSig is non-nil only when the server requires unusual-device
// confirmation. Transport failures retain their original error types.
type SessionRenewalError struct {
	Code       int32
	Tag        string
	Msg        string
	UnusualSig []byte
}

func (e *SessionRenewalError) Error() string {
	return fmt.Sprintf("Session renewal failed with code=%d (%s: %s)", e.Code, e.Tag, e.Msg)
}

// SessionRenewalException is the Acidify-named alias.
type SessionRenewalException = SessionRenewalError
