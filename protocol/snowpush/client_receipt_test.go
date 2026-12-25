package snowpush

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const receiptPeer = "u_test_peer"

func receiptPacket(ack wire.Message) Packet {
	uid := []byte(receiptPeer)
	header := make([]byte, 8)
	header[0] = 1
	header[1] = byte(len(uid))
	binary.LittleEndian.PutUint32(header[4:8], 9)
	body := append(header, uid...)
	body = append(body, wire.MustMarshal(schemas.ActionSendMessageResponseSchema, ack)...)
	return Packet{
		Source: "client-message", ServiceCmd: ClientMessageReceiptCmd, Uin: "10001", SeqId: 42, Body: body,
	}
}

func validReceiptPacket() Packet {
	return receiptPacket(wire.Message{"privateSequence": uint32(87), "timestamp1": uint32(fixtureTime)})
}

func confirmedReceipt(t *testing.T) ClientMessageReceipt {
	t.Helper()
	receipt, err := DecodeClientMessageReceipt(validReceiptPacket(), "10001")
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func receiptMessage() wire.Message {
	message := fixtureMessage(166, 0, wire.Message{
		"fromUin": uint32(10001), "fromUid": "u_test_self", "toUin": uint32(20002), "toUid": receiptPeer,
	}, wire.Message{"richText": wire.Message{"elems": []wire.Message{
		{"text": wire.Message{"str": "hello"}},
		{"face": wire.Message{"index": int32(1)}},
	}}}, nil)
	head := message["contentHead"].(wire.Message)
	head["sequence"] = uint32(9)
	head["ntMsgSeq"] = uint32(87)
	head["timestamp"] = uint32(fixtureTime)
	return message
}

func lookupResult(response wire.Message) PacketResult {
	return okPacket(wire.MustMarshal(schemas.GetC2cMsgSsoGetC2cMsgResponseSchema, response))
}

func TestClientReceiptSourceFixtureExactCorrelation(t *testing.T) {
	receipt := confirmedReceipt(t)
	if receipt.PeerUid != receiptPeer || receipt.ClientSequence != 9 || receipt.Sequence != 87 || receipt.Timestamp != fixtureTime {
		t.Fatalf("receipt = %#v", receipt)
	}
	var commands []string
	var requests [][]byte
	service := NewService(PacketSenderFunc(func(ctx context.Context, cmd string, body []byte, timeout time.Duration) (PacketResult, error) {
		commands = append(commands, cmd)
		requests = append(requests, append([]byte(nil), body...))
		return lookupResult(wire.Message{"friendUid": receiptPeer, "messages": []wire.Message{receiptMessage()}}), nil
	}), fixtureDeps())
	event, err := service.FetchClientMessage(context.Background(), receipt)
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 1 || commands[0] != SsoGetC2cMsgCmd {
		t.Fatalf("commands = %#v", commands)
	}
	request, _ := wire.Unmarshal(schemas.GetC2cMsgSsoGetC2cMsgSchema, requests[0])
	if stringField(request, "friendUid") != receiptPeer || int64Field(request, "startSequence") != 87 || int64Field(request, "endSequence") != 87 {
		t.Fatalf("request = %#v", request)
	}
	if event.SenderUin != fixtureSelf || event.PeerUin != 20002 || event.ClientSeq != 9 || event.NtMsgSeq != 87 || event.Time != fixtureTime || len(event.Elements) != 2 {
		t.Fatalf("confirmed event = %#v", event)
	}
}

func TestClientReceiptRejectsInvalidSourceStatusEnvelopeAndAck(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*Packet)
	}{
		{name: "source", mutate: func(p *Packet) { p.Source = "" }},
		{name: "command", mutate: func(p *Packet) { p.ServiceCmd = "MessageSvc.PbSendMsg" }},
		{name: "account", mutate: func(p *Packet) { p.Uin = "20002" }},
		{name: "status", mutate: func(p *Packet) { p.RetCode = -1 }},
		{name: "version", mutate: func(p *Packet) { p.Body[0] = 2 }},
		{name: "reserved", mutate: func(p *Packet) { p.Body[2] = 1 }},
		{name: "uid length", mutate: func(p *Packet) { p.Body[1] = 129 }},
		{name: "uid utf8", mutate: func(p *Packet) { p.Body[8] = 0xff }},
		{name: "client sequence", mutate: func(p *Packet) { binary.LittleEndian.PutUint32(p.Body[4:8], 0) }},
		{name: "truncated", mutate: func(p *Packet) { p.Body = p.Body[:8+len(receiptPeer)] }},
	} {
		t.Run(test.name, func(t *testing.T) {
			pkt := validReceiptPacket()
			pkt.Body = append([]byte(nil), pkt.Body...)
			test.mutate(&pkt)
			if _, err := DecodeClientMessageReceipt(pkt, "10001"); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
	if _, err := DecodeClientMessageReceipt(validReceiptPacket(), "123"); err == nil {
		t.Fatal("expected invalid self UIN rejection")
	}
	excessive := validReceiptPacket()
	excessive.Body = make([]byte, 8+128+65537)
	if _, err := DecodeClientMessageReceipt(excessive, "10001"); err == nil {
		t.Fatal("expected excessive body rejection")
	}

	for _, test := range []struct {
		name string
		ack  wire.Message
	}{
		{name: "result", ack: wire.Message{"result": int32(1)}},
		{name: "review", ack: wire.Message{"reviewResult": int32(1)}},
		{name: "server", ack: wire.Message{"serverResult": wire.Message{"code": int32(-1)}}},
		{name: "private sequence", ack: wire.Message{"privateSequence": uint32(0)}},
		{name: "timestamp", ack: wire.Message{"timestamp1": uint32(0)}},
		{name: "group sequence", ack: wire.Message{"groupSequence": uint32(5)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ack := wire.Message{"privateSequence": uint32(87), "timestamp1": uint32(fixtureTime)}
			for key, value := range test.ack {
				ack[key] = value
			}
			if _, err := DecodeClientMessageReceipt(receiptPacket(ack), "10001"); err == nil {
				t.Fatal("expected ack rejection")
			}
		})
	}
}

func TestClientMessageLookupRejectsEveryCorrelationMismatch(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(wire.Message)
	}{
		{name: "sender", mutate: func(m wire.Message) { m["responseHead"].(wire.Message)["fromUin"] = uint32(20002) }},
		{name: "recipient uid", mutate: func(m wire.Message) { m["responseHead"].(wire.Message)["toUid"] = "u_other" }},
		{name: "recipient uin", mutate: func(m wire.Message) { delete(m["responseHead"].(wire.Message), "toUin") }},
		{name: "client sequence", mutate: func(m wire.Message) { m["contentHead"].(wire.Message)["sequence"] = uint32(10) }},
		{name: "server sequence", mutate: func(m wire.Message) { m["contentHead"].(wire.Message)["ntMsgSeq"] = uint32(88) }},
		{name: "timestamp", mutate: func(m wire.Message) { m["contentHead"].(wire.Message)["timestamp"] = uint32(fixtureTime + 1) }},
		{name: "group", mutate: func(m wire.Message) {
			m["responseHead"].(wire.Message)["grp"] = wire.Message{"groupUin": uint32(30003)}
		}},
		{name: "type", mutate: func(m wire.Message) { m["contentHead"].(wire.Message)["msgType"] = uint32(82) }},
		{name: "empty", mutate: func(m wire.Message) { m["body"] = wire.Message{} }},
		{name: "unknown", mutate: func(m wire.Message) {
			m["body"] = wire.Message{"richText": wire.Message{"elems": []wire.Message{{"commonElem": wire.Message{"serviceType": uint32(999)}}}}}
		}},
		{name: "control", mutate: func(m wire.Message) { m["contentHead"].(wire.Message)["c2cCmd"] = uint32(1) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			message := receiptMessage()
			test.mutate(message)
			service := NewService(PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
				return lookupResult(wire.Message{"friendUid": receiptPeer, "messages": []wire.Message{message}}), nil
			}), fixtureDeps())
			if _, err := service.FetchClientMessage(context.Background(), confirmedReceipt(t)); err == nil {
				t.Fatal("expected correlation/content rejection")
			}
		})
	}

	for _, test := range []struct {
		name     string
		response wire.Message
		want     string
	}{
		{name: "missing", response: wire.Message{"friendUid": receiptPeer}, want: "expected one"},
		{name: "ambiguous", response: wire.Message{"friendUid": receiptPeer, "messages": []wire.Message{receiptMessage(), receiptMessage()}}, want: "expected one"},
		{name: "cross conversation", response: wire.Message{"friendUid": "u_other", "messages": []wire.Message{receiptMessage()}}, want: "another conversation"},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := NewService(PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
				return lookupResult(test.response), nil
			}), fixtureDeps())
			_, err := service.FetchClientMessage(context.Background(), confirmedReceipt(t))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestClientMessageLookupRetriesOnlyExact100000301(t *testing.T) {
	var requests [][]byte
	calls := 0
	service := NewService(PacketSenderFunc(func(ctx context.Context, cmd string, body []byte, timeout time.Duration) (PacketResult, error) {
		calls++
		requests = append(requests, append([]byte(nil), body...))
		if calls == 1 {
			return lookupResult(wire.Message{"result": uint32(historyNotYetStored), "friendUid": receiptPeer}), nil
		}
		return lookupResult(wire.Message{"friendUid": receiptPeer, "messages": []wire.Message{receiptMessage()}}), nil
	}), fixtureDeps())
	var delays []time.Duration
	service.Sleep = func(ctx context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}
	event, err := service.FetchClientMessage(context.Background(), confirmedReceipt(t))
	if err != nil || event.NtMsgSeq != 87 || calls != 2 || len(delays) != 1 || delays[0] != 100*time.Millisecond {
		t.Fatalf("retry = %#v, %v, calls=%d delays=%v", event, err, calls, delays)
	}
	if !bytes.Equal(requests[0], requests[1]) {
		t.Fatal("retry changed the exact sequence-correlated request")
	}

	calls = 0
	delays = nil
	service.Sender = PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
		calls++
		return lookupResult(wire.Message{"result": uint32(historyNotYetStored), "friendUid": receiptPeer}), nil
	})
	_, err = service.FetchClientMessage(context.Background(), confirmedReceipt(t))
	if err == nil || !strings.Contains(err.Error(), "after 6 attempts") || calls != 6 || len(delays) != 5 {
		t.Fatalf("bounded retry error=%v calls=%d delays=%v", err, calls, delays)
	}
}

func TestClientMessageLookupDoesNotRetryInconsistentErrors(t *testing.T) {
	for _, test := range []struct {
		name     string
		response wire.Message
	}{
		{name: "other code", response: wire.Message{"result": uint32(100000302), "friendUid": receiptPeer}},
		{name: "negative code", response: wire.Message{"result": int32(-1), "friendUid": receiptPeer}},
		{name: "other peer", response: wire.Message{"result": uint32(historyNotYetStored), "friendUid": "u_other"}},
		{name: "missing peer", response: wire.Message{"result": uint32(historyNotYetStored)}},
		{name: "messages present", response: wire.Message{"result": uint32(historyNotYetStored), "friendUid": receiptPeer, "messages": []wire.Message{receiptMessage()}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			service := NewService(PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
				calls++
				return lookupResult(test.response), nil
			}), fixtureDeps())
			service.Sleep = func(context.Context, time.Duration) error {
				t.Fatal("unexpected retry")
				return nil
			}
			if _, err := service.FetchClientMessage(context.Background(), confirmedReceipt(t)); err == nil || calls != 1 {
				t.Fatalf("error=%v calls=%d", err, calls)
			}
		})
	}
}

func TestClientMessageLookupTransportErrors(t *testing.T) {
	for _, result := range []PacketResult{
		{Success: false, ErrorMessage: "failed"},
		{Success: true, GotResponse: false},
		{Success: true, GotResponse: true, ResponseData: []byte{}},
	} {
		service := NewService(PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
			return result, nil
		}), fixtureDeps())
		if _, err := service.FetchClientMessage(context.Background(), confirmedReceipt(t)); err == nil || !strings.Contains(err.Error(), "Client message lookup") {
			t.Fatalf("transport result=%#v error=%v", result, err)
		}
	}
}
