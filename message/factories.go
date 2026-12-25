package message

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

type incomingFactory struct {
	name  string
	parse func(*messageParsingContext) (IncomingSegment, bool, error)
}

// Factory order is protocol-significant and mirrors IncomingSegmentFactory.
var incomingFactories []incomingFactory

func init() {
	incomingFactories = []incomingFactory{
		{name: "Text", parse: parseTextSegment},
		{name: "Mention", parse: parseMentionSegment},
		{name: "Face", parse: parseFaceSegment},
		{name: "Reply", parse: parseReplySegment},
		{name: "Image", parse: parseImageSegment},
		{name: "Record", parse: parseRecordSegment},
		{name: "Video", parse: parseVideoSegment},
		{name: "File", parse: parseFileSegment},
		{name: "Forward", parse: parseForwardSegment},
		{name: "MarketFace", parse: parseMarketFaceSegment},
		{name: "LightApp", parse: parseLightAppSegment},
		{name: "Markdown", parse: parseMarkdownSegment},
	}
}

type messageParsingContext struct {
	scene   MessageScene
	elems   []wire.Message
	options ParseOptions
	index   int
}

func (c *messageParsingContext) hasNext() bool  { return c.index < len(c.elems) }
func (c *messageParsingContext) remaining() int { return len(c.elems) - c.index }
func (c *messageParsingContext) peek() wire.Message {
	if !c.hasNext() {
		return nil
	}
	return c.elems[c.index]
}
func (c *messageParsingContext) child(name string) wire.Message {
	return childMessage(c.peek(), name)
}
func (c *messageParsingContext) hasChild(name string) bool {
	if c.peek() == nil {
		return false
	}
	_, ok := c.peek()[name]
	return ok
}
func (c *messageParsingContext) consume() { c.index++ }
func (c *messageParsingContext) skip(count int) error {
	if count < 0 || c.index+count > len(c.elems) {
		return fmt.Errorf("message: cannot skip %d elements at %d of %d", count, c.index, len(c.elems))
	}
	c.index += count
	return nil
}

// ParseElements applies every incoming factory in Acidify's source order.
// Unknown and unsupported elements are skipped. Malformed recognized payloads
// return an error rather than a partially successful parse.
func ParseElements(elems []wire.Message, scene MessageScene, options ParseOptions) ([]IncomingSegment, error) {
	ctx := &messageParsingContext{scene: scene, elems: elems, options: options}
	segments := make([]IncomingSegment, 0)
	for ctx.hasNext() {
		before := ctx.index
		matched := false
		for _, factory := range incomingFactories {
			segment, ok, err := factory.parse(ctx)
			if err != nil {
				return nil, fmt.Errorf("message: parse element %d with %s: %w", before, factory.name, err)
			}
			if ok {
				segments = append(segments, segment)
				matched = true
				break
			}
			if ctx.index != before {
				// A factory can consume a compatibility element while declining it
				// (for example the text half of a Markdown layout).
				break
			}
		}
		if !matched && ctx.index == before {
			if err := ctx.skip(1); err != nil {
				return nil, err
			}
		}
	}
	return segments, nil
}

func parseTextSegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	if !ctx.hasChild("text") {
		return nil, false, nil
	}
	text := ctx.child("text")
	if len(bytesField(text, "pbReserve")) != 0 {
		return nil, false, nil
	}
	ctx.consume()
	if ctx.hasNext() {
		common := ctx.child("commonElem")
		if int32Field(common, "serviceType") == 45 && int32Field(common, "businessType") == 1 {
			return nil, false, nil
		}
	}
	return &IncomingText{Text: stringField(text, "textMsg")}, true, nil
}

func parseMentionSegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	if !ctx.hasChild("text") {
		return nil, false, nil
	}
	text := ctx.child("text")
	if len(bytesField(text, "attr6Buf")) < 11 || len(bytesField(text, "pbReserve")) == 0 {
		return nil, false, nil
	}
	ctx.consume()
	attr, err := wire.Unmarshal(schemas.MessageExtraTextResvAttrSchema, bytesField(text, "pbReserve"))
	if err != nil {
		return nil, false, fmt.Errorf("decode TextResvAttr: %w", err)
	}
	switch int32Field(attr, "atType") {
	case 1:
		return &IncomingMention{Name: stringField(text, "textMsg")}, true, nil
	case 2:
		uin := int64Field(attr, "atMemberUin")
		uid := stringField(attr, "atMemberUid")
		return &IncomingMention{UIN: &uin, UID: &uid, Name: stringField(text, "textMsg")}, true, nil
	default:
		return nil, false, nil
	}
}

func parseFaceSegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	if ctx.hasChild("face") {
		face := ctx.child("face")
		ctx.consume()
		faceID := int32Field(face, "index")
		summary := "表情"
		if detail, ok := ctx.options.FaceDetails[strconv.FormatInt(int64(faceID), 10)]; ok {
			summary = strings.TrimPrefix(detail.QDes, "/")
		}
		return &IncomingFace{FaceID: faceID, Summary: "[" + summary + "]", IsLarge: false}, true, nil
	}
	if !ctx.hasChild("commonElem") {
		return nil, false, nil
	}
	common := ctx.child("commonElem")
	switch int32Field(common, "serviceType") {
	case 33:
		ctx.consume()
		extra, err := wire.Unmarshal(schemas.MessageExtraQSmallFaceExtraSchema, bytesField(common, "pbElem"))
		if err != nil {
			return nil, false, fmt.Errorf("decode QSmallFaceExtra: %w", err)
		}
		faceID := int32Field(extra, "faceId")
		summary := ""
		if detail, ok := ctx.options.FaceDetails[strconv.FormatInt(int64(faceID), 10)]; ok {
			summary = detail.QDes
		} else if text := stringField(extra, "text"); text != "" {
			summary = text
		} else {
			summary = "表情"
		}
		summary = strings.TrimPrefix(summary, "/")
		return &IncomingFace{FaceID: faceID, Summary: "[" + summary + "]", IsLarge: false}, true, nil
	case 37:
		ctx.consume()
		extra, err := wire.Unmarshal(schemas.MessageExtraQBigFaceExtraSchema, bytesField(common, "pbElem"))
		if err != nil {
			return nil, false, fmt.Errorf("decode QBigFaceExtra: %w", err)
		}
		faceID := int32Field(extra, "faceId")
		if ctx.hasNext() && ctx.hasChild("text") {
			ctx.consume()
		}
		summary := ""
		if detail, ok := ctx.options.FaceDetails[strconv.FormatInt(int64(faceID), 10)]; ok {
			summary = detail.QDes
		} else if preview := stringField(extra, "preview"); preview != "" {
			summary = preview
		} else {
			summary = "超级表情"
		}
		summary = strings.TrimPrefix(summary, "/")
		return &IncomingFace{FaceID: faceID, Summary: "[" + summary + "]", IsLarge: true}, true, nil
	default:
		return nil, false, nil
	}
}

func parseReplySegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	if !ctx.hasChild("srcMsg") {
		return nil, false, nil
	}
	reply := ctx.child("srcMsg")
	ctx.consume()
	if ctx.remaining() >= 2 {
		if ctx.hasChild("generalFlags") {
			switch ctx.scene {
			case MessageSceneFriend:
				if err := ctx.skip(2); err != nil {
					return nil, false, err
				}
			case MessageSceneGroup:
				if err := ctx.skip(min(4, ctx.remaining())); err != nil {
					return nil, false, err
				}
			}
		} else if ctx.hasChild("text") && len(bytesField(ctx.child("text"), "pbReserve")) != 0 && ctx.scene == MessageSceneGroup {
			if err := ctx.skip(2); err != nil {
				return nil, false, err
			}
		}
	}

	sequence := int64(0)
	if ctx.scene == MessageSceneGroup {
		sequences := int64Values(reply, "origSeqs")
		if len(sequences) != 0 {
			sequence = sequences[0]
		}
	} else if reserve := bytesField(reply, "pbReserve"); len(reserve) != 0 {
		decoded, err := wire.Unmarshal(schemas.MessageElemSourceMsgPbReserveSchema, reserve)
		if err != nil {
			return nil, false, fmt.Errorf("decode SourceMsg.PbReserve: %w", err)
		}
		sequence = int64Field(decoded, "friendSequence")
	}
	var senderName *string
	if rawSource, present := reply["srcMsg"].([]byte); present {
		commonMessage, err := wire.Unmarshal(schemas.MessageCommonMessageSchema, rawSource)
		if err != nil {
			return nil, false, fmt.Errorf("decode embedded CommonMessage: %w", err)
		}
		name := stringField(childMessage(childMessage(commonMessage, "routingHead"), "group"), "groupCard")
		senderName = &name
	}
	nestedOptions := ctx.options
	nestedOptions.ForwardOuterResID = ""
	nestedOptions.ForwardAvailableFileNames = nil
	nested, err := ParseElements(childMessages(reply, "elems"), ctx.scene, nestedOptions)
	if err != nil {
		return nil, false, fmt.Errorf("parse replied elements: %w", err)
	}
	return &IncomingReply{
		Sequence: sequence, SenderUIN: int64Field(reply, "senderUin"), SenderName: senderName,
		Timestamp: int64Field(reply, "time"), Segments: nested,
	}, true, nil
}

func parseImageSegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	common, businessType, ok := mediaCommon(ctx, 10, 20)
	if !ok {
		return nil, false, nil
	}
	ctx.consume()
	msgInfo, err := wire.Unmarshal(schemas.MessageMediaMsgInfoSchema, bytesField(common, "pbElem"))
	if err != nil {
		return nil, false, fmt.Errorf("decode image MsgInfo: %w", err)
	}
	bodies := childMessages(msgInfo, "msgInfoBody")
	if len(bodies) == 0 {
		return nil, false, nil
	}
	index := childMessage(bodies[0], "index")
	info := childMessage(index, "info")
	pic := childMessage(childMessage(msgInfo, "extBizInfo"), "pic")
	subType := ImageSubTypeSticker
	if int32Field(pic, "bizType") == 0 {
		subType = ImageSubTypeNormal
	}
	summary := stringField(pic, "textSummary")
	if summary == "" {
		summary = "[图片]"
	}
	_ = businessType
	return &IncomingImage{
		FileID: stringField(index, "fileUuid"), Width: int32Field(info, "width"), Height: int32Field(info, "height"),
		SubType: subType, Summary: summary,
	}, true, nil
}

func parseRecordSegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	common, _, ok := mediaCommon(ctx, 12, 22)
	if !ok {
		return nil, false, nil
	}
	ctx.consume()
	msgInfo, err := wire.Unmarshal(schemas.MessageMediaMsgInfoSchema, bytesField(common, "pbElem"))
	if err != nil {
		return nil, false, fmt.Errorf("decode record MsgInfo: %w", err)
	}
	bodies := childMessages(msgInfo, "msgInfoBody")
	if len(bodies) == 0 {
		return nil, false, nil
	}
	index := childMessage(bodies[0], "index")
	info := childMessage(index, "info")
	return &IncomingRecord{
		FileID: stringField(index, "fileUuid"), Duration: int32Field(info, "time"),
		FileHash: stringField(info, "md5"), FileSize: int64Field(info, "fileSize"),
		VoiceFormat: int32Field(info, "format"),
	}, true, nil
}

func parseVideoSegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	common, _, ok := mediaCommon(ctx, 11, 21)
	if !ok {
		return nil, false, nil
	}
	ctx.consume()
	msgInfo, err := wire.Unmarshal(schemas.MessageMediaMsgInfoSchema, bytesField(common, "pbElem"))
	if err != nil {
		return nil, false, fmt.Errorf("decode video MsgInfo: %w", err)
	}
	bodies := childMessages(msgInfo, "msgInfoBody")
	if len(bodies) == 0 {
		return nil, false, nil
	}
	index := childMessage(bodies[0], "index")
	info := childMessage(index, "info")
	return &IncomingVideo{
		FileID: stringField(index, "fileUuid"), Duration: int32Field(info, "time"),
		Width: int32Field(info, "width"), Height: int32Field(info, "height"),
	}, true, nil
}

func mediaCommon(ctx *messageParsingContext, first, second int32) (wire.Message, int32, bool) {
	if !ctx.hasChild("commonElem") {
		return nil, 0, false
	}
	common := ctx.child("commonElem")
	businessType := int32Field(common, "businessType")
	return common, businessType, businessType == first || businessType == second
}

func parseFileSegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	if ctx.scene != MessageSceneGroup || !ctx.hasChild("transElemInfo") {
		return nil, false, nil
	}
	trans := ctx.child("transElemInfo")
	if int32Field(trans, "elemType") != 24 {
		return nil, false, nil
	}
	ctx.consume()
	payload := bytesField(trans, "elemValue")
	if len(payload) < 3 {
		return nil, false, errors.New("group file payload is truncated")
	}
	length := int(binary.BigEndian.Uint16(payload[1:3]))
	if length > len(payload)-3 {
		return nil, false, errors.New("group file protobuf exceeds prefixed payload")
	}
	extra, err := wire.Unmarshal(schemas.MessageExtraGroupFileExtraSchema, payload[3:3+length])
	if err != nil {
		return nil, false, fmt.Errorf("decode GroupFileExtra: %w", err)
	}
	info := childMessage(childMessage(extra, "inner"), "info")
	return &IncomingFile{
		FileID: stringField(info, "fileId"), FileName: stringField(info, "fileName"), FileSize: int64Field(info, "fileSize"),
	}, true, nil
}

func parseForwardSegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	if ctx.hasChild("richMsg") {
		forward := ctx.child("richMsg")
		ctx.consume()
		xmlPayload, err := decompressLightApp(bytesField(forward, "bytesTemplate1"))
		if err != nil {
			return nil, false, err
		}
		body, err := parseForwardXML(xmlPayload)
		if err != nil {
			return nil, false, err
		}
		titles := body.Items[0].Titles
		preview := make([]string, 0, len(titles)-1)
		for _, title := range titles[1:] {
			preview = append(preview, title.Text)
		}
		return &IncomingForward{
			ResID: resolveForwardResID(ctx.options, body.ResID, body.FileName), Title: titles[0].Text,
			Preview: preview, Summary: body.Items[0].Summaries[0].Text,
		}, true, nil
	}
	if !ctx.hasChild("lightAppElem") {
		return nil, false, nil
	}
	elem := ctx.child("lightAppElem")
	jsonPayload, err := decompressLightApp(bytesField(elem, "bytesData"))
	if err != nil {
		return nil, false, err
	}
	appName, present, err := lightAppName(jsonPayload)
	if err != nil {
		return nil, false, err
	}
	if !present || appName != forwardAppName {
		return nil, false, nil
	}
	ctx.consume()
	forward, err := parseForwardJSON(jsonPayload)
	if err != nil {
		return nil, false, err
	}
	detail := forward.Meta.Detail
	preview := make([]string, len(detail.News))
	for i, news := range detail.News {
		preview[i] = news.Text
	}
	return &IncomingForward{
		ResID: resolveForwardResID(ctx.options, detail.ResID, extractExtraFileName(forward.Extra), detail.Uniseq),
		Title: detail.Source, Preview: preview, Summary: detail.Summary,
	}, true, nil
}

func parseMarketFaceSegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	if !ctx.hasChild("marketFace") {
		return nil, false, nil
	}
	market := ctx.child("marketFace")
	ctx.consume()
	summary := stringField(market, "summary")
	if ctx.hasNext() && ctx.hasChild("text") && stringField(ctx.child("text"), "textMsg") == summary {
		ctx.consume()
	}
	faceID := hex.EncodeToString(bytesField(market, "faceId"))
	prefix := faceID
	if len(prefix) > 2 {
		prefix = prefix[:2]
	}
	return &IncomingMarketFace{
		URL:     "https://gxh.vip.qq.com/club/item/parcel/item/" + prefix + "/" + faceID + "/raw300.gif",
		Summary: summary, EmojiID: faceID, EmojiPackageID: int32Field(market, "tabId"), Key: stringField(market, "key"),
	}, true, nil
}

func parseLightAppSegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	if !ctx.hasChild("lightAppElem") {
		return nil, false, nil
	}
	elem := ctx.child("lightAppElem")
	ctx.consume()
	if ctx.hasNext() && ctx.hasChild("text") {
		ctx.consume()
	}
	jsonPayload, err := decompressLightApp(bytesField(elem, "bytesData"))
	if err != nil {
		return nil, false, err
	}
	appName, present, err := lightAppName(jsonPayload)
	if err != nil {
		return nil, false, err
	}
	if !present {
		return nil, false, nil
	}
	return &IncomingLightApp{AppName: appName, JSONPayload: jsonPayload}, true, nil
}

func parseMarkdownSegment(ctx *messageParsingContext) (IncomingSegment, bool, error) {
	if !ctx.hasChild("commonElem") {
		return nil, false, nil
	}
	common := ctx.child("commonElem")
	if int32Field(common, "serviceType") != 45 || int32Field(common, "businessType") != 1 {
		return nil, false, nil
	}
	ctx.consume()
	markdown, err := wire.Unmarshal(schemas.MessageExtraMarkdownExtraSchema, bytesField(common, "pbElem"))
	if err != nil {
		return nil, false, fmt.Errorf("decode MarkdownExtra: %w", err)
	}
	return &IncomingMarkdown{Content: stringField(markdown, "content")}, true, nil
}
