package aes

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
)

const GCMBlockSize = 16

// TagSize is an AES-GCM authentication tag length in bytes.
type TagSize int

const (
	Tag96  TagSize = 12
	Tag104 TagSize = 13
	Tag112 TagSize = 14
	Tag120 TagSize = 15
	Tag128 TagSize = 16
)

// Source-name aliases for direct ports.
const (
	TAG_96  = Tag96
	TAG_104 = Tag104
	TAG_112 = Tag112
	TAG_120 = Tag120
	TAG_128 = Tag128
)

var (
	ErrInvalidTagSize    = errors.New("aes: GCM tag size must be 12, 13, 14, 15, or 16 bytes")
	ErrGCMAuthentication = errors.New("GCM authentication failed")
	ErrGCMNotInitialized = errors.New("aes: GCM context is not initialized")
)

// Bytes returns the tag size in bytes.
func (s TagSize) Bytes() int { return int(s) }

func (s TagSize) valid() bool { return s >= Tag96 && s <= Tag128 }

func tagSizeArgument(sizes []TagSize) (TagSize, error) {
	if len(sizes) > 1 {
		return 0, errors.New("aes: expected at most one GCM tag size")
	}
	size := Tag128
	if len(sizes) == 1 {
		size = sizes[0]
	}
	if !size.valid() {
		return 0, ErrInvalidTagSize
	}
	return size, nil
}

// GHashMultiplier implements GHASH multiplication in GF(2^128).
type GHashMultiplier struct {
	h [GCMBlockSize]byte
}

// SetHashKey sets H. As in the source, at least 16 bytes are required and any
// bytes after the first 16 are ignored.
func (g *GHashMultiplier) SetHashKey(hashKey []byte) error {
	if len(hashKey) < GCMBlockSize {
		return ErrInvalidRange
	}
	copy(g.h[:], hashKey[:GCMBlockSize])
	return nil
}

// Multiply replaces one 16-byte block with block*H. Offset defaults to zero.
func (g *GHashMultiplier) Multiply(block []byte, offsets ...int) error {
	offset, err := optionalOffset(offsets)
	if err != nil {
		return err
	}
	if offset < 0 || offset > len(block) || len(block)-offset < GCMBlockSize {
		return ErrInvalidRange
	}
	x0 := binary.BigEndian.Uint64(block[offset:])
	x1 := binary.BigEndian.Uint64(block[offset+8:])
	y0 := binary.BigEndian.Uint64(g.h[:])
	y1 := binary.BigEndian.Uint64(g.h[8:])
	var z0, z1 uint64
	x := [2]uint64{x0, x1}
	for i := 0; i < 128; i++ {
		word, bit := i/64, uint(63-i%64)
		if (x[word]>>bit)&1 != 0 {
			z0 ^= y0
			z1 ^= y1
		}
		lsb := y1&1 != 0
		y1 = y1>>1 | y0<<63
		y0 >>= 1
		if lsb {
			y0 ^= 0xe100000000000000
		}
	}
	binary.BigEndian.PutUint64(block[offset:], z0)
	binary.BigEndian.PutUint64(block[offset+8:], z1)
	return nil
}

// GHASH XORs and multiplies input into output. A final partial input block is
// zero-padded, exactly as in the source implementation.
func (g *GHashMultiplier) GHASH(output []byte, outputOffset int, input []byte, inputOffset int, length int) error {
	if outputOffset < 0 || inputOffset < 0 || length < 0 || outputOffset > len(output) || inputOffset > len(input) ||
		len(output)-outputOffset < GCMBlockSize || length > len(input)-inputOffset {
		return ErrInvalidRange
	}
	for length >= GCMBlockSize {
		for i := 0; i < GCMBlockSize; i++ {
			output[outputOffset+i] ^= input[inputOffset+i]
		}
		if err := g.Multiply(output, outputOffset); err != nil {
			return err
		}
		inputOffset += GCMBlockSize
		length -= GCMBlockSize
	}
	if length > 0 {
		var partial [GCMBlockSize]byte
		copy(partial[:], input[inputOffset:inputOffset+length])
		for i := 0; i < GCMBlockSize; i++ {
			output[outputOffset+i] ^= partial[i]
		}
		return g.Multiply(output, outputOffset)
	}
	return nil
}

// IncrementCounter increments the last four bytes as a big-endian uint32.
func IncrementCounter(counter []byte, offsets ...int) error {
	offset, err := optionalOffset(offsets)
	if err != nil {
		return err
	}
	if offset < 0 || offset > len(counter) || len(counter)-offset < GCMBlockSize {
		return ErrInvalidRange
	}
	for i := 15; i >= 12; i-- {
		counter[offset+i]++
		if counter[offset+i] != 0 {
			break
		}
	}
	return nil
}

// IncrementCounterBy adds amount to the last four bytes modulo 2^32.
func IncrementCounterBy(counter []byte, offset, amount int) error {
	if offset < 0 || offset > len(counter) || len(counter)-offset < GCMBlockSize {
		return ErrInvalidRange
	}
	value := binary.BigEndian.Uint32(counter[offset+12 : offset+16])
	binary.BigEndian.PutUint32(counter[offset+12:offset+16], value+uint32(amount))
	return nil
}

func checkUpdateRange(input []byte, inputOffset int, output []byte, outputOffset int, length int) error {
	if inputOffset < 0 || outputOffset < 0 || length < 0 || inputOffset > len(input) || outputOffset > len(output) ||
		length > len(input)-inputOffset || length > len(output)-outputOffset {
		return ErrInvalidRange
	}
	return nil
}

// GCTR applies the GCM counter transform beginning at icb.
func GCTR(input []byte, inputOffset int, output []byte, outputOffset int, length int, icb []byte, schedule *KeySchedule) error {
	if len(icb) < GCMBlockSize {
		return ErrInvalidRange
	}
	if schedule == nil || schedule.block == nil {
		return ErrGCMNotInitialized
	}
	if err := checkUpdateRange(input, inputOffset, output, outputOffset, length); err != nil {
		return err
	}
	if length == 0 {
		return nil
	}
	var counter [GCMBlockSize]byte
	copy(counter[:], icb[:GCMBlockSize])
	var keystream [GCMBlockSize]byte
	for length >= GCMBlockSize {
		if err := EncryptBlock(counter[:], 0, keystream[:], 0, schedule); err != nil {
			return err
		}
		for i := 0; i < GCMBlockSize; i++ {
			output[outputOffset+i] = input[inputOffset+i] ^ keystream[i]
		}
		_ = IncrementCounter(counter[:])
		inputOffset += GCMBlockSize
		outputOffset += GCMBlockSize
		length -= GCMBlockSize
	}
	if length > 0 {
		if err := EncryptBlock(counter[:], 0, keystream[:], 0, schedule); err != nil {
			return err
		}
		for i := 0; i < length; i++ {
			output[outputOffset+i] = input[inputOffset+i] ^ keystream[i]
		}
	}
	return nil
}

// GCMContext is the streaming GCM context exposed by the source. Call Init,
// then Start for each message. Update boundaries are significant, matching the
// source's GHASH and counter-update behavior; one-shot GCM is preferred for new code.
type GCMContext struct {
	keySchedule KeySchedule
	ghash       GHashMultiplier
	h           [GCMBlockSize]byte
	j0          [GCMBlockSize]byte
	counter     [GCMBlockSize]byte
	authTag     [GCMBlockSize]byte
	aadLen      uint64
	ctLen       uint64
	initialized bool
}

// Init initializes a context with an AES key.
func (c *GCMContext) Init(key []byte) error {
	if err := c.keySchedule.ExpandKey(key); err != nil {
		return err
	}
	clear(c.h[:])
	if err := EncryptBlock(c.h[:], 0, c.h[:], 0, &c.keySchedule); err != nil {
		return err
	}
	if err := c.ghash.SetHashKey(c.h[:]); err != nil {
		return err
	}
	c.initialized = true
	return nil
}

// Start begins a message. A 12-byte IV uses J0=IV||0^31||1; every other IV
// length, including zero, is hashed as specified by GCM.
func (c *GCMContext) Start(iv []byte) error {
	if !c.initialized {
		return ErrGCMNotInitialized
	}
	c.aadLen, c.ctLen = 0, 0
	clear(c.authTag[:])
	clear(c.j0[:])
	if len(iv) == 12 {
		copy(c.j0[:], iv)
		c.j0[12], c.j0[13], c.j0[14], c.j0[15] = 0, 0, 0, 1
	} else {
		if err := c.ghash.GHASH(c.j0[:], 0, iv, 0, len(iv)); err != nil {
			return err
		}
		var lenBlock [GCMBlockSize]byte
		binary.BigEndian.PutUint64(lenBlock[8:], uint64(len(iv))*8)
		if err := c.ghash.GHASH(c.j0[:], 0, lenBlock[:], 0, GCMBlockSize); err != nil {
			return err
		}
	}
	copy(c.counter[:], c.j0[:])
	return IncrementCounter(c.counter[:])
}

// UpdateAAD adds associated data to the authenticator.
func (c *GCMContext) UpdateAAD(aad []byte) error {
	if !c.initialized {
		return ErrGCMNotInitialized
	}
	if len(aad) == 0 {
		return nil
	}
	if err := c.ghash.GHASH(c.authTag[:], 0, aad, 0, len(aad)); err != nil {
		return err
	}
	c.aadLen += uint64(len(aad))
	return nil
}

// EncryptUpdate encrypts a segment and authenticates the resulting ciphertext.
func (c *GCMContext) EncryptUpdate(plaintext []byte, plaintextOffset int, ciphertext []byte, ciphertextOffset, length int) error {
	if !c.initialized {
		return ErrGCMNotInitialized
	}
	if length == 0 {
		return nil
	}
	if err := checkUpdateRange(plaintext, plaintextOffset, ciphertext, ciphertextOffset, length); err != nil {
		return err
	}
	if err := GCTR(plaintext, plaintextOffset, ciphertext, ciphertextOffset, length, c.counter[:], &c.keySchedule); err != nil {
		return err
	}
	if err := c.ghash.GHASH(c.authTag[:], 0, ciphertext, ciphertextOffset, length); err != nil {
		return err
	}
	if err := IncrementCounterBy(c.counter[:], 0, (length+15)/16); err != nil {
		return err
	}
	c.ctLen += uint64(length)
	return nil
}

// DecryptUpdate authenticates a ciphertext segment and decrypts it.
func (c *GCMContext) DecryptUpdate(ciphertext []byte, ciphertextOffset int, plaintext []byte, plaintextOffset, length int) error {
	if !c.initialized {
		return ErrGCMNotInitialized
	}
	if length == 0 {
		return nil
	}
	if err := checkUpdateRange(ciphertext, ciphertextOffset, plaintext, plaintextOffset, length); err != nil {
		return err
	}
	if err := c.ghash.GHASH(c.authTag[:], 0, ciphertext, ciphertextOffset, length); err != nil {
		return err
	}
	if err := GCTR(ciphertext, ciphertextOffset, plaintext, plaintextOffset, length, c.counter[:], &c.keySchedule); err != nil {
		return err
	}
	if err := IncrementCounterBy(c.counter[:], 0, (length+15)/16); err != nil {
		return err
	}
	c.ctLen += uint64(length)
	return nil
}

// Finish writes up to 16 bytes of the authentication tag at tagOffset.
func (c *GCMContext) Finish(tag []byte, offsets ...int) error {
	offset, err := optionalOffset(offsets)
	if err != nil {
		return err
	}
	if !c.initialized {
		return ErrGCMNotInitialized
	}
	if offset < 0 || offset > len(tag) {
		return ErrInvalidRange
	}
	var lenBlock [GCMBlockSize]byte
	binary.BigEndian.PutUint64(lenBlock[:8], c.aadLen*8)
	binary.BigEndian.PutUint64(lenBlock[8:], c.ctLen*8)
	if err := c.ghash.GHASH(c.authTag[:], 0, lenBlock[:], 0, GCMBlockSize); err != nil {
		return err
	}
	var finalTag [GCMBlockSize]byte
	if err := GCTR(c.authTag[:], 0, finalTag[:], 0, GCMBlockSize, c.j0[:], &c.keySchedule); err != nil {
		return err
	}
	tagLen := min(len(tag)-offset, GCMBlockSize)
	copy(tag[offset:offset+tagLen], finalTag[:tagLen])
	return nil
}

// Verify recomputes and compares at most the first 16 tag bytes, exactly like
// GcmHelper.verify. Consequently an empty tag and a valid 16-byte prefix with
// trailing bytes both return true; high-level APIs enforce their own tag sizes.
func (c *GCMContext) Verify(tag []byte, offsets ...int) (bool, error) {
	offset, err := optionalOffset(offsets)
	if err != nil {
		return false, err
	}
	if offset < 0 || offset > len(tag) {
		return false, ErrInvalidRange
	}
	var computed [GCMBlockSize]byte
	if err := c.Finish(computed[:]); err != nil {
		return false, err
	}
	tagLen := min(len(tag)-offset, GCMBlockSize)
	return subtle.ConstantTimeCompare(tag[offset:offset+tagLen], computed[:tagLen]) == 1, nil
}

// EncryptResult contains separate GCM ciphertext and authentication tag values.
type EncryptResult struct {
	Ciphertext []byte
	Tag        []byte
}

// GCM implements authenticated encryption with arbitrary IV lengths.
type GCM struct {
	ctx     GCMContext
	tagSize TagSize
}

// NewGCM constructs GCM with a 16-byte authentication tag by default.
func NewGCM(key []byte, tagSize ...TagSize) (*GCM, error) {
	size, err := tagSizeArgument(tagSize)
	if err != nil {
		return nil, err
	}
	result := &GCM{tagSize: size}
	if err := result.ctx.Init(key); err != nil {
		return nil, err
	}
	return result, nil
}

func optionalAAD(values [][]byte) ([]byte, error) {
	if len(values) > 1 {
		return nil, errors.New("aes: expected at most one AAD value")
	}
	if len(values) == 1 {
		return values[0], nil
	}
	return nil, nil
}

// Encrypt encrypts plaintext and authenticates optional AAD.
func (g *GCM) Encrypt(plaintext, iv []byte, aadValues ...[]byte) (EncryptResult, error) {
	aad, err := optionalAAD(aadValues)
	if err != nil {
		return EncryptResult{}, err
	}
	if err := g.ctx.Start(iv); err != nil {
		return EncryptResult{}, err
	}
	if err := g.ctx.UpdateAAD(aad); err != nil {
		return EncryptResult{}, err
	}
	ciphertext := make([]byte, len(plaintext))
	if err := g.ctx.EncryptUpdate(plaintext, 0, ciphertext, 0, len(plaintext)); err != nil {
		return EncryptResult{}, err
	}
	tag := make([]byte, g.tagSize.Bytes())
	if err := g.ctx.Finish(tag); err != nil {
		return EncryptResult{}, err
	}
	return EncryptResult{Ciphertext: ciphertext, Tag: tag}, nil
}

// Decrypt authenticates optional AAD and decrypts ciphertext. Tags of 12 through
// 16 bytes are accepted; the receiver's tagSize controls encryption only, as in the source.
func (g *GCM) Decrypt(ciphertext, iv, tag []byte, aadValues ...[]byte) ([]byte, error) {
	aad, err := optionalAAD(aadValues)
	if err != nil {
		return nil, err
	}
	if !TagSize(len(tag)).valid() {
		return nil, ErrGCMAuthentication
	}
	if err := g.ctx.Start(iv); err != nil {
		return nil, err
	}
	if err := g.ctx.UpdateAAD(aad); err != nil {
		return nil, err
	}
	plaintext := make([]byte, len(ciphertext))
	if err := g.ctx.DecryptUpdate(ciphertext, 0, plaintext, 0, len(ciphertext)); err != nil {
		return nil, err
	}
	verified, err := g.ctx.Verify(tag)
	if err != nil {
		return nil, err
	}
	if !verified {
		return nil, ErrGCMAuthentication
	}
	return plaintext, nil
}

// EncryptAuthenticated is one-shot authenticated encryption.
func EncryptAuthenticated(key, plaintext, iv, aad []byte, tagSize ...TagSize) (EncryptResult, error) {
	gcm, err := NewGCM(key, tagSize...)
	if err != nil {
		return EncryptResult{}, err
	}
	return gcm.Encrypt(plaintext, iv, aad)
}

// DecryptAuthenticated is one-shot authenticated decryption. The tag length is
// inferred from tag, matching the source helper.
func DecryptAuthenticated(key, ciphertext, iv, tag []byte, aadValues ...[]byte) ([]byte, error) {
	size := Tag128
	for _, candidate := range []TagSize{Tag96, Tag104, Tag112, Tag120, Tag128} {
		if int(candidate) == len(tag) {
			size = candidate
			break
		}
	}
	gcm, err := NewGCM(key, size)
	if err != nil {
		return nil, err
	}
	return gcm.Decrypt(ciphertext, iv, tag, aadValues...)
}
