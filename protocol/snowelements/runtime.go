package snowelements

import (
	"context"
	"errors"

	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/protocol/ext"
	snowmedia "github.com/wzaidev/gooq/protocol/media/snowluma"
	snowprotocol "github.com/wzaidev/gooq/protocol/snowluma"
	"github.com/wzaidev/gooq/snowluma/bridge"
)

// Runtime binds SnowLuma's real media and system-face services to an outbound
// SendContext. It performs no network operation until a builder needs it.
type Runtime struct {
	Account    *bridge.Context
	Extensions *ext.Context
	Uploader   *highway.Uploader
	Faces      *snowprotocol.SysFaceStore
	FaceSender snowprotocol.OidbSender

	VideoProbe      snowmedia.VideoProbe
	WaveformDecoder snowmedia.WaveformDecoder
	FFmpeg          snowmedia.SilkAddon
	PTTTempDir      string
}

// Bind installs the production image/video/PTT uploaders and authoritative
// system-face resolver. All required services must be real; Bind never replaces
// a missing transport with a successful fake result.
func (r Runtime) Bind(send *SendContext) error {
	if send == nil {
		return errors.New("snowelements: nil send context")
	}
	if r.Account == nil || r.Account.Identity == nil {
		return errors.New("snowelements: account identity is required")
	}
	if r.Extensions == nil || r.Extensions.Sender == nil {
		return errors.New("snowelements: real extension sender is required")
	}
	if r.Uploader == nil {
		return errors.New("snowelements: real Highway uploader is required")
	}
	pipeline := snowmedia.Pipeline{
		Requester: snowmedia.ExtensionRequester{Context: r.Extensions},
		Highway:   snowmedia.HighwayAdapter{Uploader: r.Uploader},
	}
	images := snowmedia.ImageService{Pipeline: pipeline}
	videos := snowmedia.VideoService{Pipeline: pipeline, Probe: r.VideoProbe}
	voices := snowmedia.PTTService{Pipeline: pipeline, Decoder: r.WaveformDecoder}

	send.Identity = r.Account.Identity
	send.Files = r.Account
	send.UploadImage = func(ctx context.Context, request MediaUploadRequest) ([]byte, error) {
		input := imageInputFromElement(request.Element)
		isGroup, target := runtimeUploadTarget(request)
		var result snowmedia.UploadResult
		var err error
		if request.TempGroupID != nil {
			result, err = images.UploadAndUpdate(ctx, isGroup, target, &input, request.TempGroupID)
		} else {
			result, err = images.UploadAndUpdate(ctx, isGroup, target, &input)
		}
		if err != nil {
			return nil, err
		}
		updateElementAfterUpload(request.Element, result)
		request.Element["imageUrl"] = result.ImageURL
		request.Element["fileId"] = result.FileName
		request.Element["picFormat"] = result.PicFormat
		request.Element["subType"] = result.SubType
		request.Element["summary"] = result.Summary
		return append([]byte(nil), result.MsgInfo...), nil
	}
	send.UploadVideo = func(ctx context.Context, request MediaUploadRequest) ([]byte, error) {
		input := videoInputFromElement(request.Element)
		isGroup, target := runtimeUploadTarget(request)
		result, err := videos.Upload(ctx, isGroup, target, input)
		if err != nil {
			return nil, err
		}
		updateElementAfterUpload(request.Element, result)
		return append([]byte(nil), result.MsgInfo...), nil
	}
	send.UploadVoice = func(ctx context.Context, request MediaUploadRequest) (VoiceUploadResult, error) {
		input := pttInputFromElement(request.Element)
		isGroup, target := runtimeUploadTarget(request)
		if input.NoByteFallback {
			result, err := voices.Upload(ctx, isGroup, target, input)
			if err != nil {
				return VoiceUploadResult{}, err
			}
			updateElementAfterUpload(request.Element, result)
			return VoiceUploadResult{
				MsgInfo: append([]byte(nil), result.MsgInfo...), CompatQMsg: append([]byte(nil), result.CompatQMsg...),
			}, nil
		}
		source := input.Source
		if source == "" {
			source = input.FileID
		}
		stager := snowmedia.NewStager(r.PTTTempDir)
		staged, err := stager.Stage(ctx, source, snowmedia.ProcessDownloadSettings().MaxBytes)
		if err != nil {
			return VoiceUploadResult{}, err
		}
		defer staged.Cleanup()
		result, err := voices.UploadFile(ctx, isGroup, target, staged.FilePath, input, snowmedia.PTTFileOptions{
			Addon: r.FFmpeg, TempDir: r.PTTTempDir,
		})
		if err != nil {
			return VoiceUploadResult{}, err
		}
		updateElementAfterUpload(request.Element, result)
		return VoiceUploadResult{
			MsgInfo: append([]byte(nil), result.MsgInfo...), CompatQMsg: append([]byte(nil), result.CompatQMsg...),
		}, nil
	}

	faces := r.Faces
	if faces == nil {
		faces = snowprotocol.NewSysFaceStore()
	}
	faceSender := r.FaceSender
	if faceSender == nil {
		faceSender = r.Extensions.Sender
	}
	send.ResolveFace = func(ctx context.Context, faceID int64) (FaceWire, error) {
		resolved, err := faces.ResolveWire(ctx, faceSender, int(faceID))
		if err != nil {
			return FaceWire{}, err
		}
		return FaceWire{
			Kind: FaceWireKind(resolved.Kind), PackID: resolved.PackID,
			StickerID: resolved.StickerID, StickerType: int64(resolved.StickerType),
		}, nil
	}
	return nil
}

func runtimeUploadTarget(request MediaUploadRequest) (bool, any) {
	if request.GroupID != nil {
		return true, *request.GroupID
	}
	return false, request.UserUID
}

func runtimeString(element Element, name string) string { return stringValue(element[name]) }
func runtimeInt64(element Element, name string) int64 {
	value, _ := integerValue(element, name)
	return value
}
func runtimeUint32(element Element, name string) uint32 { return uint32(runtimeInt64(element, name)) }
func runtimeBool(element Element, name string) bool {
	value, _ := element[name].(bool)
	return value
}

func imageInputFromElement(element Element) snowmedia.ImageInput {
	return snowmedia.ImageInput{
		Source: runtimeString(element, "url"), URL: runtimeString(element, "url"),
		ImageURL: runtimeString(element, "imageUrl"), FileID: runtimeString(element, "fileId"),
		FileName: runtimeString(element, "fileName"), FileSize: runtimeInt64(element, "fileSize"),
		MD5Hex: runtimeString(element, "md5Hex"), SHA1Hex: runtimeString(element, "sha1Hex"),
		Width: runtimeUint32(element, "width"), Height: runtimeUint32(element, "height"),
		PicFormat: runtimeUint32(element, "picFormat"), SubType: runtimeUint32(element, "subType"),
		Summary: runtimeString(element, "summary"), NoByteFallback: runtimeBool(element, "noByteFallback"),
	}
}

func videoInputFromElement(element Element) snowmedia.VideoInput {
	return snowmedia.VideoInput{
		Source: runtimeString(element, "url"), FileID: runtimeString(element, "fileId"),
		FileName: runtimeString(element, "fileName"), FileSize: runtimeInt64(element, "fileSize"),
		FileHash: runtimeString(element, "fileHash"), MD5Hex: runtimeString(element, "md5Hex"),
		SHA1Hex: runtimeString(element, "sha1Hex"), Width: runtimeUint32(element, "width"),
		Height: runtimeUint32(element, "height"), Duration: runtimeUint32(element, "duration"),
		VideoFormat: runtimeUint32(element, "videoFormat"), NoByteFallback: runtimeBool(element, "noByteFallback"),
		ThumbSource: runtimeString(element, "thumbUrl"),
	}
}

func pttInputFromElement(element Element) snowmedia.PTTInput {
	return snowmedia.PTTInput{
		Source: runtimeString(element, "url"), FileID: runtimeString(element, "fileId"),
		FileName: runtimeString(element, "fileName"), FileSize: runtimeInt64(element, "fileSize"),
		MD5Hex: runtimeString(element, "md5Hex"), SHA1Hex: runtimeString(element, "sha1Hex"),
		Duration: runtimeUint32(element, "duration"), VoiceFormat: runtimeUint32(element, "voiceFormat"),
		NoByteFallback: runtimeBool(element, "noByteFallback"),
	}
}

func updateElementAfterUpload(element Element, result snowmedia.UploadResult) {
	if element == nil {
		return
	}
	// This function runs only after complete success, so self-sent metadata can
	// never be manufactured from a failed upload or a missing download reference.
	element["fileName"] = result.FileName
	element["fileSize"] = result.FileSize
	element["md5Hex"] = result.MD5Hex
	element["sha1Hex"] = result.SHA1Hex
	element["width"] = result.Width
	element["height"] = result.Height
	element["duration"] = result.Duration
	if result.MediaNode != nil {
		element["mediaNode"] = result.MediaNode
	}
}
