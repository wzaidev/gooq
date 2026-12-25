package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// JSONObject is a JSON object. json.Number is retained while decoding so
// opaque QQ identifiers larger than IEEE-754's exact integer range are not
// silently rounded.
type JSONObject map[string]any

func decodeJSON(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err == nil {
		return nil, errors.New("multiple JSON values")
	} else if !errors.Is(err, io.EOF) {
		return nil, err
	}
	return value, nil
}

func object(value any) (JSONObject, bool) {
	switch record := value.(type) {
	case JSONObject:
		return record, true
	case map[string]any:
		return JSONObject(record), true
	default:
		return nil, false
	}
}

func childObject(parent JSONObject, key string) (JSONObject, bool) {
	value, ok := parent[key]
	if !ok {
		return nil, false
	}
	return object(value)
}

func array(value any) ([]any, bool) {
	values, ok := value.([]any)
	return values, ok
}

func stringValue(value any) (string, bool) {
	valueString, ok := value.(string)
	return valueString, ok
}

func stringOrNumber(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case json.Number:
		return v.String(), true
	default:
		return "", false
	}
}

func numberString(value any) (string, bool) {
	switch v := value.(type) {
	case json.Number:
		return v.String(), true
	case string:
		return v, true
	default:
		return "", false
	}
}

func int64Value(value any) (int64, bool) {
	text, ok := numberString(value)
	if !ok || text == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(text, 10, 64)
	return n, err == nil
}

func uint64Value(value any) (uint64, bool) {
	text, ok := numberString(value)
	if !ok || text == "" {
		return 0, false
	}
	n, err := strconv.ParseUint(text, 10, 64)
	return n, err == nil
}

func safeInteger(value any) (int64, bool) {
	n, ok := int64Value(value)
	return n, ok && n >= -9007199254740991 && n <= 9007199254740991
}

func nonNegativeSafeInteger(value any) (int64, bool) {
	n, ok := safeInteger(value)
	return n, ok && n >= 0
}

func boolValue(value any) (bool, bool) {
	v, ok := value.(bool)
	return v, ok
}

func hasMoreValue(value any) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	case json.Number:
		if v.String() == "1" {
			return true, true
		}
		if v.String() == "0" {
			return false, true
		}
	case string:
		if v == "1" {
			return true, true
		}
		if v == "0" {
			return false, true
		}
	}
	return false, false
}

func optionalInt(parent JSONObject, key string, fallback int64) (int64, error) {
	value, exists := parent[key]
	if !exists || value == nil || value == "" {
		return fallback, nil
	}
	n, ok := int64Value(value)
	if !ok {
		return 0, fmt.Errorf("%s must be an integer", key)
	}
	return n, nil
}

func optionalString(parent JSONObject, key string) (string, error) {
	value, exists := parent[key]
	if !exists || value == nil {
		return "", nil
	}
	text, ok := stringValue(value)
	if !ok {
		return "", fmt.Errorf("%s must be a string", key)
	}
	return text, nil
}

func requiredString(parent JSONObject, key string) (string, error) {
	value, exists := parent[key]
	if !exists {
		return "", fmt.Errorf("missing %s", key)
	}
	text, ok := stringValue(value)
	if !ok {
		return "", fmt.Errorf("%s must be a string", key)
	}
	return text, nil
}

func requiredInt(parent JSONObject, key string, min int64) (int64, error) {
	value, exists := parent[key]
	if !exists {
		return 0, fmt.Errorf("missing %s", key)
	}
	n, ok := nonNegativeSafeInteger(value)
	if !ok || n < min {
		return 0, fmt.Errorf("%s must be an integer >= %d", key, min)
	}
	return n, nil
}

func responseMessage(response JSONObject) string {
	for _, key := range []string{"message", "retmsg", "em", "msg"} {
		if text, _ := response[key].(string); text != "" {
			return text
		}
	}
	return ""
}

func qzoneCodeError(operation string, response JSONObject) error {
	code, codeExists := response["code"]
	subcode, subcodeExists := response["subcode"]
	if codeExists {
		n, ok := int64Value(code)
		if !ok {
			return fmt.Errorf("%s failed: invalid code", operation)
		}
		if n != 0 {
			return fmt.Errorf("%s failed: code=%d %s", operation, n, responseMessage(response))
		}
	}
	if subcodeExists {
		n, ok := int64Value(subcode)
		if !ok {
			return fmt.Errorf("%s failed: invalid subcode", operation)
		}
		if n != 0 {
			return fmt.Errorf("%s failed: subcode=%d %s", operation, n, responseMessage(response))
		}
	}
	return nil
}

func requiredZeroCode(operation string, response JSONObject) error {
	value, exists := response["code"]
	if !exists {
		return fmt.Errorf("%s failed: missing code", operation)
	}
	code, ok := int64Value(value)
	if !ok {
		return fmt.Errorf("%s failed: invalid code", operation)
	}
	if code != 0 {
		return fmt.Errorf("%s failed: code=%d %s", operation, code, responseMessage(response))
	}
	if subcode, exists := response["subcode"]; exists {
		n, ok := int64Value(subcode)
		if !ok {
			return fmt.Errorf("%s failed: invalid subcode", operation)
		}
		if n != 0 {
			return fmt.Errorf("%s failed: subcode=%d %s", operation, n, responseMessage(response))
		}
	}
	return nil
}

func trimError(message string) string { return strings.TrimSpace(message) }

func finitePositive(value float64) bool {
	return value > 0 && !math.IsInf(value, 0) && !math.IsNaN(value)
}
