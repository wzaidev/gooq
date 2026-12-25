package system

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func TestGoOnlineSendOnlineCancellationDoesNotCommitIntent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var postCalls atomic.Int32
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error {
			cancel()
			return nil
		},
		PostOnline: func(context.Context) error {
			postCalls.Add(1)
			return nil
		},
	})
	err := transport.GoOnline(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SendOnline cancellation returned %v, want context.Canceled", err)
	}
	transport.mu.Lock()
	online := transport.onlineRequested
	transport.mu.Unlock()
	if online {
		t.Fatal("SendOnline cancellation committed online intent")
	}
	if postCalls.Load() != 0 {
		t.Fatal("SendOnline cancellation still executed PostOnline")
	}
}

func TestPostOnlineAdmissionAfterIntentCancellation(t *testing.T) {
	transport := NewTransport(context.Background(), TransportConfig{}, nil, LifecycleHooks{})
	client, server := net.Pipe()
	session, err := newSession(client, SessionConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	transport.session = session
	transport.state = TransportConnected
	transport.onlineRequested = true // Model intent committed immediately before cancellation.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var postCalls atomic.Int32
	transport.hooks.PostOnline = func(context.Context) error {
		postCalls.Add(1)
		return nil
	}
	err = transport.callPostOnline(withSessionBinding(ctx, session, false))
	if !errors.Is(err, context.Canceled) || !errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("post-intent cancellation = %v, want canceled + outcome-unknown", err)
	}
	if postCalls.Load() != 0 {
		t.Fatal("PostOnline was admitted after caller cancellation")
	}
	transport.mu.Lock()
	online := transport.onlineRequested
	transport.mu.Unlock()
	if !online {
		t.Fatal("committed intent was falsely rolled back instead of reporting outcome-unknown")
	}
	transport.closeWithCause(ErrTransportClosed)
	_ = server.Close()
	<-session.readDone
}

func TestGoOnlinePostOnlineCancellationReturnsOutcomeUnknown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PostOnline: func(context.Context) error {
			cancel()
			return nil
		},
	})
	err := transport.GoOnline(ctx)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("PostOnline cancellation = %v, want canceled + outcome-unknown", err)
	}
	transport.mu.Lock()
	online := transport.onlineRequested
	transport.mu.Unlock()
	if !online {
		t.Fatal("intent committed before PostOnline cancellation was hidden")
	}
}

func TestGoOnlineSuccessBeforeCancellationIsPreserved(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var postCalls atomic.Int32
	transport, _ := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PostOnline: func(context.Context) error {
			postCalls.Add(1)
			return nil
		},
	})
	if err := transport.GoOnline(ctx); err != nil {
		t.Fatalf("GoOnline before cancellation = %v", err)
	}
	cancel()
	transport.mu.Lock()
	online := transport.onlineRequested
	transport.mu.Unlock()
	if !online || postCalls.Load() != 1 {
		t.Fatalf("successful online was changed by later cancellation: online=%v post=%d", online, postCalls.Load())
	}
}

func TestGoOnlineSendOnlineCancelAndClosePrefersTransportError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error {
			cancel()
			_ = transport.Close(context.Background())
			return nil
		},
	})
	err := transport.GoOnline(ctx)
	if !errors.Is(err, ErrTransportClosed) {
		t.Fatalf("cancel+Close returned %v, want ErrTransportClosed", err)
	}
	transport.mu.Lock()
	online := transport.onlineRequested
	transport.mu.Unlock()
	if online {
		t.Fatal("cancel+Close committed online intent")
	}
}

func TestGoOnlineSendOnlineCancelAndSessionClosePrefersSessionError(t *testing.T) {
	customErr := errors.New("custom session failure")
	ctx, cancel := context.WithCancel(context.Background())
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(ctx context.Context) error {
			cancel()
			binding, _ := getSessionBinding(ctx)
			binding.session.Close(customErr)
			return nil
		},
	})
	err := transport.GoOnline(ctx)
	if !errors.Is(err, customErr) {
		t.Fatalf("cancel+session.Close returned %v, want custom session error", err)
	}
	transport.mu.Lock()
	online := transport.onlineRequested
	transport.mu.Unlock()
	if online {
		t.Fatal("cancel+session.Close committed online intent")
	}
}

func TestGoOnlinePostOnlineContextErrorIncludesOutcomeUnknown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	transport, _ := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PostOnline: func(context.Context) error {
			cancel()
			return ctx.Err()
		},
	})
	err := transport.GoOnline(ctx)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("PostOnline ctx error = %v, want canceled + outcome-unknown", err)
	}
}

func TestGoOnlinePostOnlineContextErrorAndCloseIncludesAllCauses(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PostOnline: func(context.Context) error {
			cancel()
			_ = transport.Close(context.Background())
			return ctx.Err()
		},
	})
	err := transport.GoOnline(ctx)
	if !errors.Is(err, ErrTransportClosed) || !errors.Is(err, context.Canceled) || !errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("PostOnline cancel+Close = %v, want closed + canceled + outcome-unknown", err)
	}
	transport.mu.Lock()
	online := transport.onlineRequested
	transport.mu.Unlock()
	if online {
		t.Fatal("Close did not clear online intent; test cannot prove local intentSubmitted tracking")
	}
}

func TestGoOnlinePostOnlineCustomErrorAndClosePreservesBoth(t *testing.T) {
	hookErr := errors.New("post hook failed")
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PostOnline: func(context.Context) error {
			_ = transport.Close(context.Background())
			return hookErr
		},
	})
	err := transport.GoOnline(context.Background())
	if !errors.Is(err, ErrTransportClosed) || !errors.Is(err, hookErr) {
		t.Fatalf("PostOnline custom error+Close = %v, want closed + hook error", err)
	}
	if errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("uncancelled PostOnline failure unexpectedly returned outcome-unknown: %v", err)
	}
}

func TestGoOnlinePostOnlineNilCancelAndCloseIncludesOutcomeUnknown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PostOnline: func(context.Context) error {
			cancel()
			_ = transport.Close(context.Background())
			return nil
		},
	})
	err := transport.GoOnline(ctx)
	if !errors.Is(err, ErrTransportClosed) || !errors.Is(err, context.Canceled) || !errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("PostOnline nil cancel+Close = %v, want closed + canceled + outcome-unknown", err)
	}
}

func TestGoOnlinePostOnlineNilCancelAndSessionCloseIncludesAll(t *testing.T) {
	customErr := errors.New("post session failure")
	ctx, cancel := context.WithCancel(context.Background())
	transport, _ := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PostOnline: func(ctx context.Context) error {
			cancel()
			binding, _ := getSessionBinding(ctx)
			binding.session.Close(customErr)
			return nil
		},
	})
	err := transport.GoOnline(ctx)
	if !errors.Is(err, customErr) || !errors.Is(err, context.Canceled) || !errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("PostOnline nil cancel+session.Close = %v, want session error + canceled + outcome-unknown", err)
	}
}

type closeAfterFirstErrorCheckContext struct {
	context.Context
	transport *Transport
	calls     atomic.Int32
}

func (c *closeAfterFirstErrorCheckContext) Err() error {
	call := c.calls.Add(1)
	if call == 2 {
		_ = c.transport.Close(context.Background())
		return nil
	}
	if call > 2 {
		return context.Canceled
	}
	return nil
}

func TestGoOnlineDirectTransportContextErrorUsesPostIntentCombination(t *testing.T) {
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PostOnline: func(context.Context) error {
			t.Fatal("PostOnline must not run after direct Transport context closure")
			return nil
		},
	})
	ctx := &closeAfterFirstErrorCheckContext{Context: context.Background(), transport: transport}
	err := transport.GoOnline(ctx)
	if !errors.Is(err, ErrTransportClosed) || !errors.Is(err, context.Canceled) || !errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("post-intent direct Close = %v, want closed + canceled + outcome-unknown", err)
	}
}

func TestGoOnlineSendOnlineCustomErrorAndClosePreservesBoth(t *testing.T) {
	hookErr := errors.New("send hook failed")
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error {
			_ = transport.Close(context.Background())
			return hookErr
		},
	})
	err := transport.GoOnline(context.Background())
	if !errors.Is(err, ErrTransportClosed) || !errors.Is(err, hookErr) {
		t.Fatalf("SendOnline custom error+Close = %v, want closed + hook error", err)
	}
	if errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("pre-intent SendOnline failure returned outcome-unknown: %v", err)
	}
}

func TestGoOnlineSendOnlineCustomErrorAndSessionClosePreservesBoth(t *testing.T) {
	hookErr := errors.New("send hook failed")
	sessionErr := errors.New("original session failure")
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(ctx context.Context) error {
			binding, _ := getSessionBinding(ctx)
			binding.session.Close(sessionErr)
			return hookErr
		},
	})
	err := transport.GoOnline(context.Background())
	if !errors.Is(err, sessionErr) || !errors.Is(err, hookErr) {
		t.Fatalf("SendOnline custom error+session.Close = %v, want session + hook errors", err)
	}
	if errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("pre-intent SendOnline failure returned outcome-unknown: %v", err)
	}
}

func TestGoOnlineSendOnlineContextErrorAndClosePreIntent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error {
			cancel()
			_ = transport.Close(context.Background())
			return ctx.Err()
		},
	})
	err := transport.GoOnline(ctx)
	if !errors.Is(err, ErrTransportClosed) || !errors.Is(err, context.Canceled) {
		t.Fatalf("SendOnline ctx error+Close = %v, want closed + canceled", err)
	}
	if errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("pre-intent SendOnline ctx error returned outcome-unknown: %v", err)
	}
}

func TestGoOnlinePostOnlineCloseCannotReturnSuccess(t *testing.T) {
	closeDone := make(chan error, 1)
	var postCalls atomic.Int32
	var transport *Transport
	transport, _ = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PostOnline: func(context.Context) error {
			postCalls.Add(1)
			closeDone <- transport.Close(context.Background())
			return nil
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := transport.GoOnline(ctx)
	if !errors.Is(err, ErrTransportClosed) {
		t.Fatalf("GoOnline returned %v after PostOnline closed transport, want ErrTransportClosed", err)
	}
	if postCalls.Load() != 1 {
		t.Fatalf("PostOnline calls = %d, want the legally started hook exactly once", postCalls.Load())
	}
	if closeErr := <-closeDone; closeErr != nil {
		t.Fatal(closeErr)
	}
	if err := transport.Close(ctx); err != nil {
		t.Fatalf("second Close did not reap: %v", err)
	}
}

func TestPostOnlineHookRejectedAfterClose(t *testing.T) {
	transport := NewTransport(context.Background(), TransportConfig{}, nil, LifecycleHooks{})
	client, server := net.Pipe()
	session, err := newSession(client, SessionConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	transport.session = session
	transport.state = TransportConnected
	transport.closeWithCause(ErrTransportClosed)
	var postCalls atomic.Int32
	transport.hooks.PostOnline = func(context.Context) error {
		postCalls.Add(1)
		return nil
	}
	err = transport.callPostOnline(withSessionBinding(context.Background(), session, false))
	if !errors.Is(err, ErrTransportClosed) {
		t.Fatalf("PostOnline admission after Close = %v", err)
	}
	if postCalls.Load() != 0 {
		t.Fatal("PostOnline hook started after transport was already closed")
	}
	_ = server.Close()
	<-session.readDone
}

func TestDialReentrantCloseNilConnectionDoesNotRunSession(t *testing.T) {
	var transport *Transport
	closeDone := make(chan error, 1)
	transport = NewTransport(context.Background(), TransportConfig{
		DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			closeDone <- transport.Close(context.Background())
			return nil, nil
		},
	}, nil, LifecycleHooks{})
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("nil connection reached runSession/Close and panicked: %v", recovered)
		}
	}()
	// Run the actual transport loop in this goroutine. Dial closes the transport,
	// so a correct implementation must return without calling runSession(nil).
	transport.run()
	if err := <-closeDone; err != nil {
		t.Fatal(err)
	}
	select {
	case <-transport.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("transport run loop did not finish after Dial-triggered Close")
	}
}
