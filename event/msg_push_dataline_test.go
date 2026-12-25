package event

import (
	"context"
	"testing"

	"github.com/wzaidev/gooq/message"
	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestMsgPushDatalineMessageEvent(t *testing.T) {
	body := mustEventWire(t, schemas.MessageExtraDatalineMsgBodySchema, wire.Message{
		"subCmd": int32(4),
		"msgHeader": wire.Message{
			"srcAppId": int32(1001), "srcInstId": int32(1), "dstAppId": int32(1), "dstInstId": int32(1),
			"srcTerType": int32(3), "dstTerType": int32(1),
		},
		"genericSubCmd": wire.Message{
			"sessionId": int64(42), "size": int32(1), "index": int32(0), "type": int32(1),
			"textMsg": wire.Message{"items": []wire.Message{
				{"text": []byte("hi ")}, {"text": []byte{0x14, 0x0a}}, {"text": []byte("there")},
			}},
		},
	})
	common := testCommonMessage(msgPushFriendFileMessage, 0, body)
	common["contentHead"].(wire.Message)["c2CCommand"] = int32(7)
	datalineContext := datalinemodel.NewDatalineContext()
	transformer := NewMsgPushTransformer(MsgPushOptions{
		DatalineContext: datalineContext, DatalineSelfDevice: datalinemodel.DatalineDeviceTypePC,
		ParseOptions: message.ParseOptions{FaceDetails: map[string]message.BotFaceDetail{"10": {QDes: "/smile"}}},
	})
	events, err := transformer.Parse(context.Background(), testPushCommon(t, common))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	event, ok := events[0].(DatalineMessageReceivedEvent)
	if !ok || event.Message == nil {
		t.Fatalf("event = %#v", events[0])
	}
	msg := event.Message
	if msg.PeerDevice != datalinemodel.DatalineDeviceTypePad || msg.PeerUID != datalinemodel.DatalineDeviceTypePad.VirtualUID() ||
		msg.IsSelfSend || msg.SubCmd != 4 || msg.SessionID != 42 || msg.Sequence != 202 || msg.ClientSequence != 101 ||
		msg.Timestamp != 1700000000 || msg.Random != -55 || msg.MessageUID != 900000000001 {
		t.Fatalf("dataline message = %+v", msg)
	}
	if len(msg.Segments) != 3 {
		t.Fatalf("segments = %#v", msg.Segments)
	}
	if msg.Segments[0].(*message.IncomingText).Text != "hi " ||
		msg.Segments[1].(*message.IncomingFace).FaceID != 10 ||
		msg.Segments[1].(*message.IncomingFace).Summary != "/smile" ||
		msg.Segments[2].(*message.IncomingText).Text != "there" {
		t.Fatalf("segments = %#v", msg.Segments)
	}

	// Malformed dataline 529/7 must not fall through to the private-file decoder.
	malformed := testCommonMessage(msgPushFriendFileMessage, 0, []byte{0xff, 0xff})
	malformed["contentHead"].(wire.Message)["c2CCommand"] = int32(7)
	events, err = transformer.Parse(context.Background(), testPushCommon(t, malformed))
	if err != nil || len(events) != 0 {
		t.Fatalf("malformed events = %#v, err = %v", events, err)
	}
}
