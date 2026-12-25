package signer

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPureCountedInternalFailureDoesNotRollBackClass(t *testing.T) {
	for _, mode := range []string{"error", "short", "long"} {
		t.Run(mode, func(t *testing.T) {
			backend := newPureForTest(t, pureFreshEntropyHex)
			realSignState := backend.signState
			privateFailure := errors.New("synthetic post-transition failure")
			var classes []uint16
			backend.signState = func(body []byte, state pureSigningState) ([]byte, error) {
				classes = append(classes, binary.LittleEndian.Uint16(state.CommandField[1:3]))
				if len(classes) == 1 {
					switch mode {
					case "error":
						return nil, privateFailure
					case "short":
						return make([]byte, 47), nil
					case "long":
						return make([]byte, 49), nil
					}
				}
				return realSignState(body, state)
			}

			failed, err := backend.Sign(pureEasyLoginCommand, 1, []byte{0, 1, 0xff})
			if !errors.Is(err, ErrSignatureUnavailable) || errors.Is(err, privateFailure) || !signatureEmpty(failed) {
				t.Fatalf("first synthetic failure = %+v/%v", failed, err)
			}
			if backend.counter != 1 {
				t.Fatalf("failed counted call rolled back class to %d", backend.counter)
			}

			succeeded, err := backend.Sign(pureEasyLoginCommand, 2, []byte{0, 1, 0xff})
			if err != nil || len(succeeded.Sign) != 48 || backend.counter != 2 {
				t.Fatalf("recovery call = %d bytes/%v, counter=%d", len(succeeded.Sign), err, backend.counter)
			}
			if len(classes) != 2 || classes[0] != 1 || classes[1] != 2 {
				t.Fatalf("classes after failure and recovery = %v, want [1 2]", classes)
			}
		})
	}
}

func TestPureEnvironmentFailureIsStickyUntilNewProcess(t *testing.T) {
	backend := newPureForTest(t, pureFreshEntropyHex)
	backend.checkEnvironment = true
	injected := errors.New("synthetic environment transition")
	checkCalls := 0
	backend.environmentCheck = func() error {
		checkCalls++
		if checkCalls == 2 {
			return injected
		}
		return nil
	}
	clockCalls := 0
	backend.now = func() time.Time {
		clockCalls++
		return time.Unix(1700000000, 1000)
	}
	first, err := backend.Sign(pureEasyLoginCommand, 1, nil)
	if err != nil || len(first.Sign) != 48 || backend.counter != 1 {
		t.Fatalf("baseline call = %d bytes/%v counter=%d", len(first.Sign), err, backend.counter)
	}
	for index := 0; index < 2; index++ {
		signature, err := backend.Sign(pureEasyLoginCommand, int32(index+2), nil)
		if !errors.Is(err, injected) || !signatureEmpty(signature) || backend.counter != 1 {
			t.Fatalf("latched failure %d = %+v/%v counter=%d", index, signature, err, backend.counter)
		}
	}
	if checkCalls != 2 || clockCalls != 1 {
		t.Fatalf("latched environment was reevaluated or clock advanced: checks=%d clocks=%d", checkCalls, clockCalls)
	}
	handler, err := NewHandler(backend, testToken)
	if err != nil {
		t.Fatal(err)
	}
	health := serveRequest(handler, authorizedRequest(http.MethodGet, "http://127.0.0.1/health", ""))
	if health.Code != http.StatusServiceUnavailable || !strings.Contains(health.Body.String(), `"ready":false`) {
		t.Fatalf("latched health = %d %s", health.Code, health.Body.String())
	}

	// A new backend represents the required fresh process, not a rollback of
	// native environment history in the failed process.
	restarted := newPureForTest(t, pureFreshEntropyHex)
	signature, err := restarted.Sign(pureEasyLoginCommand, 1, nil)
	if err != nil || len(signature.Sign) != 48 || restarted.counter != 1 {
		t.Fatalf("fresh-process call = %d bytes/%v counter=%d", len(signature.Sign), err, restarted.counter)
	}
}

func TestPureTimeFileFailureRecoveryAndHTTPHealth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clock.time")
	opened, err := OpenPureWithClock(Version54395, bytes.NewReader(mustPureHex(t, pureFreshEntropyHex)), func() (time.Time, error) {
		return PureTimeFile(path)
	}, func() error {
		_, err := PureTimeFile(path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	backend := opened.(*pureBackend)
	handler, err := NewHandler(backend, testToken)
	if err != nil {
		t.Fatal(err)
	}
	writeTime := func(value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	assertClass := func(want uint16) {
		t.Helper()
		if backend.counter != want {
			t.Fatalf("class = %d, want %d", backend.counter, want)
		}
	}
	assertFailure := func() {
		t.Helper()
		signature, err := backend.Sign(pureEasyLoginCommand, 1, nil)
		if !errors.Is(err, ErrSignatureUnavailable) || !signatureEmpty(signature) {
			t.Fatalf("clock failure = %+v/%v", signature, err)
		}
	}
	assertSuccess := func() {
		t.Helper()
		signature, err := backend.Sign(pureEasyLoginCommand, 1, nil)
		if err != nil || len(signature.Sign) != 48 {
			t.Fatalf("clock recovery = %d bytes/%v", len(signature.Sign), err)
		}
	}

	// OpenPureWithClock does not pre-read the fixture. A missing first file must
	// fail closed, and a later valid read must clear the fixture clock error.
	assertFailure()
	assertClass(0)
	writeTime("1700000000000001000")
	assertSuccess()
	assertClass(1)

	writeTime("not-a-number")
	assertFailure()
	assertClass(1)
	writeTime("1700000000000002000")
	assertSuccess()
	assertClass(2)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	assertFailure()
	assertClass(2)

	// The separate readiness callback revalidates the current file without
	// consuming the signing clock's observed sequence. The deleted fixture must
	// make health unavailable rather than merely reporting a live process.
	health := serveRequest(handler, authorizedRequest(http.MethodGet, "http://127.0.0.1/health", ""))
	if health.Code != http.StatusServiceUnavailable || !strings.Contains(health.Body.String(), `"ready":false`) || !strings.Contains(health.Body.String(), `"signature_validity":"NOT_VERIFIED_WITH_QQ"`) {
		t.Fatalf("health during clock failure = %d %s", health.Code, health.Body.String())
	}
	rejected := serveRequest(handler, authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{"cmd":"`+pureEasyLoginCommand+`","seq":1,"src":""}`))
	assertErrorResponse(t, rejected, http.StatusBadRequest, `{"error":"SIGNING_REQUEST_REJECTED"}`)
	assertClass(2)

	writeTime("1700000000000003000")
	health = serveRequest(handler, authorizedRequest(http.MethodGet, "http://127.0.0.1/health", ""))
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), `"ready":true`) {
		t.Fatalf("health after clock recovery = %d %s", health.Code, health.Body.String())
	}
	recovered := serveRequest(handler, authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{"cmd":"`+pureEasyLoginCommand+`","seq":1,"src":""}`))
	if recovered.Code != http.StatusOK {
		t.Fatalf("HTTP recovery = %d %s", recovered.Code, recovered.Body.String())
	}
	assertClass(3)

	for _, test := range []struct {
		name  string
		value string
	}{
		{"nul", "1\x00"},
		{"unicode_digits", "１２３"},
		{"too_long_before_trim", strings.Repeat(" ", 64) + "1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			writeTime(test.value)
			assertFailure()
			assertClass(3)
		})
	}

	// The 64-byte cap is applied before TrimSpace; 63 spaces plus one digit is
	// valid even though the parsed value is only one byte long.
	writeTime(strings.Repeat(" ", 63) + "1")
	assertSuccess()
	assertClass(4)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	assertFailure()
	assertClass(4)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	writeTime("1700000000000004000")
	assertSuccess()
	assertClass(5)
}

func TestPureExactInFlightBoundaryCancellationAndReuse(t *testing.T) {
	backend := newPureForTest(t, pureFreshEntropyHex)
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	var clockCalls atomic.Int32
	backend.now = func() time.Time {
		if clockCalls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return time.Unix(1700000000, 1000)
	}

	type result struct {
		signature Signature
		err       error
	}
	first := make(chan result, 1)
	go func() {
		signature, err := backend.Sign(pureEasyLoginCommand, 0, nil)
		first <- result{signature, err}
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first signing call did not enter the fixture clock")
	}

	type queuedCall struct {
		cancel context.CancelFunc
		result chan result
	}
	queued := make([]queuedCall, pureMaxInFlight-1)
	for index := range queued {
		ctx, cancel := context.WithCancel(context.Background())
		outcome := make(chan result, 1)
		queued[index] = queuedCall{cancel: cancel, result: outcome}
		defer cancel()
		go func(sequence int32) {
			signature, err := backend.SignContext(ctx, pureEasyLoginCommand, sequence, nil)
			outcome <- result{signature, err}
		}(int32(index + 1))
	}
	waitPureCondition(t, 2*time.Second, func() bool { return len(backend.inFlight) == pureMaxInFlight }, "one active plus 31 queued calls")

	// The 33rd call is rejected synchronously at both the direct and HTTP
	// boundaries; neither rejection reads the clock or advances class.
	extra, err := backend.SignContext(context.Background(), pureEasyLoginCommand, 100, nil)
	if !errors.Is(err, ErrSignatureUnavailable) || !signatureEmpty(extra) {
		t.Fatalf("33rd direct call = %+v/%v", extra, err)
	}
	handler, err := NewHandler(backend, testToken)
	if err != nil {
		t.Fatal(err)
	}
	saturated := serveRequest(handler, authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{"cmd":"`+pureEasyLoginCommand+`","seq":100,"src":""}`))
	assertErrorResponse(t, saturated, http.StatusBadRequest, `{"error":"SIGNING_REQUEST_REJECTED"}`)
	health := serveRequest(handler, authorizedRequest(http.MethodGet, "http://127.0.0.1/health", ""))
	if health.Code != http.StatusServiceUnavailable || !strings.Contains(health.Body.String(), `"ready":false`) {
		t.Fatalf("health at queue saturation = %d %s", health.Code, health.Body.String())
	}
	if got := clockCalls.Load(); got != 1 || backend.counter != 0 {
		t.Fatalf("saturated calls had side effects: clocks=%d class=%d", got, backend.counter)
	}

	const canceledIndex = 7
	queued[canceledIndex].cancel()
	select {
	case outcome := <-queued[canceledIndex].result:
		if !errors.Is(outcome.err, ErrSignatureUnavailable) || !signatureEmpty(outcome.signature) {
			t.Fatalf("canceled queued call = %+v/%v", outcome.signature, outcome.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled queued call did not release its slot")
	}
	waitPureCondition(t, 2*time.Second, func() bool { return len(backend.inFlight) == pureMaxInFlight-1 }, "canceled slot release")

	replacement := make(chan result, 1)
	go func() {
		signature, err := backend.Sign(pureEasyLoginCommand, 101, nil)
		replacement <- result{signature, err}
	}()
	waitPureCondition(t, 2*time.Second, func() bool { return len(backend.inFlight) == pureMaxInFlight }, "replacement admission")
	unblock()

	unique := make(map[string]struct{}, pureMaxInFlight)
	acceptSuccess := func(outcome result) {
		t.Helper()
		if outcome.err != nil || len(outcome.signature.Sign) != 48 {
			t.Fatalf("admitted call = %d bytes/%v", len(outcome.signature.Sign), outcome.err)
		}
		unique[string(outcome.signature.Sign)] = struct{}{}
	}
	select {
	case outcome := <-first:
		acceptSuccess(outcome)
	case <-time.After(3 * time.Second):
		t.Fatal("active call did not finish")
	}
	for index, call := range queued {
		if index == canceledIndex {
			continue
		}
		select {
		case outcome := <-call.result:
			acceptSuccess(outcome)
		case <-time.After(3 * time.Second):
			t.Fatalf("queued call %d did not finish", index)
		}
	}
	select {
	case outcome := <-replacement:
		acceptSuccess(outcome)
	case <-time.After(3 * time.Second):
		t.Fatal("replacement call did not finish")
	}

	if len(unique) != pureMaxInFlight || backend.counter != pureMaxInFlight || clockCalls.Load() != pureMaxInFlight {
		t.Fatalf("completed unique=%d class=%d clocks=%d, want %d", len(unique), backend.counter, clockCalls.Load(), pureMaxInFlight)
	}
	if len(backend.gate) != 0 || len(backend.inFlight) != 0 {
		t.Fatalf("completion leaked slots: gate=%d inFlight=%d", len(backend.gate), len(backend.inFlight))
	}
}

func TestPureOutputAndPostReturnBodyIsolation(t *testing.T) {
	backend := newPureForTest(t, pureFreshEntropyHex)
	body := []byte{0, 0xc3, 0xa9, 0xff}
	original := bytes.Clone(body)
	first, err := backend.Sign("local.synthetic", 1, body)
	if err != nil {
		t.Fatal(err)
	}
	firstSnapshot := bytes.Clone(first.Sign)
	for index := range body {
		body[index] = 0x5a
	}
	if !bytes.Equal(first.Sign, firstSnapshot) {
		t.Fatal("post-return body mutation changed an earlier signature")
	}

	second, err := backend.Sign("local.synthetic", 2, original)
	if err != nil {
		t.Fatal(err)
	}
	secondSnapshot := bytes.Clone(second.Sign)
	if !bytes.Equal(first.Sign, secondSnapshot) {
		t.Fatal("equal fixture state and body did not reproduce the signature")
	}
	for index := range first.Sign {
		first.Sign[index] ^= 0xff
	}
	if !bytes.Equal(second.Sign, secondSnapshot) {
		t.Fatal("two returned Sign slices alias each other")
	}
	if !bytes.Equal(original, []byte{0, 0xc3, 0xa9, 0xff}) {
		t.Fatal("Sign mutated the caller's binary body")
	}
}

func FuzzPureSignDeterminismAndResultIsolation(f *testing.F) {
	f.Add("wtlogin.login", int32(-1), []byte{0, 1, 0, 0xff}, int64(1700000000), int32(1000))
	f.Add("wtlogin.login\x00ignored", int32(0), []byte{}, int64(1700000000), int32(999))
	f.Add("wtlogın.login", int32(1), []byte("Unicode 正文"), int64(1700000000), int32(999999999))
	f.Add(strings.Repeat("a", 256), int32(-1<<31), make([]byte, MaxSourceBytes), int64(4102444800), int32(0))
	f.Add(pureEasyLoginCommand, int32(1<<31-1), make([]byte, MaxSourceBytes+1), int64(0), int32(1000))
	f.Add(pureEasyLoginCommand, int32(1), []byte(nil), int64(-1), int32(999999999))
	f.Fuzz(func(t *testing.T, command string, sequence int32, body []byte, seconds int64, nanoseconds int32) {
		if len(body) > MaxSourceBytes+1 {
			body = body[:MaxSourceBytes+1]
		}
		original := bytes.Clone(body)
		now := time.Unix(seconds, int64(nanoseconds))
		firstBackend := newPureForTest(t, pureFreshEntropyHex)
		first, firstErr := firstBackend.signAtTime(command, sequence, body, now)
		secondBackend := newPureForTest(t, pureFreshEntropyHex)
		second, secondErr := secondBackend.signAtTime(command, sequence, original, now)

		if (firstErr == nil) != (secondErr == nil) {
			t.Fatalf("error mismatch: %v versus %v", firstErr, secondErr)
		}
		if firstErr != nil && firstErr.Error() != secondErr.Error() {
			t.Fatalf("error text mismatch: %v versus %v", firstErr, secondErr)
		}
		if !bytes.Equal(body, original) {
			t.Fatal("signing mutated its input body")
		}
		if firstErr != nil {
			if !signatureEmpty(first) || !signatureEmpty(second) {
				t.Fatal("failed signing returned output")
			}
			return
		}
		if len(first.Sign) != 48 || len(first.Token) != 0 || len(first.Extra) != 0 || !bytes.Equal(first.Sign, second.Sign) {
			t.Fatalf("nondeterministic or malformed result: %x/%x", first.Sign, second.Sign)
		}
		secondSnapshot := bytes.Clone(second.Sign)
		for index := range first.Sign {
			first.Sign[index] ^= 0xff
		}
		if !bytes.Equal(second.Sign, secondSnapshot) {
			t.Fatal("returned signatures alias")
		}
	})
}

func signatureEmpty(signature Signature) bool {
	return len(signature.Sign) == 0 && len(signature.Token) == 0 && len(signature.Extra) == 0
}

func waitPureCondition(t *testing.T, timeout time.Duration, condition func() bool, description string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	if !condition() {
		t.Fatalf("timed out waiting for %s", description)
	}
}
