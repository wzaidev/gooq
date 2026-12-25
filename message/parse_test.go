package message

import (
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestParseGroupMessageMetadataReactionsAndRaw(t *testing.T) {
	reactionPayload := mustWire(t, schemas.MessageExtraGroupReactionExtraSchema, wire.Message{
		"body": wire.Message{"faceInfos": []wire.Message{
			{"faceId": "14", "type": int32(1), "count": int32(3), "isAdded": int32(1)},
			{"faceId": "", "type": int32(1), "count": int32(9)},
			{"faceId": "1f600", "type": int32(2), "count": int32(0)},
		}},
	})
	raw := commonMessageWithElements(pushMsgGroupMessage,
		wire.Message{"extraInfo": wire.Message{
			"nick": "Nick", "groupCard": "Card", "flags": int32(0b11000), "senderTitle": "Title",
		}},
		wire.Message{"generalFlags": wire.Message{"pbReserve": wire.Message{
			"levelInfo": wire.Message{"level": int32(42)},
		}}},
		wire.Message{"commonElem": wire.Message{"serviceType": int32(38), "pbElem": reactionPayload}},
		wire.Message{"commonElem": wire.Message{"serviceType": int32(38), "pbElem": []byte{0x80}}},
		wire.Message{"text": wire.Message{"textMsg": "hello"}},
	)
	parsed, err := ParseMessage(raw, ParseOptions{})
	if err != nil || parsed == nil {
		t.Fatalf("ParseMessage = %+v, %v", parsed, err)
	}
	if parsed.Scene != MessageSceneGroup || parsed.PeerUIN != 30003 || parsed.PeerUID != "peer" ||
		parsed.Sequence != 101 || parsed.ClientSequence != 202 || parsed.Timestamp != 1700000000 ||
		parsed.SenderUIN != 10001 || parsed.SenderUID != "sender" || parsed.Random != -55 || parsed.MessageUID != 900000000001 {
		t.Fatalf("group message fields = %+v", parsed)
	}
	if len(parsed.Segments) != 1 || parsed.Segments[0].(*IncomingText).Text != "hello" {
		t.Fatalf("group message segments = %#v", parsed.Segments)
	}
	if parsed.ExtraInfo == nil || parsed.ExtraInfo.Nick != "Nick" || parsed.ExtraInfo.GroupCard != "Card" ||
		parsed.ExtraInfo.Role != GroupMemberRoleOwner || parsed.ExtraInfo.SpecialTitle != "Title" || parsed.ExtraInfo.Level != 42 {
		t.Fatalf("extra info = %+v", parsed.ExtraInfo)
	}
	if len(parsed.Reactions) != 1 || parsed.Reactions[0] != (Reaction{FaceID: "14", Type: 1, Count: 3, IsAdded: true}) {
		t.Fatalf("reactions = %+v", parsed.Reactions)
	}
	copyOfRaw := parsed.RawMessage()
	childMessage(copyOfRaw, "contentHead")["sequence"] = int64(-1)
	if int64Field(childMessage(parsed.RawMessage(), "contentHead"), "sequence") != 101 {
		t.Fatal("RawMessage did not return an independent copy")
	}
	encoded, err := MarshalCommonMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	parsedBytes, err := ParseMessageBytes(encoded, ParseOptions{})
	if err != nil || parsedBytes == nil || len(parsedBytes.Segments) != 1 {
		t.Fatalf("ParseMessageBytes = %+v, %v", parsedBytes, err)
	}
}

func TestParseFriendSelfSendAndPrivateFile(t *testing.T) {
	raw := commonMessageWithElements(pushMsgFriendRecordMessage, makeMediaElement(t, 12, "voice", 0, 0, 4, 0, ""))
	routing := childMessage(raw, "routingHead")
	routing["fromUin"] = int64(500)
	routing["fromUid"] = "self"
	routing["toUin"] = int64(600)
	routing["toUid"] = "friend"
	parsed, err := ParseMessage(raw, ParseOptions{SelfUIN: 500})
	if err != nil || parsed == nil {
		t.Fatalf("friend self send = %+v, %v", parsed, err)
	}
	if parsed.Scene != MessageSceneFriend || parsed.PeerUIN != 600 || parsed.PeerUID != "friend" ||
		parsed.SenderUIN != 500 || parsed.Sequence != 202 || parsed.ClientSequence != 101 {
		t.Fatalf("friend mapping = %+v", parsed)
	}
	if len(parsed.Segments) != 1 || parsed.Segments[0].(*IncomingRecord).Duration != 4 {
		t.Fatalf("friend record = %#v", parsed.Segments)
	}

	privateFile := mustWire(t, schemas.MessageExtraPrivateFileExtraSchema, wire.Message{
		"notOnlineFile": wire.Message{
			"fileUuid": "private-id", "fileName": "private.zip", "fileSize": int64(456), "fileIdCrcMedia": "tri-hash",
		},
	})
	fileRaw := commonMessageWithElements(pushMsgFriendFileMessage)
	childMessage(fileRaw, "messageBody")["msgContent"] = privateFile
	fileMessage, err := ParseMessage(fileRaw, ParseOptions{})
	if err != nil || fileMessage == nil || len(fileMessage.Segments) != 1 {
		t.Fatalf("private file = %+v, %v", fileMessage, err)
	}
	file := fileMessage.Segments[0].(*IncomingFile)
	if file.FileID != "private-id" || file.FileName != "private.zip" || file.FileSize != 456 ||
		file.FileHash == nil || *file.FileHash != "tri-hash" || fileMessage.ExtraInfo != nil || len(fileMessage.Reactions) != 0 {
		t.Fatalf("private file model = %+v", file)
	}
}

func TestParseMessageIgnoresUnsupportedAndEmpty(t *testing.T) {
	unsupported := commonMessageWithElements(pushMsgTempMessage, wire.Message{"text": wire.Message{"textMsg": "temp"}})
	if parsed, err := ParseMessage(unsupported, ParseOptions{}); err != nil || parsed != nil {
		t.Fatalf("temp push = %+v, %v", parsed, err)
	}
	unknown := commonMessageWithElements(12345, wire.Message{"text": wire.Message{"textMsg": "unknown"}})
	if parsed, err := ParseMessage(unknown, ParseOptions{}); err != nil || parsed != nil {
		t.Fatalf("unknown push = %+v, %v", parsed, err)
	}
	empty := commonMessageWithElements(pushMsgGroupMessage)
	if parsed, err := ParseMessage(empty, ParseOptions{}); err != nil || parsed != nil {
		t.Fatalf("empty push = %+v, %v", parsed, err)
	}
}

func TestParseForwardedMessageSenderFallbackAndEmpty(t *testing.T) {
	raw := commonMessageWithElements(pushMsgFriendMessage, wire.Message{"text": wire.Message{"textMsg": "forwarded"}})
	childMessage(routingHeadForTest(raw), "commonC2C")["name"] = ""
	parsed, err := ParseForwardedMessage(raw, ParseOptions{})
	if err != nil || parsed == nil || parsed.SenderName != "Sender card" {
		t.Fatalf("group-card fallback = %+v, %v", parsed, err)
	}
	delete(childMessage(routingHeadForTest(raw), "group"), "groupCard")
	parsed, err = ParseForwardedMessage(raw, ParseOptions{})
	if err != nil || parsed == nil || parsed.SenderName != "QQ用户" {
		t.Fatalf("default sender fallback = %+v, %v", parsed, err)
	}
	empty := commonMessageWithElements(pushMsgFriendMessage)
	if parsed, err := ParseForwardedMessage(empty, ParseOptions{}); err != nil || parsed != nil {
		t.Fatalf("empty forwarded = %+v, %v", parsed, err)
	}
}

func routingHeadForTest(raw wire.Message) wire.Message { return childMessage(raw, "routingHead") }
