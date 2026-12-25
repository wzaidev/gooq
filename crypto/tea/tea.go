// Package tea implements QQ's padded TEA transport cipher.
package tea

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
)

var ErrInvalidKey = errors.New("tea: key must contain 16 bytes")
var ErrDecrypt = errors.New("tea: decrypt failed")

func CipherLength(n int) int { return (10 - ((n + 1) & 7)) + n + 7 }
func PlainLength(n int) int  { return n - ((n & 7) + 3) - 7 }

func encipher(block, key []byte) {
	v0, v1 := binary.BigEndian.Uint32(block), binary.BigEndian.Uint32(block[4:])
	k0, k1 := binary.BigEndian.Uint32(key), binary.BigEndian.Uint32(key[4:])
	k2, k3 := binary.BigEndian.Uint32(key[8:]), binary.BigEndian.Uint32(key[12:])
	var sum uint32
	for i := 0; i < 16; i++ {
		sum += 0x9e3779b9
		v0 += ((v1 << 4) + k0) ^ (v1 + sum) ^ ((v1 >> 5) + k1)
		v1 += ((v0 << 4) + k2) ^ (v0 + sum) ^ ((v0 >> 5) + k3)
	}
	binary.BigEndian.PutUint32(block, v0)
	binary.BigEndian.PutUint32(block[4:], v1)
}

func decipher(block, key []byte) {
	v0, v1 := binary.BigEndian.Uint32(block), binary.BigEndian.Uint32(block[4:])
	k0, k1 := binary.BigEndian.Uint32(key), binary.BigEndian.Uint32(key[4:])
	k2, k3 := binary.BigEndian.Uint32(key[8:]), binary.BigEndian.Uint32(key[12:])
	sum := uint32(0xe3779b90)
	for i := 0; i < 16; i++ {
		v1 -= ((v0 << 4) + k2) ^ (v0 + sum) ^ ((v0 >> 5) + k3)
		v0 -= ((v1 << 4) + k0) ^ (v1 + sum) ^ ((v1 >> 5) + k1)
		sum -= 0x9e3779b9
	}
	binary.BigEndian.PutUint32(block, v0)
	binary.BigEndian.PutUint32(block[4:], v1)
}

// Encrypt encrypts data using crypto/rand for transport padding.
func Encrypt(data, key []byte) ([]byte, error) { return encrypt(data, key, nil) }

func encrypt(data, key, random []byte) ([]byte, error) {
	if len(key) != 16 {
		return nil, ErrInvalidKey
	}
	pad := (len(data) + 10) % 8
	if pad != 0 {
		pad = 8 - pad
	}
	noise := make([]byte, pad+3)
	if random == nil {
		if _, err := rand.Read(noise); err != nil {
			return nil, err
		}
	} else {
		if len(random) != 8 {
			return nil, errors.New("tea: deterministic random source must be eight bytes")
		}
		for i := range noise {
			noise[i] = random[i%8]
		}
	}
	return encryptSession(data, key, noise)
}

// Decrypt validates the header and all seven trailing zero bytes.
func Decrypt(data, key []byte) ([]byte, error) { return decryptSession(data, key) }
