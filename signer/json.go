package signer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// decodeJSONObject performs case-sensitive decoding, rejects duplicate keys,
// and requires one complete JSON object. If required is non-nil, the object's
// key set must be exactly that set. A nil required set permits metadata fields.
func decodeJSONObject(data []byte, required []string) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil {
		return nil, errors.New("expected a JSON object")
	}
	if delimiter, ok := opening.(json.Delim); !ok || delimiter != '{' {
		return nil, errors.New("expected a JSON object")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, errors.New("invalid JSON object key")
		}
		key, ok := token.(string)
		if !ok {
			return nil, errors.New("invalid JSON object key")
		}
		if _, duplicate := fields[key]; duplicate {
			return nil, fmt.Errorf("duplicate JSON field %q", key)
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, errors.New("invalid JSON field value")
		}
		fields[key] = value
	}
	closing, err := decoder.Token()
	if err != nil {
		return nil, errors.New("unterminated JSON object")
	}
	if delimiter, ok := closing.(json.Delim); !ok || delimiter != '}' {
		return nil, errors.New("unterminated JSON object")
	}
	if token, err := decoder.Token(); err != io.EOF {
		if err == nil {
			_ = token
			return nil, errors.New("multiple JSON values")
		}
		return nil, errors.New("invalid data after JSON object")
	}
	if required != nil {
		if len(fields) != len(required) {
			return nil, errors.New("invalid JSON fields")
		}
		for _, key := range required {
			if _, ok := fields[key]; !ok {
				return nil, errors.New("invalid JSON fields")
			}
		}
	}
	return fields, nil
}

func requiredJSONField[T any](fields map[string]json.RawMessage, name string) (T, error) {
	var zero T
	raw, ok := fields[name]
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return zero, fmt.Errorf("missing or null JSON field %q", name)
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return zero, fmt.Errorf("invalid JSON field %q", name)
	}
	return value, nil
}
