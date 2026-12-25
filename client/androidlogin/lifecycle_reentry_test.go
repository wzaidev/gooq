package androidlogin

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/protocol/system"
)

func TestGoOnlineSuccessThenCloseCannotCompleteOrRevive(t *testing.T) {
	h := newLoginHarness(t)
	bot := newAndroidBot(h.client, nil)
	if err := bot.online(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := bot.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := bot.completeOnline(context.Background(), false); !errors.Is(err, system.ErrTransportClosed) {
		t.Fatalf("completeOnline after Close = %v, want ErrTransportClosed", err)
	}
	bot.startFaceRefresh()
	if bot.IsLoggedIn() || bot.Transport.State() != system.TransportClosed {
		t.Fatalf("closed client revived: loggedIn=%v transport=%v", bot.IsLoggedIn(), bot.Transport.State())
	}
	bot.eventMu.Lock()
	eventRunning := bot.eventCancel != nil
	bot.eventMu.Unlock()
	bot.faceJobMu.Lock()
	faceRunning := bot.faceCancel != nil
	bot.faceJobMu.Unlock()
	if eventRunning || faceRunning {
		t.Fatalf("closed client restarted background work: events=%v face=%v", eventRunning, faceRunning)
	}
	bot.codecMu.Lock()
	closed := bot.codecsClosed
	bot.codecMu.Unlock()
	if !closed {
		t.Fatal("Close returned without publishing codec terminal state")
	}
}

func TestCacheErrorCloseDuringInitialFaceRefresh(t *testing.T) {
	failure := errors.New("face service unavailable")
	bot := newAndroidFaceRefreshTestBot(t, androidFaceSenderFunc(func(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, error) {
		return system.SsoResponse{}, failure
	}))
	closeDone := make(chan error, 1)
	bot.cacheErrorHandler = func(error) { closeDone <- bot.Close(context.Background()) }
	refreshDone := make(chan struct{})
	go func() {
		bot.startFaceRefresh()
		close(refreshDone)
	}()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("OnCacheError -> Bot.Close waited for unstarted faceDone")
	}
	select {
	case <-refreshDone:
	case <-time.After(3 * time.Second):
		t.Fatal("initial synchronous face refresh did not finish after Close")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := bot.Close(ctx); err != nil {
		t.Fatalf("second Close did not reap face/transport: %v", err)
	}
}

func TestEventErrorCloseDoesNotSelfWait(t *testing.T) {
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
	h.client.events = event.NewRegistry(event.TransformerFunc{
		Cmd: "test.event.error",
		Build: func(context.Context, []byte) ([]event.Event, error) {
			return nil, errors.New("local parse failure")
		},
	})
	closeDone := make(chan error, 1)
	h.client.eventErrorHandler = func(error) { closeDone <- h.client.Close(context.Background()) }
	if err := h.client.Transport.Start(); err != nil {
		t.Fatal(err)
	}
	var server net.Conn
	select {
	case server = <-serverConnections:
	case <-time.After(3 * time.Second):
		t.Fatal("event test transport did not dial")
	}
	defer server.Close()
	h.client.startEvents()
	packet := makeRenewalResponsePacket(t, 99, "test.event.error", nil)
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
		t.Fatal("OnEventError -> Client.Close waited for its own eventDone")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.client.Close(ctx); err != nil {
		t.Fatalf("second Close after event error: %v", err)
	}
}
