package flash

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

type fakeSender struct {
	mutex    sync.Mutex
	requests []system.PacketRequest
	timeouts [][]time.Duration
	handle   func(context.Context, system.PacketRequest) (system.SsoResponse, error)
}

func (f *fakeSender) SendPacket(ctx context.Context, request system.PacketRequest, timeout ...time.Duration) (system.SsoResponse, error) {
	f.mutex.Lock()
	f.requests = append(f.requests, request)
	f.timeouts = append(f.timeouts, append([]time.Duration(nil), timeout...))
	handle := f.handle
	f.mutex.Unlock()
	if handle != nil {
		return handle(ctx, request)
	}
	return system.SsoResponse{}, nil
}

func (f *fakeSender) Requests() []system.PacketRequest {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return append([]system.PacketRequest(nil), f.requests...)
}

func newFakeDispatcher(sender *fakeSender) *service.Dispatcher {
	return service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility(), service.WithSequenceAllocator(service.NewSequenceAllocator(73)))
}

func testMarshal(t *testing.T, schema *wire.Schema, message wire.Message) []byte {
	t.Helper()
	payload, err := wire.Marshal(schema, message)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func testUnmarshal(t *testing.T, schema *wire.Schema, payload []byte) wire.Message {
	t.Helper()
	message, err := wire.Unmarshal(schema, payload)
	if err != nil {
		t.Fatal(err)
	}
	return message
}

func requestEnvelope(t *testing.T, request system.PacketRequest) service.OIDBEnvelope {
	t.Helper()
	envelope, err := service.DecodeOIDBEnvelope(request.Payload)
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

func successfulOIDBResponse(t *testing.T, command, subcommand int32, body []byte) system.SsoResponse {
	t.Helper()
	return oidbResponse(t, command, subcommand, 0, "", body)
}

func oidbResponse(t *testing.T, command, subcommand, result int32, message string, body []byte) system.SsoResponse {
	t.Helper()
	return system.SsoResponse{Response: testMarshal(t, acidifyschemas.OidbOidbSchema, wire.Message{
		"command": command, "service": subcommand, "result": result, "message": message, "body": body,
	})}
}

func successfulOIDBPayload(t *testing.T, command, subcommand int32, body []byte) []byte {
	t.Helper()
	return successfulOIDBResponse(t, command, subcommand, body).Response
}

func synthBytes(size int, seed byte) []byte {
	data := make([]byte, size)
	for index := range data {
		data[index] = byte(index*131 + int(seed))
	}
	return data
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}
