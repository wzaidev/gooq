package client

import (
	"context"
	"errors"
	"fmt"
	"io"

	commonmedia "github.com/wzaidev/gooq/common/media"
	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/message"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	mediaservice "github.com/wzaidev/gooq/protocol/service/media"
	"github.com/wzaidev/gooq/wire"
)

type pcMediaUploader struct{ client *PCClient }

func (u *pcMediaUploader) UploadImage(ctx context.Context, request message.ImageUploadRequest) (message.MediaUploadResult, error) {
	groupUIN, group := groupValue(request.GroupUIN)
	selfUID := u.client.Session.Clone().UID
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
	response, err := service.Call(ctx, u.client.Dispatcher, svc, input)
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

func (u *pcMediaUploader) UploadRecord(ctx context.Context, request message.RecordUploadRequest) (message.MediaUploadResult, error) {
	groupUIN, group := groupValue(request.GroupUIN)
	input := mediaservice.RecordUploadRequest{
		SelfUID: u.client.Session.Clone().UID, GroupUIN: groupUIN, AudioSize: request.AudioSize,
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
	response, err := service.Call(ctx, u.client.Dispatcher, svc, input)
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

func (u *pcMediaUploader) UploadVideo(ctx context.Context, request message.VideoUploadRequest) (message.MediaUploadResult, error) {
	groupUIN, group := groupValue(request.GroupUIN)
	input := mediaservice.VideoUploadRequest{
		SelfUID: u.client.Session.Clone().UID, GroupUIN: groupUIN,
		VideoSize: request.VideoSize, VideoMD5: request.VideoMD5, VideoSHA1: request.VideoSHA1,
		VideoWidth: request.VideoWidth, VideoHeight: request.VideoHeight, VideoDuration: request.VideoDuration,
		ThumbnailSize: request.ThumbnailSize, ThumbnailMD5: request.ThumbnailMD5, ThumbnailSHA1: request.ThumbnailSHA1,
		ThumbnailExt: request.ThumbnailExt, ThumbnailPicFormat: request.ThumbnailPicFormat,
	}
	var svc *service.FuncService[mediaservice.VideoUploadRequest, mediaservice.UploadResponse]
	thumbnailCommand := int32(1002)
	if group {
		svc = mediaservice.RichMediaUpload.GroupVideo
		thumbnailCommand = 1006
	} else {
		svc = mediaservice.RichMediaUpload.PrivateVideo
	}
	response, err := service.Call(ctx, u.client.Dispatcher, svc, input)
	if err != nil {
		return message.MediaUploadResult{}, err
	}
	if response.UKey != "" {
		if u.client.Flash == nil {
			return message.MediaUploadResult{}, errors.New("client: FlashTransfer is not configured")
		}
		appID := uint32(1413)
		if group {
			appID = 1415
		}
		if _, err := u.client.Flash.Upload(ctx, response.UKey, appID, flashMediaSource{source: request.Source}); err != nil {
			return message.MediaUploadResult{}, err
		}
	}
	if len(response.SubFileInfos) != 0 && response.SubFileInfos[0].UKey != "" {
		if err := u.uploadRichMedia(ctx, thumbnailCommand, request.ThumbSource, response, intPointer(0), request.ThumbMetadata); err != nil {
			return message.MediaUploadResult{}, err
		}
	}
	return message.MediaUploadResult{MsgInfoBuf: response.MsgInfoBuf, CompatQMsg: response.CompatQMsg}, nil
}

func intPointer(value int) *int { return &value }

func groupValue(group *int64) (int64, bool) {
	if group == nil {
		return 0, false
	}
	return *group, true
}

func (u *pcMediaUploader) uploadRichMedia(ctx context.Context, commandID int32, source message.MediaSource, response mediaservice.UploadResponse, subFileInfoIndex *int, metadata message.MediaMetadata) error {
	if source == nil {
		return errors.New("client: media source is required")
	}
	extendInfo, err := buildHighwayExtendInfo(response, subFileInfoIndex, metadata.SHA1)
	if err != nil {
		return err
	}
	uploader, err := u.client.HighwayUploader()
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

func materializeMsgInfoBodyDefaults(bodies []wire.Message) {
	for _, body := range bodies {
		for _, name := range [...]string{"index", "picture", "video", "audio", "hashSum"} {
			if _, ok := body[name].(wire.Message); !ok {
				body[name] = wire.Message{}
			}
		}
	}
}

func buildHighwayExtendInfo(response mediaservice.UploadResponse, subFileInfoIndex *int, sha1 []byte) ([]byte, error) {
	msgInfo, err := wire.Unmarshal(acidifyschemas.MessageMediaMsgInfoSchema, response.MsgInfoBuf)
	if err != nil {
		return nil, fmt.Errorf("client: decode upload MsgInfo: %w", err)
	}
	bodies, _ := msgInfo["msgInfoBody"].([]wire.Message)
	if len(bodies) == 0 {
		return nil, errors.New("client: upload MsgInfo has no msgInfoBody")
	}
	materializeMsgInfoBodyDefaults(bodies)
	index := bodies[0]["index"].(wire.Message)
	fileUUID, _ := index["fileUuid"].(string)
	uKey := response.UKey
	ipv4s := response.IPv4s
	if subFileInfoIndex != nil {
		if *subFileInfoIndex < 0 || *subFileInfoIndex >= len(response.SubFileInfos) {
			return nil, fmt.Errorf("client: subFileInfos index %d is out of range", *subFileInfoIndex)
		}
		sub := response.SubFileInfos[*subFileInfoIndex]
		uKey = sub.UKey
		ipv4s = sub.IPv4s
	}
	addresses := make([]wire.Message, 0, len(ipv4s))
	for _, address := range ipv4s {
		addresses = append(addresses, wire.Message{
			"domain": wire.Message{"isEnable": true, "iP": int32IPString(address.OutIP)},
			"port":   address.OutPort,
		})
	}
	return wire.Marshal(acidifyschemas.MessageMediaNTV2RichMediaHighwayExtSchema, wire.Message{
		"fileUuid": fileUUID, "uKey": uKey,
		"network": wire.Message{"iPv4s": addresses}, "msgInfoBody": bodies,
		"blockSize": int32(highway.MaxBlockSize), "hash": wire.Message{"fileSha1": [][]byte{sha1}},
	})
}

type flashMediaSource struct{ source message.MediaSource }

var _ commonmedia.MediaSource = flashMediaSource{}

func (s flashMediaSource) Size() int64 { return s.source.Size() }

func (s flashMediaSource) Open(ctx context.Context) (io.ReadCloser, error) {
	if s.source == nil {
		return nil, errors.New("client: nil video source")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.source.Open()
}

func int32IPString(ip int32) string {
	value := uint32(ip)
	return fmt.Sprintf("%d.%d.%d.%d", value&0xff, (value>>8)&0xff, (value>>16)&0xff, (value>>24)&0xff)
}

func (c *PCClient) GetDownloadURL(ctx context.Context, resourceID string) (string, error) {
	resolved, err := mediaservice.ResolveDownload(resourceID, c.Session.Clone().UID)
	if err != nil {
		return "", err
	}
	if resolved.DirectURL != "" {
		return resolved.DirectURL, nil
	}
	return service.Call(ctx, c.Dispatcher, resolved.Service, resolved.Request)
}
