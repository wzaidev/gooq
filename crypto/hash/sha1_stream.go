package hash

import (
	"encoding/binary"
	"errors"
	"math/bits"
)

const (
	Sha1BlockSize  = 64
	Sha1DigestSize = 20
)

var (
	ErrDigestTooSmall = errors.New("Digest array too small")
	ErrSHA1DigestSize = errors.New("Digest array must be of size 20")
	ErrInvalidUpdate  = errors.New("hash: invalid update length")
)

var sha1Padding = [64]byte{0x80}

// SHA1Stream exposes both finalized SHA-1 and the un-finalized compression
// state required by Acidify. Its zero value is ready for use.
type SHA1Stream struct {
	state       [5]uint32
	count       uint64 // bit count, modulo 2^64 as in the source's two uint32 words
	buffer      [Sha1BlockSize]byte
	initialized bool
}

// NewSHA1Stream constructs a reset SHA1Stream.
func NewSHA1Stream() *SHA1Stream {
	stream := &SHA1Stream{}
	stream.Reset()
	return stream
}

func (s *SHA1Stream) ensureInitialized() {
	if !s.initialized {
		s.Reset()
	}
}

// Reset restores the SHA-1 initial state and bit count.
func (s *SHA1Stream) Reset() {
	s.state = [5]uint32{0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476, 0xc3d2e1f0}
	s.count = 0
	clear(s.buffer[:])
	s.initialized = true
}

func (s *SHA1Stream) transform(block []byte) {
	var words [80]uint32
	for i := 0; i < 16; i++ {
		words[i] = binary.BigEndian.Uint32(block[i*4:])
	}
	for i := 16; i < 80; i++ {
		words[i] = bits.RotateLeft32(words[i-3]^words[i-8]^words[i-14]^words[i-16], 1)
	}
	a, b, c, d, e := s.state[0], s.state[1], s.state[2], s.state[3], s.state[4]
	for i := 0; i < 80; i++ {
		var f, constant uint32
		switch {
		case i < 20:
			f, constant = (b&c)|(^b&d), 0x5a827999
		case i < 40:
			f, constant = b^c^d, 0x6ed9eba1
		case i < 60:
			f, constant = (b&c)|(b&d)|(c&d), 0x8f1bbcdc
		default:
			f, constant = b^c^d, 0xca62c1d6
		}
		t := bits.RotateLeft32(a, 5) + f + e + constant + words[i]
		e, d, c, b, a = d, c, bits.RotateLeft32(b, 30), a, t
	}
	s.state[0] += a
	s.state[1] += b
	s.state[2] += c
	s.state[3] += d
	s.state[4] += e
}

// Update consumes the complete data slice, or its first length bytes when one
// explicit length is supplied. It mirrors the source's optional len parameter.
func (s *SHA1Stream) Update(data []byte, lengths ...int) error {
	if len(lengths) > 1 {
		return errors.New("hash: expected at most one update length")
	}
	length := len(data)
	if len(lengths) == 1 {
		length = lengths[0]
	}
	if length < 0 || length > len(data) {
		return ErrInvalidUpdate
	}
	s.ensureInitialized()
	data = data[:length]
	s.count += uint64(length) * 8

	index := int((s.count-uint64(length)*8)>>3) & 0x3f
	partLen := Sha1BlockSize - index
	consumed := 0
	if length >= partLen {
		copy(s.buffer[index:], data[:partLen])
		s.transform(s.buffer[:])
		consumed = partLen
		for consumed+Sha1BlockSize <= length {
			s.transform(data[consumed : consumed+Sha1BlockSize])
			consumed += Sha1BlockSize
		}
		index = 0
	}
	if consumed < length {
		copy(s.buffer[index:], data[consumed:length])
	}
	return nil
}

// Write implements io.Writer and consumes all data.
func (s *SHA1Stream) Write(data []byte) (int, error) {
	if err := s.Update(data); err != nil {
		return 0, err
	}
	return len(data), nil
}

// Hash writes the current, un-finalized state to digest. bigEndian selects
// big-endian bytes within each state word; false selects the source's
// little-endian output branch. Digest bytes after the first 20 are untouched.
func (s *SHA1Stream) Hash(digest []byte, bigEndian bool) error {
	if len(digest) < Sha1DigestSize {
		return ErrDigestTooSmall
	}
	s.ensureInitialized()
	for i, word := range s.state {
		if bigEndian {
			binary.BigEndian.PutUint32(digest[i*4:], word)
		} else {
			binary.LittleEndian.PutUint32(digest[i*4:], word)
		}
	}
	return nil
}

// Final applies SHA-1 padding and writes exactly one 20-byte big-endian digest.
// Like the source, it mutates the stream and requires an exact-size destination.
func (s *SHA1Stream) Final(digest []byte) error {
	if len(digest) != Sha1DigestSize {
		return ErrSHA1DigestSize
	}
	s.ensureInitialized()
	var lengthBytes [8]byte
	binary.BigEndian.PutUint64(lengthBytes[:], s.count)
	index := int(s.count>>3) & 0x3f
	padLen := 120 - index
	if index < 56 {
		padLen = 56 - index
	}
	if err := s.Update(sha1Padding[:padLen]); err != nil {
		return err
	}
	if err := s.Update(lengthBytes[:]); err != nil {
		return err
	}
	for i, word := range s.state {
		binary.BigEndian.PutUint32(digest[i*4:], word)
	}
	return nil
}
