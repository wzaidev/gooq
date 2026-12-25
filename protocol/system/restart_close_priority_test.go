package system

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type gatedEnqueueContext struct {
	context.Context
	selecting chan struct{}
	allowDone chan struct{}
	done      chan struct{}
	calls     atomic.Int32
}

func (c *gatedEnqueueContext) Done() <-chan struct{} {
	if c.calls.Add(1) == 2 {
		close(c.selecting)
		<-c.allowDone
	}
	return c.done
}

func (c *gatedEnqueueContext) Err() error {
	select {
	case <-c.done:
		return context.Canceled
	default:
		return nil
	}
}

func newGatedEnqueueContext() *gatedEnqueueContext {
	return &gatedEnqueueContext{
		Context: context.Background(), selecting: make(chan struct{}), allowDone: make(chan struct{}), done: make(chan struct{}),
	}
}

func TestReconnectEnqueueCloseBeatsCallerCancellation(t *testing.T) {
	for i := 0; i < 200; i++ {
		transport := NewTransport(context.Background(), TransportConfig{}, nil, LifecycleHooks{})
		ctx := newGatedEnqueueContext()
		result := make(chan error, 1)
		go func() {
			result <- transport.ReconnectAndAuthenticate(ctx, func(context.Context) error { return nil })
		}()
		<-ctx.selecting
		transport.closeWithCause(ErrTransportClosed)
		close(ctx.done)
		close(ctx.allowDone)
		select {
		case err := <-result:
			if !errors.Is(err, ErrTransportClosed) {
				t.Fatalf("iteration %d: enqueue/cancel/Close returned %v, want ErrTransportClosed", i, err)
			}
			if errors.Is(err, ErrRequestOutcomeUnknown) {
				t.Fatalf("iteration %d: unstarted enqueue returned outcome-unknown", i)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("iteration %d: enqueue did not return", i)
		}
	}
}

func TestReconnectEnqueueActiveCallerCancellation(t *testing.T) {
	transport := NewTransport(context.Background(), TransportConfig{}, nil, LifecycleHooks{})
	ctx := newGatedEnqueueContext()
	result := make(chan error, 1)
	go func() {
		result <- transport.ReconnectAndAuthenticate(ctx, func(context.Context) error { return nil })
	}()
	<-ctx.selecting
	close(ctx.done)
	close(ctx.allowDone)
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("active enqueue cancellation = %v, want context.Canceled", err)
	} else if errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("active unstarted enqueue cancellation returned outcome-unknown: %v", err)
	}
}

func TestReconnectPreflightClosedPrecedesCallerCancel(t *testing.T) {
	transport := NewTransport(context.Background(), TransportConfig{}, nil, LifecycleHooks{})
	transport.closeWithCause(ErrTransportClosed)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := transport.ReconnectAndAuthenticate(ctx, func(context.Context) error { return nil }); !errors.Is(err, ErrTransportClosed) {
		t.Fatalf("closed preflight returned %v, want ErrTransportClosed", err)
	}
}

func TestAcquireRestartGateCloseCancelPriority(t *testing.T) {
	for i := 0; i < 200; i++ {
		transport := NewTransport(context.Background(), TransportConfig{}, nil, LifecycleHooks{})
		ctx := &gatedAwaitContext{
			Context: context.Background(), selecting: make(chan struct{}), allowDone: make(chan struct{}), done: make(chan struct{}),
		}
		result := make(chan error, 1)
		go func() { result <- transport.acquireRestartGate(ctx) }()
		<-ctx.selecting
		transport.closeWithCause(ErrTransportClosed)
		close(ctx.done)
		close(ctx.allowDone)
		select {
		case err := <-result:
			if !errors.Is(err, ErrTransportClosed) {
				t.Fatalf("iteration %d: gate/cancel/Close returned %v, want ErrTransportClosed", i, err)
			}
			if errors.Is(err, ErrRequestOutcomeUnknown) {
				t.Fatalf("iteration %d: unstarted request returned outcome-unknown", i)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("iteration %d: acquireRestartGate did not return", i)
		}
	}
}

func TestCloseReapedCompletionBeatsCallerCancellation(t *testing.T) {
	for i := 0; i < 200; i++ {
		transport := NewTransport(context.Background(), TransportConfig{}, nil, LifecycleHooks{})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := transport.Close(ctx); err != nil {
			t.Fatalf("iteration %d: unstarted Close with loopDone and cancel ready returned %v, want nil", i, err)
		}
	}
}

func TestCloseSecondContextIsNotCachedFromBlockedRead(t *testing.T) {
	transport, dialer := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
	_ = dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	firstCtx, cancelFirst := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancelFirst()
	if err := transport.waitForConnectionLoop(firstCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked read wait = %v, want first context deadline", err)
	}
	secondCtx, cancelSecond := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelSecond()
	if err := transport.Close(secondCtx); err != nil {
		t.Fatalf("second Close reused first context error: %v", err)
	}
}
