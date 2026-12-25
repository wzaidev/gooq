// Package aes implements Acidify's AES modes and compatibility helpers.
package aes

import (
	stdaes "crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
)

const (
	// AESBlockSize is the AES block size in bytes.
	AESBlockSize = 16
	// BlockSize is an idiomatic alias for AESBlockSize.
	BlockSize = AESBlockSize
	// MaxRoundKeys is the maximum number of AES round keys.
	MaxRoundKeys = 15
)

var (
	ErrInvalidKeySize = errors.New("Invalid AES key size. Must be 16, 24, or 32 bytes.")
	ErrInvalidRange   = errors.New("aes: invalid buffer range")
)

// KeySize identifies an AES key size. Its value is the key size in bytes.
type KeySize int

const (
	AES128 KeySize = 16
	AES192 KeySize = 24
	AES256 KeySize = 32
)

// Bytes returns the key size in bytes.
func (s KeySize) Bytes() int { return int(s) }

// GetKeySize returns the key size in bytes.
func GetKeySize(size KeySize) int { return size.Bytes() }

// GetBlockSize returns the AES block size in bytes.
func GetBlockSize() int { return AESBlockSize }

// IsValidKeySize reports whether size is a supported AES key length in bytes.
func IsValidKeySize(size int) bool { return size == 16 || size == 24 || size == 32 }

// GetNumRounds returns the number of AES rounds, or zero for an invalid key size.
func GetNumRounds(keySize KeySize) int {
	switch keySize {
	case AES128:
		return 10
	case AES192:
		return 12
	case AES256:
		return 14
	default:
		return 0
	}
}

// State is the AES 4x4 column-major state matrix.
type State [4][4]byte

// CreateState creates a zeroed AES state.
func CreateState() State { return State{} }

// BlockToState converts a 16-byte block to column-major state form.
func BlockToState(block []byte, state *State) error {
	if state == nil || len(block) < AESBlockSize {
		return ErrInvalidRange
	}
	for c := 0; c < 4; c++ {
		for r := 0; r < 4; r++ {
			state[r][c] = block[c*4+r]
		}
	}
	return nil
}

// StateToBlock converts column-major state form to a 16-byte block.
func StateToBlock(state *State, block []byte) error {
	if state == nil || len(block) < AESBlockSize {
		return ErrInvalidRange
	}
	for c := 0; c < 4; c++ {
		for r := 0; r < 4; r++ {
			block[c*4+r] = state[r][c]
		}
	}
	return nil
}

func gfMul2(a byte) byte {
	result := a << 1
	if a&0x80 != 0 {
		result ^= 0x1b
	}
	return result
}

func gfMul3(a byte) byte { return gfMul2(a) ^ a }

// GFMul multiplies two elements of the AES GF(2^8) field.
func GFMul(a, b byte) byte {
	var result byte
	for b != 0 {
		if b&1 != 0 {
			result ^= a
		}
		a = gfMul2(a)
		b >>= 1
	}
	return result
}

// SubBytes applies the AES forward S-box.
func SubBytes(state *State) {
	if state == nil {
		return
	}
	for r := range state {
		for c := range state[r] {
			state[r][c] = sbox[state[r][c]]
		}
	}
}

// InvSubBytes applies the AES inverse S-box.
func InvSubBytes(state *State) {
	if state == nil {
		return
	}
	for r := range state {
		for c := range state[r] {
			state[r][c] = invSbox[state[r][c]]
		}
	}
}

// ShiftRows applies the AES ShiftRows transformation.
func ShiftRows(state *State) {
	if state == nil {
		return
	}
	state[1] = [4]byte{state[1][1], state[1][2], state[1][3], state[1][0]}
	state[2] = [4]byte{state[2][2], state[2][3], state[2][0], state[2][1]}
	state[3] = [4]byte{state[3][3], state[3][0], state[3][1], state[3][2]}
}

// InvShiftRows applies the AES inverse ShiftRows transformation.
func InvShiftRows(state *State) {
	if state == nil {
		return
	}
	state[1] = [4]byte{state[1][3], state[1][0], state[1][1], state[1][2]}
	state[2] = [4]byte{state[2][2], state[2][3], state[2][0], state[2][1]}
	state[3] = [4]byte{state[3][1], state[3][2], state[3][3], state[3][0]}
}

// MixColumns applies the AES MixColumns transformation.
func MixColumns(state *State) {
	if state == nil {
		return
	}
	for c := 0; c < 4; c++ {
		s0, s1, s2, s3 := state[0][c], state[1][c], state[2][c], state[3][c]
		state[0][c] = gfMul2(s0) ^ gfMul3(s1) ^ s2 ^ s3
		state[1][c] = s0 ^ gfMul2(s1) ^ gfMul3(s2) ^ s3
		state[2][c] = s0 ^ s1 ^ gfMul2(s2) ^ gfMul3(s3)
		state[3][c] = gfMul3(s0) ^ s1 ^ s2 ^ gfMul2(s3)
	}
}

// InvMixColumns applies the AES inverse MixColumns transformation.
func InvMixColumns(state *State) {
	if state == nil {
		return
	}
	for c := 0; c < 4; c++ {
		s0, s1, s2, s3 := state[0][c], state[1][c], state[2][c], state[3][c]
		state[0][c] = GFMul(0x0e, s0) ^ GFMul(0x0b, s1) ^ GFMul(0x0d, s2) ^ GFMul(0x09, s3)
		state[1][c] = GFMul(0x09, s0) ^ GFMul(0x0e, s1) ^ GFMul(0x0b, s2) ^ GFMul(0x0d, s3)
		state[2][c] = GFMul(0x0d, s0) ^ GFMul(0x09, s1) ^ GFMul(0x0e, s2) ^ GFMul(0x0b, s3)
		state[3][c] = GFMul(0x0b, s0) ^ GFMul(0x0d, s1) ^ GFMul(0x09, s2) ^ GFMul(0x0e, s3)
	}
}

// AddRoundKey XORs a round key into state. The optional offset defaults to zero.
func AddRoundKey(state *State, roundKey []byte, offsets ...int) error {
	offset, err := optionalOffset(offsets)
	if err != nil {
		return err
	}
	if state == nil || offset < 0 || offset > len(roundKey) || len(roundKey)-offset < AESBlockSize {
		return ErrInvalidRange
	}
	for c := 0; c < 4; c++ {
		for r := 0; r < 4; r++ {
			state[r][c] ^= roundKey[offset+c*4+r]
		}
	}
	return nil
}

// KeySchedule retains Acidify's expanded-key inspection API while delegating
// actual AES block operations to Go's standard crypto/aes implementation.
type KeySchedule struct {
	expandedKey [240]byte
	numRounds   int
	keySize     KeySize
	block       cipher.Block
}

// ExpandKey validates key and constructs the AES key schedule.
func (s *KeySchedule) ExpandKey(key []byte) error {
	if !IsValidKeySize(len(key)) {
		return ErrInvalidKeySize
	}
	block, err := stdaes.NewCipher(key)
	if err != nil {
		return err
	}
	clear(s.expandedKey[:])
	copy(s.expandedKey[:], key)
	s.block = block
	s.keySize = KeySize(len(key))
	s.numRounds = GetNumRounds(s.keySize)

	keyWords := len(key) / 4
	totalWords := 4 * (s.numRounds + 1)
	for i := keyWords; i < totalWords; i++ {
		var temp [4]byte
		copy(temp[:], s.expandedKey[(i-1)*4:i*4])
		if i%keyWords == 0 {
			temp = [4]byte{temp[1], temp[2], temp[3], temp[0]}
			for j := range temp {
				temp[j] = sbox[temp[j]]
			}
			temp[0] ^= rcon[i/keyWords]
		} else if keyWords > 6 && i%keyWords == 4 {
			for j := range temp {
				temp[j] = sbox[temp[j]]
			}
		}
		for j := 0; j < 4; j++ {
			s.expandedKey[i*4+j] = s.expandedKey[(i-keyWords)*4+j] ^ temp[j]
		}
	}
	return nil
}

// NumRounds returns the number of rounds in the expanded schedule.
func (s *KeySchedule) NumRounds() int {
	if s == nil {
		return 0
	}
	return s.numRounds
}

// KeySize returns the key size in the expanded schedule.
func (s *KeySchedule) KeySize() KeySize {
	if s == nil {
		return 0
	}
	return s.keySize
}

// GetRoundKey returns a copy of one 16-byte round key.
func (s *KeySchedule) GetRoundKey(round int) ([]byte, error) {
	if s == nil || s.block == nil || round < 0 || round > s.numRounds {
		return nil, fmt.Errorf("aes: invalid round %d", round)
	}
	result := make([]byte, AESBlockSize)
	copy(result, s.expandedKey[round*16:(round+1)*16])
	return result, nil
}

// GetRoundKeyAt copies one round key into destination at an optional offset.
func (s *KeySchedule) GetRoundKeyAt(round int, destination []byte, offsets ...int) error {
	offset, err := optionalOffset(offsets)
	if err != nil {
		return err
	}
	roundKey, err := s.GetRoundKey(round)
	if err != nil {
		return err
	}
	if offset < 0 || offset > len(destination) || len(destination)-offset < AESBlockSize {
		return ErrInvalidRange
	}
	copy(destination[offset:], roundKey)
	return nil
}

func newKeySchedule(key []byte) (*KeySchedule, error) {
	schedule := &KeySchedule{}
	if err := schedule.ExpandKey(key); err != nil {
		return nil, err
	}
	return schedule, nil
}

func checkBlockRange(input []byte, inputOffset int, output []byte, outputOffset int) error {
	if inputOffset < 0 || outputOffset < 0 || inputOffset > len(input) || outputOffset > len(output) ||
		len(input)-inputOffset < AESBlockSize || len(output)-outputOffset < AESBlockSize {
		return ErrInvalidRange
	}
	return nil
}

// EncryptBlock encrypts one block using the standard AES implementation.
func EncryptBlock(input []byte, inputOffset int, output []byte, outputOffset int, schedule *KeySchedule) error {
	if schedule == nil || schedule.block == nil {
		return errors.New("aes: key schedule is not initialized")
	}
	if err := checkBlockRange(input, inputOffset, output, outputOffset); err != nil {
		return err
	}
	schedule.block.Encrypt(output[outputOffset:outputOffset+AESBlockSize], input[inputOffset:inputOffset+AESBlockSize])
	return nil
}

// DecryptBlock decrypts one block using the standard AES implementation.
func DecryptBlock(input []byte, inputOffset int, output []byte, outputOffset int, schedule *KeySchedule) error {
	if schedule == nil || schedule.block == nil {
		return errors.New("aes: key schedule is not initialized")
	}
	if err := checkBlockRange(input, inputOffset, output, outputOffset); err != nil {
		return err
	}
	schedule.block.Decrypt(output[outputOffset:outputOffset+AESBlockSize], input[inputOffset:inputOffset+AESBlockSize])
	return nil
}

// HasAESNI matches the source API. Go does not expose whether its selected AES
// implementation uses CPU instructions, so no capability claim is made.
func HasAESNI() bool { return false }

func optionalOffset(offsets []int) (int, error) {
	if len(offsets) > 1 {
		return 0, errors.New("aes: expected at most one offset")
	}
	if len(offsets) == 1 {
		return offsets[0], nil
	}
	return 0, nil
}

var rcon = [15]byte{0x00, 0x01, 0x02, 0x04, 0x08, 0x10, 0x20, 0x40, 0x80, 0x1b, 0x36}

var sbox = [256]byte{
	0x63, 0x7c, 0x77, 0x7b, 0xf2, 0x6b, 0x6f, 0xc5, 0x30, 0x01, 0x67, 0x2b, 0xfe, 0xd7, 0xab, 0x76,
	0xca, 0x82, 0xc9, 0x7d, 0xfa, 0x59, 0x47, 0xf0, 0xad, 0xd4, 0xa2, 0xaf, 0x9c, 0xa4, 0x72, 0xc0,
	0xb7, 0xfd, 0x93, 0x26, 0x36, 0x3f, 0xf7, 0xcc, 0x34, 0xa5, 0xe5, 0xf1, 0x71, 0xd8, 0x31, 0x15,
	0x04, 0xc7, 0x23, 0xc3, 0x18, 0x96, 0x05, 0x9a, 0x07, 0x12, 0x80, 0xe2, 0xeb, 0x27, 0xb2, 0x75,
	0x09, 0x83, 0x2c, 0x1a, 0x1b, 0x6e, 0x5a, 0xa0, 0x52, 0x3b, 0xd6, 0xb3, 0x29, 0xe3, 0x2f, 0x84,
	0x53, 0xd1, 0x00, 0xed, 0x20, 0xfc, 0xb1, 0x5b, 0x6a, 0xcb, 0xbe, 0x39, 0x4a, 0x4c, 0x58, 0xcf,
	0xd0, 0xef, 0xaa, 0xfb, 0x43, 0x4d, 0x33, 0x85, 0x45, 0xf9, 0x02, 0x7f, 0x50, 0x3c, 0x9f, 0xa8,
	0x51, 0xa3, 0x40, 0x8f, 0x92, 0x9d, 0x38, 0xf5, 0xbc, 0xb6, 0xda, 0x21, 0x10, 0xff, 0xf3, 0xd2,
	0xcd, 0x0c, 0x13, 0xec, 0x5f, 0x97, 0x44, 0x17, 0xc4, 0xa7, 0x7e, 0x3d, 0x64, 0x5d, 0x19, 0x73,
	0x60, 0x81, 0x4f, 0xdc, 0x22, 0x2a, 0x90, 0x88, 0x46, 0xee, 0xb8, 0x14, 0xde, 0x5e, 0x0b, 0xdb,
	0xe0, 0x32, 0x3a, 0x0a, 0x49, 0x06, 0x24, 0x5c, 0xc2, 0xd3, 0xac, 0x62, 0x91, 0x95, 0xe4, 0x79,
	0xe7, 0xc8, 0x37, 0x6d, 0x8d, 0xd5, 0x4e, 0xa9, 0x6c, 0x56, 0xf4, 0xea, 0x65, 0x7a, 0xae, 0x08,
	0xba, 0x78, 0x25, 0x2e, 0x1c, 0xa6, 0xb4, 0xc6, 0xe8, 0xdd, 0x74, 0x1f, 0x4b, 0xbd, 0x8b, 0x8a,
	0x70, 0x3e, 0xb5, 0x66, 0x48, 0x03, 0xf6, 0x0e, 0x61, 0x35, 0x57, 0xb9, 0x86, 0xc1, 0x1d, 0x9e,
	0xe1, 0xf8, 0x98, 0x11, 0x69, 0xd9, 0x8e, 0x94, 0x9b, 0x1e, 0x87, 0xe9, 0xce, 0x55, 0x28, 0xdf,
	0x8c, 0xa1, 0x89, 0x0d, 0xbf, 0xe6, 0x42, 0x68, 0x41, 0x99, 0x2d, 0x0f, 0xb0, 0x54, 0xbb, 0x16,
}

var invSbox = func() (result [256]byte) {
	for i, value := range sbox {
		result[value] = byte(i)
	}
	return result
}()
