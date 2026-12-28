package system

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func onceClose(channel chan struct{}) func() {
	var once sync.Once
	return func() { once.Do(func() { close(channel) }) }
}

func TestTransportAutomaticRestoreSecondSendOnlineClose(t *testing.T) {
	closeDone := make(chan error, 1)
	var onlineCalls atomic.Int32
	var transport *Transport
	var dialer *pipeDialer
	transport, dialer = startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error {
			if onlineCalls.Add(1) == 2 {
				closeDone <- transport.Close(context.Background())
			}
			return nil
		},
		PostOnline: func(context.Context) error { return nil },
	})
	first := dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := transport.GoOnline(ctx); err != nil {
		t.Fatal(err)
	}
	_ = first.Close()
	_ = dialer.nextServer(t)
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("automatic restore SendOnline -> Close waited for its own loopDone")
	}
	select {
	case <-transport.loopDone:
	case <-time.After(3 * time.Second):
		t.Fatal("transport was initiated but not reaped after SendOnline returned")
	}
	if err := transport.Close(ctx); err != nil {
		t.Fatalf("second Close did not wait for reaping: %v", err)
	}
}

func TestTransportHeartbeatCallbackCloseDoesNotSelfWait(t *testing.T) {
	closeDone := make(chan error, 1)
	var transport *Transport
	var dialer *pipeDialer
	transport, dialer = startTestTransport(t, TransportConfig{Heartbeat: HeartbeatConfig{
		Alive: func(context.Context) error {
			closeDone <- transport.Close(context.Background())
			return nil
		},
	}}, nil, LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PostOnline: func(context.Context) error { return nil },
	})
	server := dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := transport.GoOnline(ctx); err != nil {
		t.Fatal(err)
	}
	_ = server
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("heartbeat Close and run stopHeartbeat formed a wait cycle")
	}
	if err := transport.Close(ctx); err != nil {
		t.Fatalf("second Close after heartbeat callback: %v", err)
	}
}

func TestTransportCloseNilDuringPrepareOnlyInitiates(t *testing.T) {
	transport, dialer := newTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
	prepareStarted := make(chan struct{})
	releasePrepare := make(chan struct{})
	release := onceClose(releasePrepare)
	defer release()
	renewalDone := make(chan error, 1)
	go func() {
		renewalDone <- transport.ReconnectAndAuthenticate(context.Background(), func(context.Context) error {
			close(prepareStarted)
			<-releasePrepare
			return nil
		})
	}()
	_ = dialer.nextServer(t)
	<-prepareStarted
	closeReturned := make(chan error, 1)
	go func() {
		defer func() {
			if recover() != nil {
				closeReturned <- errors.New("Close(nil) panicked")
			}
		}()
		closeReturned <- transport.Close(nil)
	}()
	select {
	case err := <-closeReturned:
		if err != nil {
			t.Fatalf("Close(nil) during prepare: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close(nil) during prepare did not return after initiation")
	}
	select {
	case <-transport.loopDone:
		t.Fatal("Close(nil) incorrectly implied that prepare was already reaped")
	default:
	}
	release()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := transport.Close(ctx); err != nil {
		t.Fatalf("second Close did not reap after prepare returned: %v", err)
	}
	<-renewalDone
}

func TestReconnectSecondWaiterCanCancelRestartGate(t *testing.T) {
	transport, dialer := newTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
	prepareStarted := make(chan struct{})
	releasePrepare := make(chan struct{})
	release := onceClose(releasePrepare)
	defer release()
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- transport.ReconnectAndAuthenticate(context.Background(), func(context.Context) error {
			close(prepareStarted)
			<-releasePrepare
			return nil
		})
	}()
	_ = dialer.nextServer(t)
	<-prepareStarted
	secondCtx, cancelSecond := context.WithCancel(context.Background())
	secondDone := make(chan error, 1)
	var secondPrepare atomic.Int32
	go func() {
		secondDone <- transport.ReconnectAndAuthenticate(secondCtx, func(context.Context) error {
			secondPrepare.Add(1)
			return nil
		})
	}()
	// Give the second call time to enter the restart gate before cancelling;
	// cancelling before ReconnectAndAuthenticate starts would only test its
	// inexpensive preflight check, not gate cancellation.
	time.Sleep(20 * time.Millisecond)
	cancelSecond()
	select {
	case err := <-secondDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("second renewal error = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second renewal remained blocked on restartMu after cancellation")
	}
	if secondPrepare.Load() != 0 {
		t.Fatal("cancelled second renewal unexpectedly prepared")
	}
	release()
	<-firstDone
}

func TestReconnectRunningCancellationIsUnknownAndSecondCanFinish(t *testing.T) {
	transport, dialer := newTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
	prepareStarted := make(chan struct{})
	releasePrepare := make(chan struct{})
	release := onceClose(releasePrepare)
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	firstDone := make(chan error, 1)
	committed := make(chan struct{})
	go func() {
		firstDone <- transport.ReconnectAndAuthenticate(ctx, func(context.Context) error {
			close(prepareStarted)
			<-releasePrepare
			close(committed) // Cancellation cannot erase this subsequent side effect.
			return nil
		})
	}()
	_ = dialer.nextServer(t)
	<-prepareStarted
	cancel()
	select {
	case err := <-firstDone:
		if !errors.Is(err, context.Canceled) || !errors.Is(err, ErrRequestOutcomeUnknown) {
			t.Fatalf("running cancellation = %v, want canceled + outcome-unknown", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("running cancellation waited for request.done instead of returning outcome-unknown")
	}
	release()
	<-committed
	secondCtx, cancelSecond := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelSecond()
	if err := transport.ReconnectAndAuthenticate(secondCtx, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("second renewal after first side effect completed: %v", err)
	}
}

func TestOnlineIntentCommitAndCloseAreLinearized(t *testing.T) {
	for i := 0; i < 32; i++ {
		transport := NewTransport(context.Background(), TransportConfig{}, nil, LifecycleHooks{})
		client, server := net.Pipe()
		session, err := newSession(client, SessionConfig{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		transport.session = session
		transport.state = TransportConnected
		start := make(chan struct{})
		var wait sync.WaitGroup
		wait.Add(2)
		go func() {
			defer wait.Done()
			<-start
			_ = transport.commitOnlineIntent(session)
		}()
		go func() {
			defer wait.Done()
			<-start
			transport.closeWithCause(ErrTransportClosed)
		}()
		close(start)
		wait.Wait()
		transport.mu.Lock()
		closed := transport.state == TransportClosed
		online := transport.onlineRequested
		transport.mu.Unlock()
		if closed && online {
			t.Fatalf("iteration %d: TransportClosed retained online intent", i)
		}
		_ = server.Close()
		<-session.readDone
	}
}

func TestRestartRequestCompletedResultWinsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	released := 0
	request := &restartRequest{
		ctx: ctx, done: make(chan error, 1), release: func() { released++ },
	}
	if ok, err := request.begin(); !ok || err != nil {
		t.Fatalf("begin = %v, %v", ok, err)
	}
	request.complete(nil)
	finished, started, err := request.cancelQueued(context.Canceled)
	if !finished || !started || err != nil {
		t.Fatalf("completed result lost to cancellation: finished=%v started=%v err=%v", finished, started, err)
	}
	if released != 1 {
		t.Fatalf("restart gate released %d times", released)
	}
}

func TestReconnectCancelQueuedDoesNotRunPrepareOrWaitDone(t *testing.T) {
	dialStarted := make(chan struct{})
	releaseDial := make(chan struct{})
	release := onceClose(releaseDial)
	defer release()
	transport := NewTransport(context.Background(), TransportConfig{
		DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			close(dialStarted)
			<-releaseDial
			return nil, errors.New("dial released")
		},
	}, nil, LifecycleHooks{})
	ctx, cancel := context.WithCancel(context.Background())
	renewalDone := make(chan error, 1)
	var prepared atomic.Int32
	go func() {
		renewalDone <- transport.ReconnectAndAuthenticate(ctx, func(context.Context) error {
			prepared.Add(1)
			return nil
		})
	}()
	<-dialStarted
	cancel()
	select {
	case err := <-renewalDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("queued cancellation error = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("queued cancellation waited indefinitely for request.done")
	}
	release()
	if prepared.Load() != 0 {
		t.Fatal("request cancelled while queued still executed prepare")
	}
	closeCtx, cancelClose := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelClose()
	_ = transport.Close(closeCtx)
}
