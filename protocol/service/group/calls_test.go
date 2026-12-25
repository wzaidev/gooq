package group

import (
	"context"
	"errors"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
)

func TestEveryCallHelperUsesExactCommandMetadataAndReservedFlag(t *testing.T) {
	tests := []struct {
		name       string
		command    int32
		subcommand int32
		invoke     func(context.Context, *service.Dispatcher) error
	}{
		{name: "FetchGroups", command: 0xfe5, subcommand: 2, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallFetchGroups(ctx, d)
			return err
		}},
		{name: "FetchGroupMembers", command: 0xfe7, subcommand: 3, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallFetchGroupMembers(ctx, d, FetchGroupMembersInput{GroupUin: 1})
			return err
		}},
		{name: "FetchGroupExtraInfo", command: 0x88d, subcommand: 0, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallFetchGroupExtraInfo(ctx, d, FetchGroupExtraInfoInput{GroupUin: 1})
			return err
		}},
		{name: "FetchGroupNotifications normal", command: 0x10c0, subcommand: 1, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallFetchGroupNotifications(ctx, d, FetchGroupNotificationsInput{Count: 20}, false)
			return err
		}},
		{name: "FetchGroupNotifications filtered", command: 0x10c0, subcommand: 2, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallFetchGroupNotifications(ctx, d, FetchGroupNotificationsInput{Count: 20}, true)
			return err
		}},
		{name: "FetchGroupMessageReactionUsers", command: 0x9083, subcommand: 1, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallFetchGroupMessageReactionUsers(ctx, d, FetchGroupMessageReactionUsersInput{GroupUin: 1, Code: "1", Type: 1})
			return err
		}},
		{name: "SendGroupNudge", command: 0xed3, subcommand: 1, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSendGroupNudge(ctx, d, SendGroupNudgeInput{GroupUin: 1, TargetUin: 2})
		}},
		{name: "SetGroupEssenceMessage set", command: 0xeac, subcommand: 1, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetGroupEssenceMessage(ctx, d, SetGroupEssenceMessageInput{GroupUin: 1}, true)
		}},
		{name: "SetGroupEssenceMessage unset", command: 0xeac, subcommand: 2, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetGroupEssenceMessage(ctx, d, SetGroupEssenceMessageInput{GroupUin: 1}, false)
		}},
		{name: "SetGroupMessageReaction add", command: 0x9082, subcommand: 1, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetGroupMessageReaction(ctx, d, SetGroupMessageReactionInput{GroupUin: 1}, true)
		}},
		{name: "SetGroupMessageReaction remove", command: 0x9082, subcommand: 2, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetGroupMessageReaction(ctx, d, SetGroupMessageReactionInput{GroupUin: 1}, false)
		}},
		{name: "SetGroupName", command: 0x89a, subcommand: 15, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetGroupName(ctx, d, SetGroupNameInput{GroupUin: 1})
		}},
		{name: "SetGroupRequest normal", command: 0x10c8, subcommand: 1, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetGroupRequest(ctx, d, SetGroupRequestInput{GroupUin: 1, Accept: 1}, false)
		}},
		{name: "SetGroupRequest filtered", command: 0x10c8, subcommand: 2, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetGroupRequest(ctx, d, SetGroupRequestInput{GroupUin: 1, Accept: 2}, true)
		}},
		{name: "SetGroupWholeMute", command: 0x89a, subcommand: 0, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetGroupWholeMute(ctx, d, SetGroupWholeMuteInput{GroupUin: 1})
		}},
		{name: "SetMemberAdmin", command: 0x1096, subcommand: 1, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetMemberAdmin(ctx, d, SetMemberAdminInput{GroupUin: 1})
		}},
		{name: "SetMemberCard", command: 0x8fc, subcommand: 3, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetMemberCard(ctx, d, SetMemberCardInput{GroupUin: 1})
		}},
		{name: "SetMemberMute", command: 0x1253, subcommand: 1, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetMemberMute(ctx, d, SetMemberMuteInput{GroupUin: 1})
		}},
		{name: "SetMemberTitle", command: 0x8fc, subcommand: 2, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallSetMemberTitle(ctx, d, SetMemberTitleInput{GroupUin: 1})
		}},
		{name: "QuitGroup", command: 0x1097, subcommand: 1, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallQuitGroup(ctx, d, QuitGroupInput{GroupUin: 1})
		}},
		{name: "KickMember", command: 0x8a0, subcommand: 1, invoke: func(ctx context.Context, d *service.Dispatcher) error {
			return CallKickMember(ctx, d, KickMemberInput{GroupUin: 1})
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sender := &fakeSender{responses: []system.SsoResponse{successfulOIDBResponse(t, test.command, test.subcommand, nil)}}
			dispatcher := newFakeDispatcher(sender)
			if err := test.invoke(context.Background(), dispatcher); err != nil {
				t.Fatalf("Call helper error = %v", err)
			}
			if len(sender.requests) != 1 {
				t.Fatalf("requests = %d, want 1", len(sender.requests))
			}
			requireRequest(t, sender.requests[0], service.OIDBCommand(test.command, test.subcommand), test.command, test.subcommand)
		})
	}
}

func TestCallSetGroupRequestDecisionMapping(t *testing.T) {
	for _, test := range []struct {
		name       string
		accept     bool
		wantAccept int32
	}{
		{name: "accept", accept: true, wantAccept: 1},
		{name: "reject", wantAccept: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := &fakeSender{responses: []system.SsoResponse{successfulOIDBResponse(t, 0x10c8, 1, nil)}}
			if err := CallSetGroupRequestDecision(context.Background(), newFakeDispatcher(sender), SetGroupRequestInput{
				GroupUin: 10, Sequence: 20, EventType: 1, Accept: 99,
			}, test.accept, false); err != nil {
				t.Fatal(err)
			}
			envelope := requireRequest(t, sender.requests[0], "OidbSvcTrpcTcp.0x10c8_1", 0x10c8, 1)
			body := decodeBody(t, acidifyschemas.OidbSetGroupRequestReqSchema, envelope.Body)
			if body["accept"] != test.wantAccept {
				t.Fatalf("accept = %#v, want %d", body["accept"], test.wantAccept)
			}
		})
	}
}

func TestBusinessAndTransportErrorsPropagate(t *testing.T) {
	t.Run("OIDB parse-service error", func(t *testing.T) {
		sender := &fakeSender{responses: []system.SsoResponse{oidbResponse(t, 0xfe5, 2, 42, "no privilege", nil)}}
		_, err := CallFetchGroups(context.Background(), newFakeDispatcher(sender))
		var oidbErr *service.OidbException
		if !errors.As(err, &oidbErr) || oidbErr.OidbCommand != 0xfe5 || oidbErr.OidbService != 2 || oidbErr.OidbResult != 42 || oidbErr.OidbErrorMsg != "no privilege" {
			t.Fatalf("error = %#v", err)
		}
	})

	t.Run("OIDB acknowledgement error", func(t *testing.T) {
		sender := &fakeSender{responses: []system.SsoResponse{oidbResponse(t, 0x89a, 15, 43, "denied", []byte{0xff})}}
		err := CallSetGroupName(context.Background(), newFakeDispatcher(sender), SetGroupNameInput{GroupUin: 1, GroupName: "x"})
		var oidbErr *service.OidbException
		if !errors.As(err, &oidbErr) || oidbErr.OidbService != 15 || oidbErr.OidbResult != 43 {
			t.Fatalf("error = %#v", err)
		}
	})

	t.Run("SSO error takes precedence", func(t *testing.T) {
		extra := "sso failed"
		sender := &fakeSender{responses: []system.SsoResponse{{RetCode: 100, Extra: &extra}}}
		err := CallQuitGroup(context.Background(), newFakeDispatcher(sender), QuitGroupInput{GroupUin: 1})
		var serviceErr *service.ServiceException
		if !errors.As(err, &serviceErr) || serviceErr.Cmd != "OidbSvcTrpcTcp.0x1097_1" || serviceErr.RetCode != 100 || serviceErr.Extra != extra {
			t.Fatalf("error = %#v", err)
		}
	})

	t.Run("transport error", func(t *testing.T) {
		transportErr := errors.New("offline")
		sender := &fakeSender{errors: []error{transportErr}}
		err := CallKickMember(context.Background(), newFakeDispatcher(sender), KickMemberInput{GroupUin: 1})
		if !errors.Is(err, transportErr) {
			t.Fatalf("error = %v, want transport error", err)
		}
	})

	t.Run("malformed inner response", func(t *testing.T) {
		sender := &fakeSender{responses: []system.SsoResponse{successfulOIDBResponse(t, 0xfe5, 2, []byte{0x12, 0x02, 0xaa})}}
		_, err := CallFetchGroups(context.Background(), newFakeDispatcher(sender))
		if err == nil {
			t.Fatal("malformed FetchGroups response returned nil error")
		}
		var oidbErr *service.OidbException
		if errors.As(err, &oidbErr) {
			t.Fatalf("decode failure became OIDB business error: %v", err)
		}
	})
}

func TestRawServicesDoNotApplyGroupOpsInputValidation(t *testing.T) {
	t.Run("empty reaction code", func(t *testing.T) {
		sender := &fakeSender{responses: []system.SsoResponse{successfulOIDBResponse(t, 0x9083, 1, nil)}}
		_, err := CallFetchGroupMessageReactionUsers(context.Background(), newFakeDispatcher(sender), FetchGroupMessageReactionUsersInput{GroupUin: 1, Type: 1})
		if err != nil || len(sender.requests) != 1 {
			t.Fatalf("error=%v requests=%d", err, len(sender.requests))
		}
	})

	for _, title := range []string{"1234567890123456789", "七个汉字头衔长"} {
		t.Run("title byte length "+title, func(t *testing.T) {
			sender := &fakeSender{responses: []system.SsoResponse{successfulOIDBResponse(t, 0x8fc, 2, nil)}}
			err := CallSetMemberTitle(context.Background(), newFakeDispatcher(sender), SetMemberTitleInput{GroupUin: 1, SpecialTitle: title})
			if err != nil || len(sender.requests) != 1 {
				t.Fatalf("error=%v requests=%d", err, len(sender.requests))
			}
		})
	}
}
