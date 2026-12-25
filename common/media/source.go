// Package media provides reusable media sources and the streaming hashes used
// by QQ's rich-media and file-transfer protocols.
package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
)

// MediaSource is a reusable media resource. Open must return a new stream at
// the beginning of the resource on every call. The context is passed to the
// source so implementations with cancellable I/O can attach it to that I/O.
//
// ScanMetadata and ReadAll close each stream they open, but never dispose of
// the MediaSource itself. A source that owns additional resources can expose a
// Dispose method; as in Acidify, disposing the reusable source is the caller's
// responsibility.
type MediaSource interface {
	Size() int64
	Open(context.Context) (io.ReadCloser, error)
}

// DisposableMediaSource is a MediaSource with explicit resource cleanup.
type DisposableMediaSource interface {
	MediaSource
	Dispose() error
}

// ByteArrayMediaSource serves an immutable-by-contract byte slice. The input
// is deliberately not copied, matching Acidify's ByteArrayMediaSource; callers
// must not modify it while the source is in use.
type ByteArrayMediaSource struct {
	data []byte
}

// NewByteArrayMediaSource constructs a reusable source over data without
// copying it.
func NewByteArrayMediaSource(data []byte) *ByteArrayMediaSource {
	return &ByteArrayMediaSource{data: data}
}

// NewByteArraySource is an idiomatic short alias for NewByteArrayMediaSource.
func NewByteArraySource(data []byte) *ByteArrayMediaSource {
	return NewByteArrayMediaSource(data)
}

// Size returns the number of bytes in the source.
func (s *ByteArrayMediaSource) Size() int64 {
	if s == nil {
		return 0
	}
	return int64(len(s.data))
}

// Open returns an independent reader positioned at the first byte.
func (s *ByteArrayMediaSource) Open(ctx context.Context) (io.ReadCloser, error) {
	if s == nil {
		return nil, errors.New("media: nil ByteArrayMediaSource")
	}
	if ctx == nil {
		return nil, errors.New("media: nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &byteArrayReadCloser{Reader: bytes.NewReader(s.data)}, nil
}

// OpenRawSource is an Acidify-named alias for Open.
func (s *ByteArrayMediaSource) OpenRawSource(ctx context.Context) (io.ReadCloser, error) {
	return s.Open(ctx)
}

// ReadByteArray returns the original slice without copying, as Acidify does.
// The caller must continue to treat it as immutable.
func (s *ByteArrayMediaSource) ReadByteArray() []byte {
	if s == nil {
		return nil
	}
	return s.data
}

// Dispose is a no-op; the byte slice is reclaimed by the garbage collector.
func (s *ByteArrayMediaSource) Dispose() error { return nil }

func (s *ByteArrayMediaSource) String() string {
	return fmt.Sprintf("ByteArrayMediaSource(size=%d)", s.Size())
}

type byteArrayReadCloser struct {
	*bytes.Reader
	closed bool
}

func (r *byteArrayReadCloser) Read(p []byte) (int, error) {
	if r.closed {
		return 0, errors.New("media: source is closed")
	}
	return r.Reader.Read(p)
}

func (r *byteArrayReadCloser) Close() error {
	r.closed = true
	return nil
}

// ReadAll opens a fresh stream and reads it to EOF. Cancellation is checked
// between reads and is also propagated by sources whose Open/Read operations
// honor the supplied context.
func ReadAll(ctx context.Context, source MediaSource) (data []byte, err error) {
	if source == nil {
		return nil, errors.New("media: nil source")
	}
	if ctx == nil {
		return nil, errors.New("media: nil context")
	}
	reader, err := source.Open(ctx)
	if err != nil {
		return nil, fmt.Errorf("media: open source: %w", err)
	}
	if reader == nil {
		return nil, errors.New("media: source returned a nil reader")
	}
	defer func() {
		if closeErr := reader.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("media: close source: %w", closeErr)
		}
	}()

	data, err = io.ReadAll(&contextReader{ctx: ctx, reader: reader})
	if err != nil {
		return nil, fmt.Errorf("media: read source: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return nil, fmt.Errorf("media: read source: %w", err)
	}
	return data, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
