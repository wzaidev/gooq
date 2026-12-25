package file

import (
	"fmt"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

var GetGroupFileList = NewGetGroupFileListService()

func NewGetGroupFileListService() *service.FuncService[GetGroupFileListInput, GetGroupFileListResult] {
	return service.NewOIDBService(0x6d8, 1, true, func(input GetGroupFileListInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbGroupFileListReqSchema, wire.Message{
			"listReq": wire.Message{
				"groupUin":        input.GroupUin,
				"appId":           int32(7),
				"targetDirectory": input.TargetDirectory,
				"fileCount":       input.BatchSize,
				"sortBy":          int32(1),
				"startIndex":      input.StartIndex,
				"field17":         int32(2),
				"field18":         int32(0),
			},
		})
	}, parseGetGroupFileList)
}

func parseGetGroupFileList(payload []byte) (GetGroupFileListResult, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbGroupFileListRespSchema, payload)
	if err != nil {
		return GetGroupFileListResult{}, fmt.Errorf("file: decode GetGroupFileList response: %w", err)
	}
	list := childMessage(response, "listResp")
	if err := service.CheckRetCode("GetGroupFileList", int32Value(list, "retCode")); err != nil {
		return GetGroupFileListResult{}, err
	}
	items := childMessages(list, "items")
	files := make([]GroupFileEntry, 0)
	folders := make([]GroupFolderEntry, 0)
	for _, item := range items {
		switch int32Value(item, "type") {
		case 1:
			info := childMessage(item, "fileInfo")
			files = append(files, GroupFileEntry{
				FileId:          stringValue(info, "fileId"),
				FileName:        stringValue(info, "fileName"),
				ParentFolderId:  stringValue(info, "parentDirectory"),
				FileSize:        int64Value(info, "fileSize"),
				ExpireTime:      int64Value(info, "expireTime"),
				ModifiedTime:    int64Value(info, "modifiedTime"),
				UploaderUin:     int64Value(info, "uploaderUin"),
				UploadedTime:    int64Value(info, "uploadedTime"),
				DownloadedTimes: int32Value(info, "downloadedTimes"),
			})
		case 2:
			info := childMessage(item, "folderInfo")
			folders = append(folders, GroupFolderEntry{
				FolderId:       stringValue(info, "folderId"),
				ParentFolderId: stringValue(info, "parentDirectoryId"),
				FolderName:     stringValue(info, "folderName"),
				CreateTime:     int64Value(info, "createTime"),
				ModifiedTime:   int64Value(info, "modifiedTime"),
				CreatorUin:     int64Value(info, "creatorUin"),
				TotalFileCount: int32Value(info, "totalFileCount"),
			})
		}
	}
	return GetGroupFileListResult{
		Files:   files,
		Folders: folders,
		IsEnd:   boolValue(list, "isEnd"),
	}, nil
}
