package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	snowprotocol "github.com/wzaidev/gooq/protocol/snowluma"
	"github.com/wzaidev/gooq/protocol/snowpush"
	"github.com/wzaidev/gooq/wire"
)

const (
	testInviterUID = "u_inviter"
	testInviterUIN = int64(20002)
)

func inviteCardMessage() *snowpush.FriendMessage {
	return &snowpush.FriendMessage{
		Common:    snowpush.Common{Kind: "friend_message", Time: 1, SelfUin: testSelfUIN},
		SenderUin: testInviterUIN, SenderUid: testInviterUID, SenderNick: "inviter",
		MsgSeq: 1, MsgId: 2, InviteCardGroupUin: testGroupID, InviteCardSequence: 777,
	}
}

func selfInviteNotice() *snowpush.GroupInvite {
	return &snowpush.GroupInvite{
		Common:  snowpush.Common{Kind: "group_invite", Time: 1, SelfUin: testSelfUIN},
		GroupId: testGroupID, FromUin: testInviterUIN, FromUid: testInviterUID,
		InvitedUin: testSelfUIN, SubType: "invite", Flag: "invite:12345:u_inviter",
	}
}

func TestInviteWinnerCardFirstSuppressesLaterNotice(t *testing.T) {
	resolverCalls := 0
	pipeline, _, capture, _, _ := newTestPipeline(t, Options{
		Requests: GroupJoinRequestResolverFunc(func(context.Context, uint64, string, snowprotocol.GroupRequestSubtype, string) (*snowprotocol.GroupRequestInfo, error) {
			resolverCalls++
			return nil, nil
		}),
	})
	if terminal := processEvents(t, pipeline, inviteCardMessage()); terminal.Dispatched != 2 {
		t.Fatalf("card terminal = %#v", terminal)
	}
	if terminal := processEvents(t, pipeline, selfInviteNotice()); terminal.Dispatched != 0 {
		t.Fatalf("paired notice terminal = %#v", terminal)
	}
	invites := capture.ofKind("group_invite")
	if len(invites) != 1 {
		t.Fatalf("invites = %#v", invites)
	}
	invite := invites[0].(*snowpush.GroupInvite)
	if invite.Flag != "slreq:1:777:12345:2:0" || invite.FromUin != testInviterUIN {
		t.Fatalf("winning card = %#v", invite)
	}
	if resolverCalls != 0 {
		t.Fatal("self-invite card/notice consulted the request inbox")
	}
}

func TestInviteWinnerNoticeFirstSuppressesLaterCard(t *testing.T) {
	resolverCalls := 0
	pipeline, _, capture, _, _ := newTestPipeline(t, Options{
		Requests: GroupJoinRequestResolverFunc(func(context.Context, uint64, string, snowprotocol.GroupRequestSubtype, string) (*snowprotocol.GroupRequestInfo, error) {
			resolverCalls++
			return nil, nil
		}),
	})
	if terminal := processEvents(t, pipeline, selfInviteNotice()); terminal.Dispatched != 1 {
		t.Fatalf("notice terminal = %#v", terminal)
	}
	if terminal := processEvents(t, pipeline, inviteCardMessage()); terminal.Dispatched != 1 {
		t.Fatalf("paired card terminal = %#v", terminal)
	}
	invites := capture.ofKind("group_invite")
	if len(invites) != 1 {
		t.Fatalf("invites = %#v", invites)
	}
	invite := invites[0].(*snowpush.GroupInvite)
	if invite.Flag != "invite:12345:u_inviter" {
		t.Fatalf("winning legacy notice = %#v", invite)
	}
	if resolverCalls != 0 {
		t.Fatal("self-invite notice consulted the request inbox")
	}
}

func TestRawInviteCardWinsOverRawSelfNotice(t *testing.T) {
	resolverCalls := 0
	pipeline, _, capture, _, _ := newTestPipeline(t, Options{
		Requests: GroupJoinRequestResolverFunc(func(context.Context, uint64, string, snowprotocol.GroupRequestSubtype, string) (*snowprotocol.GroupRequestInfo, error) {
			resolverCalls++
			return nil, nil
		}),
	})
	jsonCard := `{"app":"com.tencent.qun.invite","meta":{"news":{"jumpUrl":"mqqapi://group/invite_join?groupcode=12345&msgseq=777"}}}`
	cardPacket := rawPush(t, snowpush.PkgPrivateMessage, 7, wire.Message{
		"fromUin": uint32(testInviterUIN), "fromUid": testInviterUID,
	}, wire.Message{"richText": wire.Message{"elems": []wire.Message{{
		"richMsg": wire.Message{"serviceId": int32(1), "template1": append([]byte{0}, []byte(jsonCard)...)},
	}}}}, nil)
	cardTerminal, err := pipeline.Process(context.Background(), cardPacket)
	if err != nil || cardTerminal.Dispatched != 2 {
		t.Fatalf("raw card terminal = %#v, err=%v", cardTerminal, err)
	}
	noticeContent := wire.MustMarshal(schemas.NotifyGroupInviteSchema, wire.Message{
		"groupUin": uint32(testGroupID), "invitorUid": testInviterUID,
	})
	noticePacket := rawPush(t, snowpush.PkgGroupInvite, 0, wire.Message{}, nil, noticeContent)
	noticeTerminal, err := pipeline.Process(context.Background(), noticePacket)
	if err != nil || noticeTerminal.Dispatched != 0 {
		t.Fatalf("raw notice terminal = %#v, err=%v", noticeTerminal, err)
	}
	invites := capture.ofKind("group_invite")
	if len(invites) != 1 || invites[0].(*snowpush.GroupInvite).Flag != "slreq:1:777:12345:2:0" {
		t.Fatalf("raw invite winner = %#v", invites)
	}
	if resolverCalls != 0 {
		t.Fatal("raw self-invite pair consulted the inbox")
	}
}

func TestRequestInboxEnrichesInvitationAndApprovalFlag(t *testing.T) {
	var gotGroup uint64
	var gotUID, gotInvited string
	var gotSubType snowprotocol.GroupRequestSubtype
	pipeline, service, capture, _, _ := newTestPipeline(t, Options{
		Requests: GroupJoinRequestResolverFunc(func(
			_ context.Context,
			groupID uint64,
			uid string,
			subType snowprotocol.GroupRequestSubtype,
			invitedUID string,
		) (*snowprotocol.GroupRequestInfo, error) {
			gotGroup, gotUID, gotSubType, gotInvited = groupID, uid, subType, invitedUID
			return &snowprotocol.GroupRequestInfo{
				GroupID: uint64(testGroupID), TargetUID: "u_target", TargetUIN: 789,
				InvitorUID: testInviterUID, InvitorUIN: 456, Sequence: 42, State: 1,
				EventType: 22, Comment: "please invite", Filtered: true,
			}, nil
		}),
	})
	event := &snowpush.GroupInvite{
		Common:  snowpush.Common{Kind: "group_invite", Time: 1, SelfUin: testSelfUIN},
		GroupId: testGroupID, FromUid: testInviterUID, InvitedUid: "u_target",
		SubType: "invite", Flag: "invite:12345:u_inviter",
	}
	terminal := processEvents(t, pipeline, event)
	if terminal.Dispatched != 1 || terminal.EnrichmentFailures != 0 {
		t.Fatalf("enriched terminal = %#v", terminal)
	}
	if gotGroup != uint64(testGroupID) || gotUID != testInviterUID || gotSubType != snowprotocol.GroupRequestInvite || gotInvited != "u_target" {
		t.Fatalf("resolver arguments = group:%d uid:%q subtype:%q invited:%q", gotGroup, gotUID, gotSubType, gotInvited)
	}
	if event.FromUin != 456 || event.InvitedUin != 789 || event.InvitedUid != "u_target" || event.Message != "please invite" || event.Flag != "slreq:1:42:12345:22:1" {
		t.Fatalf("enriched invitation = %#v", event)
	}
	if len(capture.ofKind("group_invite")) != 1 {
		t.Fatal("enriched invitation was not emitted")
	}
	if uin, found := service.FindUINByUID(testInviterUID); !found || uin != 456 {
		t.Fatalf("request inviter identity = %d, %v", uin, found)
	}
	if uin, found := service.FindUINByUID("u_target"); !found || uin != 789 {
		t.Fatalf("request target identity = %d, %v", uin, found)
	}
}

func TestRequestInboxFailureHasFailedEnrichmentTerminal(t *testing.T) {
	pipeline, _, capture, _, _ := newTestPipeline(t, Options{
		Requests: GroupJoinRequestResolverFunc(func(context.Context, uint64, string, snowprotocol.GroupRequestSubtype, string) (*snowprotocol.GroupRequestInfo, error) {
			return nil, errors.New("inbox unavailable")
		}),
	})
	event := &snowpush.GroupInvite{
		Common:  snowpush.Common{Kind: "group_invite", Time: 1, SelfUin: testSelfUIN},
		GroupId: testGroupID, FromUid: "u_requester", SubType: "add",
	}
	terminal, err := pipeline.ProcessEvents(context.Background(), snowpush.Packet{ServiceCmd: "test.invite"}, []snowpush.Event{event})
	if err == nil || !strings.Contains(err.Error(), "inbox unavailable") {
		t.Fatalf("enrichment error = %v", err)
	}
	if terminal.Outcome != "failed" || terminal.Reason != "enrichment_failed" || terminal.EnrichmentFailures != 1 || terminal.Dispatched != 0 {
		t.Fatalf("failed terminal = %#v", terminal)
	}
	if len(capture.snapshot()) != 0 {
		t.Fatal("failed request enrichment emitted an incomplete request")
	}
}

func TestMissingRequestSuppressesWithoutFakeSuccess(t *testing.T) {
	pipeline, _, capture, _, _ := newTestPipeline(t, Options{
		Requests: GroupJoinRequestResolverFunc(func(context.Context, uint64, string, snowprotocol.GroupRequestSubtype, string) (*snowprotocol.GroupRequestInfo, error) {
			return nil, nil
		}),
	})
	event := &snowpush.GroupInvite{
		Common:  snowpush.Common{Kind: "group_invite", Time: 1, SelfUin: testSelfUIN},
		GroupId: testGroupID, FromUid: "u_requester", SubType: "add",
	}
	terminal := processEvents(t, pipeline, event)
	if terminal.Outcome != "dropped" || terminal.Dispatched != 0 || len(capture.snapshot()) != 0 {
		t.Fatalf("missing request terminal = %#v events=%#v", terminal, capture.snapshot())
	}
}
