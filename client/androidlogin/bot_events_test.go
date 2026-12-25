package androidlogin

import (
	"context"
	"testing"

	"github.com/wzaidev/gooq/entity"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/message"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func mustAndroidEventWire(t *testing.T, schema *wire.Schema, value wire.Message) []byte {
	t.Helper()
	encoded, err := wire.Marshal(schema, value)
	if err != nil {
		t.Fatalf("wire.Marshal(%s): %v", schema.Name, err)
	}
	return encoded
}

func androidEventPush(t *testing.T, messageType, subType int32, msgContent []byte) []byte {
	t.Helper()
	return mustAndroidEventWire(t, schemas.MessagePushMsgSchema, wire.Message{"message": wire.Message{
		"routingHead": wire.Message{
			"fromUin": int64(10001), "fromUid": "u_sender", "toUin": int64(20002), "toUid": "u_peer",
			"group": wire.Message{"groupCode": int64(30003)},
		},
		"contentHead": wire.Message{
			"type": messageType, "subType": subType, "sequence": int64(101), "clientSequence": int64(202),
			"time": int64(1700000000), "random": int32(-55), "msgUid": int64(900000000001),
		},
		"messageBody": wire.Message{"msgContent": msgContent},
	}})
}

func parseAndroidEvent(bot *AndroidBot, payload []byte) ([]event.Event, error) {
	return bot.Events().Parse(context.Background(), system.SsoResponse{
		Command: event.CommandMsgPush, Response: payload,
	})
}

func TestAndroidEventsReadColdLoginIdentityAndRefreshedFaces(t *testing.T) {
	harness := newLoginHarness(t)
	harness.client.Session.UIN = 0
	bot := newAndroidBot(harness.client, nil)
	commonMessage := wire.Message{
		"routingHead": wire.Message{
			"fromUin": int64(70001), "fromUid": "u_self", "toUin": int64(70002), "toUid": "u_peer",
		},
		"contentHead": wire.Message{
			"type": int32(166), "sequence": int64(101), "clientSequence": int64(202),
			"time": int64(1700000000), "random": int32(-55), "msgUid": int64(900000000001),
		},
		"messageBody": wire.Message{"richText": wire.Message{"elems": []wire.Message{
			{"face": wire.Message{"index": int32(14)}},
		}}},
	}
	payload := mustAndroidEventWire(t, schemas.MessagePushMsgSchema, wire.Message{"message": commonMessage})
	parse := func() *message.BotIncomingMessage {
		t.Helper()
		events, err := parseAndroidEvent(bot, payload)
		if err != nil || len(events) != 1 {
			t.Fatalf("events = %#v, err = %v", events, err)
		}
		return events[0].(event.MessageReceiveEvent).Message
	}

	initial := parse()
	if initial.PeerUIN != 70001 || initial.Segments[0].(*message.IncomingFace).Summary != "[表情]" {
		t.Fatalf("initial message = %+v, segments = %#v", initial, initial.Segments)
	}

	bot.sessionMu.Lock()
	bot.Session.UIN = 70001
	bot.sessionMu.Unlock()
	bot.faceMu.Lock()
	bot.faceDetails = map[string]systemservice.BotFaceDetail{"14": {QDes: "/微笑"}}
	bot.faceMu.Unlock()
	refreshed := parse()
	face := refreshed.Segments[0].(*message.IncomingFace)
	if refreshed.PeerUIN != 70002 || face.Summary != "[微笑]" {
		t.Fatalf("refreshed message = %+v, face = %+v", refreshed, face)
	}
}

type androidEventGroupLoads struct {
	groups  int
	members int
}

func installAndroidEventGroupCache(bot *AndroidBot, memberCount int32, loads *androidEventGroupLoads) {
	bot.groupCache = entity.NewCache(func(context.Context) ([]entity.Pair[int64, groupservice.GroupData], error) {
		loads.groups++
		return []entity.Pair[int64, groupservice.GroupData]{{
			Key: 30003, Data: groupservice.GroupData{Uin: 30003, MemberCount: memberCount},
		}}, nil
	}, func(data groupservice.GroupData) *entity.Group {
		return entity.NewGroup(data, func(context.Context) ([]entity.Pair[int64, groupservice.GroupMemberData], error) {
			loads.members++
			return []entity.Pair[int64, groupservice.GroupMemberData]{
				{Key: 999, Data: groupservice.GroupMemberData{Uin: 999, Uid: "u_owner", Role: groupservice.GroupMemberRoleOwner}},
				{Key: 444, Data: groupservice.GroupMemberData{Uin: 444, Uid: "u_target", Role: groupservice.GroupMemberRoleMember}},
				{Key: 111, Data: groupservice.GroupMemberData{Uin: 111, Uid: "u_member", Role: groupservice.GroupMemberRoleMember}},
			}, nil
		}, nil)
	}, func(group *entity.Group, data groupservice.GroupData) {
		group.UpdateBinding(data)
	}, nil)
}

func TestAndroidEventsLoadColdGroups(t *testing.T) {
	t.Run("admin change", func(t *testing.T) {
		bot := newAndroidBot(newLoginHarness(t).client, nil)
		loads := &androidEventGroupLoads{}
		installAndroidEventGroupCache(bot, 5, loads)
		bot.cacheIdentity(444, "u_target")
		content := mustAndroidEventWire(t, schemas.MessageExtraGroupAdminChangeSchema, wire.Message{
			"groupUin": int64(30003), "body": wire.Message{"set": wire.Message{"targetUid": "u_target"}},
		})
		events, err := parseAndroidEvent(bot, androidEventPush(t, 44, 0, content))
		if err != nil || len(events) != 1 {
			t.Fatalf("events = %#v, err = %v", events, err)
		}
		change := events[0].(event.GroupAdminChangeEvent)
		if change.OperatorUIN != 999 || change.OperatorUID != "u_owner" || change.UserUIN != 444 || !change.IsSet {
			t.Fatalf("admin change = %+v", change)
		}
		group, ok := bot.CachedGroup(30003)
		if !ok {
			t.Fatal("loaded group is not cached")
		}
		member, memberOK := group.Members.GetCached(444)
		if !memberOK || member.Data().Role != groupservice.GroupMemberRoleAdmin {
			t.Fatalf("cached target = %#v, group found = %v, member found = %v", member, ok, memberOK)
		}
		if loads.groups != 1 || loads.members != 1 {
			t.Fatalf("loads = %+v", loads)
		}
	})

	for _, test := range []struct {
		name       string
		pushType   int32
		changeType int32
		wantCount  int32
	}{
		{name: "member increase", pushType: 33, changeType: 130, wantCount: 6},
		{name: "member decrease", pushType: 34, changeType: 128, wantCount: 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			bot := newAndroidBot(newLoginHarness(t).client, nil)
			loads := &androidEventGroupLoads{}
			installAndroidEventGroupCache(bot, 5, loads)
			bot.cacheIdentity(111, "u_member")
			bot.cacheIdentity(555, "u_operator")
			operatorInfo := []byte("u_operator")
			if test.pushType == 34 {
				operatorInfo = mustAndroidEventWire(t, schemas.MessageExtraGroupMemberChangeOperatorInfoSchema, wire.Message{
					"body": wire.Message{"uid": "u_operator"},
				})
			}
			content := mustAndroidEventWire(t, schemas.MessageExtraGroupMemberChangeSchema, wire.Message{
				"groupUin": int64(30003), "memberUid": "u_member", "type": test.changeType, "operatorInfo": operatorInfo,
			})
			events, err := parseAndroidEvent(bot, androidEventPush(t, test.pushType, 0, content))
			if err != nil || len(events) != 1 {
				t.Fatalf("events = %#v, err = %v", events, err)
			}
			group, ok := bot.CachedGroup(30003)
			if !ok || group.Data().MemberCount != test.wantCount {
				t.Fatalf("group = %#v, found = %v", group, ok)
			}
			if loads.groups != 1 || loads.members != 1 {
				t.Fatalf("loads = %+v", loads)
			}
		})
	}
}
