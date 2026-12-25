package file

import (
	"context"
	"testing"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

type fakeSender struct {
	requests       []system.PacketRequest
	responses      []system.SsoResponse
	errors         []error
	observeContext func(context.Context)
}

func (f *fakeSender) SendPacket(ctx context.Context, request system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
	f.requests = append(f.requests, request)
	if f.observeContext != nil {
		f.observeContext(ctx)
	}
	index := len(f.requests) - 1
	if index < len(f.errors) && f.errors[index] != nil {
		return system.SsoResponse{}, f.errors[index]
	}
	if index < len(f.responses) {
		return f.responses[index], nil
	}
	return system.SsoResponse{}, nil
}

func newFakeDispatcher(sender *fakeSender) *service.Dispatcher {
	return service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility(), service.WithSequenceAllocator(service.NewSequenceAllocator(73)))
}

func mustMarshal(t *testing.T, schema *wire.Schema, message wire.Message) []byte {
	t.Helper()
	encoded, err := wire.Marshal(schema, message)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func decodeBody(t *testing.T, schema *wire.Schema, body []byte) wire.Message {
	t.Helper()
	message, err := wire.Unmarshal(schema, body)
	if err != nil {
		t.Fatal(err)
	}
	return message
}

func oidbResponse(t *testing.T, command, subcommand, result int32, message string, body []byte) system.SsoResponse {
	t.Helper()
	encoded := mustMarshal(t, acidifyschemas.OidbOidbSchema, wire.Message{
		"command": command,
		"service": subcommand,
		"result":  result,
		"message": message,
		"body":    body,
	})
	return system.SsoResponse{Response: encoded}
}

func successfulOIDBResponse(t *testing.T, command, subcommand int32, body []byte) system.SsoResponse {
	t.Helper()
	return oidbResponse(t, command, subcommand, 0, "", body)
}

func successfulOIDBPayload(t *testing.T, command, subcommand int32, body []byte) []byte {
	t.Helper()
	return successfulOIDBResponse(t, command, subcommand, body).Response
}

func buildOIDBBody[T, R any](t *testing.T, svc *service.FuncService[T, R], input T, command, subcommand int32, reserved bool) []byte {
	t.Helper()
	payload, err := svc.Build(input)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if got, want := svc.Command(), service.OIDBCommand(command, subcommand); got != want {
		t.Fatalf("Command() = %q, want %q", got, want)
	}
	envelope, err := service.DecodeOIDBEnvelope(payload)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Command != command || envelope.Service != subcommand || envelope.Reserved != reserved {
		t.Fatalf("envelope = %#v, want command=%#x service=%d reserved=%v", envelope, command, subcommand, reserved)
	}
	return envelope.Body
}
