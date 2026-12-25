package snowluma

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"strconv"
	"testing"
)

func deterministicBytes(length int) []byte {
	data := make([]byte, length)
	for i := range data {
		data[i] = byte(i*31 + 7)
	}
	return data
}

func hashesHex(blocks [][]byte) []string {
	out := make([]string, len(blocks))
	for i, block := range blocks {
		out[i] = hex.EncodeToString(block)
	}
	return out
}

func TestVideoSHA1BlocksGoldenAndBoundaries(t *testing.T) {
	t.Run("golden", func(t *testing.T) {
		data := deterministicBytes(2*VideoSHA1BlockSize + 12345)
		got := hashesHex(ComputeMediaHashes(data).SHA1Blocks)
		want := []string{
			"ab9a20fd6c98fc1f8f0c985cd552ff14c6feacfd",
			"2ccc5923b75f46ebd8ccb78e8c413c18025178b9",
			"dd9cfd4648ab460260afa820c98bfec1b17655d4",
		}
		if !equalStrings(got, want) {
			t.Fatalf("SHA1 blocks\n got %v\nwant %v", got, want)
		}
	})
	t.Run("exact 1 MiB has boundary state plus final", func(t *testing.T) {
		data := deterministicBytes(VideoSHA1BlockSize)
		hashes := ComputeMediaHashes(data)
		if len(hashes.SHA1Blocks) != 2 {
			t.Fatalf("got %d states, want 2", len(hashes.SHA1Blocks))
		}
		digest := sha1.Sum(data)
		if bytes.Equal(hashes.SHA1Blocks[0], digest[:]) {
			t.Fatal("boundary state was finalized; want raw little-endian state")
		}
		if !bytes.Equal(hashes.SHA1Blocks[1], digest[:]) {
			t.Fatal("last entry is not the finalized whole-file SHA1")
		}
	})
	for _, size := range []int{0, 1000, VideoSHA1BlockSize - 1} {
		t.Run("short "+strconv.Itoa(size), func(t *testing.T) {
			data := deterministicBytes(size)
			if got := len(ComputeMediaHashes(data).SHA1Blocks); got != 1 {
				t.Fatalf("size %d: got %d states, want final only", size, got)
			}
		})
	}
}

func TestHashVideoStreamingMatchesBuffered(t *testing.T) {
	for _, size := range []int{0, 3, VideoSHA1BlockSize, VideoSHA1BlockSize + 1, 2 * VideoSHA1BlockSize} {
		data := deterministicBytes(size)
		streamed, err := HashVideo(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		buffered := ComputeMediaHashes(data)
		if streamed.MD5Hex != buffered.MD5Hex || streamed.SHA1Hex != buffered.SHA1Hex || !equalStrings(hashesHex(streamed.SHA1Blocks), hashesHex(buffered.SHA1Blocks)) {
			t.Fatalf("size %d: streaming and buffered hashes differ", size)
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
