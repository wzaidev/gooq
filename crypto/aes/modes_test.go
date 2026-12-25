package aes

import (
	"bytes"
	stdaes "crypto/aes"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
)

var nistPlaintext = "6bc1bee22e409f96e93d7e117393172a" +
	"ae2d8a571e03ac9c9eb76fac45af8e51" +
	"30c81c46a35ce411e5fbc1191a0a52ef" +
	"f69f2445df4f9b17ad2b417be66c3710"

func TestECBFIPS197KnownAnswers(t *testing.T) {
	plaintext := fromHex(t, "00112233445566778899aabbccddeeff")
	for _, test := range []struct {
		key        string
		ciphertext string
	}{
		{"000102030405060708090a0b0c0d0e0f", "69c4e0d86a7b0430d8cdb78070b4c55a"},
		{"000102030405060708090a0b0c0d0e0f1011121314151617", "dda97ca4864cdfe06eaf70a0ec0d7191"},
		{"000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f", "8ea2b7ca516745bfeafc49904b496089"},
	} {
		ecb, err := NewECB(fromHex(t, test.key), PaddingNone)
		if err != nil {
			t.Fatal(err)
		}
		ciphertext, err := ecb.Encrypt(plaintext)
		if err != nil {
			t.Fatal(err)
		}
		if hex.EncodeToString(ciphertext) != test.ciphertext {
			t.Fatalf("ciphertext=%x, want %s", ciphertext, test.ciphertext)
		}
		decrypted, err := ecb.Decrypt(ciphertext)
		if err != nil || !bytes.Equal(decrypted, plaintext) {
			t.Fatalf("decrypt=%x, %v", decrypted, err)
		}
	}
}

func TestCBCNISTSP80038A(t *testing.T) {
	key := fromHex(t, "2b7e151628aed2a6abf7158809cf4f3c")
	iv := fromHex(t, "000102030405060708090a0b0c0d0e0f")
	want := fromHex(t, "7649abac8119b246cee98e9b12e9197d"+
		"5086cb9b507219ee95db113a917678b2"+
		"73bed6b8e3c1743b7116e69e22229516"+
		"3ff1caa1681fac09120eca307586e1a7")
	cbc, err := NewCBC(key, iv, PaddingNone)
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, err := cbc.Encrypt(fromHex(t, nistPlaintext))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ciphertext, want) {
		t.Fatalf("CBC ciphertext\n got %x\nwant %x", ciphertext, want)
	}
	plaintext, err := cbc.Decrypt(want)
	if err != nil || hex.EncodeToString(plaintext) != nistPlaintext {
		t.Fatalf("CBC plaintext=%x, %v", plaintext, err)
	}

	// Operations restart at the stored IV, and ResetIV affects subsequent calls.
	again, err := cbc.Encrypt(fromHex(t, nistPlaintext))
	if err != nil || !bytes.Equal(again, want) {
		t.Fatalf("CBC IV was mutated: %x, %v", again, err)
	}
	if err := cbc.ResetIV(make([]byte, 15)); err == nil {
		t.Fatal("accepted short reset IV")
	}
}

func TestCTRNISTSP80038AAndStatefulChunks(t *testing.T) {
	key := fromHex(t, "2b7e151628aed2a6abf7158809cf4f3c")
	counter := fromHex(t, "f0f1f2f3f4f5f6f7f8f9fafbfcfdfeff")
	want := fromHex(t, "874d6191b620e3261bef6864990db6ce"+
		"9806f66b7970fdff8617187bb9fffdff"+
		"5ae4df3edbd5d35e5b4f09020db03eab"+
		"1e031dda2fbe03d1792170a0f3009cee")
	plaintext := fromHex(t, nistPlaintext)
	ctr, err := NewCTR(key, counter)
	if err != nil {
		t.Fatal(err)
	}
	ciphertext := ctr.Encrypt(plaintext)
	if !bytes.Equal(ciphertext, want) {
		t.Fatalf("CTR ciphertext\n got %x\nwant %x", ciphertext, want)
	}

	for _, split := range []int{0, 1, 15, 16, 17, 31, 32, 33, 63, 64} {
		streamed, err := NewCTR(key, counter)
		if err != nil {
			t.Fatal(err)
		}
		got := append(streamed.Encrypt(plaintext[:split]), streamed.Encrypt(plaintext[split:])...)
		if !bytes.Equal(got, want) {
			t.Fatalf("stateful CTR split %d=%x", split, got)
		}
	}
	decrypt, _ := NewCTR(key, counter)
	decrypted := append(decrypt.Decrypt(want[:7]), decrypt.Decrypt(want[7:])...)
	if !bytes.Equal(decrypted, plaintext) {
		t.Fatalf("stateful CTR decrypt=%x", decrypted)
	}
	if err := decrypt.ResetCounter(counter); err != nil {
		t.Fatal(err)
	}
	if got := decrypt.Encrypt(plaintext); !bytes.Equal(got, want) {
		t.Fatalf("CTR after reset=%x", got)
	}
}

func TestCTRLow32BitCounterWrap(t *testing.T) {
	key := fromHex(t, "000102030405060708090a0b0c0d0e0f")
	initial := fromHex(t, "00112233445566778899aabbffffffff")
	ctr, err := NewCTR(key, initial)
	if err != nil {
		t.Fatal(err)
	}
	got := ctr.Encrypt(make([]byte, 32))

	// Independent standard-AES oracle: the first counter wraps only its low word.
	block, err := stdaes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	second := append([]byte(nil), initial...)
	clear(second[12:])
	want := make([]byte, 32)
	block.Encrypt(want[:16], initial)
	block.Encrypt(want[16:], second)
	if !bytes.Equal(got, want) {
		t.Fatalf("wrapped CTR\n got %x\nwant %x", got, want)
	}
}

func TestPaddingRoundTripsECBandCBC(t *testing.T) {
	key := fromHex(t, "2b7e151628aed2a6abf7158809cf4f3c")
	iv := fromHex(t, "000102030405060708090a0b0c0d0e0f")
	for _, scheme := range []PaddingScheme{PaddingNone, PaddingPKCS7, PaddingZeros, PaddingISO7816} {
		for _, size := range []int{0, 1, 15, 16, 17, 31, 32, 33} {
			if scheme == PaddingNone && size%16 != 0 {
				continue
			}
			t.Run(fmt.Sprintf("scheme_%d_size_%d", scheme, size), func(t *testing.T) {
				plaintext := make([]byte, size)
				for i := range plaintext {
					plaintext[i] = byte(i*37 + 1)
				}
				ecb, _ := NewECB(key, scheme)
				cbc, _ := NewCBC(key, iv, scheme)
				for _, mode := range []struct {
					name string
					enc  func([]byte) ([]byte, error)
					dec  func([]byte) ([]byte, error)
				}{{"ECB", ecb.Encrypt, ecb.Decrypt}, {"CBC", cbc.Encrypt, cbc.Decrypt}} {
					ciphertext, err := mode.enc(plaintext)
					if err != nil {
						t.Fatalf("%s encrypt: %v", mode.name, err)
					}
					wantLen := size
					if scheme != PaddingNone {
						wantLen = (size/16 + 1) * 16
					}
					if len(ciphertext) != wantLen {
						t.Fatalf("%s ciphertext len=%d, want %d", mode.name, len(ciphertext), wantLen)
					}
					decrypted, err := mode.dec(ciphertext)
					if err != nil || !bytes.Equal(decrypted, plaintext) {
						t.Fatalf("%s decrypt=%x, %v; want %x", mode.name, decrypted, err, plaintext)
					}
				}
			})
		}
	}
}

func TestPaddingValidationAndZeroSemantics(t *testing.T) {
	buffer := make([]byte, 32)
	copy(buffer, []byte("sixteen-byte-msg"))
	for _, test := range []struct {
		scheme PaddingScheme
		want   []byte
	}{
		{PaddingPKCS7, bytes.Repeat([]byte{16}, 16)},
		{PaddingZeros, make([]byte, 16)},
		{PaddingISO7816, append([]byte{0x80}, make([]byte, 15)...)},
	} {
		n, err := ApplyPadding(buffer, 16, test.scheme)
		if err != nil || n != 32 || !bytes.Equal(buffer[16:n], test.want) {
			t.Fatalf("scheme %d n=%d padding=%x err=%v", test.scheme, n, buffer[16:n], err)
		}
		unpadded, err := RemovePadding(buffer, n, test.scheme)
		if err != nil || unpadded != 16 {
			t.Fatalf("scheme %d unpadded=%d err=%v", test.scheme, unpadded, err)
		}
	}
	if _, err := ApplyPadding(make([]byte, 16), 16, PaddingPKCS7); !errors.Is(err, ErrPaddingBufferSmall) {
		t.Fatalf("small padding buffer error=%v", err)
	}
	if _, err := ApplyPadding(make([]byte, 15), 15, PaddingNone); !errors.Is(err, ErrUnalignedNoPadding) {
		t.Fatalf("unaligned no-padding error=%v", err)
	}
	if _, err := RemovePadding(make([]byte, 16), 15, PaddingPKCS7); !errors.Is(err, ErrInvalidPaddedLen) {
		t.Fatalf("invalid padded length error=%v", err)
	}
	for _, last := range []byte{0, 17} {
		invalid := make([]byte, 16)
		invalid[15] = last
		if _, err := RemovePadding(invalid, 16, PaddingPKCS7); !errors.Is(err, ErrInvalidPKCS7) {
			t.Fatalf("PKCS7 last=%d error=%v", last, err)
		}
	}
	invalid := make([]byte, 16)
	invalid[15] = 1
	if _, err := RemovePadding(invalid, 16, PaddingISO7816); !errors.Is(err, ErrInvalidISO7816) {
		t.Fatalf("ISO7816 error=%v", err)
	}

	key := make([]byte, 16)
	ecb, _ := NewECB(key, PaddingZeros)
	ciphertext, err := ecb.Encrypt([]byte("trailing-zero\x00"))
	if err != nil {
		t.Fatal(err)
	}
	decrypted, err := ecb.Decrypt(ciphertext)
	if err != nil {
		t.Fatal(err)
	}
	if string(decrypted) != "trailing-zero" {
		t.Fatalf("zero padding preserved plaintext trailing zero: %q", decrypted)
	}
}

func TestModeLengthAndNonceValidation(t *testing.T) {
	key := make([]byte, 16)
	iv := make([]byte, 16)
	ecbNone, _ := NewECB(key, PaddingNone)
	if _, err := ecbNone.Encrypt([]byte{1}); !errors.Is(err, ErrUnalignedNoPadding) {
		t.Fatalf("ECB no-padding encrypt error=%v", err)
	}
	if _, err := ecbNone.Decrypt(make([]byte, 15)); !errors.Is(err, ErrInvalidECBLength) {
		t.Fatalf("ECB ciphertext length error=%v", err)
	}
	cbc, _ := NewCBC(key, iv)
	if _, err := cbc.Decrypt(make([]byte, 15)); !errors.Is(err, ErrInvalidCBCLength) {
		t.Fatalf("CBC ciphertext length error=%v", err)
	}
	if _, err := NewCBC(key, make([]byte, 15)); !errors.Is(err, ErrInvalidCBCIV) {
		t.Fatalf("CBC IV error=%v", err)
	}
	if _, err := NewCTR(key, make([]byte, 17)); !errors.Is(err, ErrInvalidCTRNonce) {
		t.Fatalf("CTR nonce error=%v", err)
	}
	ctr, _ := NewCTR(key, nil)
	if err := ctr.ResetCounter(make([]byte, 17)); err == nil {
		t.Fatal("accepted oversized reset nonce")
	}
	if _, err := NewECB(key, PaddingScheme(255)); !errors.Is(err, ErrInvalidPadding) {
		t.Fatalf("padding error=%v", err)
	}
}
