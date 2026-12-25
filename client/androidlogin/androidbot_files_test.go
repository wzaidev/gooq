package androidlogin

import (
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
	"github.com/wzaidev/gooq/wire"
)

func TestAndroidBotGroupFileUploadUsesNegotiatedMetadata(t *testing.T) {
	h := newLoginHarness(t)
	bot := newAndroidOperationBot(h)
	var uploadedBody string
	var uploadedCommand int32
	var uploadedFileID string
	var uploadedKey []byte
	var uploadedSHA3 []byte
	var uploadedSHA3Present bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		frame, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		headBytes, body, err := highway.UnpackFrame(frame)
		if err != nil {
			t.Error(err)
			return
		}
		head, err := wire.Unmarshal(acidifyschemas.MessageMediaReqDataHighwayHeadSchema, headBytes)
		if err != nil {
			t.Error(err)
			return
		}
		uploadedBody = string(body)
		base := head["msgBaseHead"].(wire.Message)
		uploadedCommand = base["commandId"].(int32)
		wantUIN := strconv.FormatInt(h.client.Session.UIN, 10)
		if base["uin"] != wantUIN || r.URL.Query().Get("uin") != wantUIN {
			t.Errorf("Highway identity = head %v, URL %q; want %s", base["uin"], r.URL.Query().Get("uin"), wantUIN)
		}
		extra, err := wire.Unmarshal(acidifyschemas.MessageMediaFileUploadExtSchema, head["bytesReqExtendInfo"].([]byte))
		if err != nil {
			t.Error(err)
			return
		}
		entry := extra["entry"].(wire.Message)["fileEntry"].(wire.Message)
		uploadedFileID, _ = entry["fileId"].(string)
		uploadedKey, _ = entry["uploadKey"].([]byte)
		uploadedSHA3, uploadedSHA3Present = entry["sha3"].([]byte)
		androidHighwayResponse(t, w)
	}))
	defer server.Close()
	useAndroidHighwayServer(t, h, server)
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(serverURL.Port())
	if err != nil {
		t.Fatal(err)
	}
	negotiationBody, err := wire.Marshal(acidifyschemas.OidbOidb0x6D6RespSchema, wire.Message{
		"uploadFile": wire.Message{
			"fileExist": false, "fileId": "server-file-id", "fileKey": []byte{1, 2}, "checkKey": []byte{3, 4},
			"uploadIp": serverURL.Hostname(), "uploadPort": int32(port),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	queueAndroidResponses(h,
		androidOIDBResponse(t, 0x6d6, 0, negotiationBody, true),
		androidOIDBResponse(t, 0x6d9, 4, nil, false),
	)
	fileID, err := bot.UploadGroupFile(context.Background(), 20001, "report.txt", message.NewBytesMediaSource([]byte("file-data")), "")
	if err != nil {
		t.Fatal(err)
	}
	if fileID != "server-file-id" || uploadedFileID != fileID || uploadedBody != "file-data" || uploadedCommand != 71 || string(uploadedKey) != string([]byte{3, 4}) || !uploadedSHA3Present || len(uploadedSHA3) != 0 {
		t.Fatalf("fileID=%q uploadedID=%q body=%q command=%d key=%x sha3=%x (present %t)", fileID, uploadedFileID, uploadedBody, uploadedCommand, uploadedKey, uploadedSHA3, uploadedSHA3Present)
	}
	if len(h.transport.requests) != 2 {
		t.Fatalf("requests = %d, want negotiation and broadcast", len(h.transport.requests))
	}
	envelope, err := service.DecodeOIDBEnvelope(h.transport.requests[1].Payload)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Command != 0x6d9 || envelope.Service != 4 {
		t.Fatalf("broadcast envelope = %#v", envelope)
	}
}

func TestAndroidBotAvatarHighwayCommands(t *testing.T) {
	for _, test := range []struct {
		name    string
		command int32
		upload  func(*AndroidBot) error
	}{
		{name: "account", command: 90, upload: func(bot *AndroidBot) error {
			return bot.SetAvatar(context.Background(), message.NewBytesMediaSource([]byte("avatar")))
		}},
		{name: "group", command: 3000, upload: func(bot *AndroidBot) error {
			return bot.SetGroupAvatar(context.Background(), 20001, message.NewBytesMediaSource([]byte("group-avatar")))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newLoginHarness(t)
			bot := newAndroidOperationBot(h)
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
				calls++
				if got := head["msgBaseHead"].(wire.Message)["commandId"]; got != test.command {
					t.Errorf("Highway command = %v, want %d", got, test.command)
				}
				androidHighwayResponse(t, w)
			}))
			defer server.Close()
			useAndroidHighwayServer(t, h, server)
			if err := test.upload(bot); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("Highway calls = %d", calls)
			}
		})
	}
}

func TestAndroidBotDirectResourceURLIsReturnedUnchanged(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	h := newLoginHarness(t)
	bot := newAndroidOperationBot(h)
	resource := server.URL + "/actual-resource"
	got, err := bot.GetDownloadURL(context.Background(), resource)
	if err != nil || got != resource {
		t.Fatalf("URL = %q, %v", got, err)
	}
	if len(h.transport.requests) != 0 {
		t.Fatal("direct resource URL unexpectedly caused an SSO request")
	}
}
