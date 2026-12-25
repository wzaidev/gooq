package system

import (
	"context"
	"errors"
	"net"
	"runtime"
	"testing"
	"time"
)

type gatedAwaitContext struct {
	context.Context
	selecting chan struct{}
	allowDone chan struct{}
	done      chan struct{}
}

func (c *gatedAwaitContext) Done() <-chan struct{} {
	close(c.selecting)
	<-c.allowDone
	return c.done
}

func (c *gatedAwaitContext) Err() error { return context.Canceled }

func TestAwaitSessionCloseCancelPriorityIsDeterministic(t *testing.T) {
	for i := 0; i < 200; i++ {
		closeErr := errors.New("transport stop wins")
		transport := NewTransport(context.Background(), TransportConfig{}, nil, LifecycleHooks{})
		transport.started = true
		transport.state = TransportConnecting
		ctx := &gatedAwaitContext{
			Context: context.Background(), selecting: make(chan struct{}), allowDone: make(chan struct{}), done: make(chan struct{}),
		}
		result := make(chan error, 1)
		go func() {
			_, err := transport.awaitSession(ctx)
			result <- err
		}()
		<-ctx.selecting
		transport.closeWithCause(closeErr)
		close(ctx.done)
		close(ctx.allowDone)
		select {
		case err := <-result:
			if !errors.Is(err, closeErr) {
				t.Fatalf("iteration %d: Close/cancel returned %v, want transport state error", i, err)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("iteration %d: awaitSession did not return", i)
		}
	}
}

func TestAwaitSessionReadyCancelReturnsCustomSessionError(t *testing.T) {
	for i := 0; i < 200; i++ {
		sessionErr := errors.New("custom session terminal error")
		transport := NewTransport(context.Background(), TransportConfig{}, nil, LifecycleHooks{})
		client, server := net.Pipe()
		session, err := newSession(client, SessionConfig{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		transport.started = true
		transport.state = TransportConnecting
		transport.session = session
		ctx, cancel := context.WithCancel(context.Background())
		result := make(chan error, 1)
		go func() {
			_, err := transport.awaitSession(ctx)
			result <- err
		}()
		runtime.Gosched()
		session.Close(sessionErr)
		transport.mu.Lock()
		transport.setStateLocked(TransportConnected, session, nil) // ready and cancel are both available.
		transport.mu.Unlock()
		cancel()
		select {
		case err := <-result:
			if !errors.Is(err, sessionErr) {
				t.Fatalf("iteration %d: ready/cancel returned %v, want custom session error", i, err)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("iteration %d: custom-session awaitSession did not return", i)
		}
		_ = server.Close()
		<-session.readDone
	}
}
