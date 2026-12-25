package tlv

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"testing"
	"unicode"
)

func goldenBytes(t *testing.T, value string) []byte {
	t.Helper()
	clean := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, value)
	decoded, err := hex.DecodeString(clean)
	if err != nil {
		t.Fatalf("invalid golden hex: %v", err)
	}
	return decoded
}

func requireGolden(t *testing.T, got []byte, err error, want string) {
	t.Helper()
	if err != nil {
		t.Fatalf("build failed: %v", err)
	}
	expected := goldenBytes(t, want)
	if !bytes.Equal(got, expected) {
		t.Fatalf("bytes mismatch\n got: %x\nwant: %x", got, expected)
	}
}

func requirePackGolden(t *testing.T, got []byte, err error, records ...string) {
	t.Helper()
	if err != nil {
		t.Fatalf("build failed: %v", err)
	}
	encoded := make([][]byte, len(records))
	for i, record := range records {
		encoded[i] = goldenBytes(t, record)
	}
	expected := testPack(encoded...)
	if !bytes.Equal(got, expected) {
		t.Fatalf("bytes mismatch\n got: %x\nwant: %x", got, expected)
	}
}

func testRecord(tag uint16, value []byte) []byte {
	out := make([]byte, 4, 4+len(value))
	binary.BigEndian.PutUint16(out, tag)
	binary.BigEndian.PutUint16(out[2:], uint16(len(value)))
	return append(out, value...)
}

func testPack(records ...[]byte) []byte {
	out := []byte{0, byte(len(records))}
	for _, record := range records {
		out = append(out, record...)
	}
	return out
}

func sequence(length int) []byte {
	out := make([]byte, length)
	for i := range out {
		out[i] = byte(i)
	}
	return out
}

func testPCParams() TlvParams {
	return TlvParams{
		UIN: 0x01020304, AppID: 0x11121314, SubAppID: 0x21222324,
		AppClientVersion: 0x31323334, MainSigMap: 0x41424344, SubSigMap: 0x51525354,
		OS: "os", PackageName: "pkg", PTVersion: "pt", WtLoginSDK: "sdk",
		GUID: sequence(16), DeviceName: "dev", TGTGT: sequence(16),
		EncryptedA1: []byte{0x11, 0x22, 0x33}, NoPicSig: []byte{0xaa, 0xbb},
	}
}

func testQRParams() TlvQRCodeParams {
	return TlvQRCodeParams{
		AppID: 0x11121314, SubAppID: 0x21222324, MainSigMap: 0x41424344,
		SSOVersion: 0x03040506, OS: "os", PackageName: "pkg", PTVersion: "pt",
		GUID: sequence(16), DeviceName: "dev",
	}
}

func testAndroidParams() AndroidTlvParams {
	return AndroidTlvParams{
		UIN: 0x01020304, Password: "pw", AppID: 0x11121314, SubAppID: 0x21222324,
		AppClientVersion: 0x31323334, SSOVersion: 0x03040506, MainSigMap: 0x41424344,
		MiscBitMap: 0x45464748, SubSigMap: 0x51525354, SDKVersion: "sdk",
		OS: "os", PackageName: "pkg", PTVersion: "pt", APKSignatureMD5: []byte{0xa0, 0xa1, 0xa2, 0xa3},
		GUID: sequence(16), DeviceName: "dev", AndroidID: "android-id", QIMEI: "qimei",
		A1: []byte{0xa1, 0xa2}, A1Key: sequence(16), NoPicSig: []byte{0xbb, 0xcc},
		TGTGTKey: sequence(16), Rand: bytes.NewReader(sequence(64)),
		Now: func() int64 { return 0x55667788 },
	}
}

type encryptionCapture struct {
	plains [][]byte
	keys   [][]byte
	result []byte
	err    error
}

func (c *encryptionCapture) encrypt(plain, key []byte) ([]byte, error) {
	c.plains = append(c.plains, append([]byte(nil), plain...))
	c.keys = append(c.keys, append([]byte(nil), key...))
	if c.err != nil {
		return nil, c.err
	}
	return append([]byte(nil), c.result...), nil
}
