package android

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestEmptySessionStoreUsesExactRandomFields(t *testing.T) {
	random := make([]byte, 61)
	for i := range random {
		random[i] = byte(i)
	}
	store, err := emptySessionStore(123456789, "password", bytes.NewReader(random))
	if err != nil {
		t.Fatal(err)
	}
	if store.UIN != 123456789 || store.Password != "password" || store.UID != "" {
		t.Fatalf("identity = %#v", store)
	}
	if !bytes.Equal(store.WLoginSigs.TGTGTKey, random[:16]) {
		t.Errorf("TGTGTKey = %x", store.WLoginSigs.TGTGTKey)
	}
	if !bytes.Equal(store.GUID, random[16:32]) {
		t.Errorf("GUID = %x", store.GUID)
	}
	if store.AndroidID != "2021222324252627" {
		t.Errorf("AndroidID = %q", store.AndroidID)
	}
	if store.QIMEI != "28292a2b2c2d2e2f30313233343536373839" {
		t.Errorf("QIMEI = %q", store.QIMEI)
	}
	if store.DeviceName != "Lagrange-3a3b3c" {
		t.Errorf("DeviceName = %q", store.DeviceName)
	}
	assertZeroed16(t, "A2Key", store.WLoginSigs.A2Key)
	assertZeroed16(t, "D2Key", store.WLoginSigs.D2Key)
	assertZeroed16(t, "A1Key", store.WLoginSigs.A1Key)
	assertZeroed16(t, "RandomKey", store.WLoginSigs.RandomKey)
	for name, value := range map[string][]byte{
		"A2": store.WLoginSigs.A2, "D2": store.WLoginSigs.D2, "A1": store.WLoginSigs.A1,
		"NoPicSig": store.WLoginSigs.NoPicSig, "KSID": store.WLoginSigs.KSID,
		"SuperKey": store.WLoginSigs.SuperKey, "STKey": store.WLoginSigs.STKey,
		"STWeb": store.WLoginSigs.STWeb, "ST": store.WLoginSigs.ST,
		"WTSessionTicket": store.WLoginSigs.WTSessionTicket, "WTSessionTicketKey": store.WLoginSigs.WTSessionTicketKey,
		"SKey": store.WLoginSigs.SKey,
	} {
		if value == nil || len(value) != 0 {
			t.Errorf("%s = %#v, want non-nil empty slice", name, value)
		}
	}
	if store.WLoginSigs.PSKey == nil || len(store.WLoginSigs.PSKey) != 0 {
		t.Errorf("PSKey = %#v, want empty map", store.WLoginSigs.PSKey)
	}
	if !reflect.DeepEqual(store.State, State{}) {
		t.Errorf("State = %#v", store.State)
	}

	for _, available := range []int{0, 16, 32, 40, 58} {
		if _, err := emptySessionStore(1, "", bytes.NewReader(make([]byte, available))); err == nil {
			t.Errorf("expected randomness failure after %d bytes", available)
		}
	}
	if _, err := EmptySessionStore(1, ""); err != nil {
		t.Fatalf("crypto/rand constructor: %v", err)
	}
}

func TestSessionStoreJSONRoundTripSignedArraysAndState(t *testing.T) {
	store := testSessionStore()
	const want = `{"uin":123456789,"password":"password","uid":"u","state":{"tlv104":[0,127,-128,-1],"tlv547":[],"keyExchangeSession":{"sessionTicket":[1,-1],"sessionKey":[-128,2]},"cookie":""},"wloginSigs":{"a2":[1,-1],"a2Key":[],"d2":[-128],"d2Key":[2],"a1":[],"a1Key":[3],"noPicSig":[4],"tgtgtKey":[5,-2],"ksid":[],"superKey":[6],"stKey":[],"stWeb":[7],"st":[8],"wtSessionTicket":[9],"wtSessionTicketKey":[],"randomKey":[10],"sKey":[11],"psKey":{"example.com":"pskey"}},"guid":[0,127,-128,-1],"androidId":"id","qimei":"q","deviceName":"dev"}`
	encoded, err := store.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	if encoded != want {
		t.Fatalf("JSON mismatch\n got: %s\nwant: %s", encoded, want)
	}
	standard, err := json.Marshal(store)
	if err != nil || string(standard) != want {
		t.Fatalf("json.Marshal = %s, %v", standard, err)
	}
	decoded, err := SessionStoreFromJSON(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, store) {
		t.Fatalf("round trip mismatch\n got: %#v\nwant: %#v", decoded, store)
	}
}

func TestSessionStoreToJSONDoesNotEscapeHTML(t *testing.T) {
	store := testSessionStore()
	store.Password = "p<&>"
	encoded, err := store.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(encoded, `"password":"p<&>"`) {
		t.Fatalf("ToJSON escaped HTML characters: %s", encoded)
	}
}

func TestSessionStoreStateDefaultsNullAndEmpty(t *testing.T) {
	encoded, err := json.Marshal(State{})
	if err != nil || string(encoded) != `{}` {
		t.Fatalf("empty State = %s, %v", encoded, err)
	}
	input := `{"tlv104":null,"tlv547":[],"tlv174":null,"keyExchangeSession":null,"cookie":null,"qrSig":[]}`
	var state State
	if err := json.Unmarshal([]byte(input), &state); err != nil {
		t.Fatal(err)
	}
	if state.TLV104 != nil || state.TLV174 != nil || state.KeyExchangeSession != nil || state.Cookie != nil {
		t.Fatalf("null state fields were retained: %#v", state)
	}
	if state.TLV547 == nil || len(state.TLV547) != 0 || state.QRSig == nil || len(state.QRSig) != 0 {
		t.Fatalf("explicit empty arrays became nil: %#v", state)
	}
	encoded, err = json.Marshal(state)
	if err != nil || string(encoded) != `{"tlv547":[],"qrSig":[]}` {
		t.Fatalf("state re-encoding = %s, %v", encoded, err)
	}
	cookie := ""
	state.Cookie = &cookie
	encoded, err = json.Marshal(state)
	if err != nil || !strings.Contains(string(encoded), `"cookie":""`) {
		t.Fatalf("non-nil empty cookie omitted: %s, %v", encoded, err)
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
	for _, name := range []string{"future", "UIN", "Password"} {
		invalid := copyRawFields(fields)
		invalid[name] = json.RawMessage("true")
		input, _ := json.Marshal(invalid)
		if _, err := SessionStoreFromJSON(string(input)); err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Errorf("top-level unknown %q: %v", name, err)
		}
	}
	for _, object := range []string{"state", "wloginSigs"} {
		var nested map[string]json.RawMessage
		if err := json.Unmarshal(fields[object], &nested); err != nil {
			t.Fatal(err)
		}
		nested["future"] = json.RawMessage("null")
		fieldsCopy := copyRawFields(fields)
		fieldsCopy[object], _ = json.Marshal(nested)
		input, _ := json.Marshal(fieldsCopy)
		if _, err := SessionStoreFromJSON(string(input)); err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Errorf("%s unknown key: %v", object, err)
		}
	}
	var stateFields map[string]json.RawMessage
	if err := json.Unmarshal(fields["state"], &stateFields); err != nil {
		t.Fatal(err)
	}
	var exchangeFields map[string]json.RawMessage
	if err := json.Unmarshal(stateFields["keyExchangeSession"], &exchangeFields); err != nil {
		t.Fatal(err)
	}
	exchangeFields["future"] = json.RawMessage("1")
	stateFields["keyExchangeSession"], _ = json.Marshal(exchangeFields)
	fields["state"], _ = json.Marshal(stateFields)
	input, _ := json.Marshal(fields)
	if _, err := SessionStoreFromJSON(string(input)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("key exchange unknown key: %v", err)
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
	for name := range fields {
		missing := copyRawFields(fields)
		delete(missing, name)
		input, _ := json.Marshal(missing)
		if _, err := SessionStoreFromJSON(string(input)); err == nil {
			t.Errorf("expected missing top-level field %q to fail", name)
		}
	}
	for _, name := range []string{"uin", "password", "uid", "state", "wloginSigs", "guid", "androidId", "qimei", "deviceName"} {
		nullFields := copyRawFields(fields)
		nullFields[name] = json.RawMessage("null")
		input, _ := json.Marshal(nullFields)
		target := cloneSession(t, testSessionStore())
		before := cloneSession(t, target)
		if err := json.Unmarshal(input, target); err == nil {
			t.Errorf("expected null %s to fail", name)
		}
		if !reflect.DeepEqual(target, before) {
			t.Errorf("null %s partially changed receiver", name)
		}
	}
	for _, invalid := range []string{`[128]`, `[-129]`, `[1.5]`, `["1"]`, `"AH+A/w=="`, `null`, `{}`} {
		invalidFields := copyRawFields(fields)
		invalidFields["guid"] = json.RawMessage(invalid)
		input, _ := json.Marshal(invalidFields)
		target := cloneSession(t, testSessionStore())
		before := cloneSession(t, target)
		if err := json.Unmarshal(input, target); err == nil {
			t.Errorf("invalid GUID array %s was accepted", invalid)
		}
		if !reflect.DeepEqual(target, before) {
			t.Errorf("invalid GUID %s partially changed receiver", invalid)
		}
	}

	var sigFields map[string]json.RawMessage
	if err := json.Unmarshal(fields["wloginSigs"], &sigFields); err != nil {
		t.Fatal(err)
	}
	for name := range sigFields {
		missing := copyRawFields(sigFields)
		delete(missing, name)
		invalid := copyRawFields(fields)
		invalid["wloginSigs"], _ = json.Marshal(missing)
		input, _ := json.Marshal(invalid)
		if _, err := SessionStoreFromJSON(string(input)); err == nil {
			t.Errorf("expected missing WLoginSigs field %q to fail", name)
		}
	}
}

func TestSessionStoreClearSelectiveAndAtomic(t *testing.T) {
	store := testSessionStore()
	before := cloneSession(t, store)
	random := make([]byte, 16)
	for i := range random {
		random[i] = byte(0xa0 + i)
	}
	if err := store.clearWithReader(bytes.NewReader(random)); err != nil {
		t.Fatal(err)
	}
	if store.UIN != before.UIN || store.Password != before.Password || store.UID != before.UID || store.AndroidID != before.AndroidID || store.QIMEI != before.QIMEI || store.DeviceName != before.DeviceName || !bytes.Equal(store.GUID, before.GUID) {
		t.Fatal("Clear changed identity or device fields")
	}
	for name, value := range map[string][]byte{"A2": store.WLoginSigs.A2, "D2": store.WLoginSigs.D2, "A1": store.WLoginSigs.A1} {
		if value == nil || len(value) != 0 {
			t.Errorf("%s = %#v after Clear", name, value)
		}
	}
	assertZeroed16(t, "D2Key", store.WLoginSigs.D2Key)
	assertZeroed16(t, "RandomKey", store.WLoginSigs.RandomKey)
	if !bytes.Equal(store.WLoginSigs.TGTGTKey, random) {
		t.Errorf("new TGTGTKey = %x", store.WLoginSigs.TGTGTKey)
	}
	if !bytes.Equal(store.WLoginSigs.A2Key, before.WLoginSigs.A2Key) || !bytes.Equal(store.WLoginSigs.A1Key, before.WLoginSigs.A1Key) || !bytes.Equal(store.WLoginSigs.NoPicSig, before.WLoginSigs.NoPicSig) || !bytes.Equal(store.WLoginSigs.SKey, before.WLoginSigs.SKey) || !reflect.DeepEqual(store.WLoginSigs.PSKey, before.WLoginSigs.PSKey) {
		t.Fatal("Clear changed fields that Kotlin preserves")
	}
	if !reflect.DeepEqual(store.State, State{}) {
		t.Fatalf("State after Clear = %#v", store.State)
	}

	failed := cloneSession(t, before)
	if err := failed.clearWithReader(failingReader{}); err == nil {
		t.Fatal("expected random source failure")
	}
	if !reflect.DeepEqual(failed, before) {
		t.Fatal("failed Clear changed receiver")
	}
}

func assertZeroed16(t *testing.T, name string, value []byte) {
	t.Helper()
	if len(value) != 16 || !bytes.Equal(value, make([]byte, 16)) {
		t.Errorf("%s = %v, want sixteen zero bytes", name, value)
	}
}

func testSessionStore() *SessionStore {
	cookie := ""
	return &SessionStore{
		UIN: 123456789, Password: "password", UID: "u",
		State: State{
			TLV104: []byte{0, 127, 128, 255}, TLV547: make([]byte, 0),
			KeyExchangeSession: &KeyExchangeSession{SessionTicket: []byte{1, 255}, SessionKey: []byte{128, 2}},
			Cookie:             &cookie,
		},
		WLoginSigs: WLoginSigs{
			A2: []byte{1, 255}, A2Key: make([]byte, 0), D2: []byte{128}, D2Key: []byte{2},
			A1: make([]byte, 0), A1Key: []byte{3}, NoPicSig: []byte{4}, TGTGTKey: []byte{5, 254},
			KSID: make([]byte, 0), SuperKey: []byte{6}, STKey: make([]byte, 0), STWeb: []byte{7}, ST: []byte{8},
			WTSessionTicket: []byte{9}, WTSessionTicketKey: make([]byte, 0), RandomKey: []byte{10}, SKey: []byte{11},
			PSKey: map[string]string{"example.com": "pskey"},
		},
		GUID: []byte{0, 127, 128, 255}, AndroidID: "id", QIMEI: "q", DeviceName: "dev",
	}
}

func cloneSession(t *testing.T, store *SessionStore) *SessionStore {
	t.Helper()
	encoded, err := store.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	clone, err := SessionStoreFromJSON(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return clone
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("random source failed")
}
