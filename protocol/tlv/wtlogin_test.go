package tlv

import (
	"bytes"
	"errors"
	"testing"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/ecdh"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func fixedWtLogin(t *testing.T) (*WtLogin, *encryptionCapture) {
	t.Helper()
	keyPair, err := ecdh.FromSecret(ecdh.Secp192K1, []byte{0, 0, 0, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	login, err := NewWtLoginWithKeyPair(WtLoginCommand, keyPair)
	if err != nil {
		t.Fatal(err)
	}
	capture := &encryptionCapture{result: []byte{0xde, 0xad}}
	login.Encrypt = capture.encrypt
	return login, capture
}

func TestWtLoginPacketByteGolden(t *testing.T) {
	login, capture := fixedWtLogin(t)
	got, err := login.Build(WtLoginPacketParams{
		UIN: 0x01020304, AppClientVersion: 0x31323334, Body: []byte{0x99}, Random: sequence(16),
	})
	requireGolden(t, got, err, `
		02 004e 1f41 0810 0000 01020304 03 87 00000000 13 0000 3334 00000000
		01 01 000102030405060708090a0b0c0d0e0f 0102
		0019 03db4ff10ec057e9ae26b07d0280b7f4341da5d1b1eae06c7d dead 03`)
	if len(capture.plains) != 1 || !bytes.Equal(capture.plains[0], []byte{0x99}) {
		t.Fatalf("encrypted plaintext = %x, want 99", capture.plains)
	}
	if len(capture.keys) != 1 || len(capture.keys[0]) != 16 {
		t.Fatalf("shared key = %x, want 16 bytes", capture.keys)
	}
}

func TestWtLoginPacketRejectsBadRandom(t *testing.T) {
	login, _ := fixedWtLogin(t)
	if _, err := login.Build(WtLoginPacketParams{Random: []byte{1}}); err == nil {
		t.Fatal("expected random length error")
	}
}

func TestWtLoginParseAndMalformedPackets(t *testing.T) {
	login, _ := fixedWtLogin(t)
	login.Decrypt = func(ciphertext, key []byte) ([]byte, error) {
		if !bytes.Equal(ciphertext, []byte{0xaa, 0xbb}) {
			t.Fatalf("ciphertext = %x", ciphertext)
		}
		return []byte{0x11, 0x22}, nil
	}
	payload := append([]byte{2}, make([]byte, 15)...)
	payload = append(payload, 0xaa, 0xbb, 3)
	got, err := login.Parse(payload)
	if err != nil || !bytes.Equal(got, []byte{0x11, 0x22}) {
		t.Fatalf("Parse = %x, %v", got, err)
	}

	badHeader := append([]byte(nil), payload...)
	badHeader[0] = 1
	if _, err := login.Parse(badHeader); !errors.Is(err, ErrInvalidHeader) {
		t.Fatalf("header error = %v", err)
	}
	for length := 0; length < 16; length++ {
		if _, err := login.Parse(payload[:length]); err == nil {
			t.Errorf("truncated length %d unexpectedly succeeded", length)
		}
	}
	badEnd := append([]byte(nil), payload...)
	badEnd[len(badEnd)-1] = 2
	if _, err := login.Parse(badEnd); !errors.Is(err, ErrPacketEndNotFound) {
		t.Fatalf("end error = %v", err)
	}
	if _, err := login.Parse(payload[:16]); !errors.Is(err, binaryio.ErrUnderflow) {
		t.Fatalf("missing encrypted/end error = %v", err)
	}
}

func TestTransEmpPayloadByteGoldenAndParse(t *testing.T) {
	got, err := BuildTransEmpPayload(TransEmpParams{
		SubCommand: TransEmpFetchQRCode, Timestamp: 0x01020304, AppID: 0x11121314,
		TLVPack: []byte{0, 0},
	})
	requireGolden(t, got, err, `
		00 0032 11121314 00000072 0000 00
		01020304 02 002e 0031 000000000000000000000000000000000000000000
		03 0000 0032 00000000 0000000000000000 0000 03`)

	response := make([]byte, 54)
	response[0] = 0
	response[10] = 0x11
	response[11] = 0x12
	response[12] = 0x13
	response[13] = 0x14
	// AppID occupies offsets 50..53; replace the marker above with the value.
	copy(response[50:54], []byte{0x11, 0x12, 0x13, 0x14})
	response = append(response, 0xaa, 0xbb)
	parsed, err := ParseTransEmpPayload(response)
	if err != nil || parsed.AppID != 0x11121314 || !bytes.Equal(parsed.Code2D, []byte{0xaa, 0xbb}) {
		t.Fatalf("ParseTransEmpPayload = %+v, %v", parsed, err)
	}
	for length := 0; length < 54; length++ {
		if _, err := ParseTransEmpPayload(response[:length]); err == nil {
			t.Errorf("truncated length %d unexpectedly succeeded", length)
		}
	}
}

func TestFetchQRCodeCode2DByteGolden(t *testing.T) {
	got, err := BuildFetchQRCodeCode2D(testQRParams(), []byte{0x44})
	if err != nil {
		t.Fatal(err)
	}
	pack := testPack(
		goldenBytes(t, `0011 0001 44`),
		goldenBytes(t, `0016 002a 00000000 11121314 21222324 000102030405060708090a0b0c0d0e0f 0003 706b67 0002 7074 0003 706b67`),
		goldenBytes(t, `001b 001e 00000000 00000000 00000003 00000004 00000048 00000002 00000002 0000`),
		goldenBytes(t, `001d 000a 01 41424344 00000000 00`),
		goldenBytes(t, `0033 0010 000102030405060708090a0b0c0d0e0f`),
		goldenBytes(t, `0035 0004 03040506`),
		goldenBytes(t, `0066 0004 03040506`),
		goldenBytes(t, `00d1 000f 0a09 0a02 6f73 1203 646576 2202 3001`),
	)
	want := append(goldenBytes(t, `0000 11121314 0000000000000000 00 0000`), pack...)
	if !bytes.Equal(got, want) {
		t.Fatalf("bytes mismatch\n got: %x\nwant: %x", got, want)
	}
}

func TestQueryQRCodeStateCode2DByteGolden(t *testing.T) {
	got, err := BuildQueryQRCodeStateCode2D(0x11121314, []byte{0xaa, 0xbb})
	requireGolden(t, got, err, `
		0000 11121314 0002 aabb 0000000000000000 00 0000 0000`)
}

func TestParseFetchQRCodeCode2D(t *testing.T) {
	pack := testPack(
		testRecord(0xd1, goldenBytes(t, `1201 75 1a01 73`)),
		testRecord(0x17, []byte{0x89, 0x50}),
	)
	payload := append(goldenBytes(t, `00 0002 aabb`), pack...)
	got, err := ParseFetchQRCodeCode2D(payload)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.QRSig, []byte{0xaa, 0xbb}) || got.QRCodeURL != "u" || got.QRCodeString != "s" || !bytes.Equal(got.QRCodePNG, []byte{0x89, 0x50}) {
		t.Fatalf("unexpected result: %+v", got)
	}

	missingD1 := append(goldenBytes(t, `00 0000`), testPack(testRecord(0x17, nil))...)
	if _, err := ParseFetchQRCodeCode2D(missingD1); err == nil {
		t.Fatal("expected missing D1 error")
	}
	missingPNG := append(goldenBytes(t, `00 0000`), testPack(testRecord(0xd1, nil))...)
	if _, err := ParseFetchQRCodeCode2D(missingPNG); err == nil {
		t.Fatal("expected missing PNG error")
	}
	malformedProto := append(goldenBytes(t, `00 0000`), testPack(testRecord(0xd1, []byte{0x12, 2, 'u'}), testRecord(0x17, nil))...)
	if _, err := ParseFetchQRCodeCode2D(malformedProto); err == nil {
		t.Fatal("expected malformed D1 protobuf error")
	}
	for length := 0; length < 4; length++ {
		if _, err := ParseFetchQRCodeCode2D(payload[:length]); err == nil {
			t.Errorf("truncated length %d unexpectedly succeeded", length)
		}
	}
}

func TestParseQueryQRCodeStateCode2D(t *testing.T) {
	pack := testPack(
		testRecord(0x1e, []byte{1}),
		testRecord(0x18, []byte{2}),
		testRecord(0x19, []byte{3}),
	)
	payload := append(goldenBytes(t, `00 00000000 01020304 00000000`), pack...)
	got, err := ParseQueryQRCodeStateCode2D(payload)
	if err != nil || got.State != QRCodeConfirmed || got.UIN != 0x01020304 ||
		!bytes.Equal(got.TGTGT, []byte{1}) || !bytes.Equal(got.EncryptedA1, []byte{2}) || !bytes.Equal(got.NoPicSig, []byte{3}) {
		t.Fatalf("unexpected result: %+v, %v", got, err)
	}
	for value, want := range map[byte]QRCodeState{17: QRCodeExpired, 48: QRCodeWaitingForScan, 53: QRCodeWaitingForConfirmation, 54: QRCodeCancelled, 99: QRCodeUnknown} {
		got, err := ParseQueryQRCodeStateCode2D([]byte{value})
		if err != nil || got.State != want {
			t.Errorf("state %d = %+v, %v; want %v", value, got, err, want)
		}
	}
	if _, err := ParseQueryQRCodeStateCode2D(nil); err == nil {
		t.Fatal("expected empty state error")
	}
	for _, tag := range []uint16{0x1e, 0x18, 0x19} {
		records := make([][]byte, 0, 2)
		for _, candidate := range []uint16{0x1e, 0x18, 0x19} {
			if candidate != tag {
				records = append(records, testRecord(candidate, nil))
			}
		}
		malformed := append(goldenBytes(t, `00 00000000 01020304 00000000`), testPack(records...)...)
		if _, err := ParseQueryQRCodeStateCode2D(malformed); err == nil {
			t.Errorf("expected missing tag 0x%x error", tag)
		}
	}
}

func TestParseLoginPayloadMalformed(t *testing.T) {
	valid := append(goldenBytes(t, `0009 00`), testPack(testRecord(1, []byte{2}))...)
	got, err := ParseLoginPayload(valid)
	if err != nil || got.Command != 9 || got.State != 0 || !bytes.Equal(got.TLV[1], []byte{2}) {
		t.Fatalf("unexpected result: %+v, %v", got, err)
	}
	for length := 0; length < len(valid); length++ {
		if _, err := ParseLoginPayload(valid[:length]); err == nil {
			t.Errorf("truncated length %d unexpectedly succeeded", length)
		}
	}
}

func TestParsePCLoginTLV(t *testing.T) {
	tlv543 := goldenBytes(t, `4a07 5a05 0a03 756964`)
	internal := testPack(
		testRecord(0x305, []byte{0xd2, 0x4b}),
		testRecord(0x543, tlv543),
		testRecord(0x10a, []byte{0xa2}),
		testRecord(0x143, []byte{0xd2}),
		testRecord(0x106, []byte{0xa1}),
	)
	decrypt := func(ciphertext, key []byte) ([]byte, error) {
		if !bytes.Equal(ciphertext, []byte{0x99}) || !bytes.Equal(key, []byte{0x88}) {
			t.Fatalf("decrypt inputs = %x / %x", ciphertext, key)
		}
		return internal, nil
	}
	got, err := ParsePCLoginTLV(0, map[uint16][]byte{0x119: {0x99}}, []byte{0x88}, decrypt)
	if err != nil || got.UID != "uid" || !bytes.Equal(got.D2Key, []byte{0xd2, 0x4b}) ||
		!bytes.Equal(got.A2, []byte{0xa2}) || !bytes.Equal(got.D2, []byte{0xd2}) || !bytes.Equal(got.EncryptedA1, []byte{0xa1}) {
		t.Fatalf("unexpected result: %+v, %v", got, err)
	}

	if _, err := ParsePCLoginTLV(0, nil, nil, decrypt); err == nil {
		t.Fatal("expected missing TLV119 error")
	}
	missingInternal := func(ciphertext, key []byte) ([]byte, error) { return testPack(), nil }
	if _, err := ParsePCLoginTLV(0, map[uint16][]byte{0x119: {}}, nil, missingInternal); err == nil {
		t.Fatal("expected missing internal TLV error")
	}
	missingLayer := func(ciphertext, key []byte) ([]byte, error) {
		return testPack(
			testRecord(0x305, nil), testRecord(0x543, nil), testRecord(0x10a, nil),
			testRecord(0x143, nil), testRecord(0x106, nil),
		), nil
	}
	defaultLayers, err := ParsePCLoginTLV(0, map[uint16][]byte{0x119: {}}, nil, missingLayer)
	if err != nil || defaultLayers.UID != "" {
		t.Fatalf("default TLV543 layers must produce an empty UID: %+v, %v", defaultLayers, err)
	}
}

func TestWtLoginAndAndroidErrorBehavior(t *testing.T) {
	tlv146 := goldenBytes(t, `00000005 0001 74 0001 6d`)
	_, err := ParsePCLoginTLV(1, map[uint16][]byte{0x146: tlv146}, nil, nil)
	var loginErr *WtLoginError
	if !errors.As(err, &loginErr) || loginErr.Code != 5 || loginErr.Tag != "t" || loginErr.Msg != "m" ||
		err.Error() != "WtLogin failed with code=5 (t: m)" {
		t.Fatalf("PC login error = %#v", err)
	}
	if _, err := ParsePCLoginTLV(1, nil, nil, nil); err == nil {
		t.Fatal("expected missing TLV146 error")
	}
	if _, err := ParseAndroidLoginTLV(1, map[uint16][]byte{0x146: {1}}); err == nil {
		t.Fatal("expected malformed TLV146 error")
	}

	if _, err := ParseAndroidLoginTLV(1, map[uint16][]byte{0x146: tlv146}); !errors.As(err, &loginErr) {
		t.Fatalf("Android generic error = %v", err)
	}
	code160 := goldenBytes(t, `000000a0 0000 0000`)
	response, err := ParseAndroidLoginTLV(2, map[uint16][]byte{0x146: code160})
	if err != nil || response.State != 2 {
		t.Fatalf("code 160 response = %+v, %v", response, err)
	}

	body543, err := wire.Marshal(acidifyschemas.LoginAndroidTlvBody543Schema, wire.Message{
		"buttonInfo": wire.Message{"actions": []wire.Message{{"url": "http://verify"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	code237 := goldenBytes(t, `000000ed 0001 74 0001 6d`)
	_, err = ParseAndroidLoginTLV(1, map[uint16][]byte{0x146: code237, 0x543: body543})
	var unstable *UnstableNetworkError
	if !errors.As(err, &unstable) || unstable.ManualVerifyURL != "http://verify" || unstable.Code != 237 {
		t.Fatalf("unstable network error = %#v", err)
	}
	if !errors.As(err, &loginErr) {
		t.Fatal("unstable network error does not unwrap to WtLoginError")
	}
	if _, err := ParseAndroidLoginTLV(1, map[uint16][]byte{0x146: code237}); !errors.As(err, &loginErr) || errors.As(err, &unstable) {
		t.Fatalf("code 237 without TLV543 error = %v", err)
	}
}
