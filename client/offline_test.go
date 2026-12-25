package client

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
)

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
