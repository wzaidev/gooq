package message

import (
	"context"
	"errors"
	"math/rand"

	"github.com/wzaidev/gooq/wire"
)

var (
	ErrUIDResolverRequired     = errors.New("message: UID resolver is required for a user mention")
	ErrReplyResolverRequired   = errors.New("message: reply resolver is required")
	ErrReplyNotFound           = errors.New("message: replied message was not found")
	ErrReplyRawMessageRequired = errors.New("message: replied message has no raw CommonMessage")
	ErrMediaUploaderRequired   = errors.New("message: media uploader is required")
	ErrForwardUploaderRequired = errors.New("message: forward uploader is required")
	ErrUnsupportedScene        = errors.New("message: unsupported message scene")
	ErrInvalidSegment          = errors.New("message: invalid segment")
)

// UIDResolver supplies the UID needed by a user mention. It is deliberately an
// interface because resolving a UIN can require a stateful bot service call.
type UIDResolver interface {
	UIDByUIN(ctx context.Context, uin int64) (string, error)
}

type UIDResolverFunc func(context.Context, int64) (string, error)

func (f UIDResolverFunc) UIDByUIN(ctx context.Context, uin int64) (string, error) {
	return f(ctx, uin)
}

// ReplyRequest identifies the message that an outgoing reply refers to.
type ReplyRequest struct {
	Scene    MessageScene
	PeerUIN  int64
	PeerUID  string
	Sequence int64
}

// ReplyResolver loads one parsed message and its raw protobuf body.
type ReplyResolver interface {
	ResolveReply(ctx context.Context, request ReplyRequest) (*BotIncomingMessage, error)
}

type ReplyResolverFunc func(context.Context, ReplyRequest) (*BotIncomingMessage, error)

func (f ReplyResolverFunc) ResolveReply(ctx context.Context, request ReplyRequest) (*BotIncomingMessage, error) {
	return f(ctx, request)
}

// MediaUploadResult is the part of NTV2RichMedia UploadResp needed by element
// construction. Implementations are responsible for OIDB negotiation and any
// required Highway/FlashTransfer upload before returning success.
type MediaUploadResult struct {
	MsgInfoBuf []byte
	CompatQMsg []byte
}

// ImageUploadRequest preserves RichMediaUpload.ImageUploadRequest and carries
// the source/metadata needed by a transport implementation. GroupUIN is nil for
// friend uploads.
type ImageUploadRequest struct {
	Source      MediaSource
	Metadata    MediaMetadata
	ImageSize   int64
	ImageMD5    string
	ImageSHA1   string
	ImageExt    string
	Width       int32
	Height      int32
	PicFormat   int32
	SubType     int32
	TextSummary string
	GroupUIN    *int64
}

type RecordUploadRequest struct {
	Source        MediaSource
	Metadata      MediaMetadata
	AudioSize     int64
	AudioMD5      string
	AudioSHA1     string
	AudioDuration int32
	GroupUIN      *int64
}

type VideoUploadRequest struct {
	Source             MediaSource
	Metadata           MediaMetadata
	ThumbSource        MediaSource
	ThumbMetadata      MediaMetadata
	VideoSize          int64
	VideoMD5           string
	VideoSHA1          string
	VideoWidth         int32
	VideoHeight        int32
	VideoDuration      int32
	ThumbnailSize      int64
	ThumbnailMD5       string
	ThumbnailSHA1      string
	ThumbnailExt       string
	ThumbnailPicFormat int32
	GroupUIN           *int64
}

// MediaUploader encapsulates all media service and upload side effects. A nil
// MediaUploader never causes a fabricated MsgInfoBuf or download URL.
type MediaUploader interface {
	UploadImage(ctx context.Context, request ImageUploadRequest) (MediaUploadResult, error)
	UploadRecord(ctx context.Context, request RecordUploadRequest) (MediaUploadResult, error)
	UploadVideo(ctx context.Context, request VideoUploadRequest) (MediaUploadResult, error)
}

// ForwardUploadRequest contains the forged CommonMessages for SendLongMsg.
// NestedForwardTrace maps each nested card's uniseq to its messages. As in
// Acidify, only the outermost upload receives the accumulated trace; nested
// upload calls receive an empty map.
type ForwardUploadRequest struct {
	Scene              MessageScene
	PeerUIN            int64
	PeerUID            string
	Messages           []wire.Message
	NestedForwardTrace map[string][]wire.Message
}

// ForwardUploader uploads merged-forward messages and returns their server
// resource ID. It normally wraps SendLongMsg.
type ForwardUploader interface {
	UploadForward(ctx context.Context, request ForwardUploadRequest) (resID string, err error)
}

type ForwardUploaderFunc func(context.Context, ForwardUploadRequest) (string, error)

func (f ForwardUploaderFunc) UploadForward(ctx context.Context, request ForwardUploadRequest) (string, error) {
	return f(ctx, request)
}

// BuildOptions supplies context that cannot be derived from pure segment data.
type BuildOptions struct {
	Scene   MessageScene
	PeerUIN int64
	PeerUID string
	BotUID  string

	UIDResolver     UIDResolver
	ReplyResolver   ReplyResolver
	FaceDetails     map[string]BotFaceDetail
	MediaUploader   MediaUploader
	ForwardUploader ForwardUploader

	// Rand controls forward UUIDs and forged message identifiers. Nil uses a
	// time-seeded source. Tests may provide a deterministic source.
	Rand *rand.Rand
}

// ParseOptions supplies bot-local face metadata and nested-forward context.
type ParseOptions struct {
	SelfUIN     int64
	FaceDetails map[string]BotFaceDetail

	// ForwardOuterResID is the real outer resource ID while parsing an item
	// from PbMultiMsgTransmit. ForwardAvailableFileNames is the complete set of
	// item fileName values in that package.
	ForwardOuterResID         string
	ForwardAvailableFileNames []string
}
