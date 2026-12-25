package client

import (
	"context"
	"testing"

	"github.com/wzaidev/gooq/event"
	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	fileservice "github.com/wzaidev/gooq/protocol/service/file"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func datalineDownloadClientResponse(t *testing.T, domain string, port int32, path string) []byte {
	t.Helper()
	payload, err := wire.Marshal(schemas.MiscCmd0x346ApplyDownloadRespSchema, wire.Message{
		"cmd": int32(1200), "seq": int32(1),
		"applyDownloadResp": wire.Message{
			"retCode": int32(0),
			"downloadInfo": wire.Message{
				"downloadDomain": domain, "port": port, "downloadUrl": path,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func TestPCDatalineFileDownloadMethods(t *testing.T) {
	sender := &contactSender{responses: []system.SsoResponse{
		{Response: datalineDownloadClientResponse(t, "dl.example", 8080, "/file")},
		{Response: datalineDownloadClientResponse(t, "dl2.example", 0, "/file2")},
	}}
	client := newContactTestClient(t, sender)
	client.datalineContext = datalinemodel.NewDatalineContext()
	if client.DatalineContext() == nil {
		t.Fatal("DatalineContext is nil")
	}
	info, err := client.GetDatalineFileDownloadInfo(context.Background(), "file-id")
	if err != nil {
		t.Fatal(err)
	}
	if info.URL != "http://dl.example:8080/file" || info.DownloadDomain != "dl.example" || info.Port != 8080 ||
		info.DownloadURLPath != "/file" {
		t.Fatalf("info = %+v", info)
	}
	url, err := client.GetDatalineFileDownloadURL(context.Background(), "file-id-2", 1)
	if err != nil || url != "http://dl2.example/file2" {
		t.Fatalf("url = %q, err = %v", url, err)
	}
	if len(sender.requests) != 2 {
		t.Fatalf("requests = %d", len(sender.requests))
	}
	for index, request := range sender.requests {
		if request.Command != fileservice.CommandGetDatalineFileDownloadInfo {
			t.Errorf("request[%d] command = %q", index, request.Command)
		}
		body, err := wire.Unmarshal(schemas.MiscCmd0x346ApplyDownloadReqSchema, request.Payload)
		if err != nil {
			t.Fatal(err)
		}
		apply := body["applyDownloadReq"].(wire.Message)
		if apply["uin"] != int64(90001) {
			t.Errorf("request[%d] uin = %#v", index, apply["uin"])
		}
		if index == 0 && (string(apply["uuid"].([]byte)) != "file-id" || apply["ownerType"] != int32(2)) {
			t.Errorf("default owner request = %#v", apply)
		}
		if index == 1 && (string(apply["uuid"].([]byte)) != "file-id-2" || apply["ownerType"] != int32(1)) {
			t.Errorf("owner 1 request = %#v", apply)
		}
	}
	if _, err := client.GetDatalineFileDownloadInfo(context.Background(), "file-id", 1, 2); err == nil {
		t.Fatal("accepted multiple owner types")
	}
	if len(sender.requests) != 2 {
		t.Fatalf("invalid owner type caused %d requests", len(sender.requests)-2)
	}
}

func TestPCDatalineEventWiring(t *testing.T) {
	client := newPCEventTestClient(t)
	client.DatalineContext().UpdateOnlineDevices([]datalinemodel.OnlineDevice{
		{InstanceID: 9, ClientType: 1, NewClientType: 8},
	})
	body := mustPCEventWire(t, schemas.MessageExtraDatalineMsgBodySchema, wire.Message{
		"subCmd": int32(4),
		"msgHeader": wire.Message{
			"srcAppId": int32(1), "srcInstId": int32(9), "dstAppId": int32(1), "dstInstId": int32(1),
			"srcTerType": int32(0), "dstTerType": int32(1),
		},
		"genericSubCmd": wire.Message{
			"sessionId": int64(1), "size": int32(1), "type": int32(1),
			"textMsg": wire.Message{"items": []wire.Message{{"text": []byte("from pad")}}},
		},
	})
	payload := mustPCEventWire(t, schemas.MessagePushMsgSchema, wire.Message{"message": wire.Message{
		"contentHead": wire.Message{
			"type": int32(529), "c2CCommand": int32(7), "sequence": int64(1),
			"clientSequence": int64(2), "time": int64(1700000000), "random": int32(3), "msgUid": int64(4),
		},
		"messageBody": wire.Message{"msgContent": body},
	}})
	events, err := parsePCEvent(client, payload)
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	received, ok := events[0].(event.DatalineMessageReceivedEvent)
	if !ok || received.Message == nil || received.Message.Header.SrcDevice != datalinemodel.DatalineDeviceTypePad ||
		len(received.Message.Segments) != 1 ||
		received.Message.Segments[0].String() != "from pad" {
		t.Fatalf("event = %#v", events[0])
	}
	if client.DatalineContext() == nil {
		t.Fatal("DatalineContext is missing")
	}
	var nilClient *PCClient
	if nilClient.DatalineContext() != nil {
		t.Fatal("nil client returned dataline context")
	}
}
