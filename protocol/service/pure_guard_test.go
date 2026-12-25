package service

import (
	"context"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/wire"
)

type noUnsignedTestError struct{ message string }

func (e *noUnsignedTestError) Error() string            { return e.message }
func (e *noUnsignedTestError) NoUnsignedFallback() bool { return true }

func TestNoUnsignedFallbackErrorCannotBeDowngraded(t *testing.T) {
	expected := &noUnsignedTestError{message: "session context is unsupported"}
	sender := &fakeSender{}
	dispatcher := NewDispatcher(sender, func(context.Context, string, int32, []byte) (wire.Message, error) {
		return nil, expected
	}, WithAllowUnsignedCompatibility())
	svc := NewService("Example.NonCritical", func(any) ([]byte, error) { return nil, nil }, func([]byte) (any, error) { return nil, nil })
	_, err := CallService(context.Background(), dispatcher, svc, nil)
	if err == nil || !errors.Is(err, expected) {
		t.Fatalf("error = %v, want hard session-context rejection", err)
	}
	if sender.calls != 0 {
		t.Fatalf("unsigned request was sent %d times", sender.calls)
	}
}

func TestNoUnsignedFallbackRawSendPacketCannotBeDowngraded(t *testing.T) {
	expected := &noUnsignedTestError{message: "session context is unsupported"}
	sender := &fakeSender{}
	dispatcher := NewDispatcher(sender, func(context.Context, string, int32, []byte) (wire.Message, error) {
		return nil, expected
	}, WithAllowUnsignedCompatibility())
	_, err := dispatcher.SendPacket(context.Background(), "Example.NonCritical", nil)
	if err == nil || !errors.Is(err, expected) {
		t.Fatalf("error = %v, want hard session-context rejection", err)
	}
	if sender.calls != 0 {
		t.Fatalf("unsigned raw request was sent %d times", sender.calls)
	}
}
