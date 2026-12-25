package client

import (
	"context"
	"strings"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	messageservice "github.com/wzaidev/gooq/protocol/service/message"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestPCSetGroupEssenceMessageFromHistory(t *testing.T) {
	historyBody, err := wire.Marshal(acidifyschemas.MessageActionSsoGetGroupMsgRespSchema, wire.Message{
		"retcode": int32(0),
		"body": wire.Message{"messages": []wire.Message{{
			"routingHead": wire.Message{
				"fromUin": int64(10002), "fromUid": "member", "toUid": "self",
				"group": wire.Message{"groupCode": int64(20001)},
			},
			"contentHead": wire.Message{
				"type": int32(82), "sequence": int64(88), "random": int32(-777), "time": int64(1234),
			},
			"messageBody": wire.Message{"richText": wire.Message{"elems": []wire.Message{{
				"text": wire.Message{"textMsg": "target"},
			}}}},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{
		{Response: historyBody}, oidbResponse(t, 0xeac, 1, nil),
	}}
	client := newContactTestClient(t, sender)
	if err := client.SetGroupEssenceMessageFromHistory(context.Background(), 20001, 88, true); err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 2 {
		t.Fatalf("requests = %d, want history + essence", len(sender.requests))
	}
	if sender.requests[0].Command != messageservice.CommandFetchGroupMessages {
		t.Fatalf("first command = %q", sender.requests[0].Command)
	}
	historyRequest, err := wire.Unmarshal(acidifyschemas.MessageActionSsoGetGroupMsgReqSchema, sender.requests[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	groupInfo := historyRequest["groupInfo"].(wire.Message)
	if groupInfo["groupUin"] != int64(20001) || groupInfo["startSequence"] != int64(88) || groupInfo["endSequence"] != int64(88) {
		t.Fatalf("history request = %#v", groupInfo)
	}
	essenceRequest, err := wire.Unmarshal(acidifyschemas.OidbSetGroupEssenceMessageReqSchema, oidbBody(t, sender.requests[1]))
	if err != nil {
		t.Fatal(err)
	}
	if essenceRequest["groupCode"] != int64(20001) || essenceRequest["sequence"] != int64(88) || essenceRequest["random"] != int32(-777) {
		t.Fatalf("essence request = %#v", essenceRequest)
	}
}

func TestPCSetGroupEssenceMessageFromHistoryMissingMessage(t *testing.T) {
	historyBody, err := wire.Marshal(acidifyschemas.MessageActionSsoGetGroupMsgRespSchema, wire.Message{
		"retcode": int32(0), "body": wire.Message{"messages": []wire.Message{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{{Response: historyBody}}}
	client := newContactTestClient(t, sender)
	err = client.SetGroupEssenceMessageFromHistory(context.Background(), 20001, 88, true)
	if err == nil || !strings.Contains(err.Error(), "消息不存在，无法获取 random 字段") {
		t.Fatalf("error = %v", err)
	}
	if len(sender.requests) != 1 {
		t.Fatalf("missing history message must not send essence mutation; requests = %d", len(sender.requests))
	}
}
