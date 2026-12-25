package systemservice

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

type fakeSender struct {
	request  system.PacketRequest
	response system.SsoResponse
	err      error
}

func (f *fakeSender) SendPacket(_ context.Context, request system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
	f.request = request
	return f.response, f.err
}

func TestAliveAndHeartbeatServiceMetadata(t *testing.T) {
	sender := &fakeSender{}
	dispatcher := service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility(), service.WithSequenceAllocator(service.NewSequenceAllocator(77)))
	if err := service.CallNoOutput(context.Background(), dispatcher, Alive, service.NoInput{}); err != nil {
		t.Fatal(err)
	}
	if sender.request.Command != system.CommandAlive || sender.request.RequestType != system.RequestSimple || sender.request.EncryptType != system.EncryptNone || sender.request.SsoReservedMsgType != 32 {
		t.Fatalf("Alive metadata = %#v", sender.request)
	}
	if !bytes.Equal(sender.request.Payload, []byte{0, 0, 0, 4}) || sender.request.Sequence != 77 {
		t.Fatalf("Alive request = %#v", sender.request)
	}
	if err := service.CallNoOutput(context.Background(), dispatcher, Heartbeat, service.NoInput{}); err != nil {
		t.Fatal(err)
	}
	if sender.request.Command != system.CommandHeartbeat || sender.request.RequestType != system.RequestD2Auth || sender.request.EncryptType != system.EncryptWithD2Key || !bytes.Equal(sender.request.Payload, []byte{0x08, 0x01}) {
		t.Fatalf("Heartbeat request = %#v", sender.request)
	}
}

func TestBotOnlineServiceResponseValidation(t *testing.T) {
	profile := system.PCProfile{Kernel: "Linux", OS: "Linux", VendorOS: "linux", Guid: []byte{1}}
	sender := &fakeSender{response: system.SsoResponse{Response: append([]byte{0x12, 0x10}, []byte("register success")...)}}
	dispatcher := service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility())
	if err := CallBotOnline(context.Background(), dispatcher, profile); err != nil {
		t.Fatal(err)
	}
	if sender.request.Command != system.CommandBotOnline {
		t.Fatalf("command = %q", sender.request.Command)
	}
	sender.response.Response = append([]byte{0x12, 0x06}, []byte("denied")...)
	err := CallBotOnline(context.Background(), dispatcher, profile)
	var onlineError *system.BotOnlineError
	if !errors.As(err, &onlineError) || onlineError.SystemMsg != "denied" {
		t.Fatalf("registration error = %v", err)
	}
}

func TestAndroidInfoSyncAndHeartbeatCallbacks(t *testing.T) {
	response, err := wire.Marshal(acidifyschemas.SystemSsoInfoSyncRespSchema, wire.Message{
		"registerInfoResponse": wire.Message{"message": "register success"},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{response: system.SsoResponse{Response: response}}
	dispatcher := service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility())
	if err := CallAndroidInfoSync(context.Background(), dispatcher, system.AndroidProfile{Guid: []byte{1}}); err != nil {
		t.Fatal(err)
	}
	if sender.request.Command != system.CommandAndroidInfoSync {
		t.Fatalf("Android command = %q", sender.request.Command)
	}
	callbacks := HeartbeatCallbacks(dispatcher)
	sender.response.Response = nil
	if err := callbacks.Alive(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := callbacks.Full(context.Background()); err != nil {
		t.Fatal(err)
	}
}
