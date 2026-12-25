// Package file implements Acidify's group and private file services.
package file

const (
	// RootFolderId is Acidify's root group-file directory identifier.
	RootFolderId = "/"
	// DefaultGroupFileListBatchSize is the page size used by FileOps when it
	// collects a complete group-file listing.
	DefaultGroupFileListBatchSize int32 = 100
)

// UploadGroupFileInput contains the metadata needed to request a group-file
// upload. The actual Highway transfer is deliberately outside this package.
type UploadGroupFileInput struct {
	GroupUin       int64
	FileName       string
	FileSize       int64
	FileMd5        []byte
	FileSha1       []byte
	FileTriSha1    []byte
	ParentFolderId string
}

// UploadGroupFileResult contains the upload ticket returned by the server.
type UploadGroupFileResult struct {
	FileExist  bool
	FileId     string
	FileKey    []byte
	CheckKey   []byte
	UploadIp   string
	UploadPort int32
}

// UploadPrivateFileInput contains the metadata needed to request a private
// file upload. Md510M is the MD5 of the first ten mebibytes as defined by
// Acidify's MediaSourceMetadata.
type UploadPrivateFileInput struct {
	SenderUid   string
	ReceiverUid string
	FileName    string
	FileSize    int64
	FileMd5     []byte
	FileSha1    []byte
	Md510M      []byte
	FileTriSha1 []byte
}

// FileUploadAddress is one private-file media-platform upload endpoint.
type FileUploadAddress struct {
	Ip   string
	Port int32
}

// UploadPrivateFileResult contains the upload ticket and broadcast metadata.
type UploadPrivateFileResult struct {
	FileExist    bool
	FileId       string
	UploadKey    []byte
	IpAndPorts   []FileUploadAddress
	FileCrcMedia string
}

// GetGroupFileDownloadUrlInput identifies a group file.
type GetGroupFileDownloadUrlInput struct {
	GroupUin int64
	FileId   string
}

// GetPrivateFileDownloadUrlInput identifies a private file. ReceiverUid has
// the same direction-dependent meaning as in Acidify's FileOps API.
type GetPrivateFileDownloadUrlInput struct {
	ReceiverUid string
	FileUuid    string
	FileHash    string
}

// GetGroupFileListInput requests one page of a group directory. BatchSize is
// sent unchanged; CallGetAllGroupFiles supplies FileOps' fixed size of 100.
type GetGroupFileListInput struct {
	GroupUin        int64
	TargetDirectory string
	StartIndex      int32
	BatchSize       int32
}

// GroupFileEntry is the public group-file model returned by a directory list.
type GroupFileEntry struct {
	FileId          string
	FileName        string
	ParentFolderId  string
	FileSize        int64
	ExpireTime      int64
	ModifiedTime    int64
	UploaderUin     int64
	UploadedTime    int64
	DownloadedTimes int32
}

// GroupFolderEntry is the public group-folder model returned by a directory
// list. Times are Unix timestamps in seconds.
type GroupFolderEntry struct {
	FolderId       string
	ParentFolderId string
	FolderName     string
	CreateTime     int64
	ModifiedTime   int64
	CreatorUin     int64
	TotalFileCount int32
}

// GroupFileSystemList is the aggregated public FileOps list result.
type GroupFileSystemList struct {
	Files   []GroupFileEntry
	Folders []GroupFolderEntry
}

// GetGroupFileListResult is one raw directory page.
type GetGroupFileListResult struct {
	Files   []GroupFileEntry
	Folders []GroupFolderEntry
	IsEnd   bool
}

// RenameGroupFileInput identifies a file, its current directory and new name.
type RenameGroupFileInput struct {
	GroupUin       int64
	FileId         string
	ParentFolderId string
	NewFileName    string
}

// MoveGroupFileInput identifies a file and its source and destination folders.
type MoveGroupFileInput struct {
	GroupUin       int64
	FileId         string
	ParentFolderId string
	TargetFolderId string
}

// DeleteGroupFileInput identifies a group file to delete.
type DeleteGroupFileInput struct {
	GroupUin int64
	FileId   string
}

// PersistGroupFileInput identifies a temporary group file to make permanent.
type PersistGroupFileInput struct {
	GroupUin int64
	FileId   string
}

// CreateGroupFolderInput names a new folder in the group root directory.
type CreateGroupFolderInput struct {
	GroupUin   int64
	FolderName string
}

// CreateGroupFolderResult contains the server-assigned folder identifier.
type CreateGroupFolderResult struct {
	FolderId string
}

// RenameGroupFolderInput identifies a folder and its new name.
type RenameGroupFolderInput struct {
	GroupUin      int64
	FolderId      string
	NewFolderName string
}

// DeleteGroupFolderInput identifies a group folder to delete.
type DeleteGroupFolderInput struct {
	GroupUin int64
	FolderId string
}

// BroadcastGroupFileInput identifies an uploaded group file to announce.
type BroadcastGroupFileInput struct {
	GroupUin int64
	FileId   string
}

// BroadcastPrivateFileInput contains all metadata embedded in Acidify's
// Trans211 private-file message.
type BroadcastPrivateFileInput struct {
	FriendUin  int64
	FriendUid  string
	FileId     string
	FileMd510M []byte
	FileName   string
	FileSize   int64
	CrcMedia   string
}

// BroadcastPrivateFileResult is the PbSendMsg response. A non-zero Result is
// returned as data, matching Acidify rather than being converted to an error.
type BroadcastPrivateFileResult struct {
	Result   int32
	ErrMsg   string
	SendTime int64
	Sequence int64
}
