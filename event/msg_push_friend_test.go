package event

import (
	"context"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/message"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestMsgPushFriendRequestDirectAndExtractedVia(t *testing.T) {
	transformer := NewMsgPushTransformer(MsgPushOptions{})
	direct := mustEventWire(t, schemas.MessageExtraFriendRequestSchema, wire.Message{
		"body": wire.Message{"fromUid": "u_friend", "message": "hello", "via": "contact"},
	})
	events, err := transformer.Parse(context.Background(), testPush(t, msgPushEvent0x210, 35, direct))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	request := events[0].(FriendRequestEvent)
	if request.InitiatorUIN != 10001 || request.InitiatorUID != "u_friend" || request.Comment != "hello" || request.Via != "contact" {
		t.Fatalf("direct request = %+v", request)
	}

	fallback := mustEventWire(t, schemas.MessageExtraFriendRequestSchema, wire.Message{
		"body": wire.Message{
			"fromUid": "u_friend", "message": "again",
			wire.UnknownKey: []wire.UnknownField{{Number: 5, Wire: 2, Value: []byte("search")}},
		},
	})
	events, err = transformer.Parse(context.Background(), testPush(t, msgPushEvent0x210, 35, fallback))
	if err != nil || len(events) != 1 || events[0].(FriendRequestEvent).Via != "search" {
		t.Fatalf("fallback request = %#v, err = %v", events, err)
	}
}

func TestMsgPushFriendNudge(t *testing.T) {
	resolver := &fakeIdentityResolver{uidByUIN: map[int64]string{10001: "u_sender"}}
	content := mustEventWire(t, schemas.MessageExtraGeneralGrayTipSchema, wire.Message{
		"bizType": int32(12),
		"templateParams": []wire.Message{
			{"key": "uin_str1", "value": "20002"},
			{"key": "uin_str2", "value": "10001"},
			{"key": "alt_str1", "value": "poked"},
			{"key": "suffix_str", "value": "suffix"},
			{"key": "action_img_url", "value": "https://img.test/action"},
		},
	})
	events, err := NewMsgPushTransformer(MsgPushOptions{SelfUIN: 20002, IdentityResolver: resolver}).Parse(context.Background(), testPush(t, msgPushEvent0x210, 290, content))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	nudge := events[0].(FriendNudgeEvent)
	if nudge.UserUIN != 10001 || nudge.UserUID != "u_sender" || !nudge.IsSelfSend || nudge.IsSelfReceive || nudge.DisplayAction != "poked" || nudge.DisplaySuffix != "suffix" || nudge.DisplayActionImgURL != "https://img.test/action" {
		t.Fatalf("nudge = %+v", nudge)
	}

	wrongBiz := mustEventWire(t, schemas.MessageExtraGeneralGrayTipSchema, wire.Message{"bizType": int32(13)})
	events, err = NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushEvent0x210, 290, wrongBiz))
	if err != nil || events != nil {
		t.Fatalf("wrong biz = %#v, %v", events, err)
	}
}

func TestMsgPushFriendRecallSubtypes(t *testing.T) {
	resolver := &fakeIdentityResolver{uinByUID: map[string]int64{"u_from": 111, "u_to": 222}}
	content := mustEventWire(t, schemas.MessageExtraFriendRecallSchema, wire.Message{
		"body": wire.Message{
			"fromUid": "u_from", "toUid": "u_to", "sequence": int32(7654),
			"tipInfo": wire.Message{"tip": "recalled"},
		},
	})
	for _, subType := range []int32{138, 139} {
		events, err := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver}).Parse(context.Background(), testPush(t, msgPushEvent0x210, subType, content))
		if err != nil || len(events) != 1 {
			t.Fatalf("subtype %d: events = %#v, err = %v", subType, events, err)
		}
		recall := events[0].(MessageRecallEvent)
		if recall.Scene != message.MessageSceneFriend || recall.PeerUIN != 111 || recall.MessageSeq != 7654 || recall.SenderUIN != 111 || recall.SenderUID != "u_from" || recall.OperatorUIN != 111 || recall.OperatorUID != "u_from" || recall.DisplaySuffix != "recalled" {
			t.Fatalf("subtype %d recall = %+v", subType, recall)
		}
	}
}

func testExtSnsFlag(t *testing.T, key int32, uid string, groupUIN *int64, timestamp []byte) []byte {
	t.Helper()
	configBody := wire.Message{
		"uid": uid, "result": int32(0),
		"infos": []wire.Message{{"extSnsFlagKey": key, "value": timestamp}},
	}
	if groupUIN != nil {
		configBody["groupUin"] = *groupUIN
	}
	return mustEventWire(t, schemas.MessageExtraExtSnsFlagChangeSchema, wire.Message{
		"bodies": []wire.Message{{"type": int32(1), "configuration": wire.Message{"bodies": []wire.Message{configBody}}}},
	})
}

func TestMsgPushPinAndDoNotDisturbChanges(t *testing.T) {
	groupUIN := int64(30003)
	resolver := &fakeIdentityResolver{uinByUID: map[string]int64{"u_friend": 444}}
	cache := &fakeEventCache{}
	transformer := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver, Cache: cache})

	events, err := transformer.Parse(context.Background(), testPush(t, msgPushEvent0x210, 39, testExtSnsFlag(t, 13569, "", &groupUIN, []byte{1})))
	if err != nil || len(events) != 1 {
		t.Fatalf("group pin = %#v, %v", events, err)
	}
	groupPin := events[0].(PinChangedEvent)
	if groupPin.Scene != message.MessageSceneGroup || groupPin.PeerUIN != groupUIN || !groupPin.IsPinned {
		t.Fatalf("group pin = %+v", groupPin)
	}

	events, err = transformer.Parse(context.Background(), testPush(t, msgPushEvent0x210, 39, testExtSnsFlag(t, 13578, "u_friend", nil, nil)))
	if err != nil || len(events) != 1 {
		t.Fatalf("friend pin = %#v, %v", events, err)
	}
	friendPin := events[0].(PinChangedEvent)
	if friendPin.Scene != message.MessageSceneFriend || friendPin.PeerUIN != 444 || friendPin.IsPinned {
		t.Fatalf("friend pin = %+v", friendPin)
	}

	events, err = transformer.Parse(context.Background(), testPush(t, msgPushEvent0x210, 39, testExtSnsFlag(t, 13579, "u_friend", nil, []byte{1})))
	if err != nil || len(events) != 1 {
		t.Fatalf("DND = %#v, %v", events, err)
	}
	dnd := events[0].(FriendDoNotDisturbChangeEvent)
	if dnd.UserUIN != 444 || dnd.UserUID != "u_friend" || !dnd.IsDoNotDisturb || len(cache.friendPatches) != 1 || cache.friendUINs[0] != 444 || cache.friendPatches[0].IsDoNotDisturb == nil || !*cache.friendPatches[0].IsDoNotDisturb {
		t.Fatalf("DND = %+v cache = %#v", dnd, cache.friendPatches)
	}
}

func TestMsgPushPinLookupFailureAndUnknownFlagAreIgnored(t *testing.T) {
	resolver := &fakeIdentityResolver{err: errors.New("offline")}
	transformer := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver})
	for _, key := range []int32{13578, 13579} {
		events, err := transformer.Parse(context.Background(), testPush(t, msgPushEvent0x210, 39, testExtSnsFlag(t, key, "u_friend", nil, []byte{1})))
		if err != nil || events != nil {
			t.Fatalf("key %d = %#v, %v", key, events, err)
		}
	}
	events, err := transformer.Parse(context.Background(), testPush(t, msgPushEvent0x210, 39, testExtSnsFlag(t, 1, "", nil, nil)))
	if err != nil || events != nil {
		t.Fatalf("unknown flag = %#v, %v", events, err)
	}
}

func TestMsgPushUnknownEmptyAndMalformedBranches(t *testing.T) {
	transformer := NewMsgPushTransformer(MsgPushOptions{})
	for _, test := range []struct {
		name     string
		pushType int32
		subType  int32
	}{
		{name: "unknown push", pushType: 9999},
		{name: "temporary chat is not dispatched", pushType: 141},
		{name: "direct invitation push is not dispatched", pushType: 87},
		{name: "unknown 0x210 subtype", pushType: msgPushEvent0x210, subType: 999},
		{name: "unknown 0x2dc subtype", pushType: msgPushEvent0x2DC, subType: 999},
	} {
		t.Run(test.name, func(t *testing.T) {
			events, err := transformer.Parse(context.Background(), testPush(t, test.pushType, test.subType, []byte{0xff}))
			if err != nil || events != nil {
				t.Fatalf("events = %#v, err = %v", events, err)
			}
		})
	}

	events, err := transformer.Parse(context.Background(), testPush(t, msgPushGroupJoinRequest, 0, nil))
	if err != nil || events != nil {
		t.Fatalf("empty known content = %#v, %v", events, err)
	}
	if _, err := transformer.Parse(context.Background(), []byte{0x0a, 0x05, 0x00}); err == nil {
		t.Fatal("malformed PushMsg was accepted")
	}
	if _, err := transformer.Parse(context.Background(), testPush(t, msgPushGroupJoinRequest, 0, []byte{0x0a, 0x05, 0x00})); err == nil {
		t.Fatal("malformed GroupJoinRequest was accepted")
	}
}

func TestMsgPushRequiredDependencyErrors(t *testing.T) {
	join := mustEventWire(t, schemas.MessageExtraGroupJoinRequestSchema, wire.Message{"groupUin": int64(1), "memberUid": "u"})
	if _, err := NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushGroupJoinRequest, 0, join)); !errors.Is(err, ErrMsgPushIdentityResolverRequired) {
		t.Fatalf("missing resolver error = %v", err)
	}
	resolver := &fakeIdentityResolver{uinByUID: map[string]int64{"u": 1}}
	if _, err := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver}).Parse(context.Background(), testPush(t, msgPushGroupJoinRequest, 0, join)); !errors.Is(err, ErrMsgPushNotificationsRequired) {
		t.Fatalf("missing notifications error = %v", err)
	}
}
