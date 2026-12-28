package client

import (
	"bytes"
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
)

func TestPCDisconnectSkipsPreOfflineAndBotOffline(t *testing.T) {
	preOfflineCalls := 0
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{
		PreOffline: func(context.Context) error { preOfflineCalls++; return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.eventFlow.Close()
	client.Session.UIN = 10001
	client.Session.A2 = []byte{0xa2}
	sender := &contactSender{}
	client.Dispatcher = service.NewDispatcher(sender, nil)
	servers := make(chan net.Conn, 1)
	transport := system.NewTransport(context.Background(), system.TransportConfig{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			clientSide, serverSide := net.Pipe()
			servers <- serverSide
			return clientSide, nil
		},
	}, system.ParameterFunc(client.parameters), system.LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PreOffline: func(context.Context) error { preOfflineCalls++; return errors.New("must not run") },
	})
	client.Transport = transport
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
	if err := client.Disconnect(context.Background()); err != nil {
		t.Fatalf("Disconnect error = %v", err)
	}
	if preOfflineCalls != 0 {
		t.Fatalf("Disconnect ran PreOffline %d times", preOfflineCalls)
	}
	if len(sender.requests) != 0 {
		t.Fatalf("Disconnect sent %d BotOffline requests", len(sender.requests))
	}
	if client.IsLoggedIn() {
		t.Fatal("client remains logged in after Disconnect")
	}
	if !bytes.Equal(client.Session.A2, []byte{0xa2}) {
		t.Fatal("Disconnect cleared saved A2 credentials")
	}
	select {
	case <-transport.Done():
	default:
		t.Fatal("Disconnect did not close the transport")
	}
}

func TestPCOfflinePreHookFailureSkipsBotOfflineButCloses(t *testing.T) {
	expected := errors.New("pre-offline failed")
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{
		PreOffline: func(context.Context) error { return expected },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.eventFlow.Close()
	sender := &contactSender{}
	client.Dispatcher = service.NewDispatcher(sender, nil)
	servers := make(chan net.Conn, 1)
	transport := system.NewTransport(context.Background(), system.TransportConfig{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			clientSide, serverSide := net.Pipe()
			servers <- serverSide
			return clientSide, nil
		},
	}, system.ParameterFunc(client.parameters), system.LifecycleHooks{
		SendOnline: func(context.Context) error { return nil },
		PreOffline: func(context.Context) error { return expected },
	})
	client.Transport = transport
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
	if err := client.Offline(context.Background()); !errors.Is(err, expected) {
		t.Fatalf("Offline error = %v", err)
	}
	if len(sender.requests) != 0 {
		t.Fatalf("PreOffline failure must skip BotOffline; requests = %d", len(sender.requests))
	}
	if client.IsLoggedIn() {
		t.Fatal("client remains logged in after cleanup")
	}
}
