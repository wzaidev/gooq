package event

import (
	"context"
	"reflect"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	"github.com/wzaidev/gooq/wire"
)

func TestMsgPushGroupJoinRequestFindsPendingFilteredNotification(t *testing.T) {
	resolver := &fakeIdentityResolver{uinByUID: map[string]int64{"u_member": 111}}
	notifications := &fakeNotificationService{
		normal: []groupservice.GroupNotification{{
			NotifyType: 1, RequestState: int32(groupservice.RequestStateAccepted), Sequence: 1,
			Group: groupservice.GroupNotificationGroup{GroupUin: 30003}, User1: groupservice.GroupNotificationUser{Uid: "u_member"},
		}},
		filtered: []groupservice.GroupNotification{{
			NotifyType: 1, RequestState: int32(groupservice.RequestStatePending), Sequence: 987,
			Group: groupservice.GroupNotificationGroup{GroupUin: 30003}, User1: groupservice.GroupNotificationUser{Uid: "u_member"}, Comment: "please",
		}},
	}
	transformer := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver, Notifications: notifications})
	content := mustEventWire(t, schemas.MessageExtraGroupJoinRequestSchema, wire.Message{"groupUin": int64(30003), "memberUid": "u_member"})
	events, err := transformer.Parse(context.Background(), testPush(t, msgPushGroupJoinRequest, 0, content))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	request := events[0].(GroupJoinRequestEvent)
	if request.GroupUIN != 30003 || request.NotificationSeq != 987 || !request.IsFiltered || request.InitiatorUIN != 111 || request.InitiatorUID != "u_member" || request.Comment != "please" {
		t.Fatalf("join request = %+v", request)
	}
	if !reflect.DeepEqual(notifications.calls, []bool{false, true}) {
		t.Fatalf("notification calls = %#v", notifications.calls)
	}

	notifications.filtered = nil
	events, err = transformer.Parse(context.Background(), testPush(t, msgPushGroupJoinRequest, 0, content))
	if err != nil || events != nil {
		t.Fatalf("unmatched join request = %#v, %v", events, err)
	}
}

func TestMsgPushGroupInvitedJoinRequest(t *testing.T) {
	resolver := &fakeIdentityResolver{uinByUID: map[string]int64{"u_target": 222, "u_invitor": 333}}
	notifications := &fakeNotificationService{normal: []groupservice.GroupNotification{{
		NotifyType: 22, RequestState: int32(groupservice.RequestStatePending), Sequence: 654,
		Group: groupservice.GroupNotificationGroup{GroupUin: 30003},
		User1: groupservice.GroupNotificationUser{Uid: "u_target"},
		User2: &groupservice.GroupNotificationUser{Uid: "u_invitor"},
	}}}
	content := mustEventWire(t, schemas.MessageExtraGroupInvitedJoinRequestSchema, wire.Message{
		"command": int32(87), "info": wire.Message{"inner": wire.Message{
			"groupUin": int64(30003), "targetUid": "u_target", "invitorUid": "u_invitor",
		}},
	})
	transformer := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver, Notifications: notifications})
	events, err := transformer.Parse(context.Background(), testPush(t, msgPushGroupInvitedJoinRequest, 0, content))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	request := events[0].(GroupInvitedJoinRequestEvent)
	if request.GroupUIN != 30003 || request.NotificationSeq != 654 || request.InitiatorUIN != 333 || request.InitiatorUID != "u_invitor" || request.TargetUserUIN != 222 || request.TargetUserUID != "u_target" {
		t.Fatalf("invited request = %+v", request)
	}

	wrongCommand := mustEventWire(t, schemas.MessageExtraGroupInvitedJoinRequestSchema, wire.Message{"command": int32(86)})
	events, err = transformer.Parse(context.Background(), testPush(t, msgPushGroupInvitedJoinRequest, 0, wrongCommand))
	if err != nil || events != nil {
		t.Fatalf("wrong command = %#v, %v", events, err)
	}
	missingInner := mustEventWire(t, schemas.MessageExtraGroupInvitedJoinRequestSchema, wire.Message{"command": int32(87), "info": wire.Message{}})
	events, err = transformer.Parse(context.Background(), testPush(t, msgPushGroupInvitedJoinRequest, 0, missingInner))
	if err != nil || events != nil {
		t.Fatalf("missing inner = %#v, %v", events, err)
	}
}

func TestMsgPushGroupAdminSetAndUnset(t *testing.T) {
	for _, test := range []struct {
		name     string
		body     wire.Message
		wantRole groupservice.GroupMemberRole
		isSet    bool
	}{
		{name: "set", body: wire.Message{"set": wire.Message{"targetUid": "u_target"}}, wantRole: groupservice.GroupMemberRoleAdmin, isSet: true},
		{name: "unset", body: wire.Message{"unset": wire.Message{"targetUid": "u_target"}}, wantRole: groupservice.GroupMemberRoleMember},
	} {
		t.Run(test.name, func(t *testing.T) {
			cache := &fakeEventCache{groupFound: true, group: MsgPushGroup{
				Data:  groupservice.GroupData{Uin: 30003},
				Owner: &groupservice.GroupMemberData{Uin: 999, Uid: "u_owner"},
			}}
			resolver := &fakeIdentityResolver{uinByUID: map[string]int64{"u_target": 444}}
			content := mustEventWire(t, schemas.MessageExtraGroupAdminChangeSchema, wire.Message{"groupUin": int64(30003), "body": test.body})
			events, err := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver, Cache: cache}).Parse(context.Background(), testPush(t, msgPushGroupAdminChange, 0, content))
			if err != nil || len(events) != 1 {
				t.Fatalf("events = %#v, err = %v", events, err)
			}
			change := events[0].(GroupAdminChangeEvent)
			if change.GroupUIN != 30003 || change.UserUIN != 444 || change.UserUID != "u_target" || change.OperatorUIN != 999 || change.OperatorUID != "u_owner" || change.IsSet != test.isSet {
				t.Fatalf("admin change = %+v", change)
			}
			if !reflect.DeepEqual(cache.ensureCalls, []int64{30003}) || len(cache.memberPatches) != 1 || *cache.memberPatches[0].patch.Role != test.wantRole {
				t.Fatalf("cache effects = ensure %#v patches %#v", cache.ensureCalls, cache.memberPatches)
			}
		})
	}

	content := mustEventWire(t, schemas.MessageExtraGroupAdminChangeSchema, wire.Message{"groupUin": int64(30003), "body": wire.Message{"set": wire.Message{"targetUid": "u_target"}}})
	events, err := NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushGroupAdminChange, 0, content))
	if err != nil || events != nil {
		t.Fatalf("absent group = %#v, %v", events, err)
	}
}

func TestMsgPushGroupMemberIncreaseVariantsAndUnknownType(t *testing.T) {
	for _, test := range []struct {
		changeType int32
		wantEvents int
		invited    bool
	}{
		{changeType: 130, wantEvents: 1},
		{changeType: 131, wantEvents: 1, invited: true},
		{changeType: 999, wantEvents: 0},
	} {
		cache := &fakeEventCache{groupFound: true, group: MsgPushGroup{Data: groupservice.GroupData{MemberCount: 5}}}
		resolver := &fakeIdentityResolver{uinByUID: map[string]int64{"u_member": 111, "u_operator": 555}}
		content := mustEventWire(t, schemas.MessageExtraGroupMemberChangeSchema, wire.Message{
			"groupUin": int64(30003), "memberUid": "u_member", "type": test.changeType, "operatorInfo": []byte("u_operator"),
		})
		events, err := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver, Cache: cache}).Parse(context.Background(), testPush(t, msgPushGroupMemberIncrease, 0, content))
		if err != nil || len(events) != test.wantEvents {
			t.Fatalf("type %d: events = %#v, err = %v", test.changeType, events, err)
		}
		if cache.group.Data.MemberCount != 6 || !reflect.DeepEqual(cache.refreshCalls, []int64{30003}) {
			t.Fatalf("type %d cache = %+v, refreshes %#v", test.changeType, cache.group, cache.refreshCalls)
		}
		if test.wantEvents == 0 {
			continue
		}
		increase := events[0].(GroupMemberIncreaseEvent)
		if increase.UserUIN != 111 || increase.UserUID != "u_member" {
			t.Fatalf("increase = %+v", increase)
		}
		if test.invited {
			if increase.OperatorUIN != nil || increase.OperatorUID != nil || increase.InvitorUIN == nil || *increase.InvitorUIN != 555 || increase.InvitorUID == nil || *increase.InvitorUID != "u_operator" {
				t.Fatalf("invited increase = %+v", increase)
			}
		} else if increase.OperatorUIN == nil || *increase.OperatorUIN != 555 || increase.OperatorUID == nil || *increase.OperatorUID != "u_operator" || increase.InvitorUIN != nil || increase.InvitorUID != nil {
			t.Fatalf("approved increase = %+v", increase)
		}
	}
}

func TestMsgPushGroupMemberDecreaseAndDisband(t *testing.T) {
	operatorInfo := mustEventWire(t, schemas.MessageExtraGroupMemberChangeOperatorInfoSchema, wire.Message{
		"body": wire.Message{"uid": "u_operator"},
	})
	for _, test := range []struct {
		name       string
		changeType int32
		operator   []byte
		disband    bool
	}{
		{name: "kick", changeType: 128, operator: operatorInfo},
		{name: "disband", changeType: 129, operator: operatorInfo, disband: true},
		{name: "type 129 without operator is decrease", changeType: 129},
	} {
		t.Run(test.name, func(t *testing.T) {
			cache := &fakeEventCache{groupFound: true, group: MsgPushGroup{Data: groupservice.GroupData{MemberCount: 5}}}
			resolver := &fakeIdentityResolver{uinByUID: map[string]int64{"u_member": 111, "u_operator": 555}}
			message := wire.Message{"groupUin": int64(30003), "memberUid": "u_member", "type": test.changeType}
			if test.operator != nil {
				message["operatorInfo"] = test.operator
			}
			content := mustEventWire(t, schemas.MessageExtraGroupMemberChangeSchema, message)
			events, err := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver, Cache: cache}).Parse(context.Background(), testPush(t, msgPushGroupMemberDecrease, 0, content))
			if err != nil || len(events) != 1 {
				t.Fatalf("events = %#v, err = %v", events, err)
			}
			if cache.group.Data.MemberCount != 4 || !reflect.DeepEqual(cache.refreshCalls, []int64{30003}) {
				t.Fatalf("cache = %+v refreshes %#v", cache.group, cache.refreshCalls)
			}
			if test.disband {
				disband := events[0].(GroupDisbandEvent)
				if disband.OperatorUIN != 555 || disband.OperatorUID != "u_operator" || cache.refreshGroups != 1 {
					t.Fatalf("disband = %+v, group refreshes %d", disband, cache.refreshGroups)
				}
				return
			}
			decrease := events[0].(GroupMemberDecreaseEvent)
			if decrease.UserUIN != 111 || decrease.UserUID != "u_member" || cache.refreshGroups != 0 {
				t.Fatalf("decrease = %+v", decrease)
			}
			if test.operator == nil {
				if decrease.OperatorUIN != nil || decrease.OperatorUID != nil {
					t.Fatalf("operator = %+v", decrease)
				}
			} else if decrease.OperatorUIN == nil || *decrease.OperatorUIN != 555 || decrease.OperatorUID == nil || *decrease.OperatorUID != "u_operator" {
				t.Fatalf("operator = %+v", decrease)
			}
		})
	}
}
