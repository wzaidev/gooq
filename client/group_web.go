package client

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/wzaidev/gooq/message"
	"github.com/wzaidev/gooq/web"
)

func (c *PCClient) GetGroupAnnouncements(ctx context.Context, groupUin int64) ([]web.GroupAnnouncement, error) {
	if c.Web == nil {
		return nil, errors.New("client: web client is not configured")
	}
	return c.Web.GetGroupAnnouncements(ctx, strconv.FormatInt(groupUin, 10))
}

func (c *PCClient) UploadGroupAnnouncementImage(ctx context.Context, source message.MediaSource, format message.ImageFormat) (web.GroupNoticeImage, error) {
	if c.Web == nil {
		return web.GroupNoticeImage{}, errors.New("client: web client is not configured")
	}
	if !format.Valid() {
		return web.GroupNoticeImage{}, fmt.Errorf("client: invalid group announcement image format %d", format)
	}
	data, err := message.ReadMediaBytes(source)
	if err != nil {
		return web.GroupNoticeImage{}, err
	}
	return c.Web.UploadGroupNoticeImage(ctx, data, "group-announcement."+format.Extension(), pcImageContentType(format))
}

func pcImageContentType(format message.ImageFormat) string {
	switch format {
	case message.ImageFormatPNG:
		return "image/png"
	case message.ImageFormatGIF:
		return "image/gif"
	case message.ImageFormatJPEG:
		return "image/jpeg"
	case message.ImageFormatBMP:
		return "image/bmp"
	case message.ImageFormatWEBP:
		return "image/webp"
	case message.ImageFormatTIFF:
		return "image/tiff"
	default:
		return "application/octet-stream"
	}
}

func (c *PCClient) SendGroupAnnouncement(
	ctx context.Context,
	groupUin int64,
	content string,
	source message.MediaSource,
	format *message.ImageFormat,
	showEditCard bool,
	showTipWindow bool,
	confirmRequired bool,
	isPinned bool,
) (string, error) {
	if c.Web == nil {
		return "", errors.New("client: web client is not configured")
	}
	options := web.GroupNoticeOptions{
		Pinned:          web.IntOption(pcBinaryOption(isPinned)),
		IsShowEditCard:  web.IntOption(pcBinaryOption(showEditCard)),
		TipWindowType:   web.IntOption(pcBinaryOption(showTipWindow)),
		ConfirmRequired: web.IntOption(pcBinaryOption(confirmRequired)),
	}
	if source != nil {
		if format == nil {
			return "", errors.New("client: image format is required when an announcement image is provided")
		}
		image, err := c.UploadGroupAnnouncementImage(ctx, source, *format)
		if err != nil {
			return "", err
		}
		options.PicID = image.ID
		options.ImageWidth = float64(image.Width)
		options.ImageHeight = float64(image.Height)
	}
	result, err := c.Web.SetGroupNotice(ctx, strconv.FormatInt(groupUin, 10), content, options)
	if err != nil {
		return "", err
	}
	if result.EC != 0 {
		return "", fmt.Errorf("group notice publish failed: ec=%d em=%s", result.EC, result.EM)
	}
	return result.NewFID, nil
}

func pcBinaryOption(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (c *PCClient) DeleteGroupAnnouncement(ctx context.Context, groupUin int64, announcementID string) error {
	if c.Web == nil {
		return errors.New("client: web client is not configured")
	}
	return c.Web.DeleteGroupNoticeWithError(ctx, strconv.FormatInt(groupUin, 10), announcementID)
}

func (c *PCClient) GetGroupEssenceMessages(ctx context.Context, groupUin int64, pageIndex, pageSize int) (message.BotEssenceMessageResult, error) {
	if c.Web == nil {
		return message.BotEssenceMessageResult{}, errors.New("client: web client is not configured")
	}
	response, err := c.Web.GetGroupEssenceMsg(ctx, strconv.FormatInt(groupUin, 10), pageIndex, pageSize)
	if err != nil {
		return message.BotEssenceMessageResult{}, err
	}
	result := message.BotEssenceMessageResult{
		Messages: make([]message.BotEssenceMessage, 0, len(response.Data.MsgList)), IsEnd: response.Data.IsEnd,
	}
	for _, raw := range response.Data.MsgList {
		if raw == nil {
			continue
		}
		segments := make([]message.EssenceSegment, 0, len(raw.MsgContent))
		for _, content := range raw.MsgContent {
			switch content.MsgType {
			case 1:
				segments = append(segments, message.EssenceText{Text: content.Text})
			case 2:
				segments = append(segments, message.EssenceFace{FaceID: int32(content.FaceIndex)})
			case 3:
				segments = append(segments, message.EssenceImage{ImageURL: content.ImageURL})
			case 4:
				segments = append(segments, message.EssenceVideo{ThumbnailURL: content.FileThumbnailURL})
			}
		}
		if len(segments) == 0 {
			continue
		}
		result.Messages = append(result.Messages, message.BotEssenceMessage{
			GroupUIN: groupUin, MessageSeq: raw.MsgSeq, MessageTime: raw.SenderTime,
			SenderUIN: pcDecimalInt64(raw.SenderUIN), SenderName: raw.SenderNick,
			OperatorUIN: pcDecimalInt64(raw.AddDigestUIN), OperatorName: raw.AddDigestNick,
			OperationTime: raw.AddDigestTime, Segments: segments,
		})
	}
	return result, nil
}

func pcDecimalInt64(value string) int64 {
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0
	}
	return parsed
}
