// Package binaryio provides checked big-endian readers and prefixed buffers
// for QQ SSO, TLV, login and Highway frames.
package binaryio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

var ErrUnderflow = errors.New("binary: insufficient input")

// Prefix describes a one, two or four byte length prefix.
type Prefix struct {
	Size    int
	Include bool
}

var (
	None       = Prefix{}
	U8         = Prefix{Size: 1}
	U16        = Prefix{Size: 2}
	U32        = Prefix{Size: 4}
	U8Include  = Prefix{Size: 1, Include: true}
	U16Include = Prefix{Size: 2, Include: true}
	U32Include = Prefix{Size: 4, Include: true}
)

// Reader never panics on malformed external input. All failed reads preserve
// the error until the caller checks it, while reads themselves remain bounded.
type Reader struct {
	data []byte
	off  int
	err  error
}

func NewReader(b []byte) *Reader { return &Reader{data: b} }
func (r *Reader) Offset() int    { return r.off }
func (r *Reader) Remaining() int {
	if r == nil {
		return 0
	}
	return len(r.data) - r.off
}
func (r *Reader) Err() error {
	if r == nil {
		return ErrUnderflow
	}
	return r.err
}
func (r *Reader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || n > len(r.data)-r.off {
		r.err = ErrUnderflow
		return nil
	}
	b := r.data[r.off : r.off+n]
	r.off += n
	return b
}
func (r *Reader) Byte() byte {
	b := r.take(1)
	if b == nil {
		return 0
	}
	return b[0]
}
func (r *Reader) U16() uint16 {
	b := r.take(2)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint16(b)
}
func (r *Reader) U32() uint32 {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint32(b)
}
func (r *Reader) U64() uint64 {
	b := r.take(8)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint64(b)
}
func (r *Reader) I32() int32          { return int32(r.U32()) }
func (r *Reader) I64() int64          { return int64(r.U64()) }
func (r *Reader) Bytes(n int) []byte  { b := r.take(n); return append([]byte(nil), b...) }
func (r *Reader) Rest() []byte        { return r.Bytes(r.Remaining()) }
func (r *Reader) String(n int) string { return string(r.take(n)) }
func (r *Reader) Skip(n int)          { r.take(n) }
func (r *Reader) Length(p Prefix) (uint32, error) {
	var n uint32
	switch p.Size {
	case 0:
		return 0, nil
	case 1:
		n = uint32(r.Byte())
	case 2:
		n = uint32(r.U16())
	case 4:
		n = r.U32()
	default:
		return 0, fmt.Errorf("binary: invalid prefix size %d", p.Size)
	}
	if r.err != nil {
		return 0, r.err
	}
	if p.Include {
		if n < uint32(p.Size) {
			return 0, ErrUnderflow
		}
		n -= uint32(p.Size)
	}
	return n, nil
}
func (r *Reader) PrefixedBytes(p Prefix) []byte {
	n, e := r.Length(p)
	if e != nil {
		r.err = e
		return nil
	}
	if uint64(n) > uint64(r.Remaining()) {
		r.err = ErrUnderflow
		return nil
	}
	return r.Bytes(int(n))
}
func (r *Reader) PrefixedString(p Prefix) string { return string(r.PrefixedBytes(p)) }

// TLV decodes a uint16 count followed by uint16 tag/length/value entries.
func (r *Reader) TLV() (map[uint16][]byte, error) {
	n := int(r.U16())
	if r.err != nil {
		return nil, r.err
	}
	m := make(map[uint16][]byte, n)
	for i := 0; i < n; i++ {
		tag := r.U16()
		l := int(r.U16())
		v := r.Bytes(l)
		if r.err != nil {
			return nil, r.err
		}
		m[tag] = v
	}
	return m, nil
}

// Writer appends big-endian values to an owned buffer.
type Writer struct{ bytes.Buffer }

func (w *Writer) U8(v byte) { _ = w.WriteByte(v) }
func (w *Writer) U16(v uint16) {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], v)
	_, _ = w.Write(b[:])
}
func (w *Writer) U32(v uint32) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	_, _ = w.Write(b[:])
}
func (w *Writer) U64(v uint64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	_, _ = w.Write(b[:])
}
func (w *Writer) I32(v int32) { w.U32(uint32(v)) }
func (w *Writer) I64(v int64) { w.U64(uint64(v)) }
func (w *Writer) Length(n int, p Prefix) error {
	if n < 0 {
		return errors.New("binary: negative length")
	}
	if p.Include {
		n += p.Size
	}
	switch p.Size {
	case 0:
		if n != 0 {
			return errors.New("binary: nonzero length without prefix")
		}
	case 1:
		if n > 255 {
			return io.ErrShortBuffer
		}
		w.U8(byte(n))
	case 2:
		if n > 65535 {
			return io.ErrShortBuffer
		}
		w.U16(uint16(n))
	case 4:
		w.U32(uint32(n))
	default:
		return errors.New("binary: invalid prefix")
	}
	return nil
}
func (w *Writer) WriteBytes(b []byte, p Prefix) error {
	if err := w.Length(len(b), p); err != nil {
		return err
	}
	_, _ = w.Write(b)
	return nil
}
func (w *Writer) WriteString(s string, p Prefix) error { return w.WriteBytes([]byte(s), p) }
func (w *Writer) Barrier(p Prefix, extra int, fn func(*Writer) error) error {
	var inner Writer
	if err := fn(&inner); err != nil {
		return err
	}
	if err := w.Length(inner.Len()+extra, p); err != nil {
		return err
	}
	_, _ = w.Write(inner.Bytes())
	return nil
}

// ReadFrame reads the SSO uint32 length-inclusive framing with a hard limit.
func ReadFrame(r io.Reader, max uint32) ([]byte, error) {
	var head [4]byte
	if _, e := io.ReadFull(r, head[:]); e != nil {
		return nil, e
	}
	n := binary.BigEndian.Uint32(head[:])
	if n < 4 {
		return nil, fmt.Errorf("binary: invalid frame length %d", n)
	}
	if max != 0 && n > max {
		return nil, fmt.Errorf("binary: frame length %d exceeds %d", n, max)
	}
	b := make([]byte, n-4)
	_, e := io.ReadFull(r, b)
	return b, e
}
