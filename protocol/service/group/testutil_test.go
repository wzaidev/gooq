package group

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
	requests  []system.PacketRequest
	responses []system.SsoResponse
	errors    []error
}

func (f *fakeSender) SendPacket(_ context.Context, request system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
	f.requests = append(f.requests, request)
	index := len(f.requests) - 1
	if index < len(f.errors) && f.errors[index] != nil {
		return system.SsoResponse{}, f.errors[index]
	}
	if index < len(f.responses) {
		return f.responses[index], nil
	}
	return system.SsoResponse{}, nil
}

func successfulOIDBResponse(t *testing.T, command, subcommand int32, body []byte) system.SsoResponse {
	t.Helper()
	return oidbResponse(t, command, subcommand, 0, "", body)
}

func oidbResponse(t *testing.T, command, subcommand, result int32, message string, body []byte) system.SsoResponse {
	t.Helper()
	encoded, err := wire.Marshal(acidifyschemas.OidbOidbSchema, wire.Message{
		"command": command,
		"service": subcommand,
		"result":  result,
		"message": message,
		"body":    body,
	})
	if err != nil {
		t.Fatal(err)
	}
	return system.SsoResponse{Response: encoded}
}

func newFakeDispatcher(sender service.PacketSender) *service.Dispatcher {
	return service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility(), service.WithSequenceAllocator(service.NewSequenceAllocator(73)))
}

func buildOIDBBody[T, R any](t *testing.T, svc *service.FuncService[T, R], input T, command, subcommand int32) []byte {
	t.Helper()
	payload, err := svc.Build(input)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	envelope, err := service.DecodeOIDBEnvelope(payload)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Command != command || envelope.Service != subcommand || envelope.Reserved {
		t.Fatalf("envelope = %#v, want command=%#x service=%d reserved=false", envelope, command, subcommand)
	}
	if got, want := svc.Command(), service.OIDBCommand(command, subcommand); got != want {
		t.Fatalf("Command() = %q, want %q", got, want)
	}
	return envelope.Body
}

func decodeBody(t *testing.T, schema *wire.Schema, body []byte) wire.Message {
	t.Helper()
	message, err := wire.Unmarshal(schema, body)
	if err != nil {
		t.Fatal(err)
	}
	return message
}

func requireRequest(t *testing.T, request system.PacketRequest, command string, oidbCommand, subcommand int32) service.OIDBEnvelope {
	t.Helper()
	if request.Command != command {
		t.Fatalf("request command = %q, want %q", request.Command, command)
	}
	if request.RequestType != system.RequestD2Auth || request.EncryptType != system.EncryptWithD2Key || request.SsoReservedMsgType != 32 {
		t.Fatalf("request metadata = %#v", request)
	}
	envelope, err := service.DecodeOIDBEnvelope(request.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Command != oidbCommand || envelope.Service != subcommand || envelope.Reserved {
		t.Fatalf("request envelope = %#v, want command=%#x service=%d reserved=false", envelope, oidbCommand, subcommand)
	}
	return envelope
}
