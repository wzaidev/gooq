package event

import (
	"context"
	"testing"

	protonschemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestMsgPushVoiceTranscribedEvent(t *testing.T) {
	payload := mustEventWire(t, protonschemas.PttTransPttTransPushSchema, wire.Message{
		"field1": int32(1),
		"item": wire.Message{
			"msgId": int64(12345), "senderUin": int64(67890), "uuid": "voice-file-uuid", "text": " transcribed text ",
		},
	})
	events, err := NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushEvent0x210, 61, payload))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	event, ok := events[0].(VoiceTranscribedEvent)
	if !ok || event.RequestID != 12345 || event.SenderUIN != 67890 ||
		event.FileID != "voice-file-uuid" || event.Text != " transcribed text " {
		t.Fatalf("event = %#v", events[0])
	}

	missingItem := mustEventWire(t, protonschemas.PttTransPttTransPushSchema, wire.Message{"field1": int32(1)})
	events, err = NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushEvent0x210, 61, missingItem))
	if err != nil || len(events) != 0 {
		t.Fatalf("missing item events = %#v, err = %v", events, err)
	}
	if _, err := NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushEvent0x210, 61, []byte{0xff, 0xff})); err == nil {
		t.Fatal("accepted malformed PttTransPush")
	}
}
