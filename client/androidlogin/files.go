package androidlogin

import (
	"context"
	"errors"

	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/message"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	fileservice "github.com/wzaidev/gooq/protocol/service/file"
	"github.com/wzaidev/gooq/wire"
)

func (b *AndroidBot) uploadFileData(ctx context.Context, commandID int32, source message.MediaSource, metadata message.MediaMetadata, extendInfo []byte) error {
	if source == nil {
		return errors.New("androidlogin: media source is required")
	}
	uploader, err := b.HighwayUploader()
	if err != nil {
		return err
	}
	reader, err := source.Open()
	if err != nil {
		return err
	}
	uploadErr := uploader.Upload(ctx, highway.UploadRequest{
		CommandID: commandID, Source: reader, DataSize: metadata.Size, MD5: metadata.MD5, ExtendInfo: extendInfo,
	})
	closeErr := reader.Close()
	return errors.Join(uploadErr, closeErr)
}

func (b *AndroidBot) UploadAvatar(ctx context.Context, source message.MediaSource) error {
	metadata, err := message.ReadMediaMetadata(source)
	if err != nil {
		return err
	}
	return b.uploadFileData(ctx, 90, source, metadata, []byte{})
}

// SetAvatar is the AbstractBot-named alias for UploadAvatar.
func (b *AndroidBot) SetAvatar(ctx context.Context, source message.MediaSource) error {
	return b.UploadAvatar(ctx, source)
}

func (b *AndroidBot) UploadGroupAvatar(ctx context.Context, groupUin int64, source message.MediaSource) error {
	metadata, err := message.ReadMediaMetadata(source)
	if err != nil {
		return err
	}
	extra, err := wire.Marshal(acidifyschemas.MessageMediaGroupAvatarExtraSchema, wire.Message{
		"type": int32(101), "groupUin": groupUin,
		"field3": wire.Message{"field1": int32(1)}, "field5": int32(3), "field6": int32(1),
	})
	if err != nil {
		return err
	}
	return b.uploadFileData(ctx, 3000, source, metadata, extra)
}

// SetGroupAvatar is the AbstractBot-named alias for UploadGroupAvatar.
func (b *AndroidBot) SetGroupAvatar(ctx context.Context, groupUin int64, source message.MediaSource) error {
	return b.UploadGroupAvatar(ctx, groupUin, source)
}

func (b *AndroidBot) UploadGroupFile(ctx context.Context, groupUin int64, fileName string, source message.MediaSource, parentFolderID string) (string, error) {
	if parentFolderID == "" {
		parentFolderID = fileservice.RootFolderId
	}
	metadata, err := message.ReadMediaMetadata(source)
	if err != nil {
		return "", err
	}
	input := fileservice.UploadGroupFileInput{
		GroupUin: groupUin, FileName: fileName, FileSize: metadata.Size,
		FileMd5: metadata.MD5, FileSha1: metadata.SHA1, FileTriSha1: metadata.TriSHA1, ParentFolderId: parentFolderID,
	}
	response, err := fileservice.CallUploadGroupFile(ctx, b.Dispatcher, input)
	if err != nil {
		return "", err
	}
	if !response.FileExist {
		selfUIN, _ := b.sessionIdentity()
		extra, err := buildAndroidGroupFileUploadExtra(selfUIN, groupUin, fileName, metadata, response)
		if err != nil {
			return "", err
		}
		if err := b.uploadFileData(ctx, 71, source, metadata, extra); err != nil {
			return "", err
		}
	}
	if err := fileservice.CallBroadcastGroupFile(ctx, b.Dispatcher, fileservice.BroadcastGroupFileInput{
		GroupUin: groupUin, FileId: response.FileId,
	}); err != nil {
		return "", err
	}
	return response.FileId, nil
}

func buildAndroidGroupFileUploadExtra(senderUin, groupUin int64, fileName string, metadata message.MediaMetadata, response fileservice.UploadGroupFileResult) ([]byte, error) {
	return wire.Marshal(acidifyschemas.MessageMediaFileUploadExtSchema, wire.Message{
		"unknown1": int32(100), "unknown2": int32(1), "unknown3": int32(0),
		"entry": wire.Message{
			"busiBuff": wire.Message{"senderUin": senderUin, "receiverUin": groupUin, "groupCode": groupUin},
			"fileEntry": wire.Message{
				"fileSize": metadata.Size, "md5": metadata.MD5, "checkKey": response.FileKey,
				"md510M": metadata.MD510M, "sha3": []byte{}, "fileId": response.FileId, "uploadKey": response.CheckKey,
			},
			"clientInfo": wire.Message{
				"clientType": int32(3), "appId": "100", "terminalType": int32(3), "clientVer": "1.1.1", "unknown": int32(4),
			},
			"fileNameInfo": wire.Message{"fileName": fileName},
			"host": wire.Message{"hosts": []wire.Message{{
				"url": wire.Message{"unknown": int32(1), "host": response.UploadIp}, "port": response.UploadPort,
			}}},
		},
	})
}

func (b *AndroidBot) UploadPrivateFile(ctx context.Context, friendUin int64, fileName string, source message.MediaSource) (string, error) {
	friendUID, err := b.GetUidByUin(ctx, friendUin)
	if err != nil {
		return "", err
	}
	metadata, err := message.ReadMediaMetadata(source)
	if err != nil {
		return "", err
	}
	_, selfUID := b.sessionIdentity()
	input := fileservice.UploadPrivateFileInput{
		SenderUid: selfUID, ReceiverUid: friendUID, FileName: fileName, FileSize: metadata.Size,
		FileMd5: metadata.MD5, FileSha1: metadata.SHA1, Md510M: metadata.MD510M, FileTriSha1: metadata.TriSHA1,
	}
	response, err := fileservice.CallUploadPrivateFile(ctx, b.Dispatcher, input)
	if err != nil {
		return "", err
	}
	if !response.FileExist {
		selfUIN, _ := b.sessionIdentity()
		extra, err := buildAndroidPrivateFileUploadExtra(selfUIN, friendUin, fileName, metadata, response)
		if err != nil {
			return "", err
		}
		if err := b.uploadFileData(ctx, 95, source, metadata, extra); err != nil {
			return "", err
		}
	}
	_, err = fileservice.CallBroadcastPrivateFile(ctx, b.Dispatcher, fileservice.BroadcastPrivateFileInput{
		FriendUin: friendUin, FriendUid: friendUID, FileId: response.FileId, FileMd510M: metadata.MD510M,
		FileName: fileName, FileSize: metadata.Size, CrcMedia: response.FileCrcMedia,
	})
	if err != nil {
		return "", err
	}
	return response.FileId, nil
}

func buildAndroidPrivateFileUploadExtra(senderUin, receiverUin int64, fileName string, metadata message.MediaMetadata, response fileservice.UploadPrivateFileResult) ([]byte, error) {
	hosts := make([]wire.Message, 0, len(response.IpAndPorts))
	for _, address := range response.IpAndPorts {
		hosts = append(hosts, wire.Message{
			"url": wire.Message{"unknown": int32(1), "host": address.Ip}, "port": address.Port,
		})
	}
	return wire.Marshal(acidifyschemas.MessageMediaFileUploadExtSchema, wire.Message{
		"unknown1": int32(100), "unknown2": int32(1), "unknown3": int32(0),
		"entry": wire.Message{
			"busiBuff": wire.Message{"senderUin": senderUin, "receiverUin": receiverUin},
			"fileEntry": wire.Message{
				"fileSize": metadata.Size, "md5": metadata.MD5, "checkKey": metadata.SHA1,
				"md510M": metadata.MD510M, "sha3": metadata.TriSHA1,
				"fileId": response.FileId, "uploadKey": response.UploadKey,
			},
			"clientInfo": wire.Message{
				"clientType": int32(3), "appId": "100", "terminalType": int32(3), "clientVer": "1.1.1", "unknown": int32(4),
			},
			"fileNameInfo": wire.Message{"fileName": fileName},
			"host":         wire.Message{"hosts": hosts},
		},
		"unknown200": int32(1),
	})
}

func (b *AndroidBot) GetPrivateFileDownloadURL(ctx context.Context, friendUin int64, fileID, fileHash string, isSelfSend bool) (string, error) {
	_, receiverUID := b.sessionIdentity()
	if isSelfSend {
		var err error
		receiverUID, err = b.GetUidByUin(ctx, friendUin)
		if err != nil {
			return "", err
		}
	}
	return fileservice.CallGetPrivateFileDownloadUrl(ctx, b.Dispatcher, fileservice.GetPrivateFileDownloadUrlInput{
		ReceiverUid: receiverUID, FileUuid: fileID, FileHash: fileHash,
	})
}

func (b *AndroidBot) GetGroupFileDownloadURL(ctx context.Context, groupUin int64, fileID string) (string, error) {
	return fileservice.CallGetGroupFileDownloadUrl(ctx, b.Dispatcher, fileservice.GetGroupFileDownloadUrlInput{GroupUin: groupUin, FileId: fileID})
}

func (b *AndroidBot) GetGroupFileList(ctx context.Context, groupUin int64, targetDirectory string, startIndex int32) (fileservice.GroupFileSystemList, error) {
	if targetDirectory == "" {
		targetDirectory = fileservice.RootFolderId
	}
	return fileservice.CallGetAllGroupFiles(ctx, b.Dispatcher, groupUin, targetDirectory, startIndex)
}

func (b *AndroidBot) RenameGroupFile(ctx context.Context, groupUin int64, fileID, parentFolderID, newFileName string) error {
	return fileservice.CallRenameGroupFile(ctx, b.Dispatcher, fileservice.RenameGroupFileInput{GroupUin: groupUin, FileId: fileID, ParentFolderId: parentFolderID, NewFileName: newFileName})
}

func (b *AndroidBot) MoveGroupFile(ctx context.Context, groupUin int64, fileID, parentFolderID, targetFolderID string) error {
	return fileservice.CallMoveGroupFile(ctx, b.Dispatcher, fileservice.MoveGroupFileInput{GroupUin: groupUin, FileId: fileID, ParentFolderId: parentFolderID, TargetFolderId: targetFolderID})
}

func (b *AndroidBot) DeleteGroupFile(ctx context.Context, groupUin int64, fileID string) error {
	return fileservice.CallDeleteGroupFile(ctx, b.Dispatcher, fileservice.DeleteGroupFileInput{GroupUin: groupUin, FileId: fileID})
}

func (b *AndroidBot) PersistGroupFile(ctx context.Context, groupUin int64, fileID string) error {
	return fileservice.CallPersistGroupFile(ctx, b.Dispatcher, fileservice.PersistGroupFileInput{GroupUin: groupUin, FileId: fileID})
}

func (b *AndroidBot) CreateGroupFolder(ctx context.Context, groupUin int64, folderName string) (string, error) {
	result, err := fileservice.CallCreateGroupFolder(ctx, b.Dispatcher, fileservice.CreateGroupFolderInput{GroupUin: groupUin, FolderName: folderName})
	return result.FolderId, err
}

func (b *AndroidBot) RenameGroupFolder(ctx context.Context, groupUin int64, folderID, newFolderName string) error {
	return fileservice.CallRenameGroupFolder(ctx, b.Dispatcher, fileservice.RenameGroupFolderInput{GroupUin: groupUin, FolderId: folderID, NewFolderName: newFolderName})
}

func (b *AndroidBot) DeleteGroupFolder(ctx context.Context, groupUin int64, folderID string) error {
	return fileservice.CallDeleteGroupFolder(ctx, b.Dispatcher, fileservice.DeleteGroupFolderInput{GroupUin: groupUin, FolderId: folderID})
}
