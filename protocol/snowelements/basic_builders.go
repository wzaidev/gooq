package snowelements

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func marshal(schema *wire.Schema, message wire.Message) ([]byte, error) {
	encoded, err := wire.Marshal(schema, message)
	if err != nil {
		return nil, fmt.Errorf("snowelements: encode %s: %w", schema.Name, err)
	}
	return encoded, nil
}

func deflatedPayload(content string) ([]byte, error) {
	var compressed bytes.Buffer
	writer := zlib.NewWriter(&compressed)
	if _, err := writer.Write([]byte(content)); err != nil {
		return nil, fmt.Errorf("snowelements: deflate rich payload: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("snowelements: deflate rich payload: %w", err)
	}
	payload := make([]byte, compressed.Len()+1)
	payload[0] = 1
	copy(payload[1:], compressed.Bytes())
	return payload, nil
}

func buildText(_ context.Context, element Element, _ *SendContext, _ *buildState) ([]wire.Message, error) {
	return []wire.Message{{"text": wire.Message{"str": element["text"]}}}, nil
}

// BuildJSONElement encodes a generic JSON object as a deflated LightApp payload.
func BuildJSONElement(value any) (wire.Message, error) {
	element, err := ValidateMessageElement(value, W)
	if err != nil {
		return nil, err
	}
	return makeJSONElem(element)
}

func makeJSONElem(element Element) (wire.Message, error) {
	payload, err := deflatedPayload(element["text"].(string))
	if err != nil {
		return nil, err
	}
	return wire.Message{"lightApp": wire.Message{"data": payload}}, nil
}

func buildJSON(_ context.Context, element Element, _ *SendContext, _ *buildState) ([]wire.Message, error) {
	return single(makeJSONElem(element))
}

// BuildXMLElement encodes generic XML as RichMsg with the source subtype rule.
func BuildXMLElement(value any) (wire.Message, error) {
	element, err := ValidateMessageElement(value, W)
	if err != nil {
		return nil, err
	}
	return makeXMLElement(element)
}

func makeXMLElement(element Element) (wire.Message, error) {
	payload, err := deflatedPayload(element["text"].(string))
	if err != nil {
		return nil, err
	}
	serviceID := int64(35)
	if subType, present := integerValue(element, "subType"); present && subType != 0 {
		serviceID = subType
	}
	return wire.Message{"richMsg": wire.Message{
		"serviceId": int32(serviceID),
		"template1": payload,
	}}, nil
}

func buildXML(_ context.Context, element Element, _ *SendContext, _ *buildState) ([]wire.Message, error) {
	return single(makeXMLElement(element))
}

// BuildMarkdownElement encodes CommonElem service 45 / business 1.
func BuildMarkdownElement(value any) (wire.Message, error) {
	element, err := ValidateMessageElement(value, W)
	if err != nil {
		return nil, err
	}
	return makeMarkdownElement(element)
}

func makeMarkdownElement(element Element) (wire.Message, error) {
	data, err := marshal(proton.ActionMarkdownDataSchema, wire.Message{"content": element["text"]})
	if err != nil {
		return nil, err
	}
	return wire.Message{"commonElem": wire.Message{
		"serviceType": int32(45), "pbElem": data, "businessType": uint32(1),
	}}, nil
}

func buildMarkdown(_ context.Context, element Element, _ *SendContext, _ *buildState) ([]wire.Message, error) {
	return single(makeMarkdownElement(element))
}

// BuildMarketFaceElement encodes the verified 300x300 market-face constants.
func BuildMarketFaceElement(value any) (wire.Message, error) {
	element, err := ValidateMessageElement(value, W)
	if err != nil {
		return nil, err
	}
	return makeMarketFaceElement(element)
}

func makeMarketFaceElement(element Element) (wire.Message, error) {
	faceID, err := hex.DecodeString(strings.TrimSpace(element["emojiId"].(string)))
	if err != nil || len(faceID) != 16 {
		return nil, validationError(ValidationInvalidField, "market face emojiId is not a 16-byte GUID", ElementMarketFace, "emojiId")
	}
	reserve, err := marshal(proton.ElementMarketFacePbReserveSchema, wire.Message{"field8": uint32(1)})
	if err != nil {
		return nil, err
	}
	tabID, _ := integerValue(element, "emojiPackageId")
	return wire.Message{"marketFace": wire.Message{
		"faceName":    stringValue(element["text"]),
		"itemType":    uint32(6),
		"faceInfo":    uint32(1),
		"faceId":      faceID,
		"tabId":       uint32(tabID),
		"subType":     uint32(3),
		"key":         stringValue(element["emojiKey"]),
		"imageWidth":  uint32(300),
		"imageHeight": uint32(300),
		"pbReserve":   reserve,
	}}, nil
}

func buildMarketFace(_ context.Context, element Element, _ *SendContext, _ *buildState) ([]wire.Message, error) {
	return single(makeMarketFaceElement(element))
}

// BuildWindowShakeElement builds one private-only window-shake wire element.
func BuildWindowShakeElement(value any, scene OutboundMessageScene) (wire.Message, error) {
	element, err := ValidateMessageElement(value, W)
	if err != nil {
		return nil, err
	}
	if err := AssertWindowShakeSendPolicy(1, 1, scene); err != nil {
		return nil, err
	}
	return makePokeElement(element)
}

func makePokeElement(element Element) (wire.Message, error) {
	pokeType, _ := integerValue(element, "subType")
	data, err := marshal(proton.ElementPokeExtraSchema, wire.Message{"type": uint32(pokeType)})
	if err != nil {
		return nil, err
	}
	return wire.Message{"commonElem": wire.Message{
		"serviceType": int32(2), "pbElem": data, "businessType": uint32(pokeType),
	}}, nil
}

func buildPoke(_ context.Context, element Element, _ *SendContext, _ *buildState) ([]wire.Message, error) {
	return single(makePokeElement(element))
}

func mentionReserve(mentionAll bool, targetUIN int64, uid string) ([]byte, error) {
	mentionType := int32(2)
	uin := uint32(targetUIN)
	if mentionAll {
		mentionType = 1
		uin = 0
		uid = "all"
	}
	return marshal(proton.ActionMentionExtraSendSchema, wire.Message{
		"type": mentionType, "uin": uin, "field5": int32(0), "uid": uid,
	})
}

func resolveMentionDisplay(send *SendContext, targetUIN uint64) string {
	if send == nil || send.Identity == nil || targetUIN == 0 {
		return ""
	}
	if send.GroupID != nil {
		member, ok := send.Identity.FindGroupMember(*send.GroupID, targetUIN)
		if ok {
			if name := strings.TrimSpace(member.Card); name != "" {
				return name
			}
			if name := strings.TrimSpace(member.Nickname); name != "" {
				return name
			}
		}
		return ""
	}
	friend, ok := send.Identity.FindFriend(targetUIN)
	if !ok {
		return ""
	}
	if name := strings.TrimSpace(friend.Remark); name != "" {
		return name
	}
	return strings.TrimSpace(friend.Nickname)
}

func makeAtElement(element Element, send *SendContext) (wire.Message, error) {
	targetUIN, _ := integerValue(element, "targetUin")
	uid := stringValue(element["uid"])
	mentionAll := uid == "all" || targetUIN == 0
	reserve, err := mentionReserve(mentionAll, targetUIN, uid)
	if err != nil {
		return nil, err
	}
	text := stringValue(element["text"])
	if text == "" {
		if mentionAll {
			text = "@全体成员 "
		} else if name := resolveMentionDisplay(send, uint64(targetUIN)); name != "" {
			text = "@" + name + " "
		} else {
			text = "@" + strconv.FormatInt(targetUIN, 10) + " "
		}
	}
	return wire.Message{"text": wire.Message{"str": text, "pbReserve": reserve}}, nil
}

func buildAt(_ context.Context, element Element, send *SendContext, _ *buildState) ([]wire.Message, error) {
	return single(makeAtElement(element, send))
}

func makeReplyElement(element Element) (wire.Message, error) {
	seq, _ := integerValue(element, "replySeq")
	source := wire.Message{"origSeqs": []uint32{uint32(seq)}}
	if sender, present := integerValue(element, "replySenderUin"); present && sender != 0 {
		source["senderUin"] = uint64(sender)
	}
	if timestamp, present := integerValue(element, "replyTime"); present && timestamp != 0 {
		source["time"] = int32(timestamp)
	}
	if rawPreviews, present := element["replyElements"]; present {
		previews, _ := sliceValues(rawPreviews)
		encoded := make([][]byte, 0, len(previews))
		for _, raw := range previews {
			preview, ok := normalizeObject(raw)
			if !ok || preview["type"] != string(ElementText) {
				continue
			}
			text := stringValue(preview["text"])
			if text == "" {
				continue
			}
			item, err := marshal(proton.ElementElemSchema, wire.Message{"text": wire.Message{"str": text}})
			if err != nil {
				return nil, err
			}
			encoded = append(encoded, item)
		}
		if len(encoded) != 0 {
			source["elemsRaw"] = encoded
		}
	}
	return wire.Message{"srcMsg": source}, nil
}

func makeReplyMention(ctx context.Context, send *SendContext, uin uint64) (*wire.Message, error) {
	if send == nil || send.GroupID == nil || uin == 0 {
		return nil, nil
	}
	if send.Identity == nil {
		return nil, unsupported("group reply/@ compatibility mention (SendContext.Identity)")
	}
	member, memberFound := send.Identity.FindGroupMember(*send.GroupID, uin)
	uid := ""
	if memberFound {
		uid = member.UID
	}
	if uid == "" {
		resolved, err := send.Identity.ResolveUID(ctx, uin, *send.GroupID)
		if err != nil {
			return nil, nil // SnowLuma deliberately omits an unresolvable structural mention.
		}
		uid = resolved
	}
	if uid == "" {
		return nil, nil
	}
	name := strconv.FormatUint(uin, 10)
	if memberFound {
		if value := strings.TrimSpace(member.Card); value != "" {
			name = value
		} else if value := strings.TrimSpace(member.Nickname); value != "" {
			name = value
		}
	}
	reserve, err := mentionReserve(false, 0, uid)
	if err != nil {
		return nil, err
	}
	message := wire.Message{"text": wire.Message{"str": "@" + name + " ", "pbReserve": reserve}}
	return &message, nil
}

func buildReply(ctx context.Context, element Element, send *SendContext, state *buildState) ([]wire.Message, error) {
	reply, err := makeReplyElement(element)
	if err != nil {
		return nil, err
	}
	result := []wire.Message{reply}
	sender, present := integerValue(element, "replySenderUin")
	if state.hasUserAt && send != nil && send.GroupID != nil && present && sender != 0 {
		mention, err := makeReplyMention(ctx, send, uint64(sender))
		if err != nil {
			return nil, err
		}
		if mention != nil {
			result = append(result, *mention)
		}
	}
	return result, nil
}

func buildFace(ctx context.Context, element Element, send *SendContext, _ *buildState) ([]wire.Message, error) {
	faceID, _ := integerValue(element, "faceId")
	large := true
	if value, present := element["large"]; present {
		large = value.(bool)
	}
	var resolved FaceWire
	var err error
	if send != nil && send.ResolveFace != nil {
		resolved, err = send.ResolveFace(ctx, faceID)
		if err != nil {
			return nil, fmt.Errorf("snowelements: resolve face %d: %w", faceID, err)
		}
	} else if send != nil && large {
		return nil, unsupported("authoritative large-face catalog resolution (SendContext.ResolveFace)")
	}
	if !large || send == nil {
		if faceID < 260 {
			resolved = FaceWire{Kind: FaceWireClassic}
		} else {
			resolved = FaceWire{Kind: FaceWireSmall}
		}
	}
	resultID, hasResultID := element["resultId"]
	switch resolved.Kind {
	case FaceWireSuper:
		if resolved.StickerType < 0 {
			return nil, fmt.Errorf("snowelements: face %d has negative sticker type", faceID)
		}
		data, err := marshal(proton.ElementQFaceExtraSchema, wire.Message{
			"packId": resolved.PackID, "stickerId": resolved.StickerID, "qsid": int32(faceID),
			"sourceType": int32(1), "stickerType": int32(resolved.StickerType),
			"resultId": stringValue(resultID), "randomType": int32(1),
		})
		if err != nil {
			return nil, err
		}
		businessType := uint32(resolved.StickerType)
		if resolved.StickerType >= 4 {
			businessType = 1
		}
		return []wire.Message{{"commonElem": wire.Message{
			"serviceType": int32(37), "pbElem": data, "businessType": businessType,
		}}}, nil
	case FaceWireSmall:
		if hasResultID {
			return nil, validationError(
				ValidationInvalidField,
				fmt.Sprintf("face.resultId requires animation metadata for face %d", faceID), ElementFace, "resultId",
			)
		}
		data, err := marshal(proton.ElementQSmallFaceExtraSchema, wire.Message{
			"faceId": uint32(faceID), "preview": "", "preview2": "",
		})
		if err != nil {
			return nil, err
		}
		return []wire.Message{{"commonElem": wire.Message{
			"serviceType": int32(33), "pbElem": data, "businessType": uint32(1),
		}}}, nil
	case FaceWireClassic:
		if hasResultID {
			return nil, validationError(
				ValidationInvalidField,
				fmt.Sprintf("face.resultId requires animation metadata for face %d", faceID), ElementFace, "resultId",
			)
		}
		return []wire.Message{{"face": wire.Message{"index": int32(faceID)}}}, nil
	default:
		return nil, fmt.Errorf("snowelements: face %d resolver returned unknown wire kind %q", faceID, resolved.Kind)
	}
}
