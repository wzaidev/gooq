package systemservice

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
)

func goldenBytes(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(strings.Join(strings.Fields(value), ""))
	if err != nil {
		t.Fatalf("invalid golden hex: %v", err)
	}
	return decoded
}

func dispatcherWithGoldenResponse(t *testing.T, response string) (*fakeSender, *service.Dispatcher) {
	t.Helper()
	sender := &fakeSender{response: system.SsoResponse{Response: goldenBytes(t, response)}}
	return sender, service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility(), service.WithSequenceAllocator(service.NewSequenceAllocator(77)))
}

func assertGoldenPacket(t *testing.T, request system.PacketRequest, command string, msgType int32, payload string) {
	t.Helper()
	if request.Command != command {
		t.Fatalf("command = %q, want %q", request.Command, command)
	}
	if request.SsoReservedMsgType != msgType {
		t.Fatalf("SSO reserved message type = %d, want %d", request.SsoReservedMsgType, msgType)
	}
	if request.RequestType != system.RequestD2Auth || request.EncryptType != system.EncryptWithD2Key {
		t.Fatalf("request metadata = %#v", request)
	}
	if want := goldenBytes(t, payload); !bytes.Equal(request.Payload, want) {
		t.Fatalf("payload = %x, want %x", request.Payload, want)
	}
}
