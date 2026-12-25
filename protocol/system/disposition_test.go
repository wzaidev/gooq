package system

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
)

type auditedPacketResult struct {
	response    SsoResponse
	disposition RequestDisposition
	err         error
}

func waitForRequestDisposition(t *testing.T, snapshot func() []RequestDisposition, sequence int32, accept func(RequestDisposition) bool) RequestDisposition {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		for _, record := range snapshot() {
			if record.Sequence == sequence && accept(record) {
				return record
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("disposition for sequence %d did not reach requested state: %+v", sequence, snapshot())
	return RequestDisposition{}
}

func TestSessionDispositionDecodedSuccessAndSanitizedJSON(t *testing.T) {
	session, server := newPipeSession(t, SessionConfig{})
	result := make(chan auditedPacketResult, 1)
	request := simpleRequest(41)
	request.Payload = []byte("secret-payload-must-not-enter-audit")
	go func() {
		response, disposition, err := session.RequestWithDisposition(context.Background(), request)
		result <- auditedPacketResult{response: response, disposition: disposition, err: err}
	}()
	if _, err := binaryio.ReadFrame(server, DefaultMaxFrame); err != nil {
		t.Fatal(err)
	}
	response := makeResponse(t, 13, EncryptNone, nil, 41, 0, "test.cmd", "", []byte("accepted"), false)
	if err := writeResponseFrame(server, response); err != nil {
		t.Fatal(err)
	}
	got := <-result
	if got.err != nil || string(got.response.Response) != "accepted" {
		t.Fatalf("legacy response changed: %#v, %v", got.response, got.err)
	}
	record := got.disposition
	if record.RequestID == 0 || record.Sequence != 41 || record.Generation != session.Generation() || record.Generation == 0 {
		t.Fatalf("request identity = %+v", record)
	}
	if record.Write != RequestWriteComplete || record.Response != RequestResponseDecoded ||
		record.Outcome != RequestOutcomeResponseDecoded || record.Reason != RequestReasonNone || !record.Terminal() {
		t.Fatalf("decoded disposition = %+v", record)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "payload") || strings.Contains(string(encoded), "test.cmd") {
		t.Fatalf("audit retained request secrets or payload metadata: %s", encoded)
	}
}

func TestSessionDispositionQueuedCancellationIsOnlyProvenNotWritten(t *testing.T) {
	session, _ := newPipeSession(t, SessionConfig{})
	first := make(chan auditedPacketResult, 1)
	go func() {
		response, disposition, err := session.RequestWithDisposition(context.Background(), simpleRequest(51))
		first <- auditedPacketResult{response: response, disposition: disposition, err: err}
	}()
	waitForRequestDisposition(t, session.Dispositions, 51, func(record RequestDisposition) bool {
		return record.Write == RequestWriteStarted
	})

	ctx, cancel := context.WithCancel(context.Background())
	second := make(chan auditedPacketResult, 1)
	go func() {
		response, disposition, err := session.RequestWithDisposition(ctx, simpleRequest(52))
		second <- auditedPacketResult{response: response, disposition: disposition, err: err}
	}()
	queued := waitForRequestDisposition(t, session.Dispositions, 52, func(record RequestDisposition) bool {
		return record.Outcome == RequestOutcomePending && record.Write == RequestPreWrite
	})
	if queued.Generation != session.Generation() {
		t.Fatalf("queued request generation = %+v", queued)
	}
	cancel()
	gotSecond := <-second
	if !errors.Is(gotSecond.err, context.Canceled) {
		t.Fatalf("queued cancellation error = %v", gotSecond.err)
	}
	if gotSecond.disposition.Outcome != RequestOutcomeNotWritten || gotSecond.disposition.Write != RequestPreWrite ||
		gotSecond.disposition.Reason != RequestReasonCanceled || gotSecond.disposition.Response != RequestResponseNone {
		t.Fatalf("queued cancellation disposition = %+v", gotSecond.disposition)
	}

	session.Close(errors.New("test close"))
	gotFirst := <-first
	if gotFirst.disposition.Outcome != RequestOutcomeUnknown || gotFirst.disposition.Write != RequestWriteStarted {
		t.Fatalf("blocked first write was incorrectly NOT_WRITTEN: %+v", gotFirst.disposition)
	}
}

type dispositionConnAddress string

func (a dispositionConnAddress) Network() string { return string(a) }
func (a dispositionConnAddress) String() string  { return string(a) }

type controlledWriteConn struct {
	write   func([]byte) (int, error)
	closed  chan struct{}
	once    sync.Once
	writeMu sync.Mutex
	calls   int
}

func newControlledWriteConn(write func([]byte) (int, error)) *controlledWriteConn {
	return &controlledWriteConn{write: write, closed: make(chan struct{})}
}

func (c *controlledWriteConn) Read([]byte) (int, error) {
	<-c.closed
	return 0, io.EOF
}

func (c *controlledWriteConn) Write(packet []byte) (int, error) {
	c.writeMu.Lock()
	c.calls++
	c.writeMu.Unlock()
	return c.write(packet)
}

func (c *controlledWriteConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *controlledWriteConn) LocalAddr() net.Addr              { return dispositionConnAddress("local") }
func (c *controlledWriteConn) RemoteAddr() net.Addr             { return dispositionConnAddress("remote") }
func (c *controlledWriteConn) SetDeadline(time.Time) error      { return nil }
func (c *controlledWriteConn) SetReadDeadline(time.Time) error  { return nil }
func (c *controlledWriteConn) SetWriteDeadline(time.Time) error { return nil }

func TestSessionDispositionWriteErrorsNeverClaimNotWritten(t *testing.T) {
	writeErr := errors.New("controlled write failure")
	for _, test := range []struct {
		name string
		n    int
		err  error
	}{
		{name: "zero count error", n: 0, err: writeErr},
		{name: "partial write error", n: 1, err: writeErr},
		{name: "zero count short write", n: 0, err: nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			conn := newControlledWriteConn(func([]byte) (int, error) { return test.n, test.err })
			session, err := NewSession(conn, SessionConfig{Parameters: testParameters()})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close(nil)
			_, disposition, err := session.RequestWithDisposition(context.Background(), simpleRequest(61))
			if err == nil {
				t.Fatal("controlled write failure was lost")
			}
			if disposition.Outcome != RequestOutcomeUnknown || disposition.Write != RequestWriteStarted ||
				disposition.Response == RequestResponseDecoded {
				t.Fatalf("write error disposition = %+v", disposition)
			}
			if disposition.Outcome == RequestOutcomeNotWritten {
				t.Fatalf("socket call was guessed to be unwritten: %+v", disposition)
			}
		})
	}
}

func TestTransportDispositionResponseLossCancellationAndTimeout(t *testing.T) {
	t.Run("response loss", func(t *testing.T) {
		transport, dialer := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
		server := dialer.nextServer(t)
		result := make(chan auditedPacketResult, 1)
		go func() {
			response, disposition, err := transport.SendPacketWithDisposition(context.Background(), simpleRequest(71), time.Second)
			result <- auditedPacketResult{response: response, disposition: disposition, err: err}
		}()
		if _, err := binaryio.ReadFrame(server, DefaultMaxFrame); err != nil {
			t.Fatal(err)
		}
		_ = server.Close()
		got := <-result
		if got.err == nil || got.disposition.Outcome != RequestOutcomeUnknown ||
			got.disposition.Write != RequestWriteComplete || got.disposition.Reason != RequestReasonResponseLoss {
			t.Fatalf("response-loss disposition = %+v, err=%v", got.disposition, got.err)
		}
	})

	t.Run("transport close after complete write", func(t *testing.T) {
		transport, dialer := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
		server := dialer.nextServer(t)
		result := make(chan auditedPacketResult, 1)
		go func() {
			response, disposition, err := transport.SendPacketWithDisposition(context.Background(), simpleRequest(74), time.Second)
			result <- auditedPacketResult{response: response, disposition: disposition, err: err}
		}()
		if _, err := binaryio.ReadFrame(server, DefaultMaxFrame); err != nil {
			t.Fatal(err)
		}
		if err := transport.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		got := <-result
		if got.err == nil || got.disposition.Outcome != RequestOutcomeUnknown ||
			got.disposition.Write != RequestWriteComplete || got.disposition.Reason != RequestReasonTransportClose {
			t.Fatalf("transport-close disposition = %+v, err=%v", got.disposition, got.err)
		}
	})

	t.Run("cancel after complete write", func(t *testing.T) {
		transport, dialer := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
		server := dialer.nextServer(t)
		ctx, cancel := context.WithCancel(context.Background())
		result := make(chan auditedPacketResult, 1)
		go func() {
			response, disposition, err := transport.SendPacketWithDisposition(ctx, simpleRequest(72), time.Second)
			result <- auditedPacketResult{response: response, disposition: disposition, err: err}
		}()
		if _, err := binaryio.ReadFrame(server, DefaultMaxFrame); err != nil {
			t.Fatal(err)
		}
		cancel()
		got := <-result
		if !errors.Is(got.err, context.Canceled) || got.disposition.Outcome != RequestOutcomeUnknown ||
			got.disposition.Write != RequestWriteComplete || got.disposition.Reason != RequestReasonCanceled {
			t.Fatalf("post-write cancellation = %+v, err=%v", got.disposition, got.err)
		}
	})

	t.Run("timeout after complete write", func(t *testing.T) {
		transport, dialer := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
		server := dialer.nextServer(t)
		result := make(chan auditedPacketResult, 1)
		go func() {
			response, disposition, err := transport.SendPacketWithDisposition(context.Background(), simpleRequest(73), 20*time.Millisecond)
			result <- auditedPacketResult{response: response, disposition: disposition, err: err}
		}()
		if _, err := binaryio.ReadFrame(server, DefaultMaxFrame); err != nil {
			t.Fatal(err)
		}
		got := <-result
		if !errors.Is(got.err, context.DeadlineExceeded) || got.disposition.Outcome != RequestOutcomeUnknown ||
			got.disposition.Write != RequestWriteComplete || got.disposition.Reason != RequestReasonTimeout {
			t.Fatalf("post-write timeout = %+v, err=%v", got.disposition, got.err)
		}
	})
}

func TestTransportDispositionReconnectUsesNewGenerationWithoutReplay(t *testing.T) {
	transport, dialer := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
	first := dialer.nextServer(t)
	result := make(chan auditedPacketResult, 1)
	go func() {
		response, disposition, err := transport.SendPacketWithDisposition(context.Background(), simpleRequest(81), time.Second)
		result <- auditedPacketResult{response: response, disposition: disposition, err: err}
	}()
	if _, err := binaryio.ReadFrame(first, DefaultMaxFrame); err != nil {
		t.Fatal(err)
	}
	oldGeneration := transport.ConnectionGeneration()
	transport.Reconnect()
	abandoned := <-result
	if abandoned.disposition.Outcome != RequestOutcomeUnknown || abandoned.disposition.Reason != RequestReasonReconnect ||
		abandoned.disposition.Generation != oldGeneration {
		t.Fatalf("reconnect disposition = %+v", abandoned.disposition)
	}

	second := dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	newGeneration := transport.ConnectionGeneration()
	if newGeneration <= oldGeneration || newGeneration == 0 {
		t.Fatalf("generation was reused: old=%d new=%d", oldGeneration, newGeneration)
	}
	if err := second.SetReadDeadline(time.Now().Add(20 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var prefix [1]byte
	if _, err := second.Read(prefix[:]); err == nil {
		t.Fatal("old request was automatically replayed on replacement connection")
	} else if timeout, ok := err.(net.Error); !ok || !timeout.Timeout() {
		t.Fatalf("replacement connection read before new request = %v", err)
	}
	if err := second.SetReadDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}

	secondResult := make(chan auditedPacketResult, 1)
	go func() {
		response, disposition, err := transport.SendPacketWithDisposition(context.Background(), simpleRequest(82), time.Second)
		secondResult <- auditedPacketResult{response: response, disposition: disposition, err: err}
	}()
	frame, err := binaryio.ReadFrame(second, DefaultMaxFrame)
	if err != nil {
		t.Fatal(err)
	}
	if got := requestSequence(t, frame); got != 82 {
		t.Fatalf("replacement request sequence = %d", got)
	}
	response := makeResponse(t, 13, EncryptNone, nil, 82, 0, "test.cmd", "", []byte("new"), false)
	if err := writeResponseFrame(second, response); err != nil {
		t.Fatal(err)
	}
	completed := <-secondResult
	if completed.err != nil || completed.disposition.Generation != newGeneration ||
		completed.disposition.Outcome != RequestOutcomeResponseDecoded {
		t.Fatalf("replacement request = %+v, err=%v", completed.disposition, completed.err)
	}
}

func TestTransportDispositionDecodedResponseWinsCancelAndClose(t *testing.T) {
	transport, dialer := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
	server := dialer.nextServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan auditedPacketResult, 1)
	go func() {
		response, disposition, err := transport.SendPacketWithDisposition(ctx, simpleRequest(91), time.Second)
		result <- auditedPacketResult{response: response, disposition: disposition, err: err}
	}()
	if _, err := binaryio.ReadFrame(server, DefaultMaxFrame); err != nil {
		t.Fatal(err)
	}
	response := makeResponse(t, 13, EncryptNone, nil, 91, 0, "test.cmd", "", []byte("decoded"), false)
	if err := writeResponseFrame(server, response); err != nil {
		t.Fatal(err)
	}
	waitForRequestDisposition(t, transport.Dispositions, 91, func(record RequestDisposition) bool {
		return record.Outcome == RequestOutcomeResponseDecoded
	})
	cancel()
	if err := transport.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := <-result
	if got.err != nil || string(got.response.Response) != "decoded" {
		t.Fatalf("decoded response lost to cancel/Close: %#v, %v", got.response, got.err)
	}
	if got.disposition.Outcome != RequestOutcomeResponseDecoded || got.disposition.Response != RequestResponseDecoded {
		t.Fatalf("decoded disposition was overwritten: %+v", got.disposition)
	}
}

func TestTransportDispositionWaitForConnectionTimeoutIsGenerationZero(t *testing.T) {
	dialStarted := make(chan struct{})
	var dialOnce sync.Once
	transport := NewTransport(context.Background(), TransportConfig{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			dialOnce.Do(func() { close(dialStarted) })
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}, nil, LifecycleHooks{})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = transport.Close(ctx)
	}()
	_, disposition, err := transport.SendPacketWithDisposition(context.Background(), simpleRequest(95), 20*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("connection-wait error = %v", err)
	}
	<-dialStarted
	if disposition.Generation != 0 || disposition.Outcome != RequestOutcomeNotWritten ||
		disposition.Write != RequestPreWrite || disposition.Reason != RequestReasonTimeout {
		t.Fatalf("connection-wait disposition = %+v", disposition)
	}
}

func TestDispositionJournalBoundsOnlyCompletedHistory(t *testing.T) {
	journal := newRequestDispositionJournal()
	const count = completedDispositionHistory + 20
	for i := 0; i < count; i++ {
		journal.register(int32(i + 1))
	}
	if got := len(journal.snapshot()); got != count {
		t.Fatalf("active records were evicted: %d", got)
	}
	for id := uint64(1); id <= count; id++ {
		journal.finish(id, RequestReasonCanceled)
		if _, ok := journal.take(id); !ok {
			t.Fatalf("audited return value %d was evicted before take", id)
		}
	}
	records := journal.snapshot()
	if len(records) != completedDispositionHistory {
		t.Fatalf("completed history length = %d", len(records))
	}
	if records[0].RequestID != count-completedDispositionHistory+1 || records[len(records)-1].RequestID != count {
		t.Fatalf("unexpected completed history bounds: first=%d last=%d", records[0].RequestID, records[len(records)-1].RequestID)
	}

	concurrent := newRequestDispositionJournal()
	for i := 0; i < count; i++ {
		id := concurrent.register(int32(i + 1))
		concurrent.finish(id, RequestReasonResponseLoss)
	}
	if _, ok := concurrent.take(1); !ok {
		t.Fatal("completed request was evicted before its concurrent audited return")
	}
}

func TestPendingCancelObservesDecodedBeforeResultPublication(t *testing.T) {
	journal := newRequestDispositionJournal()
	pending := newPendingRequests(journal)
	auditID := journal.register(77)
	call, err := pending.register(77, auditID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := pending.startWrite(call); err != nil {
		t.Fatal(err)
	}
	expected := SsoResponse{Sequence: 77, Response: []byte("decoded-before-publication")}
	// Model complete's linearized state before its channel send. No scheduler
	// timing or nonblocking channel receive is involved in this regression.
	pending.mu.Lock()
	delete(pending.calls, 77)
	call.settled = true
	call.outcome = responseResult{response: expected}
	journal.responseReceived(auditID)
	journal.responseDecoded(auditID)
	pending.mu.Unlock()
	if len(call.result) != 0 {
		t.Fatal("test premise requires an unpublished result")
	}
	response, err := pending.cancel(call, errors.New("later write failure"), RequestReasonWrite)
	if err != nil || string(response.Response) != string(expected.Response) {
		t.Fatalf("settled response = %#v, error = %v", response, err)
	}
	disposition, ok := journal.take(auditID)
	if !ok || disposition.Outcome != RequestOutcomeResponseDecoded || disposition.Response != RequestResponseDecoded {
		t.Fatalf("decoded disposition = %+v, present=%t", disposition, ok)
	}
}
