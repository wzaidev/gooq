package aes

import (
	"bytes"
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

func TestCoreFIPS197BlockAndKeySchedule(t *testing.T) {
	plaintext := fromHex(t, "00112233445566778899aabbccddeeff")
	tests := []struct {
		key        string
		ciphertext string
		rounds     int
		firstRound string
	}{
		{
			key:        "000102030405060708090a0b0c0d0e0f",
			ciphertext: "69c4e0d86a7b0430d8cdb78070b4c55a",
			rounds:     10,
			firstRound: "d6aa74fdd2af72fadaa678f1d6ab76fe",
		},
		{
			key:        "000102030405060708090a0b0c0d0e0f1011121314151617",
			ciphertext: "dda97ca4864cdfe06eaf70a0ec0d7191",
			rounds:     12,
			firstRound: "c00682784d6ab4744d8334a2cdee1ed3",
		},
		{
			key:        "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
			ciphertext: "8ea2b7ca516745bfeafc49904b496089",
			rounds:     14,
			firstRound: "aa5f5f80a5e8a8a75324f70e8f62c7c6",
		},
	}
	for _, test := range tests {
		key := fromHex(t, test.key)
		var schedule KeySchedule
		if err := schedule.ExpandKey(key); err != nil {
			t.Fatal(err)
		}
		if schedule.NumRounds() != test.rounds || schedule.KeySize() != KeySize(len(key)) {
			t.Fatalf("schedule metadata rounds=%d keySize=%d", schedule.NumRounds(), schedule.KeySize())
		}
		if GetNumRounds(KeySize(len(key))) != test.rounds {
			t.Fatalf("GetNumRounds(%d)", len(key))
		}
		ciphertext := make([]byte, 16)
		if err := EncryptBlock(plaintext, 0, ciphertext, 0, &schedule); err != nil {
			t.Fatal(err)
		}
		if hex.EncodeToString(ciphertext) != test.ciphertext {
			t.Fatalf("key=%d ciphertext=%x, want %s", len(key), ciphertext, test.ciphertext)
		}
		decrypted := make([]byte, 16)
		if err := DecryptBlock(ciphertext, 0, decrypted, 0, &schedule); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(decrypted, plaintext) {
			t.Fatalf("key=%d decrypted=%x", len(key), decrypted)
		}
		if test.rounds == 10 {
			roundKey, err := schedule.GetRoundKey(1)
			if err != nil {
				t.Fatal(err)
			}
			if hex.EncodeToString(roundKey) != test.firstRound {
				t.Fatalf("first round key=%x, want %s", roundKey, test.firstRound)
			}
			destination := make([]byte, 20)
			if err := schedule.GetRoundKeyAt(1, destination, 4); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(destination[4:], roundKey) {
				t.Fatalf("GetRoundKeyAt=%x", destination)
			}
		}
	}
}

func TestCoreStateTransformationsAndValidation(t *testing.T) {
	if got := GFMul(0x57, 0x83); got != 0xc1 {
		t.Fatalf("GF(57*83)=%02x, want c1", got)
	}
	if got := GFMul(0x57, 0x13); got != 0xfe {
		t.Fatalf("GF(57*13)=%02x, want fe", got)
	}
	block := fromHex(t, "00112233445566778899aabbccddeeff")
	state := CreateState()
	if err := BlockToState(block, &state); err != nil {
		t.Fatal(err)
	}
	roundTrip := make([]byte, 16)
	if err := StateToBlock(&state, roundTrip); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(roundTrip, block) {
		t.Fatalf("state round trip=%x", roundTrip)
	}
	original := state
	SubBytes(&state)
	ShiftRows(&state)
	MixColumns(&state)
	InvMixColumns(&state)
	InvShiftRows(&state)
	InvSubBytes(&state)
	if state != original {
		t.Fatalf("inverse transformations did not restore state: %x != %x", state, original)
	}
	if err := AddRoundKey(&state, make([]byte, 16)); err != nil || state != original {
		t.Fatalf("zero AddRoundKey state=%x err=%v", state, err)
	}

	var schedule KeySchedule
	if err := schedule.ExpandKey(make([]byte, 15)); !errors.Is(err, ErrInvalidKeySize) {
		t.Fatalf("invalid key error=%v", err)
	}
	if _, err := NewECB(make([]byte, 17)); !errors.Is(err, ErrInvalidKeySize) {
		t.Fatalf("ECB invalid key error=%v", err)
	}
	if IsValidKeySize(0) || !IsValidKeySize(16) || !IsValidKeySize(24) || !IsValidKeySize(32) {
		t.Fatal("IsValidKeySize mismatch")
	}
	if GetBlockSize() != 16 || GetKeySize(AES256) != 32 || IsHardwareAccelerated() {
		t.Fatal("core helper mismatch")
	}
}
