package message

import (
	"fmt"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

const (
	pushMsgGroupMessage        int32 = 82
	pushMsgTempMessage         int32 = 141
	pushMsgFriendMessage       int32 = 166
	pushMsgFriendRecordMessage int32 = 208
	pushMsgFriendFileMessage   int32 = 529
)

// ParseMessageBytes decodes and converts a CommonMessage. A nil message and nil
// error mean an unsupported push type or a message with no supported segments.
func ParseMessageBytes(data []byte, options ParseOptions) (*BotIncomingMessage, error) {
	raw, err := UnmarshalCommonMessage(data)
	if err != nil {
		return nil, err
	}
	return ParseMessage(raw, options)
}

// ParseMessage converts Acidify's CommonMessage to its public model. Unknown
// push types and empty supported messages are deliberately ignored with
// (nil, nil), matching parseMessage's nullable result.
func ParseMessage(raw wire.Message, options ParseOptions) (*BotIncomingMessage, error) {
	contentHead := childMessage(raw, "contentHead")
	pushType := int32Field(contentHead, "type")
	draft := buildDraftMessage(raw, pushType, options.SelfUIN)
	if draft == nil {
		return nil, nil
	}
	elems := childMessages(childMessage(childMessage(raw, "messageBody"), "richText"), "elems")
	if pushType == pushMsgFriendFileMessage {
		msgContent := bytesField(childMessage(raw, "messageBody"), "msgContent")
		privateFile, err := wire.Unmarshal(schemas.MessageExtraPrivateFileExtraSchema, msgContent)
		if err != nil {
			return nil, fmt.Errorf("message: decode PrivateFileExtra: %w", err)
		}
		file := childMessage(privateFile, "notOnlineFile")
		hash := stringField(file, "fileIdCrcMedia")
		draft.Segments = []IncomingSegment{&IncomingFile{
			FileID: stringField(file, "fileUuid"), FileName: stringField(file, "fileName"),
			FileSize: int64Field(file, "fileSize"), FileHash: &hash,
		}}
		draft.Reactions = []Reaction{}
	} else {
		segments, err := ParseElements(elems, draft.Scene, options)
		if err != nil {
			return nil, err
		}
		extraInfo, err := extractExtraInfo(elems)
		if err != nil {
			return nil, err
		}
		draft.Segments = segments
		draft.ExtraInfo = extraInfo
		draft.Reactions = extractReactions(elems)
	}
	if len(draft.Segments) == 0 {
		return nil, nil
	}
	draft.raw = raw
	return draft, nil
}

func buildDraftMessage(raw wire.Message, pushType int32, selfUIN int64) *BotIncomingMessage {
	routing := childMessage(raw, "routingHead")
	content := childMessage(raw, "contentHead")
	switch pushType {
	case pushMsgFriendMessage, pushMsgFriendRecordMessage, pushMsgFriendFileMessage:
		isSelfSend := int64Field(routing, "fromUin") == selfUIN
		peerUIN := int64Field(routing, "fromUin")
		peerUID := stringField(routing, "fromUid")
		if isSelfSend {
			peerUIN = int64Field(routing, "toUin")
			peerUID = stringField(routing, "toUid")
		}
		return &BotIncomingMessage{
			Scene: MessageSceneFriend, PeerUIN: peerUIN, PeerUID: peerUID,
			Sequence: int64Field(content, "clientSequence"), Timestamp: int64Field(content, "time"),
			SenderUIN: int64Field(routing, "fromUin"), SenderUID: stringField(routing, "fromUid"),
			ClientSequence: int64Field(content, "sequence"), Random: int32Field(content, "random"),
			MessageUID: int64Field(content, "msgUid"), Segments: []IncomingSegment{}, Reactions: []Reaction{},
		}
	case pushMsgGroupMessage:
		return &BotIncomingMessage{
			Scene: MessageSceneGroup, PeerUIN: int64Field(childMessage(routing, "group"), "groupCode"),
			PeerUID: stringField(routing, "toUid"), Sequence: int64Field(content, "sequence"),
			Timestamp: int64Field(content, "time"), SenderUIN: int64Field(routing, "fromUin"),
			SenderUID: stringField(routing, "fromUid"), ClientSequence: int64Field(content, "clientSequence"),
			Random: int32Field(content, "random"), MessageUID: int64Field(content, "msgUid"),
			Segments: []IncomingSegment{}, Reactions: []Reaction{},
		}
	default:
		return nil
	}
}

func extractExtraInfo(elems []wire.Message) (*ExtraInfo, error) {
	var extra wire.Message
	for _, elem := range elems {
		if _, ok := elem["extraInfo"]; ok {
			extra = childMessage(elem, "extraInfo")
			break
		}
	}
	if extra == nil {
		return nil, nil
	}
	flags := int32Field(extra, "flags")
	role := GroupMemberRoleMember
	if flags&0b01000 != 0 {
		role = GroupMemberRoleOwner
	} else if flags&0b10000 != 0 {
		role = GroupMemberRoleAdmin
	}
	level := int32(0)
	for _, elem := range elems {
		if _, ok := elem["generalFlags"]; !ok {
			continue
		}
		reserve := childMessage(childMessage(elem, "generalFlags"), "pbReserve")
		level = int32Field(childMessage(reserve, "levelInfo"), "level")
		break
	}
	return &ExtraInfo{
		Nick: stringField(extra, "nick"), GroupCard: stringField(extra, "groupCard"), Role: role,
		SpecialTitle: stringField(extra, "senderTitle"), Level: level,
	}, nil
}

func extractReactions(elems []wire.Message) []Reaction {
	reactions := make([]Reaction, 0)
	for _, elem := range elems {
		common := childMessage(elem, "commonElem")
		if int32Field(common, "serviceType") != 38 || len(bytesField(common, "pbElem")) == 0 {
			continue
		}
		extra, err := wire.Unmarshal(schemas.MessageExtraGroupReactionExtraSchema, bytesField(common, "pbElem"))
		if err != nil {
			// Acidify deliberately ignores malformed reaction metadata while still
			// delivering the actual message.
			continue
		}
		for _, info := range childMessages(childMessage(extra, "body"), "faceInfos") {
			faceID := stringField(info, "faceId")
			count := int32Field(info, "count")
			if faceID == "" || count <= 0 {
				continue
			}
			reactions = append(reactions, Reaction{
				FaceID: faceID, Type: int32Field(info, "type"), Count: count, IsAdded: int32Field(info, "isAdded") != 0,
			})
		}
	}
	return reactions
}

// ParseForwardedMessage converts one message inside PbMultiMsgTransmit. Forward
// options must describe the containing package so nested cards can compose a
// stateless outer:fileName resource ID.
func ParseForwardedMessage(raw wire.Message, options ParseOptions) (*BotForwardedMessage, error) {
	routing := childMessage(raw, "routingHead")
	content := childMessage(raw, "contentHead")
	senderName := stringField(childMessage(routing, "commonC2C"), "name")
	if senderName == "" {
		senderName = stringField(childMessage(routing, "group"), "groupCard")
	}
	if senderName == "" {
		senderName = "QQ用户"
	}
	elems := childMessages(childMessage(childMessage(raw, "messageBody"), "richText"), "elems")
	segments, err := ParseElements(elems, MessageSceneFriend, options)
	if err != nil {
		return nil, err
	}
	if len(segments) == 0 {
		return nil, nil
	}
	return &BotForwardedMessage{
		Sequence: int64Field(content, "sequence"), SenderName: senderName,
		AvatarURL: stringField(childMessage(content, "forwardExt"), "avatar"),
		Timestamp: int64Field(content, "time"), Segments: segments,
	}, nil
}

// ParseForwardedMessageBytes is the wire counterpart of ParseForwardedMessage.
func ParseForwardedMessageBytes(data []byte, options ParseOptions) (*BotForwardedMessage, error) {
	raw, err := UnmarshalCommonMessage(data)
	if err != nil {
		return nil, err
	}
	return ParseForwardedMessage(raw, options)
}
