// Package pow implements the SHA-256 proof-of-work TLVs used by Acidify login.
package pow

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"time"
)

const MaxIterations = 6_000_000

var (
	ErrTooMuchWork    = errors.New("Calculating PoW cost too much time, maybe something wrong")
	ErrUnsupportedPoW = errors.New("Only support SHA256 PoW")
	ErrTruncatedTLV   = errors.New("pow: truncated TLV546")
)

func normalizeBigEndian(src []byte) []byte {
	first := 0
	for first < len(src) && src[first] == 0 {
		first++
	}
	if first == len(src) {
		return []byte{0}
	}
	return append([]byte(nil), src[first:]...)
}

func incrementBigEndian(value []byte) []byte {
	for i := len(value) - 1; i >= 0; i-- {
		next := int(value[i]) + 1
		if next <= 0xff {
			value[i] = byte(next)
			return value
		}
		value[i] = 0
	}
	out := make([]byte, len(value)+1)
	out[0] = 1
	return out
}

func addBigEndian(value []byte, addend int) []byte {
	result := normalizeBigEndian(value)
	carry := addend
	for i := len(result) - 1; i >= 0; i-- {
		if carry == 0 {
			return result
		}
		sum := int(result[i]) + carry
		result[i] = byte(sum)
		carry = sum >> 8
	}
	if carry == 0 {
		return result
	}
	var extra [4]byte
	extraLength := 0
	for carry != 0 {
		extra[extraLength] = byte(carry)
		extraLength++
		carry >>= 8
	}
	out := make([]byte, extraLength+len(result))
	for i := 0; i < extraLength; i++ {
		out[i] = extra[extraLength-1-i]
	}
	copy(out[extraLength:], result)
	return out
}

type tlvReader struct {
	data []byte
	pos  int
}

func (r *tlvReader) byte() (byte, error) {
	if len(r.data)-r.pos < 1 {
		return 0, ErrTruncatedTLV
	}
	value := r.data[r.pos]
	r.pos++
	return value, nil
}

func (r *tlvReader) uint16() (uint16, error) {
	if len(r.data)-r.pos < 2 {
		return 0, ErrTruncatedTLV
	}
	value := binary.BigEndian.Uint16(r.data[r.pos:])
	r.pos += 2
	return value, nil
}

func (r *tlvReader) bytes(length int) ([]byte, error) {
	if length < 0 || len(r.data)-r.pos < length {
		return nil, ErrTruncatedTLV
	}
	value := append([]byte(nil), r.data[r.pos:r.pos+length]...)
	r.pos += length
	return value, nil
}

func (r *tlvReader) prefixedBytes() ([]byte, error) {
	length, err := r.uint16()
	if err != nil {
		return nil, err
	}
	return r.bytes(int(length))
}

func appendPrefixed(out, value []byte) []byte {
	var prefix [2]byte
	binary.BigEndian.PutUint16(prefix[:], uint16(len(value)))
	out = append(out, prefix[:]...)
	return append(out, value...)
}

// GenerateTlv547 solves a TLV546 challenge and encodes the TLV547 response.
func GenerateTlv547(tlv546 []byte) ([]byte, error) {
	return GenerateTLV547(tlv546)
}

// GenerateTLV547 solves a TLV546 challenge and encodes the TLV547 response.
func GenerateTLV547(tlv546 []byte) ([]byte, error) {
	return GenerateTLV547Context(context.Background(), tlv546)
}

// GenerateTLV547Context is GenerateTLV547 with bounded cancellation. The
// 6,000,001st failed increment returns ErrTooMuchWork, matching the source.
func GenerateTLV547Context(ctx context.Context, tlv546 []byte) ([]byte, error) {
	return generateTLV547(ctx, tlv546, MaxIterations)
}

func generateTLV547(ctx context.Context, tlv546 []byte, maxIterations int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reader := tlvReader{data: tlv546}
	version, err := reader.byte()
	if err != nil {
		return nil, err
	}
	typ, err := reader.byte()
	if err != nil {
		return nil, err
	}
	hashType, err := reader.byte()
	if err != nil {
		return nil, err
	}
	okByte, err := reader.byte()
	if err != nil {
		return nil, err
	}
	ok := okByte == 0
	maxIndex, err := reader.uint16()
	if err != nil {
		return nil, err
	}
	reserved, err := reader.bytes(2)
	if err != nil {
		return nil, err
	}
	src, err := reader.prefixedBytes()
	if err != nil {
		return nil, err
	}
	target, err := reader.prefixedBytes()
	if err != nil {
		return nil, err
	}
	copyBytes, err := reader.prefixedBytes()
	if err != nil {
		return nil, err
	}
	if len(target) != sha256.Size {
		return nil, ErrUnsupportedPoW
	}

	input := normalizeBigEndian(src)
	start := time.Now()
	hash := sha256.Sum256(input)
	count := 0
	for !bytes.Equal(hash[:], target) {
		if count&0xff == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		input = incrementBigEndian(input)
		hash = sha256.Sum256(input)
		count++
		if count > maxIterations {
			return nil, ErrTooMuchWork
		}
	}
	ok = true
	elapsed := time.Since(start).Milliseconds()

	out := make([]byte, 0, len(tlv546)+len(input)+16)
	out = append(out, version, typ, hashType)
	if ok {
		out = append(out, 1)
	} else {
		out = append(out, 0)
	}
	out = binary.BigEndian.AppendUint16(out, maxIndex)
	out = append(out, reserved...)
	out = appendPrefixed(out, src)
	out = appendPrefixed(out, target)
	out = appendPrefixed(out, copyBytes)
	out = appendPrefixed(out, input)
	out = binary.BigEndian.AppendUint32(out, uint32(elapsed))
	out = binary.BigEndian.AppendUint32(out, uint32(count))
	return out, nil
}

// GenerateTlv548 creates and solves the synthetic TLV548 proof of work.
func GenerateTlv548() ([]byte, error) {
	return GenerateTLV548()
}

// GenerateTLV548 creates and solves the synthetic TLV548 proof of work.
func GenerateTLV548() ([]byte, error) {
	src := make([]byte, 128)
	if _, err := rand.Read(src); err != nil {
		return nil, err
	}
	return generateTLV548(src)
}

func generateTLV548(src []byte) ([]byte, error) {
	src = append([]byte(nil), src...)
	src[0] = 21
	const count = 10_000
	dst := addBigEndian(src, count)
	target := sha256.Sum256(dst)

	header := []byte{1, 2, 1, 2}
	header = binary.BigEndian.AppendUint16(header, 10)
	header = append(header, 0, 0)
	header = appendPrefixed(header, src)
	header = appendPrefixed(header, target[:])

	tlv546 := append([]byte(nil), header...)
	tlv546 = appendPrefixed(tlv546, header)
	return GenerateTLV547(tlv546)
}
