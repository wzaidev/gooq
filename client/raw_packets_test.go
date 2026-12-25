package client

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/event"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func receiveClientRawPacket(t *testing.T, packets <-chan system.RawSsoPacket) system.RawSsoPacket {
	t.Helper()
	select {
	case packet := <-packets:
		return packet
	case <-time.After(time.Second):
		t.Fatal("missing raw SSO packet")
		return nil
	}
}

func TestPCSubscribeRawPacketsFiltering(t *testing.T) {
	client := &PCClient{rawPacketFlow: system.NewRawPacketFlow()}
	all := client.SubscribePackets()
	outgoingOnly := client.SubscribePackets("outgoing.cmd")
	pushOnly := client.SubscribePushes()
	pushCMD := client.SubscribePushes("push.cmd")
	defer all.Close()
	defer outgoingOnly.Close()
	defer pushOnly.Close()
	defer pushCMD.Close()
	tooMany := client.SubscribePackets("a", "b")
	defer tooMany.Close()
	tooManyPushes := client.SubscribePushes("a", "b")
	defer tooManyPushes.Close()

	extra := "denied"
	client.publishRawPacket(system.RawSsoOutgoing{Command: "outgoing.cmd", Sequence: 1, Payload: []byte("out")})
	client.publishRawPacket(system.RawSsoResponse{Command: "outgoing.cmd", Sequence: 1, Payload: []byte("resp"), RetCode: 3, Extra: &extra})
	client.publishRawPacket(system.RawSsoPush{Command: "push.cmd", Sequence: 2, Payload: []byte("p1"), HandledInternally: true})
	client.publishRawPacket(system.RawSsoPush{Command: "other.push", Sequence: 3, Payload: []byte("p2")})
	client.publishRawPacket(nil)

	for index := 0; index < 4; index++ {
		if packet := receiveClientRawPacket(t, all.Packets()); packet == nil {
			t.Fatalf("all packet %d is nil", index)
		}
	}
	if value, ok := receiveClientRawPacket(t, outgoingOnly.Packets()).(system.RawSsoOutgoing); !ok || value.Command != "outgoing.cmd" {
		t.Fatalf("outgoing filtered = %#v", value)
	}
	if value, ok := receiveClientRawPacket(t, outgoingOnly.Packets()).(system.RawSsoResponse); !ok || value.RetCode != 3 {
		t.Fatalf("response filtered = %#v", value)
	}
	firstPush := receiveClientRawPacket(t, pushOnly.Packets())
	secondPush := receiveClientRawPacket(t, pushOnly.Packets())
	if value, ok := firstPush.(system.RawSsoPush); !ok || value.Command != "push.cmd" || !value.HandledInternally {
		t.Fatalf("push only first = %#v", firstPush)
	}
	if value, ok := secondPush.(system.RawSsoPush); !ok || value.Command != "other.push" {
		t.Fatalf("push only second = %#v", secondPush)
	}
	if value, ok := receiveClientRawPacket(t, pushCMD.Packets()).(system.RawSsoPush); !ok || value.Sequence != 2 {
		t.Fatalf("push command filtered = %#v", value)
	}
	select {
	case packet := <-tooMany.Packets():
		t.Fatalf("multiple commands matched packet %#v", packet)
	case packet := <-tooManyPushes.Packets():
		t.Fatalf("multiple push commands matched packet %#v", packet)
	default:
	}

	var nilClient *PCClient
	if nilClient.RawPackets() != nil {
		t.Fatal("nil client returned raw packet flow")
	}
	nilSubscription := nilClient.SubscribePackets()
	if _, ok := <-nilSubscription.Packets(); ok {
		t.Fatal("nil client subscription is open")
	}
	nilPushSubscription := nilClient.SubscribePushes("cmd")
	if _, ok := <-nilPushSubscription.Packets(); ok {
		t.Fatal("nil client push subscription is open")
	}
}

func TestPCNewPCWiresRawPacketFlow(t *testing.T) {
	servers := make(chan net.Conn, 1)
	var hookPackets atomic.Int32
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{
		AllowUnsignedCompatibility: true,
		Transport: system.TransportConfig{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				clientSide, serverSide := net.Pipe()
				select {
				case servers <- serverSide:
					return clientSide, nil
				case <-ctx.Done():
					_ = clientSide.Close()
					_ = serverSide.Close()
					return nil, ctx.Err()
				}
			},
			OnRawPacket: func(system.RawSsoPacket) { hookPackets.Add(1) },
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close(context.Background()) }()
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	var server net.Conn
	select {
	case server = <-servers:
	case <-time.After(time.Second):
		t.Fatal("PC transport did not dial")
	}
	defer server.Close()

	pushes := client.SubscribePushes()
	all := client.SubscribePackets("server.push")
	defer pushes.Close()
	defer all.Close()
	if err := writeClientResponse(server, 13, 501, []byte("push-body"), "server.push"); err != nil {
		t.Fatal(err)
	}
	push := receiveClientRawPacket(t, pushes.Packets())
	if value, ok := push.(system.RawSsoPush); !ok || value.Command != "server.push" || value.Sequence != 501 ||
		value.HandledInternally || string(value.Payload) != "push-body" {
		t.Fatalf("flow push = %#v", push)
	}
	packet := receiveClientRawPacket(t, all.Packets())
	value, ok := packet.(system.RawSsoPush)
	if !ok || value.Command != "server.push" || value.Sequence != 501 || string(value.Payload) != "push-body" {
		t.Fatalf("filtered flow packet = %#v", packet)
	}

	kickPayload, err := wire.Marshal(schemas.SystemKickNTSchema, wire.Message{"title": "Kick", "tip": "Reason"})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeClientResponse(server, 13, 502, kickPayload, event.CommandKickNT); err != nil {
		t.Fatal(err)
	}
	kick := receiveClientRawPacket(t, pushes.Packets())
	if value, ok := kick.(system.RawSsoPush); !ok || value.Command != event.CommandKickNT || !value.HandledInternally {
		t.Fatalf("flow kick = %#v", kick)
	}
	if got := hookPackets.Load(); got < 2 {
		t.Fatalf("previous OnRawPacket hook observed %d packets", got)
	}
	// The raw flow closes with the client while existing subscription channels
	// drain and then close.
	if err := client.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	for range pushes.Packets() {
	}
	if _, ok := <-all.Packets(); ok {
		t.Fatal("raw packet subscription still open after PC Close")
	}
}
