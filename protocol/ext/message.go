package ext

import (
	"context"
	"fmt"
	"reflect"

	"github.com/wzaidev/gooq/wire"
)

const maxSafeInteger = uint64(1<<53 - 1)

// Ptr constructs an optional scalar value for request structs. A non-nil pointer
// to zero means an explicitly present protobuf zero, not an omitted field.
func Ptr[T any](value T) *T { return &value }

func Message(message wire.Message, key string) wire.Message {
	if message == nil {
		return nil
	}
	switch value := message[key].(type) {
	case wire.Message:
		return value
	case map[string]any:
		return wire.Message(value)
	case *wire.Message:
		if value != nil {
			return *value
		}
	}
	return nil
}

func Messages(message wire.Message, key string) []wire.Message {
	values := Values(message, key)
	result := make([]wire.Message, 0, len(values))
	for _, value := range values {
		switch item := value.(type) {
		case wire.Message:
			result = append(result, item)
		case map[string]any:
			result = append(result, wire.Message(item))
		case *wire.Message:
			if item != nil {
				result = append(result, *item)
			}
		}
	}
	return result
}

// Values exposes any repeated Proton value without losing its concrete scalar
// type. Decoded repeated messages normally arrive as []wire.Message.
func Values(message wire.Message, key string) []any {
	if message == nil || message[key] == nil {
		return nil
	}
	value := reflect.ValueOf(message[key])
	if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
		return nil
	}
	result := make([]any, value.Len())
	for i := range result {
		result[i] = value.Index(i).Interface()
	}
	return result
}

func Strings(message wire.Message, key string) []string {
	values := Values(message, key)
	result := make([]string, 0, len(values))
	for _, value := range values {
		if text, ok := value.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func Uint64s(message wire.Message, key string) []uint64 {
	values := Values(message, key)
	result := make([]uint64, 0, len(values))
	for _, value := range values {
		if number, _, ok := wire.Numeric(value); ok {
			result = append(result, number)
		}
	}
	return result
}

func String(message wire.Message, key string) string {
	if message == nil {
		return ""
	}
	value, _ := message[key].(string)
	return value
}

func Bytes(message wire.Message, key string) []byte {
	if message == nil {
		return nil
	}
	value, _ := message[key].([]byte)
	return value
}

func Int64(message wire.Message, key string) int64 {
	if message == nil {
		return 0
	}
	number, _, ok := wire.Numeric(message[key])
	if !ok {
		return 0
	}
	return int64(number)
}

func Uint64(message wire.Message, key string) uint64 {
	if message == nil {
		return 0
	}
	number, _, ok := wire.Numeric(message[key])
	if !ok {
		return 0
	}
	return number
}

func Uint32(message wire.Message, key string) uint32 { return uint32(Uint64(message, key)) }

func Bool(message wire.Message, key string) bool {
	if message == nil {
		return false
	}
	value, _ := message[key].(bool)
	return value
}

func Has(message wire.Message, key string) bool {
	if message == nil {
		return false
	}
	_, ok := message[key]
	return ok
}

func IgnoreBody[TCtx OidbSender](_ context.Context, _ TCtx, _ wire.Message) (NoOutput, error) {
	return NoOutput{}, nil
}

// RawBody returns the decoded generated-Proton message unchanged.
func RawBody[TCtx OidbSender](_ context.Context, _ TCtx, body wire.Message) (wire.Message, error) {
	return body, nil
}

// EnsureRetCodeZero is SnowLuma's common sub-response check. Wording takes
// precedence over Msg for the human-facing error.
func EnsureRetCodeZero(operation string, code int64, msg, wording string) error {
	if code == 0 {
		return nil
	}
	text := wording
	if text == "" {
		text = msg
	}
	if text == "" {
		text = "unknown error"
	}
	return fmt.Errorf("%s failed: code=%d msg=%s", operation, code, text)
}
