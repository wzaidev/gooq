package signer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const workerHelperFlag = "GO_WANT_ACIDIFY_WORKER_HELPER"

type workerHelperBackend struct {
	mode       string
	markerPath string
	logPath    string
}

func (b *workerHelperBackend) Sign(_ string, _ int32, _ []byte) (Signature, error) {
	if b.logPath != "" {
		file, err := os.OpenFile(b.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return Signature{}, err
		}
		_, _ = io.WriteString(file, "request\n")
		_ = file.Close()
	}
	first := false
	if b.markerPath != "" {
		file, err := os.OpenFile(b.markerPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			first = true
			_ = file.Close()
		} else if !os.IsExist(err) {
			return Signature{}, err
		}
	}
	switch b.mode {
	case "crash_once":
		if first {
			os.Exit(23)
		}
	case "delay_once":
		if first {
			time.Sleep(350 * time.Millisecond)
		}
	case "fail_once":
		if first {
			return Signature{}, errors.New("synthetic backend failure")
		}
	}
	return Signature{Sign: bytes.Repeat([]byte{0x42}, 48), Extra: []byte{0x99}}, nil
}

func (b *workerHelperBackend) Version() string { return Version54395 }
func (b *workerHelperBackend) ModuleSHA256() string {
	if b.mode == "badhash" {
		return strings.Repeat("c", 64)
	}
	return strings.Repeat("b", 64)
}

// TestWorkerHelperProcess is only active when invoked as a child process by the
// supervisor tests. It calls os.Exit so the Go test harness never writes text
// into the binary IPC stream.
func TestWorkerHelperProcess(t *testing.T) {
	if os.Getenv(workerHelperFlag) != "1" {
		return
	}
	mode := os.Getenv("ACIDIFY_WORKER_HELPER_MODE")
	if mode == "startup_crash" {
		os.Exit(24)
	}
	if mode == "startup_delay" {
		time.Sleep(250 * time.Millisecond)
	}
	backend := &workerHelperBackend{
		mode: mode, markerPath: os.Getenv("ACIDIFY_WORKER_HELPER_MARKER"),
		logPath: os.Getenv("ACIDIFY_WORKER_HELPER_LOG"),
	}
	input, output, closeStreams, streamsErr := WorkerStreams()
	if streamsErr != nil {
		os.Exit(25)
	}
	if mode == "idle_exit_once" {
		marker := os.Getenv("ACIDIFY_WORKER_HELPER_MARKER")
		first := false
		file, openErr := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if openErr == nil {
			first = true
			_ = file.Close()
		}
		if first {
			ready, _ := encodeWorkerReady(backend.Version(), backend.ModuleSHA256())
			_ = writeWorkerBytes(output, ready)
			time.Sleep(40 * time.Millisecond)
			os.Exit(27)
		}
	}
	if err := ServeWorker(backend, input, output); err != nil {
		closeStreams()
		os.Exit(25)
	}
	closeStreams()
	os.Exit(0)
}

func helperWorkerCommandFactory(mode, marker, logPath string) func() (*exec.Cmd, error) {
	return func() (*exec.Cmd, error) {
		command := exec.Command(os.Args[0], "-test.run=^TestWorkerHelperProcess$")
		command.Env = append(os.Environ(),
			workerHelperFlag+"=1",
			"ACIDIFY_WORKER_HELPER_MODE="+mode,
			"ACIDIFY_WORKER_HELPER_MARKER="+marker,
			"ACIDIFY_WORKER_HELPER_LOG="+logPath,
		)
		command.Stderr = io.Discard
		return command, nil
	}
}

func newHelperWorkerBackend(t testing.TB, mode string) (*WorkerBackend, string, string) {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "first-marker")
	logPath := filepath.Join(dir, "request.log")
	config := WorkerBackendConfig{StartupTimeout: 2 * time.Second}
	backend, err := newWorkerBackend(config, Version54395, strings.Repeat("b", 64), helperWorkerCommandFactory(mode, marker, logPath))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = backend.Close() })
	return backend, marker, logPath
}

func readRequestLog(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	return strings.Count(string(data), "request\n")
}

func waitForRequestLog(t *testing.T, path string, want int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if readRequestLog(t, path) >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("worker request log did not reach %d", want)
}

func TestWorkerBackendWarmReuseAndClose(t *testing.T) {
	backend, _, logPath := newHelperWorkerBackend(t, "normal")
	ctx := context.Background()
	first, err := backend.SignContext(ctx, "wtlogin.trans_emp", -1, []byte{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.Sign, bytes.Repeat([]byte{0x42}, 48)) || !bytes.Equal(first.Extra, []byte{0x99}) || len(first.Token) != 0 {
		t.Fatalf("first signature = %+v", first)
	}
	first.Sign[0] = 0
	second, err := backend.SignContext(ctx, "wtlogin.login", 42, []byte{4})
	if err != nil {
		t.Fatal(err)
	}
	if second.Sign[0] != 0x42 {
		t.Fatal("worker result aliased a prior returned signature")
	}
	if err := backend.CheckReady(ctx); err != nil {
		t.Fatal(err)
	}
	stats := backend.Stats()
	if stats.Generation != 1 || stats.Started != 1 || stats.Retired != 0 || stats.Requests != 2 ||
		stats.LastRequestID != 2 || !stats.Active || stats.LastOutcome != "OK" || readRequestLog(t, logPath) != 2 {
		t.Fatalf("stats = %+v requests=%d", stats, readRequestLog(t, logPath))
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	if stats := backend.Stats(); stats.Active || stats.LastOutcome != "CLOSED" {
		t.Fatalf("closed stats = %+v", stats)
	}
	if result, err := backend.SignContext(ctx, "wtlogin.trans_emp", 1, nil); result.Sign != nil || !errors.Is(err, ErrWorkerClosed) {
		t.Fatalf("post-close result = %+v, %v", result, err)
	}
}

func TestWorkerBackendThroughStrictHTTPHandler(t *testing.T) {
	backend, _, logPath := newHelperWorkerBackend(t, "normal")
	handler, err := NewHandler(backend, testToken)
	if err != nil {
		t.Fatal(err)
	}
	request := authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{"cmd":"wtlogin.trans_emp","seq":7,"src":"01020304"}`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	want := fmt.Sprintf(`{"version":%q,"value":{"sign":%q,"token":"","extra":"99"}}`, Version54395, strings.Repeat("42", 48))
	if response.Body.String() != want {
		t.Fatalf("body=%s want=%s", response.Body.String(), want)
	}
	stats := backend.Stats()
	if stats.Requests != 1 || stats.Started != 1 || stats.Generation != 1 || !stats.Active || readRequestLog(t, logPath) != 1 {
		t.Fatalf("handler worker stats=%+v log=%d", stats, readRequestLog(t, logPath))
	}
}

// BenchmarkWorkerBackendIPC measures the parent/worker supervision, frame
// encoding, two pipes and child helper round trip with a preallocated response
// stub. It deliberately excludes HTTP and real wrapper.node computation.
func BenchmarkWorkerBackendIPC(b *testing.B) {
	backend, _, _ := newHelperWorkerBackend(b, "normal")
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result, err := backend.SignContext(ctx, "wtlogin.trans_emp", int32(i), []byte{1, 2, 3, 4})
		if err != nil || len(result.Sign) != 48 {
			b.Fatalf("worker call = %+v, %v", result, err)
		}
		benchmarkSink = len(result.Sign)
	}
	b.StopTimer()
	stats := backend.Stats()
	if stats.Generation != 1 || stats.Started != 1 || stats.Requests != uint64(b.N) {
		b.Fatalf("worker benchmark stats = %+v", stats)
	}
}

func TestWorkerBackendHTTPPreSendUnavailableAndAmbiguousMapping(t *testing.T) {
	t.Run("identity mismatch is pre-send unavailable", func(t *testing.T) {
		backend, _, logPath := newHelperWorkerBackend(t, "badhash")
		handler, err := NewHandler(backend, testToken)
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{"cmd":"wtlogin.trans_emp","seq":1,"src":"01"}`))
		if response.Code != http.StatusServiceUnavailable || response.Body.String() != `{"error":"SIGNER_UNAVAILABLE"}` {
			t.Fatalf("unavailable HTTP status=%d body=%s", response.Code, response.Body.String())
		}
		if stats := backend.Stats(); stats.Requests != 0 || readRequestLog(t, logPath) != 0 {
			t.Fatalf("unavailable request reached worker: stats=%+v log=%d", stats, readRequestLog(t, logPath))
		}
	})

	t.Run("post-send crash stays generic and new request recovers", func(t *testing.T) {
		backend, _, logPath := newHelperWorkerBackend(t, "crash_once")
		handler, err := NewHandler(backend, testToken)
		if err != nil {
			t.Fatal(err)
		}
		first := httptest.NewRecorder()
		handler.ServeHTTP(first, authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{"cmd":"wtlogin.trans_emp","seq":1,"src":"01"}`))
		if first.Code != http.StatusBadRequest || first.Body.String() != `{"error":"SIGNING_REQUEST_REJECTED"}` {
			t.Fatalf("ambiguous HTTP status=%d body=%s", first.Code, first.Body.String())
		}
		if readRequestLog(t, logPath) != 1 || backend.Generation() != 1 {
			t.Fatalf("ambiguous request was replayed: log=%d gen=%d", readRequestLog(t, logPath), backend.Generation())
		}
		second := httptest.NewRecorder()
		handler.ServeHTTP(second, authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{"cmd":"wtlogin.trans_emp","seq":2,"src":"02"}`))
		if second.Code != http.StatusOK || backend.Generation() != 2 || readRequestLog(t, logPath) != 2 {
			t.Fatalf("recovery HTTP status=%d body=%s gen=%d log=%d", second.Code, second.Body.String(), backend.Generation(), readRequestLog(t, logPath))
		}
	})
}

func TestWorkerBackendIdleDeathIsDetectedBeforeNewRequest(t *testing.T) {
	backend, _, logPath := newHelperWorkerBackend(t, "idle_exit_once")
	if err := backend.warm(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := backend.Stats()
	if !first.Active || first.Generation != 1 || first.PID == 0 || first.LastPID != first.PID {
		t.Fatalf("initial worker stats = %+v", first)
	}
	deadline := time.Now().Add(time.Second)
	for backend.Stats().Active && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	stats := backend.Stats()
	if stats.Active || stats.Generation != 1 || stats.Retired != 1 || stats.Requests != 0 || stats.LastOutcome != "WORKER_LOST" {
		t.Fatalf("idle-dead stats = %+v", stats)
	}
	if readRequestLog(t, logPath) != 0 {
		t.Fatalf("idle death ran a request: log=%d", readRequestLog(t, logPath))
	}
	second, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 1, []byte{1})
	if err != nil || len(second.Sign) != 48 {
		t.Fatalf("new request after idle death = %+v, %v", second, err)
	}
	stats = backend.Stats()
	if stats.Generation != 2 || stats.Started != 2 || stats.Retired != 1 || stats.Requests != 1 ||
		stats.PID == 0 || stats.PID == first.PID || !stats.Active || readRequestLog(t, logPath) != 1 {
		t.Fatalf("post-idle-death stats = %+v log=%d", stats, readRequestLog(t, logPath))
	}
}

func TestWorkerBackendCrashRetiresGenerationWithoutRetry(t *testing.T) {
	backend, _, logPath := newHelperWorkerBackend(t, "crash_once")
	result, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 7, []byte{1})
	var ambiguous *WorkerAmbiguousError
	if result.Sign != nil || !errors.As(err, &ambiguous) || ambiguous.Generation != 1 || ambiguous.RequestID != 1 ||
		!errors.Is(err, ErrWorkerAmbiguous) || !errors.Is(err, ErrSignatureUnavailable) {
		t.Fatalf("crash result = %+v, %v", result, err)
	}
	stats := backend.Stats()
	if stats.Active || stats.Generation != 1 || stats.Retired != 1 || stats.Requests != 1 || stats.LastOutcome != "WORKER_LOST" {
		t.Fatalf("stats after crash = %+v", stats)
	}
	if readRequestLog(t, logPath) != 1 {
		t.Fatalf("crashed request was replayed: count=%d", readRequestLog(t, logPath))
	}
	second, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 7, []byte{1})
	if err != nil || len(second.Sign) != 48 {
		t.Fatalf("new request after crash = %+v, %v", second, err)
	}
	stats = backend.Stats()
	if stats.Generation != 2 || stats.Started != 2 || stats.Retired != 1 || stats.Requests != 2 ||
		stats.LastRequestID != 2 || !stats.Active || readRequestLog(t, logPath) != 2 {
		t.Fatalf("restarted stats = %+v log=%d", stats, readRequestLog(t, logPath))
	}
}

func TestWorkerBackendStartupTimeoutIsPreSend(t *testing.T) {
	backend, _, logPath := newHelperWorkerBackend(t, "startup_delay")
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	result, err := backend.SignContext(ctx, "wtlogin.trans_emp", 9, []byte{1})
	if result.Sign != nil || !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrWorkerUnavailable) || errors.Is(err, ErrWorkerAmbiguous) {
		t.Fatalf("startup timeout result = %+v, %v", result, err)
	}
	stats := backend.Stats()
	if stats.Active || stats.Requests != 0 || stats.Started != 1 || stats.Retired != 1 || stats.LastOutcome != "PRESTART" || readRequestLog(t, logPath) != 0 {
		t.Fatalf("startup timeout stats = %+v log=%d", stats, readRequestLog(t, logPath))
	}
}

func TestWorkerBackendTimeoutIsAmbiguousAndRestartIsFutureOnly(t *testing.T) {
	backend, _, logPath := newHelperWorkerBackend(t, "delay_once")
	if err := backend.CheckReady(context.Background()); err != nil {
		t.Fatalf("warm readiness failed: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	result, err := backend.SignContext(ctx, "wtlogin.trans_emp", 9, []byte{1})
	if result.Sign != nil || !errors.Is(err, ErrWorkerAmbiguous) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout result = %+v, %v", result, err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("timed-out worker was not stopped promptly: %v", elapsed)
	}
	stats := backend.Stats()
	if stats.Active || stats.Retired != 1 || stats.Requests != 1 || stats.LastOutcome != "TIMEOUT" || readRequestLog(t, logPath) != 1 {
		t.Fatalf("timeout stats = %+v log=%d", stats, readRequestLog(t, logPath))
	}
	second, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 9, []byte{1})
	if err != nil || len(second.Sign) != 48 {
		t.Fatalf("future request = %+v, %v", second, err)
	}
	stats = backend.Stats()
	if stats.Generation != 2 || stats.Requests != 2 || stats.Started != 2 || readRequestLog(t, logPath) != 2 {
		t.Fatalf("timeout restart stats = %+v log=%d", stats, readRequestLog(t, logPath))
	}
}

func TestWorkerBackendSigningFailureRetiresGeneration(t *testing.T) {
	backend, _, logPath := newHelperWorkerBackend(t, "fail_once")
	result, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 1, nil)
	if result.Sign != nil || !errors.Is(err, ErrWorkerAmbiguous) || !errors.Is(err, ErrSignatureUnavailable) {
		t.Fatalf("failure result = %+v, %v", result, err)
	}
	stats := backend.Stats()
	if stats.Active || stats.Retired != 1 || stats.LastOutcome != "SIGN_FAILED" || readRequestLog(t, logPath) != 1 {
		t.Fatalf("failure stats = %+v log=%d", stats, readRequestLog(t, logPath))
	}
	second, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 1, nil)
	if err != nil || len(second.Sign) != 48 || backend.Generation() != 2 || readRequestLog(t, logPath) != 2 {
		t.Fatalf("post-failure future request = %+v, %v gen=%d", second, err, backend.Generation())
	}
}

func TestWorkerBackendStartupRejectsBadIdentityAndCrash(t *testing.T) {
	for _, mode := range []string{"badhash", "startup_crash"} {
		t.Run(mode, func(t *testing.T) {
			backend, _, logPath := newHelperWorkerBackend(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			err := backend.warm(ctx)
			if !errors.Is(err, ErrWorkerUnavailable) {
				t.Fatalf("warm error = %v", err)
			}
			stats := backend.Stats()
			if stats.Active || stats.Requests != 0 || stats.Started != 1 || stats.Retired != 1 || readRequestLog(t, logPath) != 0 {
				t.Fatalf("startup stats = %+v log=%d", stats, readRequestLog(t, logPath))
			}
		})
	}
}

func TestWorkerBackendCanceledQueueIsPreSend(t *testing.T) {
	backend, _, logPath := newHelperWorkerBackend(t, "delay_once")
	firstDone := make(chan error, 1)
	go func() {
		result, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 1, []byte{1})
		if err == nil && len(result.Sign) != 48 {
			err = errors.New("short first result")
		}
		firstDone <- err
	}()
	waitForRequestLog(t, logPath, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	result, err := backend.SignContext(ctx, "wtlogin.trans_emp", 2, []byte{2})
	if result.Sign != nil || !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrWorkerAmbiguous) {
		t.Fatalf("queued cancel result = %+v, %v", result, err)
	}
	if err := <-firstDone; err != nil {
		t.Fatalf("first call failed: %v", err)
	}
	stats := backend.Stats()
	if stats.Generation != 1 || stats.Started != 1 || stats.Retired != 0 || stats.Requests != 1 ||
		stats.LastRequestID != 1 || readRequestLog(t, logPath) != 1 {
		t.Fatalf("queue stats = %+v log=%d", stats, readRequestLog(t, logPath))
	}
}

func TestWorkerBackendBoundedAdmissionAndQueuedClose(t *testing.T) {
	for _, capacity := range []int{-1, 65} {
		if _, err := newWorkerBackend(WorkerBackendConfig{MaxPending: capacity}, Version54395, strings.Repeat("b", 64), func() (*exec.Cmd, error) { return nil, errors.New("unused") }); err == nil {
			t.Fatalf("MaxPending=%d was accepted", capacity)
		}
	}
	t.Run("busy third caller is not sent", func(t *testing.T) {
		backend, _, logPath := newHelperWorkerBackend(t, "delay_once")
		first := make(chan error, 1)
		go func() {
			_, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 1, []byte{1})
			first <- err
		}()
		waitForRequestLog(t, logPath, 1)
		secondDone := make(chan error, 1)
		go func() {
			result, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 2, []byte{2})
			if err == nil && len(result.Sign) != 48 {
				err = errors.New("short queued result")
			}
			secondDone <- err
		}()
		deadline := time.Now().Add(time.Second)
		for backend.Stats().Admitted != 2 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if got := backend.Stats(); got.Capacity != 2 || got.Admitted != 2 {
			t.Fatalf("admission stats = %+v", got)
		}
		handler, err := NewHandler(backend, testToken)
		if err != nil {
			t.Fatal(err)
		}
		request := authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{"cmd":"wtlogin.trans_emp","seq":3,"src":"03"}`)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusServiceUnavailable || response.Body.String() != `{"error":"SIGNER_BUSY"}` {
			t.Fatalf("busy HTTP status=%d body=%s", response.Code, response.Body.String())
		}
		result, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 3, []byte{3})
		if result.Sign != nil || !errors.Is(err, ErrWorkerBusy) || errors.Is(err, ErrWorkerAmbiguous) {
			t.Fatalf("busy result = %+v, %v", result, err)
		}
		if err := <-first; err != nil {
			t.Fatalf("first call failed: %v", err)
		}
		if err := <-secondDone; err != nil {
			t.Fatalf("queued call failed: %v", err)
		}
		stats := backend.Stats()
		if stats.Requests != 2 || stats.Generation != 1 {
			t.Fatalf("final stats = %+v", stats)
		}
		if stats.BusyRejected != 2 || stats.Admitted != 0 || readRequestLog(t, logPath) != 2 {
			t.Fatalf("busy/queued stats = %+v log=%d", stats, readRequestLog(t, logPath))
		}
	})

	t.Run("close releases queued caller", func(t *testing.T) {
		backend, _, logPath := newHelperWorkerBackend(t, "delay_once")
		first := make(chan error, 1)
		go func() {
			_, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 1, nil)
			first <- err
		}()
		waitForRequestLog(t, logPath, 1)
		second := make(chan error, 1)
		go func() {
			_, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 2, nil)
			second <- err
		}()
		deadline := time.Now().Add(time.Second)
		for backend.Stats().Admitted != 2 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if err := backend.Close(); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-second:
			if !errors.Is(err, ErrWorkerClosed) || errors.Is(err, ErrWorkerAmbiguous) {
				t.Fatalf("queued close error = %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("queued caller was not released by Close")
		}
		if err := <-first; !errors.Is(err, ErrWorkerAmbiguous) {
			t.Fatalf("active close error = %v", err)
		}
		if readRequestLog(t, logPath) != 1 {
			t.Fatalf("queued call reached worker: log=%d", readRequestLog(t, logPath))
		}
	})
}

func TestWorkerBackendCloseDuringCallIsAmbiguous(t *testing.T) {
	backend, _, logPath := newHelperWorkerBackend(t, "delay_once")
	done := make(chan error, 1)
	go func() {
		_, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 1, []byte{1})
		done <- err
	}()
	waitForRequestLog(t, logPath, 1)
	started := time.Now()
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrWorkerAmbiguous) {
			t.Fatalf("closed in-flight error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("in-flight call did not finish after Close killed the worker")
	}
	if time.Since(started) > time.Second {
		t.Fatalf("worker Close was not prompt: %v", time.Since(started))
	}
	if backend.Generation() != 1 || readRequestLog(t, logPath) != 1 {
		t.Fatalf("generation=%d log=%d", backend.Generation(), readRequestLog(t, logPath))
	}
	if _, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 2, nil); !errors.Is(err, ErrWorkerClosed) {
		t.Fatalf("post-close error = %v", err)
	}
}
