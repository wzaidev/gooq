package flash

import (
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wzaidev/gooq/common/media"
	"github.com/wzaidev/gooq/protocol/service"
)

const (
	// ChunkSize is the required FlashTransfer slice size.
	ChunkSize = 1024 * 1024
	// MaxFileSize is the largest size representable by the uint32 file and
	// slice-offset fields used by the 0x12a9 and sliceupload protocols.
	MaxFileSize = int64(^uint32(0))

	MainAppID     uint32 = 14901
	JPGThumbAppID uint32 = 14902
	PNGThumbAppID uint32 = 14903

	DefaultSliceUploadURL = "https://multimedia.qfile.qq.com/sliceupload"
	DefaultShareOrigin    = "https://qfile.qq.com"

	DefaultSliceTimeout    = 2 * time.Minute
	DefaultShareTimeout    = 20 * time.Second
	DefaultDownloadTimeout = 2 * time.Minute
	FileIDTTL              = uint32(1209600)
)

var (
	ErrNoDownloadURL = errors.New("flash: no download URL available")
	ErrSourceChanged = errors.New("flash: source changed between hashing and upload")
)

// UploaderInfo identifies the account creating a fileset. UID is required by
// the server; callers should resolve it through their normal identity service.
type UploaderInfo struct {
	UIN      string
	Nickname string
	UID      string
}

// Client orchestrates FlashTransfer operations. The zero value uses production
// URLs and default timeouts, but Dispatcher and uploader identity are still
// required by the operations that need them.
type Client struct {
	Dispatcher *service.Dispatcher
	Uploader   UploaderInfo

	HTTPClient      *http.Client
	SliceUploadURL  string
	OIDBTimeout     time.Duration
	SliceTimeout    time.Duration
	ShareTimeout    time.Duration
	DownloadTimeout time.Duration

	// DownloadRetryDelays is used after the immediate 0x93d4 lookup while the
	// main file ID is not yet visible. nil selects SnowLuma's 1s/2s/4s/4s
	// schedule; a non-nil empty slice disables retries.
	DownloadRetryDelays []time.Duration

	// Now and Random are injectable for deterministic protocol tests. Nil uses
	// time.Now and crypto/rand.Reader respectively.
	Now    func() time.Time
	Random io.Reader

	// OnProgress runs only after a slice has received a validated success
	// response. A seconds-pass reports the complete file without an HTTP slice.
	OnProgress func(Progress)

	prepareSeq  atomic.Uint32
	applySeq    atomic.Uint32
	downloadSeq atomic.Uint32
	seqOnce     sync.Once
	randomMu    sync.Mutex
}

// Progress describes confirmed upload progress for one main file.
type Progress struct {
	FilesetUUID string
	FileUUID    string
	FileName    string
	FileIndex   uint32
	Uploaded    int64
	Total       int64
}

func NewClient(dispatcher *service.Dispatcher, uploader UploaderInfo) *Client {
	client := &Client{Dispatcher: dispatcher, Uploader: uploader}
	client.initSequences()
	return client
}

func (c *Client) initSequences() {
	c.seqOnce.Do(func() {
		c.prepareSeq.Store(200)
		c.applySeq.Store(100)
		c.downloadSeq.Store(300)
	})
}

func (c *Client) nextPrepareSequence() uint32 {
	c.initSequences()
	return c.prepareSeq.Add(1) - 1
}

func (c *Client) nextApplySequence() uint32 {
	c.initSequences()
	return c.applySeq.Add(1) - 1
}

func (c *Client) nextDownloadSequence() uint32 {
	c.initSequences()
	return c.downloadSeq.Add(1) - 1
}

// FileInput is one reusable source in a multi-file fileset. Name is the actual
// file name sent in commit/prepare/apply, not the optional fileset title.
type FileInput struct {
	Source media.MediaSource
	Name   string
	// FileUUID may be supplied to resume or deterministically test a flow. An
	// empty value generates a fresh RFC 4122 version-4 UUID.
	FileUUID string
}

// CreateRequest describes a complete create/commit/prepare/apply/slice/status
// transaction. Name is the fileset card title; when blank, SnowLuma's naming
// rule is applied to the individual file names.
type CreateRequest struct {
	Files []FileInput
	Name  string
}

// CreateResult preserves all creation values returned by 0x93cf.
type CreateResult struct {
	FilesetUUID string
	UploadKey   string
	ShareURL    string
	Expire      uint64
	TTL         uint32
}

// FilesetEntry is the public form of FlashFileEntry returned by list/detail.
type FilesetEntry struct {
	FilesetUUID string
	FileName    string
	OrigName    string
	FileType    uint32
	FileSize    uint64
	ShareURL    string
	FileID      string
	DownloadURL string
}

// FileMeta is one file returned by 0x93d4. FileID can temporarily be empty
// immediately after creation; ResolveDownload handles that server delay.
type FileMeta struct {
	FileIndex   uint32
	FileID      string
	FilesetUUID string
	FileUUID    string
	FileName    string
	FileSize    uint64
}

// DownloadInfo is a resolved main-file URL and its metadata.
type DownloadInfo struct {
	URL         string
	FileName    string
	FileSize    uint64
	FileIndex   uint32
	FilesetUUID string
	FileUUID    string
	FileID      string
}

// DownloadResult additionally reports the exact number of bytes written.
type DownloadResult struct {
	DownloadInfo
	BytesWritten int64
}

// ApplyFilesetInput creates a fileset.
type ApplyFilesetInput struct {
	FileName string
	OrigName string
	FileSize uint64
	TypeCode uint32
	Uploader UploaderInfo
}

// ApplyFilesetResult is the raw successful 0x93cf response.
type ApplyFilesetResult = CreateResult

// CommitEntry is one file in the single 0x93d0 commit for a fileset.
type CommitEntry struct {
	FileUUID   string
	FileName   string
	OrigName   string
	FileSize   uint64
	FormatCode uint32
	FileIndex  uint32
}

type CommitFileInput struct {
	FilesetUUID string
	Entries     []CommitEntry
}

type CommitFileResult struct {
	Field1      uint32
	FilesetUUID string
	UploadKey   string
}

type FilesetInput struct {
	FilesetUUID string
}

type SetStatusInput struct {
	FilesetUUID string
	// Nil selects the normal completed status 6. A pointer preserves an
	// explicitly requested zero, as in SnowLuma's nullable parameter.
	Status *uint32
}

type RenameFileInput struct {
	FilesetUUID string
	NewName     string
}

type ListFilesetsInput struct {
	Field1 *uint32
	Field3 *uint32
}

// ThumbnailType changes the fixed 0x12a9 fields used for associated thumbnails.
type ThumbnailType uint8

const (
	ThumbnailNone ThumbnailType = iota
	ThumbnailPNG
	ThumbnailJPG
)

type PrepareUploadInput struct {
	Sequence    uint32
	FilesetUUID string
	FileUUID    string
	FileName    string
	FileSize    uint32
	SHA1        string
	FileIndex   uint32
	FormatCode  uint32
	Thumbnail   ThumbnailType
	Width       uint32
	Height      uint32
}

type ApplyUploadInput struct {
	Sequence    uint32
	Timestamp   uint32
	FilesetUUID string
	FileUUID    string
	FileID      string
	FileName    string
	FileSize    uint32
	MD5         string
	SHA1        string
	FileIndex   uint32
	FormatCode  uint32
	Thumbnail   ThumbnailType
	Width       uint32
	Height      uint32
}

type SendInput struct {
	FilesetUUID string
	TargetUID   string
	GroupUin    uint32
}

type GetDownloadInput struct {
	Sequence    uint32
	FilesetUUID string
	FileUUID    string
	FileID      string
	FileName    string
}
