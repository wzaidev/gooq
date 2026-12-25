package file

import (
	"context"
	"time"

	"github.com/wzaidev/gooq/protocol/service"
)

func CallUploadGroupFile(ctx context.Context, dispatcher *service.Dispatcher, input UploadGroupFileInput, timeout ...time.Duration) (UploadGroupFileResult, error) {
	return service.Call(ctx, dispatcher, UploadGroupFile, input, timeout...)
}

func CallUploadPrivateFile(ctx context.Context, dispatcher *service.Dispatcher, input UploadPrivateFileInput, timeout ...time.Duration) (UploadPrivateFileResult, error) {
	return service.Call(ctx, dispatcher, UploadPrivateFile, input, timeout...)
}

func CallGetGroupFileDownloadUrl(ctx context.Context, dispatcher *service.Dispatcher, input GetGroupFileDownloadUrlInput, timeout ...time.Duration) (string, error) {
	return service.Call(ctx, dispatcher, GetGroupFileDownloadUrl, input, timeout...)
}

func CallGetPrivateFileDownloadUrl(ctx context.Context, dispatcher *service.Dispatcher, input GetPrivateFileDownloadUrlInput, timeout ...time.Duration) (string, error) {
	return service.Call(ctx, dispatcher, GetPrivateFileDownloadUrl, input, timeout...)
}

func CallGetGroupFileList(ctx context.Context, dispatcher *service.Dispatcher, input GetGroupFileListInput, timeout ...time.Duration) (GetGroupFileListResult, error) {
	return service.Call(ctx, dispatcher, GetGroupFileList, input, timeout...)
}

// CallGetAllGroupFiles implements FileOps.getGroupFileList pagination. It
// requests batches of 100 and advances by 100 after every page until isEnd.
// The optional timeout covers the complete operation, not each page.
func CallGetAllGroupFiles(ctx context.Context, dispatcher *service.Dispatcher, groupUin int64, targetDirectory string, startIndex int32, timeout ...time.Duration) (GroupFileSystemList, error) {
	operationCtx, cancel, err := beginPagination(ctx, timeout)
	if err != nil {
		return GroupFileSystemList{}, err
	}
	defer cancel()

	const operation = "file.GetGroupFileList"
	files := make([]GroupFileEntry, 0)
	folders := make([]GroupFolderEntry, 0)
	currentIndex := startIndex
	pages := 0
	for {
		if operationCtx.Err() != nil {
			return GroupFileSystemList{}, paginationContextError(operationCtx, operation, pages)
		}
		if pages >= maxPaginationPages {
			return GroupFileSystemList{}, &PaginationError{Operation: operation, Pages: pages, Reason: paginationPageLimit}
		}
		page, err := CallGetGroupFileList(operationCtx, dispatcher, GetGroupFileListInput{
			GroupUin:        groupUin,
			TargetDirectory: targetDirectory,
			StartIndex:      currentIndex,
			BatchSize:       DefaultGroupFileListBatchSize,
		}, timeout...)
		if err != nil {
			if operationCtx.Err() != nil {
				return GroupFileSystemList{}, paginationContextError(operationCtx, operation, pages)
			}
			return GroupFileSystemList{}, err
		}
		pages++
		files = append(files, page.Files...)
		folders = append(folders, page.Folders...)
		if page.IsEnd {
			return GroupFileSystemList{Files: files, Folders: folders}, nil
		}
		nextIndex := currentIndex + DefaultGroupFileListBatchSize
		if nextIndex <= currentIndex {
			return GroupFileSystemList{}, &PaginationError{Operation: operation, Pages: pages, Reason: paginationNoProgress}
		}
		currentIndex = nextIndex
	}
}

func CallRenameGroupFile(ctx context.Context, dispatcher *service.Dispatcher, input RenameGroupFileInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, RenameGroupFile, input, timeout...)
}

func CallMoveGroupFile(ctx context.Context, dispatcher *service.Dispatcher, input MoveGroupFileInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, MoveGroupFile, input, timeout...)
}

func CallDeleteGroupFile(ctx context.Context, dispatcher *service.Dispatcher, input DeleteGroupFileInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, DeleteGroupFile, input, timeout...)
}

func CallPersistGroupFile(ctx context.Context, dispatcher *service.Dispatcher, input PersistGroupFileInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, PersistGroupFile, input, timeout...)
}

func CallCreateGroupFolder(ctx context.Context, dispatcher *service.Dispatcher, input CreateGroupFolderInput, timeout ...time.Duration) (CreateGroupFolderResult, error) {
	return service.Call(ctx, dispatcher, CreateGroupFolder, input, timeout...)
}

func CallRenameGroupFolder(ctx context.Context, dispatcher *service.Dispatcher, input RenameGroupFolderInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, RenameGroupFolder, input, timeout...)
}

func CallDeleteGroupFolder(ctx context.Context, dispatcher *service.Dispatcher, input DeleteGroupFolderInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, DeleteGroupFolder, input, timeout...)
}

func CallBroadcastGroupFile(ctx context.Context, dispatcher *service.Dispatcher, input BroadcastGroupFileInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, BroadcastGroupFile, input, timeout...)
}

func CallBroadcastPrivateFile(ctx context.Context, dispatcher *service.Dispatcher, input BroadcastPrivateFileInput, timeout ...time.Duration) (BroadcastPrivateFileResult, error) {
	return service.Call(ctx, dispatcher, BroadcastPrivateFile, input, timeout...)
}
