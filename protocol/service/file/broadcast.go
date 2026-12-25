package file

import (
	"fmt"
	mathrand "math/rand"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const CommandBroadcastPrivateFile = "MessageSvc.PbSendMsg"

const privateFileBroadcastLifetime int64 = 86400 * 7

var BroadcastGroupFile = NewBroadcastGroupFileService()
var BroadcastPrivateFile = NewBroadcastPrivateFileService()

func NewBroadcastGroupFileService() *service.FuncService[BroadcastGroupFileInput, service.NoOutput] {
	return newBroadcastGroupFileService(func() int32 { return int32(mathrand.Uint32()) })
}

func newBroadcastGroupFileService(random func() int32) *service.FuncService[BroadcastGroupFileInput, service.NoOutput] {
	// BroadcastGroupFile also ignores its inner response body, but unlike
	// PersistGroupFile its OIDB reserved flag is false.
	return service.NewNoOutputOIDBService(0x6d9, 4, false, func(input BroadcastGroupFileInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x6D9ReqSchema, wire.Message{
			"broadcastBody": wire.Message{
				"groupUin": input.GroupUin,
				"type":     int32(2),
				"info": wire.Message{
					"busiType": int32(102),
					"fileId":   input.FileId,
					"field3":   random(),
					"field5":   true,
				},
			},
		})
	})
}

func NewBroadcastPrivateFileService() *service.FuncService[BroadcastPrivateFileInput, BroadcastPrivateFileResult] {
	return newBroadcastPrivateFileService(
		func() int64 { return time.Now().Unix() },
		func() int64 { return int64(mathrand.Uint64()) },
		func() int32 { return int32(mathrand.Uint32()) },
	)
}

func newBroadcastPrivateFileService(now func() int64, nextSequence func() int64, nextRandom func() int32) *service.FuncService[BroadcastPrivateFileInput, BroadcastPrivateFileResult] {
	return service.NewService(CommandBroadcastPrivateFile, func(input BroadcastPrivateFileInput) ([]byte, error) {
		extra, err := wire.Marshal(acidifyschemas.MessageExtraPrivateFileExtraSchema, wire.Message{
			"notOnlineFile": wire.Message{
				"sig":            []byte{},
				"fileUuid":       input.FileId,
				"fileMd5":        input.FileMd510M,
				"fileName":       input.FileName,
				"fileSize":       input.FileSize,
				"note":           []byte{},
				"subCmd":         int32(1),
				"dangerLevel":    int32(0),
				"expireTime":     now() + privateFileBroadcastLifetime,
				"pbReserve":      []byte{},
				"fileIdCrcMedia": input.CrcMedia,
			},
		})
		if err != nil {
			return nil, fmt.Errorf("file: encode BroadcastPrivateFile extra: %w", err)
		}
		return wire.Marshal(acidifyschemas.MessageActionPbSendMsgReqSchema, wire.Message{
			"routingHead": wire.Message{
				"trans211": wire.Message{
					"toUin": input.FriendUin,
					"ccCmd": int32(4),
					"uid":   input.FriendUid,
				},
			},
			"contentHead": wire.Message{"pkgNum": int32(1)},
			"messageBody": wire.Message{
				"richText":          wire.Message{},
				"msgContent":        extra,
				"msgEncryptContent": []byte{},
			},
			// Kotlin draws a full-width random Long before a full-width random Int.
			"clientSequence": nextSequence(),
			"random":         nextRandom(),
		})
	}, parseBroadcastPrivateFile)
}

func parseBroadcastPrivateFile(payload []byte) (BroadcastPrivateFileResult, error) {
	response, err := wire.Unmarshal(acidifyschemas.MessageActionPbSendMsgRespSchema, payload)
	if err != nil {
		return BroadcastPrivateFileResult{}, fmt.Errorf("file: decode BroadcastPrivateFile response: %w", err)
	}
	return BroadcastPrivateFileResult{
		Result:   int32Value(response, "result"),
		ErrMsg:   stringValue(response, "errMsg"),
		SendTime: int64Value(response, "sendTime"),
		Sequence: int64Value(response, "clientSequence"),
	}, nil
}
