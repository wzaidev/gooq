package tlv

import (
	"bytes"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/crypto/aesgcm"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func testNTLoginParams() NTLoginParams {
	return NTLoginParams{
		UIN: 12345, DeviceType: "dt", DeviceName: "dev", Platform: 3, GUID: []byte{0, 1},
		Version: "v", AppID: 1, AppName: "a", QUA: "q", Cookie: "cookie",
		SessionTicket: []byte{0xaa}, SessionKey: sequence(16), IV: sequence(12)[0:12],
	}
}

func TestNTLoginCommonByteGolden(t *testing.T) {
	got, err := BuildNTLoginCommon(testNTLoginParams(), []byte{0xa1, 0xa2})
	requireGolden(t, got, err, `
		0a35
		0a07 0a05 3132333435
		120f 0a02 6474 1203 646576 1803 2202 0001
		1a0b 0a01 76 1001 1a01 61 2a01 71
		2a08 0a06 636f6f6b6965
		3a02 0801
		1202 a1a2`)
}

func TestNTLoginBodyByteGoldensAndValidation(t *testing.T) {
	got, err := BuildNTEasyLoginBody([]byte{0xaa, 0xbb})
	requireGolden(t, got, err, `0a02 aabb`)
	got, err = BuildNTUnusualEasyLoginBody([]byte{0xaa, 0xbb})
	requireGolden(t, got, err, `0a02 aabb 1200`)
	for _, build := range []func([]byte) ([]byte, error){BuildNTEasyLoginBody, BuildNTUnusualEasyLoginBody} {
		if _, err := build(nil); !errors.Is(err, ErrA1NotInitialized) || err.Error() != "A1 is not initialized" {
			t.Fatalf("empty A1 error = %v", err)
		}
	}
}

func TestNTLoginForwardByteGolden(t *testing.T) {
	params := testNTLoginParams()
	params.IV = []byte{0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b}
	got, err := BuildNTLogin(params, []byte{0xa1, 0xa2})
	requireGolden(t, got, err, `
		0a01 aa 1a57 101112131415161718191a1b
		ce1b09a8054a87dd24e968e7c82de95a4eae77e3538273bca7c929107d0e1baca4c9202580c7d11d928addc2dcb33e74e2d19411fbcbbafa69b48f902315d5404491d7f61c16a7b628fb62
		2001 2a00`)
}

func TestNTLoginRequiredSessionErrors(t *testing.T) {
	params := testNTLoginParams()
	params.SessionTicket = nil
	if _, err := BuildNTLogin(params, nil); !errors.Is(err, ErrNTLoginSessionTicketNotInitialized) || err.Error() != "NTLogin session ticket is not initialized" {
		t.Fatalf("ticket error = %v", err)
	}
	params.SessionTicket = []byte{}
	params.SessionKey = nil
	if _, err := BuildNTLogin(params, nil); !errors.Is(err, ErrNTLoginSessionKeyNotInitialized) || err.Error() != "NTLogin session key is not initialized" {
		t.Fatalf("key error = %v", err)
	}
	if _, err := ParseNTLogin(nil, nil); !errors.Is(err, ErrNTLoginSessionKeyNotInitialized) {
		t.Fatalf("parse key error = %v", err)
	}
}

func makeNTForward(t *testing.T, plain, key, ticket, iv []byte) []byte {
	t.Helper()
	encrypted, err := aesgcm.EncryptWithIV(plain, key, iv)
	if err != nil {
		t.Fatal(err)
	}
	forward, err := wire.Marshal(acidifyschemas.LoginNTLoginForwardRequestSchema, wire.Message{
		"sessionTicket": ticket, "buffer": encrypted, "type": uint32(1),
	})
	if err != nil {
		t.Fatal(err)
	}
	return forward
}

func TestParseNTLoginAndMalformedResponses(t *testing.T) {
	params := testNTLoginParams()
	common, err := BuildNTLoginCommon(params, []byte{0xa1})
	if err != nil {
		t.Fatal(err)
	}
	iv := sequence(12)
	forward := makeNTForward(t, common, params.SessionKey, params.SessionTicket, iv)
	parsed, err := ParseNTLogin(forward, params.SessionKey)
	if err != nil || parsed.Cookie != "cookie" {
		t.Fatalf("ParseNTLogin = %+v, %v", parsed, err)
	}
	if _, err := ParseNTLogin([]byte{0x1a, 2, 1}, params.SessionKey); err == nil {
		t.Fatal("expected malformed forward protobuf error")
	}
	if _, err := ParseNTLogin(nil, params.SessionKey); !errors.Is(err, aesgcm.ErrShortEnvelope) {
		t.Fatalf("missing buffer error = %v", err)
	}
	tampered := append([]byte(nil), forward...)
	tampered[len(tampered)-3] ^= 1
	if _, err := ParseNTLogin(tampered, params.SessionKey); err == nil {
		t.Fatal("expected AES-GCM authentication error")
	}
	malformedCommon := makeNTForward(t, []byte{0x12, 2, 1}, params.SessionKey, nil, iv)
	if _, err := ParseNTLogin(malformedCommon, params.SessionKey); err == nil {
		t.Fatal("expected malformed common protobuf error")
	}
}

func ntTestCommon(t *testing.T, errorInfo wire.Message, bodySchema *wire.Schema, body wire.Message) wire.Message {
	t.Helper()
	encodedBody, err := wire.Marshal(bodySchema, body)
	if err != nil {
		t.Fatal(err)
	}
	head := wire.Message{}
	if errorInfo != nil {
		head["errorInfo"] = errorInfo
	}
	common, err := wire.Marshal(acidifyschemas.LoginNTLoginCommonSchema, wire.Message{"head": head, "body": encodedBody})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := wire.Unmarshal(acidifyschemas.LoginNTLoginCommonSchema, common)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestParseNTEasyLoginResults(t *testing.T) {
	tickets := wire.Message{"a1": []byte{1}, "a2": []byte{2}, "d2": []byte{3}, "d2Key": []byte{4}}
	common := ntTestCommon(t, nil, acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, wire.Message{"tickets": tickets})
	got, err := ParseNTEasyLogin(common)
	if err != nil || got.Kind != NTLoginSuccess || !bytes.Equal(got.Tickets.A1, []byte{1}) ||
		!bytes.Equal(got.Tickets.A2, []byte{2}) || !bytes.Equal(got.Tickets.D2, []byte{3}) || !bytes.Equal(got.Tickets.D2Key, []byte{4}) {
		t.Fatalf("success = %+v, %v", got, err)
	}

	errorInfo := wire.Message{"errCode": NTLoginUnusualDevice, "strTipsTitle": "title", "strTipsContent": "content"}
	common = ntTestCommon(t, errorInfo, acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, wire.Message{
		"secProtect": wire.Message{"unusualDeviceCheckSig": []byte{0xaa}},
	})
	got, err = ParseNTEasyLogin(common)
	if err != nil || got.Kind != NTLoginUnusual || !bytes.Equal(got.UnusualSig, []byte{0xaa}) {
		t.Fatalf("unusual = %+v, %v", got, err)
	}

	common = ntTestCommon(t, errorInfo, acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, wire.Message{})
	got, err = ParseNTEasyLogin(common)
	if err != nil || got.Kind != NTLoginFailure || got.Error.ErrCode != NTLoginUnusualDevice ||
		got.Error.TipsTitle != "title" || got.Error.TipsContent != "content" {
		t.Fatalf("failure = %+v, %v", got, err)
	}

	malformed := wire.Message{"body": []byte{0x0a, 2, 1}}
	if _, err := ParseNTEasyLogin(malformed); err == nil {
		t.Fatal("expected malformed easy-login body error")
	}
}

func TestParseNTUnusualEasyLoginResults(t *testing.T) {
	common := ntTestCommon(t, nil, acidifyschemas.LoginNTLoginEasyLoginUnusualDeviceRspBodySchema, wire.Message{
		"tickets": wire.Message{"a1": []byte{1}},
	})
	got, err := ParseNTUnusualEasyLogin(common)
	if err != nil || got.Kind != NTLoginSuccess || !bytes.Equal(got.Tickets.A1, []byte{1}) {
		t.Fatalf("success = %+v, %v", got, err)
	}
	common = ntTestCommon(t, wire.Message{"errCode": uint64(9)}, acidifyschemas.LoginNTLoginEasyLoginUnusualDeviceRspBodySchema, wire.Message{})
	got, err = ParseNTUnusualEasyLogin(common)
	if err != nil || got.Kind != NTLoginFailure || got.Error.ErrCode != 9 {
		t.Fatalf("failure = %+v, %v", got, err)
	}
	if _, err := ParseNTUnusualEasyLogin(wire.Message{"body": []byte{0x0a, 2, 1}}); err == nil {
		t.Fatal("expected malformed unusual-login body error")
	}
}
