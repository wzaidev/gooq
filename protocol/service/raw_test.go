package service

import (
	"context"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestRawSendPacketSemantics(t *testing.T) {
	extra := "server rejected"
	sender := &fakeSender{response: system.SsoResponse{RetCode: 1009, Extra: &extra, Response: []byte("body")}}
	dispatcher := NewDispatcher(sender, func(context.Context, string, int32, []byte) (wire.Message, error) {
		return system.Secure([]byte{1}, nil, nil), nil
	}, WithSequenceAllocator(NewSequenceAllocator(88)))
	response, err := dispatcher.SendPacket(context.Background(), "Raw.Command", []byte{2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if response.RetCode != 1009 || response.Extra == nil || *response.Extra != extra {
		t.Fatalf("raw response = %#v", response)
	}
	if sender.request.Command != "Raw.Command" || sender.request.Sequence != 88 || sender.request.SsoReservedMsgType != 0 || sender.request.RequestType != system.RequestD2Auth || sender.request.EncryptType != system.EncryptWithD2Key {
		t.Fatalf("raw request = %#v", sender.request)
	}
}

func TestRawMissingProviderPolicy(t *testing.T) {
	strictSender := &fakeSender{}
	strict := NewDispatcher(strictSender, nil)
	if _, err := strict.SendPacket(context.Background(), "Raw.Command", nil); !errors.Is(err, ErrSignProviderRequired) || strictSender.calls != 0 {
		t.Fatalf("strict error = %v, sends = %d; want missing provider and zero", err, strictSender.calls)
	}
	compatibilitySender := &fakeSender{}
	compatibility := NewDispatcher(compatibilitySender, nil, WithAllowUnsignedCompatibility())
	if _, err := compatibility.SendPacket(context.Background(), "Raw.Command", nil); err != nil || compatibilitySender.calls != 1 {
		t.Fatalf("compatibility error = %v, sends = %d; want one unsigned request", err, compatibilitySender.calls)
	}
}

func TestRawSendPacketPropagatesSignError(t *testing.T) {
	expected := errors.New("signature unavailable")
	sender := &fakeSender{}
	dispatcher := NewDispatcher(sender, func(context.Context, string, int32, []byte) (wire.Message, error) {
		return nil, expected
	})
	_, err := dispatcher.SendPacket(context.Background(), "Example.NonCritical", nil)
	if !errors.Is(err, expected) || sender.calls != 0 {
		t.Fatalf("error = %v, sends = %d", err, sender.calls)
	}
}
