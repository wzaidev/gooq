package aes

import (
	"bytes"
	stdaes "crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
)

func TestGCMNISTEmptyAndSingleBlock(t *testing.T) {
	key := make([]byte, 16)
	iv := make([]byte, 12)
	empty, err := EncryptAuthenticated(key, nil, iv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Ciphertext) != 0 || hex.EncodeToString(empty.Tag) != "58e2fccefa7e3061367f1d57a4e7455a" {
		t.Fatalf("empty result ciphertext=%x tag=%x", empty.Ciphertext, empty.Tag)
	}
	plaintext, err := DecryptAuthenticated(key, empty.Ciphertext, iv, empty.Tag)
	if err != nil || len(plaintext) != 0 {
		t.Fatalf("empty decrypt=%x, %v", plaintext, err)
	}

	block, err := EncryptAuthenticated(key, make([]byte, 16), iv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(block.Ciphertext) != "0388dace60b6a392f328c2b971b2fe78" ||
		hex.EncodeToString(block.Tag) != "ab6e47d42cec13bdf53a67b21257bddf" {
		t.Fatalf("block result ciphertext=%x tag=%x", block.Ciphertext, block.Tag)
	}
}

func TestGCMNISTAADAndAllTagSizes(t *testing.T) {
	// McGraw & Viega GCM spec, test case 4 (20-byte AAD, 60-byte plaintext).
	key := fromHex(t, "feffe9928665731c6d6a8f9467308308")
	iv := fromHex(t, "cafebabefacedbaddecaf888")
	aad := fromHex(t, "feedfacedeadbeeffeedfacedeadbeefabaddad2")
	plaintext := fromHex(t, "d9313225f88406e5a55909c5aff5269a"+
		"86a7a9531534f7da2e4c303d8a318a72"+
		"1c3c0c95956809532fcf0e2449a6b525"+
		"b16aedf5aa0de657ba637b39")
	wantCiphertext := fromHex(t, "42831ec2217774244b7221b784d0d49c"+
		"e3aa212f2c02a4e035c17e2329aca12e"+
		"21d514b25466931c7d8f6a5aac84aa05"+
		"1ba30b396a0aac973d58e091")
	wantTag := fromHex(t, "5bc94fbc3221a5db94fae95ae7121a47")

	for _, tagSize := range []TagSize{Tag96, Tag104, Tag112, Tag120, Tag128} {
		t.Run(fmt.Sprintf("tag_%d", tagSize.Bytes()), func(t *testing.T) {
			result, err := AESGCMEncrypt(key, plaintext, iv, aad, tagSize)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(result.Ciphertext, wantCiphertext) {
				t.Fatalf("ciphertext\n got %x\nwant %x", result.Ciphertext, wantCiphertext)
			}
			if !bytes.Equal(result.Tag, wantTag[:tagSize.Bytes()]) {
				t.Fatalf("tag=%x, want %x", result.Tag, wantTag[:tagSize.Bytes()])
			}
			decrypted, err := AESGCMDecrypt(key, result.Ciphertext, iv, result.Tag, aad)
			if err != nil || !bytes.Equal(decrypted, plaintext) {
				t.Fatalf("decrypt=%x, %v", decrypted, err)
			}
		})
	}
}

func TestGCMNISTNon96BitIV(t *testing.T) {
	// McGraw & Viega GCM spec, test case 5: an eight-byte IV exercises GHASH(J0).
	key := fromHex(t, "feffe9928665731c6d6a8f9467308308")
	iv := fromHex(t, "cafebabefacedbad")
	aad := fromHex(t, "feedfacedeadbeeffeedfacedeadbeefabaddad2")
	plaintext := fromHex(t, "d9313225f88406e5a55909c5aff5269a"+
		"86a7a9531534f7da2e4c303d8a318a72"+
		"1c3c0c95956809532fcf0e2449a6b525"+
		"b16aedf5aa0de657ba637b39")
	result, err := EncryptAuthenticated(key, plaintext, iv, aad)
	if err != nil {
		t.Fatal(err)
	}
	wantCiphertext := "61353b4c2806934a777ff51fa22a4755" +
		"699b2a714fcdc6f83766e5f97b6c7423" +
		"73806900e49f24b22b097544d4896b42" +
		"4989b5e1ebac0f07c23f4598"
	if hex.EncodeToString(result.Ciphertext) != wantCiphertext ||
		hex.EncodeToString(result.Tag) != "3612d2e79e3b0785561be14aaca2fccb" {
		t.Fatalf("non-96-bit IV result ciphertext=%x tag=%x", result.Ciphertext, result.Tag)
	}
}

func TestGCMStandardLibraryOracleIVAADAndTagVariants(t *testing.T) {
	key := fromHex(t, "000102030405060708090a0b0c0d0e0f")
	block, err := stdaes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	plaintext := []byte("GCM spans partial and complete blocks; authenticate this payload.")
	for _, ivSize := range []int{1, 8, 12, 13, 16, 31, 60} {
		for _, aadSize := range []int{0, 1, 20, 32} {
			iv := make([]byte, ivSize)
			aad := make([]byte, aadSize)
			for i := range iv {
				iv[i] = byte(i*11 + 3)
			}
			for i := range aad {
				aad[i] = byte(i*17 + 5)
			}
			standard, err := cipher.NewGCMWithNonceSize(block, ivSize)
			if err != nil {
				t.Fatal(err)
			}
			sealed := standard.Seal(nil, iv, plaintext, aad)
			result, err := EncryptAuthenticated(key, plaintext, iv, aad)
			if err != nil {
				t.Fatalf("IV=%d AAD=%d: %v", ivSize, aadSize, err)
			}
			combined := append(append([]byte(nil), result.Ciphertext...), result.Tag...)
			if !bytes.Equal(combined, sealed) {
				t.Fatalf("IV=%d AAD=%d\n got %x\nwant %x", ivSize, aadSize, combined, sealed)
			}
			for _, size := range []TagSize{Tag96, Tag104, Tag112, Tag120, Tag128} {
				truncated, err := EncryptAuthenticated(key, plaintext, iv, aad, size)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(truncated.Tag, sealed[len(sealed)-16:][:size.Bytes()]) {
					t.Fatalf("IV=%d AAD=%d tag=%d mismatch", ivSize, aadSize, size)
				}
			}
		}
	}
}

func TestGCMEmptyIVAndRoundTripVariants(t *testing.T) {
	plaintext := []byte("general IV and AAD round trip")
	for _, keySize := range []int{16, 24, 32} {
		key := make([]byte, keySize)
		for i := range key {
			key[i] = byte(i + keySize)
		}
		for _, ivSize := range []int{0, 1, 8, 12, 16, 60} {
			iv := make([]byte, ivSize)
			for i := range iv {
				iv[i] = byte(i*7 + 1)
			}
			for _, aad := range [][]byte{nil, []byte("header"), make([]byte, 33)} {
				result, err := EncryptAuthenticated(key, plaintext, iv, aad, Tag104)
				if err != nil {
					t.Fatalf("key=%d IV=%d AAD=%d: %v", keySize, ivSize, len(aad), err)
				}
				decrypted, err := DecryptAuthenticated(key, result.Ciphertext, iv, result.Tag, aad)
				if err != nil || !bytes.Equal(decrypted, plaintext) {
					t.Fatalf("key=%d IV=%d AAD=%d decrypt=%x, %v", keySize, ivSize, len(aad), decrypted, err)
				}
			}
		}
	}
}

func TestGCMStreamingContextAlignedChunks(t *testing.T) {
	key := fromHex(t, "feffe9928665731c6d6a8f9467308308")
	iv := fromHex(t, "cafebabefacedbaddecaf888")
	aad := fromHex(t, "feedfacedeadbeeffeedfacedeadbeefabaddad2")
	plaintext := fromHex(t, "d9313225f88406e5a55909c5aff5269a"+
		"86a7a9531534f7da2e4c303d8a318a72"+
		"1c3c0c95956809532fcf0e2449a6b525"+
		"b16aedf5aa0de657ba637b39")
	oneShot, err := EncryptAuthenticated(key, plaintext, iv, aad)
	if err != nil {
		t.Fatal(err)
	}
	var context GCMContext
	if err := context.Init(key); err != nil {
		t.Fatal(err)
	}
	if err := context.Start(iv); err != nil {
		t.Fatal(err)
	}
	if err := context.UpdateAAD(aad); err != nil {
		t.Fatal(err)
	}
	ciphertext := make([]byte, len(plaintext))
	if err := context.EncryptUpdate(plaintext, 0, ciphertext, 0, 32); err != nil {
		t.Fatal(err)
	}
	if err := context.EncryptUpdate(plaintext, 32, ciphertext, 32, len(plaintext)-32); err != nil {
		t.Fatal(err)
	}
	tag := make([]byte, 16)
	if err := context.Finish(tag); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ciphertext, oneShot.Ciphertext) || !bytes.Equal(tag, oneShot.Tag) {
		t.Fatalf("streaming ciphertext=%x tag=%x", ciphertext, tag)
	}

	if err := context.Start(iv); err != nil {
		t.Fatal(err)
	}
	if err := context.UpdateAAD(aad); err != nil {
		t.Fatal(err)
	}
	decrypted := make([]byte, len(ciphertext))
	if err := context.DecryptUpdate(ciphertext, 0, decrypted, 0, len(ciphertext)); err != nil {
		t.Fatal(err)
	}
	verified, err := context.Verify(tag)
	if err != nil || !verified || !bytes.Equal(decrypted, plaintext) {
		t.Fatalf("streaming decrypt verified=%v plaintext=%x err=%v", verified, decrypted, err)
	}
}

func TestGCMContextVerifyUsesSourcePrefixAndEmptyTagSemantics(t *testing.T) {
	key := make([]byte, 16)
	iv := make([]byte, 12)
	var initial GCMContext
	if err := initial.Init(key); err != nil {
		t.Fatal(err)
	}
	if err := initial.Start(iv); err != nil {
		t.Fatal(err)
	}
	validTag := make([]byte, 16)
	if err := initial.Finish(validTag); err != nil {
		t.Fatal(err)
	}
	verify := func(tag []byte) bool {
		t.Helper()
		var context GCMContext
		if err := context.Init(key); err != nil {
			t.Fatal(err)
		}
		if err := context.Start(iv); err != nil {
			t.Fatal(err)
		}
		verified, err := context.Verify(tag)
		if err != nil {
			t.Fatal(err)
		}
		return verified
	}
	if !verify(nil) {
		t.Fatal("source helper accepts an empty tag")
	}
	if !verify(append(append([]byte(nil), validTag...), 1, 2, 3)) {
		t.Fatal("source helper accepts a valid 16-byte tag prefix with trailing data")
	}
	invalid := append([]byte(nil), validTag...)
	invalid[0] ^= 0xff
	if verify(invalid) {
		t.Fatal("invalid tag prefix unexpectedly verified")
	}
}

func TestGCMAuthenticationAndValidation(t *testing.T) {
	key := make([]byte, 16)
	iv := []byte("unique iv")
	aad := []byte("associated data")
	result, err := EncryptAuthenticated(key, []byte("secret plaintext"), iv, aad)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"ciphertext", "tag", "aad"} {
		ciphertext := append([]byte(nil), result.Ciphertext...)
		tag := append([]byte(nil), result.Tag...)
		changedAAD := append([]byte(nil), aad...)
		switch kind {
		case "ciphertext":
			ciphertext[0] ^= 0x80
		case "tag":
			tag[0] ^= 0x80
		case "aad":
			changedAAD[0] ^= 0x80
		}
		if plaintext, err := DecryptAuthenticated(key, ciphertext, iv, tag, changedAAD); !errors.Is(err, ErrGCMAuthentication) {
			t.Fatalf("accepted changed %s: plaintext=%x err=%v", kind, plaintext, err)
		}
	}
	for _, size := range []int{0, 1, 11, 17, 32} {
		if _, err := DecryptAuthenticated(key, result.Ciphertext, iv, make([]byte, size), aad); !errors.Is(err, ErrGCMAuthentication) {
			t.Fatalf("tag size %d error=%v", size, err)
		}
	}
	if _, err := NewGCM(key, TagSize(11)); !errors.Is(err, ErrInvalidTagSize) {
		t.Fatalf("invalid configured tag error=%v", err)
	}
	var context GCMContext
	if err := context.Start(iv); !errors.Is(err, ErrGCMNotInitialized) {
		t.Fatalf("uninitialized Start error=%v", err)
	}
}

func TestCounterHelpers(t *testing.T) {
	counter := fromHex(t, "00112233445566778899aabb12ffffff")
	if err := IncrementCounter(counter, 0); err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(counter) != "00112233445566778899aabb13000000" {
		t.Fatalf("IncrementCounter=%x", counter)
	}
	if err := IncrementCounterBy(counter, 0, 2); err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(counter) != "00112233445566778899aabb13000002" {
		t.Fatalf("IncrementCounterBy=%x", counter)
	}
}
