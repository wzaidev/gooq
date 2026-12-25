package snowluma

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

var decodedWireFields = map[string]bool{
	"text": true, "face": true, "notOnlineImage": true, "transElem": true,
	"marketFace": true, "customFace": true, "richMsg": true, "groupFile": true,
	"videoFile": true, "srcMsg": true, "lightApp": true, "commonElem": true,
	"extraInfo": true, "generalFlags": true,
}

var metadataWireFields = map[string]bool{"extraInfo": true, "generalFlags": true}

// DecodeRichBody decodes an already unmarshaled Proton MessageBody. Embedded
// failures are non-fatal; use DecodeRichBodyResult to retain their diagnostics.
func DecodeRichBody(body wire.Message, isGroup bool, options ...Option) []Element {
	return DecodeRichBodyResult(body, isGroup, options...).Elements
}

// DecodeRichBodyResult decodes a MessageBody and returns both content and every
// unknown-field/malformed-payload diagnostic encountered along the way.
func DecodeRichBodyResult(body wire.Message, isGroup bool, options ...Option) Result {
	decoder := newDecoder(options)
	decoder.decodeBody(body, isGroup)
	return decoder.result
}

// DecodeRichBodyBytes decodes a complete Proton MessageBody. Unlike embedded
// element failures, a malformed top-level protobuf is an explicit error.
func DecodeRichBodyBytes(data []byte, isGroup bool, options ...Option) ([]Element, error) {
	result, err := DecodeRichBodyBytesResult(data, isGroup, options...)
	if err != nil {
		return nil, err
	}
	return result.Elements, nil
}

// DecodeRichBodyBytesResult is the diagnostic-retaining byte-slice counterpart.
func DecodeRichBodyBytesResult(data []byte, isGroup bool, options ...Option) (Result, error) {
	body, err := wire.Unmarshal(schemas.MessageMessageBodySchema, data)
	if err != nil {
		return Result{}, fmt.Errorf("snowluma: decode MessageBody: %w", err)
	}
	return DecodeRichBodyResult(body, isGroup, options...), nil
}

// HasDecodableContent checks presence, not decode success. An element whose
// service type is not understood still counts as content and must not be treated
// as an empty push by a caller.
func HasDecodableContent(body wire.Message) bool {
	richText := child(body, "richText")
	if richText != nil {
		if len(children(richText, "elems")) > 0 || present(richText, "ptt") || present(richText, "notOnlineFile") {
			return true
		}
	}
	return len(bytesField(body, "msgContent")) > 0
}

// IsOfflineFileReceipt distinguishes a download acknowledgement from a new C2C
// file. Malformed msgContent is diagnosed and does not become a receipt.
func IsOfflineFileReceipt(body wire.Message, options ...Option) bool {
	decoder := newDecoder(options)
	return decoder.isOfflineFileReceipt(body)
}

func (d *decoder) isOfflineFileReceipt(body wire.Message) bool {
	if isOfflineFileReceiptMetadata(child(child(body, "richText"), "notOnlineFile")) {
		return true
	}
	content := bytesField(body, "msgContent")
	if len(content) == 0 {
		return false
	}
	extra := d.decodeProtobufPayload("messageBody.msgContent", content, schemas.MessageFileExtraSchema)
	return isOfflineFileReceiptMetadata(child(extra, "file"))
}

func (d *decoder) decodeBody(body wire.Message, isGroup bool) {
	d.logUnknownWireFields(body, "body")
	richText := child(body, "richText")
	if richText != nil {
		d.logUnknownWireFields(richText, "body.richText")
		elements := d.convertElements(children(richText, "elems"), isGroup)
		d.extractRichTextExtras(richText, &elements, isGroup)
		d.result.Elements = append(d.result.Elements, elements...)
	}
	if content := bytesField(body, "msgContent"); len(content) > 0 {
		d.extractMsgContent(content, &d.result.Elements)
	}
}

type bigFaceDecode struct {
	extra wire.Message
	valid bool
}

func (d *decoder) decodeBigFacesOnce(elems []wire.Message) map[int]bigFaceDecode {
	result := make(map[int]bigFaceDecode)
	for index, elem := range elems {
		common := child(elem, "commonElem")
		if int32Field(common, "serviceType") != 37 || !present(common, "pbElem") {
			continue
		}
		extra := d.decodeProtobufPayload("commonElem.bigFace", bytesField(common, "pbElem"), schemas.ElementQFaceExtraSchema)
		result[index] = bigFaceDecode{extra: extra, valid: isValidBigFace(extra)}
	}
	return result
}

func isValidBigFace(extra wire.Message) bool {
	if extra == nil {
		return false
	}
	value, ok := extra["qsid"]
	if !ok || value == nil {
		return false
	}
	_, _, numeric := wire.Numeric(value)
	return numeric && int32Field(extra, "qsid") >= 0
}

const bigFaceCompatSuffix = "]请使用最新版手机QQ体验新功能"

func isBigFaceCompatibilityText(extra, text wire.Message) bool {
	faceText := stringField(extra, "text")
	reserve := bytesField(text, "pbReserve")
	if faceText == "" || stringField(text, "str") != faceText || len(reserve) == 0 {
		return false
	}
	faceTextAfterSlice := javascriptSliceOne(faceText)
	expected, err := wire.Marshal(schemas.ElementTextElemSchema, wire.Message{"str": "[" + faceTextAfterSlice + bigFaceCompatSuffix})
	return err == nil && bytes.Equal(reserve, expected)
}

func javascriptSliceOne(value string) string {
	// JavaScript slice(1) removes one UTF-16 code unit. Removing the high
	// surrogate of a non-BMP rune leaves a lone low surrogate; TextEncoder, used
	// by Proton, replaces that surrogate with U+FFFD.
	for _, r := range value {
		size := len(string(r))
		if r > 0xFFFF {
			return "\uFFFD" + value[size:]
		}
		return value[size:]
	}
	return ""
}

func (d *decoder) convertElements(elems []wire.Message, isGroup bool) []Element {
	result := []Element{}
	cards := d.decodeCardsOnce(elems)
	bigFaces := d.decodeBigFacesOnce(elems)
	markdown := d.decodeMarkdownElementsOnce(elems)
	keyboards := d.decodeInlineKeyboardsOnce(elems)
	hasRichContent := false
	for _, card := range cards {
		if card.rich != nil && card.rich.element != nil || card.light != nil && card.light.element != nil {
			hasRichContent = true
		}
	}
	for _, element := range markdown {
		switch element.(type) {
		case *MarkdownElement, *FlashFileElement:
			hasRichContent = true
		}
	}
	var previousBigFace wire.Message
	sawReply := false
	dropNextBlankText := false

elementsLoop:
	for index, elem := range elems {
		resultCountBeforeElement := len(result)
		precedingBigFace := previousBigFace
		bigFace, bigFaceAttempted := bigFaces[index]
		if bigFaceAttempted && bigFace.valid {
			previousBigFace = bigFace.extra
		} else {
			previousBigFace = nil
		}
		d.logUnknownWireMetadata(elem, "elem", 0)

		unsupported := []string{}
		for _, field := range sortedPresentFields(elem) {
			if !decodedWireFields[field] {
				unsupported = append(unsupported, field)
			}
		}
		if len(unsupported) > 0 {
			d.report(Diagnostic{
				Message: "wire element ignored fields=" + strings.Join(unsupported, ",") + " reason=no MessageElement decoder",
				Reason:  "no MessageElement decoder", Path: "elem", Fields: unsupported,
			})
		}

		if source := child(elem, "srcMsg"); source != nil {
			sequences := uint32Values(source, "origSeqs")
			replySeq := uint32(0)
			if len(sequences) > 0 {
				replySeq = sequences[0]
			}
			if replySeq > 0 {
				reply := &ReplyElement{ReplySeq: replySeq, ReplySenderUIN: uint64Field(source, "senderUin"), ReplyTime: int32Field(source, "time")}
				rawElements := byteSlices(source, "elemsRaw")
				if len(rawElements) > 0 {
					decoded := []wire.Message{}
					for rawIndex, raw := range rawElements {
						nested := d.decodeProtobufPayload(fmt.Sprintf("srcMsg.elemsRaw[%d]", rawIndex), raw, schemas.ElementElemSchema)
						if nested != nil {
							decoded = append(decoded, nested)
						}
					}
					if len(decoded) > 0 {
						reply.ReplyElements = d.convertElements(decoded, isGroup)
					}
				}
				if sourceMessage := bytesField(source, "sourceMsg"); len(sourceMessage) > 0 && !replyHasFile(reply.ReplyElements) {
					push := d.decodeProtobufPayload("srcMsg.sourceMsg", sourceMessage, schemas.MessagePushMsgBodySchema)
					file := child(child(child(push, "body"), "richText"), "notOnlineFile")
					if stringField(file, "fileName") != "" {
						reply.ReplyElements = append(reply.ReplyElements, &FileElement{
							FileName: stringField(file, "fileName"), FileSize: uint64Field(file, "fileSize"), FileID: stringField(file, "fileUuid"),
						})
					}
				}
				result = append(result, reply)
			}
			sawReply = true
		}

		if text := child(elem, "text"); text != nil {
			suppressBigFaceText := precedingBigFace != nil && isBigFaceCompatibilityText(precedingBigFace, text)
			if !suppressBigFaceText {
				var mention wire.Message
				if reserve := bytesField(text, "pbReserve"); len(reserve) > 0 {
					mention = d.decodeProtobufPayload("text.pbReserve", reserve, schemas.ElementMentionExtraSchema)
				}
				hasAttr6 := len(bytesField(text, "attr6Buf")) > 11
				mentionType := int32(0)
				if mention != nil {
					mentionType = int32Field(mention, "type")
				}
				hasMention := mention != nil && (mentionType == 1 || mentionType == 2)
				if sawReply && mention != nil && mentionType == 2 && uint32Field(mention, "uin") == 0 {
					dropNextBlankText = true
					continue elementsLoop
				}
				if dropNextBlankText {
					dropNextBlankText = false
					if !hasMention && trimJavaScriptWhitespace(stringField(text, "str")) == "" {
						continue elementsLoop
					}
				}
				if hasAttr6 || hasMention {
					at := &AtElement{Text: stringField(text, "str")}
					if hasAttr6 {
						buffer := bytesField(text, "attr6Buf")
						at.TargetUIN = binary.BigEndian.Uint32(buffer[7:11])
					}
					if hasMention {
						at.UID = stringField(mention, "uid")
						if at.TargetUIN == 0 {
							at.TargetUIN = uint32Field(mention, "uin")
						}
					}
					result = append(result, at)
				} else if plain := stringField(text, "str"); plain != "" {
					if hasRichContent {
						// The rich card and this plain sibling are QQ's single logical
						// element. Failed cards never reach this branch.
					} else {
						result = append(result, &TextElement{Text: plain})
					}
				}
			}
		}

		if face := child(elem, "face"); face != nil {
			faceID := int32Field(face, "index")
			if faceID >= 0 {
				result = append(result, &FaceElement{FaceID: int64(faceID)})
			}
		}

		if market := child(elem, "marketFace"); market != nil && len(bytesField(market, "faceId")) == 16 {
			result = append(result, &MarketFaceElement{
				Text: stringField(market, "faceName"), EmojiID: lowerHex(bytesField(market, "faceId")),
				EmojiPackageID: uint32Field(market, "tabId"), EmojiKey: stringField(market, "key"),
			})
		}

		if image := child(elem, "notOnlineImage"); image != nil && len(bytesField(image, "picMd5")) == 16 {
			md5Hex := upperHex(bytesField(image, "picMd5"))
			urlPath := stringField(image, "origUrl")
			if urlPath == "" {
				urlPath = stringField(image, "bigUrl")
			}
			imageURL := makeImageURL(urlPath)
			if imageURL == "" && urlPath == "" {
				imageURL = imageURLFromMD5(md5Hex)
			}
			reserve := child(image, "pbRes")
			subType := int64(int32Field(reserve, "subType"))
			summary := stringField(reserve, "summary")
			if summary == "" {
				if subType == 1 {
					summary = "[动画表情]"
				} else {
					summary = "[图片]"
				}
			}
			result = append(result, &ImageElement{
				ImageURL: imageURL, FileID: firstNonempty(stringField(image, "filePath"), md5Hex),
				FileSize: uint32Field(image, "fileLen"), Width: int64(uint32Field(image, "picWidth")), Height: int64(uint32Field(image, "picHeight")),
				SubType: subType, Summary: summary, MD5Hex: md5Hex,
			})
		}

		if image := child(elem, "customFace"); image != nil && len(bytesField(image, "md5")) == 16 {
			md5Hex := upperHex(bytesField(image, "md5"))
			original := stringField(image, "origUrl")
			imageURL := makeImageURL(original)
			if imageURL == "" && original == "" {
				imageURL = imageURLFromMD5(md5Hex)
			}
			reserve := child(image, "pbRes")
			subType := int64(int32Field(reserve, "subType"))
			summary := stringField(reserve, "summary")
			if summary == "" {
				if subType == 1 {
					summary = "[动画表情]"
				} else {
					summary = "[图片]"
				}
			}
			result = append(result, &ImageElement{
				ImageURL: imageURL, FileID: firstNonempty(stringField(image, "filePath"), md5Hex), FileSize: uint32Field(image, "size"),
				Width: int64(int32Field(image, "width")), Height: int64(int32Field(image, "height")), SubType: subType, Summary: summary, MD5Hex: md5Hex,
			})
		}

		if video := child(elem, "videoFile"); video != nil {
			hash := ""
			if len(bytesField(video, "fileMd5")) > 0 {
				hash = upperHex(bytesField(video, "fileMd5"))
			}
			result = append(result, &VideoElement{
				FileID: stringField(video, "fileUuid"), FileName: stringField(video, "fileName"), FileSize: int64(int32Field(video, "fileSize")),
				Duration: int64(int32Field(video, "fileTime")), FileHash: hash, Width: int64(int32Field(video, "fileWidth")),
				Height: int64(int32Field(video, "fileHeight")), VideoFormat: int64(int32Field(video, "fileFormat")),
				MediaNode: &MediaNode{FileUUID: stringField(video, "fileUuid"), Info: MediaInfo{
					FileSize: int64(int32Field(video, "fileSize")), FileHash: hash, FileName: stringField(video, "fileName"),
					Width: int64(int32Field(video, "fileWidth")), Height: int64(int32Field(video, "fileHeight")), Time: int64(int32Field(video, "fileTime")),
					Type: MediaFileType{Type: 2, VideoFormat: int64(int32Field(video, "fileFormat"))},
				}},
			})
		}

		if file := child(elem, "groupFile"); file != nil {
			result = append(result, &FileElement{FileID: stringField(file, "fileId"), FileName: stringField(file, "filename"), FileSize: uint64Field(file, "fileSize")})
		}

		if trans := child(elem, "transElem"); trans != nil {
			resultCountBeforeTrans := len(result)
			value := bytesField(trans, "elemValue")
			if int32Field(trans, "elemType") == 24 && len(value) > 3 {
				length := int(value[1])<<8 | int(value[2])
				if len(value) >= 3+length {
					extra := d.decodeProtobufPayload("transElem.groupFile", value[3:3+length], schemas.ElementGroupFileExtraSchema)
					info := child(child(extra, "inner"), "info")
					if info != nil {
						result = append(result, &FileElement{FileName: stringField(info, "fileName"), FileSize: uint64Field(info, "fileSize"), FileID: stringField(info, "fileId")})
					}
				}
			}
			if len(result) == resultCountBeforeTrans {
				d.report(Diagnostic{
					Message: fmt.Sprintf("wire transElem ignored elemType=%d reason=no recognized MessageElement payload", int32Field(trans, "elemType")),
					Reason:  "no recognized MessageElement payload", Path: "transElem",
				})
			}
		}

		if card := cards[index]; card.rich != nil && card.rich.element != nil {
			result = append(result, card.rich.element)
		}
		if card := cards[index]; card.light != nil && card.light.element != nil {
			result = append(result, card.light.element)
		}

		if common := child(elem, "commonElem"); common != nil {
			serviceType := int32Field(common, "serviceType")
			businessType := uint32Field(common, "businessType")
			resultCountBeforeCommon := len(result)
			if serviceType == 2 {
				result = append(result, &PokeElement{SubType: businessType})
			} else if serviceType == 3 && len(bytesField(common, "pbElem")) > 1 {
				if image := d.decodeFlashImage(bytesField(common, "pbElem")); image != nil {
					result = append(result, image)
				}
			} else if present(common, "pbElem") && (serviceType == 48 || isMediaBusinessType(businessType)) {
				if media := d.decodeNTMedia(common, isGroup); media != nil {
					result = append(result, media)
				}
			} else if serviceType == 33 && present(common, "pbElem") {
				extra := d.decodeProtobufPayload("commonElem.smallFace", bytesField(common, "pbElem"), schemas.ElementQSmallFaceExtraSchema)
				if extra != nil {
					result = append(result, &FaceElement{FaceID: int64(uint32Field(extra, "faceId"))})
				}
			} else if serviceType == 37 && present(common, "pbElem") {
				if bigFaceAttempted && bigFace.valid {
					face := &FaceElement{FaceID: int64(int32Field(bigFace.extra, "qsid"))}
					if value, ok := bigFace.extra["resultId"].(string); ok {
						face.ResultID = value
					}
					result = append(result, face)
				}
			} else if serviceType == 45 && len(bytesField(common, "pbElem")) > 0 {
				if element, attempted := markdown[index]; attempted && element != nil {
					result = append(result, element)
				}
			} else if (serviceType == 46 || serviceType == 50 || serviceType == 51) && businessType == 1 && len(bytesField(common, "pbElem")) > 0 {
				if element, attempted := keyboards[index]; attempted && element != nil {
					result = append(result, element)
				}
			}
			if len(result) == resultCountBeforeCommon {
				d.report(Diagnostic{
					Message: fmt.Sprintf("wire commonElem ignored serviceType=%d businessType=%d reason=no recognized MessageElement payload", serviceType, businessType),
					Reason:  "no recognized MessageElement payload", Path: "commonElem", ServiceType: serviceType, BusinessType: businessType,
				})
			}
		}

		if len(result) == resultCountBeforeElement {
			ignored := []string{}
			for _, field := range sortedPresentFields(elem) {
				if decodedWireFields[field] && !metadataWireFields[field] && field != "transElem" && field != "commonElem" {
					ignored = append(ignored, field)
				}
			}
			if len(ignored) > 0 {
				d.report(Diagnostic{
					Message: "wire element ignored fields=" + strings.Join(ignored, ",") + " reason=no recognized MessageElement payload",
					Reason:  "no recognized MessageElement payload", Path: "elem", Fields: ignored,
				})
			}
		}
	}
	return dropLegacyImageSiblings(result)
}

func firstNonempty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func replyHasFile(elements []Element) bool {
	for _, element := range elements {
		if element.Type() == ElementFile {
			return true
		}
	}
	return false
}

func isMediaBusinessType(businessType uint32) bool {
	switch businessType {
	case 10, 20, 11, 21, 12, 22:
		return true
	default:
		return false
	}
}

func (d *decoder) decodeFlashImage(data []byte) Element {
	position := 1
	length, count := binary.Uvarint(data[position:])
	if count <= 0 {
		d.reportMessage("wire protobuf payload ignored source=commonElem.flashImage reason="+classifyLengthError(count), classifyLengthError(count), "commonElem.flashImage")
		return nil
	}
	position += count
	if length > uint64(len(data)-position) {
		return nil
	}
	image := d.decodeProtobufPayload("commonElem.flashImage", data[position:position+int(length)], schemas.ElementNotOnlineImageSchema)
	if image == nil {
		return nil
	}
	result := &ImageElement{
		FileID: stringField(image, "filePath"), FileSize: uint32Field(image, "fileLen"),
		Width: int64(uint32Field(image, "picWidth")), Height: int64(uint32Field(image, "picHeight")),
		Flash: true, Summary: "[flash image]", SubType: int64(int32Field(child(image, "pbRes"), "subType")),
	}
	if md5 := bytesField(image, "picMd5"); len(md5) > 0 {
		result.ImageURL = "http://gchat.qpic.cn/gchatpic_new/0/0-0-" + upperHex(md5) + "/0"
	}
	return result
}

func classifyLengthError(count int) string {
	if count == 0 {
		return "protobuf_truncated"
	}
	return "protobuf_varint_overflow"
}

func (d *decoder) decodeNTMedia(common wire.Message, isGroup bool) Element {
	info := d.decodeProtobufPayload("commonElem.msgInfo", bytesField(common, "pbElem"), schemas.ElementMsgInfoSchema)
	bodies := children(info, "msgInfoBody")
	if len(bodies) == 0 {
		return nil
	}
	index := child(bodies[0], "index")
	fileInfo := child(index, "info")
	if fileInfo == nil {
		return nil
	}
	businessType := uint32Field(common, "businessType")
	switch businessType {
	case 10, 20:
		fileID := firstNonempty(stringField(fileInfo, "fileName"), stringField(index, "fileUuid"))
		image := &ImageElement{
			FileID: fileID, FileSize: uint32Field(fileInfo, "fileSize"), Width: int64(uint32Field(fileInfo, "width")),
			Height: int64(uint32Field(fileInfo, "height")), ImageURL: ntImageURLFromMsgInfo(bodies[0], isGroup),
		}
		d.assignValidFingerprints(image, stringField(fileInfo, "fileHash"), stringField(fileInfo, "fileSha1"), "commonElem image")
		if image.FileID == "" && image.MD5Hex != "" {
			image.FileID = strings.ToLower(image.MD5Hex) + ".png"
		}
		if image.ImageURL == "" && image.MD5Hex != "" {
			image.ImageURL = imageURLFromMD5(image.MD5Hex)
		}
		image.PicFormat = uint32Field(child(fileInfo, "type"), "picFormat")
		if picture := child(child(info, "extBizInfo"), "pic"); picture != nil {
			image.SubType = int64(uint32Field(picture, "bizType"))
			image.Summary = stringField(picture, "textSummary")
			if image.Summary == "" {
				if image.SubType == 1 {
					image.Summary = "[动画表情]"
				} else {
					image.Summary = "[图片]"
				}
			}
		}
		if hasUsableImageIdentity(image) {
			return image
		}
	case 12, 22:
		record := &RecordElement{
			FileName: stringField(fileInfo, "fileName"), FileID: stringField(index, "fileUuid"), Duration: uint32Field(fileInfo, "time"),
			FileHash: stringField(fileInfo, "fileHash"), FileSize: uint32Field(fileInfo, "fileSize"),
			VoiceFormat: uint32Field(child(fileInfo, "type"), "voiceFormat"), MediaNode: buildMediaNode(index, fileInfo),
		}
		d.assignValidFingerprints(record, stringField(fileInfo, "fileHash"), stringField(fileInfo, "fileSha1"), "commonElem record")
		return record
	case 11, 21:
		video := &VideoElement{
			FileName: stringField(fileInfo, "fileName"), FileID: stringField(index, "fileUuid"), FileSize: int64(uint32Field(fileInfo, "fileSize")),
			Duration: int64(uint32Field(fileInfo, "time")), FileHash: stringField(fileInfo, "fileHash"),
			Width: int64(uint32Field(fileInfo, "width")), Height: int64(uint32Field(fileInfo, "height")),
			VideoFormat: int64(uint32Field(child(fileInfo, "type"), "videoFormat")), MediaNode: buildMediaNode(index, fileInfo),
		}
		d.assignValidFingerprints(video, stringField(fileInfo, "fileHash"), stringField(fileInfo, "fileSha1"), "commonElem video")
		return video
	}
	return nil
}

func buildMediaNode(index, info wire.Message) *MediaNode {
	return &MediaNode{
		FileUUID: stringField(index, "fileUuid"), StoreID: uint32Field(index, "storeId"), UploadTime: uint32Field(index, "uploadTime"),
		TTL: uint32Field(index, "ttl"), SubType: uint32Field(index, "subType"), Info: MediaInfo{
			FileSize: int64(uint32Field(info, "fileSize")), FileHash: stringField(info, "fileHash"), FileSHA1: stringField(info, "fileSha1"),
			FileName: stringField(info, "fileName"), Width: int64(uint32Field(info, "width")), Height: int64(uint32Field(info, "height")),
			Time: int64(uint32Field(info, "time")), Original: uint32Field(info, "original"), Type: MediaFileType{
				Type: uint32Field(child(info, "type"), "type"), PicFormat: uint32Field(child(info, "type"), "picFormat"),
				VideoFormat: int64(uint32Field(child(info, "type"), "videoFormat")), VoiceFormat: uint32Field(child(info, "type"), "voiceFormat"),
			},
		},
	}
}

type fingerprintTarget interface {
	setFingerprints(md5Hex, sha1Hex string)
}

func (element *ImageElement) setFingerprints(md5Hex, sha1Hex string) {
	element.MD5Hex, element.SHA1Hex = md5Hex, sha1Hex
}
func (element *RecordElement) setFingerprints(md5Hex, sha1Hex string) {
	element.MD5Hex, element.SHA1Hex = md5Hex, sha1Hex
}
func (element *VideoElement) setFingerprints(md5Hex, sha1Hex string) {
	element.MD5Hex, element.SHA1Hex = md5Hex, sha1Hex
}

func (d *decoder) assignValidFingerprints(element fingerprintTarget, md5Hex, sha1Hex, source string) {
	if md5Hex != "" && !md5Pattern.MatchString(md5Hex) {
		d.reportMessage(fmt.Sprintf("wire %s ignored invalid md5 fingerprint length=%d", source, len(md5Hex)), "invalid_md5", source)
		md5Hex = ""
	}
	if sha1Hex != "" && !sha1Pattern.MatchString(sha1Hex) {
		d.reportMessage(fmt.Sprintf("wire %s ignored invalid sha1 fingerprint length=%d", source, len(sha1Hex)), "invalid_sha1", source)
		sha1Hex = ""
	}
	element.setFingerprints(md5Hex, sha1Hex)
}

func hasUsableImageIdentity(element *ImageElement) bool {
	return element.FileID != "" || md5Pattern.MatchString(element.MD5Hex) || isUsableImageURL(element.ImageURL)
}

func isNTImage(element *ImageElement) bool {
	if !hasUsableImageIdentity(element) {
		return false
	}
	return element.PicFormat != 0 || element.SHA1Hex != "" || strings.Contains(element.ImageURL, "://multimedia.nt.qq.com.cn/")
}

func sameImageFile(left, right *ImageElement) bool {
	if left.FileID != "" && right.FileID != "" && left.FileID == right.FileID {
		return true
	}
	return left.MD5Hex != "" && right.MD5Hex != "" && left.MD5Hex == right.MD5Hex
}

func dropLegacyImageSiblings(elements []Element) []Element {
	ntImages := []*ImageElement{}
	for _, element := range elements {
		if image, ok := element.(*ImageElement); ok && isNTImage(image) {
			ntImages = append(ntImages, image)
		}
	}
	result := make([]Element, 0, len(elements))
	for _, element := range elements {
		image, isImage := element.(*ImageElement)
		if !isImage || isNTImage(image) {
			result = append(result, element)
			continue
		}
		if image.ImageURL == "" || !isUsableImageURL(image.ImageURL) {
			continue
		}
		duplicate := false
		for _, nt := range ntImages {
			if sameImageFile(nt, image) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			result = append(result, element)
		}
	}
	return result
}

func (d *decoder) extractRichTextExtras(richText wire.Message, elements *[]Element, isGroup bool) {
	hasNTV2Record := false
	for _, element := range *elements {
		if element.Type() == ElementRecord {
			hasNTV2Record = true
			break
		}
	}
	if ptt := child(richText, "ptt"); ptt != nil && !hasNTV2Record {
		md5Hex := ""
		if len(bytesField(ptt, "fileMd5")) > 0 {
			md5Hex = upperHex(bytesField(ptt, "fileMd5"))
		}
		record := &RecordElement{
			FileName: stringField(ptt, "fileName"), FileSize: uint32Field(ptt, "fileSize"), Duration: uint32Field(ptt, "time"),
			FileHash: md5Hex, VoiceFormat: uint32Field(ptt, "format"),
		}
		d.assignValidFingerprints(record, md5Hex, "", "ptt")
		if isGroup && uint64Field(ptt, "fileId") != 0 {
			record.FileID = stringField(ptt, "groupFileKey")
		} else if uuid := bytesField(ptt, "fileUuid"); len(uuid) > 0 {
			record.FileID = strings.ToValidUTF8(string(uuid), "\uFFFD")
		}
		record.MediaNode = &MediaNode{FileUUID: record.FileID, Info: MediaInfo{
			FileSize: int64(record.FileSize), FileHash: md5Hex, FileName: record.FileName, Time: int64(record.Duration),
			Type: MediaFileType{Type: 3, VoiceFormat: record.VoiceFormat},
		}}
		*elements = append(*elements, record)
	}
	if file := child(richText, "notOnlineFile"); file != nil && !isOfflineFileReceiptMetadata(file) {
		*elements = append(*elements, &FileElement{
			FileID: stringField(file, "fileUuid"), FileName: stringField(file, "fileName"),
			FileSize: uint64Field(file, "fileSize"), FileHash: stringField(file, "fileHash"),
		})
	}
}

func (d *decoder) extractMsgContent(content []byte, elements *[]Element) {
	extra := d.decodeProtobufPayload("messageBody.msgContent", content, schemas.MessageFileExtraSchema)
	file := child(extra, "file")
	if file == nil || isOfflineFileReceiptMetadata(file) || stringField(file, "fileUuid") == "" {
		return
	}
	*elements = append(*elements, &FileElement{
		FileID: stringField(file, "fileUuid"), FileName: stringField(file, "fileName"),
		FileSize: uint64Field(file, "fileSize"), FileHash: stringField(file, "fileHash"),
	})
}

func isOfflineFileReceiptMetadata(file wire.Message) bool {
	return uint32Field(file, "downloadFlag") == 2 || uint32Field(file, "fileType") == 1 && uint32Field(file, "subcmd") == 2
}
