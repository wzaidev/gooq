package androidlogin

import (
	"context"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestFetchGroupNotificationsMsgPushHelperReadsOnePage(t *testing.T) {
	h := newLoginHarness(t)
	body, err := wire.Marshal(acidifyschemas.OidbFetchGroupNotificationsRespSchema, wire.Message{
		"notifications": []wire.Message{{"sequence": int64(7)}}, "nextStartSeq": int64(99),
	})
	if err != nil {
		t.Fatal(err)
	}
	h.transport.handler = func(system.PacketRequest) (system.SsoResponse, error) {
		payload, err := service.EncodeOIDBEnvelope(0x10c0, 2, body, false)
		return system.SsoResponse{Response: payload}, err
	}
	notifications, err := h.client.FetchGroupNotifications(context.Background(), true, 0, 10)
	if err != nil || len(notifications) != 1 || notifications[0].Sequence != 7 {
		t.Fatalf("notifications = %#v, %v", notifications, err)
	}
	if len(h.transport.requests) != 1 {
		t.Fatalf("MsgPush helper followed nextStartSeq; requests = %d", len(h.transport.requests))
	}
	envelope, err := service.DecodeOIDBEnvelope(h.transport.requests[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	request, err := wire.Unmarshal(acidifyschemas.OidbFetchGroupNotificationsReqSchema, envelope.Body)
	if err != nil || request["count"] != int32(10) {
		t.Fatalf("request = %#v, %v", request, err)
	}
}

func TestAndroidGetGroupNotificationsTypedSinglePageDropsFailures(t *testing.T) {
	h := newLoginHarness(t)
	bot := newAndroidOperationBot(h)
	bot.cacheIdentity(10001, "a")
	bot.cacheIdentity(10002, "b")
	body, err := wire.Marshal(acidifyschemas.OidbFetchGroupNotificationsRespSchema, wire.Message{
		"notifications": []wire.Message{
			{
				"sequence": int64(7), "notifyType": int32(1), "requestState": int32(1),
				"group":   wire.Message{"groupUin": int64(20002), "groupName": "Group"},
				"user1":   wire.Message{"uid": "a", "nickname": "A"},
				"user2":   wire.Message{"uid": "b", "nickname": "B"},
				"comment": "hello",
			},
			{
				"sequence": int64(8), "notifyType": int32(13),
				"group": wire.Message{"groupUin": int64(20002)},
				"user1": wire.Message{"uid": "resolution-fails"},
			},
			{
				"sequence": int64(9), "notifyType": int32(999),
				"group": wire.Message{"groupUin": int64(20002)},
				"user1": wire.Message{"uid": "unknown-must-not-be-resolved"},
			},
		},
		"nextStartSeq": int64(99),
	})
	if err != nil {
		t.Fatal(err)
	}
	h.transport.handler = func(request system.PacketRequest) (system.SsoResponse, error) {
		switch request.Command {
		case service.OIDBCommand(0x10c0, 2):
			payload, err := service.EncodeOIDBEnvelope(0x10c0, 2, body, false)
			return system.SsoResponse{Response: payload}, err
		case service.OIDBCommand(0xfe1, 2):
			return system.SsoResponse{RetCode: 403}, nil
		default:
			t.Fatalf("unexpected request %q", request.Command)
			return system.SsoResponse{}, nil
		}
	}
	result, err := bot.GetGroupNotifications(context.Background(), 12, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.NextStartSequence == nil || *result.NextStartSequence != 99 || len(result.Items) != 1 {
		t.Fatalf("result = %#v", result)
	}
	join, ok := result.Items[0].(BotGroupJoinRequest)
	if !ok || join.GroupUin != 20002 || join.NotificationSeq != 7 || !join.IsFiltered ||
		join.InitiatorUin != 10001 || join.OperatorUin == nil || *join.OperatorUin != 10002 ||
		join.State != groupservice.RequestStatePending {
		t.Fatalf("join = %#v", join)
	}
	if len(h.transport.requests) != 2 {
		t.Fatalf("requests = %d, want one notification page and one failed UID lookup", len(h.transport.requests))
	}
	envelope, err := service.DecodeOIDBEnvelope(h.transport.requests[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	request, err := wire.Unmarshal(acidifyschemas.OidbFetchGroupNotificationsReqSchema, envelope.Body)
	if err != nil || envelope.Service != 2 || request["startSeq"] != int64(12) || request["count"] != int32(20) {
		t.Fatalf("notification request = %#v, envelope = %#v, %v", request, envelope, err)
	}
}
