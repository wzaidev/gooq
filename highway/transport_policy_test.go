package highway

import (
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func decodePolicyRequest(r *http.Request) (wire.Message, error) {
	frame, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	head, _, err := UnpackFrame(frame)
	if err != nil {
		return nil, err
	}
	return wire.Unmarshal(acidifyschemas.MessageMediaReqDataHighwayHeadSchema, head)
}

func policyBase(request wire.Message) wire.Message {
	base, _ := request["msgBaseHead"].(wire.Message)
	return base
}

func policySegment(request wire.Message) wire.Message {
	segment, _ := request["msgSegHead"].(wire.Message)
	return segment
}

func policyOffset(request wire.Message) int64 {
	offset, _ := policySegment(request)["dataOffset"].(int64)
	return offset
}

func policyInt32(message wire.Message, name string) int32 {
	value, _ := message[name].(int32)
	return value
}

func policyResponse(request wire.Message, errorCode, retCode int32, mutate func(wire.Message)) []byte {
	responseBase := wire.Message{}
	if sequence, present := policyBase(request)["seq"]; present {
		responseBase["seq"] = sequence
	}
	responseSegment := wire.Message{"retCode": retCode}
	for _, name := range []string{"filesize", "dataOffset", "dataLength"} {
		if value, present := policySegment(request)[name]; present {
			responseSegment[name] = value
		}
	}
	response := wire.Message{
		"msgBaseHead": responseBase,
		"msgSegHead":  responseSegment,
		"errorCode":   errorCode,
	}
	if mutate != nil {
		mutate(response)
	}
	head := wire.MustMarshal(acidifyschemas.MessageMediaRespDataHighwayHeadSchema, response)
	return PackFrame(head, nil)
}

func writePolicyResponse(w http.ResponseWriter, request wire.Message) {
	_, _ = w.Write(policyResponse(request, 0, 0, nil))
}

func abortPolicyConnection(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	connection, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		t.Errorf("hijack: %v", err)
		return
	}
	_ = connection.Close()
}

func policyServer(t *testing.T, server *httptest.Server) Server {
	t.Helper()
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatal(err)
	}
	return Server{Host: parsed.Hostname(), Port: port}
}

type policySource struct {
	reader     io.Reader
	reads      atomic.Int64
	closes     atomic.Int32
	beforeRead func(int64)
}

func (s *policySource) Read(p []byte) (int, error) {
	read := s.reads.Add(1)
	if s.beforeRead != nil {
		s.beforeRead(read)
	}
	return s.reader.Read(p)
}

func (s *policySource) Close() error {
	s.closes.Add(1)
	return nil
}

func newPolicySource(data []byte) *policySource {
	return &policySource{reader: bytes.NewReader(data)}
}

func policyUploadRequest(source io.Reader, data []byte, closeSource bool) UploadRequest {
	digest := md5.Sum(data)
	return UploadRequest{
		CommandID: 1003, Source: source, DataSize: int64(len(data)), MD5: digest[:], CloseSource: closeSource,
	}
}

func waitPolicySignal(t *testing.T, signal <-chan struct{}, description string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", description)
	}
}

func setPolicyMaximum(maximum *atomic.Int32, value int32) {
	for {
		old := maximum.Load()
		if value <= old || maximum.CompareAndSwap(old, value) {
			return
		}
	}
}

func TestUploadRejectsInvalidAndMismatchedAcknowledgements(t *testing.T) {
	tests := []struct {
		name      string
		errorCode int32
		retCode   int32
		mutate    func(wire.Message)
		want      error
	}{
		{name: "error code", errorCode: 42, want: ErrServerRejected},
		{name: "segment return code", retCode: -7, want: ErrServerRejected},
		{name: "sequence", mutate: func(response wire.Message) {
			response["msgBaseHead"].(wire.Message)["seq"] = int32(1)
		}, want: ErrAckMismatch},
		{name: "file size", mutate: func(response wire.Message) {
			response["msgSegHead"].(wire.Message)["filesize"] = int64(2)
		}, want: ErrAckMismatch},
		{name: "offset", mutate: func(response wire.Message) {
			response["msgSegHead"].(wire.Message)["dataOffset"] = int64(1)
		}, want: ErrAckMismatch},
		{name: "length", mutate: func(response wire.Message) {
			response["msgSegHead"].(wire.Message)["dataLength"] = int32(2)
		}, want: ErrAckMismatch},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var attempts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				request, err := decodePolicyRequest(r)
				if err != nil {
					t.Errorf("decode request: %v", err)
					return
				}
				_, _ = w.Write(policyResponse(request, test.errorCode, test.retCode, test.mutate))
			}))
			defer server.Close()
			candidate := policyServer(t, server)
			data := []byte{1}
			source := newPolicySource(data)
			var progress atomic.Int32
			uploader := &Uploader{
				Servers: []Server{candidate}, BlockSize: 1, RetryBaseDelay: time.Nanosecond,
				OnProgress: func(int64) { progress.Add(1) },
			}
			err := uploader.Upload(context.Background(), policyUploadRequest(source, data, true))
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if attempts.Load() != 1 {
				t.Fatalf("attempts = %d, invalid ACK must not be retried", attempts.Load())
			}
			if progress.Load() != 0 {
				t.Fatalf("progress callbacks = %d after invalid ACK", progress.Load())
			}
			if source.closes.Load() != 1 {
				t.Fatalf("source closes = %d", source.closes.Load())
			}
			if uploader.History.Len() != 0 {
				t.Fatal("invalid ACK established node history")
			}
		})
	}
}

func TestUploadTransportRetryExhaustionClosesSource(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		if _, err := decodePolicyRequest(r); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		abortPolicyConnection(t, w)
	}))
	defer server.Close()
	data := []byte{1, 2}
	source := newPolicySource(data)
	uploader := &Uploader{
		Servers: []Server{policyServer(t, server)}, MaxChunkAttempts: 2,
		RetryBaseDelay: time.Millisecond, BackpressureDelay: time.Millisecond,
	}
	err := uploader.Upload(context.Background(), policyUploadRequest(source, data, true))
	if !errors.Is(err, ErrRetryExhausted) {
		t.Fatalf("error = %v, want retry exhaustion", err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts = %d, want 2", attempts.Load())
	}
	if source.closes.Load() != 1 || source.reads.Load() != 1 {
		t.Fatalf("source reads=%d closes=%d; retry must reuse the unconfirmed block", source.reads.Load(), source.closes.Load())
	}
}

func TestUploadRotatesCandidatesAndRemembersValidatedSuccess(t *testing.T) {
	var failedAttempts atomic.Int32
	failed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		failedAttempts.Add(1)
		if _, err := decodePolicyRequest(r); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		abortPolicyConnection(t, w)
	}))
	defer failed.Close()
	var mu sync.Mutex
	var sequences, retries []int32
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, err := decodePolicyRequest(r)
		if err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		mu.Lock()
		sequences = append(sequences, policyInt32(policyBase(request), "seq"))
		retries = append(retries, policyInt32(policyBase(request), "retryTimes"))
		mu.Unlock()
		writePolicyResponse(w, request)
	}))
	defer healthy.Close()
	failedServer := policyServer(t, failed)
	healthyServer := policyServer(t, healthy)
	uploader := &Uploader{
		Servers: []Server{failedServer, healthyServer}, Concurrency: 2,
		RetryBaseDelay: time.Millisecond,
	}
	for upload := 0; upload < 2; upload++ {
		data := []byte{byte(upload + 1)}
		source := newPolicySource(data)
		if err := uploader.Upload(context.Background(), policyUploadRequest(source, data, true)); err != nil {
			t.Fatalf("upload %d: %v", upload, err)
		}
		if source.closes.Load() != 1 {
			t.Fatalf("upload %d source closes = %d", upload, source.closes.Load())
		}
	}
	if failedAttempts.Load() != 1 {
		t.Fatalf("failed candidate attempts = %d, want only the first upload", failedAttempts.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if fmt.Sprint(sequences) != "[2 1]" || fmt.Sprint(retries) != "[1 0]" {
		t.Fatalf("healthy sequences=%v retries=%v, want per-file [2 1] and [1 0]", sequences, retries)
	}
}

func TestUploadSpecialRetryCodesAreBounded(t *testing.T) {
	t.Run("both codes recover with updated retryTimes", func(t *testing.T) {
		var attempts atomic.Int32
		var mu sync.Mutex
		var retries []int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			request, err := decodePolicyRequest(r)
			if err != nil {
				t.Errorf("decode request: %v", err)
				return
			}
			attempt := attempts.Add(1)
			mu.Lock()
			retries = append(retries, policyInt32(policyBase(request), "retryTimes"))
			mu.Unlock()
			code := int32(102902)
			if attempt == 2 {
				code = 302902
			}
			if attempt >= 3 {
				code = 0
			}
			_, _ = w.Write(policyResponse(request, code, 0, nil))
		}))
		defer server.Close()
		data := []byte{1}
		source := newPolicySource(data)
		uploader := &Uploader{
			Servers: []Server{policyServer(t, server)}, Concurrency: 4,
			MaxDelayRetries: 3, BackpressureDelay: time.Millisecond,
		}
		if err := uploader.Upload(context.Background(), policyUploadRequest(source, data, true)); err != nil {
			t.Fatal(err)
		}
		if attempts.Load() != 3 || source.closes.Load() != 1 {
			t.Fatalf("attempts=%d closes=%d", attempts.Load(), source.closes.Load())
		}
		mu.Lock()
		defer mu.Unlock()
		if fmt.Sprint(retries) != "[0 1 2]" {
			t.Fatalf("retryTimes = %v", retries)
		}
	})

	t.Run("persistent code exhausts its separate budget", func(t *testing.T) {
		var attempts atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			request, err := decodePolicyRequest(r)
			if err != nil {
				t.Errorf("decode request: %v", err)
				return
			}
			_, _ = w.Write(policyResponse(request, 102902, 0, nil))
		}))
		defer server.Close()
		data := []byte{1}
		source := newPolicySource(data)
		uploader := &Uploader{
			Servers: []Server{policyServer(t, server)}, MaxDelayRetries: 2,
			BackpressureDelay: time.Millisecond,
		}
		err := uploader.Upload(context.Background(), policyUploadRequest(source, data, true))
		if !errors.Is(err, ErrServerRejected) || attempts.Load() != 2 {
			t.Fatalf("error=%v attempts=%d", err, attempts.Load())
		}
		if source.closes.Load() != 1 {
			t.Fatalf("source closes = %d", source.closes.Load())
		}
	})
}

func TestUploadBackpressureReducesNewRequestsToOne(t *testing.T) {
	data := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	var zeroAttempts atomic.Int32
	var reduced atomic.Bool
	var active, maximum atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, err := decodePolicyRequest(r)
		if err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		offset := policyOffset(request)
		attempt := int32(0)
		if offset == 0 {
			attempt = zeroAttempts.Add(1)
			if attempt == 2 {
				reduced.Store(true)
			}
		}
		counted := reduced.Load()
		if counted {
			current := active.Add(1)
			setPolicyMaximum(&maximum, current)
			defer active.Add(-1)
			time.Sleep(3 * time.Millisecond)
		}
		if offset == 0 && attempt == 1 {
			_, _ = w.Write(policyResponse(request, 102902, 0, nil))
			return
		}
		writePolicyResponse(w, request)
	}))
	defer server.Close()
	source := newPolicySource(data)
	uploader := &Uploader{
		Servers: []Server{policyServer(t, server)}, Concurrency: 4, BlockSize: 1,
		BackpressureDelay: 15 * time.Millisecond,
	}
	if err := uploader.Upload(context.Background(), policyUploadRequest(source, data, true)); err != nil {
		t.Fatal(err)
	}
	if zeroAttempts.Load() != 2 {
		t.Fatalf("offset zero attempts = %d", zeroAttempts.Load())
	}
	if maximum.Load() != 1 {
		t.Fatalf("new requests active after backpressure = %d, want 1", maximum.Load())
	}
}

func TestUploadOutOfOrderCompletionAndFinalBarrier(t *testing.T) {
	data := []byte{1, 2, 3}
	oneServed := make(chan struct{})
	var oneOnce sync.Once
	var mu sync.Mutex
	var completionOrder []int64
	sequences := make(map[int32]struct{})
	var progressMu sync.Mutex
	var progress []int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, err := decodePolicyRequest(r)
		if err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		offset := policyOffset(request)
		mu.Lock()
		sequences[policyInt32(policyBase(request), "seq")] = struct{}{}
		mu.Unlock()
		if offset == 0 {
			select {
			case <-oneServed:
			case <-r.Context().Done():
				return
			}
		}
		mu.Lock()
		completionOrder = append(completionOrder, offset)
		mu.Unlock()
		writePolicyResponse(w, request)
		if offset == 1 {
			oneOnce.Do(func() { close(oneServed) })
		}
	}))
	defer server.Close()
	source := newPolicySource(data)
	uploader := &Uploader{
		Servers: []Server{policyServer(t, server)}, BlockSize: 1,
		OnProgress: func(offset int64) {
			progressMu.Lock()
			progress = append(progress, offset)
			progressMu.Unlock()
		},
	}
	if err := uploader.UploadParallel(context.Background(), policyUploadRequest(source, data, true), 4); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	order := append([]int64(nil), completionOrder...)
	sequenceCount := len(sequences)
	mu.Unlock()
	if fmt.Sprint(order) != "[1 0 2]" {
		t.Fatalf("response completion order = %v, want [1 0 2]", order)
	}
	if sequenceCount != 3 {
		t.Fatalf("distinct parallel sequences = %d, want 3", sequenceCount)
	}
	progressMu.Lock()
	defer progressMu.Unlock()
	if fmt.Sprint(progress) != "[1 2 3]" {
		t.Fatalf("contiguous progress = %v", progress)
	}
	if source.closes.Load() != 1 {
		t.Fatalf("source closes = %d", source.closes.Load())
	}
}

func TestUploadBoundsLookaheadAndFinalReadBehindStalledChunk(t *testing.T) {
	data := make([]byte, 30)
	for i := range data {
		data[i] = byte(i)
	}
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	var active, maximum atomic.Int32
	var finalStarted atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, err := decodePolicyRequest(r)
		if err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		offset := policyOffset(request)
		if offset == int64(len(data)-1) {
			finalStarted.Store(true)
		}
		current := active.Add(1)
		setPolicyMaximum(&maximum, current)
		defer active.Add(-1)
		if offset == 0 {
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		writePolicyResponse(w, request)
	}))
	defer server.Close()
	source := newPolicySource(data)
	uploader := &Uploader{
		Servers: []Server{policyServer(t, server)}, BlockSize: 1, Concurrency: 4,
		ResponseTimeout: time.Second, Timeout: 5 * time.Second,
	}
	result := make(chan error, 1)
	go func() {
		result <- uploader.Upload(context.Background(), policyUploadRequest(source, data, true))
	}()
	deadline := time.Now().Add(3 * time.Second)
	for source.reads.Load() < maxUploadLookahead && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := source.reads.Load(); got != maxUploadLookahead {
		t.Fatalf("reads at stalled first chunk = %d, want %d", got, maxUploadLookahead)
	}
	time.Sleep(75 * time.Millisecond)
	if got := source.reads.Load(); got != maxUploadLookahead {
		t.Fatalf("lookahead grew to %d reads", got)
	}
	if finalStarted.Load() {
		t.Fatal("final chunk started before every preceding chunk was confirmed")
	}
	if maximum.Load() > 4 {
		t.Fatalf("active requests reached %d", maximum.Load())
	}
	unblock()
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("upload did not finish after releasing first chunk")
	}
	if source.reads.Load() != int64(len(data)) || source.closes.Load() != 1 {
		t.Fatalf("source reads=%d closes=%d", source.reads.Load(), source.closes.Load())
	}
}

func TestUploadTotalDeadlineClosesSourceAndDrainsReadAndRequest(t *testing.T) {
	data := []byte{1, 2, 3}
	requestStarted := make(chan struct{})
	requestStopped := make(chan struct{})
	secondReadStarted := make(chan struct{})
	releaseRead := make(chan struct{})
	var requestOnce, stoppedOnce, readOnce, releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(releaseRead) }) }
	defer unblock()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := decodePolicyRequest(r); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		requestOnce.Do(func() { close(requestStarted) })
		<-r.Context().Done()
		stoppedOnce.Do(func() { close(requestStopped) })
	}))
	defer server.Close()
	source := newPolicySource(data)
	source.beforeRead = func(read int64) {
		if read == 2 {
			readOnce.Do(func() { close(secondReadStarted) })
			<-releaseRead
		}
	}
	uploader := &Uploader{
		Servers: []Server{policyServer(t, server)}, BlockSize: 1, Concurrency: 2,
		ResponseTimeout: 5 * time.Second, Timeout: 50 * time.Millisecond,
	}
	result := make(chan error, 1)
	go func() {
		result <- uploader.Upload(context.Background(), policyUploadRequest(source, data, true))
	}()
	waitPolicySignal(t, requestStarted, "first request")
	waitPolicySignal(t, secondReadStarted, "blocked source read")
	waitPolicySignal(t, requestStopped, "deadline to cancel request")
	closeDeadline := time.Now().Add(3 * time.Second)
	for source.closes.Load() == 0 && time.Now().Before(closeDeadline) {
		time.Sleep(time.Millisecond)
	}
	if source.closes.Load() != 1 {
		t.Fatalf("source closes after deadline = %d, want concurrent close", source.closes.Load())
	}
	select {
	case err := <-result:
		t.Fatalf("upload returned before blocked source read drained: %v", err)
	default:
	}
	unblock()
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want total deadline", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("upload did not drain after source read was released")
	}
	if source.closes.Load() != 1 {
		t.Fatalf("source closes = %d", source.closes.Load())
	}
}

func TestUploadResponseIdleTimeoutAndReset(t *testing.T) {
	t.Run("incoming bytes reset the idle timer", func(t *testing.T) {
		var attempts atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			request, err := decodePolicyRequest(r)
			if err != nil {
				t.Errorf("decode request: %v", err)
				return
			}
			frame := policyResponse(request, 0, 0, nil)
			w.Header().Set("Content-Length", strconv.Itoa(len(frame)))
			w.WriteHeader(http.StatusOK)
			flusher := w.(http.Flusher)
			_, _ = w.Write(frame[:1])
			flusher.Flush()
			time.Sleep(150 * time.Millisecond)
			_, _ = w.Write(frame[1:2])
			flusher.Flush()
			time.Sleep(150 * time.Millisecond)
			_, _ = w.Write(frame[2:])
		}))
		defer server.Close()
		data := []byte{1}
		uploader := &Uploader{
			Servers: []Server{policyServer(t, server)}, ResponseTimeout: 250 * time.Millisecond,
			Timeout: 3 * time.Second,
		}
		if err := uploader.Upload(context.Background(), policyUploadRequest(newPolicySource(data), data, false)); err != nil {
			t.Fatalf("fixed per-response timeout would fail this trickle: %v", err)
		}
		if attempts.Load() != 1 {
			t.Fatalf("attempts = %d", attempts.Load())
		}
	})

	t.Run("a stalled response retries only its chunk", func(t *testing.T) {
		var attempts atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempt := attempts.Add(1)
			request, err := decodePolicyRequest(r)
			if err != nil {
				t.Errorf("decode request: %v", err)
				return
			}
			frame := policyResponse(request, 0, 0, nil)
			w.Header().Set("Content-Length", strconv.Itoa(len(frame)))
			w.WriteHeader(http.StatusOK)
			if attempt == 1 {
				_, _ = w.Write(frame[:1])
				w.(http.Flusher).Flush()
				time.Sleep(150 * time.Millisecond)
				return
			}
			_, _ = w.Write(frame)
		}))
		defer server.Close()
		data := []byte{1}
		uploader := &Uploader{
			Servers: []Server{policyServer(t, server)}, ResponseTimeout: 50 * time.Millisecond,
			RetryBaseDelay: time.Millisecond, MaxChunkAttempts: 2, Timeout: 3 * time.Second,
		}
		if err := uploader.Upload(context.Background(), policyUploadRequest(newPolicySource(data), data, false)); err != nil {
			t.Fatal(err)
		}
		if attempts.Load() != 2 {
			t.Fatalf("attempts = %d, want stalled attempt plus retry", attempts.Load())
		}
	})
}

func TestUploadParallelValidatesConcurrency(t *testing.T) {
	data := []byte{1}
	for _, concurrency := range []int{-1, 0, 5} {
		source := newPolicySource(data)
		uploader := &Uploader{Host: "127.0.0.1", Port: 1}
		if err := uploader.UploadParallel(context.Background(), policyUploadRequest(source, data, true), concurrency); err == nil {
			t.Fatalf("accepted concurrency %d", concurrency)
		}
		if source.closes.Load() != 1 {
			t.Fatalf("concurrency %d source closes = %d", concurrency, source.closes.Load())
		}
	}
	for _, concurrency := range []int{-1, 5} {
		source := newPolicySource(data)
		uploader := &Uploader{Host: "127.0.0.1", Port: 1, Concurrency: concurrency}
		if err := uploader.Upload(context.Background(), policyUploadRequest(source, data, true)); err == nil {
			t.Fatalf("accepted configured concurrency %d", concurrency)
		}
		if source.closes.Load() != 1 {
			t.Fatalf("configured concurrency %d source closes = %d", concurrency, source.closes.Load())
		}
	}
}

func TestDefaultTransportPolicy(t *testing.T) {
	if DefaultResponseTimeout != 30*time.Second {
		t.Fatalf("response idle default = %s", DefaultResponseTimeout)
	}
	if DefaultUploadTimeout != 30*time.Minute {
		t.Fatalf("whole-file default = %s", DefaultUploadTimeout)
	}
	if DefaultConnectTimeout != 3*time.Second {
		t.Fatalf("handshake default = %s", DefaultConnectTimeout)
	}
}
