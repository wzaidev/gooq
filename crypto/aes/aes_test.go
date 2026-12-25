package aes

import (
	"bytes"
	"errors"
	"testing"
)

func TestBase64RFC4648AndSourceCompatibility(t *testing.T) {
	tests := []struct {
		plain   string
		encoded string
	}{
		{"", ""},
		{"f", "Zg=="},
		{"fo", "Zm8="},
		{"foo", "Zm9v"},
		{"foob", "Zm9vYg=="},
		{"fooba", "Zm9vYmE="},
		{"foobar", "Zm9vYmFy"},
	}
	for _, test := range tests {
		if got := BytesToBase64([]byte(test.plain)); got != test.encoded {
			t.Errorf("BytesToBase64(%q)=%q, want %q", test.plain, got, test.encoded)
		}
		if test.encoded == "" {
			if _, err := Base64ToBytes(""); err == nil || err.Error() != "Invalid base64 string" {
				t.Errorf("empty decode error=%v", err)
			}
			continue
		}
		decoded, err := Base64ToBytes(test.encoded)
		if err != nil || string(decoded) != test.plain {
			t.Errorf("Base64ToBytes(%q)=%q, %v", test.encoded, decoded, err)
		}
	}
	for _, invalid := range []string{"A", "AAA", "====", "A===", "!g=="} {
		if _, err := Base64ToBytes(invalid); err == nil {
			t.Errorf("accepted invalid Base64 %q", invalid)
		}
	}
	// These deliberately exercise the source decoder's permissive C/D quartet
	// behavior rather than substituting encoding/base64's stricter decoder.
	for encoded, want := range map[string][]byte{
		"Zg?=": {'f', 0},
		"Zg=?": {'f', 0},
	} {
		got, err := Base64ToBytes(encoded)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("source-compatible decode %q=%x, %v; want %x", encoded, got, err, want)
		}
	}
}

func TestStringHelpersAllModes(t *testing.T) {
	key := fromHex(t, "000102030405060708090a0b0c0d0e0f")
	iv := fromHex(t, "101112131415161718191a1b1c1d1e1f")
	const plaintext = "Acidify UTF-8: 你好, 世界 🌍"
	for _, mode := range []Mode{ModeECB, ModeCBC, ModeCTR, ModeGCM} {
		ciphertext, err := EncryptString(mode, plaintext, key, iv)
		if err != nil {
			t.Fatalf("mode %d encrypt: %v", mode, err)
		}
		decrypted, err := DecryptToString(mode, ciphertext, key, iv)
		if err != nil || decrypted != plaintext {
			t.Fatalf("mode %d decrypt=%q, %v", mode, decrypted, err)
		}
	}
	if _, err := EncryptString(ModeCBC, plaintext, key, make([]byte, 12)); err == nil || err.Error() != "CBC mode requires 16-byte IV" {
		t.Fatalf("CBC string IV error=%v", err)
	}
	if _, err := DecryptToString(ModeGCM, make([]byte, 15), key, iv); err == nil || err.Error() != "GCM ciphertext too short" {
		t.Fatalf("short GCM string error=%v", err)
	}
	if _, err := EncryptString(Mode(99), plaintext, key, iv); !errors.Is(err, ErrUnknownMode) {
		t.Fatalf("unknown mode error=%v", err)
	}
}

func TestConvenienceFactoriesAndRandomHelpers(t *testing.T) {
	for _, size := range []KeySize{AES128, AES192, AES256} {
		key, err := GenerateKey(size)
		if err != nil || len(key) != size.Bytes() {
			t.Fatalf("GenerateKey(%d) len=%d err=%v", size, len(key), err)
		}
	}
	if _, err := GenerateKey(KeySize(15)); !errors.Is(err, ErrInvalidKeySize) {
		t.Fatalf("invalid generated key size error=%v", err)
	}
	for _, size := range []int{0, 1, 12, 16, 60} {
		iv, err := GenerateRandomIV(size)
		if err != nil || len(iv) != size {
			t.Fatalf("GenerateRandomIV(%d) len=%d err=%v", size, len(iv), err)
		}
	}
	if iv, err := GenerateRandomIV(); err != nil || len(iv) != 16 {
		t.Fatalf("default IV len=%d err=%v", len(iv), err)
	}

	key := make([]byte, 16)
	iv := make([]byte, 16)
	plaintext := []byte("factory and convenience helpers")
	cbcCiphertext, generatedIV, err := AESCBCEncryptWithIV(key, plaintext)
	if err != nil || len(generatedIV) != 16 {
		t.Fatalf("AESCBCEncryptWithIV IV=%x err=%v", generatedIV, err)
	}
	cbc, _ := NewCBC(key, generatedIV)
	decrypted, err := cbc.Decrypt(cbcCiphertext)
	if err != nil || !bytes.Equal(decrypted, plaintext) {
		t.Fatalf("automatic-IV CBC decrypt=%x, %v", decrypted, err)
	}
	ctrCiphertext, err := AESCTREncrypt(key, plaintext, iv)
	if err != nil {
		t.Fatal(err)
	}
	ctrPlaintext, err := AESCTRDecrypt(key, ctrCiphertext, iv)
	if err != nil || !bytes.Equal(ctrPlaintext, plaintext) {
		t.Fatalf("CTR helpers plaintext=%x, %v", ctrPlaintext, err)
	}

	created, err := CreateCipher(ModeECB, key, PaddingNone)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := created.(*ECB); !ok {
		t.Fatalf("CreateCipher ECB type=%T", created)
	}
	created, err = CreateCipher(ModeCBC, key, iv, PaddingNone)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := created.(*CBC); !ok {
		t.Fatalf("CreateCipher CBC type=%T", created)
	}
	created, err = CreateCipher(ModeCTR, key, iv)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := created.(*CTR); !ok {
		t.Fatalf("CreateCipher CTR type=%T", created)
	}
	created, err = CreateCipher(ModeGCM, key, Tag96)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := created.(*GCM); !ok {
		t.Fatalf("CreateCipher GCM type=%T", created)
	}
}
