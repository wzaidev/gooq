package hash

import (
	"bytes"
	stdsha1 "crypto/sha1"
	"encoding"
	"encoding/binary"
	"errors"
	"fmt"
	"testing"
)

func TestSHA1StreamFinalKnownAnswersAndChunking(t *testing.T) {
	for _, size := range []int{0, 1, 3, 55, 56, 57, 63, 64, 65, 119, 120, 127, 128, 129, 255, 1000} {
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(i*31 + 7)
		}
		want := stdsha1.Sum(data)
		t.Run(fmt.Sprintf("size_%d", size), func(t *testing.T) {
			onePass := NewSHA1Stream()
			if err := onePass.Update(data); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, Sha1DigestSize)
			if err := onePass.Final(got); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want[:]) {
				t.Fatalf("one-pass=%x, want %x", got, want)
			}

			splits := []int{0, size / 2, size}
			if size > 0 {
				splits = append(splits, 1)
			}
			for _, candidate := range []int{55, 56, 63, 64, 65, 127, 128} {
				if candidate < size {
					splits = append(splits, candidate)
				}
			}
			for _, split := range splits {
				stream := NewSHA1Stream()
				if err := stream.Update(data[:split]); err != nil {
					t.Fatal(err)
				}
				// Explicit len must consume only the requested prefix.
				remaining := data[split:]
				if err := stream.Update(remaining, len(remaining)); err != nil {
					t.Fatal(err)
				}
				digest := make([]byte, 20)
				if err := stream.Final(digest); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(digest, want[:]) {
					t.Fatalf("split %d digest=%x, want %x", split, digest, want)
				}
			}

			bytewise := NewSHA1Stream()
			for _, value := range data {
				if _, err := bytewise.Write([]byte{value}); err != nil {
					t.Fatal(err)
				}
			}
			digest := make([]byte, 20)
			if err := bytewise.Final(digest); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(digest, want[:]) {
				t.Fatalf("bytewise digest=%x, want %x", digest, want)
			}
		})
	}
}

func TestSHA1StreamRawHashEndianGolden(t *testing.T) {
	stream := NewSHA1Stream()
	bigEndian := make([]byte, 24)
	littleEndian := make([]byte, 20)
	for i := range bigEndian {
		bigEndian[i] = 0xa5
	}
	if err := stream.Hash(bigEndian, true); err != nil {
		t.Fatal(err)
	}
	if got := bigEndian[:20]; !bytes.Equal(got, decodeHex(t, "67452301efcdab8998badcfe10325476c3d2e1f0")) {
		t.Fatalf("initial big-endian state=%x", got)
	}
	if !bytes.Equal(bigEndian[20:], []byte{0xa5, 0xa5, 0xa5, 0xa5}) {
		t.Fatal("Hash modified bytes beyond the 20-byte digest")
	}
	if err := stream.Hash(littleEndian, false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(littleEndian, decodeHex(t, "0123456789abcdeffedcba9876543210f0e1d2c3")) {
		t.Fatalf("initial little-endian state=%x", littleEndian)
	}

	// Feeding the independently constructed padded block exposes the same state
	// as finalizing "abc", but Hash itself must not add padding.
	stream.Reset()
	if err := stream.Update(testSHA1Padding([]byte("abc"))); err != nil {
		t.Fatal(err)
	}
	if err := stream.Hash(bigEndian[:20], true); err != nil {
		t.Fatal(err)
	}
	wantBig := decodeHex(t, "a9993e364706816aba3e25717850c26c9cd0d89d")
	if !bytes.Equal(bigEndian[:20], wantBig) {
		t.Fatalf("abc big-endian raw state=%x, want %x", bigEndian[:20], wantBig)
	}
	if err := stream.Hash(littleEndian, false); err != nil {
		t.Fatal(err)
	}
	wantLittle := decodeHex(t, "363e99a96a81064771253eba6cc250789dd8d09c")
	if !bytes.Equal(littleEndian, wantLittle) {
		t.Fatalf("abc little-endian raw state=%x, want %x", littleEndian, wantLittle)
	}
}

func TestSHA1StreamIntermediateStateStandardLibraryOracle(t *testing.T) {
	data := make([]byte, 128)
	for i := range data {
		data[i] = byte(i*13 + 9)
	}
	stream := NewSHA1Stream()
	if err := stream.Update(data[:64]); err != nil {
		t.Fatal(err)
	}
	if err := stream.Update(data[64:]); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 20)
	if err := stream.Hash(got, false); err != nil {
		t.Fatal(err)
	}

	standard := stdsha1.New()
	_, _ = standard.Write(data)
	marshaler, ok := standard.(encoding.BinaryMarshaler)
	if !ok {
		t.Fatal("standard SHA-1 does not expose binary state")
	}
	encoded, err := marshaler.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) < 24 || !bytes.Equal(encoded[:4], []byte{'s', 'h', 'a', 1}) {
		t.Fatalf("unexpected standard SHA-1 binary state: %x", encoded)
	}
	want := make([]byte, 20)
	for i := 0; i < 5; i++ {
		word := binary.BigEndian.Uint32(encoded[4+i*4:])
		binary.LittleEndian.PutUint32(want[i*4:], word)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("intermediate little-endian state=%x, want %x", got, want)
	}
}

func TestSHA1StreamResetAndValidation(t *testing.T) {
	var stream SHA1Stream // zero value must also work
	if err := stream.Update([]byte("discarded")); err != nil {
		t.Fatal(err)
	}
	stream.Reset()
	if err := stream.Update([]byte("abc trailing"), 3); err != nil {
		t.Fatal(err)
	}
	digest := make([]byte, 20)
	if err := stream.Final(digest); err != nil {
		t.Fatal(err)
	}
	want := stdsha1.Sum([]byte("abc"))
	if !bytes.Equal(digest, want[:]) {
		t.Fatalf("reset/prefix digest=%x, want %x", digest, want)
	}
	little := make([]byte, 20)
	if err := stream.Hash(little, false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(little, decodeHex(t, "363e99a96a81064771253eba6cc250789dd8d09c")) {
		t.Fatalf("final little-endian branch=%x", little)
	}

	if err := stream.Update([]byte("x"), -1); !errors.Is(err, ErrInvalidUpdate) {
		t.Fatalf("negative update error=%v", err)
	}
	if err := stream.Update([]byte("x"), 2); !errors.Is(err, ErrInvalidUpdate) {
		t.Fatalf("oversized update error=%v", err)
	}
	if err := stream.Update(nil, 0, 0); err == nil {
		t.Fatal("accepted multiple explicit update lengths")
	}
	if err := stream.Hash(make([]byte, 19), true); !errors.Is(err, ErrDigestTooSmall) {
		t.Fatalf("short Hash destination error=%v", err)
	}
	for _, size := range []int{0, 19, 21} {
		if err := stream.Final(make([]byte, size)); !errors.Is(err, ErrSHA1DigestSize) {
			t.Fatalf("Final destination size %d error=%v", size, err)
		}
	}
}

func testSHA1Padding(data []byte) []byte {
	paddingLength := (56 - ((len(data) + 1) % 64) + 64) % 64
	padded := make([]byte, len(data)+1+paddingLength+8)
	copy(padded, data)
	padded[len(data)] = 0x80
	binary.BigEndian.PutUint64(padded[len(padded)-8:], uint64(len(data))*8)
	return padded
}
