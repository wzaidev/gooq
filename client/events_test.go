package client

import (
	"context"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/entity"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/message"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func mustPCEventWire(t *testing.T, schema *wire.Schema, value wire.Message) []byte {
	t.Helper()
	encoded, err := wire.Marshal(schema, value)
	if err != nil {
		t.Fatalf("wire.Marshal(%s): %v", schema.Name, err)
	}
	return encoded
}

func pcEventPush(t *testing.T, messageType, subType int32, msgContent []byte) []byte {
	t.Helper()
	return mustPCEventWire(t, schemas.MessagePushMsgSchema, wire.Message{"message": wire.Message{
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

func parsePCEvent(client *PCClient, payload []byte) ([]event.Event, error) {
	return client.Events().Parse(context.Background(), system.SsoResponse{
		Command: event.CommandMsgPush, Response: payload,
	})
}

func newPCEventTestClient(t *testing.T) *PCClient {
	t.Helper()
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewPC(context.Background(), common.AppInfoLinux, session, nil, PCOptions{AllowUnsignedCompatibility: true})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestPCEventsReadColdLoginIdentityAndRefreshedFaces(t *testing.T) {
	client := newPCEventTestClient(t)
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
	payload := mustPCEventWire(t, schemas.MessagePushMsgSchema, wire.Message{"message": commonMessage})
	parse := func() *message.BotIncomingMessage {
		t.Helper()
		events, err := parsePCEvent(client, payload)
		if err != nil || len(events) != 1 {
			t.Fatalf("events = %#v, err = %v", events, err)
		}
		return events[0].(event.MessageReceiveEvent).Message
	}

	initial := parse()
	if initial.PeerUIN != 70001 || initial.Segments[0].(*message.IncomingFace).Summary != "[表情]" {
		t.Fatalf("initial message = %+v, segments = %#v", initial, initial.Segments)
	}

	// Simulate the session update and face-map replacement after cold QR login.
	client.Session.UIN = 70001
	client.faceMu.Lock()
	client.faceDetails = map[string]systemservice.BotFaceDetail{"14": {QDes: "/微笑"}}
	client.faceMu.Unlock()
	refreshed := parse()
	face := refreshed.Segments[0].(*message.IncomingFace)
	if refreshed.PeerUIN != 70002 || face.Summary != "[微笑]" {
		t.Fatalf("refreshed message = %+v, face = %+v", refreshed, face)
	}
}

type pcEventGroupLoads struct {
	groups  int
	members int
}

func installPCEventGroupCache(client *PCClient, memberCount int32, loads *pcEventGroupLoads) {
	client.groupCache = entity.NewCache(func(context.Context) ([]entity.Pair[int64, groupservice.GroupData], error) {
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

func TestPCEventsLoadColdGroups(t *testing.T) {
	t.Run("admin change", func(t *testing.T) {
		client := newPCEventTestClient(t)
		loads := &pcEventGroupLoads{}
		installPCEventGroupCache(client, 5, loads)
		client.cacheIdentity(444, "u_target")
		content := mustPCEventWire(t, schemas.MessageExtraGroupAdminChangeSchema, wire.Message{
			"groupUin": int64(30003), "body": wire.Message{"set": wire.Message{"targetUid": "u_target"}},
		})
		events, err := parsePCEvent(client, pcEventPush(t, 44, 0, content))
		if err != nil || len(events) != 1 {
			t.Fatalf("events = %#v, err = %v", events, err)
		}
		change := events[0].(event.GroupAdminChangeEvent)
		if change.OperatorUIN != 999 || change.OperatorUID != "u_owner" || change.UserUIN != 444 || !change.IsSet {
			t.Fatalf("admin change = %+v", change)
		}
		group, ok := client.CachedGroup(30003)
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
			client := newPCEventTestClient(t)
			loads := &pcEventGroupLoads{}
			installPCEventGroupCache(client, 5, loads)
			client.cacheIdentity(111, "u_member")
			client.cacheIdentity(555, "u_operator")
			operatorInfo := []byte("u_operator")
			if test.pushType == 34 {
				operatorInfo = mustPCEventWire(t, schemas.MessageExtraGroupMemberChangeOperatorInfoSchema, wire.Message{
					"body": wire.Message{"uid": "u_operator"},
				})
			}
			content := mustPCEventWire(t, schemas.MessageExtraGroupMemberChangeSchema, wire.Message{
				"groupUin": int64(30003), "memberUid": "u_member", "type": test.changeType, "operatorInfo": operatorInfo,
			})
			events, err := parsePCEvent(client, pcEventPush(t, test.pushType, 0, content))
			if err != nil || len(events) != 1 {
				t.Fatalf("events = %#v, err = %v", events, err)
			}
			group, ok := client.CachedGroup(30003)
			if !ok || group.Data().MemberCount != test.wantCount {
				t.Fatalf("group = %#v, found = %v", group, ok)
			}
			if loads.groups != 1 || loads.members != 1 {
				t.Fatalf("loads = %+v", loads)
			}
		})
	}
}

func TestPCEventCachePreservesLoaderErrorSemantics(t *testing.T) {
	client := newPCEventTestClient(t)
	loadErr := errors.New("groups unavailable")
	var reported error
	client.groupCache = entity.NewCache(func(ctx context.Context) ([]entity.Pair[int64, groupservice.GroupData], error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, loadErr
	}, func(data groupservice.GroupData) *entity.Group {
		return entity.NewGroup(data, nil, nil)
	}, nil, func(err error) { reported = err })
	cache := pcEventCache{client: client}
	if _, found, err := cache.CachedGroup(context.Background(), 30003); err != nil || found {
		t.Fatalf("ordinary loader failure: found = %v, err = %v", found, err)
	}
	if !errors.Is(reported, loadErr) {
		t.Fatalf("reported error = %v, want %v", reported, loadErr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, found, err := cache.CachedGroup(ctx, 30003); found || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled loader: found = %v, err = %v", found, err)
	}
}
