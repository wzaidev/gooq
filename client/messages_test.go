package client

import (
	"context"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/message"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestSendFriendTextMessage(t *testing.T) {
	responseBody, err := wire.Marshal(acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{
		"result": int32(0), "sendTime": int64(1234), "clientSequence": int64(77),
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{{Response: responseBody}}}
	client := newContactTestClient(t, sender)
	client.cacheIdentity(10001, "friend")
	sequence := int64(77)
	random := int32(99)
	result, err := client.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{
		message.OutgoingText{Text: "hello"},
	}, MessageSendOptions{ClientSequence: &sequence, Random: &random})
	if err != nil {
		t.Fatal(err)
	}
	if result.Sequence != 77 || result.SendTime != 1234 ||
		result.ClientSequence == nil || *result.ClientSequence != sequence ||
		result.Random == nil || *result.Random != random {
		t.Fatalf("result = %#v", result)
	}
	if len(sender.requests) != 1 {
		t.Fatalf("requests = %d", len(sender.requests))
	}
	decoded, err := wire.Unmarshal(acidifyschemas.MessageActionPbSendMsgReqSchema, sender.requests[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	if decoded["clientSequence"] != int64(77) || decoded["random"] != int32(99) {
		t.Fatalf("send metadata = %#v", decoded)
	}
	routing := decoded["routingHead"].(wire.Message)["c2c"].(wire.Message)
	if routing["peerUid"] != "friend" || routing["peerUin"] != int64(10001) {
		t.Fatalf("routing = %#v", routing)
	}
	body := decoded["messageBody"].(wire.Message)["richText"].(wire.Message)
	elems := body["elems"].([]wire.Message)
	if len(elems) != 1 || elems[0]["text"].(wire.Message)["textMsg"] != "hello" {
		t.Fatalf("elements = %#v", elems)
	}
}

func TestSendMessageBusinessError(t *testing.T) {
	responseBody, err := wire.Marshal(acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{
		"result": int32(1001), "errMsg": "denied",
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{{Response: responseBody}}}
	client := newContactTestClient(t, sender)
	client.cacheIdentity(10001, "friend")
	sequence, random := int64(1), int32(2)
	_, err = client.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{message.OutgoingText{Text: "x"}}, MessageSendOptions{
		ClientSequence: &sequence, Random: &random,
	})
	var sendError *MessageSendError
	if !errors.As(err, &sendError) || sendError.ResultCode != 1001 || sendError.ErrorMessage != "denied" {
		t.Fatalf("error = %v", err)
	}
}

func TestSendFriendMessageReturnsExactTransportDisposition(t *testing.T) {
	responseBody, err := wire.Marshal(acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{
		"result": int32(0), "sendTime": int64(1234), "clientSequence": int64(77),
	})
	if err != nil {
		t.Fatal(err)
	}
	expected := system.RequestDisposition{
		RequestID: 91, Sequence: 88, Generation: 4, Write: system.RequestWriteComplete,
		Response: system.RequestResponseDecoded, Outcome: system.RequestOutcomeResponseDecoded,
		Reason: system.RequestReasonNone,
	}
	sender := &contactSender{
		responses: []system.SsoResponse{{Response: responseBody}}, dispositions: []system.RequestDisposition{expected},
	}
	client := newContactTestClient(t, sender)
	client.Dispatcher = service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility(), service.WithSequenceAllocator(service.NewSequenceAllocator(88)))
	client.cacheIdentity(10001, "friend")
	disposition := system.RequestDisposition{}
	_, err = client.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{
		message.OutgoingText{Text: "hello"},
	}, MessageSendOptions{Disposition: &disposition})
	if err != nil || disposition != expected {
		t.Fatalf("mutation disposition = %+v, %v", disposition, err)
	}
	if len(sender.requests) != 1 || sender.requests[0].Sequence != disposition.Sequence {
		t.Fatalf("mutation request/disposition mismatch: requests=%+v disposition=%+v", sender.requests, disposition)
	}
}

func TestSendFriendMessageRejectsAmbiguousDisposition(t *testing.T) {
	responseBody, err := wire.Marshal(acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{"result": int32(0)})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name        string
		disposition *system.RequestDisposition
		want        error
	}{
		{name: "missing", want: service.ErrDispositionUnavailable},
		{name: "wrong sequence", disposition: &system.RequestDisposition{
			RequestID: 92, Sequence: 999, Generation: 4, Write: system.RequestWriteComplete,
			Response: system.RequestResponseDecoded, Outcome: system.RequestOutcomeResponseDecoded,
		}, want: service.ErrDispositionCorrelation},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := &contactSender{responses: []system.SsoResponse{{Response: responseBody}}}
			if test.disposition != nil {
				sender.dispositions = []system.RequestDisposition{*test.disposition}
			}
			client := newContactTestClient(t, sender)
			client.Dispatcher = service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility(), service.WithSequenceAllocator(service.NewSequenceAllocator(88)))
			client.cacheIdentity(10001, "friend")
			disposition := system.RequestDisposition{}
			_, err := client.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{
				message.OutgoingText{Text: "hello"},
			}, MessageSendOptions{Disposition: &disposition})
			if !errors.Is(err, test.want) || disposition.RequestID != 0 {
				t.Fatalf("ambiguous mutation result = %+v, %v", disposition, err)
			}
		})
	}
}

func TestSendFriendMessageClearsStaleDispositionBeforeMutation(t *testing.T) {
	sender := &contactSender{}
	client := newContactTestClient(t, sender)
	disposition := system.RequestDisposition{RequestID: 999, Sequence: 88, Generation: 4}
	_, err := client.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{
		message.OutgoingText{Text: "hello"},
	}, MessageSendOptions{Disposition: &disposition})
	if err == nil {
		t.Fatal("uncached UID resolution unexpectedly succeeded")
	}
	if disposition.RequestID != 0 {
		t.Fatalf("pre-mutation failure retained stale disposition: %+v", disposition)
	}
}

func TestHistoryLimitValidation(t *testing.T) {
	client := newContactTestClient(t, &contactSender{})
	if _, err := client.GetFriendHistoryMessages(context.Background(), 1, 0, nil); err == nil {
		t.Fatal("accepted limit 0")
	}
	if _, err := client.GetGroupHistoryMessages(context.Background(), 1, 31, nil); err == nil {
		t.Fatal("accepted limit 31")
	}
}
