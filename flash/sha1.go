package flash

import (
	"encoding/binary"
	"math/bits"
)

// sha1Stream exposes the un-finalized compression state required by
// sliceupload. The finalized whole-file digest is still computed by
// crypto/sha1; this implementation is only used for intermediate snapshots.
type sha1Stream struct {
	h       [5]uint32
	length  uint64
	buffer  [64]byte
	bufferN int
}

func newSHA1Stream() *sha1Stream {
	s := &sha1Stream{}
	s.Reset()
	return s
}

func (s *sha1Stream) Reset() {
	s.h = [5]uint32{0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476, 0xc3d2e1f0}
	s.length = 0
	s.bufferN = 0
}

func (s *sha1Stream) Write(data []byte) {
	s.length += uint64(len(data))
	if s.bufferN != 0 {
		needed := 64 - s.bufferN
		if len(data) < needed {
			copy(s.buffer[s.bufferN:], data)
			s.bufferN += len(data)
			return
		}
		copy(s.buffer[s.bufferN:], data[:needed])
		s.transform(s.buffer[:])
		s.bufferN = 0
		data = data[needed:]
	}
	for len(data) >= 64 {
		s.transform(data[:64])
		data = data[64:]
	}
	if len(data) != 0 {
		copy(s.buffer[:], data)
		s.bufferN = len(data)
	}
}

func (s *sha1Stream) transform(block []byte) {
	var words [80]uint32
	for i := 0; i < 16; i++ {
		words[i] = binary.BigEndian.Uint32(block[i*4:])
	}
	for i := 16; i < 80; i++ {
		words[i] = bits.RotateLeft32(words[i-3]^words[i-8]^words[i-14]^words[i-16], 1)
	}
	a, b, c, d, e := s.h[0], s.h[1], s.h[2], s.h[3], s.h[4]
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
		temporary := bits.RotateLeft32(a, 5) + f + e + constant + words[i]
		e, d, c, b, a = d, c, bits.RotateLeft32(b, 30), a, temporary
	}
	s.h[0] += a
	s.h[1] += b
	s.h[2] += c
	s.h[3] += d
	s.h[4] += e
}

func (s *sha1Stream) Snapshot(littleEndian bool) []byte {
	digest := make([]byte, 20)
	for i, word := range s.h {
		if littleEndian {
			binary.LittleEndian.PutUint32(digest[i*4:], word)
		} else {
			binary.BigEndian.PutUint32(digest[i*4:], word)
		}
	}
	return digest
}
