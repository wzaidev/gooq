package aesgcm

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"testing"
)

func fromHex(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestNISTKnownVectors(t *testing.T) {
	key := make([]byte, 16)
	iv := make([]byte, IVSize)

	// NIST GCM test cases 1 and 2: zero AES-128 key and zero 96-bit IV.
	empty, err := EncryptWithIV(nil, key, iv)
	if err != nil {
		t.Fatal(err)
	}
	wantEmpty := fromHex(t, "00000000000000000000000058e2fccefa7e3061367f1d57a4e7455a")
	if !bytes.Equal(empty, wantEmpty) {
		t.Fatalf("empty envelope %x != %x", empty, wantEmpty)
	}
	plaintext, err := Decrypt(empty, key)
	if err != nil || len(plaintext) != 0 {
		t.Fatalf("empty decrypt %x, %v", plaintext, err)
	}

	block := make([]byte, 16)
	envelope, err := Encrypt(block, key, iv)
	if err != nil {
		t.Fatal(err)
	}
	want := fromHex(t, "0000000000000000000000000388dace60b6a392f328c2b971b2fe78ab6e47d42cec13bdf53a67b21257bddf")
	if !bytes.Equal(envelope, want) {
		t.Fatalf("block envelope\n got %x\nwant %x", envelope, want)
	}
	plaintext, err = Decrypt(envelope, key)
	if err != nil || !bytes.Equal(plaintext, block) {
		t.Fatalf("block decrypt %x, %v", plaintext, err)
	}
}

func TestRandomRoundTrips(t *testing.T) {
	for _, keySize := range []int{16, 24, 32} {
		key := make([]byte, keySize)
		if _, err := rand.Read(key); err != nil {
			t.Fatal(err)
		}
		for _, size := range []int{0, 1, 15, 16, 17, 255} {
			plaintext := make([]byte, size)
			if _, err := rand.Read(plaintext); err != nil {
				t.Fatal(err)
			}
			envelope, err := Encrypt(plaintext, key)
			if err != nil {
				t.Fatal(err)
			}
			if len(envelope) != IVSize+size+TagSize {
				t.Fatalf("key=%d size=%d envelope=%d", keySize, size, len(envelope))
			}
			decrypted, err := Decrypt(envelope, key)
			if err != nil || !bytes.Equal(decrypted, plaintext) {
				t.Fatalf("key=%d size=%d decrypt=%x, %v", keySize, size, decrypted, err)
			}
		}
	}
}

func TestInvalidIVKeyAndTag(t *testing.T) {
	key := []byte("0123456789abcdef")
	iv := fromHex(t, "00112233445566778899aabb")
	for _, size := range []int{0, 1, 11, 13} {
		if _, err := EncryptWithIV([]byte("data"), key, make([]byte, size)); !errors.Is(err, ErrInvalidIV) {
			t.Fatalf("IV size %d: %v", size, err)
		}
	}
	if _, err := Encrypt(nil, key, iv, iv); err == nil {
		t.Fatal("accepted multiple IVs")
	}
	if _, err := Encrypt(nil, make([]byte, 15), iv); err == nil {
		t.Fatal("accepted invalid key")
	}
	if _, err := Decrypt(make([]byte, IVSize+TagSize), make([]byte, 15)); err == nil {
		t.Fatal("accepted invalid decryption key")
	}
	for _, size := range []int{0, 1, IVSize + TagSize - 1} {
		if _, err := Decrypt(make([]byte, size), key); !errors.Is(err, ErrShortEnvelope) {
			t.Fatalf("envelope size %d: %v", size, err)
		}
	}

	envelope, err := EncryptWithIV([]byte("authenticated payload"), key, iv)
	if err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int{0, IVSize, len(envelope) - 1} {
		tampered := append([]byte(nil), envelope...)
		tampered[offset] ^= 0x80
		if plaintext, err := Decrypt(tampered, key); err == nil {
			t.Fatalf("accepted tampering at %d: %x", offset, plaintext)
		}
	}
	wrongKey := append([]byte(nil), key...)
	wrongKey[0] ^= 1
	if _, err := Decrypt(envelope, wrongKey); err == nil {
		t.Fatal("accepted wrong key")
	}
}
