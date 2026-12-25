package system

import (
	"errors"
	"fmt"
)

var (
	// ErrForcedOffline identifies a terminal server-initiated offline transition.
	// Unlike a planned Offline, callers must not unregister or reconnect this session.
	ErrForcedOffline = errors.New("sso: forced offline")
	// ErrRequestOutcomeUnknown identifies a request that may have reached the server
	// before a forced offline settled it. Such requests must not be replayed blindly.
	ErrRequestOutcomeUnknown = errors.New("sso: request outcome unknown; do not retry automatically")
)

// ForcedOfflineError preserves the sanitized server-visible reason while
// supporting errors.Is(err, ErrForcedOffline).
type ForcedOfflineError struct {
	Reason string
}

func (e *ForcedOfflineError) Error() string {
	if e == nil || e.Reason == "" {
		return ErrForcedOffline.Error()
	}
	return fmt.Sprintf("%s: %s", ErrForcedOffline, e.Reason)
}

func (e *ForcedOfflineError) Unwrap() error { return ErrForcedOffline }

// ForceOffline terminates the transport without waiting for its connection
// loop. It clears online intent, cancels heartbeat work, closes the socket and
// settles pending requests. Calls which may have been written fail with
// ErrRequestOutcomeUnknown; acknowledged responses remain acknowledged.
// ForceOffline is idempotent and never performs an UnRegister service call.
func (t *Transport) ForceOffline(cause error) {
	if cause == nil {
		cause = ErrForcedOffline
	} else if !errors.Is(cause, ErrForcedOffline) {
		cause = fmt.Errorf("%w: %w", ErrForcedOffline, cause)
	}
	t.closeWithCause(cause)
}

func requestOutcomeUnknown(cause error) error {
	return fmt.Errorf("%w: %w", ErrRequestOutcomeUnknown, cause)
}
