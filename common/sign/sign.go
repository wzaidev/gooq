// Package sign provides HTTP-backed implementations of Acidify's PC sign API.
package sign

import (
	"context"
	"fmt"
)

// SignProvider signs whitelisted protocol commands. A nil result with a nil
// error means that the provider does not sign the command.
type SignProvider interface {
	Sign(ctx context.Context, cmd string, seq int32, src []byte) (*SignResult, error)
}

// SignResult contains the three values returned by a sign service. Sign must
// not be empty for a non-nil result; Token and Extra may be empty.
type SignResult struct {
	Sign  []byte
	Token []byte
	Extra []byte
}

// UrlSignError reports either an HTTP status code or a sign-service error code.
type UrlSignError struct {
	Message string
	Code    int
}

func (e *UrlSignError) Error() string {
	return fmt.Sprintf("%s (%d)", e.Message, e.Code)
}
