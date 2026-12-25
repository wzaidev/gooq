package message

import (
	"errors"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

func TestVoiceTranscriptionServicesRoundTrip(t *testing.T) {
	md5 := "0123456789abcdef0123456789abcdef"
	group := TranscribeGroupVoice(TranscribeGroupVoiceRequest{
		MsgID: 11, SenderUIN: 10001, GroupUIN: 20002, FileID: 3, MD5: md5, Duration: 4, Size: 5, Format: 1, UUID: "voice-uuid",
	})
	encoded, err := group.Build(TranscribeGroupVoiceRequest{})
	if err != nil {
		t.Fatal(err)
	}
	request, err := wire.Unmarshal(proton.PttTransPttTransReqSchema, encoded)
	if err != nil {
		t.Fatal(err)
	}
	if got := Uint32Value(request, "type"); got != 1 {
		t.Fatalf("type = %d", got)
	}
	nested := MessageValue(request, "groupItem")
	if nested == nil || nested["groupUin"] != uint64(20002) || nested["md5"] != md5 || nested["uuid"] != "voice-uuid" {
		t.Fatalf("group request = %#v", nested)
	}
	response, _ := wire.Marshal(proton.PttTransPttTransRespSchema, wire.Message{
		"type": uint32(1), "groupResult": wire.Message{"errCode": uint32(0), "text": "hello"},
	})
	text, err := group.Parse(response)
	if err != nil || text != "hello" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	errorResponse, _ := wire.Marshal(proton.PttTransPttTransRespSchema, wire.Message{
		"groupResult": wire.Message{"errCode": uint32(9)},
	})
	_, err = group.Parse(errorResponse)
	var serviceErr *service.ServiceException
	if !errors.As(err, &serviceErr) || serviceErr.RetCode != 9 {
		t.Fatalf("service error = %#v %v", serviceErr, err)
	}

	friend := TranscribeFriendVoice(TranscribeFriendVoiceRequest{
		MsgID: 12, SenderUIN: 10001, ReceiverUIN: 10002, UUID: "friend-uuid", Duration: 3, Size: 4, Format: 1, MD5: md5,
	})
	encoded, err = friend.Build(TranscribeFriendVoiceRequest{})
	if err != nil {
		t.Fatal(err)
	}
	request, _ = wire.Unmarshal(proton.PttTransPttTransReqSchema, encoded)
	if got := Uint32Value(request, "type"); got != 2 {
		t.Fatalf("type = %d", got)
	}
	if nested := MessageValue(request, "c2cItem"); nested == nil || nested["receiverUin"] != uint64(10002) || nested["uuid"] != "friend-uuid" {
		t.Fatalf("c2c request = %#v", nested)
	}
	response, _ = wire.Marshal(proton.PttTransPttTransRespSchema, wire.Message{
		"c2cResult": wire.Message{"errCode": uint32(0), "text": "world"},
	})
	text, err = friend.Parse(response)
	if err != nil || text != "world" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	if _, err := TranscribeGroupVoice(TranscribeGroupVoiceRequest{}).Build(TranscribeGroupVoiceRequest{}); err == nil {
		t.Fatal("invalid MD5 accepted")
	}
}

func MessageValue(message wire.Message, key string) wire.Message {
	value, _ := message[key].(wire.Message)
	return value
}

func Uint32Value(message wire.Message, key string) uint32 {
	value, _ := message[key].(uint32)
	return value
}
