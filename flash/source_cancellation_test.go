package flash

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common/media"
)

type closeBlockingFlashSource struct {
	size            int64
	readStarted     chan struct{}
	readDone        chan struct{}
	closed          chan struct{}
	readStartOnce   sync.Once
	readDoneOnce    sync.Once
	closeSignalOnce sync.Once
	opens           atomic.Int32
	reads           atomic.Int32
	closes          atomic.Int32
}

func newCloseBlockingFlashSource(size int64) *closeBlockingFlashSource {
	return &closeBlockingFlashSource{
		size:        size,
		readStarted: make(chan struct{}),
		readDone:    make(chan struct{}),
		closed:      make(chan struct{}),
	}
}

func (s *closeBlockingFlashSource) Size() int64 { return s.size }

func (s *closeBlockingFlashSource) Open(ctx context.Context) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.opens.Add(1)
	return s, nil
}

func (s *closeBlockingFlashSource) Read([]byte) (int, error) {
	s.reads.Add(1)
	s.readStartOnce.Do(func() { close(s.readStarted) })
	<-s.closed
	s.readDoneOnce.Do(func() { close(s.readDone) })
	return 0, io.ErrClosedPipe
}

func (s *closeBlockingFlashSource) Close() error {
	s.closes.Add(1)
	s.closeSignalOnce.Do(func() { close(s.closed) })
	return nil
}

func waitForBlockingFlashRead(t *testing.T, source *closeBlockingFlashSource) {
	t.Helper()
	select {
	case <-source.readStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for blocking source read")
	}
}

func assertBlockingFlashReadDrained(t *testing.T, source *closeBlockingFlashSource) {
	t.Helper()
	select {
	case <-source.readDone:
	default:
		t.Fatal("operation returned before its source read finished")
	}
	if source.opens.Load() != 1 || source.reads.Load() != 1 || source.closes.Load() != 1 {
		t.Fatalf(
			"source opens=%d reads=%d closes=%d, want exactly one each",
			source.opens.Load(), source.reads.Load(), source.closes.Load(),
		)
	}
}

func TestScanSourceCancellationClosesBlockingReader(t *testing.T) {
	source := newCloseBlockingFlashSource(1)
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		if source.closes.Load() == 0 {
			_ = source.Close()
		}
	}()
	result := make(chan error, 1)
	go func() {
		_, err := ScanSource(ctx, source)
		result <- err
	}()
	waitForBlockingFlashRead(t, source)
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context cancellation", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not wake the hashing source read")
	}
	assertBlockingFlashReadDrained(t, source)
	time.Sleep(25 * time.Millisecond)
	if source.closes.Load() != 1 {
		t.Fatalf("late source closes = %d, want exactly one", source.closes.Load())
	}
}

func TestSliceUploadCancellationClosesBlockingReaderWithoutRequest(t *testing.T) {
	data := []byte{1}
	hashes, err := ScanSource(context.Background(), media.NewByteArrayMediaSource(data))
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := &Client{HTTPClient: server.Client(), SliceUploadURL: server.URL, SliceTimeout: time.Second}
	source := newCloseBlockingFlashSource(int64(len(data)))
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		if source.closes.Load() == 0 {
			_ = source.Close()
		}
	}()
	result := make(chan error, 1)
	go func() {
		result <- client.UploadHashed(ctx, "key", MainAppID, source, hashes)
	}()
	waitForBlockingFlashRead(t, source)
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context cancellation", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not wake the slice-upload source read")
	}
	assertBlockingFlashReadDrained(t, source)
	time.Sleep(25 * time.Millisecond)
	if source.closes.Load() != 1 {
		t.Fatalf("late source closes = %d, want exactly one", source.closes.Load())
	}
	if requests.Load() != 0 {
		t.Fatalf("slice requests after blocked read cancellation = %d, want 0", requests.Load())
	}
}
