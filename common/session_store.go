package common

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// ErrIncompleteCredentials is returned when an A1/A2/D2 ticket is empty or a
// D2 key is not exactly 16 bytes, matching Acidify's validation contract.
var ErrIncompleteCredentials = errors.New("Incomplete login credentials")

// SessionStore contains the persistent PC login session and its transient key
// exchange state. The JSON representation is compatible with Kotlin's
// kotlinx.serialization: byte arrays are arrays of signed JSON bytes, not
// base64 strings.
//
// The exported fields mirror Kotlin's mutable data class. Compound operations,
// cloning, and JSON encoding are synchronized internally. Callers that directly
// read or write fields concurrently with other operations must provide external
// synchronization; Clone can be used to obtain a consistent private snapshot.
// Byte slices assigned directly become store-owned: Clear, credential replacement,
// and successful unmarshaling may overwrite their old backing arrays.
type SessionStore struct {
	mu sync.RWMutex

	UIN                              int64  `json:"uin"`
	UID                              string `json:"uid"`
	A2                               []byte `json:"a2"`
	D2                               []byte `json:"d2"`
	D2Key                            []byte `json:"d2Key"`
	TGTGT                            []byte `json:"tgtgt"`
	EncryptedA1                      []byte `json:"encryptedA1"`
	NoPicSig                         []byte `json:"noPicSig"`
	QRSig                            []byte `json:"qrSig"`
	GUID                             []byte `json:"guid"`
	DeviceName                       string `json:"deviceName"`
	CredentialsUpdatedAtEpochSeconds *int64 `json:"credentialsUpdatedAtEpochSeconds,omitempty"`

	// These fields are @Transient in Acidify and are never persisted.
	KeySig         []byte  `json:"-"`
	ExchangeKey    []byte  `json:"-"`
	UnusualCookies *string `json:"-"`
}

// EmptySessionOptions controls creation of a fresh session. These options are
// intentionally not applied by SessionStoreFromJSON: existing device names,
// including historical Lagrange- names, are never migrated implicitly.
type EmptySessionOptions struct {
	// DeviceName overrides the sanitized hostname default. Explicit names must be
	// 3-32 ASCII letters, digits, dots, dashes, or underscores and must not start
	// with Lagrange- (case-insensitive).
	DeviceName string
}

// EmptySessionStore creates an empty credential store with a zeroed 16-byte D2
// key, a cryptographically random 16-byte device GUID, and a device name derived
// from the local hostname. New sessions no longer advertise the implementation
// family through the historical Lagrange-<hex> device name.
func EmptySessionStore() (*SessionStore, error) {
	return EmptySessionStoreWithOptions(EmptySessionOptions{})
}

// EmptySessionStoreWithOptions creates a fresh session using options.DeviceName
// or a sanitized hostname when no override is supplied.
func EmptySessionStoreWithOptions(options EmptySessionOptions) (*SessionStore, error) {
	return emptySessionStoreWithOptions(rand.Reader, options, os.Hostname)
}

func emptySessionStore(random io.Reader) (*SessionStore, error) {
	return emptySessionStoreWithOptions(random, EmptySessionOptions{}, os.Hostname)
}

func emptySessionStoreWithOptions(random io.Reader, options EmptySessionOptions, hostname func() (string, error)) (*SessionStore, error) {
	name := strings.TrimSpace(options.DeviceName)
	if name == "" {
		host, err := hostname()
		if err == nil {
			name = sanitizeHostname(host)
		}
		if !validDeviceName(name) || implementationDeviceName(name) {
			name = "Linux-PC"
		}
	} else if err := validateNewDeviceName(name); err != nil {
		return nil, err
	}

	guid, err := secureRandomBytes(random, 16)
	if err != nil {
		return nil, fmt.Errorf("common: generate device GUID: %w", err)
	}
	return &SessionStore{
		A2:          make([]byte, 0),
		D2:          make([]byte, 0),
		D2Key:       make([]byte, 16),
		TGTGT:       make([]byte, 0),
		EncryptedA1: make([]byte, 0),
		NoPicSig:    make([]byte, 0),
		QRSig:       make([]byte, 0),
		GUID:        guid,
		DeviceName:  name,
	}, nil
}

func sanitizeHostname(hostname string) string {
	if dot := strings.IndexByte(hostname, '.'); dot >= 0 {
		hostname = hostname[:dot]
	}
	var name strings.Builder
	name.Grow(len(hostname))
	for i := 0; i < len(hostname) && name.Len() < 32; i++ {
		if deviceNameByte(hostname[i]) {
			name.WriteByte(hostname[i])
		}
	}
	return name.String()
}

func validateNewDeviceName(name string) error {
	if len(name) < 3 || len(name) > 32 {
		return fmt.Errorf("common: device name must be 3-32 characters")
	}
	if !validDeviceName(name) {
		return fmt.Errorf("common: device name may only contain ASCII letters, digits, dot, dash and underscore")
	}
	if implementationDeviceName(name) {
		return fmt.Errorf("common: new device name must not start with Lagrange-")
	}
	return nil
}

func validDeviceName(name string) bool {
	if len(name) < 3 || len(name) > 32 {
		return false
	}
	for i := 0; i < len(name); i++ {
		if !deviceNameByte(name[i]) {
			return false
		}
	}
	return true
}

func deviceNameByte(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' ||
		value >= '0' && value <= '9' || value == '.' || value == '-' || value == '_'
}

func implementationDeviceName(name string) bool {
	return len(name) >= len("Lagrange-") && strings.EqualFold(name[:len("Lagrange-")], "Lagrange-")
}

func secureRandomBytes(random io.Reader, size int) ([]byte, error) {
	result := make([]byte, size)
	if _, err := io.ReadFull(random, result); err != nil {
		return nil, err
	}
	return result, nil
}

// SessionStoreFromJSON decodes an Acidify SessionStore JSON object. Unlike
// AppInfo, SessionStore rejects unknown keys, as does Kotlin's default Json
// configuration. Every field except credentialsUpdatedAtEpochSeconds is
// required.
func SessionStoreFromJSON(input string) (*SessionStore, error) {
	store := &SessionStore{}
	if err := json.Unmarshal([]byte(input), store); err != nil {
		return nil, err
	}
	return store, nil
}

// Clear removes login credentials and transient key-exchange state. It keeps
// UIN, UID, GUID, and DeviceName unchanged, resets D2Key to sixteen zero bytes,
// and clears the credential update timestamp. Byte arrays owned by the store
// are overwritten before they are detached. This is best-effort reduction of
// residual copies, not a guarantee about strings, clones, serialized output,
// caller aliases, or earlier Go runtime/compiler temporaries.
func (s *SessionStore) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.CredentialsUpdatedAtEpochSeconds = nil
	// Exported slices may share arbitrary backing arrays. Preserve the retained
	// GUID before wiping any credential target, including partial overlaps.
	guid := cloneBytes(s.GUID)
	wipeSessionCredentialBytes(s)
	s.GUID = guid
	s.A2 = make([]byte, 0)
	s.D2 = make([]byte, 0)
	s.D2Key = make([]byte, 16)
	s.TGTGT = make([]byte, 0)
	s.EncryptedA1 = make([]byte, 0)
	s.NoPicSig = make([]byte, 0)
	s.QRSig = make([]byte, 0)
	s.KeySig = nil
	s.ExchangeKey = nil
	s.UnusualCookies = nil
}

func wipeSessionCredentialBytes(s *SessionStore) {
	for _, value := range [][]byte{
		s.A2, s.D2, s.D2Key, s.TGTGT, s.EncryptedA1, s.NoPicSig, s.QRSig,
		s.KeySig, s.ExchangeKey,
	} {
		wipeBytes(value)
	}
}

func wipeBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

// RefreshDeviceGUID replaces the device GUID with sixteen bytes from
// crypto/rand. If randomness fails, the existing GUID is left unchanged.
func (s *SessionStore) RefreshDeviceGUID() error {
	return s.refreshDeviceGUID(rand.Reader)
}

func (s *SessionStore) refreshDeviceGUID(random io.Reader) error {
	guid, err := secureRandomBytes(random, 16)
	if err != nil {
		return fmt.Errorf("common: refresh device GUID: %w", err)
	}
	s.mu.Lock()
	s.GUID = guid
	s.mu.Unlock()
	return nil
}

// UpdateCredentials atomically installs a complete credential set and records
// the current Unix time in seconds. Invalid input returns
// ErrIncompleteCredentials without changing the store or its timestamp. Input
// slices are copied so later caller mutations cannot alter the session.
func (s *SessionStore) UpdateCredentials(a1, a2, d2, d2Key []byte) error {
	if len(a1) == 0 || len(a2) == 0 || len(d2) == 0 || len(d2Key) != 16 {
		return ErrIncompleteCredentials
	}
	a1 = cloneBytes(a1)
	a2 = cloneBytes(a2)
	d2 = cloneBytes(d2)
	d2Key = cloneBytes(d2Key)

	s.mu.Lock()
	updatedAt := time.Now().Unix()
	// Snapshot every byte field retained by this operation before overwriting
	// replaced credentials. This also preserves partially overlapping slices.
	guid := cloneBytes(s.GUID)
	tgtgt := cloneBytes(s.TGTGT)
	noPicSig := cloneBytes(s.NoPicSig)
	qrSig := cloneBytes(s.QRSig)
	keySig := cloneBytes(s.KeySig)
	exchangeKey := cloneBytes(s.ExchangeKey)
	for _, previous := range [][]byte{s.EncryptedA1, s.A2, s.D2, s.D2Key} {
		wipeBytes(previous)
	}
	s.GUID = guid
	s.TGTGT = tgtgt
	s.NoPicSig = noPicSig
	s.QRSig = qrSig
	s.KeySig = keySig
	s.ExchangeKey = exchangeKey
	s.EncryptedA1 = a1
	s.A2 = a2
	s.D2 = d2
	s.D2Key = d2Key
	s.CredentialsUpdatedAtEpochSeconds = &updatedAt
	s.mu.Unlock()
	return nil
}

// Clone returns a deep, internally consistent copy, including transient state.
// The returned store has an independent lock and independent byte slices.
func (s *SessionStore) Clone() *SessionStore {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cloneLocked()
}

func (s *SessionStore) cloneLocked() *SessionStore {
	clone := &SessionStore{
		UIN:         s.UIN,
		UID:         s.UID,
		A2:          cloneBytes(s.A2),
		D2:          cloneBytes(s.D2),
		D2Key:       cloneBytes(s.D2Key),
		TGTGT:       cloneBytes(s.TGTGT),
		EncryptedA1: cloneBytes(s.EncryptedA1),
		NoPicSig:    cloneBytes(s.NoPicSig),
		QRSig:       cloneBytes(s.QRSig),
		GUID:        cloneBytes(s.GUID),
		DeviceName:  s.DeviceName,
		KeySig:      cloneBytes(s.KeySig),
		ExchangeKey: cloneBytes(s.ExchangeKey),
	}
	if s.CredentialsUpdatedAtEpochSeconds != nil {
		updatedAt := *s.CredentialsUpdatedAtEpochSeconds
		clone.CredentialsUpdatedAtEpochSeconds = &updatedAt
	}
	if s.UnusualCookies != nil {
		cookies := *s.UnusualCookies
		clone.UnusualCookies = &cookies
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

// ToJSON returns Acidify's compact JSON representation. Transient fields are
// omitted, and a nil credentialsUpdatedAtEpochSeconds is omitted because it has
// a default null value in Kotlin's non-encodeDefaults Json configuration.
func (s *SessionStore) ToJSON() (string, error) {
	encoded, err := marshalJSON(s)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// MarshalJSON implements json.Marshaler. It takes a deep, consistent snapshot
// while holding the read lock, then encodes without holding the lock. The
// returned JSON is an independent, caller-owned copy containing the secrets.
func (s *SessionStore) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	persistent := sessionStoreJSON{
		UIN:                              s.UIN,
		UID:                              s.UID,
		A2:                               jsonByteArray(cloneBytes(s.A2)),
		D2:                               jsonByteArray(cloneBytes(s.D2)),
		D2Key:                            jsonByteArray(cloneBytes(s.D2Key)),
		TGTGT:                            jsonByteArray(cloneBytes(s.TGTGT)),
		EncryptedA1:                      jsonByteArray(cloneBytes(s.EncryptedA1)),
		NoPicSig:                         jsonByteArray(cloneBytes(s.NoPicSig)),
		QRSig:                            jsonByteArray(cloneBytes(s.QRSig)),
		GUID:                             jsonByteArray(cloneBytes(s.GUID)),
		DeviceName:                       s.DeviceName,
		CredentialsUpdatedAtEpochSeconds: cloneInt64(s.CredentialsUpdatedAtEpochSeconds),
	}
	s.mu.RUnlock()
	return marshalJSON(persistent)
}

// UnmarshalJSON decodes into a temporary value and only replaces the receiver
// after the entire document has passed validation. Transient state is cleared,
// since it is not part of a serialized session.
func (s *SessionStore) UnmarshalJSON(data []byte) error {
	fields, err := decodeJSONObject(data)
	if err != nil {
		return fmt.Errorf("common: decode SessionStore: %w", err)
	}
	for name := range fields {
		if !isSessionStoreJSONField(name) {
			return fmt.Errorf("common: decode SessionStore: unknown field %q", name)
		}
	}

	uin, err := requiredJSONField[int64](fields, "uin")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	uid, err := requiredJSONField[string](fields, "uid")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	a2, err := requiredJSONField[jsonByteArray](fields, "a2")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	d2, err := requiredJSONField[jsonByteArray](fields, "d2")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	d2Key, err := requiredJSONField[jsonByteArray](fields, "d2Key")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	tgtgt, err := requiredJSONField[jsonByteArray](fields, "tgtgt")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	encryptedA1, err := requiredJSONField[jsonByteArray](fields, "encryptedA1")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	noPicSig, err := requiredJSONField[jsonByteArray](fields, "noPicSig")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	qrSig, err := requiredJSONField[jsonByteArray](fields, "qrSig")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	guid, err := requiredJSONField[jsonByteArray](fields, "guid")
	if err != nil {
		return sessionStoreFieldError(err)
	}
	deviceName, err := requiredJSONField[string](fields, "deviceName")
	if err != nil {
		return sessionStoreFieldError(err)
	}

	var updatedAt *int64
	if raw, ok := fields["credentialsUpdatedAtEpochSeconds"]; ok && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		var value int64
		if err := json.Unmarshal(raw, &value); err != nil {
			return sessionStoreFieldError(fmt.Errorf("decode field %q: %w", "credentialsUpdatedAtEpochSeconds", err))
		}
		updatedAt = &value
	}

	s.mu.Lock()
	wipeSessionCredentialBytes(s)
	s.UIN = uin
	s.UID = uid
	s.A2 = []byte(a2)
	s.D2 = []byte(d2)
	s.D2Key = []byte(d2Key)
	s.TGTGT = []byte(tgtgt)
	s.EncryptedA1 = []byte(encryptedA1)
	s.NoPicSig = []byte(noPicSig)
	s.QRSig = []byte(qrSig)
	s.GUID = []byte(guid)
	s.DeviceName = deviceName
	s.CredentialsUpdatedAtEpochSeconds = updatedAt
	s.KeySig = nil
	s.ExchangeKey = nil
	s.UnusualCookies = nil
	s.mu.Unlock()
	return nil
}

func sessionStoreFieldError(err error) error {
	return fmt.Errorf("common: decode SessionStore: %w", err)
}

func isSessionStoreJSONField(name string) bool {
	switch name {
	case "uin", "uid", "a2", "d2", "d2Key", "tgtgt", "encryptedA1",
		"noPicSig", "qrSig", "guid", "deviceName", "credentialsUpdatedAtEpochSeconds":
		return true
	default:
		return false
	}
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

type sessionStoreJSON struct {
	UIN                              int64         `json:"uin"`
	UID                              string        `json:"uid"`
	A2                               jsonByteArray `json:"a2"`
	D2                               jsonByteArray `json:"d2"`
	D2Key                            jsonByteArray `json:"d2Key"`
	TGTGT                            jsonByteArray `json:"tgtgt"`
	EncryptedA1                      jsonByteArray `json:"encryptedA1"`
	NoPicSig                         jsonByteArray `json:"noPicSig"`
	QRSig                            jsonByteArray `json:"qrSig"`
	GUID                             jsonByteArray `json:"guid"`
	DeviceName                       string        `json:"deviceName"`
	CredentialsUpdatedAtEpochSeconds *int64        `json:"credentialsUpdatedAtEpochSeconds,omitempty"`
}

// jsonByteArray reproduces ByteArraySerializer: each Kotlin Byte is emitted as
// a signed number in [-128, 127]. It deliberately does not use []byte's default
// encoding/json base64 representation.
type jsonByteArray []byte

func (b jsonByteArray) MarshalJSON() ([]byte, error) {
	if len(b) == 0 {
		return []byte("[]"), nil
	}
	signed := make([]int8, len(b))
	defer func() {
		for i := range signed {
			signed[i] = 0
		}
	}()
	for i, value := range b {
		signed[i] = int8(value)
	}
	return json.Marshal(signed)
}

func (b *jsonByteArray) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return fmt.Errorf("byte array must not be null")
	}
	var signed []int8
	defer func() {
		for i := range signed {
			signed[i] = 0
		}
	}()
	if err := json.Unmarshal(data, &signed); err != nil {
		return fmt.Errorf("decode signed byte array: %w", err)
	}
	decoded := make([]byte, len(signed))
	for i, value := range signed {
		decoded[i] = byte(value)
	}
	*b = jsonByteArray(decoded)
	return nil
}

func marshalJSON(value any) ([]byte, error) {
	var output bytes.Buffer
	encoder := json.NewEncoder(&output)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(output.Bytes(), []byte("\n")), nil
}
