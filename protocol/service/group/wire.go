package group

import (
	"github.com/wzaidev/gooq/wire"
)

func childMessage(parent wire.Message, name string) wire.Message {
	child, _ := parent[name].(wire.Message)
	return child
}

func childMessages(parent wire.Message, name string) []wire.Message {
	children, _ := parent[name].([]wire.Message)
	return children
}

func int32Value(message wire.Message, name string) int32 {
	value, _ := message[name].(int32)
	return value
}

func int64Value(message wire.Message, name string) int64 {
	value, _ := message[name].(int64)
	return value
}

func stringValue(message wire.Message, name string) string {
	value, _ := message[name].(string)
	return value
}

func cloneBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	return append([]byte{}, value...)
}

func optionalBytes(message wire.Message, name string) []byte {
	value, present := message[name]
	if !present {
		return nil
	}
	bytes, _ := value.([]byte)
	// The wire decoder represents a present, zero-length bytes value with a nil
	// slice. Restore presence because Kotlin distinguishes null from byteArrayOf().
	if bytes == nil {
		return []byte{}
	}
	return cloneBytes(bytes)
}

// encodeDefaultsSchema derives a schema from its generated counterpart while
// marking scalar fields as explicitly present. SetGroupWholeMute alone uses
// Kotlin ProtoBuf(encodeDefaults = true), so unmute's zero value must be emitted.
func encodeDefaultsSchema(source *wire.Schema, nested map[string]*wire.Schema) *wire.Schema {
	fields := append([]wire.Field(nil), source.Fields...)
	for i := range fields {
		if fields[i].Kind != wire.MessageKind && !fields[i].Repeated {
			fields[i].Optional = true
		}
		if replacement, ok := nested[fields[i].Name]; ok {
			fields[i].Message = replacement
			fields[i].Resolve = nil
		}
	}
	return wire.NewSchema(source.Name, fields...)
}
