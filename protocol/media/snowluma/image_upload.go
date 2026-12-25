package snowluma

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/protocol/ext"
	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	PrivateImageCommandID = 1003
	GroupImageCommandID   = 1004
)

// ImageInput accepts either a readable source or a fingerprint-only fast
// upload. Source is the Go media-source alias; URL, ImageURL and FileID retain
// SnowLuma's element field names and fallback order.
type ImageInput struct {
	Source         string
	URL            string
	ImageURL       string
	FileID         string
	FileName       string
	FileSize       int64
	MD5Hex         string
	SHA1Hex        string
	Width          uint32
	Height         uint32
	PicFormat      uint32
	SubType        uint32
	Summary        string
	NoByteFallback bool
}

// PreparedImage contains the exact source metadata and bytes used by both the
// OIDB request and a subsequent Highway PUT. FastOnly bodies intentionally have
// no bytes; Pipeline rejects a server uKey instead of pretending it uploaded.
type PreparedImage struct {
	Body      MediaBody
	Hashes    MediaHashes
	FileName  string
	FileSize  int64
	Summary   string
	SubType   uint32
	Width     uint32
	Height    uint32
	PicFormat uint32
	FastOnly  bool
}

// ImageService owns source loading and the injected strict NTV2 transport.
// MaxBytes zero reads SnowLuma's process download settings, as loadBinarySource
// does in the TypeScript implementation.
type ImageService struct {
	Pipeline Pipeline
	Loader   Downloader
	MaxBytes int64
}

// NewImageService wires the production OIDB requester and ACK-strict Highway
// transport. Tests and embedders may instead inject Pipeline's small interfaces.
func NewImageService(extensionContext *ext.Context, uploader *highway.Uploader) ImageService {
	return ImageService{Pipeline: Pipeline{
		Requester: ExtensionRequester{Context: extensionContext},
		Highway:   HighwayAdapter{Uploader: uploader},
	}}
}

// Prepare loads and sniffs real image bytes, or validates a cached fingerprint.
// It never falls back from a missing source to an empty successful upload.
func (s ImageService) Prepare(ctx context.Context, input ImageInput) (*PreparedImage, error) {
	if input.NoByteFallback {
		return prepareImageFingerprint(input)
	}
	source := input.Source
	if source == "" {
		source = input.URL
	}
	if source == "" {
		source = input.ImageURL
	}
	if source == "" {
		source = input.FileID
	}
	if source == "" {
		return nil, errors.New("snowluma media: image source is empty")
	}
	maxBytes := s.MaxBytes
	if maxBytes == 0 {
		maxBytes = ProcessDownloadSettings().MaxBytes
	}
	loaded, err := s.Loader.Load(ctx, source, "image", maxBytes)
	if err != nil {
		return nil, err
	}
	hashes := ComputeMediaHashes(loaded.Bytes)
	format := DetectImageFormat(loaded.Bytes)
	name := input.FileName
	if name == "" {
		name = loaded.FileName
	}
	if name == "" {
		name = hashes.MD5Hex + imageExtension(format.Format)
	}
	summary := input.Summary
	if summary == "" {
		summary = imageSummary(input.SubType)
	}
	return &PreparedImage{
		Body: MemoryBody(loaded.Bytes), Hashes: hashes, FileName: name, FileSize: int64(len(loaded.Bytes)),
		Summary: summary, SubType: input.SubType, Width: format.Width, Height: format.Height,
		PicFormat: format.Format,
	}, nil
}

func prepareImageFingerprint(input ImageInput) (*PreparedImage, error) {
	if input.MD5Hex == "" || input.SHA1Hex == "" {
		return nil, errors.New("snowluma media: image fast-upload requires md5Hex + sha1Hex")
	}
	md5Sum, err := HexToBytes(input.MD5Hex)
	if err != nil {
		return nil, err
	}
	sha1Sum, err := HexToBytes(input.SHA1Hex)
	if err != nil {
		return nil, err
	}
	name := input.FileName
	if name == "" {
		name = input.MD5Hex + ".jpg"
	}
	format := input.PicFormat
	if format == 0 {
		format = 1000
	}
	summary := input.Summary
	if summary == "" {
		summary = imageSummary(input.SubType)
	}
	return &PreparedImage{
		Body: MediaBody{}, Hashes: MediaHashes{MD5: md5Sum, SHA1: sha1Sum, MD5Hex: input.MD5Hex, SHA1Hex: input.SHA1Hex},
		FileName: name, FileSize: input.FileSize, Summary: summary, SubType: input.SubType,
		Width: input.Width, Height: input.Height, PicFormat: format, FastOnly: true,
	}, nil
}

func imageSummary(subType uint32) string {
	if subType == 1 {
		return "[动画表情]"
	}
	return "[图片]"
}

func imageExtension(format uint32) string {
	switch format {
	case 1001:
		return ".png"
	case 1002:
		return ".webp"
	case 1005:
		return ".bmp"
	case 2000:
		return ".gif"
	default:
		return ".jpg"
	}
}

// BuildImagePicExtBizInfo applies this send's presentation. Group stickers use
// extData; C2C stickers carry the NotOnlineImagePbReserve bytes instead.
func BuildImagePicExtBizInfo(image *PreparedImage, isGroup bool) (wire.Message, error) {
	if image == nil {
		return nil, errors.New("snowluma media: invalid prepared image")
	}
	pic := wire.Message{"bizType": image.SubType, "textSummary": image.Summary}
	if isGroup {
		pic["extData"] = wire.Message{"subType": image.SubType, "textSummary": image.Summary}
		return pic, nil
	}
	reserve, err := wire.Marshal(proton.ElementNotOnlineImagePbReserveSchema, wire.Message{
		"subType": image.SubType, "summary": image.Summary,
	})
	if err != nil {
		return nil, fmt.Errorf("snowluma media: encode C2C image reserve: %w", err)
	}
	pic["bytesPbReserveC2c"] = reserve
	return pic, nil
}

// BuildImageUpload constructs SnowLuma's single-sub-file NTV2 image request.
// At most one tempGroupID is accepted; ext.Ntv2UploadRequest performs the final
// temp-session routing validation when the production requester is used.
func BuildImageUpload(image *PreparedImage, isGroup bool, target any, tempGroupID ...*uint64) (ext.Ntv2UploadRequestParams, []MediaSubFileUpload, error) {
	if image == nil || image.FileSize < 0 {
		return ext.Ntv2UploadRequestParams{}, nil, errors.New("snowluma media: invalid prepared image")
	}
	if len(tempGroupID) > 1 {
		return ext.Ntv2UploadRequestParams{}, nil, errors.New("snowluma media: multiple image temp-session groups")
	}
	var tempGroup *uint64
	if len(tempGroupID) == 1 {
		tempGroup = tempGroupID[0]
	}
	pic, err := BuildImagePicExtBizInfo(image, isGroup)
	if err != nil {
		return ext.Ntv2UploadRequestParams{}, nil, err
	}
	command, oidbCommand, scene := int32(PrivateImageCommandID), int32(0x11c5), uint32(1)
	if isGroup {
		command, oidbCommand, scene = GroupImageCommandID, 0x11c4, 2
	}
	params := ext.Ntv2UploadRequestParams{
		OIDBCmd: oidbCommand, IsGroup: isGroup, TargetIDOrUID: target, TempGroupID: tempGroup,
		RequestID: 1, BusinessType: 1, CompatQmsgSceneType: scene, Label: "image",
		UploadInfo: []wire.Message{{
			"fileInfo": wire.Message{
				"fileSize": uint32(image.FileSize), "fileHash": image.Hashes.MD5Hex, "fileSha1": image.Hashes.SHA1Hex,
				"fileName": image.FileName,
				"type":     wire.Message{"type": uint32(1), "picFormat": image.PicFormat, "videoFormat": uint32(0), "voiceFormat": uint32(0)},
				"width":    image.Width, "height": image.Height, "time": uint32(0), "original": uint32(1),
			},
			"subFileType": uint32(0),
		}},
		ExtBizInfo: wire.Message{
			"pic":   pic,
			"video": wire.Message{"bytesPbReserve": []byte{}},
			"ptt": wire.Message{
				"bytesReserve": []byte{}, "bytesPbReserve": []byte{}, "bytesGeneralFlags": []byte{},
			},
		},
	}
	uploads := []MediaSubFileUpload{{
		CommandID: command, Body: image.Body, MD5: image.Hashes.MD5, SHA1Blocks: [][]byte{image.Hashes.SHA1},
		FastOnlyError: "image fast-upload not available (server requires bytes)",
	}}
	return params, uploads, nil
}

// Upload performs the complete image upload and returns modern MsgInfo plus the
// validated download URL and metadata. The value input is not mutated; use
// UploadAndUpdate when retaining SnowLuma's self-sent element metadata behavior.
func (s ImageService) Upload(ctx context.Context, isGroup bool, target any, input ImageInput, tempGroupID ...*uint64) (UploadResult, error) {
	image, err := s.Prepare(ctx, input)
	if err != nil {
		return UploadResult{}, err
	}
	params, uploads, err := BuildImageUpload(image, isGroup, target, tempGroupID...)
	if err != nil {
		return UploadResult{}, err
	}
	upload, err := s.Pipeline.Run(ctx, params, uploads)
	if err != nil {
		return UploadResult{}, err
	}
	encoded, err := FinalizeMediaMsgInfo(upload, messageField(params.ExtBizInfo, "pic"))
	if err != nil {
		return UploadResult{}, err
	}
	bodies := messagesField(messageField(upload, "msgInfo"), "msgInfoBody")
	var firstBody wire.Message
	if len(bodies) != 0 {
		firstBody = bodies[0]
	}
	imageURL := NTImageURLFromMsgInfo(firstBody, isGroup)
	if imageURL == "" {
		return UploadResult{}, errors.New("snowluma media: image upload response is missing a download reference")
	}
	result := newUploadResult(
		encoded, upload, image.Hashes.MD5Hex, image.Hashes.SHA1Hex, image.FileName, image.FileSize,
		image.Width, image.Height, 0, 0, nil,
	)
	result.ImageURL = imageURL
	result.PicFormat = image.PicFormat
	result.SubType = image.SubType
	result.Summary = image.Summary
	return result, nil
}

// UploadAndUpdate mirrors uploadImageMsgInfo's successful Object.assign: the
// original element is changed only after OIDB, required Highway bytes, MsgInfo
// encoding and download-reference validation have all succeeded.
func (s ImageService) UploadAndUpdate(ctx context.Context, isGroup bool, target any, input *ImageInput, tempGroupID ...*uint64) (UploadResult, error) {
	if input == nil {
		return UploadResult{}, errors.New("snowluma media: nil image input")
	}
	result, err := s.Upload(ctx, isGroup, target, *input, tempGroupID...)
	if err != nil {
		return UploadResult{}, err
	}
	UpdateImageInput(input, result)
	return result, nil
}

// UploadMsgInfo is the element-builder-shaped convenience API. It returns the
// commonElem payload and updates input for the caller's self-sent history.
func (s ImageService) UploadMsgInfo(ctx context.Context, isGroup bool, target any, input *ImageInput, tempGroupID ...*uint64) ([]byte, error) {
	result, err := s.UploadAndUpdate(ctx, isGroup, target, input, tempGroupID...)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), result.MsgInfo...), nil
}

// UpdateImageInput applies SnowLuma's self-sent image metadata. FileID is the
// source file name, not the server fileUuid retained separately in MediaNode.
func UpdateImageInput(input *ImageInput, result UploadResult) {
	if input == nil {
		return
	}
	input.ImageURL = result.ImageURL
	input.FileID = result.FileName
	input.MD5Hex = result.MD5Hex
	input.SHA1Hex = result.SHA1Hex
	input.FileSize = result.FileSize
	input.FileName = result.FileName
	input.Width = result.Width
	input.Height = result.Height
	input.PicFormat = result.PicFormat
	input.SubType = result.SubType
	input.Summary = result.Summary
}

// ImageCommonElement builds the modern serviceType=48 outgoing element.
func ImageCommonElement(isGroup bool, msgInfo []byte) wire.Message {
	businessType := uint32(10)
	if isGroup {
		businessType = 20
	}
	return wire.Message{"commonElem": wire.Message{"serviceType": int32(48), "pbElem": msgInfo, "businessType": businessType}}
}

// NTImageURLFromMsgInfo uses picture.urlPath when supplied and otherwise
// reconstructs the multimedia download URL from index.fileUuid.
func NTImageURLFromMsgInfo(body wire.Message, isGroup bool) string {
	picture := messageField(body, "picture")
	if path := stringField(picture, "urlPath"); path != "" {
		domain := "multimedia.nt.qq.com.cn"
		if value, present := picture["domain"]; present {
			if text, ok := value.(string); ok {
				domain = text
			}
		}
		return "https://" + domain + path + stringField(messageField(picture, "ext"), "originalParameter")
	}
	fileID := stringField(messageField(body, "index"), "fileUuid")
	if fileID == "" {
		return ""
	}
	appID := "1406"
	if isGroup {
		appID = "1407"
	}
	return "https://multimedia.nt.qq.com.cn/download?appid=" + appID + "&fileid=" + encodeImageURLComponent(fileID)
}

func encodeImageURLComponent(value string) string {
	const hexadecimal = "0123456789ABCDEF"
	var encoded strings.Builder
	for i := 0; i < len(value); i++ {
		b := value[i]
		if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
			b == '-' || b == '_' || b == '.' || b == '!' || b == '~' || b == '*' || b == '\'' || b == '(' || b == ')' {
			encoded.WriteByte(b)
		} else {
			encoded.WriteByte('%')
			encoded.WriteByte(hexadecimal[b>>4])
			encoded.WriteByte(hexadecimal[b&15])
		}
	}
	return encoded.String()
}
