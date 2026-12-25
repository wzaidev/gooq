package file

import "github.com/wzaidev/gooq/wire"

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

func boolValue(message wire.Message, name string) bool {
	value, _ := message[name].(bool)
	return value
}

func bytesValue(message wire.Message, name string) []byte {
	value, _ := message[name].([]byte)
	return append([]byte(nil), value...)
}
