package android

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
)

// SessionStore contains persistent Android login credentials, device identity,
// and transient protocol state. Its JSON representation is compatible with
// Acidify's AndroidSessionStore, including signed JSON byte arrays. Byte slices
// assigned directly become store-owned and may be overwritten by Clear or a
// successful replacement/unmarshal; use Clone for independent long-lived state.
type SessionStore struct {
	UIN        int64      `json:"uin"`
	Password   string     `json:"password"`
	UID        string     `json:"uid"`
	State      State      `json:"state"`
	WLoginSigs WLoginSigs `json:"wloginSigs"`
	GUID       []byte     `json:"guid"`
	AndroidID  string     `json:"androidId"`
	QIMEI      string     `json:"qimei"`
	DeviceName string     `json:"deviceName"`
}

// WLoginSigs contains tickets and keys used by Android WtLogin.
type WLoginSigs struct {
	A2                 []byte            `json:"a2"`
	A2Key              []byte            `json:"a2Key"`
	D2                 []byte            `json:"d2"`
	D2Key              []byte            `json:"d2Key"`
	A1                 []byte            `json:"a1"`
	A1Key              []byte            `json:"a1Key"`
	NoPicSig           []byte            `json:"noPicSig"`
	TGTGTKey           []byte            `json:"tgtgtKey"`
	KSID               []byte            `json:"ksid"`
	SuperKey           []byte            `json:"superKey"`
	STKey              []byte            `json:"stKey"`
	STWeb              []byte            `json:"stWeb"`
	ST                 []byte            `json:"st"`
	WTSessionTicket    []byte            `json:"wtSessionTicket"`
	WTSessionTicketKey []byte            `json:"wtSessionTicketKey"`
	RandomKey          []byte            `json:"randomKey"`
	SKey               []byte            `json:"sKey"`
	PSKey              map[string]string `json:"psKey"`
}

// State contains optional login and key-exchange state. Nil fields are omitted
// from JSON; a non-nil empty byte slice is encoded as an empty JSON array.
type State struct {
	TLV104             []byte              `json:"tlv104,omitempty"`
	TLV547             []byte              `json:"tlv547,omitempty"`
	TLV174             []byte              `json:"tlv174,omitempty"`
	KeyExchangeSession *KeyExchangeSession `json:"keyExchangeSession,omitempty"`
	Cookie             *string             `json:"cookie,omitempty"`
	QRSig              []byte              `json:"qrSig,omitempty"`
}

// KeyExchangeSession contains the temporary key-exchange ticket and key.
type KeyExchangeSession struct {
	SessionTicket []byte `json:"sessionTicket"`
	SessionKey    []byte `json:"sessionKey"`
}

// EmptySessionStore creates an empty Android credential store. Device values
// and TGTGTKey come from crypto/rand, in the same sizes and format as Acidify.
func EmptySessionStore(uin int64, password string) (*SessionStore, error) {
	return emptySessionStore(uin, password, rand.Reader)
}

func emptySessionStore(uin int64, password string, random io.Reader) (*SessionStore, error) {
	tgtgtKey, err := secureRandomBytes(random, 16)
	if err != nil {
		return nil, fmt.Errorf("android: generate TGTGT key: %w", err)
	}
	guid, err := secureRandomBytes(random, 16)
	if err != nil {
		return nil, fmt.Errorf("android: generate device GUID: %w", err)
	}
	androidIDBytes, err := secureRandomBytes(random, 8)
	if err != nil {
		return nil, fmt.Errorf("android: generate Android ID: %w", err)
	}
	qimeiBytes, err := secureRandomBytes(random, 18)
	if err != nil {
		return nil, fmt.Errorf("android: generate QIMEI: %w", err)
	}
	nameBytes, err := secureRandomBytes(random, 3)
	if err != nil {
		return nil, fmt.Errorf("android: generate device name: %w", err)
	}

	return &SessionStore{
		UIN:      uin,
		Password: password,
		UID:      "",
		State:    State{},
		WLoginSigs: WLoginSigs{
			A2:                 make([]byte, 0),
			A2Key:              make([]byte, 16),
			D2:                 make([]byte, 0),
			D2Key:              make([]byte, 16),
			A1:                 make([]byte, 0),
			A1Key:              make([]byte, 16),
			NoPicSig:           make([]byte, 0),
			TGTGTKey:           tgtgtKey,
			KSID:               make([]byte, 0),
			SuperKey:           make([]byte, 0),
			STKey:              make([]byte, 0),
			STWeb:              make([]byte, 0),
			ST:                 make([]byte, 0),
			WTSessionTicket:    make([]byte, 0),
			WTSessionTicketKey: make([]byte, 0),
			RandomKey:          make([]byte, 16),
			SKey:               make([]byte, 0),
			PSKey:              make(map[string]string),
		},
		GUID:       guid,
		AndroidID:  hex.EncodeToString(androidIDBytes),
		QIMEI:      hex.EncodeToString(qimeiBytes),
		DeviceName: "Lagrange-" + hex.EncodeToString(nameBytes),
	}, nil
}

func secureRandomBytes(random io.Reader, size int) ([]byte, error) {
	result := make([]byte, size)
	if _, err := io.ReadFull(random, result); err != nil {
		return nil, err
	}
	return result, nil
}

// Clear resets the credentials selected by Acidify and replaces transient
// protocol state. Other tickets, device identity, UIN, password, and UID remain
// unchanged. If randomness fails, the receiver is left unchanged. Byte arrays
// owned by the receiver are overwritten before detachment; immutable strings,
// clones, serialized output, and earlier runtime temporaries are not erased.
// Callers must synchronize Clear with direct field access and serialization.
func (s *SessionStore) Clear() error {
	return s.clearWithReader(rand.Reader)
}

func (s *SessionStore) clearWithReader(random io.Reader) error {
	// GUID may alias either selected credentials or transient State slices.
	// Clone before WLoginSigs.Clear, but assign only after randomness succeeds so
	// the failure path still leaves the entire receiver unchanged.
	guid := cloneBytes(s.GUID)
	if err := s.WLoginSigs.clearWithReader(random); err != nil {
		return err
	}
	wipeStateBytes(s.State)
	s.GUID = guid
	s.State = State{}
	return nil
}

// Clear resets A2, D2, A1 and their associated transient values as in Acidify.
// Fields not explicitly cleared by the Kotlin implementation are preserved.
func (w *WLoginSigs) Clear() error {
	return w.clearWithReader(rand.Reader)
}

func (w *WLoginSigs) clearWithReader(random io.Reader) error {
	tgtgtKey, err := secureRandomBytes(random, 16)
	if err != nil {
		return fmt.Errorf("android: refresh TGTGT key: %w", err)
	}
	// Acidify deliberately retains these fields. Their exported slices may
	// alias selected credentials or each other, including partial overlaps.
	retained := w.cloneClearRetained()
	for _, previous := range [][]byte{w.A2, w.D2, w.D2Key, w.A1, w.TGTGTKey, w.RandomKey} {
		wipeBytes(previous)
	}
	w.A2Key = retained.A2Key
	w.A1Key = retained.A1Key
	w.NoPicSig = retained.NoPicSig
	w.KSID = retained.KSID
	w.SuperKey = retained.SuperKey
	w.STKey = retained.STKey
	w.STWeb = retained.STWeb
	w.ST = retained.ST
	w.WTSessionTicket = retained.WTSessionTicket
	w.WTSessionTicketKey = retained.WTSessionTicketKey
	w.SKey = retained.SKey
	w.A2 = make([]byte, 0)
	w.D2 = make([]byte, 0)
	w.D2Key = make([]byte, 16)
	w.A1 = make([]byte, 0)
	w.TGTGTKey = tgtgtKey
	w.RandomKey = make([]byte, 16)
	return nil
}

func (w WLoginSigs) cloneClearRetained() WLoginSigs {
	return WLoginSigs{
		A2Key: cloneBytes(w.A2Key), A1Key: cloneBytes(w.A1Key),
		NoPicSig: cloneBytes(w.NoPicSig), KSID: cloneBytes(w.KSID),
		SuperKey: cloneBytes(w.SuperKey), STKey: cloneBytes(w.STKey),
		STWeb: cloneBytes(w.STWeb), ST: cloneBytes(w.ST),
		WTSessionTicket:    cloneBytes(w.WTSessionTicket),
		WTSessionTicketKey: cloneBytes(w.WTSessionTicketKey),
		SKey:               cloneBytes(w.SKey),
	}
}

func wipeStateBytes(state State) {
	for _, value := range [][]byte{state.TLV104, state.TLV547, state.TLV174, state.QRSig} {
		wipeBytes(value)
	}
	if state.KeyExchangeSession != nil {
		wipeBytes(state.KeyExchangeSession.SessionTicket)
		wipeBytes(state.KeyExchangeSession.SessionKey)
	}
}

func wipeWLoginSigsBytes(w WLoginSigs) {
	for _, value := range [][]byte{
		w.A2, w.A2Key, w.D2, w.D2Key, w.A1, w.A1Key, w.NoPicSig, w.TGTGTKey,
		w.KSID, w.SuperKey, w.STKey, w.STWeb, w.ST, w.WTSessionTicket,
		w.WTSessionTicketKey, w.RandomKey, w.SKey,
	} {
		wipeBytes(value)
	}
}

func wipeBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

// Clone returns a deep copy of persistent and transient session state. The
// caller must synchronize cloning with direct field mutation. The clone owns
// its byte slices, key-exchange pointer, cookie pointer, and PSKey map; clearing
// either store does not overwrite the other's arrays. Immutable strings and
// serialized copies remain subject to normal Go garbage collection.
func (s *SessionStore) Clone() *SessionStore {
	if s == nil {
		return nil
	}
	clone := *s
	clone.GUID = cloneBytes(s.GUID)
	clone.State = s.State.clone()
	clone.WLoginSigs = s.WLoginSigs.clone()
	return &clone
}

func (s State) clone() State {
	clone := s
	clone.TLV104 = cloneBytes(s.TLV104)
	clone.TLV547 = cloneBytes(s.TLV547)
	clone.TLV174 = cloneBytes(s.TLV174)
	clone.QRSig = cloneBytes(s.QRSig)
	if s.KeyExchangeSession != nil {
		exchange := &KeyExchangeSession{
			SessionTicket: cloneBytes(s.KeyExchangeSession.SessionTicket),
			SessionKey:    cloneBytes(s.KeyExchangeSession.SessionKey),
		}
		clone.KeyExchangeSession = exchange
	}
	if s.Cookie != nil {
		cookie := *s.Cookie
		clone.Cookie = &cookie
	}
	return clone
}

func (w WLoginSigs) clone() WLoginSigs {
	clone := w
	for _, field := range []struct {
		source *[]byte
		target *[]byte
	}{
		{&w.A2, &clone.A2}, {&w.A2Key, &clone.A2Key},
		{&w.D2, &clone.D2}, {&w.D2Key, &clone.D2Key},
		{&w.A1, &clone.A1}, {&w.A1Key, &clone.A1Key},
		{&w.NoPicSig, &clone.NoPicSig}, {&w.TGTGTKey, &clone.TGTGTKey},
		{&w.KSID, &clone.KSID}, {&w.SuperKey, &clone.SuperKey},
		{&w.STKey, &clone.STKey}, {&w.STWeb, &clone.STWeb}, {&w.ST, &clone.ST},
		{&w.WTSessionTicket, &clone.WTSessionTicket},
		{&w.WTSessionTicketKey, &clone.WTSessionTicketKey},
		{&w.RandomKey, &clone.RandomKey}, {&w.SKey, &clone.SKey},
	} {
		*field.target = cloneBytes(*field.source)
	}
	if w.PSKey != nil {
		clone.PSKey = make(map[string]string, len(w.PSKey))
		for domain, key := range w.PSKey {
			clone.PSKey[domain] = key
		}
	}
	return clone
}

func cloneBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	clone := make([]byte, len(value))
	copy(clone, value)
	return clone
}

// SessionStoreFromJSON decodes an Acidify AndroidSessionStore JSON object.
// Unknown keys are rejected at every nesting level. State's optional nullable
// fields may be absent or null; all other fields are required.
func SessionStoreFromJSON(input string) (*SessionStore, error) {
	store := &SessionStore{}
	if err := json.Unmarshal([]byte(input), store); err != nil {
		return nil, err
	}
	return store, nil
}

// ToJSON returns Acidify's compact JSON representation. The returned string is
// an independent secret-bearing copy. Callers must synchronize encoding with
// direct field mutation; Clone can provide a private snapshot.
func (s SessionStore) ToJSON() (string, error) {
	encoded, err := marshalJSON(s)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// MarshalJSON uses signed JSON byte arrays throughout the session model.
func (s SessionStore) MarshalJSON() ([]byte, error) {
	return marshalJSON(sessionStoreJSON{
		UIN:        s.UIN,
		Password:   s.Password,
		UID:        s.UID,
		State:      s.State,
		WLoginSigs: s.WLoginSigs,
		GUID:       signedByteArray(s.GUID),
		AndroidID:  s.AndroidID,
		QIMEI:      s.QIMEI,
		DeviceName: s.DeviceName,
	})
}

// UnmarshalJSON validates the complete document before replacing the receiver.
func (s *SessionStore) UnmarshalJSON(data []byte) error {
	fields, err := decodeJSONObject(data)
	if err != nil {
		return fmt.Errorf("android: decode SessionStore: %w", err)
	}
	if err := rejectUnknownFields(fields, "uin", "password", "uid", "state", "wloginSigs", "guid", "androidId", "qimei", "deviceName"); err != nil {
		return sessionStoreFieldError(err)
	}
	uin, err := requiredJSONField[int64](fields, "uin")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	password, err := requiredJSONField[string](fields, "password")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	uid, err := requiredJSONField[string](fields, "uid")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	state, err := requiredJSONField[State](fields, "state")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	sigs, err := requiredJSONField[WLoginSigs](fields, "wloginSigs")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	guid, err := requiredJSONField[signedByteArray](fields, "guid")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	androidID, err := requiredJSONField[string](fields, "androidId")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	qimei, err := requiredJSONField[string](fields, "qimei")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	deviceName, err := requiredJSONField[string](fields, "deviceName")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	wipeStateBytes(s.State)
	wipeWLoginSigsBytes(s.WLoginSigs)
	wipeBytes(s.GUID)
	*s = SessionStore{
		UIN:        uin,
		Password:   password,
		UID:        uid,
		State:      state,
		WLoginSigs: sigs,
		GUID:       []byte(guid),
		AndroidID:  androidID,
		QIMEI:      qimei,
		DeviceName: deviceName,
	}
	return nil
}

func sessionStoreFieldError(err error) error {
	return fmt.Errorf("android: decode SessionStore: %w", err)
}

// MarshalJSON encodes all WLoginSigs fields, including empty byte arrays.
func (w WLoginSigs) MarshalJSON() ([]byte, error) {
	psKey := w.PSKey
	if psKey == nil {
		psKey = map[string]string{}
	}
	return marshalJSON(wLoginSigsJSON{
		A2:                 signedByteArray(w.A2),
		A2Key:              signedByteArray(w.A2Key),
		D2:                 signedByteArray(w.D2),
		D2Key:              signedByteArray(w.D2Key),
		A1:                 signedByteArray(w.A1),
		A1Key:              signedByteArray(w.A1Key),
		NoPicSig:           signedByteArray(w.NoPicSig),
		TGTGTKey:           signedByteArray(w.TGTGTKey),
		KSID:               signedByteArray(w.KSID),
		SuperKey:           signedByteArray(w.SuperKey),
		STKey:              signedByteArray(w.STKey),
		STWeb:              signedByteArray(w.STWeb),
		ST:                 signedByteArray(w.ST),
		WTSessionTicket:    signedByteArray(w.WTSessionTicket),
		WTSessionTicketKey: signedByteArray(w.WTSessionTicketKey),
		RandomKey:          signedByteArray(w.RandomKey),
		SKey:               signedByteArray(w.SKey),
		PSKey:              psKey,
	})
}

// UnmarshalJSON rejects unknown keys and requires all eighteen WLoginSigs
// fields to be present and non-null.
func (w *WLoginSigs) UnmarshalJSON(data []byte) error {
	fields, err := decodeJSONObject(data)
	if err != nil {
		return fmt.Errorf("android: decode WLoginSigs: %w", err)
	}
	if err := rejectUnknownFields(fields, "a2", "a2Key", "d2", "d2Key", "a1", "a1Key", "noPicSig", "tgtgtKey", "ksid", "superKey", "stKey", "stWeb", "st", "wtSessionTicket", "wtSessionTicketKey", "randomKey", "sKey", "psKey"); err != nil {
		return wLoginSigsFieldError(err)
	}
	var decoded WLoginSigs
	for _, field := range []struct {
		name   string
		target *[]byte
	}{
		{name: "a2", target: &decoded.A2},
		{name: "a2Key", target: &decoded.A2Key},
		{name: "d2", target: &decoded.D2},
		{name: "d2Key", target: &decoded.D2Key},
		{name: "a1", target: &decoded.A1},
		{name: "a1Key", target: &decoded.A1Key},
		{name: "noPicSig", target: &decoded.NoPicSig},
		{name: "tgtgtKey", target: &decoded.TGTGTKey},
		{name: "ksid", target: &decoded.KSID},
		{name: "superKey", target: &decoded.SuperKey},
		{name: "stKey", target: &decoded.STKey},
		{name: "stWeb", target: &decoded.STWeb},
		{name: "st", target: &decoded.ST},
		{name: "wtSessionTicket", target: &decoded.WTSessionTicket},
		{name: "wtSessionTicketKey", target: &decoded.WTSessionTicketKey},
		{name: "randomKey", target: &decoded.RandomKey},
		{name: "sKey", target: &decoded.SKey},
	} {
		value, err := requiredJSONField[signedByteArray](fields, field.name)
		if err != nil {
			return wLoginSigsFieldError(err)
		}
		*field.target = []byte(value)
	}
	psKey, err := requiredJSONField[map[string]string](fields, "psKey")
	if err != nil {
		return wLoginSigsFieldError(err)
	}
	decoded.PSKey = psKey
	wipeWLoginSigsBytes(*w)
	*w = decoded
	return nil
}

func wLoginSigsFieldError(err error) error {
	return fmt.Errorf("android: decode WLoginSigs: %w", err)
}

// MarshalJSON omits nil default State fields while preserving non-nil empty
// byte arrays and explicitly non-nil empty cookie strings.
func (s State) MarshalJSON() ([]byte, error) {
	encoded := stateJSON{
		KeyExchangeSession: s.KeyExchangeSession,
		Cookie:             s.Cookie,
	}
	encoded.TLV104 = optionalSignedBytes(s.TLV104)
	encoded.TLV547 = optionalSignedBytes(s.TLV547)
	encoded.TLV174 = optionalSignedBytes(s.TLV174)
	encoded.QRSig = optionalSignedBytes(s.QRSig)
	return marshalJSON(encoded)
}

func optionalSignedBytes(value []byte) *signedByteArray {
	if value == nil {
		return nil
	}
	converted := signedByteArray(value)
	return &converted
}

// UnmarshalJSON accepts absent or null optional fields and rejects unknown keys.
func (s *State) UnmarshalJSON(data []byte) error {
	fields, err := decodeJSONObject(data)
	if err != nil {
		return fmt.Errorf("android: decode State: %w", err)
	}
	if err := rejectUnknownFields(fields, "tlv104", "tlv547", "tlv174", "keyExchangeSession", "cookie", "qrSig"); err != nil {
		return stateFieldError(err)
	}
	var decoded State
	for _, field := range []struct {
		name   string
		target *[]byte
	}{
		{name: "tlv104", target: &decoded.TLV104},
		{name: "tlv547", target: &decoded.TLV547},
		{name: "tlv174", target: &decoded.TLV174},
		{name: "qrSig", target: &decoded.QRSig},
	} {
		raw, ok := fields[field.name]
		if !ok || isJSONNull(raw) {
			continue
		}
		var value signedByteArray
		if err := json.Unmarshal(raw, &value); err != nil {
			return stateFieldError(fmt.Errorf("decode field %q: %w", field.name, err))
		}
		*field.target = []byte(value)
	}
	if raw, ok := fields["keyExchangeSession"]; ok && !isJSONNull(raw) {
		var session KeyExchangeSession
		if err := json.Unmarshal(raw, &session); err != nil {
			return stateFieldError(fmt.Errorf("decode field %q: %w", "keyExchangeSession", err))
		}
		decoded.KeyExchangeSession = &session
	}
	if raw, ok := fields["cookie"]; ok && !isJSONNull(raw) {
		var cookie string
		if err := json.Unmarshal(raw, &cookie); err != nil {
			return stateFieldError(fmt.Errorf("decode field %q: %w", "cookie", err))
		}
		decoded.Cookie = &cookie
	}
	wipeStateBytes(*s)
	*s = decoded
	return nil
}

func stateFieldError(err error) error {
	return fmt.Errorf("android: decode State: %w", err)
}

// MarshalJSON encodes both key-exchange byte arrays as signed numbers.
func (s KeyExchangeSession) MarshalJSON() ([]byte, error) {
	return marshalJSON(keyExchangeSessionJSON{
		SessionTicket: signedByteArray(s.SessionTicket),
		SessionKey:    signedByteArray(s.SessionKey),
	})
}

// UnmarshalJSON requires both key-exchange fields and rejects unknown keys.
func (s *KeyExchangeSession) UnmarshalJSON(data []byte) error {
	fields, err := decodeJSONObject(data)
	if err != nil {
		return fmt.Errorf("android: decode KeyExchangeSession: %w", err)
	}
	if err := rejectUnknownFields(fields, "sessionTicket", "sessionKey"); err != nil {
		return keyExchangeFieldError(err)
	}
	ticket, err := requiredJSONField[signedByteArray](fields, "sessionTicket")
	if err != nil {
		return keyExchangeFieldError(err)
	}
	key, err := requiredJSONField[signedByteArray](fields, "sessionKey")
	if err != nil {
		return keyExchangeFieldError(err)
	}
	wipeBytes(s.SessionTicket)
	wipeBytes(s.SessionKey)
	*s = KeyExchangeSession{SessionTicket: []byte(ticket), SessionKey: []byte(key)}
	return nil
}

func keyExchangeFieldError(err error) error {
	return fmt.Errorf("android: decode KeyExchangeSession: %w", err)
}

type sessionStoreJSON struct {
	UIN        int64           `json:"uin"`
	Password   string          `json:"password"`
	UID        string          `json:"uid"`
	State      State           `json:"state"`
	WLoginSigs WLoginSigs      `json:"wloginSigs"`
	GUID       signedByteArray `json:"guid"`
	AndroidID  string          `json:"androidId"`
	QIMEI      string          `json:"qimei"`
	DeviceName string          `json:"deviceName"`
}

type wLoginSigsJSON struct {
	A2                 signedByteArray   `json:"a2"`
	A2Key              signedByteArray   `json:"a2Key"`
	D2                 signedByteArray   `json:"d2"`
	D2Key              signedByteArray   `json:"d2Key"`
	A1                 signedByteArray   `json:"a1"`
	A1Key              signedByteArray   `json:"a1Key"`
	NoPicSig           signedByteArray   `json:"noPicSig"`
	TGTGTKey           signedByteArray   `json:"tgtgtKey"`
	KSID               signedByteArray   `json:"ksid"`
	SuperKey           signedByteArray   `json:"superKey"`
	STKey              signedByteArray   `json:"stKey"`
	STWeb              signedByteArray   `json:"stWeb"`
	ST                 signedByteArray   `json:"st"`
	WTSessionTicket    signedByteArray   `json:"wtSessionTicket"`
	WTSessionTicketKey signedByteArray   `json:"wtSessionTicketKey"`
	RandomKey          signedByteArray   `json:"randomKey"`
	SKey               signedByteArray   `json:"sKey"`
	PSKey              map[string]string `json:"psKey"`
}

type stateJSON struct {
	TLV104             *signedByteArray    `json:"tlv104,omitempty"`
	TLV547             *signedByteArray    `json:"tlv547,omitempty"`
	TLV174             *signedByteArray    `json:"tlv174,omitempty"`
	KeyExchangeSession *KeyExchangeSession `json:"keyExchangeSession,omitempty"`
	Cookie             *string             `json:"cookie,omitempty"`
	QRSig              *signedByteArray    `json:"qrSig,omitempty"`
}

type keyExchangeSessionJSON struct {
	SessionTicket signedByteArray `json:"sessionTicket"`
	SessionKey    signedByteArray `json:"sessionKey"`
}
