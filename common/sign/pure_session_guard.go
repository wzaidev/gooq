package sign

// SessionUnsupportedError rejects use of the bare-loader-only pure provider in
// a real or resumed QQ Session. It also prevents unsigned fallback, because
// DeviceToken/O3 state is unavailable and cannot be inferred from A2/D2.
type SessionUnsupportedError struct{ Cause error }

func (e *SessionUnsupportedError) Error() string {
	if e.Cause != nil {
		return "sign: pure bare-loader provider is unsupported for QQ sessions: " + e.Cause.Error()
	}
	return "sign: pure bare-loader provider is unsupported for real or resumed QQ sessions"
}

func (e *SessionUnsupportedError) Unwrap() error { return e.Cause }

// NoUnsignedFallback marks this as a hard context failure, never a policy decision
// to send an unsigned packet.
func (e *SessionUnsupportedError) NoUnsignedFallback() bool { return true }

var ErrPureSessionUnsupported = &SessionUnsupportedError{}
