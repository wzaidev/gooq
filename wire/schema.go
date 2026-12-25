// Package wire implements the protobuf dialect used by QQ's NT protocol.
// Schemas are built from source definitions; no generated protobuf runtime is needed.
package wire

import (
	"fmt"
	"reflect"
	"sort"
	"sync"
)

// Kind is the protobuf value kind.
type Kind uint8

const (
	Int32 Kind = iota
	Uint32
	Int64
	Uint64
	Sint32
	Sint64
	Bool
	Bytes
	String
	MessageKind
	Float
	Double
	Fixed32
	Fixed64
	Sfixed32
	Sfixed64
)

// Field describes one source protobuf field. Optional preserves explicit zero
// values on the wire. Packed selects packed encoding for a repeated scalar;
// decoders accept packed and unpacked input regardless of this setting.
type Field struct {
	Name          string
	Number        int
	Kind          Kind
	Message       *Schema
	Resolve       func() *Schema // Lazy message reference, including recursive schemas.
	Repeated      bool
	Optional      bool
	Packed        bool
	Int32FiveByte bool
	NonNull       bool // Kotlin non-null reference defaults are emitted even when empty.
	resolution    *fieldResolution
}

type fieldResolution struct {
	once   sync.Once
	schema *Schema
}

// Schema is an immutable protobuf message definition.
type Schema struct {
	Name   string
	Fields []Field
	byName map[string]*Field
	byNum  map[int]*Field
}

// NewSchema validates and indexes a message definition. The input is copied.
func NewSchema(name string, fields ...Field) *Schema {
	s := &Schema{Name: name, Fields: append([]Field(nil), fields...), byName: map[string]*Field{}, byNum: map[int]*Field{}}
	for i := range s.Fields {
		f := &s.Fields[i]
		if f.Number < 1 || f.Number > 536870911 || (f.Number >= 19000 && f.Number <= 19999) {
			panic(fmt.Sprintf("wire: %s.%s has invalid field number %d", name, f.Name, f.Number))
		}
		if f.Name == "" || s.byName[f.Name] != nil || s.byNum[f.Number] != nil {
			panic(fmt.Sprintf("wire: duplicate or empty field in %s: %s/%d", name, f.Name, f.Number))
		}
		if f.Kind == MessageKind && f.Message == nil && f.Resolve == nil {
			panic(fmt.Sprintf("wire: %s.%s has no message schema", name, f.Name))
		}
		if f.Kind != MessageKind && (f.Message != nil || f.Resolve != nil) {
			panic(fmt.Sprintf("wire: %s.%s has an unexpected message schema", name, f.Name))
		}
		if f.Packed && (!f.Repeated || !isPackable(f.Kind)) {
			panic(fmt.Sprintf("wire: %s.%s cannot be packed", name, f.Name))
		}
		if f.Int32FiveByte && f.Kind != Int32 {
			panic(fmt.Sprintf("wire: %s.%s uses the legacy int32 encoding on a different kind", name, f.Name))
		}
		if f.Kind == MessageKind && f.Resolve != nil {
			f.resolution = &fieldResolution{}
		}
		s.byName[f.Name] = f
		s.byNum[f.Number] = f
	}
	return s
}

// Field returns a field by its Go/source name.
func (s *Schema) Field(name string) (Field, bool) {
	f := s.byName[name]
	if f == nil {
		return Field{}, false
	}
	return *f, true
}

// F constructs a scalar field. Use M for nested messages.
func F(name string, number int, kind Kind) Field {
	return Field{Name: name, Number: number, Kind: kind}
}

// FL constructs an int32 field using Proton's five-byte negative encoding.
func FL(name string, number int) Field {
	return Field{Name: name, Number: number, Kind: Int32, Int32FiveByte: true}
}

// O constructs a scalar field with explicit presence.
func O(name string, number int, kind Kind) Field {
	return Field{Name: name, Number: number, Kind: kind, Optional: true}
}

// OL constructs an optional int32 field using Proton's negative encoding.
func OL(name string, number int) Field {
	return Field{Name: name, Number: number, Kind: Int32, Optional: true, Int32FiveByte: true}
}

// ON constructs a non-null bytes field whose empty default is also encoded.
// Use O for a nullable bytes value that must be omitted when nil.
func ON(name string, number int) Field {
	return Field{Name: name, Number: number, Kind: Bytes, Optional: true, NonNull: true}
}

// R constructs an unpacked repeated scalar field. Proton uses this encoding;
// decoders also accept packed values.
func R(name string, number int, kind Kind) Field {
	return Field{Name: name, Number: number, Kind: kind, Repeated: true}
}

// RP constructs a packed repeated scalar field, corresponding to @ProtoPacked.
func RP(name string, number int, kind Kind) Field {
	return Field{Name: name, Number: number, Kind: kind, Repeated: true, Packed: true}
}

// RL constructs an unpacked repeated int32 field using Proton's negative encoding.
func RL(name string, number int) Field {
	return Field{Name: name, Number: number, Kind: Int32, Repeated: true, Int32FiveByte: true}
}

// M constructs a singular message field.
func M(name string, number int, schema *Schema) Field {
	return Field{Name: name, Number: number, Kind: MessageKind, Message: schema}
}

// MO constructs a message field with explicit presence.
func MO(name string, number int, schema *Schema) Field {
	return Field{Name: name, Number: number, Kind: MessageKind, Message: schema, Optional: true}
}

// ML constructs a lazily resolved message field for recursive definitions.
func ML(name string, number int, resolve func() *Schema) Field {
	return Field{Name: name, Number: number, Kind: MessageKind, Resolve: resolve}
}

// MLO constructs a lazily resolved message field with explicit presence.
func MLO(name string, number int, resolve func() *Schema) Field {
	return Field{Name: name, Number: number, Kind: MessageKind, Resolve: resolve, Optional: true}
}

// MRL constructs a lazily resolved repeated message field.
func MRL(name string, number int, resolve func() *Schema) Field {
	return Field{Name: name, Number: number, Kind: MessageKind, Resolve: resolve, Repeated: true}
}

// MR constructs a repeated message field.
func MR(name string, number int, schema *Schema) Field {
	return Field{Name: name, Number: number, Kind: MessageKind, Message: schema, Repeated: true}
}

// Message is a field-name keyed protobuf value. UnknownFields retains raw
// unknown tags so a decode/encode cycle does not discard newer server fields.
type Message map[string]any

// UnknownField is one raw protobuf value including its tag and encoded payload.
type UnknownField struct {
	Number int
	Wire   int
	Value  any
}

// UnknownKey is reserved for unknown-field metadata on decoded messages.
// It is never emitted as an ordinary field during marshaling.
const UnknownKey = "\x00protobuf_unknown_fields"

// TrackUnknown controls whether unknown fields are retained during decoding.
var TrackUnknown = true

// Unknown returns a copy of unknown fields attached to a decoded message.
func Unknown(m Message) []UnknownField {
	v, _ := m[UnknownKey].([]UnknownField)
	return append([]UnknownField(nil), v...)
}

// ForgetUnknown releases retained unknown fields for m.
func ForgetUnknown(m Message) { delete(m, UnknownKey) }

func attachUnknown(m Message, fields []UnknownField) {
	if TrackUnknown && len(fields) != 0 {
		m[UnknownKey] = fields
	}
}

// MessageSchema resolves a field's nested definition. Resolution state is
// shared by Field copies, so recursive schemas are cached without data races.
func (f *Field) MessageSchema() *Schema {
	if f.Kind != MessageKind {
		return nil
	}
	if f.Message != nil {
		return f.Message
	}
	if f.Resolve == nil {
		return nil
	}
	if f.resolution == nil {
		// Fields constructed outside NewSchema do not have shared cache state.
		return f.Resolve()
	}
	f.resolution.once.Do(func() { f.resolution.schema = f.Resolve() })
	return f.resolution.schema
}

// SortedNumbers returns field numbers in deterministic encoding order.
func (s *Schema) SortedNumbers() []int {
	r := make([]int, 0, len(s.Fields))
	for _, f := range s.Fields {
		r = append(r, f.Number)
	}
	sort.Ints(r)
	return r
}

// Numeric normalizes all Go integer types accepted by service code.
func Numeric(v any) (u uint64, signed bool, ok bool) {
	switch n := v.(type) {
	case int:
		return uint64(n), true, true
	case int8:
		return uint64(n), true, true
	case int16:
		return uint64(n), true, true
	case int32:
		return uint64(n), true, true
	case int64:
		return uint64(n), true, true
	case uint:
		return uint64(n), false, true
	case uint8:
		return uint64(n), false, true
	case uint16:
		return uint64(n), false, true
	case uint32:
		return uint64(n), false, true
	case uint64:
		return n, false, true
	default:
		return 0, false, false
	}
}

// Clone returns a deep copy of protobuf values commonly used by services.
func Clone(v any) any {
	switch x := v.(type) {
	case Message:
		m := make(Message, len(x))
		for k, v := range x {
			m[k] = Clone(v)
		}
		return m
	case []Message:
		r := make([]Message, len(x))
		for i := range x {
			r[i] = Clone(x[i]).(Message)
		}
		return r
	case []any:
		r := make([]any, len(x))
		for i := range x {
			r[i] = Clone(x[i])
		}
		return r
	case []byte:
		if x == nil {
			return []byte(nil)
		}
		// A present empty byte array is distinct from an absent nullable field.
		// Starting from a non-nil empty slice preserves that distinction for ON
		// fields such as SsoSecureInfo.token and .extra.
		return append([]byte{}, x...)
	default:
		rv := reflect.ValueOf(v)
		if rv.IsValid() && rv.Kind() == reflect.Slice {
			r := reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len())
			reflect.Copy(r, rv)
			return r.Interface()
		}
		return v
	}
}
