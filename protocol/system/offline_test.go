package system

import (
	"context"
	"errors"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
)

func TestForcedOfflineSettlesUnknownWithoutChangingAcknowledgedResult(t *testing.T) {
	transport, dialer := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
	server := dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)

	type packetResult struct {
		response SsoResponse
		err      error
	}
	acknowledged := make(chan packetResult, 1)
	unresolved := make(chan packetResult, 1)
	go func() {
		response, err := transport.SendPacket(context.Background(), simpleRequest(101), time.Second)
		acknowledged <- packetResult{response: response, err: err}
	}()
	go func() {
		response, err := transport.SendPacket(context.Background(), simpleRequest(102), time.Second)
		unresolved <- packetResult{response: response, err: err}
	}()

	// Reading both complete frames proves that both calls entered the
	// outcome-unknown region before the terminal transition.
	for range 2 {
		if _, err := binaryio.ReadFrame(server, DefaultMaxFrame); err != nil {
			t.Fatal(err)
		}
	}
	accepted := makeResponse(t, 13, EncryptNone, nil, 101, 0, "test.cmd", "", []byte("accepted"), false)
	if err := writeResponseFrame(server, accepted); err != nil {
		t.Fatal(err)
	}

	transport.mu.Lock()
	session := transport.session
	transport.mu.Unlock()
	deadline := time.Now().Add(time.Second)
	for {
		session.pending.mu.Lock()
		_, stillPending := session.pending.calls[101]
		session.pending.mu.Unlock()
		if !stillPending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("acknowledged response was not decoded")
		}
		time.Sleep(time.Millisecond)
	}

	transport.ForceOffline(&ForcedOfflineError{Reason: "kicked"})
	select {
	case result := <-acknowledged:
		if result.err != nil || string(result.response.Response) != "accepted" {
			t.Fatalf("acknowledged result = %#v, %v", result.response, result.err)
		}
	case <-time.After(time.Second):
		t.Fatal("acknowledged request did not settle")
	}
	select {
	case result := <-unresolved:
		if !errors.Is(result.err, ErrRequestOutcomeUnknown) || !errors.Is(result.err, ErrForcedOffline) || !errors.Is(result.err, ErrSessionClosed) {
			t.Fatalf("unresolved error = %v", result.err)
		}
	case <-time.After(time.Second):
		t.Fatal("unresolved request did not settle")
	}

	if transport.State() != TransportClosed || onlineCallsForTransport(transport) {
		t.Fatalf("state = %v, online intent = %v", transport.State(), onlineCallsForTransport(transport))
	}
	if _, err := transport.SendPacket(context.Background(), simpleRequest(103), time.Second); !errors.Is(err, ErrForcedOffline) || errors.Is(err, ErrRequestOutcomeUnknown) {
		t.Fatalf("post-offline request error = %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	if got := dialer.calls.Load(); got != 1 {
		t.Fatalf("forced offline redialed: %d calls", got)
	}
}
