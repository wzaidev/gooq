package sign

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/tea"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/signer"
)

const (
	pureProtocolToken              = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	pureProtocolQUA                = "V1_LNX_NQ_3.2.35_54395_GW_B"
	pureProtocolGUID               = "00112233445566778899aabbccddeeff"
	pureProtocolEntropyHex         = "0b30557a9fc4e90e33587da2c7ec1136"
	pureProtocolObservedCHex       = "0004122f"
	pureProtocolNativeCommand      = "wtlogin.trans_emp"
	pureProtocolNativeBodyHex      = "01020304"
	pureProtocolNativeSignatureHex = "c733b00975b8bb560953a7d2becafa6800ec3b129407ed75998fb833a269310697fc33994e8b02c0ff19cc63697486cf"
	pureProtocolNativeSecureHex    = "0a30" + pureProtocolNativeSignatureHex + "12001a00"
)

type pureProtocolProvider struct {
	name string
	SignProvider
}

var pureProtocolProviderNames = []string{"authenticated-legacy", "lagrange-v2"}

func selectPureProtocolProvider(t testing.TB, providers []pureProtocolProvider, name string) SignProvider {
	t.Helper()
	for _, provider := range providers {
		if provider.name == name {
			return provider.SignProvider
		}
	}
	t.Fatalf("unknown test provider %q", name)
	return nil
}

func newPureProtocolProviders(t *testing.T, server *httptest.Server) []pureProtocolProvider {
	t.Helper()
	legacy, err := NewBareLoaderAuthenticatedLegacySignProvider(
		server.URL+"/", pureProtocolToken, signer.Version54395, pureProtocolQUA, server.Client(),
	)
	if err != nil {
		t.Fatal(err)
	}
	lagrange, err := NewBareLoaderLagrangeUrlSignProvider(
		server.URL, pureProtocolToken, 10001, pureProtocolGUID, pureProtocolQUA, server.Client(),
	)
	if err != nil {
		t.Fatal(err)
	}
	return []pureProtocolProvider{
		{name: "authenticated-legacy", SignProvider: legacy},
		{name: "lagrange-v2", SignProvider: lagrange},
	}
}

type pureProtocolHTTPRequest struct {
	Number int
	Path   string
	Body   []byte
}

type pureProtocolHTTPLog struct {
	next        http.Handler
	failFirst   int
	blockFirst  bool
	calls       atomic.Int32
	started     chan struct{}
	release     chan struct{}
	releaseOnce sync.Once
	startOnce   sync.Once

	mu       sync.Mutex
	requests []pureProtocolHTTPRequest
}

func (l *pureProtocolHTTPLog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read fixture request", http.StatusBadRequest)
		return
	}
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(body))
	number := int(l.calls.Add(1))
	l.mu.Lock()
	l.requests = append(l.requests, pureProtocolHTTPRequest{
		Number: number, Path: r.URL.RequestURI(), Body: bytes.Clone(body),
	})
	l.mu.Unlock()

	if number <= l.failFirst {
		http.Error(w, "intentional retry fixture failure", http.StatusServiceUnavailable)
		return
	}
	if l.blockFirst && number == 1 {
		l.startOnce.Do(func() { close(l.started) })
		select {
		case <-r.Context().Done():
			return
		case <-l.release:
		}
	}
	l.next.ServeHTTP(w, r)
}

func (l *pureProtocolHTTPLog) Requests() []pureProtocolHTTPRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	result := make([]pureProtocolHTTPRequest, len(l.requests))
	for i, request := range l.requests {
		result[i] = request
		result[i].Body = bytes.Clone(request.Body)
	}
	return result
}

func (l *pureProtocolHTTPLog) releaseBlock() {
	if l.release != nil {
		l.releaseOnce.Do(func() { close(l.release) })
	}
}

func newPureProtocolLoopback(t *testing.T, failFirst int, blockFirst bool) (*httptest.Server, *pureProtocolHTTPLog) {
	t.Helper()
	counter := pureProtocolHex(t, pureProtocolObservedCHex)
	micros := binary.BigEndian.Uint32(counter)
	backend, err := signer.OpenPureWithClock(
		signer.Version54395,
		bytes.NewReader(pureProtocolHex(t, pureProtocolEntropyHex)),
		func() (time.Time, error) {
			// This is an observed-C replay fixture, not a native-time predictor.
			return time.Unix(1700000000, int64(micros)*1000), nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := signer.NewHandler(backend, pureProtocolToken)
	if err != nil {
		t.Fatal(err)
	}
	log := &pureProtocolHTTPLog{
		next: handler, failFirst: failFirst, blockFirst: blockFirst,
		started: make(chan struct{}), release: make(chan struct{}),
	}
	server := httptest.NewServer(log)
	t.Cleanup(func() {
		log.releaseBlock()
		server.CloseClientConnections()
		server.Close()
	})
	return server, log
}

func pureProtocolHex(t testing.TB, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

type pureProtocolSignedHTTP struct {
	Command  string
	Sequence int32
	Payload  []byte
	UIN      int64
	GUID     string
	QUA      string
}

func decodePureProtocolSignedHTTP(t testing.TB, request pureProtocolHTTPRequest) pureProtocolSignedHTTP {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(request.Body, &fields); err != nil {
		t.Fatalf("decode signed HTTP request: %v", err)
	}
	result := pureProtocolSignedHTTP{}
	commandKey, bodyKey := "command", "body"
	if request.Path == "/" {
		commandKey, bodyKey = "cmd", "src"
	} else if request.Path != "/api/sign/sec-sign" {
		t.Fatalf("unexpected sign endpoint %q", request.Path)
	}
	if err := json.Unmarshal(fields[commandKey], &result.Command); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(fields["seq"], &result.Sequence); err != nil {
		t.Fatal(err)
	}
	var encodedPayload string
	if err := json.Unmarshal(fields[bodyKey], &encodedPayload); err != nil {
		t.Fatal(err)
	}
	result.Payload = pureProtocolHex(t, encodedPayload)
	if commandKey == "command" {
		if err := json.Unmarshal(fields["uin"], &result.UIN); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(fields["guid"], &result.GUID); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(fields["qua"], &result.QUA); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func pureProtocolParameters(t testing.TB) system.PacketParameters {
	t.Helper()
	ntCoreVersion := int32(54395)
	return system.PacketParameters{
		Uin: 10001, Uid: "u_pure_protocol", SubAppId: 537313942,
		CurrentVersion: signer.Version54395,
		D2:             []byte{0xd2, 0x00, 0xff},
		D2Key:          []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
		A2:             []byte{0xa2, 0x01, 0xfe},
		Guid:           pureProtocolHex(t, pureProtocolGUID),
		NtCoreVersion:  &ntCoreVersion,
		Trace:          "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01",
	}
}

type pureProtocolSender struct {
	parameters system.PacketParameters
	respond    func(system.PacketRequest) (system.SsoResponse, error)
	requests   []system.PacketRequest
	frames     [][]byte
}

func (s *pureProtocolSender) SendPacket(ctx context.Context, request system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
	if err := ctx.Err(); err != nil {
		return system.SsoResponse{}, err
	}
	request.Payload = bytes.Clone(request.Payload)
	// Encode the provider's original secureInfo map so the capture itself cannot
	// change nil versus present-empty protobuf presence before observation.
	frame, err := system.Encode(s.parameters, request)
	if err != nil {
		return system.SsoResponse{}, err
	}
	s.requests = append(s.requests, request)
	s.frames = append(s.frames, frame)
	if s.respond != nil {
		return s.respond(request)
	}
	return system.SsoResponse{Command: request.Command, Sequence: request.Sequence}, nil
}

type pureProtocolDecodedRequest struct {
	Protocol       uint32
	EncryptType    system.EncryptType
	Sequence       int32
	SubAppID       int32
	UIN            string
	D2             []byte
	GUID           string
	Command        string
	CurrentVersion string
	Payload        []byte
	Reserved       []byte
	Plain          []byte
}

func decodePureProtocolRequest(t testing.TB, frame []byte, parameters system.PacketParameters) pureProtocolDecodedRequest {
	t.Helper()
	result := pureProtocolDecodedRequest{}
	outer := binaryio.NewReader(frame)
	declared := int(outer.U32())
	if declared != len(frame) {
		t.Fatalf("SSO declared length = %d, actual %d", declared, len(frame))
	}
	result.Protocol = outer.U32()
	result.EncryptType = system.EncryptType(outer.Byte())
	switch result.Protocol {
	case 12:
		result.D2 = outer.PrefixedBytes(binaryio.U32Include)
		_ = outer.Byte()
	case 13:
		result.Sequence = int32(outer.U32())
		_ = outer.Byte()
	default:
		t.Fatalf("request protocol = %d", result.Protocol)
	}
	result.UIN = outer.PrefixedString(binaryio.U32Include)
	if err := outer.Err(); err != nil {
		t.Fatal(err)
	}
	var key []byte
	switch result.EncryptType {
	case system.EncryptWithD2Key:
		key = parameters.D2Key
	case system.EncryptWithEmptyKey:
		key = make([]byte, 16)
	case system.EncryptNone:
		result.Plain = outer.Rest()
	default:
		t.Fatalf("request encryption = %d", result.EncryptType)
	}
	if result.EncryptType != system.EncryptNone {
		plain, err := tea.Decrypt(outer.Rest(), key)
		if err != nil {
			t.Fatalf("decrypt request: %v", err)
		}
		result.Plain = plain
	}
	if len(result.Plain) < 4 {
		t.Fatal("short decrypted request")
	}
	headLength := int(binaryio.NewReader(result.Plain).U32())
	if headLength < 4 || headLength > len(result.Plain) {
		t.Fatalf("request head length = %d", headLength)
	}
	head := binaryio.NewReader(result.Plain[4:headLength])
	if result.Protocol == 12 {
		result.Sequence = head.I32()
		result.SubAppID = head.I32()
		_ = head.I32() // locale
		head.Skip(12)
		_ = head.PrefixedBytes(binaryio.U32Include) // A2
	}
	result.Command = head.PrefixedString(binaryio.U32Include)
	_ = head.PrefixedBytes(binaryio.U32Include)
	if result.Protocol == 12 {
		result.GUID = head.PrefixedString(binaryio.U32Include)
		_ = head.PrefixedBytes(binaryio.U32Include)
		result.CurrentVersion = head.PrefixedString(binaryio.U16Include)
	}
	result.Reserved = head.PrefixedBytes(binaryio.U32Include)
	if err := head.Err(); err != nil {
		t.Fatal(err)
	}
	if head.Remaining() != 0 {
		t.Fatalf("request head has %d trailing bytes", head.Remaining())
	}
	body := binaryio.NewReader(result.Plain[headLength:])
	result.Payload = body.PrefixedBytes(binaryio.U32Include)
	if err := body.Err(); err != nil {
		t.Fatal(err)
	}
	if body.Remaining() != 0 {
		t.Fatalf("request body has %d trailing bytes", body.Remaining())
	}
	return result
}

type pureProtocolField struct {
	Number int
	Wire   int
	Varint uint64
	Bytes  []byte
}

func scanPureProtocolFields(data []byte) ([]pureProtocolField, error) {
	fields := make([]pureProtocolField, 0)
	for offset := 0; offset < len(data); {
		tag, size := binary.Uvarint(data[offset:])
		if size <= 0 {
			return nil, fmt.Errorf("invalid protobuf tag at %d", offset)
		}
		offset += size
		field := pureProtocolField{Number: int(tag >> 3), Wire: int(tag & 7)}
		switch field.Wire {
		case 0:
			field.Varint, size = binary.Uvarint(data[offset:])
			if size <= 0 {
				return nil, fmt.Errorf("invalid protobuf varint at %d", offset)
			}
			offset += size
		case 1:
			if len(data)-offset < 8 {
				return nil, io.ErrUnexpectedEOF
			}
			field.Bytes = bytes.Clone(data[offset : offset+8])
			offset += 8
		case 2:
			length, lengthSize := binary.Uvarint(data[offset:])
			if lengthSize <= 0 || length > uint64(len(data)-offset-lengthSize) {
				return nil, io.ErrUnexpectedEOF
			}
			offset += lengthSize
			field.Bytes = bytes.Clone(data[offset : offset+int(length)])
			offset += int(length)
		case 5:
			if len(data)-offset < 4 {
				return nil, io.ErrUnexpectedEOF
			}
			field.Bytes = bytes.Clone(data[offset : offset+4])
			offset += 4
		default:
			return nil, fmt.Errorf("unsupported protobuf wire type %d", field.Wire)
		}
		fields = append(fields, field)
	}
	return fields, nil
}

func mustPureProtocolFields(t testing.TB, data []byte) []pureProtocolField {
	t.Helper()
	fields, err := scanPureProtocolFields(data)
	if err != nil {
		t.Fatal(err)
	}
	return fields
}

func pureProtocolFieldNumbers(fields []pureProtocolField) []int {
	result := make([]int, len(fields))
	for i, field := range fields {
		result[i] = field.Number
	}
	return result
}

func findPureProtocolField(t testing.TB, fields []pureProtocolField, number int) pureProtocolField {
	t.Helper()
	for _, field := range fields {
		if field.Number == number {
			return field
		}
	}
	t.Fatalf("missing protobuf field %d", number)
	return pureProtocolField{}
}

func newPureProtocolNativeService(requestType system.RequestType) *service.FuncService[[]byte, service.NoOutput] {
	svc := service.NewNoOutputService(pureProtocolNativeCommand, func(payload []byte) ([]byte, error) {
		return bytes.Clone(payload), nil
	})
	svc.Meta.RequestType = requestType
	svc.Meta.EncryptType = system.EncryptWithD2Key
	return svc
}
