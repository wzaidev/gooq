package message

import (
	"encoding/hex"
	"fmt"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const (
	CommandTranscribeGroupVoice  = "pttTrans.TransGroupPttReq"
	CommandTranscribeFriendVoice = "pttTrans.TransC2CPttReq"
)

type TranscribeGroupVoiceRequest struct {
	MsgID     int64
	SenderUIN int64
	GroupUIN  int64
	FileID    uint32
	MD5       string
	Duration  int32
	Size      uint64
	Format    int32
	UUID      string
}

type TranscribeFriendVoiceRequest struct {
	MsgID       int64
	SenderUIN   int64
	ReceiverUIN int64
	UUID        string
	Duration    int32
	Size        uint64
	Format      int32
	MD5         string
}

func validateVoiceMD5(md5 string) error {
	decoded, err := hex.DecodeString(md5)
	if err != nil || len(decoded) != 16 {
		return fmt.Errorf("invalid recording MD5")
	}
	return nil
}

func TranscribeGroupVoice(request TranscribeGroupVoiceRequest) *service.FuncService[TranscribeGroupVoiceRequest, string] {
	return service.NewService(CommandTranscribeGroupVoice, func(TranscribeGroupVoiceRequest) ([]byte, error) {
		if err := validateVoiceMD5(request.MD5); err != nil {
			return nil, err
		}
		return encodeVoiceTranscriptionGroupRequest(request)
	}, parseGroupVoiceTranscription)
}

func encodeVoiceTranscriptionGroupRequest(request TranscribeGroupVoiceRequest) ([]byte, error) {
	return wire.Marshal(proton.PttTransPttTransReqSchema, wire.Message{
		"type": uint32(1),
		"groupItem": wire.Message{
			"msgId": uint64(request.MsgID), "senderUin": uint64(request.SenderUIN),
			"groupUin": uint64(request.GroupUIN), "fileId": request.FileID,
			"md5": request.MD5, "duration": uint32(request.Duration),
			"size": uint32(request.Size), "format": uint32(request.Format), "uuid": request.UUID,
		},
	})
}

func encodeVoiceTranscriptionFriendRequest(request TranscribeFriendVoiceRequest) ([]byte, error) {
	return wire.Marshal(proton.PttTransPttTransReqSchema, wire.Message{
		"type": uint32(2),
		"c2cItem": wire.Message{
			"msgId": uint64(request.MsgID), "senderUin": uint64(request.SenderUIN),
			"receiverUin": uint64(request.ReceiverUIN), "uuid": request.UUID,
			"duration": uint32(request.Duration), "size": uint32(request.Size),
			"format": uint32(request.Format), "md5": request.MD5,
		},
	})
}

func TranscribeFriendVoice(request TranscribeFriendVoiceRequest) *service.FuncService[TranscribeFriendVoiceRequest, string] {
	return service.NewService(CommandTranscribeFriendVoice, func(TranscribeFriendVoiceRequest) ([]byte, error) {
		if err := validateVoiceMD5(request.MD5); err != nil {
			return nil, err
		}
		return encodeVoiceTranscriptionFriendRequest(request)
	}, parseFriendVoiceTranscription)
}

func decodeVoiceTranscription(payload []byte, group bool) (string, error) {
	response, err := wire.Unmarshal(proton.PttTransPttTransRespSchema, payload)
	if err != nil {
		return "", err
	}
	result := response
	rawField := "groupResult"
	command := CommandTranscribeGroupVoice
	if !group {
		rawField = "c2cResult"
		command = CommandTranscribeFriendVoice
	}
	if nested, ok := result[rawField].(wire.Message); ok {
		result = nested
	} else {
		result = wire.Message{}
	}
	code, _ := result["errCode"].(uint32)
	if code != 0 {
		return "", &service.ServiceException{Cmd: command, RetCode: int32(code), Extra: "Voice transcription failed"}
	}
	text, _ := result["text"].(string)
	return text, nil
}

func parseGroupVoiceTranscription(payload []byte) (string, error) {
	return decodeVoiceTranscription(payload, true)
}

func parseFriendVoiceTranscription(payload []byte) (string, error) {
	return decodeVoiceTranscription(payload, false)
}
