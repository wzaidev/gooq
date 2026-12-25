// Package aesgcm implements Acidify's AES-GCM envelope format.
package aesgcm

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
)

const (
	IVSize  = 12
	TagSize = 16
)

var (
	ErrInvalidIV     = errors.New("AES-GCM IV must be 12 bytes")
	ErrShortEnvelope = errors.New("AES-GCM envelope must be at least 28 bytes")
)

// Encrypt returns iv || ciphertext || tag. If iv is omitted, a fresh 12-byte
// IV is read from crypto/rand. At most one explicit IV may be supplied.
func Encrypt(data, key []byte, iv ...[]byte) ([]byte, error) {
	if len(iv) > 1 {
		return nil, errors.New("AES-GCM accepts at most one IV")
	}
	var nonce []byte
	if len(iv) == 1 {
		nonce = iv[0]
	} else {
		nonce = make([]byte, IVSize)
		if _, err := rand.Read(nonce); err != nil {
			return nil, err
		}
	}
	return EncryptWithIV(data, key, nonce)
}

// EncryptWithIV encrypts with an explicit 12-byte IV and returns
// iv || ciphertext || 16-byte authentication tag.
func EncryptWithIV(data, key, iv []byte) ([]byte, error) {
	if len(iv) != IVSize {
		return nil, ErrInvalidIV
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, IVSize, IVSize+len(data)+TagSize)
	copy(out, iv)
	out = gcm.Seal(out, iv, data, nil)
	return out, nil
}

// Decrypt authenticates and decrypts an iv || ciphertext || tag envelope.
func Decrypt(data, key []byte) ([]byte, error) {
	if len(data) < IVSize+TagSize {
		return nil, ErrShortEnvelope
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	iv := data[:IVSize]
	sealed := data[IVSize:]
	return gcm.Open(nil, iv, sealed, nil)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
