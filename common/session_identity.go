package common

import (
	"encoding/hex"
	"errors"
	"fmt"
)

var (
	// ErrInvalidExpectedUIN reports a negative expected account number. Zero
	// disables the expected-account check for backward compatibility.
	ErrInvalidExpectedUIN = errors.New("common: expected UIN must not be negative")
	// ErrAccountMismatch reports an existing or QR-confirmed account other than
	// the account selected by the caller.
	ErrAccountMismatch = errors.New("common: session account does not match expected UIN")
	// ErrInvalidSignerGUID prevents a malformed device identity from reaching a
	// signing service.
	ErrInvalidSignerGUID = errors.New("common: signing GUID must contain exactly 16 bytes")
)

// AccountMismatchError retains both account numbers so callers can report a
// safe, actionable error without inspecting protocol credentials.
type AccountMismatchError struct {
	Expected int64
	Actual   int64
}

func (e *AccountMismatchError) Error() string {
	return fmt.Sprintf("session UIN %d does not match expected UIN %d", e.Actual, e.Expected)
}

func (e *AccountMismatchError) Unwrap() error { return ErrAccountMismatch }

// SignerIdentity is read immediately before constructing a signing request.
// GUID is lower-case hexadecimal, as required by the Lagrange V2 sign API.
type SignerIdentity struct {
	UIN  int64
	GUID string
}

// ValidateExpectedUIN validates the account on an existing session. A zero UIN
// is allowed only without A1/A2 credentials, where it denotes a fresh session
// awaiting QR confirmation.
func (s *SessionStore) ValidateExpectedUIN(expectedUIN int64) error {
	if expectedUIN < 0 {
		return ErrInvalidExpectedUIN
	}
	if s == nil {
		return errors.New("common: nil session store")
	}
	s.mu.RLock()
	actualUIN := s.UIN
	hasCredentials := len(s.A2) != 0 || len(s.EncryptedA1) != 0
	s.mu.RUnlock()
	if expectedUIN != 0 && (actualUIN != 0 && actualUIN != expectedUIN || actualUIN == 0 && hasCredentials) {
		return &AccountMismatchError{Expected: expectedUIN, Actual: actualUIN}
	}
	return nil
}

// SignerIdentity returns one internally consistent account/GUID snapshot. When
// an expected UIN is configured it is used even while the fresh session still
// contains UIN zero, preventing the initial QR signature from capturing a stale
// zero account. With no expected UIN, zero is retained only for compatibility
// with the initial QR request; confirmation replaces it before PCLogin.
func (s *SessionStore) SignerIdentity(expectedUIN int64) (SignerIdentity, error) {
	if expectedUIN < 0 {
		return SignerIdentity{}, ErrInvalidExpectedUIN
	}
	if s == nil {
		return SignerIdentity{}, errors.New("common: nil session store")
	}
	s.mu.RLock()
	uin := s.UIN
	hasCredentials := len(s.A2) != 0 || len(s.EncryptedA1) != 0
	guid := cloneBytes(s.GUID)
	s.mu.RUnlock()
	if expectedUIN != 0 {
		if uin != 0 && uin != expectedUIN || uin == 0 && hasCredentials {
			return SignerIdentity{}, &AccountMismatchError{Expected: expectedUIN, Actual: uin}
		}
		uin = expectedUIN
	}
	if len(guid) != 16 {
		return SignerIdentity{}, fmt.Errorf("%w: got %d bytes", ErrInvalidSignerGUID, len(guid))
	}
	return SignerIdentity{UIN: uin, GUID: hex.EncodeToString(guid)}, nil
}
