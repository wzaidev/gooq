package ext

import (
	"context"
	"encoding/hex"
	"fmt"
	"math/rand"
	"strings"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

// UploadGroupFileRequestParams contains the metadata for the 0x6d6_0 upload
// preflight. BusID defaults to 102; current QQ clients also use 104.
type UploadGroupFileRequestParams struct {
	GroupID  uint32
	FileName string
	FolderID string
	FileSize uint64
	FileSHA1 []byte
	FileMD5  []byte
	BusID    *uint32
}

var UploadGroupFileRequest = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x6d6, 0,
	proton.OidbActionsGroupFileOidbGroupFileReqSchema, proton.OidbActionsGroupFileOidbGroupFileRespSchema,
	func(_ context.Context, _ *Context, p UploadGroupFileRequestParams) (wire.Message, error) {
		busID := uint32(102)
		if p.BusID != nil {
			busID = *p.BusID
		}
		return wire.Message{"file": wire.Message{
			"groupUin": p.GroupID, "appId": uint32(4), "busId": busID, "entrance": uint32(6),
			"targetDirectory": p.FolderID, "fileName": p.FileName, "localDirectory": "/" + p.FileName,
			"fileSize": p.FileSize, "fileSha1": p.FileSHA1, "fileSha3": []byte{}, "fileMd5": p.FileMD5,
			"field15": true,
		}}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (wire.Message, error) {
		upload := Message(body, "upload")
		if upload == nil {
			return nil, fmt.Errorf("group file upload response missing")
		}
		return upload, nil
	})))

// GetGroupFileUrlParams identifies one group-file download.
type GetGroupFileUrlParams struct {
	GroupID uint32
	FileID  string
	BusID   uint32
}

func composeGroupFileUrl(download wire.Message, fileID string) (string, error) {
	if err := EnsureRetCodeZero("group file url", int64(Uint32(download, "retCode")), String(download, "retMsg"), String(download, "clientWording")); err != nil {
		return "", err
	}
	dns := String(download, "downloadDns")
	if dns == "" {
		dns = String(download, "downloadIp")
	}
	hexURL := strings.ToUpper(hex.EncodeToString(Bytes(download, "downloadUrl")))
	if dns == "" || hexURL == "" {
		return "", fmt.Errorf("group file url response invalid")
	}
	return "https://" + dns + "/ftn_handler/" + hexURL + "/?fname=" + fileID, nil
}

var GetGroupFileUrl = func() *ExtensionService[*Context, GetGroupFileUrlParams, string] {
	service := groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x6d6, 2,
		proton.OidbActionsGroupFileOidbGroupFileReqSchema, proton.OidbActionsGroupFileOidbGroupFileRespSchema,
		func(_ context.Context, _ *Context, p GetGroupFileUrlParams) (wire.Message, error) {
			return wire.Message{"download": wire.Message{
				"groupUin": p.GroupID, "appId": uint32(7), "busId": p.BusID, "fileId": p.FileID,
			}}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (string, error) {
			download := Message(body, "download")
			if download == nil {
				return "", fmt.Errorf("group file url response missing")
			}
			// Parse, like SnowLuma's exported deserialize, has no Params and
			// therefore leaves fname empty. Invoke installs the file ID below.
			return composeGroupFileUrl(download, "")
		})))
	service.InvokeFunc = func(ctx context.Context, deps *Context, p GetGroupFileUrlParams, timeout ...time.Duration) (string, error) {
		spec := *service.Spec
		spec.Deserialize = func(_ context.Context, _ *Context, body wire.Message) (string, error) {
			download := Message(body, "download")
			if download == nil {
				return "", fmt.Errorf("group file url response missing")
			}
			return composeGroupFileUrl(download, p.FileID)
		}
		return InvokeOidb(ctx, deps, &spec, p, timeout...)
	}
	return service
}()

// DeleteGroupFileParams identifies a group file to delete.
type DeleteGroupFileParams struct {
	GroupID uint32
	FileID  string
}

// RenameGroupFileParams identifies a file, its current parent, and its new name.
type RenameGroupFileParams struct {
	GroupID         uint32
	FileID          string
	ParentDirectory string
	NewFileName     string
}

// MoveGroupFileParams identifies a file and its source and target directories.
type MoveGroupFileParams struct {
	GroupID         uint32
	FileID          string
	ParentDirectory string
	TargetDirectory string
}

func groupFileMutationResult(body wire.Message, slot, operation string) (NoOutput, error) {
	result := Message(body, slot)
	if result == nil {
		return NoOutput{}, fmt.Errorf("%s response missing", operation)
	}
	return NoOutput{}, EnsureRetCodeZero(operation, int64(Uint32(result, "retCode")), String(result, "retMsg"), String(result, "clientWording"))
}

var DeleteGroupFile = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x6d6, 3,
	proton.OidbActionsGroupFileOidbGroupFileReqSchema, proton.OidbActionsGroupFileOidbGroupFileRespSchema,
	func(_ context.Context, _ *Context, p DeleteGroupFileParams) (wire.Message, error) {
		return wire.Message{"delete": wire.Message{"groupUin": p.GroupID, "busId": uint32(102), "fileId": p.FileID}}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
		return groupFileMutationResult(body, "delete", "group file delete")
	})))

var RenameGroupFile = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x6d6, 4,
	proton.OidbActionsGroupFileOidbGroupFileReqSchema, proton.OidbActionsGroupFileOidbGroupFileRespSchema,
	func(_ context.Context, _ *Context, p RenameGroupFileParams) (wire.Message, error) {
		return wire.Message{"rename": wire.Message{
			"groupUin": p.GroupID, "busId": uint32(102), "fileId": p.FileID,
			"parentFolder": p.ParentDirectory, "newFileName": p.NewFileName,
		}}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
		return groupFileMutationResult(body, "rename", "group file rename")
	})))

var MoveGroupFile = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x6d6, 5,
	proton.OidbActionsGroupFileOidbGroupFileReqSchema, proton.OidbActionsGroupFileOidbGroupFileRespSchema,
	func(_ context.Context, _ *Context, p MoveGroupFileParams) (wire.Message, error) {
		return wire.Message{"move": wire.Message{
			"groupUin": p.GroupID, "appId": uint32(7), "busId": uint32(102), "fileId": p.FileID,
			"parentDirectory": p.ParentDirectory, "targetDirectory": p.TargetDirectory,
		}}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
		return groupFileMutationResult(body, "move", "group file move")
	})))

// ListGroupFilesPageParams requests exactly one page of a group directory.
type ListGroupFilesPageParams struct {
	GroupID         uint32
	TargetDirectory string
	StartIndex      uint32
	PageSize        uint32
}

// GroupFileListPage retains the generated Proton item messages so file and
// folder metadata, including 64-bit modifier UINs, is not narrowed.
type GroupFileListPage struct {
	Items []wire.Message
	IsEnd bool
}

var ListGroupFilesPage = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x6d8, 1,
	proton.OidbActionsGroupFileOidbGroupFileViewReqSchema, proton.OidbActionsGroupFileOidbGroupFileViewRespSchema,
	func(_ context.Context, _ *Context, p ListGroupFilesPageParams) (wire.Message, error) {
		return wire.Message{"list": wire.Message{
			"groupUin": p.GroupID, "appId": uint32(7), "targetDirectory": p.TargetDirectory,
			"fileCount": p.PageSize, "sortBy": uint32(1), "startIndex": p.StartIndex,
			"field17": uint32(2), "field18": uint32(0),
		}}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (*GroupFileListPage, error) {
		list := Message(body, "list")
		if list == nil {
			return nil, nil
		}
		if err := EnsureRetCodeZero("group file list", int64(Uint32(list, "retCode")), String(list, "retMsg"), String(list, "clientWording")); err != nil {
			return nil, err
		}
		items := Messages(list, "items")
		if items == nil {
			items = []wire.Message{}
		}
		return &GroupFileListPage{Items: items, IsEnd: Bool(list, "isEnd")}, nil
	})))

// TransGroupFileParams identifies a temporary file to make permanent.
type TransGroupFileParams struct {
	GroupID uint64
	FileID  string
}

type TransGroupFileResult struct {
	SaveBusID    uint32
	SaveFilePath string
}

var TransGroupFile = NewExtensionService(NewOidbCallSpec(0x6d9, 0,
	proton.OidbActionsGroupFileOidbGroupSendFileReqSchema, proton.OidbActionsGroupFileOidbGroupSendFileRespSchema,
	func(_ context.Context, _ *Context, p TransGroupFileParams) (wire.Message, error) {
		return wire.Message{"transFile": wire.Message{
			"groupUin": p.GroupID, "appId": uint32(7), "busId": uint32(102), "fileId": p.FileID,
		}}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (TransGroupFileResult, error) {
		result := Message(body, "transFile")
		if result == nil {
			return TransGroupFileResult{}, fmt.Errorf("group file transfer response missing")
		}
		if err := EnsureRetCodeZero("group file transfer", Int64(result, "retCode"), String(result, "retMsg"), String(result, "clientWording")); err != nil {
			return TransGroupFileResult{}, err
		}
		return TransGroupFileResult{SaveBusID: Uint32(result, "saveBusId"), SaveFilePath: String(result, "saveFilePath")}, nil
	}))

// PublishGroupFileParams identifies an uploaded file to publish as a message.
type PublishGroupFileParams struct {
	GroupID uint32
	FileID  string
	BusID   *uint32
}

var publishGroupFileRandom = func() uint32 { return uint32(rand.Int31n(0x7fffffff)) }

var PublishGroupFile = NewExtensionService(NewOidbCallSpec(0x6d9, 4,
	proton.OidbActionsGroupFileOidbGroupSendFileReqSchema, proton.OidbOidbEmptySchema,
	func(_ context.Context, _ *Context, p PublishGroupFileParams) (wire.Message, error) {
		busID := uint32(102)
		if p.BusID != nil {
			busID = *p.BusID
		}
		return wire.Message{"body": wire.Message{
			"groupUin": p.GroupID, "type": uint32(2),
			"info": wire.Message{"busiType": busID, "fileId": p.FileID, "field3": publishGroupFileRandom(), "field5": true},
		}}, nil
	}, IgnoreBody[*Context]))

// CreateGroupFolderParams names a new child folder under ParentID.
type CreateGroupFolderParams struct {
	GroupID    uint32
	ParentID   string
	FolderName string
}

type CreateGroupFolderResult struct {
	FolderID   string
	FolderName string
	FolderPath string
	CreateTime uint32
	ModifyTime uint32
	CreateUIN  uint32
	ModifyUIN  uint32
}

// DeleteGroupFolderParams identifies a group folder to delete.
type DeleteGroupFolderParams struct {
	GroupID  uint32
	FolderID string
}

// RenameGroupFolderParams identifies a group folder and its new name.
type RenameGroupFolderParams struct {
	GroupID       uint32
	FolderID      string
	NewFolderName string
}

func groupFolderMutationResult(body wire.Message, slot, operation string) (NoOutput, error) {
	result := Message(body, slot)
	if result == nil {
		return NoOutput{}, fmt.Errorf("%s response missing", operation)
	}
	return NoOutput{}, EnsureRetCodeZero(operation, int64(Uint32(result, "retcode")), String(result, "retMsg"), String(result, "clientWording"))
}

var CreateGroupFolder = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x6d7, 0,
	proton.OidbActionsGroupFileOidbGroupFileFolderReqSchema, proton.OidbActionsGroupFileOidbGroupFileFolderRespSchema,
	func(_ context.Context, _ *Context, p CreateGroupFolderParams) (wire.Message, error) {
		return wire.Message{"create": wire.Message{"groupUin": p.GroupID, "rootDirectory": p.ParentID, "folderName": p.FolderName}}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (CreateGroupFolderResult, error) {
		result := Message(body, "create")
		if result == nil {
			return CreateGroupFolderResult{}, fmt.Errorf("group folder create response missing")
		}
		if err := EnsureRetCodeZero("group folder create", int64(Uint32(result, "retcode")), String(result, "retMsg"), String(result, "clientWording")); err != nil {
			return CreateGroupFolderResult{}, err
		}
		info := Message(result, "folderInfo")
		return CreateGroupFolderResult{
			FolderID: String(info, "folderId"), FolderName: String(info, "folderName"), FolderPath: String(info, "folderPath"),
			CreateTime: Uint32(info, "createTime"), ModifyTime: Uint32(info, "modifyTime"),
			CreateUIN: Uint32(info, "createUin"), ModifyUIN: Uint32(info, "modifyUin"),
		}, nil
	})))

var DeleteGroupFolder = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x6d7, 1,
	proton.OidbActionsGroupFileOidbGroupFileFolderReqSchema, proton.OidbActionsGroupFileOidbGroupFileFolderRespSchema,
	func(_ context.Context, _ *Context, p DeleteGroupFolderParams) (wire.Message, error) {
		return wire.Message{"delete": wire.Message{"groupUin": p.GroupID, "folderId": p.FolderID}}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
		return groupFolderMutationResult(body, "delete", "group folder delete")
	})))

var RenameGroupFolder = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x6d7, 2,
	proton.OidbActionsGroupFileOidbGroupFileFolderReqSchema, proton.OidbActionsGroupFileOidbGroupFileFolderRespSchema,
	func(_ context.Context, _ *Context, p RenameGroupFolderParams) (wire.Message, error) {
		return wire.Message{"rename": wire.Message{"groupUin": p.GroupID, "folderId": p.FolderID, "newFolderName": p.NewFolderName}}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
		return groupFolderMutationResult(body, "rename", "group folder rename")
	})))

// GetGroupFileCountParams selects the 0x6d8_2 count view.
type GetGroupFileCountParams struct{ GroupID uint32 }

type GroupFileCount struct {
	FileCount uint32
	MaxCount  uint32
}

var GetGroupFileCount = NewExtensionService(NewOidbCallSpec(0x6d8, 2,
	proton.OidbActionsGroupFileOidbGroupFileCountViewReqSchema, proton.OidbActionsGroupFileOidbGroupFileCountViewRespSchema,
	func(_ context.Context, _ *Context, p GetGroupFileCountParams) (wire.Message, error) {
		return wire.Message{"count": wire.Message{"groupUin": p.GroupID, "appId": uint32(7), "busId": uint32(6)}}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (GroupFileCount, error) {
		count := Message(body, "count")
		result := GroupFileCount{FileCount: Uint32(count, "fileCount"), MaxCount: 10000}
		if Has(count, "maxCount") {
			result.MaxCount = Uint32(count, "maxCount")
		}
		return result, nil
	}))

// GetGroupFileSpaceParams selects the 0x6d8_3 space view.
type GetGroupFileSpaceParams struct{ GroupID uint32 }

type GroupFileSpace struct {
	UsedSpace  uint64
	TotalSpace uint64
}

var GetGroupFileSpace = NewExtensionService(NewOidbCallSpec(0x6d8, 3,
	proton.OidbActionsGroupFileOidbGroupFileCountViewReqSchema, proton.OidbActionsGroupFileOidbGroupFileCountViewRespSchema,
	func(_ context.Context, _ *Context, p GetGroupFileSpaceParams) (wire.Message, error) {
		return wire.Message{"space": wire.Message{"groupUin": p.GroupID, "appId": uint32(7)}}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (GroupFileSpace, error) {
		space := Message(body, "space")
		return GroupFileSpace{UsedSpace: Uint64(space, "usedSpace"), TotalSpace: Uint64(space, "totalSpace")}, nil
	}))

func groupFileUINFormService[TParams, TResult any](service *ExtensionService[*Context, TParams, TResult]) *ExtensionService[*Context, TParams, TResult] {
	service.Spec.UINForm = true
	return service
}
