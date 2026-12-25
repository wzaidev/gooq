package snowpush

import (
	"context"
	"testing"

	"github.com/wzaidev/gooq/wire"
)

func TestDatalineAndInviteCardInterfaces(t *testing.T) {
	deps := fixtureDeps()
	datalineCalls := 0
	deps.Dataline = DatalineDecoderFunc(func(ctx *Context) (*FriendMessage, bool, error) {
		datalineCalls++
		return &FriendMessage{
			Common:    common("friend_message", ctx.Head.Timestamp, ctx.SelfUin),
			SenderUin: ctx.FromUin,
			Elements:  []Element{{Type: "dataline", Text: "delegated"}},
		}, true, nil
	})
	event := fixtureEvent(t, deps, fixtureMessage(9, 0, wire.Message{"fromUin": uint32(222)}, fixtureTextBody("ordinary"), nil)).(*FriendMessage)
	if datalineCalls != 1 || len(event.Elements) != 1 || event.Elements[0].Type != "dataline" {
		t.Fatalf("dataline = %#v, calls=%d", event, datalineCalls)
	}

	deps.Dataline = nil
	deps.InviteCards = InviteCardHookFunc(func(ctx *Context, message *FriendMessage) error {
		message.InviteCardGroupUin = 12345
		message.InviteCardSequence = message.ClientSeq
		return nil
	})
	event = fixtureEvent(t, deps, fixtureMessage(9, 0, wire.Message{"fromUin": uint32(222)}, fixtureTextBody("card"), nil)).(*FriendMessage)
	if event.InviteCardGroupUin != 12345 || event.InviteCardSequence != 41 {
		t.Fatalf("invite decoration = %#v", event)
	}
}

type friendInviteFunc func(context.Context, *FriendMessage) ([]Event, error)

func (f friendInviteFunc) DeriveGroupInvites(ctx context.Context, event *FriendMessage) ([]Event, error) {
	return f(ctx, event)
}

func TestDispatcherFriendInviteInterface(t *testing.T) {
	dispatcher := NewDispatcher(fixtureDeps())
	dispatcher.FriendInvites = friendInviteFunc(func(ctx context.Context, message *FriendMessage) ([]Event, error) {
		return []Event{&GroupInvite{
			Common:     common("group_invite", message.Time, message.SelfUin),
			GroupId:    message.InviteCardGroupUin,
			FromUin:    message.SenderUin,
			FromUid:    message.SenderUid,
			InvitedUin: message.SelfUin,
			SubType:    "invite",
		}}, nil
	})
	message := &FriendMessage{
		Common: common("friend_message", fixtureTime, fixtureSelf), SenderUin: 222, SenderUid: "u_friend", InviteCardGroupUin: 12345,
	}
	out, err := dispatcher.Dispatch(context.Background(), []Event{message})
	if err != nil || len(out) != 2 || out[1].(*GroupInvite).GroupId != 12345 {
		t.Fatalf("derived invites = %#v, %v", out, err)
	}
}
