package system

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"testing"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/tea"
)

func testParameters() PacketParameters {
	return PacketParameters{
		Uin: 123456, Uid: "uid", SubAppId: 7, CurrentVersion: "v",
		D2: []byte{0xd2}, D2Key: []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
		A2: []byte{0xa2}, Guid: []byte{0xab, 0xcd}, Trace: "trace",
	}
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	s = strings.Join(strings.Fields(s), "")
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestProtocol13ExactBytes(t *testing.T) {
	got, err := Encode(testParameters(), PacketRequest{
		Command: "test.cmd", Sequence: 0x01020304, Payload: []byte{0xaa, 0xbb},
		SsoReservedMsgType: 32, RequestType: RequestSimple, EncryptType: EncryptNone,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := mustHex(t, `
		00000046
		0000000d 00 01020304 00
		0000000a 313233343536
		00000028
		0000000c 746573742e636d64
		00000004
		00000014 7a057472616365820103756964a80120
		00000006 aabb
	`)
	if !bytes.Equal(got, want) {
		t.Fatalf("protocol 13 mismatch\n got %x\nwant %x", got, want)
	}
}

func TestProtocol12ExactBytes(t *testing.T) {
	got, err := Encode(testParameters(), PacketRequest{
		Command: "cmd", Sequence: 5, Payload: []byte{0xaa},
		SsoReservedMsgType: 32, RequestType: RequestD2Auth, EncryptType: EncryptNone,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := mustHex(t, `
		0000006c
		0000000c 00
		00000004 00
		0000000a 313233343536
		0000004f
		00000005 00000007 00000804
		020000000000000000000000
		00000005 a2
		00000007 636d64
		00000004
		00000008 61626364
		00000004
		0003 76
		00000014 7a057472616365820103756964a80120
		00000005 aa
	`)
	if !bytes.Equal(got, want) {
		t.Fatalf("protocol 12 mismatch\n got %x\nwant %x", got, want)
	}
}

func TestRequestEncryptionModes(t *testing.T) {
	for _, requestType := range []RequestType{RequestD2Auth, RequestSimple} {
		for _, encryptType := range []EncryptType{EncryptWithD2Key, EncryptWithEmptyKey} {
			p := testParameters()
			frame, err := Encode(p, PacketRequest{
				Command: "encrypted.cmd", Sequence: 99, Payload: []byte{1, 2, 3},
				SsoReservedMsgType: 32, RequestType: requestType, EncryptType: encryptType,
			})
			if err != nil {
				t.Fatal(err)
			}
			body := binaryio.NewReader(frame[4:])
			_ = body.U32()
			if got := EncryptType(body.Byte()); got != encryptType {
				t.Fatalf("flag = %d, want %d", got, encryptType)
			}
			if requestType == RequestD2Auth {
				wantD2 := p.D2
				if encryptType != EncryptWithD2Key {
					wantD2 = nil
				}
				if got := body.PrefixedBytes(binaryio.U32Include); !bytes.Equal(got, wantD2) {
					t.Fatalf("D2 = %x, want %x", got, wantD2)
				}
				_ = body.Byte()
			} else {
				_ = body.U32()
				_ = body.Byte()
			}
			_ = body.PrefixedString(binaryio.U32Include)
			key := p.D2Key
			if encryptType == EncryptWithEmptyKey {
				key = make([]byte, 16)
			}
			plain, err := tea.Decrypt(body.Rest(), key)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(plain, []byte("encrypted.cmd")) || !bytes.HasSuffix(plain, []byte{0, 0, 0, 7, 1, 2, 3}) {
				t.Fatalf("decrypted request does not contain command/payload: %x", plain)
			}
		}
	}
}

func makeResponse(t *testing.T, protocol uint32, encryptType EncryptType, key []byte, sequence int32, retCode int32, command, extra string, payload []byte, compressed bool) []byte {
	t.Helper()
	return makeResponseWire(t, protocol, encryptType, key, sequence, retCode, command, extra, payload, compressed, true)
}

func makeResponseWire(t *testing.T, protocol uint32, encryptType EncryptType, key []byte, sequence int32, retCode int32, command, extra string, payload []byte, compressed, compressPayload bool) []byte {
	t.Helper()
	wirePayload := payload
	if compressed && compressPayload {
		var b bytes.Buffer
		zw := zlib.NewWriter(&b)
		if _, err := zw.Write(payload); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		wirePayload = b.Bytes()
	}
	var plain binaryio.Writer
	if err := plain.Barrier(binaryio.U32Include, 0, func(head *binaryio.Writer) error {
		head.U32(uint32(sequence))
		head.I32(retCode)
		if err := head.WriteString(extra, binaryio.U32Include); err != nil {
			return err
		}
		if err := head.WriteString(command, binaryio.U32Include); err != nil {
			return err
		}
		if err := head.WriteBytes([]byte{9, 8}, binaryio.U32Include); err != nil {
			return err
		}
		if compressed {
			head.I32(1)
		} else {
			head.I32(0)
		}
		return head.WriteBytes(nil, binaryio.U32)
	}); err != nil {
		t.Fatal(err)
	}
	if err := plain.WriteBytes(wirePayload, binaryio.U32Include); err != nil {
		t.Fatal(err)
	}
	encrypted := append([]byte(nil), plain.Bytes()...)
	var err error
	switch encryptType {
	case EncryptNone:
	case EncryptWithD2Key:
		encrypted, err = tea.Encrypt(encrypted, key)
	case EncryptWithEmptyKey:
		encrypted, err = tea.Encrypt(encrypted, make([]byte, 16))
	}
	if err != nil {
		t.Fatal(err)
	}
	var packet binaryio.Writer
	packet.U32(protocol)
	packet.U8(byte(encryptType))
	packet.U8(0)
	if err := packet.WriteString("123456", binaryio.U32Include); err != nil {
		t.Fatal(err)
	}
	_, _ = packet.Write(encrypted)
	return append([]byte(nil), packet.Bytes()...)
}

func TestDecodeResponseMatrix(t *testing.T) {
	p := testParameters()
	for _, protocol := range []uint32{12, 13} {
		for _, encryptType := range []EncryptType{EncryptNone, EncryptWithD2Key, EncryptWithEmptyKey} {
			for _, compressed := range []bool{false, true} {
				packet := makeResponse(t, protocol, encryptType, p.D2Key, 0x1020304, 0, "test.response", "", []byte("response payload"), compressed)
				got, err := Decode(packet, p.D2Key)
				if err != nil {
					t.Fatalf("protocol=%d flag=%d compressed=%v: %v", protocol, encryptType, compressed, err)
				}
				if got.Sequence != 0x1020304 || got.Command != "test.response" || string(got.Response) != "response payload" || got.Extra != nil {
					t.Fatalf("unexpected response: %#v", got)
				}
				framed := append([]byte{0, 0, 0, 0}, packet...)
				binaryio.NewReader(framed).U32()
				framed[0] = byte(len(framed) >> 24)
				framed[1] = byte(len(framed) >> 16)
				framed[2] = byte(len(framed) >> 8)
				framed[3] = byte(len(framed))
				fromFrame, err := DecodeFrame(framed, p.D2Key)
				if err != nil || !bytes.Equal(fromFrame.Response, got.Response) {
					t.Fatalf("DecodeFrame: %#v, %v", fromFrame, err)
				}
			}
		}
	}
}

func TestDecodeErrorResponseAndMalformedInput(t *testing.T) {
	p := testParameters()
	packet := makeResponse(t, 12, EncryptNone, p.D2Key, 7, 1009, "failed.cmd", "denied", nil, false)
	response, err := Decode(packet, p.D2Key)
	if err != nil {
		t.Fatal(err)
	}
	if response.Extra == nil || *response.Extra != "denied" || response.RetCode != 1009 {
		t.Fatalf("error metadata lost: %#v", response)
	}
	if _, err := Decode([]byte{0, 0, 0, 99}, nil); !errors.Is(err, ErrUnknownProtocol) {
		t.Fatalf("unknown protocol: %v", err)
	}
	badFlag := append([]byte(nil), packet...)
	badFlag[4] = 9
	if _, err := Decode(badFlag, p.D2Key); !errors.Is(err, ErrUnknownAuthFlag) {
		t.Fatalf("unknown flag: %v", err)
	}
	badCompression := makeResponseWire(t, 12, EncryptNone, p.D2Key, 1, 0, "bad.zip", "", []byte("not zlib"), true, false)
	if _, err := Decode(badCompression, p.D2Key); err == nil {
		t.Fatal("accepted invalid zlib payload")
	}
	encrypted := makeResponse(t, 12, EncryptWithD2Key, p.D2Key, 1, 0, "cmd", "", []byte("data"), false)
	if _, err := Decode(encrypted, make([]byte, 16)); err == nil {
		t.Fatal("accepted incorrect D2 key")
	}
	for _, frame := range [][]byte{nil, {0, 0, 0, 4}, {0, 0, 0, 5, 0}} {
		if _, err := DecodeFrame(frame, nil); !errors.Is(err, ErrInvalidFrame) {
			t.Fatalf("invalid frame %x: %v", frame, err)
		}
	}
}

func compressedOversizePayload(t *testing.T, size int) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zlib.NewWriter(&b)
	chunk := make([]byte, 1<<20)
	for written := 0; written < size; {
		n := min(len(chunk), size-written)
		if _, err := zw.Write(chunk[:n]); err != nil {
			t.Fatal(err)
		}
		written += n
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDecodeRejectsOversizedInflatedPayload(t *testing.T) {
	p := testParameters()
	packet := makeResponseWire(t, 12, EncryptNone, p.D2Key, 1, 0, "bomb", "", compressedOversizePayload(t, MaxInflatedPayload+1), true, false)
	if _, err := Decode(packet, p.D2Key); !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("error = %v, want ErrPayloadTooLarge", err)
	}
}

func TestEncodeRejectsInvalidModesAndKeys(t *testing.T) {
	p := testParameters()
	if _, err := Encode(p, PacketRequest{RequestType: 99}); err == nil {
		t.Fatal("accepted invalid request type")
	}
	if _, err := Encode(p, PacketRequest{RequestType: RequestSimple, EncryptType: 99}); !errors.Is(err, ErrUnknownAuthFlag) {
		t.Fatalf("invalid encrypt type: %v", err)
	}
	p.D2Key = nil
	if _, err := Encode(p, PacketRequest{RequestType: RequestSimple, EncryptType: EncryptWithD2Key}); !errors.Is(err, tea.ErrInvalidKey) {
		t.Fatalf("invalid key: %v", err)
	}
}

func TestGenerateTrace(t *testing.T) {
	pattern := regexp.MustCompile(`^00-[1234567890abcdef]{32}-[1234567890abcdef]{16}-01$`)
	first, err := GenerateTrace()
	if err != nil {
		t.Fatal(err)
	}
	second, err := GenerateTrace()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 55 || !pattern.MatchString(first) {
		t.Fatalf("invalid trace %q", first)
	}
	if first == second {
		t.Fatal("trace generator returned identical values")
	}
}
