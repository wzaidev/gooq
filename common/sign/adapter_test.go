package sign

import (
	"context"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/protocol/service"
)

type signProviderFunc func(context.Context, string, int32, []byte) (*SignResult, error)

func (f signProviderFunc) Sign(ctx context.Context, cmd string, seq int32, src []byte) (*SignResult, error) {
	return f(ctx, cmd, seq, src)
}

func TestDispatcherSigner(t *testing.T) {
	secure := DispatcherSigner(signProviderFunc(func(context.Context, string, int32, []byte) (*SignResult, error) {
		return &SignResult{Sign: []byte{1}, Token: []byte{2}, Extra: []byte{3}}, nil
	}))
	message, err := secure(context.Background(), "cmd", 1, nil)
	if err != nil || message == nil || message["sign"].([]byte)[0] != 1 || message["token"].([]byte)[0] != 2 || message["extra"].([]byte)[0] != 3 {
		t.Fatalf("secure info = %#v, %v", message, err)
	}
	unsigned := DispatcherSigner(signProviderFunc(func(context.Context, string, int32, []byte) (*SignResult, error) {
		return nil, nil
	}))
	if message, err := unsigned(context.Background(), "cmd", 1, nil); err != nil || message != nil {
		t.Fatalf("nil result = %#v, %v", message, err)
	}
	expected := &UrlSignError{Message: "unavailable", Code: 503}
	failing := DispatcherSigner(signProviderFunc(func(context.Context, string, int32, []byte) (*SignResult, error) {
		return nil, expected
	}))
	_, err = failing(context.Background(), "cmd", 1, nil)
	var converted *service.UrlSignException
	if !errors.As(err, &converted) || converted.Code != 503 || converted.Message != "unavailable" {
		t.Fatalf("converted error = %T %v", err, err)
	}
	unknown := errors.New("unknown")
	failing = DispatcherSigner(signProviderFunc(func(context.Context, string, int32, []byte) (*SignResult, error) {
		return nil, unknown
	}))
	if _, err := failing(context.Background(), "cmd", 1, nil); !errors.Is(err, unknown) {
		t.Fatalf("unknown error = %v", err)
	}
}
