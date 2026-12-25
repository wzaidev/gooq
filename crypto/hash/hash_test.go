package hash

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func decodeHex(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestHashKnownAnswers(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		md5    string
		sha1   string
		sha256 string
	}{
		{
			name:   "empty",
			input:  "",
			md5:    "d41d8cd98f00b204e9800998ecf8427e",
			sha1:   "da39a3ee5e6b4b0d3255bfef95601890afd80709",
			sha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		},
		{
			name:   "abc",
			input:  "abc",
			md5:    "900150983cd24fb0d6963f7d28e17f72",
			sha1:   "a9993e364706816aba3e25717850c26c9cd0d89d",
			sha256: "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		},
		{
			name:   "two-block-padding-boundary",
			input:  "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq",
			md5:    "8215ef0796a20bcaaae116d3876c664a",
			sha1:   "84983e441c3bd26ebaae4aa1f95129e5e54670f1",
			sha256: "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := []byte(test.input)
			if got := hex.EncodeToString(MD5(data)); got != test.md5 {
				t.Errorf("MD5=%s, want %s", got, test.md5)
			}
			if got := hex.EncodeToString(SHA1(data)); got != test.sha1 {
				t.Errorf("SHA1=%s, want %s", got, test.sha1)
			}
			if got := hex.EncodeToString(SHA256(data)); got != test.sha256 {
				t.Errorf("SHA256=%s, want %s", got, test.sha256)
			}
			if !bytes.Equal(MD5String(test.input), MD5(data)) ||
				!bytes.Equal(SHA1String(test.input), SHA1(data)) ||
				!bytes.Equal(SHA256String(test.input), SHA256(data)) {
				t.Error("string hash helper differs from byte hash")
			}
		})
	}
}

func TestHMACKnownAnswers(t *testing.T) {
	md5Key := bytes.Repeat([]byte{0x0b}, 16)
	shaKey := bytes.Repeat([]byte{0x0b}, 20)
	data := []byte("Hi There")
	for _, test := range []struct {
		name string
		got  []byte
		want string
	}{
		{"HMAC-MD5 RFC2202 case 1", HMACMD5(md5Key, data), "9294727a3638bb1c13f48ef8158bfc9d"},
		{"HMAC-SHA1 RFC2202 case 1", HMACSHA1(shaKey, data), "b617318655057264e28bc0b6fb378c8ef146be00"},
		{"HMAC-SHA256 RFC4231 case 1", HMACSHA256(shaKey, data), "b0344c61d8db38535ca8afceaf0bf12b881dc200c9833da726e9376c2e32cff7"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if hex.EncodeToString(test.got) != test.want {
				t.Fatalf("got %x, want %s", test.got, test.want)
			}
		})
	}

	jefe := []byte("Jefe")
	jefeData := []byte("what do ya want for nothing?")
	for _, test := range []struct {
		name string
		got  []byte
		want string
	}{
		{"HMAC-MD5 RFC2202 case 2", HMACMD5(jefe, jefeData), "750c783e6ab0b503eaa86e310a5db738"},
		{"HMAC-SHA1 RFC2202 case 2", HMACSHA1(jefe, jefeData), "effcdf6ae5eb2fa2d27416d5f184df9c259a7c79"},
		{"HMAC-SHA256 RFC4231 case 2", HMACSHA256(jefe, jefeData), "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if hex.EncodeToString(test.got) != test.want {
				t.Fatalf("got %x, want %s", test.got, test.want)
			}
		})
	}
}

func TestHMACLongKeyKnownAnswers(t *testing.T) {
	// RFC 4231 test case 6 exercises hashing a key larger than the 64-byte block.
	key := bytes.Repeat([]byte{0xaa}, 131)
	data := []byte("Test Using Larger Than Block-Size Key - Hash Key First")
	want := "60e431591ee0b67f0d8a26aacbf5b77f8e0bc6213728c5140546040f0ee37f54"
	if got := hex.EncodeToString(HMACSHA256(key, data)); got != want {
		t.Fatalf("HMAC-SHA256 long key=%s, want %s", got, want)
	}

	// RFC 2202 test case 6 uses the same 80-byte key for MD5 and SHA-1.
	key80 := bytes.Repeat([]byte{0xaa}, 80)
	data80 := []byte("Test Using Larger Than Block-Size Key - Hash Key First")
	if got := hex.EncodeToString(HMACMD5(key80, data80)); got != "6b1ab7fe4bd7bf8f0b62e6ce61b9d0cd" {
		t.Fatalf("HMAC-MD5 long key=%s", got)
	}
	if got := hex.EncodeToString(HMACSHA1(key80, data80)); got != "aa4ae5e15272d00e95705637ce8a3b55ed402112" {
		t.Fatalf("HMAC-SHA1 long key=%s", got)
	}
}
