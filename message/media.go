package message

import (
	"bytes"
	"crypto/md5"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	triSHA1SampleSize = 30 * 1024 * 1024
	triSHA1SliceSize  = 10 * 1024 * 1024
	md510MSize        = 10002432
	mediaScanBufSize  = 64 * 1024
)

// MediaSource is a reusable, releasable media resource. Open must return a new
// reader positioned at the beginning on every call. BuildElements never calls
// Dispose; ownership remains with the caller, as in Acidify.
type MediaSource interface {
	Size() int64
	Open() (io.ReadCloser, error)
	Dispose() error
}

// BytesMediaSource is Acidify's ByteArrayMediaSource. It uses Data directly;
// callers must not mutate it while an upload or build is in progress.
type BytesMediaSource struct{ Data []byte }

func NewBytesMediaSource(data []byte) *BytesMediaSource {
	return &BytesMediaSource{Data: data}
}

func (s *BytesMediaSource) Size() int64 {
	if s == nil {
		return 0
	}
	return int64(len(s.Data))
}

func (s *BytesMediaSource) Open() (io.ReadCloser, error) {
	if s == nil {
		return nil, errors.New("message: nil BytesMediaSource")
	}
	return io.NopCloser(bytes.NewReader(s.Data)), nil
}

func (s *BytesMediaSource) ReadBytes() ([]byte, error) {
	if s == nil {
		return nil, errors.New("message: nil BytesMediaSource")
	}
	return s.Data, nil
}

func (*BytesMediaSource) Dispose() error { return nil }

func (s *BytesMediaSource) String() string {
	return fmt.Sprintf("ByteArrayMediaSource(size=%d)", s.Size())
}

// MediaMetadata contains all hashes used by Acidify's media services. MD5 and
// SHA1 cover the complete source; MD510M covers its first 10,002,432 bytes.
type MediaMetadata struct {
	Size    int64
	MD5     []byte
	SHA1    []byte
	TriSHA1 []byte
	MD510M  []byte
}

// ReadMediaMetadata scans exactly Size bytes and reproduces
// MediaSourceMetadata.from, including QQ's three-slice TriSHA1 construction.
func ReadMediaMetadata(source MediaSource) (MediaMetadata, error) {
	if source == nil {
		return MediaMetadata{}, errors.New("message: media source is required")
	}
	size := source.Size()
	if size < 0 {
		return MediaMetadata{}, fmt.Errorf("message: negative media size %d", size)
	}
	reader, err := source.Open()
	if err != nil {
		return MediaMetadata{}, fmt.Errorf("message: open media: %w", err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = reader.Close()
		}
	}()

	md5Hash := md5.New()
	sha1Hash := sha1.New()
	md510MHash := md5.New()
	sampleSize := size
	if sampleSize > triSHA1SampleSize {
		sampleSize = triSHA1SampleSize
	}
	triSample := make([]byte, int(sampleSize))
	middleStart := int64(0)
	tailStart := int64(0)
	if size > triSHA1SampleSize {
		middleStart = size/2 - triSHA1SliceSize/2
		tailStart = size - triSHA1SliceSize
	}

	buf := make([]byte, mediaScanBufSize)
	var offset int64
	for offset < size {
		chunkSize := int64(len(buf))
		if remaining := size - offset; remaining < chunkSize {
			chunkSize = remaining
		}
		n, readErr := io.ReadFull(reader, buf[:int(chunkSize)])
		if readErr != nil {
			return MediaMetadata{}, fmt.Errorf("message: read media at byte %d: %w", offset, readErr)
		}
		chunk := buf[:n]
		_, _ = md5Hash.Write(chunk)
		_, _ = sha1Hash.Write(chunk)
		if offset < md510MSize {
			n10M := int64(n)
			if remaining := int64(md510MSize) - offset; n10M > remaining {
				n10M = remaining
			}
			_, _ = md510MHash.Write(chunk[:int(n10M)])
		}
		if size <= triSHA1SampleSize {
			copy(triSample[int(offset):int(offset)+n], chunk)
		} else {
			copyMediaIntersection(triSample, 0, chunk, offset, 0, triSHA1SliceSize)
			copyMediaIntersection(triSample, triSHA1SliceSize, chunk, offset, middleStart, middleStart+triSHA1SliceSize)
			copyMediaIntersection(triSample, 2*triSHA1SliceSize, chunk, offset, tailStart, tailStart+triSHA1SliceSize)
		}
		offset += int64(n)
	}
	if err := reader.Close(); err != nil {
		return MediaMetadata{}, fmt.Errorf("message: close media: %w", err)
	}
	closed = true

	triPayload := make([]byte, len(triSample)+8)
	copy(triPayload, triSample)
	binary.LittleEndian.PutUint64(triPayload[len(triSample):], uint64(size))
	triHash := sha1.Sum(triPayload)
	return MediaMetadata{
		Size: size, MD5: md5Hash.Sum(nil), SHA1: sha1Hash.Sum(nil),
		TriSHA1: append([]byte(nil), triHash[:]...), MD510M: md510MHash.Sum(nil),
	}, nil
}

// copyMediaIntersection copies the part of src [srcOffset,srcOffset+len(src))
// intersecting [rangeStart,rangeEnd) into dst at dstOffset plus that relative
// intersection offset.
func copyMediaIntersection(dst []byte, dstOffset int64, src []byte, srcOffset, rangeStart, rangeEnd int64) {
	srcEnd := srcOffset + int64(len(src))
	start := max(srcOffset, rangeStart)
	end := min(srcEnd, rangeEnd)
	if start >= end {
		return
	}
	srcStart := start - srcOffset
	dstStart := dstOffset + start - rangeStart
	copy(dst[int(dstStart):int(dstStart+end-start)], src[int(srcStart):int(srcStart+end-start)])
}

// ReadMediaBytes uses a source's optimized ReadBytes method when available and
// otherwise consumes a fresh stream. This mirrors MediaSource.readByteArray's
// default implementation without requiring every custom source to implement it.
func ReadMediaBytes(source MediaSource) ([]byte, error) {
	if source == nil {
		return nil, errors.New("message: media source is required")
	}
	if optimized, ok := source.(interface{ ReadBytes() ([]byte, error) }); ok {
		return optimized.ReadBytes()
	}
	reader, err := source.Open()
	if err != nil {
		return nil, fmt.Errorf("message: open media: %w", err)
	}
	data, readErr := io.ReadAll(reader)
	closeErr := reader.Close()
	if readErr != nil {
		return nil, fmt.Errorf("message: read media: %w", readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("message: close media: %w", closeErr)
	}
	return data, nil
}
