package common

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestEmptySessionStore(t *testing.T) {
	store, err := EmptySessionStore()
	if err != nil {
		t.Fatalf("EmptySessionStore: %v", err)
	}
	if store.UIN != 0 || store.UID != "" {
		t.Fatalf("unexpected identity: uin=%d uid=%q", store.UIN, store.UID)
	}
	assertEmptyNonNilCredentialSlices(t, store)
	if len(store.D2Key) != 16 || !bytes.Equal(store.D2Key, make([]byte, 16)) {
		t.Fatalf("D2Key = %v, want sixteen zero bytes", store.D2Key)
	}
	if len(store.GUID) != 16 {
		t.Fatalf("GUID length = %d, want 16", len(store.GUID))
	}
	if err := validateNewDeviceName(store.DeviceName); err != nil {
		t.Fatalf("DeviceName = %q: %v", store.DeviceName, err)
	}
	if implementationDeviceName(store.DeviceName) {
		t.Fatalf("fresh DeviceName advertises the implementation: %q", store.DeviceName)
	}
	if store.CredentialsUpdatedAtEpochSeconds != nil || store.KeySig != nil || store.ExchangeKey != nil || store.UnusualCookies != nil {
		t.Fatal("new store has a timestamp or transient state")
	}

	other, err := EmptySessionStore()
	if err != nil {
		t.Fatalf("second EmptySessionStore: %v", err)
	}
	if bytes.Equal(store.GUID, other.GUID) {
		t.Fatal("two independently generated stores unexpectedly have the same GUID")
	}
}

func TestEmptySessionStoreUsesExactRandomFields(t *testing.T) {
	random := make([]byte, 19)
	for i := range random {
		random[i] = byte(i + 0xf0)
	}
	store, err := emptySessionStoreWithOptions(bytes.NewReader(random), EmptySessionOptions{DeviceName: "Test-Host"}, func() (string, error) {
		return "ignored.example", nil
	})
	if err != nil {
		t.Fatalf("emptySessionStoreWithOptions: %v", err)
	}
	if !bytes.Equal(store.GUID, random[:16]) {
		t.Fatalf("GUID = %x, want %x", store.GUID, random[:16])
	}
	if store.DeviceName != "Test-Host" {
		t.Fatalf("DeviceName = %q, want Test-Host", store.DeviceName)
	}

	if _, err := emptySessionStore(failingReader{}); err == nil {
		t.Fatal("expected GUID randomness failure to be returned")
	}
}

func TestFreshSessionDeviceNamePolicy(t *testing.T) {
	for _, test := range []struct {
		hostname string
		want     string
	}{
		{"my-box.local", "my-box"},
		{" bad host! ", "badhost"},
		{"x", "Linux-PC"},
		{"Lagrange-abcdef", "Linux-PC"},
		{strings.Repeat("a", 40) + ".local", strings.Repeat("a", 32)},
		{"主机", "Linux-PC"},
	} {
		t.Run(test.hostname, func(t *testing.T) {
			store, err := emptySessionStoreWithOptions(bytes.NewReader(make([]byte, 16)), EmptySessionOptions{}, func() (string, error) {
				return test.hostname, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if store.DeviceName != test.want {
				t.Fatalf("DeviceName = %q, want %q", store.DeviceName, test.want)
			}
		})
	}

	for _, invalid := range []string{"ab", strings.Repeat("x", 33), "bad name", "Lagrange-a1b2c3", "lagrange-fff000"} {
		t.Run("reject "+invalid, func(t *testing.T) {
			if _, err := emptySessionStoreWithOptions(bytes.NewReader(make([]byte, 16)), EmptySessionOptions{DeviceName: invalid}, os.Hostname); err == nil {
				t.Fatalf("accepted invalid fresh device name %q", invalid)
			}
		})
	}
	store, err := emptySessionStoreWithOptions(bytes.NewReader(make([]byte, 16)), EmptySessionOptions{DeviceName: "  my-box.local  "}, os.Hostname)
	if err != nil || store.DeviceName != "my-box.local" {
		t.Fatalf("explicit DeviceName = %q, %v", store.DeviceName, err)
	}

	// JSON loading remains deliberately separate from fresh-session policy.
	legacy := testSessionStore()
	encoded, err := legacy.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := SessionStoreFromJSON(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DeviceName != "Lagrange-80ff01" {
		t.Fatalf("legacy session was migrated to %q", loaded.DeviceName)
	}
}

func TestSessionStoreJSONRoundTripSignedByteArrays(t *testing.T) {
	store := testSessionStore()
	const want = `{"uin":123456789,"uid":"12345@qq.com","a2":[0,1,127,-128,-127,-1],"d2":[-1,-2,-128,127,0],"d2Key":[0,1,2,3,4,5,6,7,8,9,10,127,-128,-127,-2,-1],"tgtgt":[16,32,-128,-1],"encryptedA1":[-84,-128,1,0,-1],"noPicSig":[9,8,-128],"qrSig":[-56,0,127],"guid":[0,1,2,3,4,5,6,7,8,9,10,11,12,127,-128,-1],"deviceName":"Lagrange-80ff01","credentialsUpdatedAtEpochSeconds":1700000000}`

	encoded, err := store.ToJSON()
	if err != nil {
		t.Fatalf("ToJSON: %v", err)
	}
	if encoded != want {
		t.Fatalf("JSON mismatch\n got: %s\nwant: %s", encoded, want)
	}
	standard, err := json.Marshal(store)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if string(standard) != want {
		t.Fatalf("standard JSON mismatch\n got: %s\nwant: %s", standard, want)
	}
	for _, transient := range []string{"keySig", "exchangeKey", "unusualCookies"} {
		if strings.Contains(encoded, `"`+transient+`"`) {
			t.Fatalf("transient field %q was serialized: %s", transient, encoded)
		}
	}

	decoded, err := SessionStoreFromJSON(encoded)
	if err != nil {
		t.Fatalf("SessionStoreFromJSON: %v", err)
	}
	wantStore := store.Clone()
	wantStore.KeySig = nil
	wantStore.ExchangeKey = nil
	wantStore.UnusualCookies = nil
	assertSessionStoreEqual(t, wantStore, decoded)
}

func TestSessionStoreJSONTimestampDefaultAndNull(t *testing.T) {
	store := testSessionStore()
	store.CredentialsUpdatedAtEpochSeconds = nil
	encoded, err := store.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(encoded, "credentialsUpdatedAtEpochSeconds") {
		t.Fatalf("nil default timestamp was not omitted: %s", encoded)
	}
	decoded, err := SessionStoreFromJSON(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.CredentialsUpdatedAtEpochSeconds != nil {
		t.Fatal("missing timestamp did not decode as nil")
	}

	original, err := testSessionStore().ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	withNull := strings.Replace(original, `"credentialsUpdatedAtEpochSeconds":1700000000`, `"credentialsUpdatedAtEpochSeconds":null`, 1)
	decoded, err = SessionStoreFromJSON(withNull)
	if err != nil {
		t.Fatalf("explicit null timestamp: %v", err)
	}
	if decoded.CredentialsUpdatedAtEpochSeconds != nil {
		t.Fatal("explicit null timestamp did not decode as nil")
	}

	zero := int64(0)
	store.CredentialsUpdatedAtEpochSeconds = &zero
	encoded, err = store.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(encoded, `"credentialsUpdatedAtEpochSeconds":0`) {
		t.Fatalf("explicit zero timestamp was omitted: %s", encoded)
	}
}

func TestSessionStoreJSONRejectsUnknownKeys(t *testing.T) {
	encoded, err := testSessionStore().ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(encoded), &fields); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"futureField", "keySig", "exchangeKey", "unusualCookies", "UIN"} {
		t.Run(name, func(t *testing.T) {
			withUnknown := copyRawFields(fields)
			withUnknown[name] = json.RawMessage(`{"anything":true}`)
			input, err := json.Marshal(withUnknown)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := SessionStoreFromJSON(string(input)); err == nil || !strings.Contains(err.Error(), "unknown field") {
				t.Fatalf("expected unknown field error for %q, got %v", name, err)
			}
		})
	}
}

func TestSessionStoreJSONValidationIsAtomic(t *testing.T) {
	encoded, err := testSessionStore().ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(encoded), &fields); err != nil {
		t.Fatal(err)
	}

	invalidArrays := map[string]string{
		"positive 128":        `[128]`,
		"positive 255":        `[255]`,
		"negative 129":        `[-129]`,
		"fraction":            `[1.5]`,
		"numeric string":      `["1"]`,
		"base64 string":       `"AH+A/w=="`,
		"null array":          `null`,
		"object not an array": `{}`,
	}
	for name, raw := range invalidArrays {
		t.Run(name, func(t *testing.T) {
			invalid := copyRawFields(fields)
			invalid["a2"] = json.RawMessage(raw)
			input, err := json.Marshal(invalid)
			if err != nil {
				t.Fatal(err)
			}
			target := testSessionStore()
			before := target.Clone()
			if err := json.Unmarshal(input, target); err == nil {
				t.Fatalf("expected invalid byte array %s to fail", raw)
			}
			assertSessionStoreEqual(t, before, target)
		})
	}

	for name := range fields {
		if name == "credentialsUpdatedAtEpochSeconds" {
			continue
		}
		t.Run("missing "+name, func(t *testing.T) {
			missing := copyRawFields(fields)
			delete(missing, name)
			input, err := json.Marshal(missing)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := SessionStoreFromJSON(string(input)); err == nil {
				t.Fatalf("expected missing required field %q to fail", name)
			}
		})
	}

	for _, name := range []string{"uin", "uid", "deviceName"} {
		nullField := copyRawFields(fields)
		nullField[name] = json.RawMessage("null")
		input, err := json.Marshal(nullField)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := SessionStoreFromJSON(string(input)); err == nil {
			t.Fatalf("expected null %s to fail", name)
		}
	}
}

func TestSessionStoreUnmarshalClearsTransientState(t *testing.T) {
	encoded, err := testSessionStore().ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	target := testSessionStore()
	if err := json.Unmarshal([]byte(encoded), target); err != nil {
		t.Fatal(err)
	}
	if target.KeySig != nil || target.ExchangeKey != nil || target.UnusualCookies != nil {
		t.Fatal("unmarshal retained transient state that is absent from JSON")
	}
}

func TestSessionStoreClear(t *testing.T) {
	store := testSessionStore()
	guid := cloneBytes(store.GUID)
	store.Clear()

	if store.UIN != 123456789 || store.UID != "12345@qq.com" || store.DeviceName != "Lagrange-80ff01" {
		t.Fatal("Clear changed identity or device name")
	}
	if !bytes.Equal(store.GUID, guid) {
		t.Fatal("Clear changed the device GUID")
	}
	assertEmptyNonNilCredentialSlices(t, store)
	if len(store.D2Key) != 16 || !bytes.Equal(store.D2Key, make([]byte, 16)) {
		t.Fatalf("D2Key after Clear = %v, want sixteen zero bytes", store.D2Key)
	}
	if store.CredentialsUpdatedAtEpochSeconds != nil {
		t.Fatal("Clear retained the credential update timestamp")
	}
	if store.KeySig != nil || store.ExchangeKey != nil || store.UnusualCookies != nil {
		t.Fatal("Clear retained transient state")
	}
}

func TestSessionStoreRefreshDeviceGUID(t *testing.T) {
	store := testSessionStore()
	newGUID := []byte{0xff, 0xee, 0xdd, 0xcc, 0xbb, 0xaa, 0x99, 0x88, 0x77, 0x66, 0x55, 0x44, 0x33, 0x22, 0x11, 0x00}
	want := store.Clone()
	want.GUID = cloneBytes(newGUID)
	if err := store.refreshDeviceGUID(bytes.NewReader(newGUID)); err != nil {
		t.Fatalf("refreshDeviceGUID: %v", err)
	}
	assertSessionStoreEqual(t, want, store)

	beforeFailure := store.Clone()
	if err := store.refreshDeviceGUID(failingReader{}); err == nil {
		t.Fatal("expected random source failure")
	}
	assertSessionStoreEqual(t, beforeFailure, store)
}

func TestSessionStoreUpdateCredentials(t *testing.T) {
	store := testSessionStore()
	a1 := []byte{0xa1, 0x80, 0xff}
	a2 := []byte{0xa2, 0x81, 0xfe}
	d2 := []byte{0xd2, 0x82, 0xfd}
	d2Key := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 127, 128, 129, 254, 255}
	before := time.Now().Unix()
	if err := store.UpdateCredentials(a1, a2, d2, d2Key); err != nil {
		t.Fatalf("UpdateCredentials: %v", err)
	}
	after := time.Now().Unix()
	if !bytes.Equal(store.EncryptedA1, a1) || !bytes.Equal(store.A2, a2) || !bytes.Equal(store.D2, d2) || !bytes.Equal(store.D2Key, d2Key) {
		t.Fatal("UpdateCredentials did not install the supplied credentials")
	}
	if store.CredentialsUpdatedAtEpochSeconds == nil {
		t.Fatal("UpdateCredentials did not set a timestamp")
	}
	if got := *store.CredentialsUpdatedAtEpochSeconds; got < before || got > after {
		t.Fatalf("timestamp = %d, want a value in [%d, %d]", got, before, after)
	}
	if store.KeySig == nil || store.ExchangeKey == nil || store.UnusualCookies == nil {
		t.Fatal("UpdateCredentials unexpectedly cleared unrelated transient state")
	}

	a1[0] ^= 0xff
	a2[0] ^= 0xff
	d2[0] ^= 0xff
	d2Key[0] ^= 0xff
	if store.EncryptedA1[0] != 0xa1 || store.A2[0] != 0xa2 || store.D2[0] != 0xd2 || store.D2Key[0] != 0 {
		t.Fatal("stored credentials alias caller-owned input slices")
	}
}

func TestSessionStoreUpdateCredentialsRejectsIncompleteInput(t *testing.T) {
	validA1 := []byte{1}
	validA2 := []byte{2}
	validD2 := []byte{3}
	validKey := make([]byte, 16)
	tests := []struct {
		name string
		a1   []byte
		a2   []byte
		d2   []byte
		key  []byte
	}{
		{name: "nil A1", a1: nil, a2: validA2, d2: validD2, key: validKey},
		{name: "empty A1", a1: []byte{}, a2: validA2, d2: validD2, key: validKey},
		{name: "empty A2", a1: validA1, a2: []byte{}, d2: validD2, key: validKey},
		{name: "empty D2", a1: validA1, a2: validA2, d2: []byte{}, key: validKey},
		{name: "short D2 key", a1: validA1, a2: validA2, d2: validD2, key: make([]byte, 15)},
		{name: "long D2 key", a1: validA1, a2: validA2, d2: validD2, key: make([]byte, 17)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := testSessionStore()
			before := store.Clone()
			err := store.UpdateCredentials(test.a1, test.a2, test.d2, test.key)
			if !errors.Is(err, ErrIncompleteCredentials) {
				t.Fatalf("error = %v, want ErrIncompleteCredentials", err)
			}
			if err.Error() != "Incomplete login credentials" {
				t.Fatalf("error text = %q", err)
			}
			assertSessionStoreEqual(t, before, store)
		})
	}
}

func TestSessionStoreCloneIsDeep(t *testing.T) {
	original := testSessionStore()
	clone := original.Clone()
	assertSessionStoreEqual(t, original, clone)

	clone.A2[0]++
	clone.GUID[0]++
	clone.KeySig[0]++
	*clone.CredentialsUpdatedAtEpochSeconds++
	*clone.UnusualCookies = "changed"
	if reflect.DeepEqual(clone.A2, original.A2) || reflect.DeepEqual(clone.GUID, original.GUID) || reflect.DeepEqual(clone.KeySig, original.KeySig) {
		t.Fatal("Clone shares a byte slice with its source")
	}
	if *original.CredentialsUpdatedAtEpochSeconds != 1700000000 || *original.UnusualCookies != "cookie=1" {
		t.Fatal("Clone shares pointer state with its source")
	}
}

func TestSessionStoreConcurrentCompoundOperations(t *testing.T) {
	store, err := EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	const iterations = 40
	errorsCh := make(chan error, iterations*4)
	var wait sync.WaitGroup
	wait.Add(4)
	go func() {
		defer wait.Done()
		for i := 0; i < iterations; i++ {
			if err := store.UpdateCredentials([]byte{1, 0x80}, []byte{2, 0xff}, []byte{3}, make([]byte, 16)); err != nil {
				errorsCh <- err
			}
		}
	}()
	go func() {
		defer wait.Done()
		for i := 0; i < iterations; i++ {
			encoded, err := store.ToJSON()
			if err == nil {
				_, err = SessionStoreFromJSON(encoded)
			}
			if err != nil {
				errorsCh <- err
			}
		}
	}()
	go func() {
		defer wait.Done()
		for i := 0; i < iterations; i++ {
			if err := store.RefreshDeviceGUID(); err != nil {
				errorsCh <- err
			}
		}
	}()
	go func() {
		defer wait.Done()
		for i := 0; i < iterations; i++ {
			store.Clear()
			_ = store.Clone()
		}
	}()
	wait.Wait()
	close(errorsCh)
	for err := range errorsCh {
		t.Errorf("concurrent operation: %v", err)
	}
}

func testSessionStore() *SessionStore {
	updatedAt := int64(1700000000)
	cookies := "cookie=1"
	return &SessionStore{
		UIN:                              123456789,
		UID:                              "12345@qq.com",
		A2:                               []byte{0, 1, 127, 128, 129, 255},
		D2:                               []byte{255, 254, 128, 127, 0},
		D2Key:                            []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 127, 128, 129, 254, 255},
		TGTGT:                            []byte{16, 32, 128, 255},
		EncryptedA1:                      []byte{172, 128, 1, 0, 255},
		NoPicSig:                         []byte{9, 8, 128},
		QRSig:                            []byte{200, 0, 127},
		GUID:                             []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 127, 128, 255},
		DeviceName:                       "Lagrange-80ff01",
		CredentialsUpdatedAtEpochSeconds: &updatedAt,
		KeySig:                           []byte{201, 202},
		ExchangeKey:                      []byte{128, 127},
		UnusualCookies:                   &cookies,
	}
}

func assertEmptyNonNilCredentialSlices(t *testing.T, store *SessionStore) {
	t.Helper()
	fields := map[string][]byte{
		"A2": store.A2, "D2": store.D2, "TGTGT": store.TGTGT,
		"EncryptedA1": store.EncryptedA1, "NoPicSig": store.NoPicSig, "QRSig": store.QRSig,
	}
	for name, value := range fields {
		if value == nil || len(value) != 0 {
			t.Errorf("%s = %#v, want a non-nil empty slice", name, value)
		}
	}
}

func assertSessionStoreEqual(t *testing.T, want, got *SessionStore) {
	t.Helper()
	want = want.Clone()
	got = got.Clone()
	if want.UIN != got.UIN || want.UID != got.UID || want.DeviceName != got.DeviceName {
		t.Fatalf("identity mismatch\n got: %d %q %q\nwant: %d %q %q", got.UIN, got.UID, got.DeviceName, want.UIN, want.UID, want.DeviceName)
	}
	wantSlices := map[string][]byte{
		"A2": want.A2, "D2": want.D2, "D2Key": want.D2Key, "TGTGT": want.TGTGT,
		"EncryptedA1": want.EncryptedA1, "NoPicSig": want.NoPicSig, "QRSig": want.QRSig,
		"GUID": want.GUID, "KeySig": want.KeySig, "ExchangeKey": want.ExchangeKey,
	}
	gotSlices := map[string][]byte{
		"A2": got.A2, "D2": got.D2, "D2Key": got.D2Key, "TGTGT": got.TGTGT,
		"EncryptedA1": got.EncryptedA1, "NoPicSig": got.NoPicSig, "QRSig": got.QRSig,
		"GUID": got.GUID, "KeySig": got.KeySig, "ExchangeKey": got.ExchangeKey,
	}
	for name, wantValue := range wantSlices {
		if !reflect.DeepEqual(gotSlices[name], wantValue) {
			t.Errorf("%s mismatch: got %v, want %v", name, gotSlices[name], wantValue)
		}
	}
	if !reflect.DeepEqual(got.CredentialsUpdatedAtEpochSeconds, want.CredentialsUpdatedAtEpochSeconds) {
		t.Errorf("timestamp mismatch: got %v, want %v", formatInt64Pointer(got.CredentialsUpdatedAtEpochSeconds), formatInt64Pointer(want.CredentialsUpdatedAtEpochSeconds))
	}
	if !reflect.DeepEqual(got.UnusualCookies, want.UnusualCookies) {
		t.Errorf("unusual cookies mismatch: got %v, want %v", got.UnusualCookies, want.UnusualCookies)
	}
}

func formatInt64Pointer(value *int64) string {
	if value == nil {
		return "nil"
	}
	return fmt.Sprint(*value)
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("random source failed")
}
