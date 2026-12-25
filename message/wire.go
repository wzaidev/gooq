package message

import (
	"fmt"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

// MarshalElement encodes one protobuf Elem using the generated Acidify schema.
func MarshalElement(elem wire.Message) ([]byte, error) {
	encoded, err := wire.Marshal(schemas.MessageElemSchema, elem)
	if err != nil {
		return nil, fmt.Errorf("message: encode Elem: %w", err)
	}
	return encoded, nil
}

// UnmarshalElement decodes one protobuf Elem using the generated Acidify schema.
func UnmarshalElement(data []byte) (wire.Message, error) {
	elem, err := wire.Unmarshal(schemas.MessageElemSchema, data)
	if err != nil {
		return nil, fmt.Errorf("message: decode Elem: %w", err)
	}
	return elem, nil
}

// MarshalElements encodes elems as a RichText protobuf body.
func MarshalElements(elems []wire.Message) ([]byte, error) {
	encoded, err := wire.Marshal(schemas.MessageRichTextSchema, wire.Message{"elems": elems})
	if err != nil {
		return nil, fmt.Errorf("message: encode RichText: %w", err)
	}
	return encoded, nil
}

// UnmarshalElements decodes a RichText protobuf body and returns its elements.
func UnmarshalElements(data []byte) ([]wire.Message, error) {
	richText, err := wire.Unmarshal(schemas.MessageRichTextSchema, data)
	if err != nil {
		return nil, fmt.Errorf("message: decode RichText: %w", err)
	}
	return childMessages(richText, "elems"), nil
}

// MarshalCommonMessage encodes a complete CommonMessage.
func MarshalCommonMessage(message wire.Message) ([]byte, error) {
	encoded, err := wire.Marshal(schemas.MessageCommonMessageSchema, message)
	if err != nil {
		return nil, fmt.Errorf("message: encode CommonMessage: %w", err)
	}
	return encoded, nil
}

// UnmarshalCommonMessage decodes a complete CommonMessage.
func UnmarshalCommonMessage(data []byte) (wire.Message, error) {
	message, err := wire.Unmarshal(schemas.MessageCommonMessageSchema, data)
	if err != nil {
		return nil, fmt.Errorf("message: decode CommonMessage: %w", err)
	}
	return message, nil
}

func childMessage(message wire.Message, name string) wire.Message {
	if message == nil {
		return wire.Message{}
	}
	child, _ := message[name].(wire.Message)
	if child == nil {
		if generic, ok := message[name].(map[string]any); ok {
			return wire.Message(generic)
		}
		return wire.Message{}
	}
	return child
}

func childMessages(message wire.Message, name string) []wire.Message {
	if message == nil {
		return []wire.Message{}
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
		return []wire.Message{}
	}
}

func stringField(message wire.Message, name string) string {
	value, _ := message[name].(string)
	return value
}

func bytesField(message wire.Message, name string) []byte {
	value, _ := message[name].([]byte)
	return value
}

func int32Field(message wire.Message, name string) int32 {
	value, ok := message[name]
	if !ok {
		return 0
	}
	number, _, valid := wire.Numeric(value)
	if !valid {
		return 0
	}
	return int32(number)
}

func int64Field(message wire.Message, name string) int64 {
	value, ok := message[name]
	if !ok {
		return 0
	}
	number, _, valid := wire.Numeric(value)
	if !valid {
		return 0
	}
	return int64(number)
}

func int64Values(message wire.Message, name string) []int64 {
	value, ok := message[name]
	if !ok {
		return []int64{}
	}
	switch values := value.(type) {
	case []int64:
		return values
	case []int32:
		result := make([]int64, len(values))
		for i := range values {
			result[i] = int64(values[i])
		}
		return result
	case []any:
		result := make([]int64, 0, len(values))
		for _, value := range values {
			if number, _, valid := wire.Numeric(value); valid {
				result = append(result, int64(number))
			}
		}
		return result
	default:
		return []int64{}
	}
}
