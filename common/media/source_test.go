package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
)

type reopenSource struct {
	data   []byte
	opens  int
	closes int
}

func (s *reopenSource) Size() int64 { return int64(len(s.data)) }

func (s *reopenSource) Open(ctx context.Context) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.opens++
	return &countingReadCloser{Reader: bytes.NewReader(s.data), closes: &s.closes}, nil
}

type countingReadCloser struct {
	*bytes.Reader
	closes *int
}

func (r *countingReadCloser) Close() error {
	*r.closes++
	return nil
}

func TestByteArrayMediaSourceReopensIndependentStreams(t *testing.T) {
	data := []byte{0x00, 0x01, 0x02, 0xfe, 0xff}
	source := NewByteArrayMediaSource(data)
	if got := source.Size(); got != int64(len(data)) {
		t.Fatalf("Size() = %d, want %d", got, len(data))
	}
	first, err := source.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	prefix := make([]byte, 2)
	if _, err := io.ReadFull(first, prefix); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Read(prefix); err == nil {
		t.Fatal("read from closed stream unexpectedly succeeded")
	}

	second, err := source.OpenRawSource(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	all, err := io.ReadAll(second)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(all, data) {
		t.Fatalf("reopened stream = %x, want %x", all, data)
	}
	if got := source.ReadByteArray(); len(got) != 0 && &got[0] != &data[0] {
		t.Fatal("ReadByteArray unexpectedly copied the backing array")
	}
	if err := source.Dispose(); err != nil {
		t.Fatal(err)
	}
}

func TestReadAllReopensAndClosesSource(t *testing.T) {
	source := &reopenSource{data: []byte("reopen me")}
	for iteration := 0; iteration < 2; iteration++ {
		got, err := ReadAll(context.Background(), source)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, source.data) {
			t.Fatalf("ReadAll() = %q, want %q", got, source.data)
		}
	}
	if source.opens != 2 || source.closes != 2 {
		t.Fatalf("opens/closes = %d/%d, want 2/2", source.opens, source.closes)
	}
}

func TestByteArraySourceHonorsCanceledOpen(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewByteArraySource([]byte("x")).Open(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Open error = %v, want context.Canceled", err)
	}
}

type cancelReadSource struct {
	cancel context.CancelFunc
	ctx    context.Context
	closed bool
}

func (s *cancelReadSource) Size() int64 { return 1 }

func (s *cancelReadSource) Open(ctx context.Context) (io.ReadCloser, error) {
	s.ctx = ctx
	return (*cancelReadCloser)(s), nil
}

type cancelReadCloser cancelReadSource

func (r *cancelReadCloser) Read([]byte) (int, error) {
	r.cancel()
	return 0, r.ctx.Err()
}

func (r *cancelReadCloser) Close() error {
	r.closed = true
	return nil
}

func TestOperationsPropagateSourceReadCancellation(t *testing.T) {
	operations := map[string]func(context.Context, MediaSource) error{
		"ReadAll": func(ctx context.Context, source MediaSource) error {
			_, err := ReadAll(ctx, source)
			return err
		},
		"ScanMetadata": func(ctx context.Context, source MediaSource) error {
			_, err := ScanMetadata(ctx, source)
			return err
		},
	}
	for name, operation := range operations {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			source := &cancelReadSource{cancel: cancel}
			err := operation(ctx, source)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
			if !source.closed {
				t.Fatal("source stream was not closed after cancellation")
			}
		})
	}
}
