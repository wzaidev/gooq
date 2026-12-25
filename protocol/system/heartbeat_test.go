package system

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestHeartbeatScheduleDuplicateStartAndStop(t *testing.T) {
	var aliveCalls, fullCalls, active, maxActive atomic.Int32
	config := TransportConfig{Heartbeat: HeartbeatConfig{
		Interval: 3 * time.Millisecond, FullEvery: 3,
		Alive: func(context.Context) error {
			concurrent := active.Add(1)
			for {
				old := maxActive.Load()
				if concurrent <= old || maxActive.CompareAndSwap(old, concurrent) {
					break
				}
			}
			time.Sleep(2 * time.Millisecond)
			active.Add(-1)
			aliveCalls.Add(1)
			return nil
		},
		Full: func(context.Context) error { fullCalls.Add(1); return nil },
	}}
	transport, dialer := startTestTransport(t, config, nil, LifecycleHooks{})
	_ = dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := transport.GoOnline(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for fullCalls.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("full heartbeat was not called at the configured cadence")
		}
		time.Sleep(time.Millisecond)
	}
	if err := transport.GoOnline(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if got := maxActive.Load(); got != 1 {
		t.Fatalf("duplicate heartbeat jobs overlapped %d Alive calls", got)
	}
	if err := transport.PreOffline(ctx); err != nil {
		t.Fatal(err)
	}
	stopped := aliveCalls.Load()
	time.Sleep(10 * time.Millisecond)
	if got := aliveCalls.Load(); got != stopped {
		t.Fatalf("heartbeat continued after PreOffline: %d -> %d", stopped, got)
	}
}

type testServiceError struct{ code int32 }

func (e testServiceError) Error() string      { return "service rejected heartbeat" }
func (e testServiceError) ServiceCode() int32 { return e.code }

func TestHeartbeatServiceErrorForcesOfflineWithoutReconnect(t *testing.T) {
	offline := make(chan error, 1)
	var aliveCalls atomic.Int32
	transport, dialer := startTestTransport(t, TransportConfig{Heartbeat: HeartbeatConfig{
		Interval: time.Millisecond,
		Alive: func(context.Context) error {
			aliveCalls.Add(1)
			return testServiceError{code: 1009}
		},
		OnOffline: func(err error) {
			offline <- err
		},
	}}, nil, LifecycleHooks{})
	_ = dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	if err := transport.GoOnline(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-offline:
		var coded ServiceCoder
		if !errors.As(err, &coded) || coded.ServiceCode() != 1009 {
			t.Fatalf("offline error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("service error did not emit offline")
	}
	if transport.State() != TransportClosed || !errors.Is(transport.Err(), ErrForcedOffline) {
		t.Fatalf("service rejection state = %v, err = %v", transport.State(), transport.Err())
	}
	if got := dialer.calls.Load(); got != 1 {
		t.Fatalf("dial calls = %d, want 1", got)
	}
	time.Sleep(10 * time.Millisecond)
	if got := aliveCalls.Load(); got != 1 {
		t.Fatalf("heartbeat continued after rejection: %d calls", got)
	}
}

func TestHeartbeatOrdinaryErrorContinues(t *testing.T) {
	var calls atomic.Int32
	transport, dialer := startTestTransport(t, TransportConfig{Heartbeat: HeartbeatConfig{
		Interval: time.Millisecond,
		Alive: func(context.Context) error {
			if calls.Add(1) == 1 {
				return errors.New("temporary failure")
			}
			return nil
		},
	}}, nil, LifecycleHooks{})
	_ = dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	if err := transport.GoOnline(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for calls.Load() < 3 {
		if time.Now().After(deadline) {
			t.Fatal("heartbeat did not continue after ordinary error")
		}
		time.Sleep(time.Millisecond)
	}
}
