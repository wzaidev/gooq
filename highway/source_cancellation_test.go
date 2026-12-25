package highway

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
)

type closeBlockingSource struct {
	readStarted     chan struct{}
	readDone        chan struct{}
	closed          chan struct{}
	readStartOnce   sync.Once
	readDoneOnce    sync.Once
	closeSignalOnce sync.Once
	reads           atomic.Int32
	closes          atomic.Int32
}

func newCloseBlockingSource() *closeBlockingSource {
	return &closeBlockingSource{
		readStarted: make(chan struct{}),
		readDone:    make(chan struct{}),
		closed:      make(chan struct{}),
	}
}

func (s *closeBlockingSource) Read([]byte) (int, error) {
	s.reads.Add(1)
	s.readStartOnce.Do(func() { close(s.readStarted) })
	<-s.closed
	s.readDoneOnce.Do(func() { close(s.readDone) })
	return 0, io.ErrClosedPipe
}

func (s *closeBlockingSource) Close() error {
	s.closes.Add(1)
	s.closeSignalOnce.Do(func() { close(s.closed) })
	return nil
}

func TestUploadCancellationClosesOwnedBlockingSource(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	source := newCloseBlockingSource()
	data := []byte{1}
	uploader := &Uploader{Servers: []Server{policyServer(t, server)}}
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		if source.closes.Load() == 0 {
			_ = source.Close()
		}
	}()
	result := make(chan error, 1)
	go func() {
		result <- uploader.Upload(ctx, policyUploadRequest(source, data, true))
	}()
	waitPolicySignal(t, source.readStarted, "owned blocking source read")
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context cancellation", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not wake the owned blocking source read")
	}
	select {
	case <-source.readDone:
	default:
		t.Fatal("upload returned before its source read finished")
	}
	if source.reads.Load() != 1 || source.closes.Load() != 1 {
		t.Fatalf("source reads=%d closes=%d, want exactly one each", source.reads.Load(), source.closes.Load())
	}
	time.Sleep(25 * time.Millisecond)
	if source.closes.Load() != 1 {
		t.Fatalf("late source closes = %d, want exactly one", source.closes.Load())
	}
	if requests.Load() != 0 {
		t.Fatalf("Highway requests after blocked read cancellation = %d, want 0", requests.Load())
	}
}

func TestUploadCancellationDoesNotCloseCallerOwnedBlockingSource(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	source := newCloseBlockingSource()
	data := []byte{1}
	uploader := &Uploader{Servers: []Server{policyServer(t, server)}}
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		if source.closes.Load() == 0 {
			_ = source.Close()
		}
	}()
	result := make(chan error, 1)
	go func() {
		result <- uploader.Upload(ctx, policyUploadRequest(source, data, false))
	}()
	waitPolicySignal(t, source.readStarted, "caller-owned blocking source read")
	cancel()
	select {
	case err := <-result:
		t.Fatalf("caller-owned source was force-closed; upload returned %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	if source.closes.Load() != 0 {
		t.Fatal("uploader closed a caller-owned source")
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context cancellation after caller close", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("caller close did not release the blocking read")
	}
	if source.closes.Load() != 1 || requests.Load() != 0 {
		t.Fatalf("source closes=%d requests=%d, want caller close only and no requests", source.closes.Load(), requests.Load())
	}
}
