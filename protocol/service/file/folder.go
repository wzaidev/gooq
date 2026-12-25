package file

import (
	"fmt"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

var CreateGroupFolder = NewCreateGroupFolderService()
var RenameGroupFolder = NewRenameGroupFolderService()
var DeleteGroupFolder = NewDeleteGroupFolderService()

func NewCreateGroupFolderService() *service.FuncService[CreateGroupFolderInput, CreateGroupFolderResult] {
	return service.NewOIDBService(0x6d7, 0, true, func(input CreateGroupFolderInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x6D7ReqSchema, wire.Message{
			"createFolder": wire.Message{
				"groupUin":      input.GroupUin,
				"rootDirectory": RootFolderId,
				"folderName":    input.FolderName,
			},
			"deleteFolder": wire.Message{},
			"renameFolder": wire.Message{},
		})
	}, parseCreateGroupFolder)
}

func parseCreateGroupFolder(payload []byte) (CreateGroupFolderResult, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbOidb0x6D7RespSchema, payload)
	if err != nil {
		return CreateGroupFolderResult{}, fmt.Errorf("file: decode CreateGroupFolder response: %w", err)
	}
	create := childMessage(response, "createFolder")
	if err := service.CheckRetCode("CreateGroupFolder", int32Value(create, "retCode"), stringValue(create, "retMsg")); err != nil {
		return CreateGroupFolderResult{}, err
	}
	return CreateGroupFolderResult{FolderId: stringValue(create, "folderId")}, nil
}

func NewRenameGroupFolderService() *service.FuncService[RenameGroupFolderInput, service.NoOutput] {
	return service.NewOIDBService(0x6d7, 2, true, func(input RenameGroupFolderInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x6D7ReqSchema, wire.Message{
			"createFolder": wire.Message{},
			"deleteFolder": wire.Message{},
			"renameFolder": wire.Message{
				"groupUin":      input.GroupUin,
				"folderId":      input.FolderId,
				"newFolderName": input.NewFolderName,
			},
		})
	}, parseRenameGroupFolder)
}

func parseRenameGroupFolder(payload []byte) (service.NoOutput, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbOidb0x6D7RespSchema, payload)
	if err != nil {
		return service.NoOutput{}, fmt.Errorf("file: decode RenameGroupFolder response: %w", err)
	}
	rename := childMessage(response, "renameFolder")
	if err := service.CheckRetCode("RenameGroupFolder", int32Value(rename, "retCode"), stringValue(rename, "retMsg")); err != nil {
		return service.NoOutput{}, err
	}
	return service.NoOutput{}, nil
}

func NewDeleteGroupFolderService() *service.FuncService[DeleteGroupFolderInput, service.NoOutput] {
	return service.NewOIDBService(0x6d7, 1, true, func(input DeleteGroupFolderInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x6D7ReqSchema, wire.Message{
			"createFolder": wire.Message{},
			"deleteFolder": wire.Message{
				"groupUin": input.GroupUin,
				"folderId": input.FolderId,
			},
			"renameFolder": wire.Message{},
		})
	}, parseDeleteGroupFolder)
}

func parseDeleteGroupFolder(payload []byte) (service.NoOutput, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbOidb0x6D7RespSchema, payload)
	if err != nil {
		return service.NoOutput{}, fmt.Errorf("file: decode DeleteGroupFolder response: %w", err)
	}
	remove := childMessage(response, "deleteFolder")
	if err := service.CheckRetCode("DeleteGroupFolder", int32Value(remove, "retCode"), stringValue(remove, "retMsg")); err != nil {
		return service.NoOutput{}, err
	}
	return service.NoOutput{}, nil
}
