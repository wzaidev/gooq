package file

import (
	"fmt"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

var RenameGroupFile = NewRenameGroupFileService()
var MoveGroupFile = NewMoveGroupFileService()
var DeleteGroupFile = NewDeleteGroupFileService()
var PersistGroupFile = NewPersistGroupFileService()

func NewRenameGroupFileService() *service.FuncService[RenameGroupFileInput, service.NoOutput] {
	return service.NewOIDBService(0x6d6, 4, true, func(input RenameGroupFileInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x6D6ReqSchema, wire.Message{
			"uploadFile":   wire.Message{},
			"downloadFile": wire.Message{},
			"deleteFile":   wire.Message{},
			"renameFile": wire.Message{
				"groupUin":       input.GroupUin,
				"appId":          int32(7),
				"busId":          int32(102),
				"fileId":         input.FileId,
				"parentFolderId": input.ParentFolderId,
				"newFileName":    input.NewFileName,
			},
			"moveFile": wire.Message{},
		})
	}, parseRenameGroupFile)
}

func parseRenameGroupFile(payload []byte) (service.NoOutput, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbOidb0x6D6RespSchema, payload)
	if err != nil {
		return service.NoOutput{}, fmt.Errorf("file: decode RenameGroupFile response: %w", err)
	}
	rename := childMessage(response, "renameFile")
	if err := service.CheckRetCode("RenameGroupFile", int32Value(rename, "retCode"), stringValue(rename, "retMsg")); err != nil {
		return service.NoOutput{}, err
	}
	return service.NoOutput{}, nil
}

func NewMoveGroupFileService() *service.FuncService[MoveGroupFileInput, service.NoOutput] {
	return service.NewOIDBService(0x6d6, 5, true, func(input MoveGroupFileInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x6D6ReqSchema, wire.Message{
			"uploadFile":   wire.Message{},
			"downloadFile": wire.Message{},
			"deleteFile":   wire.Message{},
			"renameFile":   wire.Message{},
			"moveFile": wire.Message{
				"groupUin":       input.GroupUin,
				"appId":          int32(7),
				"busId":          int32(102),
				"fileId":         input.FileId,
				"parentFolderId": input.ParentFolderId,
				"destFolderId":   input.TargetFolderId,
			},
		})
	}, parseMoveGroupFile)
}

func parseMoveGroupFile(payload []byte) (service.NoOutput, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbOidb0x6D6RespSchema, payload)
	if err != nil {
		return service.NoOutput{}, fmt.Errorf("file: decode MoveGroupFile response: %w", err)
	}
	move := childMessage(response, "moveFile")
	if err := service.CheckRetCode("MoveGroupFile", int32Value(move, "retCode"), stringValue(move, "retMsg")); err != nil {
		return service.NoOutput{}, err
	}
	return service.NoOutput{}, nil
}

func NewDeleteGroupFileService() *service.FuncService[DeleteGroupFileInput, service.NoOutput] {
	return service.NewOIDBService(0x6d6, 3, true, func(input DeleteGroupFileInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x6D6ReqSchema, wire.Message{
			"uploadFile":   wire.Message{},
			"downloadFile": wire.Message{},
			"deleteFile": wire.Message{
				"groupUin":       input.GroupUin,
				"appId":          int32(7),
				"busId":          int32(102),
				"parentFolderId": RootFolderId,
				"fileId":         input.FileId,
			},
			"renameFile": wire.Message{},
			"moveFile":   wire.Message{},
		})
	}, parseDeleteGroupFile)
}

func parseDeleteGroupFile(payload []byte) (service.NoOutput, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbOidb0x6D6RespSchema, payload)
	if err != nil {
		return service.NoOutput{}, fmt.Errorf("file: decode DeleteGroupFile response: %w", err)
	}
	remove := childMessage(response, "deleteFile")
	if err := service.CheckRetCode("DeleteGroupFile", int32Value(remove, "retCode"), stringValue(remove, "retMsg")); err != nil {
		return service.NoOutput{}, err
	}
	return service.NoOutput{}, nil
}

func NewPersistGroupFileService() *service.FuncService[PersistGroupFileInput, service.NoOutput] {
	// PersistGroupFile is a NoOutputOidbService: only the OIDB envelope result
	// is checked and the inner body is intentionally ignored.
	return service.NewNoOutputOIDBService(0x6d9, 0, true, func(input PersistGroupFileInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x6D9ReqSchema, wire.Message{
			"persistBody": wire.Message{
				"groupUin": input.GroupUin,
				"busiType": int32(102),
				"fileId":   input.FileId,
			},
		})
	})
}
