package tlv

import (
	"bytes"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/crypto/aesgcm"
	"github.com/wzaidev/gooq/crypto/ecdh"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func fixedKeyExchange(t *testing.T) *KeyExchange {
	t.Helper()
	keyPair, err := ecdh.FromSecret(ecdh.Prime256V1, []byte{0, 0, 0, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	exchange, err := NewKeyExchangeWithKeyPair(keyPair)
	if err != nil {
		t.Fatal(err)
	}
	return exchange
}

func testKeyExchangeParams() KeyExchangeParams {
	return KeyExchangeParams{
		UIN: 12345, GUID: []byte{0, 1}, Timestamp: 0x01020304,
		SecretIV: sequence(12), VerifyHashIV: []byte{0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b},
	}
}

func TestKeyExchangeRequestByteGolden(t *testing.T) {
	got, err := fixedKeyExchange(t).Build(testKeyExchangeParams())
	requireGolden(t, got, err, `
		0a41 046b17d1f2e12c4247f8bce6e563a440f277037d812deb33a0f4a13945d898c296
		     4fe342e2fe1a7f9b8ee7eb4a7c0f9e162bce33576b315ececbb6406837bf51f5
		1001
		1a27 000102030405060708090a0b
		     8b848f9009d6f0051d11ab9c596c8404047ff5a171d87fdce20d76
		20 84868808
		2a3c 101112131415161718191a1b
		     2059cb4b912082aaf4937b673413fa1f844d67f946f6eecde1c8124930f285c950a161a84afb198c10f530936c144cad`)
}

func TestKeyExchangeRejectsInvalidInputs(t *testing.T) {
	params := testKeyExchangeParams()
	params.SecretIV = []byte{1}
	if _, err := fixedKeyExchange(t).Build(params); !errors.Is(err, aesgcm.ErrInvalidIV) {
		t.Fatalf("secret IV error = %v", err)
	}
	params = testKeyExchangeParams()
	params.VerifyHashIV = []byte{1}
	if _, err := fixedKeyExchange(t).Build(params); !errors.Is(err, aesgcm.ErrInvalidIV) {
		t.Fatalf("verify IV error = %v", err)
	}
	wrongCurve, err := ecdh.FromSecret(ecdh.Secp192K1, []byte{0, 0, 0, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewKeyExchangeWithKeyPair(wrongCurve); err == nil {
		t.Fatal("expected wrong-curve error")
	}
	if _, err := NewKeyExchangeWithKeyPair(nil); err == nil {
		t.Fatal("expected nil-key error")
	}
}

func makeKeyExchangeResponse(t *testing.T, exchange *KeyExchange, plain, iv []byte) []byte {
	t.Helper()
	shared, err := exchange.keyPair.KeyExchange(keyExchangeServerPublic, false)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := aesgcm.EncryptWithIV(plain, shared, iv)
	if err != nil {
		t.Fatal(err)
	}
	response, err := wire.Marshal(acidifyschemas.LoginKeyExchangeResponseSchema, wire.Message{
		"secret": secret, "publicKey": keyExchangeServerPublic,
	})
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func TestParseKeyExchangeResponse(t *testing.T) {
	exchange := fixedKeyExchange(t)
	plain := goldenBytes(t, `0a02 1122 1202 aabb 1863`)
	response := makeKeyExchangeResponse(t, exchange, plain, sequence(12))
	got, err := exchange.Parse(response)
	if err != nil || !bytes.Equal(got.SessionKey, []byte{0x11, 0x22}) ||
		!bytes.Equal(got.SessionTicket, []byte{0xaa, 0xbb}) || got.Expiration != 99 {
		t.Fatalf("Parse = %+v, %v", got, err)
	}
}

func TestParseKeyExchangeMalformedResponses(t *testing.T) {
	exchange := fixedKeyExchange(t)
	if _, err := exchange.Parse([]byte{0x0a, 2, 1}); err == nil {
		t.Fatal("expected malformed response protobuf error")
	}
	if _, err := exchange.Parse(nil); !errors.Is(err, ecdh.ErrLengthMismatch) {
		t.Fatalf("missing public key error = %v", err)
	}

	valid := makeKeyExchangeResponse(t, exchange, goldenBytes(t, `0a01 01`), sequence(12))
	tampered := append([]byte(nil), valid...)
	// The encrypted response secret starts after 0a2c (44-byte envelope).
	tampered[3] ^= 1
	if _, err := exchange.Parse(tampered); err == nil {
		t.Fatal("expected AES-GCM authentication error")
	}
	malformedSecret := makeKeyExchangeResponse(t, exchange, []byte{0x0a, 2, 1}, sequence(12))
	if _, err := exchange.Parse(malformedSecret); err == nil {
		t.Fatal("expected malformed decrypted secret error")
	}
}
