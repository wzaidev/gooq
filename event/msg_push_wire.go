package event

import (
	"encoding/binary"
	"fmt"
	"io"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

const groupGeneral0x2DCHeaderSize = 7

type groupGeneral0x2DC struct {
	groupUIN int64
	flag     byte
	length   uint16
	body     wire.Message
}

// decodeGroupGeneral0x2DC decodes QQ's non-protobuf envelope: a big-endian
// four-byte UIN, one byte, a big-endian short, then the length-delimited body
// occupying the rest of the buffer. Acidify reads (but does not enforce) the
// short, so zero and stale length values remain wire-compatible.
func decodeGroupGeneral0x2DC(data []byte) (groupGeneral0x2DC, error) {
	if len(data) < groupGeneral0x2DCHeaderSize {
		return groupGeneral0x2DC{}, fmt.Errorf("event: decode GroupGeneral0x2DC header: %w", io.ErrUnexpectedEOF)
	}
	body, err := wire.Unmarshal(schemas.MessageExtraGroupGeneral0x2DCBodySchema, data[groupGeneral0x2DCHeaderSize:])
	if err != nil {
		return groupGeneral0x2DC{}, fmt.Errorf("event: decode GroupGeneral0x2DC body: %w", err)
	}
	return groupGeneral0x2DC{
		groupUIN: int64(binary.BigEndian.Uint32(data[:4])),
		flag:     data[4],
		length:   binary.BigEndian.Uint16(data[5:7]),
		body:     body,
	}, nil
}

func msgPushChild(message wire.Message, name string) wire.Message {
	if message == nil {
		return wire.Message{}
	}
	switch child := message[name].(type) {
	case wire.Message:
		if child != nil {
			return child
		}
	case map[string]any:
		return wire.Message(child)
	}
	return wire.Message{}
}

func msgPushChildren(message wire.Message, name string) []wire.Message {
	if message == nil {
		return nil
	}
	switch values := message[name].(type) {
	case []wire.Message:
		return values
	case []map[string]any:
		result := make([]wire.Message, len(values))
		for index := range values {
			result[index] = wire.Message(values[index])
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

func msgPushString(message wire.Message, name string) string {
	value, _ := message[name].(string)
	return value
}

func msgPushBytes(message wire.Message, name string) []byte {
	value, _ := message[name].([]byte)
	return value
}

func msgPushOptionalBytes(message wire.Message, name string) ([]byte, bool) {
	value, present := message[name]
	if !present {
		return nil, false
	}
	bytes, _ := value.([]byte)
	return bytes, true
}

func msgPushInt32(message wire.Message, name string) int32 {
	value, present := message[name]
	if !present {
		return 0
	}
	number, _, valid := wire.Numeric(value)
	if !valid {
		return 0
	}
	return int32(number)
}

func msgPushInt64(message wire.Message, name string) int64 {
	value, present := message[name]
	if !present {
		return 0
	}
	number, _, valid := wire.Numeric(value)
	if !valid {
		return 0
	}
	return int64(number)
}

func msgPushOptionalString(message wire.Message, name string) (*string, bool) {
	value, present := message[name]
	if !present {
		return nil, false
	}
	text, _ := value.(string)
	return &text, true
}

func msgPushTemplateParams(message wire.Message) map[string]string {
	params := make(map[string]string)
	for _, entry := range msgPushChildren(message, "templateParams") {
		params[msgPushString(entry, "key")] = msgPushString(entry, "value")
	}
	return params
}

func msgPushPtr[T any](value T) *T { return &value }
