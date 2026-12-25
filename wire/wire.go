package wire

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"
)

var (
	ErrTruncated = errors.New("wire: truncated protobuf input")
	ErrOverflow  = errors.New("wire: protobuf varint overflow")
	ErrType      = errors.New("wire: incompatible protobuf value")
)

// Marshal encodes m according to schema. Nil/missing fields are omitted;
// explicit optional fields retain zero values.
func Marshal(schema *Schema, m Message) ([]byte, error) {
	if schema == nil {
		return nil, errors.New("wire: nil schema")
	}
	out := make([]byte, 0, 128)
	fields := append([]Field(nil), schema.Fields...)
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].Number < fields[j].Number })
	for _, f := range fields {
		v, ok := m[f.Name]
		if !ok || isNil(v) {
			continue
		}
		var err error
		if f.Repeated {
			out, err = appendRepeated(out, f, v)
		} else {
			out, err = appendSingular(out, f, v)
		}
		if err != nil {
			return nil, fmt.Errorf("wire: %s.%s: %w", schema.Name, f.Name, err)
		}
	}
	if unknown := Unknown(m); len(unknown) != 0 {
		var err error
		out, err = appendUnknown(out, unknown)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// MustMarshal is Marshal with panic on a schema/value mismatch. It is intended
// for statically known protocol requests and tests, not untrusted values.
func MustMarshal(schema *Schema, m Message) []byte {
	b, err := Marshal(schema, m)
	if err != nil {
		panic(err)
	}
	return b
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	}
	return false
}

func appendSingular(out []byte, f Field, v any) ([]byte, error) {
	if f.Kind == MessageKind {
		child, ok := asMessage(v)
		if !ok {
			return out, ErrType
		}
		// A present message is encoded even when its body is empty. Proton and
		// Kotlin both distinguish that from an absent/nil message value.
		b, err := Marshal(f.MessageSchema(), child)
		if err != nil {
			return out, err
		}
		return appendBytesField(out, f.Number, b), nil
	}
	b, include, err := encodeScalar(f, v)
	if err != nil {
		return out, err
	}
	if !f.Optional && !include {
		return out, nil
	}
	return appendRawScalar(out, f.Number, f.Kind, b), nil
}

func asMessage(v any) (Message, bool) {
	switch m := v.(type) {
	case Message:
		return m, true
	case *Message:
		if m != nil {
			return *m, true
		}
	case map[string]any:
		return Message(m), true
	}
	return nil, false
}

func encodeScalar(f Field, v any) ([]byte, bool, error) {
	kind := f.Kind
	switch kind {
	case Int32, Int64, Uint32, Uint64, Sint32, Sint64:
		n, signed, ok := Numeric(v)
		if !ok {
			return nil, false, ErrType
		}
		switch kind {
		case Int32:
			if f.Int32FiveByte {
				n = uint64(uint32(int32(n)))
			} else {
				n = uint64(int64(int32(n)))
			}
			signed = true
		case Int64:
			signed = true
		case Sint32:
			x := int32(n)
			n = uint64(uint32(x<<1) ^ uint32(x>>31))
			signed = true
		case Sint64:
			x := int64(n)
			n = uint64(x<<1) ^ uint64(x>>63)
			signed = true
		}
		_ = signed
		return binary.AppendUvarint(nil, n), n != 0, nil
	case Bool:
		b, ok := v.(bool)
		if !ok {
			return nil, false, ErrType
		}
		if b {
			return []byte{1}, true, nil
		}
		return []byte{0}, false, nil
	case String:
		s, ok := v.(string)
		if !ok {
			return nil, false, ErrType
		}
		return []byte(s), s != "", nil
	case Bytes:
		b, ok := v.([]byte)
		if !ok {
			return nil, false, ErrType
		}
		return b, len(b) != 0, nil
	case Float:
		var x float32
		switch n := v.(type) {
		case float32:
			x = n
		case float64:
			x = float32(n)
		default:
			return nil, false, ErrType
		}
		return binary.LittleEndian.AppendUint32(nil, math.Float32bits(x)), x != 0, nil
	case Double:
		x, ok := v.(float64)
		if !ok {
			return nil, false, ErrType
		}
		return binary.LittleEndian.AppendUint64(nil, math.Float64bits(x)), x != 0, nil
	case Fixed32, Sfixed32:
		n, _, ok := Numeric(v)
		if !ok {
			return nil, false, ErrType
		}
		return binary.LittleEndian.AppendUint32(nil, uint32(n)), uint32(n) != 0, nil
	case Fixed64, Sfixed64:
		n, _, ok := Numeric(v)
		if !ok {
			return nil, false, ErrType
		}
		return binary.LittleEndian.AppendUint64(nil, n), n != 0, nil
	default:
		return nil, false, ErrType
	}
}

func isZeroScalar(kind Kind, b []byte) bool {
	if kind == String || kind == Bytes {
		return len(b) == 0
	}
	for _, x := range b {
		if x != 0 {
			return false
		}
	}
	return true
}

func appendRawScalar(out []byte, number int, kind Kind, b []byte) []byte {
	wireType := 0
	if kind == String || kind == Bytes {
		wireType = 2
	} else if kind == Float || kind == Fixed32 || kind == Sfixed32 {
		wireType = 5
	} else if kind == Double || kind == Fixed64 || kind == Sfixed64 {
		wireType = 1
	}
	out = binary.AppendUvarint(out, uint64(number<<3|wireType))
	if wireType == 2 {
		out = binary.AppendUvarint(out, uint64(len(b)))
	}
	return append(out, b...)
}

func appendRepeated(out []byte, f Field, v any) ([]byte, error) {
	if f.Kind == MessageKind {
		items, err := messageSlice(v)
		if err != nil {
			return out, err
		}
		for _, child := range items {
			b, err := Marshal(f.MessageSchema(), child)
			if err != nil {
				return out, err
			}
			out = appendBytesField(out, f.Number, b)
		}
		return out, nil
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return out, ErrType
	}
	if f.Packed {
		packed := []byte{}
		for i := 0; i < rv.Len(); i++ {
			b, _, err := encodeScalar(f, rv.Index(i).Interface())
			if err != nil {
				return out, err
			}
			packed = append(packed, b...)
		}
		if len(packed) != 0 {
			out = appendBytesField(out, f.Number, packed)
		}
		return out, nil
	}
	// Proton and Kotlin without @ProtoPacked write one tag per value. Zeros and
	// empty strings/bytes in a repeated field are actual values and are retained.
	for i := 0; i < rv.Len(); i++ {
		b, _, err := encodeScalar(f, rv.Index(i).Interface())
		if err != nil {
			return out, err
		}
		out = appendRawScalar(out, f.Number, f.Kind, b)
	}
	return out, nil
}

func messageSlice(v any) ([]Message, error) {
	switch s := v.(type) {
	case []Message:
		return s, nil
	case []*Message:
		r := make([]Message, 0, len(s))
		for _, m := range s {
			if m == nil {
				return nil, ErrType
			}
			r = append(r, *m)
		}
		return r, nil
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, ErrType
	}
	r := make([]Message, 0, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		m, ok := asMessage(rv.Index(i).Interface())
		if !ok {
			return nil, ErrType
		}
		r = append(r, m)
	}
	return r, nil
}

func appendBytesField(out []byte, number int, b []byte) []byte {
	out = binary.AppendUvarint(out, uint64(number<<3|2))
	out = binary.AppendUvarint(out, uint64(len(b)))
	return append(out, b...)
}

func appendUnknown(out []byte, fields []UnknownField) ([]byte, error) {
	for _, f := range fields {
		if f.Number < 1 {
			return out, errors.New("wire: invalid unknown field")
		}
		out = binary.AppendUvarint(out, uint64(f.Number<<3|f.Wire))
		switch f.Wire {
		case 0:
			n, ok := f.Value.(uint64)
			if !ok {
				return out, ErrType
			}
			out = binary.AppendUvarint(out, n)
		case 1:
			b, ok := f.Value.([]byte)
			if !ok || len(b) != 8 {
				return out, ErrType
			}
			out = append(out, b...)
		case 2:
			b, ok := f.Value.([]byte)
			if !ok {
				return out, ErrType
			}
			out = binary.AppendUvarint(out, uint64(len(b)))
			out = append(out, b...)
		case 5:
			b, ok := f.Value.([]byte)
			if !ok || len(b) != 4 {
				return out, ErrType
			}
			out = append(out, b...)
		default:
			return out, fmt.Errorf("wire: cannot re-encode unknown wire type %d", f.Wire)
		}
	}
	return out, nil
}

// Unmarshal decodes one complete protobuf buffer. Wire-type mismatches are
// ignored just like standard proto3 parsers; unknown tags can be round-tripped.
func Unmarshal(schema *Schema, data []byte) (Message, error) {
	if schema == nil {
		return nil, errors.New("wire: nil schema")
	}
	m := Message{}
	unknown := []UnknownField{}
	for len(data) != 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			return nil, varintError(n)
		}
		data = data[n:]
		number, wt := int(tag>>3), int(tag&7)
		if number == 0 {
			return nil, errors.New("wire: zero field number")
		}
		var raw []byte
		var num uint64
		var err error
		switch wt {
		case 0:
			num, n = binary.Uvarint(data)
			if n <= 0 {
				return nil, varintError(n)
			}
			data = data[n:]
		case 1:
			if len(data) < 8 {
				return nil, ErrTruncated
			}
			raw = append([]byte(nil), data[:8]...)
			data = data[8:]
		case 2:
			var l uint64
			l, n = binary.Uvarint(data)
			if n <= 0 {
				return nil, varintError(n)
			}
			data = data[n:]
			if l > uint64(len(data)) {
				return nil, ErrTruncated
			}
			raw = append([]byte(nil), data[:int(l)]...)
			data = data[int(l):]
		case 5:
			if len(data) < 4 {
				return nil, ErrTruncated
			}
			raw = append([]byte(nil), data[:4]...)
			data = data[4:]
		default:
			return nil, fmt.Errorf("wire: unsupported wire type %d for field %d", wt, number)
		}
		f, known := schema.byNum[number]
		if !known || !compatibleWire(f, wt) {
			if wt == 0 {
				unknown = append(unknown, UnknownField{number, wt, num})
			} else {
				unknown = append(unknown, UnknownField{number, wt, raw})
			}
			continue
		}
		if f.Repeated && isPackable(f.Kind) && wt == 2 {
			if err = decodePacked(m, f, raw); err != nil {
				return nil, fmt.Errorf("wire: %s.%s: %w", schema.Name, f.Name, err)
			}
			continue
		}
		v, err := decodeValue(f, wt, raw, num)
		if err != nil {
			return nil, fmt.Errorf("wire: %s.%s: %w", schema.Name, f.Name, err)
		}
		if f.Repeated {
			appendDecoded(m, f, v)
		} else {
			m[f.Name] = v
		}
	}
	attachUnknown(m, unknown)
	return m, nil
}

func varintError(n int) error {
	if n == 0 {
		return ErrTruncated
	}
	return ErrOverflow
}
func compatibleWire(f *Field, wt int) bool {
	if f.Repeated && isPackable(f.Kind) && wt == 2 {
		return true
	}
	switch f.Kind {
	case String, Bytes, MessageKind:
		return wt == 2
	case Float, Fixed32, Sfixed32:
		return wt == 5
	case Double, Fixed64, Sfixed64:
		return wt == 1
	default:
		return wt == 0
	}
}
func isPackable(k Kind) bool { return k != String && k != Bytes && k != MessageKind }

func decodeValue(f *Field, wt int, raw []byte, num uint64) (any, error) {
	switch f.Kind {
	case Int32:
		return int32(num), nil
	case Uint32:
		return uint32(num), nil
	case Int64:
		return int64(num), nil
	case Uint64:
		return num, nil
	case Sint32:
		return int32(uint32(num)>>1) ^ -int32(uint32(num)&1), nil
	case Sint64:
		return int64(num>>1) ^ -int64(num&1), nil
	case Bool:
		return num != 0, nil
	case String:
		return string(raw), nil
	case Bytes:
		return raw, nil
	case MessageKind:
		return Unmarshal(f.MessageSchema(), raw)
	case Float:
		return math.Float32frombits(binary.LittleEndian.Uint32(raw)), nil
	case Double:
		return math.Float64frombits(binary.LittleEndian.Uint64(raw)), nil
	case Fixed32:
		return binary.LittleEndian.Uint32(raw), nil
	case Sfixed32:
		return int32(binary.LittleEndian.Uint32(raw)), nil
	case Fixed64:
		return binary.LittleEndian.Uint64(raw), nil
	case Sfixed64:
		return int64(binary.LittleEndian.Uint64(raw)), nil
	}
	return nil, ErrType
}

func decodePacked(m Message, f *Field, data []byte) error {
	for len(data) != 0 {
		var raw []byte
		var num uint64
		var n int
		switch f.Kind {
		case Float, Fixed32, Sfixed32:
			if len(data) < 4 {
				return io.ErrUnexpectedEOF
			}
			raw = append([]byte(nil), data[:4]...)
			data = data[4:]
		case Double, Fixed64, Sfixed64:
			if len(data) < 8 {
				return io.ErrUnexpectedEOF
			}
			raw = append([]byte(nil), data[:8]...)
			data = data[8:]
		default:
			num, n = binary.Uvarint(data)
			if n <= 0 {
				return varintError(n)
			}
			data = data[n:]
		}
		v, err := decodeValue(f, expectedWire(f.Kind), raw, num)
		if err != nil {
			return err
		}
		appendDecoded(m, f, v)
	}
	return nil
}
func expectedWire(k Kind) int {
	if k == Float || k == Fixed32 || k == Sfixed32 {
		return 5
	}
	if k == Double || k == Fixed64 || k == Sfixed64 {
		return 1
	}
	return 0
}
func appendDecoded(m Message, f *Field, v any) {
	if old, ok := m[f.Name]; ok {
		rv := reflect.ValueOf(old)
		nv := reflect.New(rv.Type()).Elem()
		nv.Set(rv)
		nv = reflect.Append(nv, reflect.ValueOf(v))
		m[f.Name] = nv.Interface()
		return
	}
	m[f.Name] = reflect.MakeSlice(reflect.SliceOf(reflect.TypeOf(v)), 0, 1).Interface()
	rv := reflect.ValueOf(m[f.Name])
	m[f.Name] = reflect.Append(rv, reflect.ValueOf(v)).Interface()
}
