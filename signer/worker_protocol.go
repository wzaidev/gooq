package signer

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Worker IPC is deliberately tiny and fixed-width. The parent process owns
// authentication and HTTP; the worker receives neither client tokens nor
// packet metadata beyond the exact signing request.
const (
	workerProtocolVersion = uint16(1)
	workerHeaderSize      = 48
	workerReadyPayloadMax = 1024
	workerCommandMax      = 256
)

var workerMagic = [8]byte{'A', 'C', 'D', 'S', 'W', '0', '0', '1'}

const (
	workerKindReady    byte = 1
	workerKindRequest  byte = 2
	workerKindResponse byte = 3
	workerKindFatal    byte = 4
)

const (
	workerStatusOK       byte = 0
	workerStatusSignFail byte = 1
	workerStatusError    byte = 2
)

var (
	ErrWorkerClosed      = errors.New("signer: isolated worker is closed")
	ErrWorkerUnavailable = errors.New("signer: isolated worker unavailable")
	ErrWorkerAmbiguous   = errors.New("signer: request may have reached isolated worker; outcome unknown")
	ErrWorkerProtocol    = errors.New("signer: invalid isolated worker protocol")
	ErrWorkerBusy        = errors.New("signer: isolated worker admission queue is full")
)

// WorkerAmbiguousError marks any failure at or after the point where bytes of a
// request may have left the parent. It must never be used to trigger a replay.
type WorkerAmbiguousError struct {
	Generation uint64
	RequestID  uint64
	Cause      error
}

func (e *WorkerAmbiguousError) Error() string {
	cause := ErrWorkerAmbiguous.Error()
	if e.Cause != nil {
		cause = e.Cause.Error()
	}
	return fmt.Sprintf("%v (generation=%d request_id=%d)", cause, e.Generation, e.RequestID)
}
func (e *WorkerAmbiguousError) Unwrap() []error {
	if e.Cause == nil {
		return []error{ErrWorkerAmbiguous, ErrSignatureUnavailable}
	}
	return []error{ErrWorkerAmbiguous, ErrSignatureUnavailable, e.Cause}
}

type workerFrame struct {
	kind       byte
	status     byte
	requestID  uint64
	generation uint64
	sequence   int32
	command    string
	body       []byte
	sign       []byte
	token      []byte
	extra      []byte
	payload    []byte // READY/FATAL symbolic payload only
}

func newWorkerFrame(kind byte, requestID, generation uint64, sequence int32) workerFrame {
	return workerFrame{kind: kind, requestID: requestID, generation: generation, sequence: sequence}
}

func encodeWorkerFrame(frame workerFrame) ([]byte, error) {
	var commandLen, signLen, tokenLen, extraLen uint16
	var bodyLen uint32
	var payloadLen int
	switch frame.kind {
	case workerKindReady:
		if len(frame.payload) == 0 || len(frame.payload) > workerReadyPayloadMax {
			return nil, ErrWorkerProtocol
		}
		bodyLen = uint32(len(frame.payload))
		payloadLen = len(frame.payload)
	case workerKindFatal:
		if frame.payload != nil {
			if len(frame.payload) > 256 || !validWorkerSymbolicText(frame.payload) {
				return nil, ErrWorkerProtocol
			}
			bodyLen = uint32(len(frame.payload))
			payloadLen = len(frame.payload)
		}
	case workerKindRequest:
		if frame.status != 0 || frame.requestID == 0 || frame.generation == 0 ||
			len(frame.command) == 0 || len(frame.command) > workerCommandMax || !validCommand(frame.command) ||
			len(frame.body) > MaxSourceBytes ||
			len(frame.sign) != 0 || len(frame.token) != 0 || len(frame.extra) != 0 || frame.payload != nil {
			return nil, ErrWorkerProtocol
		}
		commandLen = uint16(len(frame.command))
		bodyLen = uint32(len(frame.body))
		payloadLen = len(frame.command) + len(frame.body)
	case workerKindResponse:
		if frame.requestID == 0 || frame.generation == 0 || len(frame.command) != 0 || len(frame.body) != 0 || frame.payload != nil {
			return nil, ErrWorkerProtocol
		}
		switch frame.status {
		case workerStatusOK:
			if len(frame.sign) == 0 || len(frame.sign) > 255 || len(frame.token) > 255 || len(frame.extra) > 255 {
				return nil, ErrWorkerProtocol
			}
		case workerStatusSignFail:
			if len(frame.sign) != 0 || len(frame.token) != 0 || len(frame.extra) != 0 {
				return nil, ErrWorkerProtocol
			}
		default:
			return nil, ErrWorkerProtocol
		}
		signLen = uint16(len(frame.sign))
		tokenLen = uint16(len(frame.token))
		extraLen = uint16(len(frame.extra))
		payloadLen = len(frame.sign) + len(frame.token) + len(frame.extra)
	default:
		return nil, ErrWorkerProtocol
	}
	if payloadLen > MaxSourceBytes+workerCommandMax+1024 {
		return nil, ErrWorkerProtocol
	}
	encoded := make([]byte, workerHeaderSize+payloadLen)
	header := encoded[:workerHeaderSize]
	payload := encoded[workerHeaderSize:]
	copy(header[0:8], workerMagic[:])
	binary.BigEndian.PutUint16(header[8:10], workerProtocolVersion)
	header[10] = frame.kind
	header[11] = frame.status
	binary.BigEndian.PutUint64(header[12:20], frame.requestID)
	binary.BigEndian.PutUint64(header[20:28], frame.generation)
	binary.BigEndian.PutUint32(header[28:32], uint32(frame.sequence))
	binary.BigEndian.PutUint16(header[32:34], commandLen)
	binary.BigEndian.PutUint32(header[36:40], bodyLen)
	binary.BigEndian.PutUint16(header[40:42], signLen)
	binary.BigEndian.PutUint16(header[42:44], tokenLen)
	binary.BigEndian.PutUint16(header[44:46], extraLen)
	switch frame.kind {
	case workerKindRequest:
		copy(payload, frame.command)
		copy(payload[len(frame.command):], frame.body)
	case workerKindResponse:
		offset := copy(payload, frame.sign)
		offset += copy(payload[offset:], frame.token)
		copy(payload[offset:], frame.extra)
	default:
		copy(payload, frame.payload)
	}
	return encoded, nil
}

func decodeWorkerFrame(reader io.Reader) (workerFrame, error) {
	header := make([]byte, workerHeaderSize)
	if _, err := io.ReadFull(reader, header); err != nil {
		return workerFrame{}, err
	}
	if !bytes.Equal(header[0:8], workerMagic[:]) || binary.BigEndian.Uint16(header[8:10]) != workerProtocolVersion {
		return workerFrame{}, ErrWorkerProtocol
	}
	if header[34] != 0 || header[35] != 0 || header[46] != 0 || header[47] != 0 {
		return workerFrame{}, ErrWorkerProtocol
	}
	frame := workerFrame{
		kind: header[10], status: header[11],
		requestID:  binary.BigEndian.Uint64(header[12:20]),
		generation: binary.BigEndian.Uint64(header[20:28]),
		sequence:   int32(binary.BigEndian.Uint32(header[28:32])),
	}
	commandLen := int(binary.BigEndian.Uint16(header[32:34]))
	bodyLen := uint64(binary.BigEndian.Uint32(header[36:40]))
	signLen := int(binary.BigEndian.Uint16(header[40:42]))
	tokenLen := int(binary.BigEndian.Uint16(header[42:44]))
	extraLen := int(binary.BigEndian.Uint16(header[44:46]))
	var payloadLen uint64
	switch frame.kind {
	case workerKindReady, workerKindFatal:
		if frame.status != 0 || commandLen != 0 || signLen != 0 || tokenLen != 0 || extraLen != 0 {
			return workerFrame{}, ErrWorkerProtocol
		}
		if frame.kind == workerKindReady && (bodyLen == 0 || bodyLen > workerReadyPayloadMax) {
			return workerFrame{}, ErrWorkerProtocol
		}
		if frame.kind == workerKindFatal && bodyLen > 256 {
			return workerFrame{}, ErrWorkerProtocol
		}
		payloadLen = bodyLen
	case workerKindRequest:
		if frame.status != 0 || frame.requestID == 0 || frame.generation == 0 ||
			commandLen == 0 || commandLen > workerCommandMax || bodyLen > MaxSourceBytes ||
			signLen != 0 || tokenLen != 0 || extraLen != 0 {
			return workerFrame{}, ErrWorkerProtocol
		}
		payloadLen = uint64(commandLen) + bodyLen
	case workerKindResponse:
		if frame.requestID == 0 || frame.generation == 0 || commandLen != 0 || bodyLen != 0 {
			return workerFrame{}, ErrWorkerProtocol
		}
		if signLen > 255 || tokenLen > 255 || extraLen > 255 {
			return workerFrame{}, ErrWorkerProtocol
		}
		switch frame.status {
		case workerStatusOK:
			if signLen == 0 {
				return workerFrame{}, ErrWorkerProtocol
			}
		case workerStatusSignFail:
			if signLen != 0 || tokenLen != 0 || extraLen != 0 {
				return workerFrame{}, ErrWorkerProtocol
			}
		default:
			return workerFrame{}, ErrWorkerProtocol
		}
		payloadLen = uint64(signLen) + uint64(tokenLen) + uint64(extraLen)
	default:
		return workerFrame{}, ErrWorkerProtocol
	}
	if payloadLen > MaxSourceBytes+workerCommandMax+1024 {
		return workerFrame{}, ErrWorkerProtocol
	}
	payload := make([]byte, int(payloadLen))
	if _, err := io.ReadFull(reader, payload); err != nil {
		return workerFrame{}, err
	}
	switch frame.kind {
	case workerKindReady, workerKindFatal:
		frame.payload = payload
	case workerKindRequest:
		commandBytes := payload[:commandLen]
		if !validCommand(string(commandBytes)) {
			return workerFrame{}, ErrWorkerProtocol
		}
		frame.command = string(commandBytes)
		frame.body = payload[commandLen:]
	case workerKindResponse:
		offset := 0
		frame.sign = payload[offset : offset+signLen]
		offset += signLen
		frame.token = payload[offset : offset+tokenLen]
		offset += tokenLen
		frame.extra = payload[offset : offset+extraLen]
	}
	return frame, nil
}

func validWorkerSymbolicText(value []byte) bool {
	if len(value) == 0 {
		return false
	}
	for _, character := range value {
		if character < 0x21 || character > 0x7e {
			return false
		}
	}
	return true
}

func encodeWorkerReady(version, moduleSHA256 string) ([]byte, error) {
	if version == "" || strings.TrimSpace(version) != version || len(version) > 64 ||
		len(moduleSHA256) != 64 || !validToken(moduleSHA256) {
		return nil, ErrWorkerProtocol
	}
	frame := newWorkerFrame(workerKindReady, 0, 0, 0)
	frame.payload = []byte(version + "\n" + moduleSHA256)
	return encodeWorkerFrame(frame)
}

func decodeWorkerReady(frame workerFrame, expectedVersion, expectedSHA string) error {
	if frame.kind != workerKindReady || frame.status != 0 || frame.requestID != 0 || frame.generation != 0 || frame.sequence != 0 {
		return ErrWorkerProtocol
	}
	text := string(frame.payload)
	want := expectedVersion + "\n" + expectedSHA
	if text != want {
		return fmt.Errorf("%w: worker identity does not match the verified module", ErrWorkerUnavailable)
	}
	return nil
}

// ServeWorker runs the trusted side of the binary protocol. It never performs
// HTTP, token validation or network I/O. A backend failure is reported once and
// ends the worker so a possibly-advanced native state is never reused.
func ServeWorker(backend Backend, input io.Reader, output io.Writer) error {
	if backend == nil || input == nil || output == nil {
		return errors.New("signer: incomplete worker server")
	}
	ready, err := encodeWorkerReady(backend.Version(), backend.ModuleSHA256())
	if err != nil {
		return err
	}
	if err := writeWorkerBytes(output, ready); err != nil {
		return err
	}
	for {
		frame, err := decodeWorkerFrame(input)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		if frame.kind != workerKindRequest {
			return ErrWorkerProtocol
		}
		request := newWorkerFrame(workerKindResponse, frame.requestID, frame.generation, frame.sequence)
		response, signErr := backend.Sign(frame.command, frame.sequence, frame.body)
		if signErr != nil || len(response.Sign) == 0 {
			request.status = workerStatusSignFail
			encoded, encodeErr := encodeWorkerFrame(request)
			if encodeErr != nil {
				return encodeErr
			}
			if writeErr := writeWorkerBytes(output, encoded); writeErr != nil {
				return writeErr
			}
			// Never reuse a backend state after failure. Stay alive until the
			// supervising parent retires/kills this worker or closes its input.
			_, _ = io.Copy(io.Discard, input)
			return nil
		}
		request.status = workerStatusOK
		request.sign = response.Sign
		request.token = response.Token
		request.extra = response.Extra
		encoded, encodeErr := encodeWorkerFrame(request)
		if encodeErr != nil {
			return encodeErr
		}
		if writeErr := writeWorkerBytes(output, encoded); writeErr != nil {
			return writeErr
		}
	}
}

func writeWorkerBytes(writer io.Writer, data []byte) error {
	for len(data) != 0 {
		written, err := writer.Write(data)
		if err != nil {
			return err
		}
		if written <= 0 {
			return io.ErrShortWrite
		}
		data = data[written:]
	}
	return nil
}
