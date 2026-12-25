package common

import (
	"bytes"
	"testing"
)

func TestSessionStoreClearOverwritesOwnedSecretArrays(t *testing.T) {
	store := testSessionStore()
	owned := map[string][]byte{
		"A2": store.A2, "D2": store.D2, "D2Key": store.D2Key,
		"TGTGT": store.TGTGT, "EncryptedA1": store.EncryptedA1,
		"NoPicSig": store.NoPicSig, "QRSig": store.QRSig,
		"KeySig": store.KeySig, "ExchangeKey": store.ExchangeKey,
	}
	guid := store.GUID

	store.Clear()

	for name, value := range owned {
		if !allZero(value) {
			t.Errorf("%s backing array retained secret bytes after Clear: %x", name, value)
		}
	}
	if !bytes.Equal(guid, store.GUID) {
		t.Fatal("Clear changed retained GUID")
	}
}

func TestSessionStoreUpdateCredentialsOverwritesReplacedArrays(t *testing.T) {
	store := testSessionStore()
	owned := map[string][]byte{
		"A2": store.A2, "D2": store.D2, "D2Key": store.D2Key,
		"EncryptedA1": store.EncryptedA1,
	}
	if err := store.UpdateCredentials([]byte{1}, []byte{2}, []byte{3}, bytes.Repeat([]byte{4}, 16)); err != nil {
		t.Fatal(err)
	}
	for name, value := range owned {
		if !allZero(value) {
			t.Errorf("replaced %s backing array retained secret bytes: %x", name, value)
		}
	}

	// Inputs are cloned before old store arrays are overwritten, even when a
	// caller refreshes directly from the store's current exported slices.
	if err := store.UpdateCredentials(store.EncryptedA1, store.A2, store.D2, store.D2Key); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(store.EncryptedA1, []byte{1}) || !bytes.Equal(store.A2, []byte{2}) ||
		!bytes.Equal(store.D2, []byte{3}) || !bytes.Equal(store.D2Key, bytes.Repeat([]byte{4}, 16)) {
		t.Fatal("self-aliased credential refresh erased the replacement values")
	}
}

func TestSessionStoreClearPreservesAliasedGUID(t *testing.T) {
	for _, test := range []struct {
		name  string
		alias func([]byte) ([]byte, []byte)
	}{
		{name: "same backing array", alias: func(backing []byte) ([]byte, []byte) {
			return backing[:16], backing[:16]
		}},
		{name: "partial overlap", alias: func(backing []byte) ([]byte, []byte) {
			return backing[:16], backing[8:24]
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := testSessionStore()
			backing := make([]byte, 32)
			for i := range backing {
				backing[i] = byte(i + 1)
			}
			store.GUID, store.A2 = test.alias(backing)
			wantGUID := cloneBytes(store.GUID)
			store.Clear()
			if !bytes.Equal(store.GUID, wantGUID) {
				t.Fatalf("Clear damaged retained GUID through A2 alias: got %x want %x", store.GUID, wantGUID)
			}
		})
	}
}

func TestSessionStoreUpdateCredentialsPreservesAliasedRetainedFields(t *testing.T) {
	store := testSessionStore()
	backing := make([]byte, 32)
	for i := range backing {
		backing[i] = byte(0x80 + i)
	}
	store.GUID = backing[:16]
	store.TGTGT = backing[:16]
	store.NoPicSig = backing[:16]
	store.QRSig = backing[:16]
	store.KeySig = backing[:16]
	store.ExchangeKey = backing[:16]
	store.A2 = backing[8:24]
	wantGUID := cloneBytes(store.GUID)
	wantTGTGT := cloneBytes(store.TGTGT)
	wantNoPicSig := cloneBytes(store.NoPicSig)
	wantQRSig := cloneBytes(store.QRSig)
	wantKeySig := cloneBytes(store.KeySig)
	wantExchangeKey := cloneBytes(store.ExchangeKey)

	if err := store.UpdateCredentials([]byte{1}, []byte{2}, []byte{3}, bytes.Repeat([]byte{4}, 16)); err != nil {
		t.Fatal(err)
	}
	for name, check := range map[string]struct {
		got  []byte
		want []byte
	}{
		"GUID": {store.GUID, wantGUID}, "TGTGT": {store.TGTGT, wantTGTGT},
		"NoPicSig": {store.NoPicSig, wantNoPicSig}, "QRSig": {store.QRSig, wantQRSig},
		"KeySig": {store.KeySig, wantKeySig}, "ExchangeKey": {store.ExchangeKey, wantExchangeKey},
	} {
		if !bytes.Equal(check.got, check.want) {
			t.Errorf("UpdateCredentials damaged retained %s: got %x want %x", name, check.got, check.want)
		}
	}
}

func allZero(value []byte) bool {
	for _, b := range value {
		if b != 0 {
			return false
		}
	}
	return true
}
