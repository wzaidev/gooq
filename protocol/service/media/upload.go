package media

import (
	"fmt"
	"math/rand/v2"
	"strings"

	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const (
	CommandPrivateImageUpload  = "OidbSvcTrpcTcp.0x11c5_100"
	CommandGroupImageUpload    = "OidbSvcTrpcTcp.0x11c4_100"
	CommandPrivateRecordUpload = "OidbSvcTrpcTcp.0x126d_100"
	CommandGroupRecordUpload   = "OidbSvcTrpcTcp.0x126e_100"
	CommandPrivateVideoUpload  = "OidbSvcTrpcTcp.0x11e9_100"
	CommandGroupVideoUpload    = "OidbSvcTrpcTcp.0x11ea_100"
)

// ImageUploadRequest is RichMediaUpload.ImageUploadRequest plus the client
// identity and an optional deterministic random ID. SelfUID is required by
// private scenes on the wire, while GroupUIN is used only by GroupImage.
// ClientRandomID nil selects a fresh signed 64-bit random value; a non-nil
// pointer, including a pointer to zero, is encoded as supplied.
type ImageUploadRequest struct {
	SelfUID        string
	GroupUIN       int64
	ClientRandomID *int64
	ImageSize      int64
	ImageMD5       string
	ImageSHA1      string
	ImageExt       string
	Width          int32
	Height         int32
	PicFormat      int32
	SubType        int32
	TextSummary    string
}

// RecordUploadRequest is RichMediaUpload.RecordUploadRequest with client
// identity and optional deterministic randomness.
type RecordUploadRequest struct {
	SelfUID        string
	GroupUIN       int64
	ClientRandomID *int64
	AudioSize      int64
	AudioMD5       string
	AudioSHA1      string
	AudioDuration  int32
}

// VideoUploadRequest is RichMediaUpload.VideoUploadRequest with client
// identity and optional deterministic randomness.
type VideoUploadRequest struct {
	SelfUID            string
	GroupUIN           int64
	ClientRandomID     *int64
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
}

type uploadSpec struct {
	name                string
	oidbCommand         int32
	requestID           int32
	businessType        int32
	group               bool
	compatQMsgSceneType int32
}

var (
	privateImageUploadSpec  = uploadSpec{name: "PrivateImage", oidbCommand: 0x11c5, requestID: 1, businessType: 1, compatQMsgSceneType: 1}
	groupImageUploadSpec    = uploadSpec{name: "GroupImage", oidbCommand: 0x11c4, requestID: 1, businessType: 1, group: true, compatQMsgSceneType: 2}
	privateRecordUploadSpec = uploadSpec{name: "PrivateRecord", oidbCommand: 0x126d, requestID: 4, businessType: 3, compatQMsgSceneType: 1}
	groupRecordUploadSpec   = uploadSpec{name: "GroupRecord", oidbCommand: 0x126e, requestID: 1, businessType: 3, group: true, compatQMsgSceneType: 2}
	privateVideoUploadSpec  = uploadSpec{name: "PrivateVideo", oidbCommand: 0x11e9, requestID: 3, businessType: 2, compatQMsgSceneType: 2}
	groupVideoUploadSpec    = uploadSpec{name: "GroupVideo", oidbCommand: 0x11ea, requestID: 3, businessType: 2, group: true, compatQMsgSceneType: 2}
)

// RichMediaUpload contains all six Acidify upload service variants. Every
// upload uses OIDB subcommand 100 and reserved=true.
var RichMediaUpload = struct {
	PrivateImage  *service.FuncService[ImageUploadRequest, UploadResponse]
	GroupImage    *service.FuncService[ImageUploadRequest, UploadResponse]
	PrivateRecord *service.FuncService[RecordUploadRequest, UploadResponse]
	GroupRecord   *service.FuncService[RecordUploadRequest, UploadResponse]
	PrivateVideo  *service.FuncService[VideoUploadRequest, UploadResponse]
	GroupVideo    *service.FuncService[VideoUploadRequest, UploadResponse]
}{
	PrivateImage:  NewPrivateImageUpload(),
	GroupImage:    NewGroupImageUpload(),
	PrivateRecord: NewPrivateRecordUpload(),
	GroupRecord:   NewGroupRecordUpload(),
	PrivateVideo:  NewPrivateVideoUpload(),
	GroupVideo:    NewGroupVideoUpload(),
}

// Individual aliases are provided for callers that do not use the grouped API.
var (
	PrivateImageUpload  = RichMediaUpload.PrivateImage
	GroupImageUpload    = RichMediaUpload.GroupImage
	PrivateRecordUpload = RichMediaUpload.PrivateRecord
	GroupRecordUpload   = RichMediaUpload.GroupRecord
	PrivateVideoUpload  = RichMediaUpload.PrivateVideo
	GroupVideoUpload    = RichMediaUpload.GroupVideo
)

func NewPrivateImageUpload() *service.FuncService[ImageUploadRequest, UploadResponse] {
	return newImageUpload(privateImageUploadSpec)
}

func NewGroupImageUpload() *service.FuncService[ImageUploadRequest, UploadResponse] {
	return newImageUpload(groupImageUploadSpec)
}

func NewPrivateRecordUpload() *service.FuncService[RecordUploadRequest, UploadResponse] {
	return newRecordUpload(privateRecordUploadSpec)
}

func NewGroupRecordUpload() *service.FuncService[RecordUploadRequest, UploadResponse] {
	return newRecordUpload(groupRecordUploadSpec)
}

func NewPrivateVideoUpload() *service.FuncService[VideoUploadRequest, UploadResponse] {
	return newVideoUpload(privateVideoUploadSpec)
}

func NewGroupVideoUpload() *service.FuncService[VideoUploadRequest, UploadResponse] {
	return newVideoUpload(groupVideoUploadSpec)
}

// Acidify-named constructor aliases.
func NewRichMediaUploadPrivateImage() *service.FuncService[ImageUploadRequest, UploadResponse] {
	return NewPrivateImageUpload()
}
func NewRichMediaUploadGroupImage() *service.FuncService[ImageUploadRequest, UploadResponse] {
	return NewGroupImageUpload()
}
func NewRichMediaUploadPrivateRecord() *service.FuncService[RecordUploadRequest, UploadResponse] {
	return NewPrivateRecordUpload()
}
func NewRichMediaUploadGroupRecord() *service.FuncService[RecordUploadRequest, UploadResponse] {
	return NewGroupRecordUpload()
}
func NewRichMediaUploadPrivateVideo() *service.FuncService[VideoUploadRequest, UploadResponse] {
	return NewPrivateVideoUpload()
}
func NewRichMediaUploadGroupVideo() *service.FuncService[VideoUploadRequest, UploadResponse] {
	return NewGroupVideoUpload()
}

func newImageUpload(spec uploadSpec) *service.FuncService[ImageUploadRequest, UploadResponse] {
	return service.NewOIDBService(spec.oidbCommand, 100, true, func(request ImageUploadRequest) ([]byte, error) {
		info := FileInfo{
			FileSize: request.ImageSize,
			FileHash: request.ImageMD5,
			FileSHA1: request.ImageSHA1,
			FileName: strings.ToUpper(request.ImageMD5) + request.ImageExt,
			Type: FileType{
				Type: 1, PicFormat: request.PicFormat,
			},
			Width: request.Width, Height: request.Height, Original: 1,
		}
		summary := request.TextSummary
		if summary == "" {
			if request.SubType == 1 {
				summary = "[动画表情]"
			} else {
				summary = "[图片]"
			}
		}
		pic := wire.Message{"bizType": request.SubType, "textSummary": summary}
		if !spec.group && request.SubType != 0 {
			pic["bytesPbReserveC2C"] = wire.Message{"subType": request.SubType}
		}
		if spec.group && request.SubType != 0 {
			pic["bytesPbReserveTroop"] = wire.Message{"subType": request.SubType}
		}
		body, err := buildBaseUploadRequest(spec, request.SelfUID, request.GroupUIN,
			[]wire.Message{uploadInfoMessage(info, 0)}, wire.Message{"pic": pic}, randomID(request.ClientRandomID))
		if err != nil {
			return nil, fmt.Errorf("media: encode %s upload: %w", spec.name, err)
		}
		return body, nil
	}, parseUploadResponse)
}

func newRecordUpload(spec uploadSpec) *service.FuncService[RecordUploadRequest, UploadResponse] {
	return service.NewOIDBService(spec.oidbCommand, 100, true, func(request RecordUploadRequest) ([]byte, error) {
		info := FileInfo{
			FileSize: request.AudioSize,
			FileHash: request.AudioMD5,
			FileSHA1: request.AudioSHA1,
			FileName: request.AudioMD5 + ".amr",
			Type:     FileType{Type: 3, VoiceFormat: 1},
			Time:     request.AudioDuration,
		}
		ptt := wire.Message{
			"bytesGeneralFlags": []byte{0x9a, 0x01, 0x0b, 0xaa, 0x03, 0x08, 0x08, 0x04, 0x12, 0x04, 0x00, 0x00, 0x00, 0x00},
		}
		if spec.group {
			ptt["bytesPbReserve"] = []byte{0x08, 0x00, 0x38, 0x00}
			ptt["bytesGeneralFlags"] = []byte{0x9a, 0x01, 0x07, 0xaa, 0x03, 0x04, 0x08, 0x08, 0x12, 0x00}
		} else {
			ptt["bytesReserve"] = []byte{0x08, 0x00, 0x38, 0x00}
		}
		body, err := buildBaseUploadRequest(spec, request.SelfUID, request.GroupUIN,
			[]wire.Message{uploadInfoMessage(info, 0)}, wire.Message{"ptt": ptt}, randomID(request.ClientRandomID))
		if err != nil {
			return nil, fmt.Errorf("media: encode %s upload: %w", spec.name, err)
		}
		return body, nil
	}, parseUploadResponse)
}

func newVideoUpload(spec uploadSpec) *service.FuncService[VideoUploadRequest, UploadResponse] {
	return service.NewOIDBService(spec.oidbCommand, 100, true, func(request VideoUploadRequest) ([]byte, error) {
		video := FileInfo{
			FileSize: request.VideoSize,
			FileHash: request.VideoMD5,
			FileSHA1: request.VideoSHA1,
			FileName: "video.mp4",
			Type:     FileType{Type: 2},
			Width:    request.VideoWidth,
			Height:   request.VideoHeight,
			Time:     request.VideoDuration,
		}
		thumbnail := FileInfo{
			FileSize: request.ThumbnailSize,
			FileHash: request.ThumbnailMD5,
			FileSHA1: request.ThumbnailSHA1,
			FileName: "video." + request.ThumbnailExt,
			Type:     FileType{Type: 1, PicFormat: request.ThumbnailPicFormat},
			Width:    request.VideoWidth,
			Height:   request.VideoHeight,
		}
		ext := wire.Message{"video": wire.Message{"bytesPbReserve": []byte{0x80, 0x01, 0x00}}}
		body, err := buildBaseUploadRequest(spec, request.SelfUID, request.GroupUIN,
			[]wire.Message{uploadInfoMessage(video, 0), uploadInfoMessage(thumbnail, 100)}, ext, randomID(request.ClientRandomID))
		if err != nil {
			return nil, fmt.Errorf("media: encode %s upload: %w", spec.name, err)
		}
		return body, nil
	}, parseUploadResponse)
}

func buildBaseUploadRequest(spec uploadSpec, selfUID string, groupUIN int64, uploadInfo []wire.Message, extBizInfo wire.Message, clientRandomID int64) ([]byte, error) {
	scene := wire.Message{
		"requestType":  int32(2),
		"businessType": spec.businessType,
	}
	if spec.group {
		scene["sceneType"] = int32(2)
		if groupUIN != 0 {
			scene["group"] = wire.Message{"groupUin": groupUIN}
		}
	} else {
		scene["sceneType"] = int32(1)
		scene["c2C"] = wire.Message{"accountType": int32(2), "targetUid": selfUID}
	}
	return marshalRichMediaRequest(wire.Message{
		"reqHead": wire.Message{
			"common": wire.Message{"requestId": spec.requestID, "command": int32(100)},
			"scene":  scene,
			"client": wire.Message{"agentType": int32(2)},
		},
		"upload": wire.Message{
			"uploadInfo":             uploadInfo,
			"tryFastUploadCompleted": true,
			"clientRandomId":         clientRandomID,
			"compatQMsgSceneType":    spec.compatQMsgSceneType,
			"extBizInfo":             extBizInfo,
		},
	})
}

func randomID(explicit *int64) int64 {
	if explicit != nil {
		return *explicit
	}
	return int64(rand.Uint64())
}
