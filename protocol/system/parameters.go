package system

import "context"

// ParameterProvider returns current client identity and ticket material. It is
// queried for every request and response, so credentials acquired or renewed on
// an existing socket become visible without rebuilding the transport.
// Implementations must synchronize their own mutable ticket storage.
type ParameterProvider interface {
	Parameters(authenticating bool) PacketParameters
}

type ParameterFunc func(authenticating bool) PacketParameters

func (f ParameterFunc) Parameters(authenticating bool) PacketParameters {
	return f(authenticating)
}

type sessionBinding struct {
	session        *Session
	authenticating bool
}

type sessionBindingKey struct{}

func withSessionBinding(ctx context.Context, session *Session, authenticating bool) context.Context {
	return context.WithValue(ctx, sessionBindingKey{}, sessionBinding{session: session, authenticating: authenticating})
}

func getSessionBinding(ctx context.Context) (sessionBinding, bool) {
	binding, ok := ctx.Value(sessionBindingKey{}).(sessionBinding)
	return binding, ok
}

func authenticatingFromContext(ctx context.Context) bool {
	binding, ok := getSessionBinding(ctx)
	return ok && binding.authenticating
}
