package client

import (
	"context"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestFetchGroupNotificationsMsgPushHelperReadsOnePage(t *testing.T) {
	body, err := wire.Marshal(acidifyschemas.OidbFetchGroupNotificationsRespSchema, wire.Message{
		"notifications": []wire.Message{{"sequence": int64(7)}}, "nextStartSeq": int64(99),
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{oidbResponse(t, 0x10c0, 1, body)}}
	client := newContactTestClient(t, sender)
	notifications, err := client.FetchGroupNotifications(context.Background(), false, 0, 30)
	if err != nil || len(notifications) != 1 || notifications[0].Sequence != 7 {
		t.Fatalf("notifications = %#v, %v", notifications, err)
	}
	if len(sender.requests) != 1 {
		t.Fatalf("MsgPush helper followed nextStartSeq; requests = %d", len(sender.requests))
	}
	request, err := wire.Unmarshal(acidifyschemas.OidbFetchGroupNotificationsReqSchema, oidbBody(t, sender.requests[0]))
	if err != nil || request["count"] != int32(30) {
		t.Fatalf("request = %#v, %v", request, err)
	}
}

func TestGroupNotificationConversionAndSinglePage(t *testing.T) {
	body, err := wire.Marshal(acidifyschemas.OidbFetchGroupNotificationsRespSchema, wire.Message{
		"notifications": []wire.Message{{
			"sequence": int64(7), "notifyType": int32(1), "requestState": int32(1),
			"group":   wire.Message{"groupUin": int64(20002), "groupName": "Group"},
			"user1":   wire.Message{"uid": "a", "nickname": "A"},
			"user2":   wire.Message{"uid": "b", "nickname": "B"},
			"comment": "hello",
		}},
		"nextStartSeq": int64(99),
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{oidbResponse(t, 0x10c0, 1, body)}}
	client := newContactTestClient(t, sender)
	client.cacheIdentity(10001, "a")
	client.cacheIdentity(10002, "b")
	result, err := client.GetGroupNotifications(context.Background(), 0, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.NextStartSequence == nil || *result.NextStartSequence != 99 || len(result.Items) != 1 {
		t.Fatalf("result = %#v", result)
	}
	join, ok := result.Items[0].(BotGroupJoinRequest)
	if !ok || join.GroupUin != 20002 || join.NotificationSeq != 7 || join.InitiatorUin != 10001 || join.InitiatorUid != "a" || join.OperatorUin == nil || *join.OperatorUin != 10002 || join.Comment != "hello" || join.State != groupservice.RequestStatePending {
		t.Fatalf("join = %#v", join)
	}
	if len(sender.requests) != 1 {
		t.Fatalf("public getGroupNotifications must request one page, got %d", len(sender.requests))
	}
}

func TestUnknownGroupNotificationDoesNotResolveUserUID(t *testing.T) {
	sender := &contactSender{}
	client := newContactTestClient(t, sender)
	converted, err := client.parseNotification(context.Background(), groupservice.GroupNotification{
		NotifyType: 999,
		User1:      groupservice.GroupNotificationUser{Uid: "must-not-be-resolved"},
	}, false)
	if err != nil || converted != nil {
		t.Fatalf("unknown notification = %#v, %v", converted, err)
	}
	if len(sender.requests) != 0 {
		t.Fatalf("unknown notifyType triggered %d UID lookup requests", len(sender.requests))
	}
}
