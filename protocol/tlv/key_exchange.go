package tlv

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/aesgcm"
	"github.com/wzaidev/gooq/crypto/ecdh"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

var (
	keyExchangeVerifyHashKey = mustDecodeHex("e2733bf403149913cbf80c7a95168bd4ca6935ee53cd39764beebe2e007e3aee")
	keyExchangeServerPublic  = mustDecodeHex("049d1423332735980edabe7e9ea451b3395b6f35250db8fc56f25889f628cbae3e8e73077914071eeebc108f4e0170057792bb17aa303af652313d17c1ac815e79")
)

// KeyExchange holds the long-lived prime256v1 key pair from KeyExchange.kt.
type KeyExchange struct {
	mu      sync.RWMutex
	keyPair *ecdh.Provider
	cleared bool
}

func NewKeyExchange() (*KeyExchange, error) {
	keyPair, err := ecdh.GenerateKeyPair(ecdh.Prime256V1)
	if err != nil {
		return nil, err
	}
	exchange, err := NewKeyExchangeWithKeyPair(keyPair)
	if err != nil {
		keyPair.Clear()
		return nil, err
	}
	return exchange, nil
}

// NewKeyExchangeWithKeyPair transfers keyPair ownership to the returned codec
// on success. Clear invalidates both the codec and that provider.
func NewKeyExchangeWithKeyPair(keyPair *ecdh.Provider) (*KeyExchange, error) {
	if keyPair == nil {
		return nil, errors.New("tlv: nil key-exchange key pair")
	}
	if keyPair.Curve() != ecdh.Prime256V1 {
		return nil, errors.New("tlv: key exchange requires prime256v1")
	}
	return &KeyExchange{keyPair: keyPair}, nil
}

// Clear clears the owned private key and permanently invalidates this codec.
// Subsequent Build and Parse calls fail with ecdh.ErrProviderCleared.
func (k *KeyExchange) Clear() {
	if k == nil {
		return
	}
	k.mu.Lock()
	if !k.cleared {
		k.keyPair.Clear()
		k.cleared = true
	}
	k.mu.Unlock()
}

// KeyExchangeParams contains request values and optional deterministic AES-GCM
// nonces. Nil IVs generate fresh random nonces.
type KeyExchangeParams struct {
	UIN          int64
	GUID         []byte
	Timestamp    uint32
	SecretIV     []byte
	VerifyHashIV []byte
}

func encryptAESGCM(plain, key, iv []byte) ([]byte, error) {
	if iv == nil {
		return aesgcm.Encrypt(plain, key)
	}
	return aesgcm.EncryptWithIV(plain, key, iv)
}

func (k *KeyExchange) Build(params KeyExchangeParams) ([]byte, error) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.cleared {
		return nil, ecdh.ErrProviderCleared
	}
	publicKey := k.keyPair.PackPublic(false)
	sharedKey, err := k.keyPair.KeyExchange(keyExchangeServerPublic, false)
	if err != nil {
		return nil, err
	}
	defer wipeBytes(sharedKey)
	requestBuf, err := wire.Marshal(acidifyschemas.LoginKeyExchangeRequestBufSchema, wire.Message{
		"uin":  fmt.Sprintf("%d", params.UIN),
		"guid": params.GUID,
	})
	if err != nil {
		return nil, err
	}
	secret, err := encryptAESGCM(requestBuf, sharedKey, params.SecretIV)
	if err != nil {
		return nil, err
	}

	var verifyPacket binaryio.Writer
	_, _ = verifyPacket.Write(publicKey)
	verifyPacket.I32(1)
	_, _ = verifyPacket.Write(secret)
	verifyPacket.I32(0)
	verifyPacket.U32(params.Timestamp)
	verifyDigest := sha256.Sum256(verifyPacket.Bytes())
	verifyHash, err := encryptAESGCM(verifyDigest[:], keyExchangeVerifyHashKey, params.VerifyHashIV)
	if err != nil {
		return nil, err
	}

	return wire.Marshal(acidifyschemas.LoginKeyExchangeRequestSchema, wire.Message{
		"publicKey":  publicKey,
		"type":       uint32(1),
		"secret":     secret,
		"timestamp":  int64(params.Timestamp),
		"verifyHash": verifyHash,
	})
}

type KeyExchangeResult struct {
	SessionTicket []byte
	SessionKey    []byte
	Expiration    uint32
}

func (k *KeyExchange) Parse(payload []byte) (KeyExchangeResult, error) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.cleared {
		return KeyExchangeResult{}, ecdh.ErrProviderCleared
	}
	response, err := wire.Unmarshal(acidifyschemas.LoginKeyExchangeResponseSchema, payload)
	if err != nil {
		return KeyExchangeResult{}, err
	}
	publicKey, _ := response["publicKey"].([]byte)
	sharedKey, err := k.keyPair.KeyExchange(publicKey, false)
	if err != nil {
		return KeyExchangeResult{}, err
	}
	defer wipeBytes(sharedKey)
	encrypted, _ := response["secret"].([]byte)
	decrypted, err := aesgcm.Decrypt(encrypted, sharedKey)
	if err != nil {
		return KeyExchangeResult{}, err
	}
	defer wipeBytes(decrypted)
	secret, err := wire.Unmarshal(acidifyschemas.LoginKeyExchangeResponseSecretSchema, decrypted)
	if err != nil {
		return KeyExchangeResult{}, err
	}
	sessionKey, _ := secret["sessionKey"].([]byte)
	sessionTicket, _ := secret["sessionTicket"].([]byte)
	expiration, _ := secret["expiration"].(uint32)
	return KeyExchangeResult{
		SessionTicket: cloneBytes(sessionTicket), SessionKey: cloneBytes(sessionKey), Expiration: expiration,
	}, nil
}

func cloneBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	clone := make([]byte, len(value))
	copy(clone, value)
	return clone
}

func wipeBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
