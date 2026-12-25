package media

import (
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

// kotlinx.serialization's generated write$Self methods compare reference-type
// defaults with freshly constructed values. The Acidify protocol classes do not
// implement value equality, so their non-null message fields (including empty
// ones) and ByteArray fields are present even when ProtoBuf.encodeDefaults is
// false. Scalars and empty repeated fields retain normal proto3 omission.
//
// The generic wire package intentionally omits empty non-optional bytes. This
// private schema clone marks only singular bytes as explicitly present, while
// withKotlinDefaults supplies the non-null message and byte-slice values. It
// keeps the request encoder faithful without changing shared wire behavior.
var kotlinNTV2RichMediaReqSchema = cloneKotlinRequestSchema(acidifyschemas.MessageMediaNTV2RichMediaReqSchema)

func marshalRichMediaRequest(message wire.Message) ([]byte, error) {
	withKotlinDefaults(acidifyschemas.MessageMediaNTV2RichMediaReqSchema, message)
	return wire.Marshal(kotlinNTV2RichMediaReqSchema, message)
}

func cloneKotlinRequestSchema(root *wire.Schema) *wire.Schema {
	clones := make(map[*wire.Schema]*wire.Schema)
	var clone func(*wire.Schema) *wire.Schema
	clone = func(original *wire.Schema) *wire.Schema {
		if cached := clones[original]; cached != nil {
			return cached
		}
		fields := make([]wire.Field, 0, len(original.Fields))
		for _, originalField := range original.Fields {
			field := originalField
			if field.Kind == wire.MessageKind {
				source := originalField
				field.Message = nil
				field.Resolve = func() *wire.Schema { return clone(source.MessageSchema()) }
			}
			if field.Kind == wire.Bytes && !field.Repeated && !field.Optional {
				field.Optional = true
			}
			fields = append(fields, field)
		}
		cloned := wire.NewSchema(original.Name, fields...)
		clones[original] = cloned
		return cloned
	}
	return clone(root)
}

func withKotlinDefaults(schema *wire.Schema, message wire.Message) {
	for _, field := range schema.Fields {
		value, present := message[field.Name]
		if !present || value == nil {
			switch {
			case field.Kind == wire.MessageKind && !field.Optional && !field.Repeated:
				value = wire.Message{}
				message[field.Name] = value
				present = true
			case field.Kind == wire.Bytes && !field.Repeated && field.NonNull:
				value = []byte{}
				message[field.Name] = value
				present = true
			}
		}
		if !present || field.Kind != wire.MessageKind {
			continue
		}
		if field.Repeated {
			for _, child := range messageList(message, field.Name) {
				withKotlinDefaults(field.MessageSchema(), child)
			}
			continue
		}
		if child, ok := value.(wire.Message); ok {
			withKotlinDefaults(field.MessageSchema(), child)
		}
	}
}
