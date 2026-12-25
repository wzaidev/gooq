package aes

import (
	"crypto/cipher"
	"errors"
)

// PaddingScheme identifies the block-padding convention used by ECB and CBC.
type PaddingScheme uint8

const (
	PaddingNone PaddingScheme = iota
	PaddingPKCS7
	PaddingZeros
	PaddingISO7816
)

// Source-name aliases are provided for callers ported directly from Kotlin.
const (
	NoPadding = PaddingNone
	PKCS7     = PaddingPKCS7
	Zeros     = PaddingZeros
	ISO7816   = PaddingISO7816
)

var (
	ErrUnalignedNoPadding = errors.New("Data length must be multiple of block size with no padding")
	ErrPaddingBufferSmall = errors.New("Buffer too small for padding")
	ErrInvalidPaddedLen   = errors.New("Invalid padded data length")
	ErrInvalidPKCS7       = errors.New("Invalid PKCS7 padding")
	ErrInvalidISO7816     = errors.New("Invalid ISO7816 padding")
	ErrInvalidECBLength   = errors.New("Invalid ciphertext length for ECB mode")
	ErrInvalidCBCLength   = errors.New("Invalid ciphertext length for CBC mode")
	ErrInvalidCBCIV       = errors.New("IV must be 16 bytes for CBC mode")
	ErrInvalidCTRNonce    = errors.New("Nonce too large for CTR mode")
	ErrInvalidPadding     = errors.New("aes: unknown padding scheme")
)

func paddingArgument(padding []PaddingScheme) (PaddingScheme, error) {
	if len(padding) > 1 {
		return 0, errors.New("aes: expected at most one padding scheme")
	}
	scheme := PaddingPKCS7
	if len(padding) == 1 {
		scheme = padding[0]
	}
	if scheme > PaddingISO7816 {
		return 0, ErrInvalidPadding
	}
	return scheme, nil
}

// ApplyPadding pads buffer[:dataLen] in place and returns the padded length.
func ApplyPadding(buffer []byte, dataLen int, scheme PaddingScheme) (int, error) {
	if dataLen < 0 || dataLen > len(buffer) {
		return 0, ErrInvalidRange
	}
	if scheme > PaddingISO7816 {
		return 0, ErrInvalidPadding
	}
	if scheme == PaddingNone {
		if dataLen%AESBlockSize != 0 {
			return 0, ErrUnalignedNoPadding
		}
		return dataLen, nil
	}

	paddingLen := AESBlockSize - dataLen%AESBlockSize
	if paddingLen == 0 {
		paddingLen = AESBlockSize
	}
	if dataLen+paddingLen > len(buffer) {
		return 0, ErrPaddingBufferSmall
	}

	switch scheme {
	case PaddingPKCS7:
		for i := dataLen; i < dataLen+paddingLen; i++ {
			buffer[i] = byte(paddingLen)
		}
	case PaddingZeros:
		clear(buffer[dataLen : dataLen+paddingLen])
	case PaddingISO7816:
		buffer[dataLen] = 0x80
		clear(buffer[dataLen+1 : dataLen+paddingLen])
	}
	return dataLen + paddingLen, nil
}

// RemovePadding validates and removes padding in buffer[:dataLen], returning
// the unpadded length. As in the source, zero padding removes all trailing zero
// bytes and therefore cannot preserve a plaintext's trailing zeros.
func RemovePadding(buffer []byte, dataLen int, scheme PaddingScheme) (int, error) {
	if dataLen < 0 || dataLen > len(buffer) {
		return 0, ErrInvalidRange
	}
	if scheme > PaddingISO7816 {
		return 0, ErrInvalidPadding
	}
	if scheme == PaddingNone || dataLen == 0 {
		return dataLen, nil
	}
	if dataLen%AESBlockSize != 0 {
		return 0, ErrInvalidPaddedLen
	}

	switch scheme {
	case PaddingPKCS7:
		paddingLen := int(buffer[dataLen-1])
		if paddingLen == 0 || paddingLen > AESBlockSize {
			return 0, ErrInvalidPKCS7
		}
		for _, value := range buffer[dataLen-paddingLen : dataLen] {
			if int(value) != paddingLen {
				return 0, ErrInvalidPKCS7
			}
		}
		return dataLen - paddingLen, nil
	case PaddingZeros:
		newLen := dataLen
		for newLen > 0 && buffer[newLen-1] == 0 {
			newLen--
		}
		return newLen, nil
	case PaddingISO7816:
		for i := dataLen - 1; i >= 0; i-- {
			if buffer[i] == 0x80 {
				return i, nil
			}
			if buffer[i] != 0 {
				return 0, ErrInvalidISO7816
			}
		}
		return 0, ErrInvalidISO7816
	default:
		return 0, ErrInvalidPadding
	}
}

// ECB implements Electronic Codebook mode.
type ECB struct {
	keySchedule *KeySchedule
	padding     PaddingScheme
}

// NewECB constructs ECB with PKCS#7 padding by default.
func NewECB(key []byte, padding ...PaddingScheme) (*ECB, error) {
	scheme, err := paddingArgument(padding)
	if err != nil {
		return nil, err
	}
	schedule, err := newKeySchedule(key)
	if err != nil {
		return nil, err
	}
	return &ECB{keySchedule: schedule, padding: scheme}, nil
}

// Encrypt pads and encrypts plaintext.
func (e *ECB) Encrypt(plaintext []byte) ([]byte, error) {
	result := make([]byte, len(plaintext)+AESBlockSize)
	copy(result, plaintext)
	paddedLen, err := ApplyPadding(result, len(plaintext), e.padding)
	if err != nil {
		return nil, err
	}
	for i := 0; i < paddedLen; i += AESBlockSize {
		if err := EncryptBlock(result, i, result, i, e.keySchedule); err != nil {
			return nil, err
		}
	}
	return result[:paddedLen], nil
}

// Decrypt decrypts ciphertext and removes the configured padding.
func (e *ECB) Decrypt(ciphertext []byte) ([]byte, error) {
	if len(ciphertext)%AESBlockSize != 0 {
		return nil, ErrInvalidECBLength
	}
	result := make([]byte, len(ciphertext))
	for i := 0; i < len(ciphertext); i += AESBlockSize {
		if err := DecryptBlock(ciphertext, i, result, i, e.keySchedule); err != nil {
			return nil, err
		}
	}
	unpaddedLen, err := RemovePadding(result, len(result), e.padding)
	if err != nil {
		return nil, err
	}
	return result[:unpaddedLen], nil
}

// CBC implements Cipher Block Chaining mode with a reusable initial IV.
type CBC struct {
	keySchedule *KeySchedule
	iv          [AESBlockSize]byte
	padding     PaddingScheme
}

// NewCBC constructs CBC with PKCS#7 padding by default.
func NewCBC(key, iv []byte, padding ...PaddingScheme) (*CBC, error) {
	if len(iv) != AESBlockSize {
		return nil, ErrInvalidCBCIV
	}
	scheme, err := paddingArgument(padding)
	if err != nil {
		return nil, err
	}
	schedule, err := newKeySchedule(key)
	if err != nil {
		return nil, err
	}
	result := &CBC{keySchedule: schedule, padding: scheme}
	copy(result.iv[:], iv)
	return result, nil
}

// Encrypt pads and encrypts plaintext using the IV supplied at construction or
// the most recent ResetIV call. Encrypt does not mutate that IV.
func (c *CBC) Encrypt(plaintext []byte) ([]byte, error) {
	result := make([]byte, len(plaintext)+AESBlockSize)
	copy(result, plaintext)
	paddedLen, err := ApplyPadding(result, len(plaintext), c.padding)
	if err != nil {
		return nil, err
	}
	result = result[:paddedLen]
	cipher.NewCBCEncrypter(c.keySchedule.block, c.iv[:]).CryptBlocks(result, result)
	return result, nil
}

// Decrypt decrypts ciphertext and removes the configured padding.
func (c *CBC) Decrypt(ciphertext []byte) ([]byte, error) {
	if len(ciphertext)%AESBlockSize != 0 {
		return nil, ErrInvalidCBCLength
	}
	result := make([]byte, len(ciphertext))
	if len(ciphertext) != 0 {
		cipher.NewCBCDecrypter(c.keySchedule.block, c.iv[:]).CryptBlocks(result, ciphertext)
	}
	unpaddedLen, err := RemovePadding(result, len(result), c.padding)
	if err != nil {
		return nil, err
	}
	return result[:unpaddedLen], nil
}

// ResetIV replaces the IV used by subsequent operations.
func (c *CBC) ResetIV(iv []byte) error {
	if len(iv) != AESBlockSize {
		return errors.New("IV must be 16 bytes")
	}
	copy(c.iv[:], iv)
	return nil
}

// CTR implements Acidify's stateful counter mode. Only the low 32 bits of the
// 16-byte counter are incremented, matching the source rather than cipher.NewCTR.
type CTR struct {
	keySchedule  *KeySchedule
	counter      [AESBlockSize]byte
	keystream    [AESBlockSize]byte
	keystreamPos int
}

// NewCTR constructs CTR. A nonce shorter than 16 bytes is left-aligned and the
// remaining bytes start at zero.
func NewCTR(key, nonce []byte) (*CTR, error) {
	if len(nonce) > AESBlockSize {
		return nil, ErrInvalidCTRNonce
	}
	schedule, err := newKeySchedule(key)
	if err != nil {
		return nil, err
	}
	result := &CTR{keySchedule: schedule, keystreamPos: AESBlockSize}
	copy(result.counter[:], nonce)
	return result, nil
}

func (c *CTR) generateKeystream() error {
	if err := EncryptBlock(c.counter[:], 0, c.keystream[:], 0, c.keySchedule); err != nil {
		return err
	}
	IncrementCounter(c.counter[:])
	c.keystreamPos = 0
	return nil
}

// ProcessBytes XORs len bytes with the continuing CTR keystream.
func (c *CTR) ProcessBytes(input []byte, inputOffset int, output []byte, outputOffset int, length int) error {
	if inputOffset < 0 || outputOffset < 0 || length < 0 || inputOffset > len(input) || outputOffset > len(output) ||
		length > len(input)-inputOffset || length > len(output)-outputOffset {
		return ErrInvalidRange
	}
	for length > 0 {
		if c.keystreamPos >= AESBlockSize {
			if err := c.generateKeystream(); err != nil {
				return err
			}
		}
		chunk := min(length, AESBlockSize-c.keystreamPos)
		for i := 0; i < chunk; i++ {
			output[outputOffset+i] = input[inputOffset+i] ^ c.keystream[c.keystreamPos+i]
		}
		inputOffset += chunk
		outputOffset += chunk
		length -= chunk
		c.keystreamPos += chunk
	}
	return nil
}

// Encrypt continues the stream and returns the encrypted bytes.
func (c *CTR) Encrypt(plaintext []byte) []byte { return c.process(plaintext) }

// Decrypt continues the stream and returns the decrypted bytes.
func (c *CTR) Decrypt(ciphertext []byte) []byte { return c.process(ciphertext) }

func (c *CTR) process(data []byte) []byte {
	result := make([]byte, len(data))
	_ = c.ProcessBytes(data, 0, result, 0, len(data))
	return result
}

// ResetCounter resets the counter and discards any unused keystream bytes.
func (c *CTR) ResetCounter(nonce []byte) error {
	if len(nonce) > AESBlockSize {
		return errors.New("Nonce too large")
	}
	clear(c.counter[:])
	copy(c.counter[:], nonce)
	clear(c.keystream[:])
	c.keystreamPos = AESBlockSize
	return nil
}
