package android

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestSessionStoreClearOverwritesOwnedSecretArrays(t *testing.T) {
	store := testSessionStore()
	store.WLoginSigs.A1 = []byte{0xa1}
	store.State.TLV547 = []byte{0x54, 0x47}
	store.State.TLV174 = []byte{0x17, 0x04}
	store.State.QRSig = []byte{0x51, 0x52}
	owned := map[string][]byte{
		"A2": store.WLoginSigs.A2, "D2": store.WLoginSigs.D2,
		"D2Key": store.WLoginSigs.D2Key, "A1": store.WLoginSigs.A1,
		"TGTGTKey": store.WLoginSigs.TGTGTKey, "RandomKey": store.WLoginSigs.RandomKey,
		"TLV104": store.State.TLV104, "TLV547": store.State.TLV547,
		"TLV174": store.State.TLV174, "QRSig": store.State.QRSig,
		"SessionTicket": store.State.KeyExchangeSession.SessionTicket,
		"SessionKey":    store.State.KeyExchangeSession.SessionKey,
	}

	if err := store.clearWithReader(bytes.NewReader(make([]byte, 16))); err != nil {
		t.Fatal(err)
	}
	for name, value := range owned {
		if !allZero(value) {
			t.Errorf("%s backing array retained secret bytes after Clear: %x", name, value)
		}
	}
}

func TestSessionStoreCloneOwnsSecretState(t *testing.T) {
	store := testSessionStore()
	cookie := "session=secret"
	store.State.Cookie = &cookie
	clone := store.Clone()

	store.WLoginSigs.A2[0] ^= 0xff
	store.State.KeyExchangeSession.SessionTicket[0] ^= 0xff
	store.State.KeyExchangeSession.SessionKey[0] ^= 0xff
	store.WLoginSigs.PSKey["example.com"] = "changed"
	*store.State.Cookie = "changed"

	if !bytes.Equal(clone.WLoginSigs.A2, []byte{1, 255}) ||
		!bytes.Equal(clone.State.KeyExchangeSession.SessionTicket, []byte{1, 255}) ||
		!bytes.Equal(clone.State.KeyExchangeSession.SessionKey, []byte{128, 2}) {
		t.Fatal("Clone shares secret byte arrays with its source")
	}
	if clone.WLoginSigs.PSKey["example.com"] != "pskey" || *clone.State.Cookie != "session=secret" {
		t.Fatal("Clone shares PSKey or cookie state with its source")
	}

	if err := store.clearWithReader(bytes.NewReader(make([]byte, 16))); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(clone.WLoginSigs.A2, []byte{1, 255}) ||
		!bytes.Equal(clone.State.KeyExchangeSession.SessionKey, []byte{128, 2}) {
		t.Fatal("clearing source erased clone-owned secrets")
	}
}

func TestSessionStoreUnmarshalOverwritesReplacedSecretArrays(t *testing.T) {
	target := testSessionStore()
	target.State.TLV547 = []byte{0x54, 0x47}
	owned := [][]byte{
		target.WLoginSigs.A2, target.WLoginSigs.STWeb, target.WLoginSigs.SKey,
		target.State.TLV104, target.State.TLV547,
		target.State.KeyExchangeSession.SessionTicket, target.State.KeyExchangeSession.SessionKey,
	}
	encoded, err := testSessionStore().ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(encoded), target); err != nil {
		t.Fatal(err)
	}
	for i, value := range owned {
		if !allZero(value) {
			t.Errorf("replaced array %d retained secrets: %x", i, value)
		}
	}
}

func TestSessionStoreClearPreservesAliasedSelectiveFields(t *testing.T) {
	newStore := func() *SessionStore {
		store := testSessionStore()
		store.WLoginSigs.A2Key = make([]byte, 16)
		return store
	}
	t.Run("A2Key and A2 share backing array", func(t *testing.T) {
		store := newStore()
		backing := []byte{1, 2, 3, 4, 5, 6, 7, 8}
		store.WLoginSigs.A2Key = backing
		store.WLoginSigs.A2 = backing
		want := cloneBytes(backing)
		if err := store.clearWithReader(bytes.NewReader(make([]byte, 16))); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(store.WLoginSigs.A2Key, want) {
			t.Fatalf("Clear damaged retained A2Key: got %x want %x", store.WLoginSigs.A2Key, want)
		}
	})
	t.Run("GUID and D2 share backing array", func(t *testing.T) {
		store := newStore()
		backing := []byte{1, 2, 3, 4, 5, 6, 7, 8}
		store.GUID = backing
		store.WLoginSigs.D2 = backing
		want := cloneBytes(backing)
		if err := store.clearWithReader(bytes.NewReader(make([]byte, 16))); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(store.GUID, want) {
			t.Fatalf("Clear damaged retained GUID: got %x want %x", store.GUID, want)
		}
	})
	t.Run("A2Key and TLV104 share backing array", func(t *testing.T) {
		store := newStore()
		backing := []byte{1, 2, 3, 4, 5, 6, 7, 8}
		store.WLoginSigs.A2Key = backing
		store.State.TLV104 = backing
		want := cloneBytes(backing)
		if err := store.clearWithReader(bytes.NewReader(make([]byte, 16))); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(store.WLoginSigs.A2Key, want) {
			t.Fatalf("Clear damaged retained A2Key through TLV104: got %x want %x", store.WLoginSigs.A2Key, want)
		}
	})
	t.Run("partial overlaps", func(t *testing.T) {
		store := newStore()
		backing := make([]byte, 40)
		for i := range backing {
			backing[i] = byte(i + 1)
		}
		store.GUID = backing[:16]
		store.WLoginSigs.A2 = backing[8:24]
		store.WLoginSigs.A2Key = backing[20:36]
		store.State.TLV104 = backing[16:32]
		wantGUID := cloneBytes(store.GUID)
		wantA2Key := cloneBytes(store.WLoginSigs.A2Key)
		if err := store.clearWithReader(bytes.NewReader(make([]byte, 16))); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(store.GUID, wantGUID) {
			t.Errorf("partial overlap damaged GUID: got %x want %x", store.GUID, wantGUID)
		}
		if !bytes.Equal(store.WLoginSigs.A2Key, wantA2Key) {
			t.Errorf("partial overlap damaged A2Key: got %x want %x", store.WLoginSigs.A2Key, wantA2Key)
		}
	})
}

func allZero(value []byte) bool {
	for _, b := range value {
		if b != 0 {
			return false
		}
	}
	return true
}
