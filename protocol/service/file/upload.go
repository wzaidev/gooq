package file

import (
	"fmt"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

var UploadGroupFile = NewUploadGroupFileService()
var UploadPrivateFile = NewUploadPrivateFileService()

func NewUploadGroupFileService() *service.FuncService[UploadGroupFileInput, UploadGroupFileResult] {
	return service.NewOIDBService(0x6d6, 0, true, func(input UploadGroupFileInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x6D6ReqSchema, wire.Message{
			"uploadFile": wire.Message{
				"groupUin":       input.GroupUin,
				"appId":          int32(7),
				"busId":          int32(102),
				"entrance":       int32(6),
				"parentFolderId": input.ParentFolderId,
				"fileName":       input.FileName,
				"localPath":      "/" + input.FileName,
				"fileSize":       input.FileSize,
				"sha":            input.FileSha1,
				"sha3":           input.FileTriSha1,
				"md5":            input.FileMd5,
			},
			"downloadFile": wire.Message{},
			"deleteFile":   wire.Message{},
			"renameFile":   wire.Message{},
			"moveFile":     wire.Message{},
		})
	}, parseUploadGroupFile)
}

func parseUploadGroupFile(payload []byte) (UploadGroupFileResult, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbOidb0x6D6RespSchema, payload)
	if err != nil {
		return UploadGroupFileResult{}, fmt.Errorf("file: decode UploadGroupFile response: %w", err)
	}
	upload := childMessage(response, "uploadFile")
	if err := service.CheckRetCode("UploadGroupFile", int32Value(upload, "retCode"), stringValue(upload, "retMsg")); err != nil {
		return UploadGroupFileResult{}, err
	}
	return UploadGroupFileResult{
		FileExist:  boolValue(upload, "fileExist"),
		FileId:     stringValue(upload, "fileId"),
		FileKey:    bytesValue(upload, "fileKey"),
		CheckKey:   bytesValue(upload, "checkKey"),
		UploadIp:   stringValue(upload, "uploadIp"),
		UploadPort: int32Value(upload, "uploadPort"),
	}, nil
}

func NewUploadPrivateFileService() *service.FuncService[UploadPrivateFileInput, UploadPrivateFileResult] {
	// UploadPrivateFile is the one 0xe37 operation that leaves reserved=false.
	return service.NewOIDBService(0xe37, 1700, false, func(input UploadPrivateFileInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0xE37ReqSchema, wire.Message{
			"subCommand":   int32(1700),
			"seq":          int32(0),
			"downloadBody": wire.Message{},
			"uploadBody": wire.Message{
				"senderUid":      input.SenderUid,
				"receiverUid":    input.ReceiverUid,
				"fileSize":       input.FileSize,
				"fileName":       input.FileName,
				"md510MCheckSum": input.Md510M,
				"sha1CheckSum":   input.FileSha1,
				"localPath":      "/",
				"md5CheckSum":    input.FileMd5,
				"sha3CheckSum":   input.FileTriSha1,
			},
			"field101":   int32(3),
			"field102":   int32(1),
			"field200":   int32(1),
			"field99999": []byte{},
		})
	}, parseUploadPrivateFile)
}

func parseUploadPrivateFile(payload []byte) (UploadPrivateFileResult, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbOidb0xE37RespSchema, payload)
	if err != nil {
		return UploadPrivateFileResult{}, fmt.Errorf("file: decode UploadPrivateFile response: %w", err)
	}
	upload := childMessage(response, "uploadBody")
	if err := service.CheckRetCode("UploadPrivateFile", int32Value(upload, "retCode"), stringValue(upload, "retMsg")); err != nil {
		return UploadPrivateFileResult{}, err
	}
	rawAddresses := childMessages(upload, "rtpMediaPlatformUploadAddress")
	addresses := make([]FileUploadAddress, 0, len(rawAddresses))
	for _, address := range rawAddresses {
		ip := uint32(int32Value(address, "inIP"))
		addresses = append(addresses, FileUploadAddress{
			Ip:   fmt.Sprintf("%d.%d.%d.%d", ip&0xff, (ip>>8)&0xff, (ip>>16)&0xff, (ip>>24)&0xff),
			Port: int32Value(address, "inPort"),
		})
	}
	return UploadPrivateFileResult{
		FileExist:    boolValue(upload, "boolFileExist"),
		FileId:       stringValue(upload, "uuid"),
		UploadKey:    bytesValue(upload, "mediaPlatformUploadKey"),
		IpAndPorts:   addresses,
		FileCrcMedia: stringValue(upload, "fileIdCrc"),
	}, nil
}
