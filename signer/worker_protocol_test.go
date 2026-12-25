package signer

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
)

type workerProtocolBackend struct {
	sign  Signature
	err   error
	calls int
}

func (b *workerProtocolBackend) Sign(command string, _ int32, body []byte) (Signature, error) {
	b.calls++
	if b.err != nil {
		return Signature{}, b.err
	}
	return b.sign, nil
}
func (*workerProtocolBackend) Version() string      { return Version54395 }
func (*workerProtocolBackend) ModuleSHA256() string { return strings.Repeat("a", 64) }

func TestWorkerProtocolServeRoundTripAndFailure(t *testing.T) {
	backend := &workerProtocolBackend{sign: Signature{Sign: bytes.Repeat([]byte{1}, 48), Extra: []byte{2}}}
	var input bytes.Buffer
	for id, sequence := range []int32{-7, 42} {
		frame := newWorkerFrame(workerKindRequest, uint64(id+1), 3, sequence)
		frame.command = "wtlogin.trans_emp"
		frame.body = []byte{0, 1, 2, 0xff}
		encoded, err := encodeWorkerFrame(frame)
		if err != nil {
			t.Fatal(err)
		}
		input.Write(encoded)
	}
	var output bytes.Buffer
	if err := ServeWorker(backend, &input, &output); err != nil {
		t.Fatal(err)
	}
	decodedReady, err := decodeWorkerFrame(&output)
	if err != nil {
		t.Fatal(err)
	}
	if err := decodeWorkerReady(decodedReady, backend.Version(), backend.ModuleSHA256()); err != nil {
		t.Fatal(err)
	}
	for id := uint64(1); id <= 2; id++ {
		response, err := decodeWorkerFrame(&output)
		if err != nil {
			t.Fatal(err)
		}
		if response.kind != workerKindResponse || response.status != workerStatusOK ||
			response.requestID != id || response.generation != 3 || len(response.sign) != 48 || len(response.token) != 0 || len(response.extra) != 1 {
			t.Fatalf("response %d = %+v", id, response)
		}
	}
	if output.Len() != 0 || backend.calls != 2 {
		t.Fatalf("trailing=%d calls=%d", output.Len(), backend.calls)
	}

	// A backend failure sends exactly one explicit failure and stops the worker;
	// the parent will retire that generation rather than reuse ambiguous state.
	failing := &workerProtocolBackend{err: errors.New("synthetic failure with raw detail")}
	request := newWorkerFrame(workerKindRequest, 9, 4, 1)
	request.command = "wtlogin.trans_emp"
	encoded, _ := encodeWorkerFrame(request)
	input.Reset()
	input.Write(encoded)
	output.Reset()
	if err := ServeWorker(failing, &input, &output); err != nil {
		t.Fatal(err)
	}
	readyFrame, _ := decodeWorkerFrame(&output)
	if readyFrame.kind != workerKindReady {
		t.Fatalf("ready = %+v", readyFrame)
	}
	failureFrame, err := decodeWorkerFrame(&output)
	if err != nil {
		t.Fatal(err)
	}
	if failureFrame.status != workerStatusSignFail || failureFrame.requestID != 9 || len(failureFrame.sign) != 0 {
		t.Fatalf("failure frame = %+v", failureFrame)
	}
	if output.Len() != 0 {
		t.Fatal("failure response contained raw trailing data")
	}
}

func TestWorkerProtocolRejectsMalformedFrames(t *testing.T) {
	valid, err := encodeWorkerFrame(newWorkerFrame(workerKindRequest, 1, 1, 0))
	if err == nil || valid != nil {
		t.Fatal("request without command was encoded")
	}
	request := newWorkerFrame(workerKindRequest, 1, 1, 0)
	request.command = "wtlogin.trans_emp"
	request.body = []byte{1, 2}
	valid, err = encodeWorkerFrame(request)
	if err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func([]byte){
		"magic":       func(data []byte) { data[0] ^= 0xff },
		"version":     func(data []byte) { binary.BigEndian.PutUint16(data[8:10], 99) },
		"reserved":    func(data []byte) { data[35] = 1 },
		"zero id":     func(data []byte) { binary.BigEndian.PutUint64(data[12:20], 0) },
		"zero gen":    func(data []byte) { binary.BigEndian.PutUint64(data[20:28], 0) },
		"oversize":    func(data []byte) { binary.BigEndian.PutUint32(data[36:40], MaxSourceBytes+1) },
		"bad kind":    func(data []byte) { data[10] = 99 },
		"NUL command": func(data []byte) { data[workerHeaderSize] = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			mutated := append([]byte(nil), valid...)
			mutate(mutated)
			if _, err := decodeWorkerFrame(bytes.NewReader(mutated)); !errors.Is(err, ErrWorkerProtocol) {
				t.Fatalf("error = %v, want protocol rejection", err)
			}
		})
	}
	if _, err := decodeWorkerFrame(bytes.NewReader(valid[:len(valid)-1])); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated payload error = %v", err)
	}
	if _, err := decodeWorkerFrame(bytes.NewReader(nil)); !errors.Is(err, io.EOF) {
		t.Fatalf("empty input error = %v", err)
	}

	response := newWorkerFrame(workerKindResponse, 1, 1, 0)
	response.status = workerStatusOK
	response.sign = bytes.Repeat([]byte{1}, 48)
	responseBytes, err := encodeWorkerFrame(response)
	if err != nil {
		t.Fatal(err)
	}
	trailing := append(responseBytes, 0)
	trailingReader := bytes.NewReader(trailing)
	if _, err := decodeWorkerFrame(trailingReader); err != nil {
		t.Fatalf("valid response with trailing byte failed first decode: %v", err)
	}
	if _, err := decodeWorkerFrame(trailingReader); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("trailing byte was not rejected as truncated next frame: %v", err)
	}
	ready, err := encodeWorkerReady(Version54395, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	readyFrame, err := decodeWorkerFrame(bytes.NewReader(ready))
	if err != nil {
		t.Fatal(err)
	}
	if err := decodeWorkerReady(readyFrame, Version54395, strings.Repeat("b", 64)); !errors.Is(err, ErrWorkerUnavailable) {
		t.Fatalf("identity mismatch error = %v", err)
	}
}
