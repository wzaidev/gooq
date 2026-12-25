package flash

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/wzaidev/gooq/common/media"
)

// Hashes is the result of the first FlashTransfer source pass. SHA1States has
// one entry per 1 MiB slice: un-finalized little-endian cumulative states for
// every non-last slice and the standard whole-file SHA1 in the last entry.
type Hashes struct {
	Size       int64
	MD5        []byte
	SHA1       []byte
	SHA1States [][]byte
	SliceCount int

	chunkSHA1 [][]byte
}

func (h Hashes) MD5Hex() string  { return hex.EncodeToString(h.MD5) }
func (h Hashes) SHA1Hex() string { return hex.EncodeToString(h.SHA1) }

type ownedFlashReader struct {
	io.ReadCloser
	closeOnce sync.Once
	closeErr  error
}

func (r *ownedFlashReader) close() error {
	r.closeOnce.Do(func() {
		r.closeErr = r.ReadCloser.Close()
	})
	return r.closeErr
}

// watchFlashReader stops its callback and waits for any close already in
// progress. The reader's once-only close is shared with final cleanup.
func watchFlashReader(ctx context.Context, reader *ownedFlashReader) func() {
	finished := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(finished)
		_ = reader.close()
	})
	return func() {
		if stop() {
			close(finished)
		}
		<-finished
	}
}

// ScanSource performs the first pass without buffering more than one slice.
// It owns and closes the stream returned by Open. Cancellation closes that
// stream concurrently, so Close must unblock an in-flight Read for cancellation
// to interrupt it; a context alone cannot interrupt an arbitrary io.Reader.
// Empty sources produce standard empty MD5/SHA1 values and no states; Create
// and Upload reject them before any network operation.
func ScanSource(ctx context.Context, source media.MediaSource) (hashes Hashes, err error) {
	if ctx == nil {
		return Hashes{}, errors.New("flash: nil scan context")
	}
	if source == nil {
		return Hashes{}, errors.New("flash: nil source")
	}
	if err = ctx.Err(); err != nil {
		return Hashes{}, fmt.Errorf("flash: scan source: %w", err)
	}
	size := source.Size()
	if size < 0 || size > MaxFileSize {
		return Hashes{}, fmt.Errorf("flash: source size %d is outside 0..%d", size, MaxFileSize)
	}
	reader, err := source.Open(ctx)
	if err != nil {
		return Hashes{}, fmt.Errorf("flash: open source for hashing: %w", err)
	}
	if reader == nil {
		return Hashes{}, errors.New("flash: source returned a nil reader for hashing")
	}
	owned := &ownedFlashReader{ReadCloser: reader}
	defer func() {
		if closeErr := owned.close(); err == nil && closeErr != nil {
			hashes = Hashes{}
			err = fmt.Errorf("flash: close source after hashing: %w", closeErr)
		}
	}()
	stopWatching := watchFlashReader(ctx, owned)
	defer stopWatching()

	hashes.Size = size
	hashes.SliceCount = int((size + ChunkSize - 1) / ChunkSize)
	hashes.SHA1States = make([][]byte, 0, hashes.SliceCount)
	hashes.chunkSHA1 = make([][]byte, 0, hashes.SliceCount)
	md5Stream := md5.New()
	sha1StreamFinal := sha1.New()
	intermediate := newSHA1Stream()
	buffer := make([]byte, ChunkSize)
	for index := 0; index < hashes.SliceCount; index++ {
		if err = ctx.Err(); err != nil {
			return Hashes{}, fmt.Errorf("flash: scan source: %w", err)
		}
		offset := int64(index) * ChunkSize
		length := int64(ChunkSize)
		if remaining := size - offset; remaining < length {
			length = remaining
		}
		chunk := buffer[:int(length)]
		if _, err = io.ReadFull(&contextReader{ctx: ctx, reader: reader}, chunk); err != nil {
			return Hashes{}, fmt.Errorf("flash: read source slice %d at offset %d: %w", index, offset, err)
		}
		_, _ = md5Stream.Write(chunk)
		_, _ = sha1StreamFinal.Write(chunk)
		intermediate.Write(chunk)
		chunkDigest := sha1.Sum(chunk)
		hashes.chunkSHA1 = append(hashes.chunkSHA1, cloneBytes(chunkDigest[:]))
		if index != hashes.SliceCount-1 {
			hashes.SHA1States = append(hashes.SHA1States, intermediate.Snapshot(true))
		}
	}
	hashes.MD5 = md5Stream.Sum(nil)
	hashes.SHA1 = sha1StreamFinal.Sum(nil)
	if hashes.SliceCount != 0 {
		hashes.SHA1States = append(hashes.SHA1States, cloneBytes(hashes.SHA1))
	}
	if err = ctx.Err(); err != nil {
		return Hashes{}, fmt.Errorf("flash: scan source: %w", err)
	}
	return hashes, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(buffer)
	if contextErr := r.ctx.Err(); contextErr != nil {
		return n, contextErr
	}
	return n, err
}
