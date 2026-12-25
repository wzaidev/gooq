package systemservice

import "github.com/wzaidev/gooq/wire"

func childMessage(message wire.Message, name string) wire.Message {
	child, _ := message[name].(wire.Message)
	if child == nil {
		return wire.Message{}
	}
	return child
}

func childMessages(message wire.Message, name string) []wire.Message {
	children, _ := message[name].([]wire.Message)
	if children == nil {
		return []wire.Message{}
	}
	return children
}

func stringValues(message wire.Message, name string) []string {
	values, _ := message[name].([]string)
	if values == nil {
		return []string{}
	}
	return values
}

// explicitDefaultsSchema derives an encoder for the one Kotlin request that
// uses ProtoBuf { encodeDefaults = true }. Field numbers and kinds still come
// directly from the generated Acidify schema; Optional only prevents zero
// scalar values from being omitted.
func explicitDefaultsSchema(source *wire.Schema) *wire.Schema {
	fields := append([]wire.Field(nil), source.Fields...)
	for i := range fields {
		fields[i].Optional = true
	}
	return wire.NewSchema(source.Name+"EncodeDefaults", fields...)
}
