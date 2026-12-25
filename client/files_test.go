package client

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/message"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestGroupFileUploadHighwayAndBroadcast(t *testing.T) {
	uploadBody, err := wire.Marshal(acidifyschemas.OidbOidb0x6D6RespSchema, wire.Message{
		"uploadFile": wire.Message{
			"retCode": int32(0), "fileExist": false, "fileId": "group-file-id", "fileKey": []byte{1}, "checkKey": []byte{2},
			"uploadIp": "1.2.3.4", "uploadPort": int32(8080),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	uploadResponse, err := service.EncodeOIDBEnvelope(0x6d6, 0, uploadBody, true)
	if err != nil {
		t.Fatal(err)
	}
	broadcastResponse, err := service.EncodeOIDBEnvelope(0x6d9, 4, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{{Response: uploadResponse}, {Response: broadcastResponse}}}
	var commandID int32
	var headUIN string
	var extend wire.Message
	highwayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		frame, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		headBytes, _, err := highway.UnpackFrame(frame)
		if err != nil {
			t.Error(err)
			return
		}
		head, err := wire.Unmarshal(acidifyschemas.MessageMediaReqDataHighwayHeadSchema, headBytes)
		if err != nil {
			t.Error(err)
			return
		}
		base := head["msgBaseHead"].(wire.Message)
		commandID = base["commandId"].(int32)
		headUIN, _ = base["uin"].(string)
		extend, err = wire.Unmarshal(acidifyschemas.MessageMediaFileUploadExtSchema, head["bytesReqExtendInfo"].([]byte))
		if err != nil {
			t.Error(err)
			return
		}
		responseHead, _ := wire.Marshal(acidifyschemas.MessageMediaRespDataHighwayHeadSchema, wire.Message{"errorCode": int32(0)})
		_, _ = w.Write(highway.PackFrame(responseHead, nil))
	}))
	defer highwayServer.Close()
	serverURL, _ := url.Parse(highwayServer.URL)
	port, _ := strconv.Atoi(serverURL.Port())
	client := newContactTestClient(t, sender)
	client.highway = &highway.Uploader{
		Host: serverURL.Hostname(), Port: port,
		UINFunc: func() int64 { return client.Session.Clone().UIN },
	}
	fileID, err := client.UploadGroupFile(context.Background(), 20002, "test.txt", message.NewBytesMediaSource([]byte("group-data")), "/")
	if err != nil {
		t.Fatal(err)
	}
	if fileID != "group-file-id" || commandID != 71 || headUIN != "90001" {
		t.Fatalf("fileID=%q commandID=%d headUIN=%q", fileID, commandID, headUIN)
	}
	entry := extend["entry"].(wire.Message)
	if entry["busiBuff"].(wire.Message)["groupCode"] != int64(20002) || entry["fileNameInfo"].(wire.Message)["fileName"] != "test.txt" {
		t.Fatalf("entry = %#v", entry)
	}
	fileEntry := entry["fileEntry"].(wire.Message)
	sha3, sha3Present := fileEntry["sha3"].([]byte)
	if fileEntry["fileId"] != "group-file-id" || !bytes.Equal(fileEntry["checkKey"].([]byte), []byte{1}) || !bytes.Equal(fileEntry["uploadKey"].([]byte), []byte{2}) || !sha3Present || len(sha3) != 0 {
		t.Fatalf("fileEntry = %#v", fileEntry)
	}
	hosts := entry["host"].(wire.Message)["hosts"].([]wire.Message)
	if len(hosts) != 1 || hosts[0]["url"].(wire.Message)["host"] != "1.2.3.4" || hosts[0]["port"] != int32(8080) {
		t.Fatalf("hosts = %#v", hosts)
	}
	if len(sender.requests) != 2 || sender.requests[1].Command != service.OIDBCommand(0x6d9, 4) {
		t.Fatalf("broadcast was not called after upload: %#v", sender.requests)
	}
}

func TestPrivateFileUploadHighwayAndBroadcast(t *testing.T) {
	uploadBody, err := wire.Marshal(acidifyschemas.OidbOidb0xE37RespSchema, wire.Message{
		"uploadBody": wire.Message{
			"retCode": int32(0), "boolFileExist": false, "uuid": "private-id", "mediaPlatformUploadKey": []byte{9},
			"rtpMediaPlatformUploadAddress": []wire.Message{{"inIP": int32(0x0100007f), "inPort": int32(8080)}}, "fileIdCrc": "crc",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	uploadResponse, err := service.EncodeOIDBEnvelope(0xe37, 1700, uploadBody, false)
	if err != nil {
		t.Fatal(err)
	}
	sendBody, err := wire.Marshal(acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{"result": int32(0)})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{{Response: uploadResponse}, {Response: sendBody}}}
	var commandID int32
	var headUIN string
	var extend wire.Message
	highwayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		frame, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		headBytes, _, err := highway.UnpackFrame(frame)
		if err != nil {
			t.Error(err)
			return
		}
		head, err := wire.Unmarshal(acidifyschemas.MessageMediaReqDataHighwayHeadSchema, headBytes)
		if err != nil {
			t.Error(err)
			return
		}
		base := head["msgBaseHead"].(wire.Message)
		commandID = base["commandId"].(int32)
		headUIN, _ = base["uin"].(string)
		extend, err = wire.Unmarshal(acidifyschemas.MessageMediaFileUploadExtSchema, head["bytesReqExtendInfo"].([]byte))
		if err != nil {
			t.Error(err)
			return
		}
		responseHead, _ := wire.Marshal(acidifyschemas.MessageMediaRespDataHighwayHeadSchema, wire.Message{"errorCode": int32(0)})
		_, _ = w.Write(highway.PackFrame(responseHead, nil))
	}))
	defer highwayServer.Close()
	serverURL, _ := url.Parse(highwayServer.URL)
	port, _ := strconv.Atoi(serverURL.Port())
	client := newContactTestClient(t, sender)
	client.cacheIdentity(10001, "friend")
	client.highway = &highway.Uploader{
		Host: serverURL.Hostname(), Port: port,
		UINFunc: func() int64 { return client.Session.Clone().UIN },
	}
	fileID, err := client.UploadPrivateFile(context.Background(), 10001, "private.txt", message.NewBytesMediaSource([]byte("private-data")))
	if err != nil {
		t.Fatal(err)
	}
	if fileID != "private-id" || commandID != 95 || headUIN != "90001" {
		t.Fatalf("fileID=%q commandID=%d headUIN=%q", fileID, commandID, headUIN)
	}
	entry := extend["entry"].(wire.Message)
	if entry["busiBuff"].(wire.Message)["receiverUin"] != int64(10001) {
		t.Fatalf("busiBuff = %#v", entry["busiBuff"])
	}
	fileEntry := entry["fileEntry"].(wire.Message)
	if fileEntry["fileId"] != "private-id" || !bytes.Equal(fileEntry["uploadKey"].([]byte), []byte{9}) || len(fileEntry["sha3"].([]byte)) != 20 {
		t.Fatalf("fileEntry = %#v", fileEntry)
	}
	if extend["unknown200"] != int32(1) {
		t.Fatalf("unknown200 = %v", extend["unknown200"])
	}
	if len(sender.requests) != 2 || sender.requests[1].Command != "MessageSvc.PbSendMsg" {
		t.Fatalf("private broadcast was not called: %#v", sender.requests)
	}
}

func TestExistingFileSkipsHighway(t *testing.T) {
	uploadBody, err := wire.Marshal(acidifyschemas.OidbOidb0x6D6RespSchema, wire.Message{
		"uploadFile": wire.Message{"retCode": int32(0), "fileExist": true, "fileId": "existing"},
	})
	if err != nil {
		t.Fatal(err)
	}
	uploadResponse, err := service.EncodeOIDBEnvelope(0x6d6, 0, uploadBody, true)
	if err != nil {
		t.Fatal(err)
	}
	broadcastResponse, err := service.EncodeOIDBEnvelope(0x6d9, 4, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{{Response: uploadResponse}, {Response: broadcastResponse}}}
	client := newContactTestClient(t, sender)
	fileID, err := client.UploadGroupFile(context.Background(), 20002, "existing.txt", message.NewBytesMediaSource([]byte("data")), "/")
	if err != nil || fileID != "existing" {
		t.Fatalf("fileID=%q err=%v", fileID, err)
	}
	if len(sender.requests) != 2 {
		t.Fatalf("fileExist path did not skip Highway and broadcast: %#v", sender.requests)
	}
}
