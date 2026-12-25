package androidlogin

import (
	"context"
	"errors"
	"fmt"

	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/message"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	mediaservice "github.com/wzaidev/gooq/protocol/service/media"
	"github.com/wzaidev/gooq/wire"
)

// AndroidMediaUploader is the concrete message.MediaUploader used by
// AndroidBot. Upload negotiation goes through the existing rich-media services.
// Images and records use Highway, main videos use FlashTransfer appID 1413/1415,
// and video thumbnails use Highway. Empty server uKeys retain AbstractBot's
// fast-upload behavior and skip the corresponding data transfer.
type AndroidMediaUploader struct{ Bot *AndroidBot }

func (u *AndroidMediaUploader) UploadImage(ctx context.Context, request message.ImageUploadRequest) (message.MediaUploadResult, error) {
	groupUIN, group := androidGroupValue(request.GroupUIN)
	_, selfUID := u.Bot.sessionIdentity()
	input := mediaservice.ImageUploadRequest{
		SelfUID: selfUID, GroupUIN: groupUIN, ImageSize: request.ImageSize,
		ImageMD5: request.ImageMD5, ImageSHA1: request.ImageSHA1, ImageExt: request.ImageExt,
		Width: request.Width, Height: request.Height, PicFormat: request.PicFormat,
		SubType: request.SubType, TextSummary: request.TextSummary,
	}
	var svc *service.FuncService[mediaservice.ImageUploadRequest, mediaservice.UploadResponse]
	commandID := int32(1003)
	if group {
		svc = mediaservice.RichMediaUpload.GroupImage
		commandID = 1004
	} else {
		svc = mediaservice.RichMediaUpload.PrivateImage
	}
	response, err := service.Call(ctx, u.Bot.Dispatcher, svc, input)
	if err != nil {
		return message.MediaUploadResult{}, err
	}
	if response.UKey != "" {
		if err := u.uploadRichMedia(ctx, commandID, request.Source, response, nil, request.Metadata); err != nil {
			return message.MediaUploadResult{}, err
		}
	}
	return message.MediaUploadResult{MsgInfoBuf: response.MsgInfoBuf, CompatQMsg: response.CompatQMsg}, nil
}

func (u *AndroidMediaUploader) UploadRecord(ctx context.Context, request message.RecordUploadRequest) (message.MediaUploadResult, error) {
	groupUIN, group := androidGroupValue(request.GroupUIN)
	_, selfUID := u.Bot.sessionIdentity()
	input := mediaservice.RecordUploadRequest{
		SelfUID: selfUID, GroupUIN: groupUIN, AudioSize: request.AudioSize,
		AudioMD5: request.AudioMD5, AudioSHA1: request.AudioSHA1, AudioDuration: request.AudioDuration,
	}
	var svc *service.FuncService[mediaservice.RecordUploadRequest, mediaservice.UploadResponse]
	commandID := int32(1007)
	if group {
		svc = mediaservice.RichMediaUpload.GroupRecord
		commandID = 1008
	} else {
		svc = mediaservice.RichMediaUpload.PrivateRecord
	}
	response, err := service.Call(ctx, u.Bot.Dispatcher, svc, input)
	if err != nil {
		return message.MediaUploadResult{}, err
	}
	if response.UKey != "" {
		if err := u.uploadRichMedia(ctx, commandID, request.Source, response, nil, request.Metadata); err != nil {
			return message.MediaUploadResult{}, err
		}
	}
	return message.MediaUploadResult{MsgInfoBuf: response.MsgInfoBuf, CompatQMsg: response.CompatQMsg}, nil
}

func (u *AndroidMediaUploader) UploadVideo(ctx context.Context, request message.VideoUploadRequest) (message.MediaUploadResult, error) {
	groupUIN, group := androidGroupValue(request.GroupUIN)
	_, selfUID := u.Bot.sessionIdentity()
	input := mediaservice.VideoUploadRequest{
		SelfUID: selfUID, GroupUIN: groupUIN,
		VideoSize: request.VideoSize, VideoMD5: request.VideoMD5, VideoSHA1: request.VideoSHA1,
		VideoWidth: request.VideoWidth, VideoHeight: request.VideoHeight, VideoDuration: request.VideoDuration,
		ThumbnailSize: request.ThumbnailSize, ThumbnailMD5: request.ThumbnailMD5, ThumbnailSHA1: request.ThumbnailSHA1,
		ThumbnailExt: request.ThumbnailExt, ThumbnailPicFormat: request.ThumbnailPicFormat,
	}
	var svc *service.FuncService[mediaservice.VideoUploadRequest, mediaservice.UploadResponse]
	thumbnailCommand := int32(1002)
	flashAppID := uint32(1413)
	if group {
		svc = mediaservice.RichMediaUpload.GroupVideo
		thumbnailCommand = 1006
		flashAppID = 1415
	} else {
		svc = mediaservice.RichMediaUpload.PrivateVideo
	}
	response, err := service.Call(ctx, u.Bot.Dispatcher, svc, input)
	if err != nil {
		return message.MediaUploadResult{}, err
	}
	if response.UKey != "" {
		if request.Source == nil {
			return message.MediaUploadResult{}, errors.New("androidlogin: video source is required")
		}
		if u.Bot.Flash == nil {
			return message.MediaUploadResult{}, errors.New("androidlogin: FlashTransfer is not configured")
		}
		if _, err := u.Bot.Flash.Upload(ctx, response.UKey, flashAppID, newAndroidFlashMediaSource(request.Source)); err != nil {
			return message.MediaUploadResult{}, fmt.Errorf("androidlogin: FlashTransfer video upload: %w", err)
		}
	}
	if len(response.SubFileInfos) != 0 && response.SubFileInfos[0].UKey != "" {
		if err := u.uploadRichMedia(ctx, thumbnailCommand, request.ThumbSource, response, androidIntPointer(0), request.ThumbMetadata); err != nil {
			return message.MediaUploadResult{}, err
		}
	}
	return message.MediaUploadResult{MsgInfoBuf: response.MsgInfoBuf, CompatQMsg: response.CompatQMsg}, nil
}

func androidIntPointer(value int) *int { return &value }

func androidGroupValue(group *int64) (int64, bool) {
	if group == nil {
		return 0, false
	}
	return *group, true
}

func (u *AndroidMediaUploader) uploadRichMedia(ctx context.Context, commandID int32, source message.MediaSource, response mediaservice.UploadResponse, subFileInfoIndex *int, metadata message.MediaMetadata) error {
	if source == nil {
		return errors.New("androidlogin: media source is required")
	}
	extendInfo, err := buildAndroidHighwayExtendInfo(response, subFileInfoIndex, metadata.SHA1)
	if err != nil {
		return err
	}
	uploader, err := u.Bot.HighwayUploader()
	if err != nil {
		return err
	}
	reader, err := source.Open()
	if err != nil {
		return err
	}
	return uploader.Upload(ctx, highway.UploadRequest{
		CommandID: commandID, Source: reader, DataSize: metadata.Size, MD5: metadata.MD5, ExtendInfo: extendInfo,
		CloseSource: true,
	})
}

func materializeAndroidMsgInfoBodyDefaults(bodies []wire.Message) {
	for _, body := range bodies {
		for _, name := range [...]string{"index", "picture", "video", "audio", "hashSum"} {
			if _, ok := body[name].(wire.Message); !ok {
				body[name] = wire.Message{}
			}
		}
	}
}

func buildAndroidHighwayExtendInfo(response mediaservice.UploadResponse, subFileInfoIndex *int, sha1 []byte) ([]byte, error) {
	msgInfo, err := wire.Unmarshal(acidifyschemas.MessageMediaMsgInfoSchema, response.MsgInfoBuf)
	if err != nil {
		return nil, fmt.Errorf("androidlogin: decode upload MsgInfo: %w", err)
	}
	bodies, _ := msgInfo["msgInfoBody"].([]wire.Message)
	if len(bodies) == 0 {
		return nil, errors.New("androidlogin: upload MsgInfo has no msgInfoBody")
	}
	materializeAndroidMsgInfoBodyDefaults(bodies)
	index := bodies[0]["index"].(wire.Message)
	fileUUID, _ := index["fileUuid"].(string)
	uKey := response.UKey
	ipv4s := response.IPv4s
	if subFileInfoIndex != nil {
		if *subFileInfoIndex < 0 || *subFileInfoIndex >= len(response.SubFileInfos) {
			return nil, fmt.Errorf("androidlogin: subFileInfos index %d is out of range", *subFileInfoIndex)
		}
		sub := response.SubFileInfos[*subFileInfoIndex]
		uKey = sub.UKey
		ipv4s = sub.IPv4s
	}
	addresses := make([]wire.Message, 0, len(ipv4s))
	for _, address := range ipv4s {
		addresses = append(addresses, wire.Message{
			"domain": wire.Message{"isEnable": true, "iP": androidInt32IPString(address.OutIP)},
			"port":   address.OutPort,
		})
	}
	return wire.Marshal(acidifyschemas.MessageMediaNTV2RichMediaHighwayExtSchema, wire.Message{
		"fileUuid": fileUUID, "uKey": uKey,
		"network": wire.Message{"iPv4s": addresses}, "msgInfoBody": bodies,
		"blockSize": int32(highway.MaxBlockSize), "hash": wire.Message{"fileSha1": [][]byte{sha1}},
	})
}

func androidInt32IPString(ip int32) string {
	value := uint32(ip)
	return fmt.Sprintf("%d.%d.%d.%d", value&0xff, (value>>8)&0xff, (value>>16)&0xff, (value>>24)&0xff)
}

// GetDownloadURL resolves an existing HTTP(S) URL or one of the six supported
// rich-media resource IDs using the server response, never a placeholder URL.
func (b *AndroidBot) GetDownloadURL(ctx context.Context, resourceID string) (string, error) {
	_, selfUID := b.sessionIdentity()
	resolved, err := mediaservice.ResolveDownload(resourceID, selfUID)
	if err != nil {
		return "", err
	}
	if resolved.DirectURL != "" {
		return resolved.DirectURL, nil
	}
	return service.Call(ctx, b.Dispatcher, resolved.Service, resolved.Request)
}
