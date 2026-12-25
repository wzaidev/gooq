package snowpush

import (
	"strconv"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestSourceFixtureMsgType9FriendMessage(t *testing.T) {
	deps := fixtureDeps()
	event := fixtureEvent(t, deps, fixtureMessage(9, 0, wire.Message{
		"fromUin": uint32(222),
		"fromUid": "u_friend",
		"forward": wire.Message{"friendName": "Bob"},
	}, fixtureTextBody("forward fake"), nil)).(*FriendMessage)
	if event.Kind != "friend_message" || event.SelfUin != fixtureSelf || event.Time != fixtureTime {
		t.Fatalf("common fields = %#v", event.Common)
	}
	if event.SenderUin != 222 || event.SenderUid != "u_friend" || event.SenderNick != "Bob" || event.MsgId != 1 {
		t.Fatalf("friend event = %#v", event)
	}
	if len(event.Elements) != 1 || event.Elements[0].Text != "forward fake" {
		t.Fatalf("elements = %#v", event.Elements)
	}
}

func TestSourceFixtureMsgType85SelfJoined(t *testing.T) {
	deps := fixtureDeps()
	deps.Identity.(*fixtureIdentity).uids["u_admin"] = 555
	content := fixtureContent(t, schemas.NotifySelfJoinInGroupSchema, wire.Message{
		"groupUin": uint64(30003), "operatorUid": "u_admin",
	})
	event := fixtureEvent(t, deps, fixtureMessage(85, 0, nil, nil, content)).(*GroupMemberJoin)
	if event.Kind != "group_member_join" || event.GroupId != 30003 || event.UserUin != fixtureSelf || event.UserUid != "u_self" {
		t.Fatalf("self join = %#v", event)
	}
	if event.OperatorUin != 555 || event.OperatorUid != "u_admin" {
		t.Fatalf("operator = %#v", event)
	}
}

func TestSourceFixtureMsgType87Invite(t *testing.T) {
	deps := fixtureDeps()
	deps.Identity.(*fixtureIdentity).uids["u_inviter"] = 333
	content := fixtureContent(t, schemas.NotifyGroupInviteSchema, wire.Message{
		"groupUin": uint32(40004), "invitorUid": "u_inviter",
	})
	event := fixtureEvent(t, deps, fixtureMessage(87, 0, nil, nil, content)).(*GroupInvite)
	if event.Kind != "group_invite" || event.GroupId != 40004 || event.FromUin != 333 || event.InvitedUin != fixtureSelf {
		t.Fatalf("invite = %#v", event)
	}
	if event.SubType != "invite" || event.Flag != "invite:40004:u_inviter" {
		t.Fatalf("invite approval = %#v", event)
	}
}

func TestSourceFixtureMsgType141TempMessage(t *testing.T) {
	event := fixtureEvent(t, fixtureDeps(), fixtureMessage(141, 0, wire.Message{
		"fromUin": uint32(222),
		"grp":     wire.Message{"groupUin": uint32(200), "memberName": "Temp"},
		"forward": wire.Message{"tempGroupUin": uint32(300)},
	}, fixtureTextBody("temp"), nil)).(*TempMessage)
	if event.Kind != "temp_message" || event.GroupId != 300 || event.SenderNick != "Temp" || !event.SequenceAuthoritative {
		t.Fatalf("temp = %#v", event)
	}
}

func TestSourceFixtureEvent0x210PttTrans61(t *testing.T) {
	content := fixtureContent(t, schemas.PttTransPttTransPushSchema, wire.Message{
		"item": wire.Message{"msgId": uint64(987654321), "text": " recognised "},
	})
	event := fixtureEvent(t, fixtureDeps(), fixtureMessage(528, 61, nil, nil, content)).(*PttTransResult)
	if event.MsgId != 987654321 || event.Text != " recognised " || event.Time != fixtureTime {
		t.Fatalf("ptt = %#v", event)
	}
}

func TestSourceFixtureEvent0x210NewFriend179And226(t *testing.T) {
	for _, test := range []struct {
		subType int64
		uid     string
		fromUin int64
		wantUin int64
	}{
		{subType: 179, uid: "u_resolved", fromUin: 222, wantUin: 777},
		{subType: 226, uid: "u_unresolved", fromUin: 0, wantUin: 0},
	} {
		t.Run(strconv.FormatInt(test.subType, 10), func(t *testing.T) {
			deps := fixtureDeps()
			deps.Identity.(*fixtureIdentity).uids["u_resolved"] = 777
			content := fixtureContent(t, schemas.NotifyNewFriendSchema, wire.Message{
				"info": wire.Message{"uid": test.uid, "time": uint32(1700000123)},
			})
			event := fixtureEvent(t, deps, fixtureMessage(528, test.subType, wire.Message{"fromUin": uint32(test.fromUin)}, nil, content)).(*FriendAdd)
			if event.UserUin != test.wantUin || event.UserUid != test.uid || event.Time != 1700000123 || event.SelfUin != fixtureSelf {
				t.Fatalf("friend add = %#v", event)
			}
		})
	}
}

func TestSourceFixtureEvent0x210SelfRecall139UsesToUid(t *testing.T) {
	deps := fixtureDeps()
	identity := deps.Identity.(*fixtureIdentity)
	identity.uids["u_self"] = fixtureSelf
	identity.uids["u_peer"] = 222
	content := fixtureContent(t, schemas.NotifyFriendRecallSchema, wire.Message{
		"info": wire.Message{
			"fromUid": "u_self", "toUid": "u_peer", "clientSequence": uint32(91), "time": uint32(1700000222),
		},
	})
	event := fixtureEvent(t, deps, fixtureMessage(528, 139, nil, nil, content)).(*FriendRecall)
	if event.UserUid != "u_peer" || event.UserUin != 222 || !event.RecalledBySelf || event.ClientSeq != 91 || event.Time != 1700000222 {
		t.Fatalf("self recall = %#v", event)
	}
}

func TestSourceFixtureEvent0x210InputStatus277(t *testing.T) {
	deps := fixtureDeps()
	deps.Identity.(*fixtureIdentity).uids["u_typer"] = 234
	content := fixtureContent(t, schemas.NotifyInputStatusNotifySchema, wire.Message{
		"fromUid": "u_typer", "notifyItem": wire.Message{"eventType": uint32(3)},
	})
	event := fixtureEvent(t, deps, fixtureMessage(528, 277, nil, nil, content)).(*FriendInputStatus)
	if event.UserUin != 234 || event.UserUid != "u_typer" || event.EventType != 3 || event.StatusText != "对方正在讲话..." {
		t.Fatalf("input status = %#v", event)
	}
}

func TestSourceFixtureEvent0x210OnlineDevices349(t *testing.T) {
	content := fixtureContent(t, schemas.NotifyOnlineDeviceNotifySchema, wire.Message{
		"devices": []wire.Message{
			{"appId": uint32(1), "instanceId": uint32(9), "clientType": uint32(0x14702), "platform": uint32(2), "deviceName": "phone"},
			{"appId": uint32(2), "clientType": uint32(7), "deviceName": "duplicate phone"},
			{"appId": uint32(3), "clientType": uint32(1), "deviceName": "computer"},
			{"appId": uint32(4), "clientType": uint32(8), "deviceName": "pad"},
		},
	})
	event := fixtureEvent(t, fixtureDeps(), fixtureMessage(528, 349, nil, nil, content)).(*OnlineDevicesChanged)
	if len(event.Devices) != 3 || event.Devices[0].ClientType != 2 || event.Devices[0].DeviceKind != "phone" || event.Devices[1].DeviceKind != "computer" || event.Devices[2].DeviceKind != "pad" {
		t.Fatalf("devices = %#v", event.Devices)
	}
}

func TestSourceFixtureEvent0x210Remark364(t *testing.T) {
	content := fixtureContent(t, schemas.NotifyFriendRemarkChangedNotifySchema, wire.Message{
		"change": wire.Message{
			"target": wire.Message{"uid": "u_friend", "uin": uint64(222)},
			"remark": "new remark",
		},
	})
	message := fixtureMessage(528, 364, nil, nil, content)
	event := fixtureEvent(t, fixtureDeps(), message).(*FriendRemarkChanged)
	if event.UserUid != "u_friend" || event.UserUin != 222 || event.Remark != "new remark" || event.Time != fixtureTime {
		t.Fatalf("remark = %#v", event)
	}
	ctx, err := BuildContextFromMessage(message, fixtureSelf, fixtureDeps(), true)
	if err != nil {
		t.Fatal(err)
	}
	events, err := DecodeEvent0x210(ctx)
	if err != nil || len(events) != 0 {
		t.Fatalf("historical remark = %#v, %v", events, err)
	}
}

func TestSourceFixtureEvent0x210ProfileLikeInner203(t *testing.T) {
	content := fixtureContent(t, schemas.NotifyProfileLikeTipSchema, wire.Message{
		"subType": int32(203),
		"content": wire.Message{"msg": wire.Message{
			"time": int32(1700000333),
			"detail": wire.Message{
				"txt": "赞了我的资料卡12次", "uin": uint64(345), "nickname": "Liker",
			},
		}},
	})
	event := fixtureEvent(t, fixtureDeps(), fixtureMessage(528, 39, nil, nil, content)).(*FriendProfileLike)
	if event.OperatorUin != 345 || event.OperatorNick != "Liker" || event.Times != 12 || event.Time != 1700000333 {
		t.Fatalf("profile like = %#v", event)
	}
}

func TestSourceFixtureGroupMute0x2dc12(t *testing.T) {
	deps := fixtureDeps()
	identity := deps.Identity.(*fixtureIdentity)
	identity.uids["u_operator"] = 111
	identity.uids["u_target"] = 222
	content := fixtureContent(t, schemas.NotifyGroupMuteSchema, wire.Message{
		"groupUin": uint32(40004), "operatorUid": "u_operator",
		"data": wire.Message{
			"timestamp": uint32(1700000444),
			"state":     wire.Message{"targetUid": "u_target", "duration": uint32(0xffffffff)},
		},
	})
	event := fixtureEvent(t, deps, fixtureMessage(732, 12, nil, nil, content)).(*GroupMute)
	if event.Duration != 0x7fffffff || event.OperatorUin != 111 || event.UserUin != 222 || event.GroupId != 40004 || event.Time != 1700000444 {
		t.Fatalf("mute = %#v", event)
	}
}

func TestSourceFixtureGroupReaction0x2dc16Defaults(t *testing.T) {
	payload := fixtureContent(t, schemas.NotifyGroupReactNotifySchema, wire.Message{
		"groupUin": uint64(40004), "field13": uint32(35),
		"groupReactionData": wire.Message{"data": wire.Message{"data": wire.Message{
			"groupReactionTarget":      wire.Message{"seq": uint64(91)},
			"groupReactionDataContent": wire.Message{"code": "128077", "operatorUid": "u_reactor"},
		}}},
	})
	content := append(make([]byte, 7), payload...)
	event := fixtureEvent(t, fixtureDeps(), fixtureMessage(732, 16, nil, nil, content)).(*GroupMsgEmojiLike)
	if event.GroupId != 40004 || event.MsgSeq != 91 || event.EmojiId != "128077" || event.Count != 1 || !event.IsAdd || event.OperatorUid != "u_reactor" {
		t.Fatalf("reaction = %#v", event)
	}
}

func TestSourceFixtureGroupRecall0x2dc17UsesFirst(t *testing.T) {
	content := fixtureGroupNotify(t, wire.Message{
		"groupUin": uint32(40004), "operatorUid": "u_outer",
		"recall": wire.Message{
			"operatorUid": "u_operator",
			"recallMessages": []wire.Message{
				{"sequence": uint32(10), "time": uint32(1700000555), "authorUid": "u_first"},
				{"sequence": uint32(99), "time": uint32(1700000999), "authorUid": "u_second"},
			},
		},
	})
	event := fixtureEvent(t, fixtureDeps(), fixtureMessage(732, 17, nil, nil, content)).(*GroupRecall)
	if event.MsgSeq != 10 || event.AuthorUid != "u_first" || event.Time != 1700000555 || event.OperatorUid != "u_operator" {
		t.Fatalf("recall = %#v", event)
	}
}
