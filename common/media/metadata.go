package media

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
)

const (
	// TriSHA1SampleSize is the amount of data hashed for TriSHA1. Sources no
	// larger than this are sampled in full.
	TriSHA1SampleSize int64 = 30 * 1024 * 1024
	// TriSHA1SliceSize is the size of each first/middle/tail sample for sources
	// larger than TriSHA1SampleSize.
	TriSHA1SliceSize int64 = 10 * 1024 * 1024
	// MD510MSize is QQ's historical "10 MB" head-hash boundary. It is
	// intentionally 10002432 (0x98a000), not 10*1024*1024.
	MD510MSize int64 = 10002432
	// DefaultScanBufferSize is the sequential scan chunk size.
	DefaultScanBufferSize = 64 * 1024
)

// Metadata contains all digests produced by Acidify's single media scan. MD5
// and SHA1 cover the complete source; MD510M covers at most the first
// MD510MSize bytes. TriSHA1 includes the little-endian uint64 source size as an
// eight-byte suffix after its sample.
type Metadata struct {
	Size    int64
	MD5     []byte
	SHA1    []byte
	TriSHA1 []byte
	MD510M  []byte
}

// MediaSourceMetadata is an alias retaining Acidify's descriptive type name.
type MediaSourceMetadata = Metadata

// MD5Hex returns the lower-case complete MD5 used by rich-media requests.
func (m Metadata) MD5Hex() string { return hex.EncodeToString(m.MD5) }

// SHA1Hex returns the lower-case complete SHA1 used by rich-media requests.
func (m Metadata) SHA1Hex() string { return hex.EncodeToString(m.SHA1) }

// TriSHA1Hex returns the lower-case TriSHA1 digest.
func (m Metadata) TriSHA1Hex() string { return hex.EncodeToString(m.TriSHA1) }

// MD510MHex returns the lower-case head MD5 digest.
func (m Metadata) MD510MHex() string { return hex.EncodeToString(m.MD510M) }

// MetadataFromSource scans source once in sequential order. It can be called
// repeatedly because MediaSource.Open returns a fresh stream each time.
func MetadataFromSource(ctx context.Context, source MediaSource) (Metadata, error) {
	return ScanMetadata(ctx, source)
}

// ScanMetadata computes complete, head and TriSHA1 hashes in one streaming
// pass. A short source, negative declared size, read failure, cancellation, or
// close failure is returned as an error rather than producing partial hashes.
func ScanMetadata(ctx context.Context, source MediaSource) (metadata Metadata, err error) {
	if source == nil {
		return Metadata{}, errors.New("media: nil source")
	}
	if ctx == nil {
		return Metadata{}, errors.New("media: nil context")
	}
	if err = ctx.Err(); err != nil {
		return Metadata{}, fmt.Errorf("media: scan metadata: %w", err)
	}
	size := source.Size()
	if size < 0 {
		return Metadata{}, fmt.Errorf("media: negative source size %d", size)
	}

	reader, err := source.Open(ctx)
	if err != nil {
		return Metadata{}, fmt.Errorf("media: open source for metadata: %w", err)
	}
	if reader == nil {
		return Metadata{}, errors.New("media: source returned a nil reader")
	}
	defer func() {
		if closeErr := reader.Close(); err == nil && closeErr != nil {
			metadata = Metadata{}
			err = fmt.Errorf("media: close source after metadata: %w", closeErr)
		}
	}()

	md5Stream := md5.New()
	sha1Stream := sha1.New()
	md510MStream := md5.New()

	sampleSize := size
	if sampleSize > TriSHA1SampleSize {
		sampleSize = TriSHA1SampleSize
	}
	triSample := make([]byte, int(sampleSize))
	middleStart, tailStart := triSampleStarts(size)
	buffer := make([]byte, DefaultScanBufferSize)

	for offset := int64(0); offset < size; {
		if err = ctx.Err(); err != nil {
			return Metadata{}, fmt.Errorf("media: scan metadata: %w", err)
		}
		chunkSize := int64(len(buffer))
		if remaining := size - offset; remaining < chunkSize {
			chunkSize = remaining
		}
		chunk := buffer[:int(chunkSize)]
		if _, err = io.ReadFull(reader, chunk); err != nil {
			return Metadata{}, fmt.Errorf("media: read source at offset %d for metadata: %w", offset, err)
		}

		writeHash(md5Stream, chunk)
		writeHash(sha1Stream, chunk)
		if remaining := MD510MSize - offset; remaining > 0 {
			headLength := int64(len(chunk))
			if remaining < headLength {
				headLength = remaining
			}
			writeHash(md510MStream, chunk[:int(headLength)])
		}

		if size <= TriSHA1SampleSize {
			copy(triSample[int(offset):int(offset)+len(chunk)], chunk)
		} else {
			copyIntersection(triSample, 0, chunk, offset, 0, TriSHA1SliceSize)
			copyIntersection(triSample, TriSHA1SliceSize, chunk, offset, middleStart, middleStart+TriSHA1SliceSize)
			copyIntersection(triSample, 2*TriSHA1SliceSize, chunk, offset, tailStart, tailStart+TriSHA1SliceSize)
		}
		offset += chunkSize
	}
	if err = ctx.Err(); err != nil {
		return Metadata{}, fmt.Errorf("media: scan metadata: %w", err)
	}

	triStream := sha1.New()
	writeHash(triStream, triSample)
	var sizeSuffix [8]byte
	binary.LittleEndian.PutUint64(sizeSuffix[:], uint64(size))
	writeHash(triStream, sizeSuffix[:])

	metadata = Metadata{
		Size:    size,
		MD5:     digestSum(md5Stream),
		SHA1:    digestSum(sha1Stream),
		TriSHA1: digestSum(triStream),
		MD510M:  digestSum(md510MStream),
	}
	return metadata, nil
}

func triSampleStarts(size int64) (middleStart, tailStart int64) {
	if size <= TriSHA1SampleSize {
		return 0, 0
	}
	return size/2 - TriSHA1SliceSize/2, size - TriSHA1SliceSize
}

// copyIntersection copies the intersection of chunk [chunkStart,
// chunkStart+len(chunk)) and [rangeStart, rangeEnd) into its fixed sample slot.
func copyIntersection(sample []byte, sampleOffset int64, chunk []byte, chunkStart, rangeStart, rangeEnd int64) {
	chunkEnd := chunkStart + int64(len(chunk))
	copyStart := max(chunkStart, rangeStart)
	copyEnd := min(chunkEnd, rangeEnd)
	if copyStart >= copyEnd {
		return
	}
	chunkIndex := int(copyStart - chunkStart)
	sampleIndex := int(sampleOffset + copyStart - rangeStart)
	copy(sample[sampleIndex:sampleIndex+int(copyEnd-copyStart)], chunk[chunkIndex:chunkIndex+int(copyEnd-copyStart)])
}

func writeHash(writer hash.Hash, data []byte) {
	_, _ = writer.Write(data) // hash.Hash.Write is specified never to fail.
}

func digestSum(writer hash.Hash) []byte {
	return writer.Sum(nil)
}
