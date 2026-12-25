package aes

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"unicode/utf16"
)

// Mode selects an AES mode for the string and generic-factory helpers.
type Mode uint8

const (
	ModeECB Mode = iota
	ModeCBC
	ModeCTR
	ModeGCM
)

// Alternate mode names retained for readable call sites.
const (
	ECBMode = ModeECB
	CBCMode = ModeCBC
	CTRMode = ModeCTR
	GCMMode = ModeGCM
)

var ErrUnknownMode = errors.New("Unknown cipher mode")

// CreateECB is the factory counterpart of NewECB.
func CreateECB(key []byte, padding ...PaddingScheme) (*ECB, error) {
	return NewECB(key, padding...)
}

// CreateCBC is the factory counterpart of NewCBC.
func CreateCBC(key, iv []byte, padding ...PaddingScheme) (*CBC, error) {
	return NewCBC(key, iv, padding...)
}

// CreateCTR is the factory counterpart of NewCTR.
func CreateCTR(key, nonce []byte) (*CTR, error) { return NewCTR(key, nonce) }

// CreateGCM is the factory counterpart of NewGCM.
func CreateGCM(key []byte, tagSize ...TagSize) (*GCM, error) {
	return NewGCM(key, tagSize...)
}

// IsHardwareAccelerated matches the source helper. See HasAESNI for why this is false.
func IsHardwareAccelerated() bool { return HasAESNI() }

// GenerateKey returns a cryptographically random AES key of the requested size.
func GenerateKey(size KeySize) ([]byte, error) {
	if !IsValidKeySize(int(size)) {
		return nil, ErrInvalidKeySize
	}
	key := make([]byte, size.Bytes())
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, nil
}

// GenerateRandomIV returns a random IV. Its length defaults to 16 bytes.
func GenerateRandomIV(sizes ...int) ([]byte, error) {
	if len(sizes) > 1 {
		return nil, errors.New("aes: expected at most one IV size")
	}
	size := AESBlockSize
	if len(sizes) == 1 {
		size = sizes[0]
	}
	if size < 0 {
		return nil, errors.New("aes: negative IV size")
	}
	iv := make([]byte, size)
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	return iv, nil
}

// EncryptString encrypts UTF-8 plaintext. ivOrNonce is ignored by ECB, must be
// 16 bytes for CBC, is the counter nonce for CTR, and is the general GCM IV.
// GCM returns ciphertext||tag with a 16-byte tag, matching the source helper.
func EncryptString(mode Mode, plaintext string, key, ivOrNonce []byte, padding ...PaddingScheme) ([]byte, error) {
	data := []byte(plaintext)
	switch mode {
	case ModeECB:
		cipher, err := NewECB(key, padding...)
		if err != nil {
			return nil, err
		}
		return cipher.Encrypt(data)
	case ModeCBC:
		if len(ivOrNonce) != AESBlockSize {
			return nil, errors.New("CBC mode requires 16-byte IV")
		}
		cipher, err := NewCBC(key, ivOrNonce, padding...)
		if err != nil {
			return nil, err
		}
		return cipher.Encrypt(data)
	case ModeCTR:
		cipher, err := NewCTR(key, ivOrNonce)
		if err != nil {
			return nil, err
		}
		return cipher.Encrypt(data), nil
	case ModeGCM:
		cipher, err := NewGCM(key)
		if err != nil {
			return nil, err
		}
		result, err := cipher.Encrypt(data, ivOrNonce)
		if err != nil {
			return nil, err
		}
		return append(result.Ciphertext, result.Tag...), nil
	default:
		return nil, ErrUnknownMode
	}
}

// DecryptToString decrypts bytes and converts them to a UTF-8 Go string. GCM
// expects ciphertext||tag with a 16-byte tag, as in the source helper.
func DecryptToString(mode Mode, ciphertext, key, ivOrNonce []byte, padding ...PaddingScheme) (string, error) {
	var plaintext []byte
	switch mode {
	case ModeECB:
		cipher, err := NewECB(key, padding...)
		if err != nil {
			return "", err
		}
		plaintext, err = cipher.Decrypt(ciphertext)
		if err != nil {
			return "", err
		}
	case ModeCBC:
		if len(ivOrNonce) != AESBlockSize {
			return "", errors.New("CBC mode requires 16-byte IV")
		}
		cipher, err := NewCBC(key, ivOrNonce, padding...)
		if err != nil {
			return "", err
		}
		plaintext, err = cipher.Decrypt(ciphertext)
		if err != nil {
			return "", err
		}
	case ModeCTR:
		cipher, err := NewCTR(key, ivOrNonce)
		if err != nil {
			return "", err
		}
		plaintext = cipher.Decrypt(ciphertext)
	case ModeGCM:
		if len(ciphertext) < 16 {
			return "", errors.New("GCM ciphertext too short")
		}
		cipher, err := NewGCM(key)
		if err != nil {
			return "", err
		}
		plaintext, err = cipher.Decrypt(ciphertext[:len(ciphertext)-16], ivOrNonce, ciphertext[len(ciphertext)-16:])
		if err != nil {
			return "", err
		}
	default:
		return "", ErrUnknownMode
	}
	return string(plaintext), nil
}

// AESGCMEncrypt encrypts with general IV, AAD, and tag-size support.
func AESGCMEncrypt(key, plaintext, iv, aad []byte, tagSize ...TagSize) (EncryptResult, error) {
	return EncryptAuthenticated(key, plaintext, iv, aad, tagSize...)
}

// AESGCMDecrypt decrypts with general IV and AAD support.
func AESGCMDecrypt(key, ciphertext, iv, tag []byte, aad ...[]byte) ([]byte, error) {
	return DecryptAuthenticated(key, ciphertext, iv, tag, aad...)
}

// AESCTREncrypt encrypts with a fresh stateful CTR context.
func AESCTREncrypt(key, plaintext, nonce []byte) ([]byte, error) {
	cipher, err := NewCTR(key, nonce)
	if err != nil {
		return nil, err
	}
	return cipher.Encrypt(plaintext), nil
}

// AESCTRDecrypt decrypts with a fresh stateful CTR context.
func AESCTRDecrypt(key, ciphertext, nonce []byte) ([]byte, error) {
	cipher, err := NewCTR(key, nonce)
	if err != nil {
		return nil, err
	}
	return cipher.Decrypt(ciphertext), nil
}

// AESCBCEncryptWithIV encrypts with a fresh random 16-byte IV and returns
// ciphertext and IV separately.
func AESCBCEncryptWithIV(key, plaintext []byte, padding ...PaddingScheme) (ciphertext, iv []byte, err error) {
	iv, err = GenerateRandomIV()
	if err != nil {
		return nil, nil, err
	}
	cipher, err := NewCBC(key, iv, padding...)
	if err != nil {
		return nil, nil, err
	}
	ciphertext, err = cipher.Encrypt(plaintext)
	if err != nil {
		return nil, nil, err
	}
	return ciphertext, iv, nil
}

// BytesToBase64 returns standard padded RFC 4648 Base64.
func BytesToBase64(bytes []byte) string { return base64.StdEncoding.EncodeToString(bytes) }

var base64DecodeTable = func() (table [128]byte) {
	for i := range table {
		table[i] = 64
	}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	for i := range len(alphabet) {
		table[alphabet[i]] = byte(i)
	}
	return table
}()

// Base64ToBytes mirrors the source decoder, including its rejection of empty
// input and its validation of only the first two characters in each quartet.
// Standard Base64 produced by BytesToBase64 round-trips normally.
func Base64ToBytes(encoded string) ([]byte, error) {
	// Kotlin indexes UTF-16 code units, so use the same representation for
	// non-ASCII edge cases rather than ranging over UTF-8 bytes.
	units := utf16.Encode([]rune(encoded))
	if len(units) == 0 || len(units)%4 != 0 {
		return nil, errors.New("Invalid base64 string")
	}
	result := make([]byte, 0, len(units)/4*3)
	for i := 0; i < len(units); i += 4 {
		var sextets [4]uint16
		for j := 0; j < 4; j++ {
			if units[i+j] < 128 {
				sextets[j] = uint16(base64DecodeTable[units[i+j]])
			} else {
				sextets[j] = 64
			}
		}
		if sextets[0] == 64 || sextets[1] == 64 {
			return nil, errors.New("Invalid base64 character")
		}
		triple := uint32(sextets[0])<<18 | uint32(sextets[1])<<12
		if sextets[2] != 64 {
			triple |= uint32(sextets[2]) << 6
		}
		if sextets[3] != 64 {
			triple |= uint32(sextets[3])
		}
		result = append(result, byte(triple>>16))
		if units[i+2] != '=' {
			result = append(result, byte(triple>>8))
		}
		if units[i+3] != '=' {
			result = append(result, byte(triple))
		}
	}
	return result, nil
}

// CreateCipher replaces Kotlin's reified generic factory with a mode-selected
// factory. Its return type is any because GCM has a different Encrypt signature;
// callers should type-assert to *ECB, *CBC, *CTR, or *GCM. Typed constructors are
// preferable in new Go code.
func CreateCipher(mode Mode, key []byte, args ...any) (any, error) {
	switch mode {
	case ModeECB:
		padding := PaddingPKCS7
		if len(args) > 0 {
			value, ok := args[0].(PaddingScheme)
			if !ok {
				return nil, errors.New("aes: ECB argument must be PaddingScheme")
			}
			padding = value
		}
		return NewECB(key, padding)
	case ModeCBC:
		if len(args) == 0 {
			return nil, errors.New("aes: CBC requires an IV")
		}
		iv, ok := args[0].([]byte)
		if !ok {
			return nil, errors.New("aes: CBC first argument must be []byte IV")
		}
		padding := PaddingPKCS7
		if len(args) > 1 {
			value, ok := args[1].(PaddingScheme)
			if !ok {
				return nil, errors.New("aes: CBC second argument must be PaddingScheme")
			}
			padding = value
		}
		return NewCBC(key, iv, padding)
	case ModeCTR:
		if len(args) == 0 {
			return nil, errors.New("aes: CTR requires a nonce")
		}
		nonce, ok := args[0].([]byte)
		if !ok {
			return nil, errors.New("aes: CTR argument must be []byte nonce")
		}
		return NewCTR(key, nonce)
	case ModeGCM:
		size := Tag128
		if len(args) > 0 {
			value, ok := args[0].(TagSize)
			if !ok {
				return nil, errors.New("aes: GCM argument must be TagSize")
			}
			size = value
		}
		return NewGCM(key, size)
	default:
		return nil, ErrUnknownMode
	}
}
