package androidlogin

import (
	"context"
	"net"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/protocol/system"
)

func TestEventTransformerParseCloseDoesNotSelfWait(t *testing.T) {
	closeDone := make(chan error, 1)
	runAndroidEventCallbackClose(t, func(client *Client) event.TransformerFunc {
		return event.TransformerFunc{Cmd: "test.event.callback", Build: func(context.Context, []byte) ([]event.Event, error) {
			closeDone <- client.Close(context.Background())
			return nil, nil
		}}
	}, closeDone)
}

func TestEventEmitCloseDoesNotSelfWait(t *testing.T) {
	closeDone := make(chan error, 1)
	runAndroidEventCallbackClose(t, func(*Client) event.TransformerFunc {
		return event.TransformerFunc{Cmd: "test.event.callback", Build: func(context.Context, []byte) ([]event.Event, error) {
			return []event.Event{event.AndroidSessionStoreUpdatedEvent{}}, nil
		}}
	}, closeDone)
}

func runAndroidEventCallbackClose(t *testing.T, transformer func(*Client) event.TransformerFunc, closeDone chan error) {
	t.Helper()
	serverConnections := make(chan net.Conn, 1)
	h := newLoginHarness(t, Options{Transport: system.TransportConfig{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			client, server := net.Pipe()
			select {
			case serverConnections <- server:
				return client, nil
			case <-ctx.Done():
				_ = client.Close()
				_ = server.Close()
				return nil, ctx.Err()
			}
		},
	}})
	h.client.events = event.NewRegistry(transformer(h.client))
	h.client.eventFlow = nil
	h.client.eventEmitter = func(event.Event) { closeDone <- h.client.Close(context.Background()) }
	if err := h.client.Transport.Start(); err != nil {
		t.Fatal(err)
	}
	var server net.Conn
	select {
	case server = <-serverConnections:
	case <-time.After(3 * time.Second):
		t.Fatal("event callback transport did not dial")
	}
	defer server.Close()
	h.client.startEvents()
	packet := makeRenewalResponsePacket(t, 100, "test.event.callback", nil)
	var framed binaryio.Writer
	if err := framed.Barrier(binaryio.U32Include, 0, func(w *binaryio.Writer) error {
		_, err := w.Write(packet)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Write(framed.Bytes()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Transformer.Parse/emit Close waited for its own eventDone")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.client.Close(ctx); err != nil {
		t.Fatalf("second Close after event callback: %v", err)
	}
}
