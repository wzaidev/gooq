package wire

import (
	"bytes"
	"math"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

var nested = NewSchema("nested", F("value", 1, Uint32), O("empty", 2, String))
var all = NewSchema("all",
	F("i32", 1, Int32), F("u64", 2, Uint64), O("zero", 3, Uint32), F("text", 4, String), F("bytes", 5, Bytes), R("packed", 6, Uint32), MR("children", 7, nested), F("fixed", 8, Fixed32), F("double", 9, Double), F("sint", 10, Sint64),
)

func TestRoundTrip(t *testing.T) {
	in := Message{"i32": int32(-7), "u64": uint64(math.MaxUint64), "zero": uint32(0), "text": "", "bytes": []byte{}, "packed": []uint32{0, 1, 150, math.MaxUint32}, "children": []Message{{"value": uint32(1)}, {"empty": ""}}, "fixed": uint32(0x78563412), "double": math.Pi, "sint": int64(-1234567890123)}
	b, e := Marshal(all, in)
	if e != nil {
		t.Fatal(e)
	}
	out, e := Unmarshal(all, b)
	if e != nil {
		t.Fatal(e)
	}
	if out["i32"] != int32(-7) || out["u64"] != uint64(math.MaxUint64) || out["zero"] != uint32(0) {
		t.Fatalf("scalars %#v", out)
	}
	if _, ok := out["text"]; ok {
		t.Fatal("empty non-optional string encoded")
	}
	if !reflect.DeepEqual(out["packed"], []uint32{0, 1, 150, math.MaxUint32}) {
		t.Fatalf("packed %#v", out["packed"])
	}
	if out["sint"] != int64(-1234567890123) || out["fixed"] != uint32(0x78563412) || out["double"] != math.Pi {
		t.Fatalf("numbers %#v", out)
	}
	if !reflect.DeepEqual(out["children"], []Message{{"value": uint32(1)}, {"empty": ""}}) {
		t.Fatalf("children %#v", out["children"])
	}
	b2, e := Marshal(all, out)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(b, b2) {
		t.Fatalf("not stable\n%x\n%x", b, b2)
	}
}

func TestUnknownRetainedAndMismatchIgnored(t *testing.T) {
	s := NewSchema("small", F("x", 1, Uint32))
	b := append(MustMarshal(s, Message{"x": uint32(7)}), 0xa2, 0x06, 0x03, 'a', 'b', 'c')
	m, e := Unmarshal(s, b)
	if e != nil {
		t.Fatal(e)
	}
	if len(Unknown(m)) != 1 || Unknown(m)[0].Number != 100 {
		t.Fatalf("unknown %#v", Unknown(m))
	}
	// A string on the numeric field's tag is retained instead of being coerced.
	b = []byte{0x0a, 0x01, 'x'}
	m, e = Unmarshal(s, b)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := m["x"]; ok {
		t.Fatal("wrong wire type decoded")
	}
	if len(Unknown(m)) != 1 {
		t.Fatal("wrong wire type not retained")
	}
	if _, e = Marshal(s, m); e != nil {
		t.Fatal(e)
	}
}

func TestTruncatedAndInvalid(t *testing.T) {
	for _, b := range [][]byte{{0x80}, {0x08}, {0x0a, 0x05, 1}, {0x00}, {0x0b}} {
		if _, e := Unmarshal(all, b); e == nil {
			t.Fatalf("accepted %x", b)
		}
	}
	if _, e := Marshal(all, Message{"u64": "bad"}); e == nil {
		t.Fatal("accepted invalid type")
	}
}

func TestPackedDecodeUnpackedInput(t *testing.T) {
	b := MustMarshal(NewSchema("raw", R("packed", 6, Uint32)), Message{})
	_ = b
	raw := []byte{0x30, 1, 0x30, 2}
	m, e := Unmarshal(all, raw)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(m["packed"], []uint32{1, 2}) {
		t.Fatalf("%#v", m)
	}
}

func TestLegacyInt32Encoding(t *testing.T) {
	plain := NewSchema("plain", FL("value", 1))
	optional := NewSchema("optional", OL("value", 1))
	repeated := NewSchema("repeated", RL("value", 1))
	if got := MustMarshal(plain, Message{"value": int32(-1)}); !bytes.Equal(got, []byte{0x08, 0xff, 0xff, 0xff, 0xff, 0x0f}) {
		t.Fatalf("legacy scalar = %x", got)
	}
	if got := MustMarshal(optional, Message{"value": int32(0)}); !bytes.Equal(got, []byte{0x08, 0}) {
		t.Fatalf("legacy optional zero = %x", got)
	}
	if got := MustMarshal(repeated, Message{"value": []int32{-1, -2}}); !bytes.Equal(got, []byte{0x08, 0xff, 0xff, 0xff, 0xff, 0x0f, 0x08, 0xfe, 0xff, 0xff, 0xff, 0x0f}) {
		t.Fatalf("legacy repeated = %x", got)
	}
	standard := NewSchema("standard", F("value", 1, Int32))
	if got := MustMarshal(standard, Message{"value": int32(-1)}); len(got) != 11 {
		t.Fatalf("standard int32 length = %d, want 11", len(got))
	}
	decoded, err := Unmarshal(plain, []byte{0x08, 0xff, 0xff, 0xff, 0xff, 0x0f})
	if err != nil || decoded["value"] != int32(-1) {
		t.Fatalf("legacy decode = %#v, %v", decoded, err)
	}
}

func TestRepeatedEncodingModes(t *testing.T) {
	s := NewSchema("repeated", R("plain", 1, Uint32), RP("packed", 2, Uint32))
	values := []uint32{0, 1, 150}
	got := MustMarshal(s, Message{"plain": values, "packed": values})
	want := []byte{0x08, 0, 0x08, 1, 0x08, 0x96, 1, 0x12, 4, 0, 1, 0x96, 1}
	if !bytes.Equal(got, want) {
		t.Fatalf("encoding mismatch\n got %x\nwant %x", got, want)
	}
	decoded, err := Unmarshal(s, got)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded["plain"], values) || !reflect.DeepEqual(decoded["packed"], values) {
		t.Fatalf("round trip mismatch: %#v", decoded)
	}
}

func TestPresentEmptyMessagesAreEncoded(t *testing.T) {
	child := NewSchema("empty")
	root := NewSchema("root",
		ML("child", 1, func() *Schema { return child }),
		MLO("optional", 2, func() *Schema { return child }),
	)
	got := MustMarshal(root, Message{"child": Message{}, "optional": Message{}})
	want := []byte{0x0a, 0, 0x12, 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %x, want %x", got, want)
	}
	if got := MustMarshal(root, Message{}); len(got) != 0 {
		t.Fatalf("absent messages were encoded: %x", got)
	}
}

func TestClonePreservesNilAndPresentEmptyBytes(t *testing.T) {
	var absent []byte
	if cloned := Clone(absent).([]byte); cloned != nil {
		t.Fatalf("nil bytes cloned as %#v", cloned)
	}
	present := []byte{}
	cloned := Clone(present).([]byte)
	if cloned == nil || len(cloned) != 0 {
		t.Fatalf("present empty bytes cloned as %#v", cloned)
	}

	// Counterexample for the old clone: Message{"token": []byte{}} became a
	// nil token and Marshal omitted 1200. Cloning must not change wire presence.
	schema := NewSchema("secure", ON("token", 2))
	message := Message{"token": present}
	before := MustMarshal(schema, message)
	after := MustMarshal(schema, Clone(message).(Message))
	if !bytes.Equal(before, []byte{0x12, 0}) || !bytes.Equal(after, before) {
		t.Fatalf("clone changed explicit empty encoding: before %x, after %x", before, after)
	}

	source := []byte{1, 2}
	independent := Clone(source).([]byte)
	independent[0] = 9
	if source[0] != 1 {
		t.Fatal("cloned bytes still alias the source")
	}
}

func TestLazyMessageResolutionIsCachedAcrossFieldCopies(t *testing.T) {
	var calls atomic.Int32
	var schema *Schema
	schema = NewSchema("node", ML("next", 1, func() *Schema {
		calls.Add(1)
		return schema
	}))
	const workers = 16
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			f, ok := schema.Field("next")
			if !ok || f.MessageSchema() != schema {
				t.Error("recursive field did not resolve to its owning schema")
			}
		}()
	}
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("resolver called %d times, want once", got)
	}
}
