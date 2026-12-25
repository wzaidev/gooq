// Package msgpush provides pure helpers for SnowLuma's OlPush message
// filtering and native system-message deduplication. It deliberately does not
// construct Acidify events.
package msgpush

import (
	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

// Head is the routing-relevant portion of SnowLuma's ContentHead.
type Head struct {
	MsgType   uint32
	SubType   uint32
	C2CCmd    uint32
	Sequence  uint32
	NTMsgSeq  uint32
	Timestamp uint32
	MsgID     uint32
	AutoReply bool
}

// Context contains the push fields shared by dataline decoding and the pure
// msg-push helpers. Body uses SnowLuma's MessageBody schema, not Acidify's
// CommonMessage schema.
type Context struct {
	Head    Head
	FromUIN uint32
	FromUID string
	SelfUIN uint32
	Body    *Body
}

// Body is the portion of MessageBody inspected by the blank-message filter.
type Body struct {
	RichText   *RichText
	MsgContent []byte
}

// RichText preserves presence of voice and offline-file fields. In particular,
// a present but empty PTT or NotOnlineFile still counts as decodable content.
type RichText struct {
	Elems         []wire.Message
	PTT           wire.Message
	NotOnlineFile *NotOnlineFile
}

// NotOnlineFile contains C2C offline-file metadata used by receipt detection.
// The descriptive fields are retained for clients building decoded bodies.
type NotOnlineFile struct {
	FileType     uint32
	FileUUID     string
	FileMD5      []byte
	FileName     string
	FileSize     uint64
	SubCmd       uint32
	DownloadFlag uint32
	FileHash     string
}

// ContextFromWire adapts a decoded SnowLuma PushMsgBody. The boolean is false
// when contentHead is absent, matching buildContextFromMessage's fail-open
// behavior. The input is not mutated.
func ContextFromWire(message wire.Message, selfUIN uint32) (Context, bool) {
	contentHead, ok := childMessage(message, "contentHead")
	if !ok {
		return Context{}, false
	}

	responseHead, _ := childMessage(message, "responseHead")
	var body *Body
	if rawBody, present := childMessage(message, "body"); present {
		body = BodyFromWire(rawBody)
	}

	return Context{
		Head: Head{
			MsgType:   uint32Field(contentHead, "msgType"),
			SubType:   uint32Field(contentHead, "subType"),
			C2CCmd:    uint32Field(contentHead, "c2cCmd"),
			Sequence:  uint32Field(contentHead, "sequence"),
			NTMsgSeq:  uint32Field(contentHead, "ntMsgSeq"),
			Timestamp: uint32Field(contentHead, "timestamp"),
			MsgID:     uint32Field(contentHead, "msgId"),
			AutoReply: uint32Field(contentHead, "autoReply") != 0,
		},
		FromUIN: uint32Field(responseHead, "fromUin"),
		FromUID: stringField(responseHead, "fromUid"),
		SelfUIN: selfUIN,
		Body:    body,
	}, true
}

// DecodeContext decodes one serialized SnowLuma PushMsg and adapts its message.
// A missing message or contentHead returns (Context{}, false, nil).
func DecodeContext(data []byte, selfUIN uint32) (Context, bool, error) {
	push, err := wire.Unmarshal(schemas.MessagePushMsgSchema, data)
	if err != nil {
		return Context{}, false, err
	}
	message, ok := childMessage(push, "message")
	if !ok {
		return Context{}, false, nil
	}
	ctx, ok := ContextFromWire(message, selfUIN)
	return ctx, ok, nil
}

// BodyFromWire adapts an already decoded SnowLuma MessageBody. Nil remains
// nil; a present empty message remains a non-nil, content-free Body.
func BodyFromWire(message wire.Message) *Body {
	if message == nil {
		return nil
	}

	body := &Body{MsgContent: bytesField(message, "msgContent")}
	richText, ok := childMessage(message, "richText")
	if !ok {
		return body
	}

	rt := &RichText{Elems: childMessages(richText, "elems")}
	if ptt, present := childMessage(richText, "ptt"); present {
		rt.PTT = ptt
	}
	if file, present := childMessage(richText, "notOnlineFile"); present {
		rt.NotOnlineFile = notOnlineFileFromWire(file)
	}
	body.RichText = rt
	return body
}

func notOnlineFileFromWire(message wire.Message) *NotOnlineFile {
	return &NotOnlineFile{
		FileType:     uint32Field(message, "fileType"),
		FileUUID:     stringField(message, "fileUuid"),
		FileMD5:      bytesField(message, "fileMd5"),
		FileName:     stringField(message, "fileName"),
		FileSize:     uint64Field(message, "fileSize"),
		SubCmd:       uint32Field(message, "subcmd"),
		DownloadFlag: uint32Field(message, "downloadFlag"),
		FileHash:     stringField(message, "fileHash"),
	}
}

func childMessage(message wire.Message, name string) (wire.Message, bool) {
	if message == nil {
		return nil, false
	}
	switch child := message[name].(type) {
	case wire.Message:
		if child != nil {
			return child, true
		}
	case map[string]any:
		if child != nil {
			return wire.Message(child), true
		}
	}
	return nil, false
}

func childMessages(message wire.Message, name string) []wire.Message {
	if message == nil {
		return nil
	}
	switch values := message[name].(type) {
	case []wire.Message:
		return values
	case []map[string]any:
		result := make([]wire.Message, len(values))
		for i := range values {
			result[i] = wire.Message(values[i])
		}
		return result
	case []any:
		result := make([]wire.Message, 0, len(values))
		for _, value := range values {
			switch child := value.(type) {
			case wire.Message:
				result = append(result, child)
			case map[string]any:
				result = append(result, wire.Message(child))
			}
		}
		return result
	default:
		return nil
	}
}

func uint32Field(message wire.Message, name string) uint32 {
	return uint32(uint64Field(message, name))
}

func uint64Field(message wire.Message, name string) uint64 {
	if message == nil {
		return 0
	}
	value, present := message[name]
	if !present {
		return 0
	}
	number, _, ok := wire.Numeric(value)
	if !ok {
		return 0
	}
	return number
}

func stringField(message wire.Message, name string) string {
	if message == nil {
		return ""
	}
	value, _ := message[name].(string)
	return value
}

func bytesField(message wire.Message, name string) []byte {
	if message == nil {
		return nil
	}
	value, _ := message[name].([]byte)
	return value
}
