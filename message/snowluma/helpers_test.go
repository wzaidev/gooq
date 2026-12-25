package snowluma

import (
	"strings"
	"testing"
)

func TestImageURLHelpers(t *testing.T) {
	if got := MakeImageURL("/download?appid=1407&fileid=abc&rkey=x"); got != "https://multimedia.nt.qq.com.cn/download?appid=1407&fileid=abc&rkey=x" {
		t.Fatalf("NT path = %q", got)
	}
	for _, query := range []string{"&rkey=xxx&spec=0", "rkey=xxx&spec=0"} {
		if got := MakeImageURL(query); got != "" {
			t.Fatalf("query-only URL = %q", got)
		}
	}
	if got := MakeImageURL("/gchatpic_new/0/0-0-AABB/0"); got != "http://gchat.qpic.cn/gchatpic_new/0/0-0-AABB/0" {
		t.Fatalf("legacy path = %q", got)
	}
	if got := ImageURLFromMD5("0102030405060708090a0b0c0d0e0f10"); got != "http://gchat.qpic.cn/gchatpic_new/0/0-0-0102030405060708090A0B0C0D0E0F10/0" {
		t.Fatalf("MD5 URL = %q", got)
	}
	if got := ImageURLFromMD5("short"); got != "" {
		t.Fatalf("invalid MD5 URL = %q", got)
	}
	if got := NTImageURLFromFileID("EhRforward", true); got != "https://multimedia.nt.qq.com.cn/download?appid=1407&fileid=EhRforward" {
		t.Fatalf("group file-id URL = %q", got)
	}
	if got := NTImageURLFromFileID("a b+c", false); got != "https://multimedia.nt.qq.com.cn/download?appid=1406&fileid=a%20b%2Bc" {
		t.Fatalf("escaped file-id URL = %q", got)
	}
}

func TestDecompressDataEnvelopeAndLimits(t *testing.T) {
	for _, test := range []struct {
		name   string
		data   []byte
		limit  int
		reason string
	}{
		{"empty", nil, 10, "empty_payload"},
		{"plain marker only", []byte{0}, 10, "marker_without_payload"},
		{"zlib marker only", []byte{1}, 10, "marker_without_payload"},
		{"plain overflow", plainCard("12345"), 4, "output_limit_exceeded"},
		{"unprefixed overflow", []byte("12345"), 4, "output_limit_exceeded"},
		{"empty zlib output", compressedCard(t, ""), 10, "empty_output"},
		{"bad zlib", []byte{1, 1, 2, 3}, 10, "inflate_failed:Z_DATA_ERROR"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := DecompressData(test.data, test.limit)
			if result.OK() || result.Reason != test.reason {
				t.Fatalf("result = %#v", result)
			}
		})
	}
	for _, data := range [][]byte{plainCard("plain"), []byte("unprefixed"), compressedCard(t, "compressed")} {
		result := DecompressData(data, 32)
		if !result.OK() || result.OutputBytes == 0 || result.Text == "" {
			t.Fatalf("valid payload = %#v", result)
		}
	}
	result := DecompressData(compressedCard(t, strings.Repeat("a", 33)), 32)
	if result.Reason != "output_limit_exceeded" {
		t.Fatalf("inflated limit = %#v", result)
	}
}
