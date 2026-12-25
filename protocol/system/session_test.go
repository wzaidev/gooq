package system

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
)

func newPipeSession(t *testing.T, config SessionConfig) (*Session, net.Conn) {
	t.Helper()
	client, server := net.Pipe()
	if config.Parameters.Uin == 0 {
		config.Parameters = testParameters()
	}
	session, err := NewSession(client, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		session.Close(nil)
		_ = server.Close()
	})
	return session, server
}

func writeResponseFrame(conn net.Conn, body []byte) error {
	var frame binaryio.Writer
	if err := frame.WriteBytes(body, binaryio.U32Include); err != nil {
		return err
	}
	_, err := conn.Write(frame.Bytes())
	return err
}

func simpleRequest(sequence int32) PacketRequest {
	return PacketRequest{
		Command: "test.cmd", Sequence: sequence, Payload: []byte(strconv.Itoa(int(sequence))),
		SsoReservedMsgType: 32, RequestType: RequestSimple, EncryptType: EncryptNone,
	}
}

func requestSequence(t *testing.T, frame []byte) int32 {
	t.Helper()
	r := binaryio.NewReader(frame)
	if protocol := r.U32(); protocol != 13 {
		t.Fatalf("request protocol = %d", protocol)
	}
	_ = r.Byte()
	return int32(r.U32())
}

func TestSessionMatchesOutOfOrderResponses(t *testing.T) {
	session, server := newPipeSession(t, SessionConfig{})
	const count = 8
	serverErr := make(chan error, 1)
	go func() {
		sequences := make([]int32, 0, count)
		for i := 0; i < count; i++ {
			frame, err := binaryio.ReadFrame(server, DefaultMaxFrame)
			if err != nil {
				serverErr <- err
				return
			}
			sequences = append(sequences, requestSequence(t, frame))
		}
		for i := len(sequences) - 1; i >= 0; i-- {
			sequence := sequences[i]
			response := makeResponse(t, 13, EncryptNone, nil, sequence, 0, "test.cmd", "", []byte(strconv.Itoa(int(sequence))), false)
			if err := writeResponseFrame(server, response); err != nil {
				serverErr <- err
				return
			}
		}
		serverErr <- nil
	}()

	var wg sync.WaitGroup
	errs := make(chan error, count)
	for i := 1; i <= count; i++ {
		sequence := int32(i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			response, err := session.Request(ctx, simpleRequest(sequence))
			if err != nil {
				errs <- err
				return
			}
			if response.Sequence != sequence || string(response.Response) != strconv.Itoa(int(sequence)) {
				errs <- fmt.Errorf("sequence %d received %#v", sequence, response)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
}

func TestSessionRejectsDuplicateSequence(t *testing.T) {
	session, server := newPipeSession(t, SessionConfig{})
	first := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, err := session.Request(ctx, simpleRequest(42))
		first <- err
	}()
	frame, err := binaryio.ReadFrame(server, DefaultMaxFrame)
	if err != nil {
		t.Fatal(err)
	}
	if got := requestSequence(t, frame); got != 42 {
		t.Fatalf("sequence = %d", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := session.Request(ctx, simpleRequest(42)); !errors.Is(err, ErrDuplicateRequestSequence) {
		t.Fatalf("duplicate sequence error = %v", err)
	}
	response := makeResponse(t, 13, EncryptNone, nil, 42, 0, "test.cmd", "", []byte("ok"), false)
	if err := writeResponseFrame(server, response); err != nil {
		t.Fatal(err)
	}
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

func TestSessionWaitTimeoutAndLateResponse(t *testing.T) {
	session, server := newPipeSession(t, SessionConfig{})
	read := make(chan error, 1)
	go func() {
		_, err := binaryio.ReadFrame(server, DefaultMaxFrame)
		read <- err
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := session.Request(ctx, simpleRequest(51)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error = %v", err)
	}
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	late := makeResponse(t, 13, EncryptNone, nil, 51, 0, "late", "", nil, false)
	if err := writeResponseFrame(server, late); err != nil {
		t.Fatal(err)
	}
	select {
	case push := <-session.Pushes():
		if push.Sequence != 51 || push.Command != "late" {
			t.Fatalf("late response = %#v", push)
		}
	case <-time.After(time.Second):
		t.Fatal("late response was not surfaced as an unmatched push")
	}
}

func TestSessionWaitCancellation(t *testing.T) {
	session, server := newPipeSession(t, SessionConfig{})
	go func() {
		_, _ = binaryio.ReadFrame(server, DefaultMaxFrame)
	}()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := session.Request(ctx, simpleRequest(52))
		done <- err
	}()
	time.Sleep(10 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("request did not cancel")
	}
}

func TestSessionCancelledWriteDisconnects(t *testing.T) {
	session, _ := newPipeSession(t, SessionConfig{})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := session.Request(ctx, simpleRequest(53)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("write timeout error = %v", err)
	}
	select {
	case <-session.Done():
		if session.Err() == nil {
			t.Fatal("closed session has no cause")
		}
	case <-time.After(time.Second):
		t.Fatal("partial/blocked write did not close session")
	}
}

func TestSessionDisconnectFailsPendingAndFutureRequests(t *testing.T) {
	session, server := newPipeSession(t, SessionConfig{})
	const count = 3
	var wg sync.WaitGroup
	errs := make(chan error, count)
	for i := 1; i <= count; i++ {
		wg.Add(1)
		go func(sequence int32) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, err := session.Request(ctx, simpleRequest(sequence))
			errs <- err
		}(int32(i))
	}
	for i := 0; i < count; i++ {
		if _, err := binaryio.ReadFrame(server, DefaultMaxFrame); err != nil {
			t.Fatal(err)
		}
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if !errors.Is(err, ErrSessionClosed) {
			t.Errorf("pending error = %v", err)
		}
	}
	if _, err := session.Request(context.Background(), simpleRequest(99)); !errors.Is(err, ErrSessionClosed) {
		t.Fatalf("future request error = %v", err)
	}
}

func TestSessionPushDeduplicationAndDropOldest(t *testing.T) {
	session, server := newPipeSession(t, SessionConfig{PushCapacity: 2})
	for _, sequence := range []int32{1, 1, 2, 3} {
		response := makeResponse(t, 13, EncryptNone, nil, sequence, 0, "push", "", nil, false)
		if err := writeResponseFrame(server, response); err != nil {
			t.Fatal(err)
		}
	}
	// Wait until the receive loop has processed the final sequence; otherwise a
	// fast reader can consume sequence 1 before the queue has a chance to fill.
	deadline := time.Now().Add(time.Second)
	for {
		session.recent.mu.Lock()
		_, processed := session.recent.seen[3]
		session.recent.mu.Unlock()
		if processed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("receive loop did not process final push")
		}
		time.Sleep(time.Millisecond)
	}
	for _, want := range []int32{2, 3} {
		select {
		case push := <-session.Pushes():
			if push.Sequence != want {
				t.Fatalf("push sequence = %d, want %d", push.Sequence, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("missing push %d", want)
		}
	}
}

func TestRecentPushSequenceEviction(t *testing.T) {
	cache := newRecentPushSequences(2)
	if cache.isDuplicate(1) || cache.isDuplicate(2) {
		t.Fatal("new sequence marked duplicate")
	}
	if !cache.isDuplicate(1) {
		t.Fatal("existing sequence was not deduplicated")
	}
	if cache.isDuplicate(3) {
		t.Fatal("new sequence marked duplicate")
	}
	if cache.isDuplicate(1) {
		t.Fatal("evicted sequence is still cached")
	}
}

func TestSessionFrameLimit(t *testing.T) {
	session, server := newPipeSession(t, SessionConfig{MaxFrame: 64})
	response := makeResponse(t, 13, EncryptNone, nil, 1, 0, "large", "", make([]byte, 128), false)
	if err := writeResponseFrame(server, response); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	select {
	case <-session.Done():
	case <-time.After(time.Second):
		t.Fatal("oversized frame did not close session")
	}
}
