package file

import (
	"encoding/hex"
	"fmt"
	"strconv"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

var GetGroupFileDownloadUrl = NewGetGroupFileDownloadUrlService()
var GetPrivateFileDownloadUrl = NewGetPrivateFileDownloadUrlService()

func NewGetGroupFileDownloadUrlService() *service.FuncService[GetGroupFileDownloadUrlInput, string] {
	return service.NewOIDBService(0x6d6, 2, true, func(input GetGroupFileDownloadUrlInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x6D6ReqSchema, wire.Message{
			"uploadFile": wire.Message{},
			"downloadFile": wire.Message{
				"groupUin": input.GroupUin,
				"appId":    int32(7),
				"busId":    int32(102),
				"fileId":   input.FileId,
			},
			"deleteFile": wire.Message{},
			"renameFile": wire.Message{},
			"moveFile":   wire.Message{},
		})
	}, parseGetGroupFileDownloadUrl)
}

func parseGetGroupFileDownloadUrl(payload []byte) (string, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbOidb0x6D6RespSchema, payload)
	if err != nil {
		return "", fmt.Errorf("file: decode GetGroupFileDownloadUrl response: %w", err)
	}
	download := childMessage(response, "downloadFile")
	dns := stringValue(download, "downloadDns")
	path := hex.EncodeToString(bytesValue(download, "downloadUrl"))
	return "https://" + dns + "/ftn_handler/" + path + "/?fname=", nil
}

func NewGetPrivateFileDownloadUrlService() *service.FuncService[GetPrivateFileDownloadUrlInput, string] {
	return service.NewOIDBService(0xe37, 1200, true, func(input GetPrivateFileDownloadUrlInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0xE37ReqSchema, wire.Message{
			"subCommand": int32(1200),
			"seq":        int32(1),
			"downloadBody": wire.Message{
				"receiverUid": input.ReceiverUid,
				"fileUuid":    input.FileUuid,
				"type":        int32(2),
				"fileHash":    input.FileHash,
				"t2":          int32(0),
			},
			"uploadBody": wire.Message{},
			"field101":   int32(3),
			"field102":   int32(103),
			"field200":   int32(1),
			"field99999": []byte{0xc0, 0x85, 0x2c, 0x01},
		})
	}, parseGetPrivateFileDownloadUrl)
}

func parseGetPrivateFileDownloadUrl(payload []byte) (string, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbOidb0xE37RespSchema, payload)
	if err != nil {
		return "", fmt.Errorf("file: decode GetPrivateFileDownloadUrl response: %w", err)
	}
	result := childMessage(childMessage(response, "downloadBody"), "result")
	server := stringValue(result, "server")
	port := strconv.FormatInt(int64(int32Value(result, "port")), 10)
	path := stringValue(result, "url")
	return "http://" + server + ":" + port + path + "&isthumb=0", nil
}
