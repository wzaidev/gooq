package dataline

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	SubCmdFTN     uint32 = 1
	SubCmdGeneric uint32 = 4
	GenericText   uint32 = 1
	TextItemType  uint32 = 1
)

// ElementType is the SnowLuma message-element discriminator used by dataline.
type ElementType string

const (
	ElementText ElementType = "text"
	ElementFile ElementType = "file"
)

// Element is the text/file subset produced by dataline. FileSize is nil when
// fileLen was absent; FileID and FileName use an empty string for an omitted
// optional value.
type Element struct {
	Type     ElementType
	Text     string
	FileID   string
	FileName string
	FileSize *uint64
	MD5Hex   string
}

// MsgHeader identifies source and destination applications, instances,
// accounts, and terminal types.
type MsgHeader struct {
	SrcAppID   uint32
	SrcInstID  uint32
	DstAppID   uint32
	DstInstID  uint32
	DstUIN     uint64
	SrcUIN     uint64
	SrcUINType uint32
	DstUINType uint32
	SrcTerType uint32
	DstTerType uint32
}

// FTNNotify is a my-device file notification. Pointer fields preserve the
// optional-field presence used by SnowLuma's file-id fallback and blank-notify
// filtering.
type FTNNotify struct {
	SessionID *uint64
	FileName  string
	FileIndex *string
	FileMD5   []byte
	FileKey   string
	FileLen   *uint64
}

// GenericSubCmd carries generic dataline content. Text is a nested TextMsg in
// Buf when Type is zero (legacy/default) or GenericText.
type GenericSubCmd struct {
	SessionID uint64
	Size      uint32
	Index     uint32
	Type      uint32
	Buf       []byte
}

// TextItem is one nested dataline text item. Type is encoded but intentionally
// not used to discard text while decoding, matching SnowLuma.
type TextItem struct {
	Type uint32
	Text []byte
}

// TextMsg is the nested generic-text payload.
type TextMsg struct {
	Items []TextItem
}

// MsgBody is the decoded DatalineMsgBody. SubCmd is a pointer because explicit
// presence, including an unknown zero subcommand, differs from an absent field
// when deciding whether a push is dataline content.
type MsgBody struct {
	SubCmd  *uint32
	Header  *MsgHeader
	FTN     []FTNNotify
	Generic *GenericSubCmd
}

// TextParams describes an outbound generic text body. SrcTerType defaults to
// SelfTerType. SessionID defaults to the current Unix time in milliseconds;
// supplying it is useful for deterministic tests and controlled replays.
type TextParams struct {
	SelfUIN    uint32
	SrcTerType *uint32
	DstTerType uint32
	Text       string
	SessionID  *uint64
}

// ErrEmptyMessage is returned for no elements or text elements that join to an
// empty string.
var ErrEmptyMessage = errors.New("message is empty")

// UnsupportedElementError reports the first non-text outbound element.
type UnsupportedElementError struct {
	Type ElementType
}

func (e *UnsupportedElementError) Error() string {
	return fmt.Sprintf("this contact only accepts text messages, got %s", e.Type)
}

// TextFromElements validates and joins dataline's text-only outbound form.
func TextFromElements(elements []Element) (string, error) {
	if len(elements) == 0 {
		return "", ErrEmptyMessage
	}
	for _, element := range elements {
		if element.Type != ElementText {
			return "", &UnsupportedElementError{Type: element.Type}
		}
	}
	var text strings.Builder
	for _, element := range elements {
		text.WriteString(element.Text)
	}
	if text.Len() == 0 {
		return "", ErrEmptyMessage
	}
	return text.String(), nil
}

// EncodeText encodes a DatalineMsgBody containing one generic text item.
func EncodeText(params TextParams) ([]byte, error) {
	srcTerType := SelfTerType
	if params.SrcTerType != nil {
		srcTerType = *params.SrcTerType
	}
	sessionID := uint64(time.Now().UnixMilli())
	if params.SessionID != nil {
		sessionID = *params.SessionID
	}

	textBody, err := marshalTextMsg(TextMsg{Items: []TextItem{{Type: TextItemType, Text: []byte(params.Text)}}})
	if err != nil {
		return nil, fmt.Errorf("dataline: encode nested text: %w", err)
	}
	subCmd := SubCmdGeneric
	body := MsgBody{
		SubCmd: &subCmd,
		Header: &MsgHeader{
			SrcAppID:   AppIDForTerType(srcTerType),
			SrcInstID:  1,
			DstAppID:   AppIDForTerType(params.DstTerType),
			DstInstID:  1,
			DstUIN:     uint64(params.SelfUIN),
			SrcUIN:     uint64(params.SelfUIN),
			SrcTerType: srcTerType,
			DstTerType: params.DstTerType,
		},
		Generic: &GenericSubCmd{
			SessionID: sessionID,
			Size:      1,
			Index:     0,
			Type:      GenericText,
			Buf:       textBody,
		},
	}
	encoded, err := marshalMsgBody(body)
	if err != nil {
		return nil, fmt.Errorf("dataline: encode text body: %w", err)
	}
	return encoded, nil
}

// DecodeMsgBody decodes a complete dataline protobuf body.
func DecodeMsgBody(data []byte) (*MsgBody, error) {
	raw, err := wire.Unmarshal(schemas.DatalineDatalineMsgBodySchema, data)
	if err != nil {
		return nil, fmt.Errorf("dataline: decode body: %w", err)
	}
	return msgBodyFromWire(raw), nil
}

// ElementsFromBody decodes generic text and FTN file notifications. Unknown
// generic types and empty notifications produce no element. It never invents a
// file event for an offline-file receipt; that separate C2C decision belongs
// to msgpush.ClassifyMessageSurvival.
func ElementsFromBody(body *MsgBody) ([]Element, error) {
	elements := make([]Element, 0)
	if body == nil {
		return elements, nil
	}

	if (body.SubCmd != nil && *body.SubCmd == SubCmdGeneric) || body.Generic != nil {
		genericType := uint32(0)
		if body.Generic != nil {
			genericType = body.Generic.Type
		}
		if genericType == 0 || genericType == GenericText {
			var buf []byte
			if body.Generic != nil {
				buf = body.Generic.Buf
			}
			text, err := decodeGenericText(buf)
			if err != nil {
				return nil, err
			}
			if len(text) != 0 {
				elements = append(elements, Element{Type: ElementText, Text: text})
			}
		}
	}

	if (body.SubCmd != nil && *body.SubCmd == SubCmdFTN) || len(body.FTN) != 0 {
		for _, notify := range body.FTN {
			fileName := strings.TrimSpace(notify.FileName)
			if fileName == "" && notify.FileIndex == nil && notify.SessionID == nil {
				continue
			}

			fileID := ""
			if notify.FileIndex != nil && *notify.FileIndex != "" {
				fileID = *notify.FileIndex
			} else if notify.SessionID != nil {
				fileID = strconv.FormatUint(*notify.SessionID, 10)
			}
			element := Element{
				Type: ElementFile, FileID: fileID, FileName: fileName,
			}
			if notify.FileLen != nil {
				fileSize := *notify.FileLen
				element.FileSize = &fileSize
			}
			if len(notify.FileMD5) != 0 {
				element.MD5Hex = hex.EncodeToString(notify.FileMD5)
			}
			elements = append(elements, element)
		}
	}
	return elements, nil
}

func decodeGenericText(buf []byte) (string, error) {
	if len(buf) == 0 {
		return "", nil
	}
	textMsg, err := decodeTextMsg(buf)
	if err != nil {
		return "", fmt.Errorf("dataline: decode generic text: %w", err)
	}
	var text strings.Builder
	for _, item := range textMsg.Items {
		if len(item.Text) != 0 {
			text.Write(item.Text)
		}
	}
	return text.String(), nil
}

func marshalTextMsg(message TextMsg) ([]byte, error) {
	items := make([]wire.Message, 0, len(message.Items))
	for _, item := range message.Items {
		items = append(items, wire.Message{"type": item.Type, "text": item.Text})
	}
	return wire.Marshal(schemas.DatalineDatalineTextMsgSchema, wire.Message{"items": items})
}

func decodeTextMsg(data []byte) (TextMsg, error) {
	raw, err := wire.Unmarshal(schemas.DatalineDatalineTextMsgSchema, data)
	if err != nil {
		return TextMsg{}, err
	}
	result := TextMsg{Items: make([]TextItem, 0)}
	for _, item := range childMessages(raw, "items") {
		result.Items = append(result.Items, TextItem{
			Type: uint32Field(item, "type"), Text: bytesField(item, "text"),
		})
	}
	return result, nil
}

func marshalMsgBody(body MsgBody) ([]byte, error) {
	raw := wire.Message{}
	if body.SubCmd != nil {
		raw["subCmd"] = *body.SubCmd
	}
	if body.Header != nil {
		header := body.Header
		raw["header"] = wire.Message{
			"srcAppId": header.SrcAppID, "srcInstId": header.SrcInstID,
			"dstAppId": header.DstAppID, "dstInstId": header.DstInstID,
			"dstUin": header.DstUIN, "srcUin": header.SrcUIN,
			"srcUinType": header.SrcUINType, "dstUinType": header.DstUINType,
			"srcTerType": header.SrcTerType, "dstTerType": header.DstTerType,
		}
	}
	if body.FTN != nil {
		notifications := make([]wire.Message, 0, len(body.FTN))
		for _, notify := range body.FTN {
			rawNotify := wire.Message{
				"fileName": notify.FileName, "fileMd5": notify.FileMD5, "fileKey": notify.FileKey,
			}
			if notify.SessionID != nil {
				rawNotify["sessionId"] = *notify.SessionID
			}
			if notify.FileIndex != nil {
				rawNotify["fileIndex"] = *notify.FileIndex
			}
			if notify.FileLen != nil {
				rawNotify["fileLen"] = *notify.FileLen
			}
			notifications = append(notifications, rawNotify)
		}
		raw["ftn"] = notifications
	}
	if body.Generic != nil {
		generic := body.Generic
		raw["generic"] = wire.Message{
			"sessionId": generic.SessionID, "size": generic.Size, "index": generic.Index,
			"type": generic.Type, "buf": generic.Buf,
		}
	}
	return wire.Marshal(schemas.DatalineDatalineMsgBodySchema, raw)
}

func msgBodyFromWire(raw wire.Message) *MsgBody {
	body := &MsgBody{FTN: make([]FTNNotify, 0)}
	if subCmd, ok := numericField(raw, "subCmd"); ok {
		value := uint32(subCmd)
		body.SubCmd = &value
	}
	if header, ok := childMessage(raw, "header"); ok {
		body.Header = &MsgHeader{
			SrcAppID: uint32Field(header, "srcAppId"), SrcInstID: uint32Field(header, "srcInstId"),
			DstAppID: uint32Field(header, "dstAppId"), DstInstID: uint32Field(header, "dstInstId"),
			DstUIN: uint64Field(header, "dstUin"), SrcUIN: uint64Field(header, "srcUin"),
			SrcUINType: uint32Field(header, "srcUinType"), DstUINType: uint32Field(header, "dstUinType"),
			SrcTerType: uint32Field(header, "srcTerType"), DstTerType: uint32Field(header, "dstTerType"),
		}
	}
	for _, notify := range childMessages(raw, "ftn") {
		item := FTNNotify{
			FileName: stringField(notify, "fileName"), FileMD5: bytesField(notify, "fileMd5"),
			FileKey: stringField(notify, "fileKey"),
		}
		if sessionID, ok := numericField(notify, "sessionId"); ok {
			item.SessionID = &sessionID
		}
		if fileIndex, ok := notify["fileIndex"]; ok {
			if text, ok := fileIndex.(string); ok {
				item.FileIndex = &text
			}
		}
		if fileLen, ok := numericField(notify, "fileLen"); ok {
			item.FileLen = &fileLen
		}
		body.FTN = append(body.FTN, item)
	}
	if generic, ok := childMessage(raw, "generic"); ok {
		body.Generic = &GenericSubCmd{
			SessionID: uint64Field(generic, "sessionId"), Size: uint32Field(generic, "size"),
			Index: uint32Field(generic, "index"), Type: uint32Field(generic, "type"),
			Buf: bytesField(generic, "buf"),
		}
	}
	return body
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

func numericField(message wire.Message, name string) (uint64, bool) {
	if message == nil {
		return 0, false
	}
	value, present := message[name]
	if !present {
		return 0, false
	}
	number, _, ok := wire.Numeric(value)
	return number, ok
}

func uint32Field(message wire.Message, name string) uint32 {
	value, _ := numericField(message, name)
	return uint32(value)
}

func uint64Field(message wire.Message, name string) uint64 {
	value, _ := numericField(message, name)
	return value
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
