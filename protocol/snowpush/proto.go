package snowpush

import (
	"fmt"
	"math"

	"github.com/wzaidev/gooq/wire"
)

func child(m wire.Message, name string) (wire.Message, bool) {
	if m == nil {
		return nil, false
	}
	v, ok := m[name]
	if !ok || v == nil {
		return nil, false
	}
	c, ok := v.(wire.Message)
	return c, ok
}

func children(m wire.Message, name string) []wire.Message {
	if m == nil {
		return nil
	}
	v, _ := m[name].([]wire.Message)
	return v
}

func bytesField(m wire.Message, name string) []byte {
	if m == nil {
		return nil
	}
	v, _ := m[name].([]byte)
	return v
}

func stringField(m wire.Message, name string) string {
	if m == nil {
		return ""
	}
	v, _ := m[name].(string)
	return v
}

func boolField(m wire.Message, name string) bool {
	if m == nil {
		return false
	}
	v, _ := m[name].(bool)
	return v
}

func uint64Field(m wire.Message, name string) uint64 {
	if m == nil {
		return 0
	}
	v, ok := m[name]
	if !ok {
		return 0
	}
	u, signed, ok := wire.Numeric(v)
	if !ok {
		return 0
	}
	if signed {
		i := int64(u)
		if i < 0 {
			return uint64(i)
		}
	}
	return u
}

func int64Field(m wire.Message, name string) int64 {
	if m != nil {
		// Preserve signed Proton fields (notably negative business result codes)
		// instead of routing them through the unsigned ID conversion.
		switch value := m[name].(type) {
		case int32:
			return int64(value)
		case int64:
			return value
		}
	}
	u := uint64Field(m, name)
	if u > math.MaxInt64 {
		return 0
	}
	return int64(u)
}

func int32Field(m wire.Message, name string) int32 {
	if m == nil {
		return 0
	}
	switch v := m[name].(type) {
	case int32:
		return v
	case uint32:
		return int32(v)
	case int64:
		return int32(v)
	case uint64:
		return int32(v)
	default:
		return int32(uint64Field(m, name))
	}
}

func present(m wire.Message, name string) bool {
	if m == nil {
		return false
	}
	_, ok := m[name]
	return ok
}

func decode(schema *wire.Schema, data []byte, what string) (wire.Message, error) {
	m, err := wire.Unmarshal(schema, data)
	if err != nil {
		return nil, fmt.Errorf("snowpush: decode %s: %w", what, err)
	}
	return m, nil
}

func encode(schema *wire.Schema, m wire.Message, what string) ([]byte, error) {
	data, err := wire.Marshal(schema, m)
	if err != nil {
		return nil, fmt.Errorf("snowpush: encode %s: %w", what, err)
	}
	return data, nil
}
