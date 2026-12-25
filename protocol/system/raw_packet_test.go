package system

import (
	"bytes"
	"context"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
)

func requireRawPacket(t *testing.T, packets <-chan RawSsoPacket) RawSsoPacket {
	t.Helper()
	select {
	case packet := <-packets:
		return packet
	case <-time.After(time.Second):
		t.Fatal("missing raw SSO packet")
		return nil
	}
}

func TestRawPacketFlowFanoutFilteringAndDropOldest(t *testing.T) {
	flow := NewRawPacketFlow()
	flow.Publish(RawSsoOutgoing{Command: "before", Sequence: 0, Payload: []byte("ignored")})
	all := flow.SubscribeWithCapacity(3)
	command := flow.SubscribeFiltered(2, func(packet RawSsoPacket) bool {
		return RawPacketCommand(packet) == "match"
	})
	pushes := flow.SubscribeFiltered(2, func(packet RawSsoPacket) bool {
		_, ok := packet.(RawSsoPush)
		return ok
	})
	defer all.Close()
	defer command.Close()
	defer pushes.Close()
	if packet := requireRawPacketNoWait(t, all.Packets()); packet != nil {
		t.Fatalf("pre-subscription packet replayed: %#v", packet)
	}

	outgoing := RawSsoOutgoing{Command: "other", Sequence: 1, Payload: []byte("first")}
	matching := RawSsoResponse{Command: "match", Sequence: 2, Payload: []byte("response"), RetCode: 4}
	extra := "extra"
	matching.Extra = &extra
	push := RawSsoPush{Command: "match", Sequence: 3, Payload: []byte("push"), HandledInternally: true}
	pushOther := RawSsoPush{Command: "other", Sequence: 4, Payload: []byte("push-2"), HandledInternally: false}
	flow.Publish(outgoing)
	flow.Publish(matching)
	flow.Publish(push)
	flow.Publish(pushOther)

	gotAll := []RawSsoPacket{
		requireRawPacket(t, all.Packets()), requireRawPacket(t, all.Packets()),
		requireRawPacket(t, all.Packets()),
	}
	if value, ok := gotAll[0].(RawSsoResponse); !ok || value.Command != "match" || value.Sequence != 2 ||
		value.RetCode != 4 || value.Extra == nil || *value.Extra != "extra" || string(value.Payload) != "response" {
		t.Fatalf("all[0] = %#v", gotAll[0])
	}
	if value, ok := gotAll[1].(RawSsoPush); !ok || !value.HandledInternally || string(value.Payload) != "push" {
		t.Fatalf("all[1] = %#v", gotAll[1])
	}
	if value, ok := gotAll[2].(RawSsoPush); !ok || value.HandledInternally || string(value.Payload) != "push-2" {
		t.Fatalf("all[2] = %#v", gotAll[2])
	}
	// The full buffer dropped the oldest outgoing request from `all`.
	if dropped := flow.Dropped(); dropped != 1 {
		t.Fatalf("dropped = %d, want 1", dropped)
	}
	firstFiltered := requireRawPacket(t, command.Packets())
	if value, ok := firstFiltered.(RawSsoResponse); !ok || value.Sequence != 2 {
		t.Fatalf("filtered first = %#v", firstFiltered)
	}
	secondFiltered := requireRawPacket(t, command.Packets())
	if value, ok := secondFiltered.(RawSsoPush); !ok || value.Sequence != 3 {
		t.Fatalf("filtered second = %#v", secondFiltered)
	}
	// Push-only filter has capacity 2 and received the two pushes.
	firstPush := requireRawPacket(t, pushes.Packets())
	secondPush := requireRawPacket(t, pushes.Packets())
	if value, ok := firstPush.(RawSsoPush); !ok || value.Sequence != 3 {
		t.Fatalf("push first = %#v", firstPush)
	}
	if value, ok := secondPush.(RawSsoPush); !ok || value.Sequence != 4 {
		t.Fatalf("push second = %#v", secondPush)
	}

	// Mutating one subscriber's payload does not affect another subscriber or
	// the original packet.
	left := flow.SubscribeWithCapacity(1)
	right := flow.SubscribeWithCapacity(1)
	original := []byte("immutable")
	flow.Publish(RawSsoPush{Command: "copy", Sequence: 5, Payload: original})
	leftPacket := requireRawPacket(t, left.Packets()).(RawSsoPush)
	rightPacket := requireRawPacket(t, right.Packets()).(RawSsoPush)
	leftPacket.Payload[0] = 'X'
	if string(rightPacket.Payload) != "immutable" || string(original) != "immutable" {
		t.Fatalf("payload alias leaked: left=%q right=%q original=%q", leftPacket.Payload, rightPacket.Payload, original)
	}
	left.Close()
	right.Close()

	flow.Close()
	flow.Close()
	for range all.Packets() {
	}
	if packet, ok := <-all.Packets(); ok {
		t.Fatalf("closed flow left subscription open: %#v", packet)
	}
	late := flow.Subscribe()
	if _, open := <-late.Packets(); open {
		t.Fatal("subscription created after Close is open")
	}
	var nilFlow *RawPacketFlow
	nilSub := nilFlow.Subscribe()
	if _, open := <-nilSub.Packets(); open {
		t.Fatal("subscription on nil flow is open")
	}
	nilFlow.Publish(RawSsoPush{})
	nilFlow.Close()
	if nilFlow.Dropped() != 0 || (*RawPacketFlow)(nil).Dropped() != 0 {
		t.Fatal("nil flow dropped count is non-zero")
	}
}

func requireRawPacketNoWait(t *testing.T, packets <-chan RawSsoPacket) RawSsoPacket {
	t.Helper()
	select {
	case packet, ok := <-packets:
		if !ok {
			return nil
		}
		return packet
	default:
		return nil
	}
}

func TestTransportRawPacketObservation(t *testing.T) {
	observed := make(chan RawSsoPacket, 16)
	transport, dialer := startTestTransport(t, TransportConfig{
		OnRawPacket: func(packet RawSsoPacket) { observed <- packet },
	}, nil, LifecycleHooks{})
	server := dialer.nextServer(t)
	result := make(chan struct {
		response SsoResponse
		err      error
	}, 1)
	go func() {
		response, err := transport.SendPacket(context.Background(), simpleRequest(88), time.Second)
		result <- struct {
			response SsoResponse
			err      error
		}{response, err}
	}()
	if _, err := binaryio.ReadFrame(server, DefaultMaxFrame); err != nil {
		t.Fatal(err)
	}
	responseFrame := makeResponse(t, 13, EncryptNone, nil, 88, 7, "test.cmd", "extra", []byte("reply"), false)
	if err := writeResponseFrame(server, responseFrame); err != nil {
		t.Fatal(err)
	}
	got := <-result
	if got.err != nil || got.response.RetCode != 7 || got.response.Command != "test.cmd" ||
		!bytes.Equal(got.response.Response, []byte("reply")) || got.response.Extra == nil || *got.response.Extra != "extra" {
		t.Fatalf("send result = %+v, err = %v", got.response, got.err)
	}
	firstRaw := requireRawPacket(t, observed)
	secondRaw := requireRawPacket(t, observed)
	var outgoing RawSsoOutgoing
	var responsePacket RawSsoResponse
	var gotOutgoing, gotResponse bool
	for _, packet := range []RawSsoPacket{firstRaw, secondRaw} {
		switch value := packet.(type) {
		case RawSsoOutgoing:
			outgoing, gotOutgoing = value, true
		case RawSsoResponse:
			responsePacket, gotResponse = value, true
		}
	}
	if !gotOutgoing || outgoing.Command != "test.cmd" || outgoing.Sequence != 88 || string(outgoing.Payload) != "88" {
		t.Fatalf("outgoing raw packet = %#v", firstRaw)
	}
	if !gotResponse || responsePacket.Command != "test.cmd" || responsePacket.Sequence != 88 ||
		responsePacket.RetCode != 7 || responsePacket.Extra == nil || *responsePacket.Extra != "extra" ||
		string(responsePacket.Payload) != "reply" {
		t.Fatalf("response raw packet = %#v", secondRaw)
	}

	if err := writeResponseFrame(server, makeResponse(t, 13, EncryptNone, nil, 99, 0, "server.push", "", []byte("push-body"), false)); err != nil {
		t.Fatal(err)
	}
	push := requireRawPacket(t, observed)
	if value, ok := push.(RawSsoPush); !ok || value.Command != "server.push" || value.Sequence != 99 ||
		value.HandledInternally || string(value.Payload) != "push-body" {
		t.Fatalf("push raw packet = %#v", push)
	}
	if err := writeResponseFrame(server, makeResponse(t, 13, EncryptNone, nil, 100, 0, CommandKickNT, "", []byte("kick"), false)); err != nil {
		t.Fatal(err)
	}
	kick := requireRawPacket(t, observed)
	if value, ok := kick.(RawSsoPush); !ok || value.Command != CommandKickNT || value.Sequence != 100 ||
		!value.HandledInternally || string(value.Payload) != "kick" {
		t.Fatalf("kick raw packet = %#v", kick)
	}
}
