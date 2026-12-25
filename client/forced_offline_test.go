package client

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/sign"
	"github.com/wzaidev/gooq/crypto/tea"
	"github.com/wzaidev/gooq/event"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

type forcedOfflineSigner struct {
	calls atomic.Int32
}

func (s *forcedOfflineSigner) Sign(context.Context, string, int32, []byte) (*sign.SignResult, error) {
	s.calls.Add(1)
	return nil, nil
}

func TestForcedOfflinePacketSenderPreservesAuditedAssociation(t *testing.T) {
	expected := system.RequestDisposition{
		RequestID: 93, Sequence: 1, Generation: 2, Write: system.RequestWriteComplete,
		Response: system.RequestResponseDecoded, Outcome: system.RequestOutcomeResponseDecoded,
	}
	sender := &contactSender{
		responses: []system.SsoResponse{{Response: []byte("ok")}}, dispositions: []system.RequestDisposition{expected},
	}
	wrapped := forcedOfflinePacketSender{client: &PCClient{}, next: sender}
	response, disposition, err := wrapped.SendPacketWithDisposition(context.Background(), system.PacketRequest{Sequence: 1})
	if err != nil || string(response.Response) != "ok" || disposition != expected {
		t.Fatalf("audited forced-offline wrapper = %#v, %+v, %v", response, disposition, err)
	}
}

func TestHeartbeatOfflineReasonUsesServerExtraAndCodeFallback(t *testing.T) {
	withExtra := heartbeatOfflineEvent(&service.ServiceException{RetCode: -100, Extra: "server\r\nreason"})
	if withExtra.Reason != "server  reason" || withExtra.Message != withExtra.Reason {
		t.Fatalf("extra reason = %#v", withExtra)
	}
	fallback := heartbeatOfflineEvent(&service.ServiceException{RetCode: -100})
	if fallback.Reason != "心跳包返回错误码 -100" {
		t.Fatalf("fallback reason = %q", fallback.Reason)
	}
}

func TestPCKickForcedOfflineIsTerminal(t *testing.T) {
	events := make(chan event.Event, 4)
	servers := make(chan net.Conn, 4)
	var dials atomic.Int32
	signer := &forcedOfflineSigner{}
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, signer, PCOptions{
		AllowUnsignedCompatibility: true,
		Transport: system.TransportConfig{
			RetryInitialDelay: time.Millisecond,
			RetryMaxDelay:     2 * time.Millisecond,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				clientSide, serverSide := net.Pipe()
				dials.Add(1)
				select {
				case servers <- serverSide:
					return clientSide, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		},
		OnEvent: func(value event.Event) { events <- value },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close(context.Background()) }()
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	server := <-servers
	defer server.Close()

	// Queue duplicates before starting the consumer. The first KickNT must
	// publish once and cancellation must win over the second queued push.
	for sequence := int32(701); sequence <= 702; sequence++ {
		payload, err := wire.Marshal(acidifyschemas.SystemKickNTSchema, wire.Message{
			"title": "Kicked\n", "tip": "reason\x00",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := writeClientResponse(server, 13, sequence, payload, event.CommandKickNT); err != nil {
			t.Fatal(err)
		}
	}
	// Read the passive UnRegister request and answer it so forced offline does
	// not wait for the two-second passive timeout.
	go func() {
		frame, err := binaryio.ReadFrame(server, system.DefaultMaxFrame)
		if err != nil {
			return
		}
		raw := binaryio.NewReader(frame)
		protocol := raw.U32()
		_ = raw.Byte()
		var sequence int32
		plain := []byte(nil)
		if protocol == 12 {
			_ = raw.PrefixedBytes(binaryio.U32Include)
			_ = raw.Byte()
			_ = raw.PrefixedString(binaryio.U32Include)
			plain, err = tea.Decrypt(raw.Rest(), make([]byte, 16))
			if err != nil || len(plain) < 8 {
				return
			}
			sequence = int32(binary.BigEndian.Uint32(plain[4:8]))
		} else {
			sequence = int32(raw.U32())
			_ = raw.Byte()
			_ = raw.PrefixedString(binaryio.U32Include)
			plain = raw.Rest()
		}
		if !bytes.Contains(plain, []byte(system.CommandBotOffline)) {
			return
		}
		_ = writeClientResponse(server, protocol, sequence, append([]byte{0x12, 0x10}, []byte("register success")...))
	}()
	client.loggedIn.Store(true)
	client.startEvents()
	select {
	case value := <-events:
		offline, ok := value.(event.BotOfflineEvent)
		if !ok || offline.Reason != "Kicked : reason" || offline.Message != offline.Reason || offline.KickInfo == nil {
			t.Fatalf("offline event = %#v", value)
		}
	case <-time.After(time.Second):
		t.Fatal("KickNT was not emitted")
	}
	if client.IsLoggedIn() || client.Transport.State() != system.TransportClosed || !errors.Is(client.Transport.Err(), system.ErrForcedOffline) {
		t.Fatalf("loggedIn=%v state=%v err=%v", client.IsLoggedIn(), client.Transport.State(), client.Transport.Err())
	}
	passiveSignerCalls := signer.calls.Load()
	if passiveSignerCalls != 1 {
		t.Fatalf("passive UnRegister signer calls = %d", passiveSignerCalls)
	}

	client.eventMu.Lock()
	eventDone := client.eventDone
	client.eventMu.Unlock()
	select {
	case <-eventDone:
	case <-time.After(time.Second):
		t.Fatal("event processing did not stop")
	}
	select {
	case duplicate := <-events:
		t.Fatalf("duplicate/late event after forced offline: %#v", duplicate)
	case <-time.After(20 * time.Millisecond):
	}

	if _, err := client.SendPacket(context.Background(), "Example.Command", nil); !errors.Is(err, system.ErrForcedOffline) {
		t.Fatalf("raw post-offline error = %v", err)
	}
	if err := service.CallNoOutput(context.Background(), client.Dispatcher, systemservice.Alive, service.NoInput{}); !errors.Is(err, system.ErrForcedOffline) {
		t.Fatalf("service post-offline error = %v", err)
	}
	if got := signer.calls.Load(); got != passiveSignerCalls {
		t.Fatalf("post-offline operations reached signing %d times, want %d", got, passiveSignerCalls)
	}
	if err := client.completeOnline(context.Background(), false); !errors.Is(err, system.ErrForcedOffline) {
		t.Fatalf("late online completion error = %v", err)
	}
	if client.IsLoggedIn() {
		t.Fatal("late online completion resurrected the client")
	}
	if err := client.Offline(context.Background()); err != nil {
		t.Fatalf("post-kick Offline cleanup = %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	if got := dials.Load(); got != 1 {
		t.Fatalf("forced offline redialed: %d calls", got)
	}
}

func TestPCForcedOfflineConcurrentTransitionAndLateCommit(t *testing.T) {
	events := make(chan event.Event, 64)
	var dials atomic.Int32
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{
		Transport: system.TransportConfig{DialContext: func(context.Context, string, string) (net.Conn, error) {
			dials.Add(1)
			return nil, errors.New("unexpected dial")
		}},
		OnEvent: func(value event.Event) { events <- value },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close(context.Background()) }()
	client.loggedIn.Store(true)

	const workers = 32
	var wg sync.WaitGroup
	for range workers {
		wg.Add(2)
		go func() {
			defer wg.Done()
			client.emitEvent(event.BotOfflineEvent{Reason: "kick"})
		}()
		go func() {
			defer wg.Done()
			_ = client.commitLoggedIn()
		}()
	}
	wg.Wait()
	if err := client.completeOnline(context.Background(), false); !errors.Is(err, system.ErrForcedOffline) {
		t.Fatalf("late online completion error = %v", err)
	}
	if client.IsLoggedIn() {
		t.Fatal("concurrent late commit resurrected forced-offline client")
	}
	select {
	case value := <-events:
		if offline, ok := value.(event.BotOfflineEvent); !ok || offline.Reason != "kick" {
			t.Fatalf("event = %#v", value)
		}
	case <-time.After(time.Second):
		t.Fatal("missing forced-offline event")
	}
	select {
	case value := <-events:
		t.Fatalf("duplicate forced-offline event: %#v", value)
	case <-time.After(20 * time.Millisecond):
	}
	if got := dials.Load(); got != 0 {
		t.Fatalf("late completion dialed %d times", got)
	}
}
