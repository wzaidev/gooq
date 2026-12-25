package tea

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestRoundTripLengths(t *testing.T) {
	key := []byte("0123456789abcdef")
	for n := 0; n < 160; n++ {
		in := make([]byte, n)
		for i := range in {
			in[i] = byte(i*31 + n)
		}
		enc, err := encrypt(in, key, []byte{0x12, 0x34, 0x56, 0x78, 0x90, 0xab, 0xcd, 0xef})
		if err != nil {
			t.Fatal(err)
		}
		if len(enc) != CipherLength(n) {
			t.Fatalf("n=%d enc=%d want=%d", n, len(enc), CipherLength(n))
		}
		out, err := Decrypt(enc, key)
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if !bytes.Equal(in, out) {
			t.Fatalf("n=%d: %x != %x", n, in, out)
		}
	}
}

func TestCipherPrimitive(t *testing.T) {
	key := []byte("0123456789abcdef")
	block := []byte{0, 1, 2, 3, 4, 5, 6, 7}
	original := append([]byte(nil), block...)
	encipher(block, key)
	decipher(block, key)
	if !bytes.Equal(block, original) {
		t.Fatalf("primitive %x", block)
	}
}

func TestKnownCiphertext(t *testing.T) {
	key := []byte("0123456789abcdef")
	input := []byte{1}
	enc, err := encrypt(input, key, []byte{0x12, 0x34, 0x56, 0x78, 0x90, 0xab, 0xcd, 0xef})
	if err != nil {
		t.Fatal(err)
	}
	want, _ := hex.DecodeString("e30596c07dcce4371f1e55f2f645b7ae")
	if !bytes.Equal(enc, want) {
		t.Fatalf("got %x want %x", enc, want)
	}
	out, err := Decrypt(enc, key)
	if err != nil || !bytes.Equal(out, input) {
		t.Fatalf("%x %v", out, err)
	}
}

func TestValidation(t *testing.T) {
	key := make([]byte, 16)
	if _, err := Encrypt(nil, key[:15]); err != ErrInvalidKey {
		t.Fatal(err)
	}
	enc, err := encrypt([]byte("payload"), key, make([]byte, 8))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{nil, make([]byte, 8), append([]byte(nil), enc[:len(enc)-1]...), append([]byte(nil), enc...)} {
		if len(bad) == len(enc) {
			bad[len(bad)-1] ^= 1
		}
		if _, err := Decrypt(bad, key); err == nil {
			t.Fatalf("accepted %x", bad)
		}
	}
}
