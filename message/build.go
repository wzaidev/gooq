package message

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strconv"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

// BuildElements converts public outgoing segments to protobuf Elem values in
// source order. Media uploads, UID lookup, reply history, and long-message
// upload occur only through the explicit interfaces in options.
func BuildElements(ctx context.Context, segments []OutgoingSegment, options BuildOptions) ([]wire.Message, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if options.Rand == nil {
		options.Rand = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	builder := messageBuildContext{options: options}
	elems, err := builder.build(ctx, segments)
	if err != nil {
		return nil, err
	}
	if elems == nil {
		return []wire.Message{}, nil
	}
	return elems, nil
}

type messageBuildContext struct {
	options            BuildOptions
	nestedForwardTrace map[string][]wire.Message
}

func (b *messageBuildContext) build(ctx context.Context, segments []OutgoingSegment) ([]wire.Message, error) {
	elems := make([]wire.Message, 0, len(segments))
	for index, segment := range segments {
		value, err := outgoingValue(segment)
		if err != nil {
			return nil, fmt.Errorf("message: outgoing segment %d: %w", index, err)
		}
		var built []wire.Message
		switch segment := value.(type) {
		case OutgoingText:
			built, err = b.buildText(segment), nil
		case OutgoingMention:
			built, err = b.buildMention(ctx, segment)
		case OutgoingFace:
			built, err = b.buildFace(segment)
		case OutgoingReply:
			built, err = b.buildReply(ctx, segment)
		case OutgoingImage:
			built, err = b.buildImage(ctx, segment)
		case OutgoingRecord:
			built, err = b.buildRecord(ctx, segment)
		case OutgoingVideo:
			built, err = b.buildVideo(ctx, segment)
		case OutgoingForward:
			built, err = b.buildForward(ctx, segment)
		case OutgoingLightApp:
			built, err = b.buildLightApp(segment)
		default:
			err = fmt.Errorf("%w: %T", ErrInvalidSegment, value)
		}
		if err != nil {
			return nil, fmt.Errorf("message: outgoing segment %d (%T): %w", index, value, err)
		}
		elems = append(elems, built...)
	}
	return elems, nil
}

func outgoingValue(segment OutgoingSegment) (OutgoingSegment, error) {
	if segment == nil {
		return nil, fmt.Errorf("%w: nil", ErrInvalidSegment)
	}
	value := reflect.ValueOf(segment)
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return nil, fmt.Errorf("%w: nil %T", ErrInvalidSegment, segment)
		}
		value = value.Elem()
	}
	unwrapped, ok := value.Interface().(OutgoingSegment)
	if !ok {
		return nil, fmt.Errorf("%w: %T", ErrInvalidSegment, segment)
	}
	return unwrapped, nil
}

func outgoingText(textMsg string, pbReserve []byte) wire.Message {
	if pbReserve == nil {
		pbReserve = []byte{}
	}
	return wire.Message{
		"textMsg": textMsg, "attr6Buf": []byte{}, "attr7Buf": []byte{}, "buf": []byte{}, "pbReserve": pbReserve,
	}
}

func (b *messageBuildContext) buildText(segment OutgoingText) []wire.Message {
	return []wire.Message{{"text": outgoingText(segment.Text, []byte{})}}
}

func (b *messageBuildContext) buildMention(ctx context.Context, segment OutgoingMention) ([]wire.Message, error) {
	var uin int64
	uid := ""
	atType := int32(1)
	if segment.UIN != nil {
		atType = 2
		uin = *segment.UIN
		if b.options.UIDResolver == nil {
			return nil, ErrUIDResolverRequired
		}
		resolved, err := b.options.UIDResolver.UIDByUIN(ctx, uin)
		if err != nil {
			return nil, fmt.Errorf("resolve UID for %d: %w", uin, err)
		}
		uid = resolved
	}
	reserve, err := wire.Marshal(schemas.MessageExtraTextResvAttrSchema, wire.Message{
		"atType": atType, "atMemberUin": uin, "atMemberUid": uid,
	})
	if err != nil {
		return nil, fmt.Errorf("encode TextResvAttr: %w", err)
	}
	return []wire.Message{{"text": outgoingText("@"+segment.Name, reserve)}}, nil
}

func (b *messageBuildContext) buildFace(segment OutgoingFace) ([]wire.Message, error) {
	detail, hasDetail := b.options.FaceDetails[strconv.FormatInt(int64(segment.FaceID), 10)]
	requireDetail := func() (BotFaceDetail, error) {
		if !hasDetail {
			return BotFaceDetail{}, fmt.Errorf("face ID %d: %w", segment.FaceID, ErrInvalidSegment)
		}
		return detail, nil
	}
	if segment.IsLarge && (segment.FaceID == 5 || segment.FaceID >= 260) {
		detail, err := requireDetail()
		if err != nil {
			return nil, fmt.Errorf("要发送的表情 ID 不存在: %d", segment.FaceID)
		}
		payload, err := wire.Marshal(schemas.MessageExtraQBigFaceExtraSchema, wire.Message{
			"aniStickerPackId": strconv.FormatInt(int64(detail.AniStickerPackId), 10),
			"aniStickerId":     strconv.FormatInt(int64(detail.AniStickerId), 10),
			"faceId":           segment.FaceID,
			"field4":           int32(1),
			"aniStickerType":   detail.AniStickerType,
			"field6":           "",
			"preview":          detail.QDes,
			"field9":           int32(1),
		})
		if err != nil {
			return nil, fmt.Errorf("encode QBigFaceExtra: %w", err)
		}
		return []wire.Message{{"commonElem": wire.Message{
			"serviceType": int32(37), "pbElem": payload, "businessType": detail.AniStickerType,
		}}}, nil
	}
	if segment.FaceID >= 260 {
		detail, err := requireDetail()
		if err != nil {
			return nil, fmt.Errorf("要发送的表情 ID 不存在: %d", segment.FaceID)
		}
		payload, err := wire.Marshal(schemas.MessageExtraQSmallFaceExtraSchema, wire.Message{
			"faceId": segment.FaceID, "text": detail.QDes, "compatText": detail.QDes,
		})
		if err != nil {
			return nil, fmt.Errorf("encode QSmallFaceExtra: %w", err)
		}
		return []wire.Message{{"commonElem": wire.Message{
			"serviceType": int32(33), "pbElem": payload, "businessType": detail.AniStickerType,
		}}}, nil
	}
	return []wire.Message{{"face": wire.Message{"index": segment.FaceID}}}, nil
}

func (b *messageBuildContext) buildReply(ctx context.Context, segment OutgoingReply) ([]wire.Message, error) {
	if err := b.requireFriendOrGroup(); err != nil {
		return nil, err
	}
	if b.options.ReplyResolver == nil {
		return nil, ErrReplyResolverRequired
	}
	replied, err := b.options.ReplyResolver.ResolveReply(ctx, ReplyRequest{
		Scene: b.options.Scene, PeerUIN: b.options.PeerUIN, PeerUID: b.options.PeerUID, Sequence: segment.Sequence,
	})
	if err != nil {
		return nil, fmt.Errorf("resolve reply %d: %w", segment.Sequence, err)
	}
	if replied == nil {
		return []wire.Message{}, nil
	}
	if replied.raw == nil {
		return nil, ErrReplyRawMessageRequired
	}
	originalSequence := replied.Sequence
	if b.options.Scene == MessageSceneFriend {
		originalSequence = replied.ClientSequence
	}
	reserve, err := wire.Marshal(schemas.MessageExtraSourceMsgResvAttrSchema, wire.Message{
		"oriMsgType": int32(2), "sourceMsgId": replied.MessageUID, "senderUid": replied.SenderUID,
	})
	if err != nil {
		return nil, fmt.Errorf("encode SourceMsgResvAttr: %w", err)
	}
	body := childMessage(replied.raw, "messageBody")
	richText := childMessage(body, "richText")
	rawSourceElems := childMessages(richText, "elems")
	sourceElems := make([]wire.Message, 0, len(rawSourceElems))
	for _, elem := range rawSourceElems {
		if _, hasReply := elem["srcMsg"]; hasReply {
			continue
		}
		common := childMessage(elem, "commonElem")
		if int32Field(common, "serviceType") == 38 {
			continue
		}
		sourceElems = append(sourceElems, elem)
	}
	source := wire.Message{"srcMsg": wire.Message{
		"origSeqs": []int64{originalSequence}, "senderUin": replied.SenderUIN, "time": replied.Timestamp,
		"flag": int32(0), "elems": sourceElems, "richMsg": []byte{}, "pbReserve": reserve, "troopName": []byte{},
	}}
	if b.options.Scene == MessageSceneGroup {
		mentionReserve, err := wire.Marshal(schemas.MessageExtraTextResvAttrSchema, wire.Message{
			"atType": int32(2), "atMemberUin": replied.SenderUIN, "atMemberUid": replied.SenderUID,
		})
		if err != nil {
			return nil, fmt.Errorf("encode reply mention: %w", err)
		}
		return []wire.Message{
			source,
			{"text": outgoingText("@"+strconv.FormatInt(replied.SenderUIN, 10), mentionReserve)},
			{"text": outgoingText(" ", []byte{})},
		}, nil
	}
	return []wire.Message{source}, nil
}

func (b *messageBuildContext) buildImage(ctx context.Context, segment OutgoingImage) ([]wire.Message, error) {
	if err := b.requireFriendOrGroup(); err != nil {
		return nil, err
	}
	if b.options.MediaUploader == nil {
		return nil, ErrMediaUploaderRequired
	}
	if !segment.Format.Valid() {
		return nil, fmt.Errorf("%w: invalid image format %d", ErrInvalidSegment, segment.Format)
	}
	metadata, err := ReadMediaMetadata(segment.Raw)
	if err != nil {
		return nil, err
	}
	request := ImageUploadRequest{
		Source: segment.Raw, Metadata: metadata, ImageSize: metadata.Size,
		ImageMD5: hex.EncodeToString(metadata.MD5), ImageSHA1: hex.EncodeToString(metadata.SHA1),
		ImageExt: "." + segment.Format.Extension(), Width: segment.Width, Height: segment.Height,
		PicFormat: segment.Format.Underlying(), SubType: segment.SubType.Underlying(), TextSummary: segment.Summary,
		GroupUIN: b.groupUINPointer(),
	}
	uploaded, err := b.options.MediaUploader.UploadImage(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("upload image: %w", err)
	}
	businessType := int32(10)
	compatName := "notOnlineImage"
	if b.options.Scene == MessageSceneGroup {
		businessType = 20
		compatName = "customFace"
	}
	compat := uploaded.CompatQMsg
	if compat == nil {
		compat = []byte{}
	}
	return []wire.Message{
		{compatName: compat},
		{"commonElem": wire.Message{
			"serviceType": int32(48), "pbElem": uploaded.MsgInfoBuf, "businessType": businessType,
		}},
	}, nil
}

func (b *messageBuildContext) buildRecord(ctx context.Context, segment OutgoingRecord) ([]wire.Message, error) {
	if err := b.requireFriendOrGroup(); err != nil {
		return nil, err
	}
	if b.options.MediaUploader == nil {
		return nil, ErrMediaUploaderRequired
	}
	metadata, err := ReadMediaMetadata(segment.RawSilk)
	if err != nil {
		return nil, err
	}
	uploaded, err := b.options.MediaUploader.UploadRecord(ctx, RecordUploadRequest{
		Source: segment.RawSilk, Metadata: metadata, AudioSize: metadata.Size,
		AudioMD5: hex.EncodeToString(metadata.MD5), AudioSHA1: hex.EncodeToString(metadata.SHA1),
		AudioDuration: int32(segment.Duration), GroupUIN: b.groupUINPointer(),
	})
	if err != nil {
		return nil, fmt.Errorf("upload record: %w", err)
	}
	businessType := int32(12)
	if b.options.Scene == MessageSceneGroup {
		businessType = 22
	}
	return []wire.Message{{"commonElem": wire.Message{
		"serviceType": int32(48), "pbElem": uploaded.MsgInfoBuf, "businessType": businessType,
	}}}, nil
}

func (b *messageBuildContext) buildVideo(ctx context.Context, segment OutgoingVideo) ([]wire.Message, error) {
	if err := b.requireFriendOrGroup(); err != nil {
		return nil, err
	}
	if b.options.MediaUploader == nil {
		return nil, ErrMediaUploaderRequired
	}
	if !segment.ThumbFormat.Valid() {
		return nil, fmt.Errorf("%w: invalid thumbnail format %d", ErrInvalidSegment, segment.ThumbFormat)
	}
	videoMetadata, err := ReadMediaMetadata(segment.Raw)
	if err != nil {
		return nil, fmt.Errorf("video: %w", err)
	}
	thumbMetadata, err := ReadMediaMetadata(segment.Thumb)
	if err != nil {
		return nil, fmt.Errorf("video thumbnail: %w", err)
	}
	uploaded, err := b.options.MediaUploader.UploadVideo(ctx, VideoUploadRequest{
		Source: segment.Raw, Metadata: videoMetadata, ThumbSource: segment.Thumb, ThumbMetadata: thumbMetadata,
		VideoSize: videoMetadata.Size, VideoMD5: hex.EncodeToString(videoMetadata.MD5),
		VideoSHA1: hex.EncodeToString(videoMetadata.SHA1), VideoWidth: segment.Width,
		VideoHeight: segment.Height, VideoDuration: int32(segment.Duration),
		ThumbnailSize: thumbMetadata.Size, ThumbnailMD5: hex.EncodeToString(thumbMetadata.MD5),
		ThumbnailSHA1: hex.EncodeToString(thumbMetadata.SHA1), ThumbnailExt: segment.ThumbFormat.Extension(),
		ThumbnailPicFormat: segment.ThumbFormat.Underlying(), GroupUIN: b.groupUINPointer(),
	})
	if err != nil {
		return nil, fmt.Errorf("upload video: %w", err)
	}
	businessType := int32(11)
	if b.options.Scene == MessageSceneGroup {
		businessType = 21
	}
	return []wire.Message{{"commonElem": wire.Message{
		"serviceType": int32(48), "pbElem": uploaded.MsgInfoBuf, "businessType": businessType,
	}}}, nil
}

func (b *messageBuildContext) buildForward(ctx context.Context, segment OutgoingForward) ([]wire.Message, error) {
	if b.options.ForwardUploader == nil {
		return nil, ErrForwardUploaderRequired
	}
	localTrace := make(map[string][]wire.Message)
	commonMessages := make([]wire.Message, 0, len(segment.Nodes))
	for index, node := range segment.Nodes {
		subContext := &messageBuildContext{options: b.options, nestedForwardTrace: b.nestedForwardTrace}
		if subContext.nestedForwardTrace == nil {
			subContext.nestedForwardTrace = localTrace
		}
		subElems, err := subContext.build(ctx, node.Segments)
		if err != nil {
			return nil, fmt.Errorf("forward node %d: %w", index, err)
		}
		commonMessages = append(commonMessages, b.buildForwardNode(node, subElems))
	}
	uuid := b.forwardUUID()
	if b.nestedForwardTrace != nil {
		b.nestedForwardTrace[uuid] = commonMessages
	}
	trace := localTrace
	if b.nestedForwardTrace != nil {
		trace = map[string][]wire.Message{}
	}
	resID, err := b.options.ForwardUploader.UploadForward(ctx, ForwardUploadRequest{
		Scene: b.options.Scene, PeerUIN: b.options.PeerUIN, PeerUID: b.options.PeerUID,
		Messages: commonMessages, NestedForwardTrace: trace,
	})
	if err != nil {
		return nil, fmt.Errorf("upload forward: %w", err)
	}
	jsonPayload, err := marshalForwardPayload(segment, resID, uuid)
	if err != nil {
		return nil, err
	}
	compressed, err := compressLightApp(jsonPayload)
	if err != nil {
		return nil, err
	}
	return []wire.Message{{"lightAppElem": wire.Message{"bytesData": compressed, "bytesMsgResid": []byte{}}}}, nil
}

func (b *messageBuildContext) buildForwardNode(node OutgoingForwardNode, elems []wire.Message) wire.Message {
	fakeSequence := int64(b.options.Rand.Intn(9999999-1000000) + 1000000)
	messageType := int32(141)
	commonC2C := wire.Message{}
	group := wire.Message{}
	switch b.options.Scene {
	case MessageSceneFriend:
		messageType = 166
		commonC2C["name"] = node.SenderName
	case MessageSceneGroup:
		messageType = 82
		group["groupCode"] = b.options.PeerUIN
		group["groupCard"] = node.SenderName
		group["groupCardType"] = int32(2)
	}
	return wire.Message{
		"routingHead": wire.Message{
			"fromUin": node.SenderUIN, "toUid": b.options.BotUID, "commonC2C": commonC2C, "group": group,
		},
		"contentHead": wire.Message{
			"type": messageType, "random": int32(b.options.Rand.Uint32()), "sequence": fakeSequence,
			"time": node.Timestamp, "clientSequence": fakeSequence,
			"msgUid": b.options.Rand.Int63n(9999999999999-1000000000000) + 1000000000000,
			"forwardExt": wire.Message{
				"field3": int32(2),
				"avatar": "https://q.qlogo.cn/headimg_dl?dst_uin=" + strconv.FormatInt(node.SenderUIN, 10) + "&spec=640&img_type=jpg",
			},
		},
		"messageBody": wire.Message{
			"richText": wire.Message{"elems": elems}, "msgContent": []byte{}, "msgEncryptContent": []byte{},
		},
	}
}

func (b *messageBuildContext) forwardUUID() string {
	data := make([]byte, 16)
	_, _ = b.options.Rand.Read(data)
	hexValue := hex.EncodeToString(data)
	return hexValue[0:8] + "-" + hexValue[8:12] + "-" + hexValue[12:16] + "-" + hexValue[16:20] + "-" + hexValue[20:32]
}

func (b *messageBuildContext) buildLightApp(segment OutgoingLightApp) ([]wire.Message, error) {
	compressed, err := compressLightApp(segment.JSONPayload)
	if err != nil {
		return nil, err
	}
	return []wire.Message{{"lightAppElem": wire.Message{"bytesData": compressed, "bytesMsgResid": []byte{}}}}, nil
}

func (b *messageBuildContext) requireFriendOrGroup() error {
	if b.options.Scene != MessageSceneFriend && b.options.Scene != MessageSceneGroup {
		return fmt.Errorf("%w: %s", ErrUnsupportedScene, b.options.Scene)
	}
	return nil
}

func (b *messageBuildContext) groupUINPointer() *int64 {
	if b.options.Scene != MessageSceneGroup {
		return nil
	}
	uin := b.options.PeerUIN
	return &uin
}

// IsDependencyError reports whether building stopped because an explicit
// integration dependency was absent rather than because the wire data was bad.
func IsDependencyError(err error) bool {
	return errors.Is(err, ErrUIDResolverRequired) || errors.Is(err, ErrReplyResolverRequired) ||
		errors.Is(err, ErrMediaUploaderRequired) || errors.Is(err, ErrForwardUploaderRequired)
}
