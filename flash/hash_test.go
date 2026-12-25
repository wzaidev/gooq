package flash

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding"
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/wzaidev/gooq/common/media"
)

func TestSHA1StreamPaddingOracle(t *testing.T) {
	for _, size := range []int{0, 3, 55, 56, 63, 64, 65, 200, 313} {
		data := synthBytes(size, 0x41)
		padded := sha1Padding(data)
		stream := newSHA1Stream()
		stream.Write(padded)
		expected := sha1.Sum(data)
		if got := stream.Snapshot(false); !bytes.Equal(got, expected[:]) {
			t.Fatalf("size %d: padded state %x, want standard SHA1 %x", size, got, expected)
		}
	}
}

func TestSHA1StreamSplitEquivalence(t *testing.T) {
	data := synthBytes(300, 7)
	onePass := newSHA1Stream()
	onePass.Write(data)
	for _, split := range []int{0, 1, 32, 63, 64, 65, 127, 128, 129, 199, 300} {
		stream := newSHA1Stream()
		stream.Write(data[:split])
		stream.Write(data[split:])
		if got, want := stream.Snapshot(true), onePass.Snapshot(true); !bytes.Equal(got, want) {
			t.Fatalf("split %d: state %x, want %x", split, got, want)
		}
	}
}

func TestScanSourceDeterministicChunksAndStates(t *testing.T) {
	for _, test := range []struct {
		size   int
		slices int
	}{
		{0, 0},
		{1, 1},
		{ChunkSize - 1, 1},
		{ChunkSize, 1},
		{ChunkSize + 1, 2},
		{2 * ChunkSize, 2},
		{2*ChunkSize + 137, 3},
	} {
		t.Run(testNameForSize(test.size), func(t *testing.T) {
			data := synthBytes(test.size, 0x49)
			hashes, err := ScanSource(context.Background(), media.NewByteArrayMediaSource(data))
			if err != nil {
				t.Fatal(err)
			}
			md5Digest := md5.Sum(data)
			sha1Digest := sha1.Sum(data)
			if hashes.Size != int64(test.size) || hashes.SliceCount != test.slices ||
				!bytes.Equal(hashes.MD5, md5Digest[:]) || !bytes.Equal(hashes.SHA1, sha1Digest[:]) {
				t.Fatalf("unexpected hashes: size=%d slices=%d MD5=%x SHA1=%x", hashes.Size, hashes.SliceCount, hashes.MD5, hashes.SHA1)
			}
			if len(hashes.SHA1States) != test.slices || len(hashes.chunkSHA1) != test.slices {
				t.Fatalf("state counts = %d/%d, want %d", len(hashes.SHA1States), len(hashes.chunkSHA1), test.slices)
			}
			for index := 0; index < test.slices; index++ {
				start := index * ChunkSize
				end := min(start+ChunkSize, len(data))
				chunkDigest := sha1.Sum(data[start:end])
				if !bytes.Equal(hashes.chunkSHA1[index], chunkDigest[:]) {
					t.Fatalf("slice %d chunk SHA1 mismatch", index)
				}
				if index == test.slices-1 {
					if !bytes.Equal(hashes.SHA1States[index], sha1Digest[:]) {
						t.Fatalf("last state is not finalized whole-file SHA1")
					}
				} else {
					expected := standardSHA1Intermediate(t, data[:end])
					if !bytes.Equal(hashes.SHA1States[index], expected) {
						t.Fatalf("slice %d intermediate state %x, want %x", index, hashes.SHA1States[index], expected)
					}
					finalizedPrefix := sha1.Sum(data[:end])
					if bytes.Equal(hashes.SHA1States[index], finalizedPrefix[:]) {
						t.Fatalf("slice %d used finalized prefix digest instead of intermediate state", index)
					}
				}
			}
		})
	}
}

func standardSHA1Intermediate(t *testing.T, data []byte) []byte {
	t.Helper()
	digest := sha1.New()
	_, _ = digest.Write(data)
	marshaler, ok := digest.(encoding.BinaryMarshaler)
	if !ok {
		t.Fatal("standard SHA1 does not expose binary state")
	}
	encoded, err := marshaler.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) < 24 || !bytes.Equal(encoded[:4], []byte{'s', 'h', 'a', 1}) {
		t.Fatalf("unexpected standard SHA1 binary state: %x", encoded)
	}
	state := make([]byte, 20)
	for index := 0; index < 5; index++ {
		word := binary.BigEndian.Uint32(encoded[4+index*4:])
		binary.LittleEndian.PutUint32(state[index*4:], word)
	}
	return state
}

func sha1Padding(data []byte) []byte {
	paddingLength := (56 - ((len(data) + 1) % 64) + 64) % 64
	padded := make([]byte, len(data)+1+paddingLength+8)
	copy(padded, data)
	padded[len(data)] = 0x80
	binary.BigEndian.PutUint64(padded[len(padded)-8:], uint64(len(data))*8)
	return padded
}

func testNameForSize(size int) string {
	if size == 0 {
		return "empty"
	}
	return fmt.Sprintf("size_%d", size)
}
