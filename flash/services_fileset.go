package flash

import (
	"errors"
	"fmt"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

var (
	ApplyFileset     = NewApplyFilesetService()
	CommitFile       = NewCommitFileService()
	CompleteFileset  = NewCompleteFilesetService()
	SetFilesetStatus = NewSetFilesetStatusService()
	DeleteFile       = NewDeleteFileService()
	RenameFile       = NewRenameFileService()
	ListFilesets     = NewListFilesetsService()
	GetFilesetDetail = NewGetFilesetDetailService()
	SendFlash        = NewSendFlashService()
)

func NewApplyFilesetService() *service.FuncService[ApplyFilesetInput, ApplyFilesetResult] {
	return service.NewOIDBService(0x93cf, 1, false, func(input ApplyFilesetInput) ([]byte, error) {
		const operation = "apply-fileset"
		if err := requireText(operation, "file name", input.FileName); err != nil {
			return nil, err
		}
		if err := requireText(operation, "original name", input.OrigName); err != nil {
			return nil, err
		}
		if input.FileSize == 0 {
			return nil, errors.New("flash: apply-fileset: total file size is zero")
		}
		if input.TypeCode == 0 {
			return nil, errors.New("flash: apply-fileset: type code is zero")
		}
		if err := requireText(operation, "uploader UIN", input.Uploader.UIN); err != nil {
			return nil, err
		}
		if err := requireText(operation, "uploader UID", input.Uploader.UID); err != nil {
			return nil, err
		}
		return encode(operation, schemas.OidbActionsFlashTransferFlashApplyFilesetReqSchema, wire.Message{
			"field1": uint32(1),
			"fileInfo": wire.Message{
				"fileName": input.FileName,
				"origName": input.OrigName,
				"fileType": uint32(1),
				"fileSize": input.FileSize,
				"uploader": wire.Message{
					"uin": input.Uploader.UIN, "nickname": input.Uploader.Nickname,
					"uid": input.Uploader.UID, "field4": wire.Message{},
				},
				"field16": uint32(1), "field20": uint32(0), "field21": uint32(0),
			},
			"typeCode": input.TypeCode,
			"field12":  uint32(1),
		})
	}, func(payload []byte) (ApplyFilesetResult, error) {
		response, err := decode("apply-fileset", schemas.OidbActionsFlashTransferFlashApplyFilesetRespSchema, payload)
		if err != nil {
			return ApplyFilesetResult{}, err
		}
		result := ApplyFilesetResult{
			FilesetUUID: stringValue(response, "filesetUuid"),
			UploadKey:   stringValue(response, "uploadKey"),
			ShareURL:    stringValue(response, "uploadUrl"),
			Expire:      uint64Value(response, "expire"),
			TTL:         uint32Value(response, "ttl"),
		}
		if result.FilesetUUID == "" {
			return ApplyFilesetResult{}, errors.New("flash: apply-fileset response is missing fileset UUID")
		}
		return result, nil
	})
}

func NewCommitFileService() *service.FuncService[CommitFileInput, CommitFileResult] {
	return service.NewOIDBService(0x93d0, 1, false, func(input CommitFileInput) ([]byte, error) {
		const operation = "commit-file"
		if err := requireText(operation, "fileset UUID", input.FilesetUUID); err != nil {
			return nil, err
		}
		if len(input.Entries) == 0 {
			return nil, errors.New("flash: commit-file: entries are empty")
		}
		indices := make(map[uint32]struct{}, len(input.Entries))
		entries := make([]wire.Message, 0, len(input.Entries))
		for _, entry := range input.Entries {
			if err := requireText(operation, "file UUID", entry.FileUUID); err != nil {
				return nil, err
			}
			if err := requireText(operation, "file name", entry.FileName); err != nil {
				return nil, err
			}
			if err := requireText(operation, "original name", entry.OrigName); err != nil {
				return nil, err
			}
			if entry.FileSize == 0 {
				return nil, errors.New("flash: commit-file: file size is zero")
			}
			if entry.FileIndex == 0 {
				return nil, errors.New("flash: commit-file: file index must be at least 1")
			}
			if _, exists := indices[entry.FileIndex]; exists {
				return nil, fmt.Errorf("flash: commit-file: duplicate file index %d", entry.FileIndex)
			}
			indices[entry.FileIndex] = struct{}{}
			entries = append(entries, wire.Message{
				"filesetUuid": input.FilesetUUID,
				"fileUuid":    entry.FileUUID,
				"field3":      uint32(0),
				"field4":      wire.Message{},
				"field5":      uint32(1),
				"field6":      entry.FileIndex,
				"formatCode":  entry.FormatCode,
				"fileName":    entry.FileName,
				"origName":    entry.OrigName,
				"field10":     uint32(0),
				"fileSize":    entry.FileSize,
				"field12":     uint32(0),
				"field24":     wire.Message{},
			})
		}
		return encode(operation, schemas.OidbActionsFlashTransferFlashCommitFileReqSchema, wire.Message{
			"field1": uint32(1), "filesetUuid": input.FilesetUUID, "uploadKey": input.FilesetUUID,
			"commitInfo": entries, "field5": uint32(1), "field6": uint32(1),
		})
	}, func(payload []byte) (CommitFileResult, error) {
		response, err := decode("commit-file", schemas.OidbActionsFlashTransferFlashCommitFileRespSchema, payload)
		if err != nil {
			return CommitFileResult{}, err
		}
		return CommitFileResult{
			Field1: uint32Value(response, "field1"), FilesetUUID: stringValue(response, "filesetUuid"),
			UploadKey: stringValue(response, "uploadKey"),
		}, nil
	})
}

func NewCompleteFilesetService() *service.FuncService[FilesetInput, service.NoOutput] {
	return service.NewOIDBService(0x93db, 1, false, func(input FilesetInput) ([]byte, error) {
		if err := requireText("complete-fileset", "fileset UUID", input.FilesetUUID); err != nil {
			return nil, err
		}
		return encode("complete-fileset", schemas.OidbActionsFlashTransferFlashCompleteFilesetReqSchema, wire.Message{
			"filesetUuid": input.FilesetUUID, "field2": "",
		})
	}, parseAck("complete-fileset", schemas.OidbActionsFlashTransferFlashCompleteFilesetRespSchema))
}

func NewSetFilesetStatusService() *service.FuncService[SetStatusInput, service.NoOutput] {
	return service.NewOIDBService(0x93d1, 1, false, func(input SetStatusInput) ([]byte, error) {
		if err := requireText("set-status", "fileset UUID", input.FilesetUUID); err != nil {
			return nil, err
		}
		status := uint32(6)
		if input.Status != nil {
			status = *input.Status
		}
		return encode("set-status", schemas.OidbActionsFlashTransferFlashSetStatusReqSchema, wire.Message{
			"filesetUuid": input.FilesetUUID, "status": status,
		})
	}, parseAck("set-status", schemas.OidbActionsFlashTransferFlashSetStatusRespSchema))
}

func NewDeleteFileService() *service.FuncService[FilesetInput, service.NoOutput] {
	return service.NewOIDBService(0x9407, 1, false, func(input FilesetInput) ([]byte, error) {
		if err := requireText("delete-file", "fileset UUID", input.FilesetUUID); err != nil {
			return nil, err
		}
		return encode("delete-file", schemas.OidbActionsFlashTransferFlashDeleteFileReqSchema, wire.Message{
			"filesetUuid": input.FilesetUUID, "field2": "", "field3": uint32(7),
		})
	}, parseAck("delete-file", schemas.OidbActionsFlashTransferFlashDeleteFileRespSchema))
}

func NewRenameFileService() *service.FuncService[RenameFileInput, service.NoOutput] {
	return service.NewOIDBService(0x9427, 0, true, func(input RenameFileInput) ([]byte, error) {
		if err := requireText("rename-file", "fileset UUID", input.FilesetUUID); err != nil {
			return nil, err
		}
		if err := requireText("rename-file", "new name", input.NewName); err != nil {
			return nil, err
		}
		return encode("rename-file", schemas.OidbActionsFlashTransferFlashRenameFileReqSchema, wire.Message{
			"filesetUuid": input.FilesetUUID,
			"name":        wire.Message{"newName": input.NewName, "displayName": input.NewName},
			"flag":        wire.Message{"field1": uint32(0)},
		})
	}, parseAck("rename-file", schemas.OidbActionsFlashTransferFlashRenameFileRespSchema))
}

func NewListFilesetsService() *service.FuncService[ListFilesetsInput, []FilesetEntry] {
	return service.NewOIDBService(0x93d2, 1, false, func(input ListFilesetsInput) ([]byte, error) {
		field1, field3 := uint32(3), uint32(10)
		if input.Field1 != nil {
			field1 = *input.Field1
		}
		if input.Field3 != nil {
			field3 = *input.Field3
		}
		return encode("list-filesets", schemas.OidbActionsFlashTransferFlashListFilesetsReqSchema, wire.Message{
			"field1": field1, "field2": "", "field3": field3,
		})
	}, parseFilesetEntries("list-filesets", schemas.OidbActionsFlashTransferFlashListFilesetsRespSchema))
}

func NewGetFilesetDetailService() *service.FuncService[FilesetInput, []FilesetEntry] {
	return service.NewOIDBService(0x93d3, 1, false, func(input FilesetInput) ([]byte, error) {
		if err := requireText("get-fileset-detail", "fileset UUID", input.FilesetUUID); err != nil {
			return nil, err
		}
		return encode("get-fileset-detail", schemas.OidbActionsFlashTransferFlashGetDetailReqSchema, wire.Message{
			"filesetUuid": input.FilesetUUID, "field2": uint32(7),
		})
	}, parseFilesetEntries("get-fileset-detail", schemas.OidbActionsFlashTransferFlashGetDetailRespSchema))
}

func parseFilesetEntries(operation string, schema *wire.Schema) service.ParseFunc[[]FilesetEntry] {
	return func(payload []byte) ([]FilesetEntry, error) {
		response, err := decode(operation, schema, payload)
		if err != nil {
			return nil, err
		}
		rawEntries := children(response, "entries")
		entries := make([]FilesetEntry, 0, len(rawEntries))
		for _, raw := range rawEntries {
			wrappedID := child(raw, "fileIdWrap")
			entries = append(entries, FilesetEntry{
				FilesetUUID: stringValue(raw, "filesetUuid"), FileName: stringValue(raw, "fileName"),
				OrigName: stringValue(raw, "origName"), FileType: uint32Value(raw, "fileType"),
				FileSize:    uint64Value(raw, "fileSize"),
				ShareURL:    stringValue(child(raw, "uploadUrlWrap"), "uploadUrl"),
				FileID:      stringValue(wrappedID, "fileId"),
				DownloadURL: stringValue(child(wrappedID, "download"), "downloadUrl"),
			})
		}
		return entries, nil
	}
}

func NewSendFlashService() *service.FuncService[SendInput, service.NoOutput] {
	return service.NewOIDBService(0x93d7, 1, false, func(input SendInput) ([]byte, error) {
		if err := requireText("send-flash", "fileset UUID", input.FilesetUUID); err != nil {
			return nil, err
		}
		var target wire.Message
		switch {
		case input.TargetUID != "" && input.GroupUin != 0:
			return nil, errors.New("flash: send-flash: target UID and group UIN are mutually exclusive")
		case input.GroupUin != 0:
			target = wire.Message{"field1": uint32(2), "targetGroup": wire.Message{"groupId": input.GroupUin}}
		case input.TargetUID != "":
			target = wire.Message{"field1": uint32(1), "targetUid": wire.Message{"targetUid": input.TargetUID}}
		default:
			return nil, errors.New("flash: send-flash: target UID or group UIN is required")
		}
		return encode("send-flash", schemas.OidbActionsFlashTransferFlashSendReqSchema, wire.Message{
			"target": target, "filesetUuid": input.FilesetUUID,
		})
	}, parseAck("send-flash", schemas.OidbActionsFlashTransferFlashSendRespSchema))
}
