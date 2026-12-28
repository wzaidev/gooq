package androidlogin

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/system"
)

func TestAndroidDisconnectSkipsPreOfflineAndBotOffline(t *testing.T) {
	preOfflineCalls := 0
	h := newLoginHarness(t, Options{PreOffline: func(context.Context) error {
		preOfflineCalls++
		return errors.New("must not run")
	}})
	defer h.client.eventFlow.Close()
	h.transport.handler = func(system.PacketRequest) (system.SsoResponse, error) {
		return system.SsoResponse{Response: append([]byte{0x12, 0x10}, []byte("register success")...)}, nil
	}
	if err := h.client.Disconnect(context.Background()); err != nil {
		t.Fatalf("Disconnect error = %v", err)
	}
	if preOfflineCalls != 0 {
		t.Fatalf("Disconnect ran PreOffline %d times", preOfflineCalls)
	}
	if len(h.transport.requests) != 0 {
		t.Fatalf("Disconnect sent %d BotOffline requests", len(h.transport.requests))
	}
	if h.client.IsLoggedIn() {
		t.Fatal("client remains logged in after Disconnect")
	}
}

func TestAndroidOfflinePreHookFailureSkipsBotOfflineButCloses(t *testing.T) {
	expected := errors.New("pre-offline failed")
	h := newLoginHarness(t)
	defer h.client.eventFlow.Close()
	servers := make(chan net.Conn, 1)
	transport := system.NewTransport(context.Background(), system.TransportConfig{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			clientSide, serverSide := net.Pipe()
			servers <- serverSide
			return clientSide, nil
		},
	}, system.ParameterFunc(h.client.parameters), system.LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PreOffline: func(context.Context) error { return expected },
	})
	h.client.Transport = transport
	if err := transport.Start(); err != nil {
		t.Fatal(err)
	}
	server := <-servers
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := transport.GoOnline(ctx); err != nil {
		t.Fatal(err)
	}
	if err := h.client.Offline(context.Background()); !errors.Is(err, expected) {
		t.Fatalf("Offline error = %v", err)
	}
	if len(h.transport.requests) != 0 {
		t.Fatalf("PreOffline failure must skip BotOffline; requests = %d", len(h.transport.requests))
	}
	if h.client.IsLoggedIn() {
		t.Fatal("client remains logged in after cleanup")
	}
}

func TestAndroidOfflineSuccessStillSendsBotOffline(t *testing.T) {
	h := newLoginHarness(t)
	defer h.client.eventFlow.Close()
	h.transport.handler = func(system.PacketRequest) (system.SsoResponse, error) {
		return system.SsoResponse{Response: append([]byte{0x12, 0x10}, []byte("register success")...)}, nil
	}
	if err := h.client.Offline(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.transport.requests) != 1 {
		t.Fatalf("BotOffline requests = %d, want 1", len(h.transport.requests))
	}
}
