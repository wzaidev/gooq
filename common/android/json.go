package android

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// signedByteArray reproduces kotlinx.serialization's ByteArraySerializer. Go's
// default []byte JSON representation (base64) is deliberately not used.
type signedByteArray []byte

func (b signedByteArray) MarshalJSON() ([]byte, error) {
	if len(b) == 0 {
		return []byte("[]"), nil
	}
	signed := make([]int8, len(b))
	defer func() {
		for i := range signed {
			signed[i] = 0
		}
	}()
	for i, value := range b {
		signed[i] = int8(value)
	}
	return json.Marshal(signed)
}

func (b *signedByteArray) UnmarshalJSON(data []byte) error {
	if isJSONNull(data) {
		return fmt.Errorf("byte array must not be null")
	}
	var signed []int8
	defer func() {
		for i := range signed {
			signed[i] = 0
		}
	}()
	if err := json.Unmarshal(data, &signed); err != nil {
		return fmt.Errorf("decode signed byte array: %w", err)
	}
	decoded := make([]byte, len(signed))
	for i, value := range signed {
		decoded[i] = byte(value)
	}
	*b = signedByteArray(decoded)
	return nil
}

func marshalJSON(value any) ([]byte, error) {
	var output bytes.Buffer
	encoder := json.NewEncoder(&output)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(output.Bytes(), []byte("\n")), nil
}

func decodeJSONObject(data []byte) (map[string]json.RawMessage, error) {
	if isJSONNull(data) {
		return nil, fmt.Errorf("expected JSON object, got null")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, fmt.Errorf("expected JSON object")
	}
	return fields, nil
}

func requiredJSONField[T any](fields map[string]json.RawMessage, name string) (T, error) {
	var zero T
	raw, ok := fields[name]
	if !ok {
		return zero, fmt.Errorf("missing required field %q", name)
	}
	if isJSONNull(raw) {
		return zero, fmt.Errorf("field %q must not be null", name)
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return zero, fmt.Errorf("decode field %q: %w", name, err)
	}
	return value, nil
}

func rejectUnknownFields(fields map[string]json.RawMessage, allowed ...string) error {
	known := make(map[string]struct{}, len(allowed))
	for _, name := range allowed {
		known[name] = struct{}{}
	}
	for name := range fields {
		if _, ok := known[name]; !ok {
			return fmt.Errorf("unknown field %q", name)
		}
	}
	return nil
}

func isJSONNull(data []byte) bool {
	return bytes.Equal(bytes.TrimSpace(data), []byte("null"))
}
