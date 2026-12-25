package pow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math/big"
	"testing"
)

type response struct {
	version  byte
	typ      byte
	hashType byte
	ok       byte
	maxIndex uint16
	reserved []byte
	src      []byte
	target   []byte
	copied   []byte
	dst      []byte
	elapsed  uint32
	count    uint32
}

func testPrefixed(out, value []byte) []byte {
	out = binary.BigEndian.AppendUint16(out, uint16(len(value)))
	return append(out, value...)
}

func challenge(src, target, copied []byte) []byte {
	out := []byte{1, 2, 1, 0}
	out = binary.BigEndian.AppendUint16(out, 10)
	out = append(out, 0xaa, 0x55)
	out = testPrefixed(out, src)
	out = testPrefixed(out, target)
	return testPrefixed(out, copied)
}

func parseResponse(t *testing.T, data []byte) response {
	t.Helper()
	reader := tlvReader{data: data}
	var result response
	var err error
	if result.version, err = reader.byte(); err != nil {
		t.Fatal(err)
	}
	if result.typ, err = reader.byte(); err != nil {
		t.Fatal(err)
	}
	if result.hashType, err = reader.byte(); err != nil {
		t.Fatal(err)
	}
	if result.ok, err = reader.byte(); err != nil {
		t.Fatal(err)
	}
	if result.maxIndex, err = reader.uint16(); err != nil {
		t.Fatal(err)
	}
	if result.reserved, err = reader.bytes(2); err != nil {
		t.Fatal(err)
	}
	if result.src, err = reader.prefixedBytes(); err != nil {
		t.Fatal(err)
	}
	if result.target, err = reader.prefixedBytes(); err != nil {
		t.Fatal(err)
	}
	if result.copied, err = reader.prefixedBytes(); err != nil {
		t.Fatal(err)
	}
	if result.dst, err = reader.prefixedBytes(); err != nil {
		t.Fatal(err)
	}
	if len(reader.data)-reader.pos != 8 {
		t.Fatalf("response trailer has %d bytes", len(reader.data)-reader.pos)
	}
	result.elapsed = binary.BigEndian.Uint32(reader.data[reader.pos:])
	result.count = binary.BigEndian.Uint32(reader.data[reader.pos+4:])
	return result
}

func TestGenerateTLV547KnownVectors(t *testing.T) {
	zeroHash := sha256.Sum256([]byte{0})
	threeHash := sha256.Sum256([]byte{3})
	overflowHash := sha256.Sum256([]byte{1, 0})
	tests := []struct {
		name   string
		src    []byte
		target []byte
		dst    []byte
		count  uint32
	}{
		{"normalization and increment", []byte{0, 0, 1}, threeHash[:], []byte{3}, 2},
		{"increment overflow", []byte{0, 0xff}, overflowHash[:], []byte{1, 0}, 1},
		{"zero remains one byte", []byte{0, 0}, zeroHash[:], []byte{0}, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			copied := []byte{0xde, 0xad, 0xbe, 0xef}
			input := challenge(test.src, test.target, copied)
			encoded, err := GenerateTlv547(input)
			if err != nil {
				t.Fatal(err)
			}
			result := parseResponse(t, encoded)
			if result.version != 1 || result.typ != 2 || result.hashType != 1 || result.ok != 1 || result.maxIndex != 10 {
				t.Fatalf("unexpected response header: %+v", result)
			}
			if !bytes.Equal(result.reserved, []byte{0xaa, 0x55}) || !bytes.Equal(result.src, test.src) ||
				!bytes.Equal(result.target, test.target) || !bytes.Equal(result.copied, copied) ||
				!bytes.Equal(result.dst, test.dst) || result.count != test.count {
				t.Fatalf("unexpected response: %+v", result)
			}

			// Elapsed time is the only nondeterministic field. Mask it and check
			// the complete response framing byte for byte.
			actual := append([]byte(nil), encoded...)
			for i := len(actual) - 8; i < len(actual)-4; i++ {
				actual[i] = 0
			}
			expected := []byte{1, 2, 1, 1}
			expected = binary.BigEndian.AppendUint16(expected, 10)
			expected = append(expected, 0xaa, 0x55)
			expected = testPrefixed(expected, test.src)
			expected = testPrefixed(expected, test.target)
			expected = testPrefixed(expected, copied)
			expected = testPrefixed(expected, test.dst)
			expected = append(expected, 0, 0, 0, 0)
			expected = binary.BigEndian.AppendUint32(expected, test.count)
			if !bytes.Equal(actual, expected) {
				t.Fatalf("response\n got %x\nwant %x", actual, expected)
			}
		})
	}
}

func TestGenerateTLV547ErrorsAndCancellation(t *testing.T) {
	target := sha256.Sum256([]byte{0})
	input := challenge([]byte{1}, target[:], nil)
	if _, err := generateTLV547(context.Background(), input, 2); !errors.Is(err, ErrTooMuchWork) {
		t.Fatalf("iteration bound error = %v", err)
	}
	if _, err := GenerateTLV547(challenge([]byte{1}, make([]byte, 31), nil)); !errors.Is(err, ErrUnsupportedPoW) {
		t.Fatalf("target size error = %v", err)
	}
	for _, truncated := range [][]byte{nil, {1, 2}, {1, 2, 1, 0, 0, 10, 0, 0, 0, 5, 1}} {
		if _, err := GenerateTLV547(truncated); !errors.Is(err, ErrTruncatedTLV) {
			t.Fatalf("truncated %x: %v", truncated, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := GenerateTLV547Context(ctx, input); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error = %v", err)
	}
}

func TestGenerateTLV548DeterministicSource(t *testing.T) {
	source := make([]byte, 128)
	for i := range source {
		source[i] = byte(i*37 + 11)
	}
	encoded, err := generateTLV548(source)
	if err != nil {
		t.Fatal(err)
	}
	result := parseResponse(t, encoded)
	wantSource := append([]byte(nil), source...)
	wantSource[0] = 21
	wantDestination := new(big.Int).Add(new(big.Int).SetBytes(wantSource), big.NewInt(10_000)).Bytes()
	wantTarget := sha256.Sum256(wantDestination)
	if result.version != 1 || result.typ != 2 || result.hashType != 1 || result.ok != 1 || result.maxIndex != 10 ||
		!bytes.Equal(result.reserved, make([]byte, 2)) || !bytes.Equal(result.src, wantSource) ||
		!bytes.Equal(result.target, wantTarget[:]) || !bytes.Equal(result.dst, wantDestination) || result.count != 10_000 {
		t.Fatalf("unexpected TLV548: %+v", result)
	}

	wantHeader := []byte{1, 2, 1, 2}
	wantHeader = binary.BigEndian.AppendUint16(wantHeader, 10)
	wantHeader = append(wantHeader, 0, 0)
	wantHeader = testPrefixed(wantHeader, wantSource)
	wantHeader = testPrefixed(wantHeader, wantTarget[:])
	if !bytes.Equal(result.copied, wantHeader) {
		t.Fatalf("copied header mismatch\n got %x\nwant %x", result.copied, wantHeader)
	}
}

func TestGenerateTLV548Random(t *testing.T) {
	encoded, err := GenerateTlv548()
	if err != nil {
		t.Fatal(err)
	}
	result := parseResponse(t, encoded)
	if len(result.src) != 128 || result.src[0] != 21 || result.count != 10_000 || result.ok != 1 {
		t.Fatalf("unexpected random TLV548: %+v", result)
	}
	wantTarget := sha256.Sum256(result.dst)
	if !bytes.Equal(result.target, wantTarget[:]) {
		t.Fatal("TLV548 target does not hash destination")
	}
}
