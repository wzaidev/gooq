package binaryio

import (
	"bytes"
	"errors"
	"testing"
)

func TestPrefixesAndTLV(t *testing.T) {
	w := new(Writer)
	if err := w.WriteString("qq", U32Include); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteBytes([]byte{1, 0, 2}, U16); err != nil {
		t.Fatal(err)
	}
	w.U16(2)
	w.U16(0x18)
	w.U16(2)
	w.Write([]byte{3, 4})
	w.U16(0x19)
	w.U16(0)
	r := NewReader(w.Bytes())
	if got := r.PrefixedString(U32Include); got != "qq" {
		t.Fatalf("string %q", got)
	}
	if got := r.PrefixedBytes(U16); !bytes.Equal(got, []byte{1, 0, 2}) {
		t.Fatalf("bytes %x", got)
	}
	tlv, err := r.TLV()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(tlv[0x18], []byte{3, 4}) || len(tlv[0x19]) != 0 {
		t.Fatalf("tlv %#v", tlv)
	}
	if r.Remaining() != 0 || r.Err() != nil {
		t.Fatalf("reader %+v", r)
	}
}

func TestMalformedInputDoesNotPanic(t *testing.T) {
	for _, b := range [][]byte{{0, 0, 0, 3, 1}, {0, 0, 0, 2}, {0, 0, 0, 1}} {
		r := NewReader(b)
		_ = r.PrefixedBytes(U32Include)
		if !errors.Is(r.Err(), ErrUnderflow) {
			t.Fatalf("%x: %v", b, r.Err())
		}
	}
	r := NewReader([]byte{0, 1, 0, 1, 0, 4, 1})
	if _, e := r.TLV(); !errors.Is(e, ErrUnderflow) {
		t.Fatalf("TLV: %v", e)
	}
}

func TestFrameBounds(t *testing.T) {
	if _, e := ReadFrame(bytes.NewReader([]byte{0, 0, 0, 5, 1}), 4); e == nil {
		t.Fatal("expected frame limit")
	}
	b, e := ReadFrame(bytes.NewReader([]byte{0, 0, 0, 5, 7}), 16)
	if e != nil || !bytes.Equal(b, []byte{7}) {
		t.Fatalf("%x %v", b, e)
	}
}
