package event

import (
	"context"
	"encoding/binary"
	"testing"

	"github.com/wzaidev/gooq/message"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	"github.com/wzaidev/gooq/wire"
)

func TestMsgPushCommandAndGroupChatUsesMessageParserAndCache(t *testing.T) {
	cache := &fakeEventCache{}
	transformer := NewMsgPushTransformer(MsgPushOptions{SelfUIN: 20002, Cache: cache})
	if transformer.Command() != CommandMsgPush {
		t.Fatalf("command = %q", transformer.Command())
	}
	common := testCommonMessage(msgPushGroupMessage, 0, nil)
	common["messageBody"] = wire.Message{"richText": wire.Message{"elems": []wire.Message{
		{"text": wire.Message{"textMsg": "hello"}},
		{"extraInfo": wire.Message{
			"nick": "new nick", "groupCard": "new card", "flags": int32(0b10000), "senderTitle": "title",
		}},
		{"generalFlags": wire.Message{"pbReserve": wire.Message{"levelInfo": wire.Message{"level": int32(42)}}}},
	}}}
	events, err := transformer.Parse(context.Background(), testPushCommon(t, common))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	receive, ok := events[0].(MessageReceiveEvent)
	if !ok || receive.Message == nil {
		t.Fatalf("event = %#v", events[0])
	}
	msg := receive.Message
	if msg.Scene != message.MessageSceneGroup || msg.PeerUIN != 30003 || msg.SenderUIN != 10001 || msg.Sequence != 101 || msg.ClientSequence != 202 || msg.MessageUID != 900000000001 {
		t.Fatalf("message metadata = %+v", msg)
	}
	if len(msg.Segments) != 1 || msg.Segments[0].(*message.IncomingText).Text != "hello" {
		t.Fatalf("segments = %#v", msg.Segments)
	}
	if msg.ExtraInfo == nil || msg.ExtraInfo.Role != groupservice.GroupMemberRoleAdmin || msg.ExtraInfo.Level != 42 {
		t.Fatalf("extra info = %+v", msg.ExtraInfo)
	}
	if len(cache.memberPatches) != 1 {
		t.Fatalf("member patches = %#v", cache.memberPatches)
	}
	record := cache.memberPatches[0]
	if record.groupUIN != 30003 || record.memberUIN != 10001 || record.patch.Nickname == nil || *record.patch.Nickname != "new nick" ||
		record.patch.Card == nil || *record.patch.Card != "new card" || record.patch.Role == nil || *record.patch.Role != groupservice.GroupMemberRoleAdmin ||
		record.patch.SpecialTitle == nil || *record.patch.SpecialTitle != "title" || record.patch.Level == nil || *record.patch.Level != 42 ||
		record.patch.LastSpokeAt == nil || *record.patch.LastSpokeAt != 1700000000 {
		t.Fatalf("cache patch = %+v", record)
	}
}

func TestMsgPushGroupInvitationFromLightApp(t *testing.T) {
	payload := `{"app":"com.tencent.qun.invite","bizsrc":"qun.invite","meta":{"news":{"jumpUrl":"https://qun.qq.com/join?groupcode=34567&msgseq=876543"}}}`
	common := testCommonMessage(msgPushFriendMessage, 0, nil)
	common["messageBody"] = wire.Message{"richText": wire.Message{"elems": []wire.Message{
		{"lightAppElem": wire.Message{"bytesData": testLightApp(t, payload)}},
		{"text": wire.Message{"textMsg": "compatibility"}},
	}}}
	events, err := NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPushCommon(t, common))
	if err != nil || len(events) != 2 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	invitation, ok := events[1].(GroupInvitationEvent)
	if !ok || invitation.GroupUIN != 34567 || invitation.InvitationSeq != 876543 || invitation.InitiatorUIN != 10001 || invitation.InitiatorUID != "u_sender" {
		t.Fatalf("invitation = %#v", events[1])
	}
}

func TestMsgPushLightAppUnknownAndMalformedBranches(t *testing.T) {
	for _, test := range []struct {
		name    string
		payload string
		count   int
		wantErr bool
	}{
		{name: "other app", payload: `{"app":"com.example.other","bizsrc":"qun.invite"}`, count: 1},
		{name: "wrong bizsrc", payload: `{"app":"com.tencent.qun.invite","bizsrc":"other"}`, count: 1},
		{name: "missing query", payload: `{"app":"com.tencent.qun.invite","bizsrc":"qun.invite","meta":{"news":{"jumpUrl":"https://x.test/"}}}`, count: 1},
		{name: "bad sequence", payload: `{"app":"com.tencent.qun.invite","bizsrc":"qun.invite","meta":{"news":{"jumpUrl":"https://x.test/?groupcode=1&msgseq=no"}}}`, wantErr: true},
		{name: "bad shape", payload: `{"app":"com.tencent.qun.invite","bizsrc":"qun.invite","meta":7}`, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			common := testCommonMessage(msgPushFriendMessage, 0, nil)
			common["messageBody"] = wire.Message{"richText": wire.Message{"elems": []wire.Message{
				{"lightAppElem": wire.Message{"bytesData": testLightApp(t, test.payload)}},
			}}}
			events, err := NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPushCommon(t, common))
			if (err != nil) != test.wantErr || len(events) != test.count {
				t.Fatalf("events = %#v, err = %v", events, err)
			}
		})
	}
}

func TestMsgPushFriendAndGroupFileSideEvents(t *testing.T) {
	t.Run("friend self file", func(t *testing.T) {
		content := mustEventWire(t, schemas.MessageExtraPrivateFileExtraSchema, wire.Message{
			"notOnlineFile": wire.Message{
				"fileUuid": "private-id", "fileName": "notes.txt", "fileSize": int64(1234), "fileIdCrcMedia": "trisha1",
			},
		})
		common := testCommonMessage(msgPushFriendFileMessage, 0, content)
		common["routingHead"].(wire.Message)["fromUin"] = int64(20002)
		events, err := NewMsgPushTransformer(MsgPushOptions{SelfUIN: 20002}).Parse(context.Background(), testPushCommon(t, common))
		if err != nil || len(events) != 2 {
			t.Fatalf("events = %#v, err = %v", events, err)
		}
		upload := events[1].(FriendFileUploadEvent)
		if upload.UserUIN != 20002 || upload.UserUID != "u_sender" || !upload.IsSelf || upload.FileID != "private-id" || upload.FileName != "notes.txt" || upload.FileSize != 1234 || upload.FileHash != "trisha1" {
			t.Fatalf("friend upload = %+v", upload)
		}
	})

	t.Run("group file", func(t *testing.T) {
		extra := mustEventWire(t, schemas.MessageExtraGroupFileExtraSchema, wire.Message{
			"inner": wire.Message{"info": wire.Message{"fileId": "group-id", "fileName": "report.pdf", "fileSize": int64(987654321)}},
		})
		payload := []byte{1, 0, 0}
		binary.BigEndian.PutUint16(payload[1:], uint16(len(extra)))
		payload = append(payload, extra...)
		common := testCommonMessage(msgPushGroupMessage, 0, nil)
		common["messageBody"] = wire.Message{"richText": wire.Message{"elems": []wire.Message{
			{"transElemInfo": wire.Message{"elemType": int32(24), "elemValue": payload}},
		}}}
		events, err := NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPushCommon(t, common))
		if err != nil || len(events) != 2 {
			t.Fatalf("events = %#v, err = %v", events, err)
		}
		upload := events[1].(GroupFileUploadEvent)
		if upload.GroupUIN != 30003 || upload.UserUIN != 10001 || upload.UserUID != "u_sender" || upload.FileID != "group-id" || upload.FileName != "report.pdf" || upload.FileSize != 987654321 {
			t.Fatalf("group upload = %+v", upload)
		}
	})
}

func TestMsgPushFriendRecordMessage(t *testing.T) {
	common := testCommonMessage(msgPushFriendRecordMessage, 0, nil)
	common["messageBody"] = wire.Message{"richText": wire.Message{"elems": []wire.Message{
		{"text": wire.Message{"textMsg": "record compatibility"}},
	}}}
	events, err := NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPushCommon(t, common))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	receive := events[0].(MessageReceiveEvent)
	if receive.Message.Scene != message.MessageSceneFriend || len(receive.Message.Segments) != 1 || receive.Message.Segments[0].(*message.IncomingText).Text != "record compatibility" {
		t.Fatalf("friend record message = %+v", receive.Message)
	}
}

func TestMsgPushChatWithNoSupportedSegmentsIsIgnored(t *testing.T) {
	common := testCommonMessage(msgPushGroupMessage, 0, nil)
	common["messageBody"] = wire.Message{"richText": wire.Message{"elems": []wire.Message{}}}
	events, err := NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPushCommon(t, common))
	if err != nil || events != nil {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
}
