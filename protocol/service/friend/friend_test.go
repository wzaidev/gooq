package friend

import (
	"context"
	"encoding/hex"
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
	err            error
	respond        func(system.PacketRequest) (system.SsoResponse, error)
	observeContext func(context.Context)
}

func (f *fakeSender) SendPacket(ctx context.Context, request system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
	f.requests = append(f.requests, request)
	if f.observeContext != nil {
		f.observeContext(ctx)
	}
	if f.respond != nil {
		return f.respond(request)
	}
	if f.err != nil {
		return system.SsoResponse{}, f.err
	}
	if len(f.responses) == 0 {
		return system.SsoResponse{}, nil
	}
	response := f.responses[0]
	f.responses = f.responses[1:]
	return response, nil
}

func testDispatcher(sender service.PacketSender) *service.Dispatcher {
	return service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility(), service.WithSequenceAllocator(service.NewSequenceAllocator(77)))
}

func mustHex(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func oidbResponse(t *testing.T, command, subcommand, result int32, message string, body []byte) []byte {
	t.Helper()
	return wire.MustMarshal(acidifyschemas.OidbOidbSchema, wire.Message{
		"command": command,
		"service": subcommand,
		"result":  result,
		"body":    body,
		"message": message,
	})
}

func successfulOIDBResponse(t *testing.T, command, subcommand int32, body []byte) system.SsoResponse {
	t.Helper()
	return system.SsoResponse{Response: oidbResponse(t, command, subcommand, 0, "", body)}
}

func requestInnerBody(t *testing.T, request system.PacketRequest) service.OIDBEnvelope {
	t.Helper()
	envelope, err := service.DecodeOIDBEnvelope(request.Payload)
	if err != nil {
		t.Fatalf("decode request envelope: %v", err)
	}
	return envelope
}

func TestActionServiceWireAndDispatch(t *testing.T) {
	tests := []struct {
		name       string
		command    string
		oidbCmd    int32
		subcommand int32
		innerHex   string
		call       func(context.Context, *service.Dispatcher) error
	}{
		{
			name: "profile like", command: "OidbSvcTrpcTcp.0x7e5_104", oidbCmd: 0x7e5, subcommand: 104,
			innerHex: "5a0674617267657460476803",
			call: func(ctx context.Context, dispatcher *service.Dispatcher) error {
				return CallSendProfileLike(ctx, dispatcher, SendProfileLikeRequest{TargetUID: "target", Count: 3})
			},
		},
		{
			name: "delete and block", command: "OidbSvcTrpcTcp.0x126b_0", oidbCmd: 0x126b,
			innerHex: "0a190a06746172676574120d088201106d1a060808100818321801",
			call: func(ctx context.Context, dispatcher *service.Dispatcher) error {
				return CallDeleteFriend(ctx, dispatcher, DeleteFriendRequest{FriendUID: "target", Block: true})
			},
		},
		{
			name: "delete without block", command: "OidbSvcTrpcTcp.0x126b_0", oidbCmd: 0x126b,
			innerHex: "0a170a06746172676574120d088201106d1a06080810081832",
			call: func(ctx context.Context, dispatcher *service.Dispatcher) error {
				return CallDeleteFriend(ctx, dispatcher, DeleteFriendRequest{FriendUID: "target"})
			},
		},
		{
			name: "accept normal", command: "OidbSvcTrpcTcp.0xb5d_44", oidbCmd: 0xb5d, subcommand: 44,
			innerHex: "08031206746172676574",
			call: func(ctx context.Context, dispatcher *service.Dispatcher) error {
				return CallSetNormalFriendRequest(ctx, dispatcher, SetNormalFriendRequestRequest{TargetUID: "target", Accept: true})
			},
		},
		{
			name: "reject normal", command: "OidbSvcTrpcTcp.0xb5d_44", oidbCmd: 0xb5d, subcommand: 44,
			innerHex: "08051206746172676574",
			call: func(ctx context.Context, dispatcher *service.Dispatcher) error {
				return CallSetNormalFriendRequest(ctx, dispatcher, SetNormalFriendRequestRequest{TargetUID: "target"})
			},
		},
		{
			name: "accept filtered", command: "OidbSvcTrpcTcp.0xd72_0", oidbCmd: 0xd72,
			innerHex: "0a0473656c661206746172676574",
			call: func(ctx context.Context, dispatcher *service.Dispatcher) error {
				return CallSetFilteredFriendRequest(ctx, dispatcher, SetFilteredFriendRequestRequest{SelfUID: "self", RequestUID: "target"})
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sender := &fakeSender{responses: []system.SsoResponse{
				successfulOIDBResponse(t, test.oidbCmd, test.subcommand, nil),
			}}
			if err := test.call(context.Background(), testDispatcher(sender)); err != nil {
				t.Fatal(err)
			}
			if len(sender.requests) != 1 {
				t.Fatalf("request count = %d", len(sender.requests))
			}
			request := sender.requests[0]
			if request.Command != test.command || request.Sequence != 77 {
				t.Fatalf("command/sequence = %q/%d", request.Command, request.Sequence)
			}
			if request.RequestType != system.RequestD2Auth || request.EncryptType != system.EncryptWithD2Key || request.SsoReservedMsgType != 32 {
				t.Fatalf("metadata = %#v", request)
			}
			envelope := requestInnerBody(t, request)
			if envelope.Command != test.oidbCmd || envelope.Service != test.subcommand || envelope.Reserved {
				t.Fatalf("envelope = %#v", envelope)
			}
			if got, want := hex.EncodeToString(envelope.Body), test.innerHex; got != want {
				t.Fatalf("inner body\n got %s\nwant %s", got, want)
			}
		})
	}
}

func TestNoOutputServicesIgnoreOnlySuccessfulInnerBody(t *testing.T) {
	for _, payload := range [][]byte{nil, {0x08}, {0xff, 0xff}} {
		_, err := SendProfileLike.Parse(oidbResponse(t, 0x7e5, 104, 0, "", payload))
		if err != nil {
			t.Fatalf("successful no-output response with inner %x: %v", payload, err)
		}
	}
	if _, err := SendProfileLike.Parse([]byte{0x08}); err == nil {
		t.Fatal("malformed OIDB envelope unexpectedly succeeded")
	}
}

func TestCallSetFriendRequestNormalDispatch(t *testing.T) {
	sender := &fakeSender{responses: []system.SsoResponse{successfulOIDBResponse(t, 0xb5d, 44, nil)}}
	err := CallSetFriendRequest(context.Background(), testDispatcher(sender), SetFriendRequestRequest{
		InitiatorUID: "target", Accept: false, IsFiltered: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 1 || sender.requests[0].Command != "OidbSvcTrpcTcp.0xb5d_44" {
		t.Fatalf("normal reject requests = %#v", sender.requests)
	}
	if got := hex.EncodeToString(requestInnerBody(t, sender.requests[0]).Body); got != "08051206746172676574" {
		t.Fatalf("normal reject body = %s", got)
	}
}

func TestCallSetFriendRequestFilteredRejectIsNoOp(t *testing.T) {
	sender := &fakeSender{}
	dispatcher := testDispatcher(sender)
	err := CallSetFriendRequest(context.Background(), dispatcher, SetFriendRequestRequest{
		SelfUID: "self", InitiatorUID: "target", IsFiltered: true, Accept: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 0 {
		t.Fatalf("filtered reject sent %d packets", len(sender.requests))
	}

	sender.responses = []system.SsoResponse{successfulOIDBResponse(t, 0xd72, 0, nil)}
	err = CallSetFriendRequest(context.Background(), dispatcher, SetFriendRequestRequest{
		SelfUID: "self", InitiatorUID: "target", IsFiltered: true, Accept: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 1 || sender.requests[0].Command != "OidbSvcTrpcTcp.0xd72_0" {
		t.Fatalf("filtered accept requests = %#v", sender.requests)
	}
	if got := hex.EncodeToString(requestInnerBody(t, sender.requests[0]).Body); got != "0a0473656c661206746172676574" {
		t.Fatalf("filtered accept body = %s", got)
	}
}
