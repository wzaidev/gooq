package event

import (
	"context"
	"reflect"
	"testing"

	"github.com/wzaidev/gooq/message"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

type snapshotIdentityResolver struct {
	*fakeIdentityResolver
	selfUIN     int64
	faceDetails map[string]message.BotFaceDetail
}

func (r *snapshotIdentityResolver) SelfUIN() int64 { return r.selfUIN }

func (r *snapshotIdentityResolver) FaceDetails() map[string]message.BotFaceDetail {
	return r.faceDetails
}

func TestMsgPushReadsCurrentSessionUIN(t *testing.T) {
	resolver := &snapshotIdentityResolver{
		fakeIdentityResolver: &fakeIdentityResolver{uidByUIN: map[int64]string{10001: "u_sender"}},
		faceDetails:          map[string]message.BotFaceDetail{},
	}
	transformer := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver})
	common := testCommonMessage(msgPushFriendMessage, 0, nil)
	routing := common["routingHead"].(wire.Message)
	routing["fromUin"] = int64(70001)
	routing["toUin"] = int64(70002)
	common["messageBody"] = wire.Message{"richText": wire.Message{"elems": []wire.Message{
		{"text": wire.Message{"textMsg": "hello"}},
	}}}
	payload := testPushCommon(t, common)

	parsePeer := func() int64 {
		t.Helper()
		events, err := transformer.Parse(context.Background(), payload)
		if err != nil || len(events) != 1 {
			t.Fatalf("events = %#v, err = %v", events, err)
		}
		return events[0].(MessageReceiveEvent).Message.PeerUIN
	}
	if got := parsePeer(); got != 70001 {
		t.Fatalf("peer before login identity = %d, want sender 70001", got)
	}

	// A cold QR login installs the UIN after the transformer has been built.
	resolver.selfUIN = 70001
	if got := parsePeer(); got != 70002 {
		t.Fatalf("peer after login identity = %d, want recipient 70002", got)
	}

	fileContent := mustEventWire(t, schemas.MessageExtraPrivateFileExtraSchema, wire.Message{
		"notOnlineFile": wire.Message{
			"fileUuid": "private-id", "fileName": "notes.txt", "fileSize": int64(1234), "fileIdCrcMedia": "hash",
		},
	})
	fileCommon := testCommonMessage(msgPushFriendFileMessage, 0, fileContent)
	fileCommon["routingHead"].(wire.Message)["fromUin"] = int64(70001)
	events, err := transformer.Parse(context.Background(), testPushCommon(t, fileCommon))
	if err != nil || len(events) != 2 {
		t.Fatalf("file events = %#v, err = %v", events, err)
	}
	if upload := events[1].(FriendFileUploadEvent); !upload.IsSelf {
		t.Fatalf("self file upload = %+v", upload)
	}

	nudgeContent := mustEventWire(t, schemas.MessageExtraGeneralGrayTipSchema, wire.Message{
		"bizType": int32(12),
		"templateParams": []wire.Message{
			{"key": "uin_str1", "value": "70001"},
			{"key": "uin_str2", "value": "10001"},
			{"key": "alt_str1", "value": "poked"},
		},
	})
	events, err = transformer.Parse(context.Background(), testPush(t, msgPushEvent0x210, 290, nudgeContent))
	if err != nil || len(events) != 1 {
		t.Fatalf("nudge events = %#v, err = %v", events, err)
	}
	nudge := events[0].(FriendNudgeEvent)
	if !nudge.IsSelfSend || nudge.IsSelfReceive {
		t.Fatalf("nudge direction = %+v", nudge)
	}
}

func TestMsgPushReadsRefreshedFaceDetails(t *testing.T) {
	resolver := &snapshotIdentityResolver{
		fakeIdentityResolver: &fakeIdentityResolver{},
		faceDetails:          map[string]message.BotFaceDetail{},
	}
	smallPayload := mustEventWire(t, schemas.MessageExtraQSmallFaceExtraSchema, wire.Message{
		"faceId": int32(260), "text": "/fallback", "compatText": "/fallback",
	})
	bigPayload := mustEventWire(t, schemas.MessageExtraQBigFaceExtraSchema, wire.Message{
		"faceId": int32(5), "preview": "/big fallback",
	})
	common := testCommonMessage(msgPushGroupMessage, 0, nil)
	common["messageBody"] = wire.Message{"richText": wire.Message{"elems": []wire.Message{
		{"face": wire.Message{"index": int32(14)}},
		{"commonElem": wire.Message{"serviceType": int32(33), "pbElem": smallPayload}},
		{"commonElem": wire.Message{"serviceType": int32(37), "pbElem": bigPayload}},
		{"text": wire.Message{"textMsg": "compatibility"}},
		{"text": wire.Message{"textMsg": "after"}},
	}}}
	transformer := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver})
	payload := testPushCommon(t, common)

	parseSummaries := func() []string {
		t.Helper()
		events, err := transformer.Parse(context.Background(), payload)
		if err != nil || len(events) != 1 {
			t.Fatalf("events = %#v, err = %v", events, err)
		}
		segments := events[0].(MessageReceiveEvent).Message.Segments
		if len(segments) != 4 {
			t.Fatalf("segments = %#v", segments)
		}
		summaries := make([]string, 4)
		for index := 0; index < 3; index++ {
			face, ok := segments[index].(*message.IncomingFace)
			if !ok {
				t.Fatalf("segment %d has type %T", index, segments[index])
			}
			summaries[index] = face.Summary
		}
		summaries[3] = segments[3].(*message.IncomingText).Text
		return summaries
	}

	if got, want := parseSummaries(), []string{"[表情]", "[fallback]", "[big fallback]", "after"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("initial summaries = %#v, want %#v", got, want)
	}
	// RefreshFaceDetailsMap replaces the map instead of mutating the old snapshot.
	resolver.faceDetails = map[string]message.BotFaceDetail{
		"14": {QDes: "/微笑"}, "260": {QDes: "/偷看"}, "5": {QDes: "/超级"},
	}
	if got, want := parseSummaries(), []string{"[微笑]", "[偷看]", "[超级]", "after"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("refreshed summaries = %#v, want %#v", got, want)
	}
}
