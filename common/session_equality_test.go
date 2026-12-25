package common

import "testing"

func TestSessionStoreEqualAndKotlinHashCode(t *testing.T) {
	store := testSessionStore()
	clone := store.Clone()
	if !store.Equal(clone) || !clone.Equal(store) {
		t.Fatal("deeply equal sessions compare unequal")
	}
	// Generated independently with Java Long/String/Arrays.hashCode using the
	// exact field values in testSessionStore, including signed byte values.
	if got, want := store.Hash(), int32(939997455); got != want {
		t.Fatalf("Hash() = %d, want JVM hashCode %d", got, want)
	}
	if got := clone.Hash(); got != store.Hash() {
		t.Fatalf("equal sessions have hashes %d and %d", got, store.Hash())
	}
	if (*SessionStore)(nil).Hash() != 0 {
		t.Fatal("nil session hash must be zero")
	}
	if !(*SessionStore)(nil).Equal(nil) || store.Equal(nil) || (*SessionStore)(nil).Equal(store) {
		t.Fatal("nil equality does not match Kotlin semantics")
	}
}

func TestSessionStoreEqualChecksEveryField(t *testing.T) {
	base := testSessionStore()
	cookies := "different"
	updatedAt := int64(1700000001)
	tests := []struct {
		name   string
		mutate func(*SessionStore)
	}{
		{"uin", func(s *SessionStore) { s.UIN++ }},
		{"uid", func(s *SessionStore) { s.UID += "x" }},
		{"a2", func(s *SessionStore) { s.A2[0]++ }},
		{"d2", func(s *SessionStore) { s.D2[0]++ }},
		{"d2Key", func(s *SessionStore) { s.D2Key[0]++ }},
		{"tgtgt", func(s *SessionStore) { s.TGTGT[0]++ }},
		{"encryptedA1", func(s *SessionStore) { s.EncryptedA1[0]++ }},
		{"noPicSig", func(s *SessionStore) { s.NoPicSig[0]++ }},
		{"qrSig", func(s *SessionStore) { s.QRSig[0]++ }},
		{"guid", func(s *SessionStore) { s.GUID[0]++ }},
		{"deviceName", func(s *SessionStore) { s.DeviceName += "x" }},
		{"credentialsUpdatedAt", func(s *SessionStore) { s.CredentialsUpdatedAtEpochSeconds = &updatedAt }},
		{"keySig", func(s *SessionStore) { s.KeySig[0]++ }},
		{"exchangeKey", func(s *SessionStore) { s.ExchangeKey[0]++ }},
		{"unusualCookies", func(s *SessionStore) { s.UnusualCookies = &cookies }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			changed := base.Clone()
			test.mutate(changed)
			if base.Equal(changed) || changed.Equal(base) {
				t.Fatal("changed field was ignored")
			}
		})
	}
}

func TestSessionStoreNullableByteArrayEquality(t *testing.T) {
	base := testSessionStore()
	base.KeySig = nil
	base.ExchangeKey = nil
	empty := base.Clone()
	empty.KeySig = make([]byte, 0)
	empty.ExchangeKey = make([]byte, 0)
	if base.Equal(empty) || empty.Equal(base) {
		t.Fatal("nullable null and empty transient arrays must differ")
	}
	if base.Hash() == empty.Hash() {
		t.Fatal("null and empty transient arrays must retain their different JVM hashes")
	}
	emptyAgain := empty.Clone()
	if !empty.Equal(emptyAgain) || empty.Hash() != emptyAgain.Hash() {
		t.Fatal("non-nil empty transient arrays should compare by content")
	}
}

func TestKotlinStringHashUsesUTF16CodeUnits(t *testing.T) {
	value := "A😀"
	if got, want := kotlinStringHash(&value), int32(1835364); got != want {
		t.Fatalf("UTF-16 string hash = %d, want %d", got, want)
	}
}
