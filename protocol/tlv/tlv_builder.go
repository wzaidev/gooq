// Package tlv implements Acidify's PC, QR-code and Android login TLVs and
// the login envelopes which contain them.
package tlv

import (
	"fmt"
	"unicode/utf16"

	binaryio "github.com/wzaidev/gooq/binary"
)

// EncryptFunc is the TEA encryption signature used by the login protocol.
// It is a parameter rather than a client dependency so callers can provide the
// session cipher and tests can inspect the exact plaintext and key.
type EncryptFunc func(plain, key []byte) ([]byte, error)

// DecryptFunc is the corresponding TEA decryption signature.
type DecryptFunc func(ciphertext, key []byte) ([]byte, error)

// TlvBuilder accumulates uint16 tag/uint16 length/value records. Build adds the
// uint16 record count used by Acidify. Errors are sticky and returned by Build.
type TlvBuilder struct {
	buffer binaryio.Writer
	count  int
	err    error
}

// Err returns the first error encountered while building.
func (b *TlvBuilder) Err() error { return b.err }

// Add appends one already encoded TLV value.
func (b *TlvBuilder) Add(tag uint16, value []byte) {
	b.writeTlv(tag, func(w *binaryio.Writer) error {
		_, _ = w.Write(value)
		return nil
	})
}

func (b *TlvBuilder) writeTlv(tag uint16, fn func(*binaryio.Writer) error) {
	if b.err != nil {
		return
	}
	var value binaryio.Writer
	if err := fn(&value); err != nil {
		b.err = err
		return
	}
	b.buffer.U16(tag)
	// Kotlin's UInt.toUShort cast deliberately wraps oversized values.
	b.buffer.U16(uint16(value.Len()))
	_, _ = b.buffer.Write(value.Bytes())
	b.count++
}

// Build returns count || tag || length || value records and consumes the
// buffered records like Buffer.transferFrom. The record count itself is not
// reset, matching TlvBuilder's reusable-but-unusual subsequent-build behavior.
func (b *TlvBuilder) Build() ([]byte, error) {
	if b.err != nil {
		return nil, b.err
	}
	out := make([]byte, 2, 2+b.buffer.Len())
	out[0] = byte(b.count >> 8)
	out[1] = byte(b.count)
	out = append(out, b.buffer.Bytes()...)
	b.buffer.Reset()
	return out, nil
}

// Parse decodes a counted TLV pack. As in Acidify, a repeated tag replaces the
// earlier value and bytes after the declared records are left unexamined.
func Parse(data []byte) (map[uint16][]byte, error) {
	return binaryio.NewReader(data).TLV()
}

func writeString(w *binaryio.Writer, value string, prefix binaryio.Prefix) error {
	// Acidify prefixes String.length (UTF-16 code units), then writes UTF-8.
	// This is intentionally not "corrected" to the UTF-8 byte count: login wire
	// compatibility includes this source behavior for non-ASCII strings.
	return writeValueWithLength(w, []byte(value), len(utf16.Encode([]rune(value))), prefix)
}

func writeBytes(w *binaryio.Writer, value []byte, prefix binaryio.Prefix) error {
	return writeValueWithLength(w, value, len(value), prefix)
}

func writeValueWithLength(w *binaryio.Writer, value []byte, length int, prefix binaryio.Prefix) error {
	if prefix.Size == 0 {
		_, _ = w.Write(value)
		return nil
	}
	if prefix.Include {
		length += prefix.Size
	}
	switch prefix.Size {
	case 1:
		w.U8(byte(length))
	case 2:
		w.U16(uint16(length))
	case 4:
		w.U32(uint32(length))
	default:
		return fmt.Errorf("tlv: invalid prefix size %d", prefix.Size)
	}
	_, _ = w.Write(value)
	return nil
}

func requireTLV(pack map[uint16][]byte, tag uint16) ([]byte, error) {
	value, ok := pack[tag]
	if !ok {
		return nil, fmt.Errorf("tlv: missing tag 0x%04x", tag)
	}
	return value, nil
}
