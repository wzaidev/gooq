package snowluma

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func mustMarshal(t *testing.T, schema *wire.Schema, message wire.Message) []byte {
	t.Helper()
	encoded, err := wire.Marshal(schema, message)
	if err != nil {
		t.Fatalf("marshal %s: %v", schema.Name, err)
	}
	return encoded
}

func mustUnmarshal(t *testing.T, schema *wire.Schema, data []byte) wire.Message {
	t.Helper()
	decoded, err := wire.Unmarshal(schema, data)
	if err != nil {
		t.Fatalf("unmarshal %s: %v", schema.Name, err)
	}
	return decoded
}

func richBody(elems ...wire.Message) wire.Message {
	return wire.Message{"richText": wire.Message{"elems": elems}}
}

func roundTripBody(t *testing.T, body wire.Message) wire.Message {
	t.Helper()
	return mustUnmarshal(t, schemas.MessageMessageBodySchema, mustMarshal(t, schemas.MessageMessageBodySchema, body))
}

func compressedCard(t *testing.T, text string) []byte {
	t.Helper()
	var compressed bytes.Buffer
	writer := zlib.NewWriter(&compressed)
	if _, err := writer.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return append([]byte{1}, compressed.Bytes()...)
}

func plainCard(text string) []byte {
	return append([]byte{0}, []byte(text)...)
}

func lengthDelimited(fieldNumber int, payload []byte) []byte {
	result := binary.AppendUvarint(nil, uint64(fieldNumber<<3|2))
	result = binary.AppendUvarint(result, uint64(len(payload)))
	return append(result, payload...)
}

func requireElement[T Element](t *testing.T, elements []Element, index int) T {
	t.Helper()
	if index < 0 || index >= len(elements) {
		t.Fatalf("element index %d outside %d elements", index, len(elements))
	}
	element, ok := elements[index].(T)
	if !ok {
		t.Fatalf("element %d has type %T", index, elements[index])
	}
	return element
}

func diagnosticWithReason(result Result, reason string) bool {
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Reason == reason {
			return true
		}
	}
	return false
}
