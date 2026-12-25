package snowluma

import (
	"crypto/md5"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/bits"
	"os"
)

const (
	// VideoSHA1BlockSize is the Highway main-video snapshot interval.
	VideoSHA1BlockSize = 1024 * 1024
	sha1WordSize       = 64
)

// MediaHashes contains ordinary whole-file hashes and, for video, the Highway
// extend hash list. SHA1Blocks contains an un-finalized little-endian SHA1
// state after every complete 1 MiB prefix, followed by the finalized whole-file
// SHA1. Thus an exact 1 MiB file has two entries, not one.
type MediaHashes struct {
	MD5        []byte
	SHA1       []byte
	MD5Hex     string
	SHA1Hex    string
	SHA1Blocks [][]byte
}

// ComputeMediaHashes hashes a buffer and computes its main-video SHA1 states.
func ComputeMediaHashes(data []byte) MediaHashes {
	md5Sum := md5.Sum(data)
	sha1Sum := sha1.Sum(data)
	state := newSHA1State()
	full := len(data) / VideoSHA1BlockSize * VideoSHA1BlockSize
	blocks := make([][]byte, 0, full/VideoSHA1BlockSize+1)
	for offset := 0; offset < full; offset += VideoSHA1BlockSize {
		state.writeFullBlocks(data[offset : offset+VideoSHA1BlockSize])
		blocks = append(blocks, state.snapshotLittleEndian())
	}
	blocks = append(blocks, append([]byte(nil), sha1Sum[:]...))
	return MediaHashes{
		MD5: append([]byte(nil), md5Sum[:]...), SHA1: blocks[len(blocks)-1],
		MD5Hex: hex.EncodeToString(md5Sum[:]), SHA1Hex: hex.EncodeToString(sha1Sum[:]), SHA1Blocks: blocks,
	}
}

// HashVideo streams a main video in one sequential pass. It never buffers more
// than one 1 MiB chunk and is byte-identical to ComputeMediaHashes.
func HashVideo(reader io.Reader) (MediaHashes, error) {
	if reader == nil {
		return MediaHashes{}, errors.New("snowluma media: nil video hash reader")
	}
	md5Hash := md5.New()
	sha1Hash := sha1.New()
	state := newSHA1State()
	blocks := make([][]byte, 0, 2)
	buf := make([]byte, VideoSHA1BlockSize)
	for {
		n, err := io.ReadFull(reader, buf)
		if n > 0 {
			_, _ = md5Hash.Write(buf[:n])
			_, _ = sha1Hash.Write(buf[:n])
			if n == VideoSHA1BlockSize {
				state.writeFullBlocks(buf[:n])
				blocks = append(blocks, state.snapshotLittleEndian())
			}
		}
		switch {
		case err == nil:
			continue
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
			return finishMediaHashes(md5Hash, sha1Hash, blocks), nil
		default:
			return MediaHashes{}, fmt.Errorf("snowluma media: hash video: %w", err)
		}
	}
}

// HashVideoFile hashes a disk-backed video without loading it into memory.
func HashVideoFile(path string) (MediaHashes, error) {
	file, err := os.Open(path)
	if err != nil {
		return MediaHashes{}, err
	}
	hashes, hashErr := HashVideo(file)
	closeErr := file.Close()
	if hashErr != nil {
		return MediaHashes{}, hashErr
	}
	if closeErr != nil {
		return MediaHashes{}, closeErr
	}
	return hashes, nil
}

func finishMediaHashes(md5Hash, sha1Hash hash.Hash, blocks [][]byte) MediaHashes {
	md5Sum := md5Hash.Sum(nil)
	sha1Sum := sha1Hash.Sum(nil)
	blocks = append(blocks, append([]byte(nil), sha1Sum...))
	return MediaHashes{
		MD5: md5Sum, SHA1: append([]byte(nil), sha1Sum...), MD5Hex: hex.EncodeToString(md5Sum),
		SHA1Hex: hex.EncodeToString(sha1Sum), SHA1Blocks: blocks,
	}
}

// HexToBytes mirrors the fingerprint helper: an odd number of hexadecimal
// digits is left-padded with zero. Invalid hexadecimal is rejected explicitly.
func HexToBytes(value string) ([]byte, error) {
	if len(value)%2 != 0 {
		value = "0" + value
	}
	decoded, err := hex.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("snowluma media: invalid hexadecimal fingerprint: %w", err)
	}
	return decoded, nil
}

type sha1State struct{ h [5]uint32 }

func newSHA1State() *sha1State {
	return &sha1State{h: [5]uint32{0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476, 0xc3d2e1f0}}
}

// writeFullBlocks intentionally has no padding or length finalization. Callers
// only pass complete 64-byte SHA1 blocks; 1 MiB is an exact multiple of 64.
func (s *sha1State) writeFullBlocks(data []byte) {
	var schedule [80]uint32
	for len(data) >= sha1WordSize {
		block := data[:sha1WordSize]
		for i := 0; i < 16; i++ {
			schedule[i] = binary.BigEndian.Uint32(block[i*4:])
		}
		for i := 16; i < 80; i++ {
			schedule[i] = bits.RotateLeft32(schedule[i-3]^schedule[i-8]^schedule[i-14]^schedule[i-16], 1)
		}
		a, b, c, d, e := s.h[0], s.h[1], s.h[2], s.h[3], s.h[4]
		for i := 0; i < 80; i++ {
			var f, k uint32
			switch {
			case i < 20:
				f, k = (b&c)|(^b&d), 0x5a827999
			case i < 40:
				f, k = b^c^d, 0x6ed9eba1
			case i < 60:
				f, k = (b&c)|(b&d)|(c&d), 0x8f1bbcdc
			default:
				f, k = b^c^d, 0xca62c1d6
			}
			a, b, c, d, e = bits.RotateLeft32(a, 5)+f+e+k+schedule[i], a, bits.RotateLeft32(b, 30), c, d
		}
		s.h[0] += a
		s.h[1] += b
		s.h[2] += c
		s.h[3] += d
		s.h[4] += e
		data = data[sha1WordSize:]
	}
}

func (s *sha1State) snapshotLittleEndian() []byte {
	out := make([]byte, sha1.Size)
	for i, word := range s.h {
		binary.LittleEndian.PutUint32(out[i*4:], word)
	}
	return out
}
