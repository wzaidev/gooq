package androidlogin

import (
	"bytes"
	"context"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/message"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	protonschemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	mediaservice "github.com/wzaidev/gooq/protocol/service/media"
	"github.com/wzaidev/gooq/wire"
)

func androidTestMsgInfo(t *testing.T, fileUUID string) []byte {
	t.Helper()
	value, err := wire.Marshal(acidifyschemas.MessageMediaMsgInfoSchema, wire.Message{
		"msgInfoBody": []wire.Message{{"index": wire.Message{"fileUuid": fileUUID}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func androidHighwayResponse(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	head, err := wire.Marshal(acidifyschemas.MessageMediaRespDataHighwayHeadSchema, wire.Message{"errorCode": int32(0)})
	if err != nil {
		t.Error(err)
		return
	}
	_, _ = w.Write(highway.PackFrame(head, nil))
}

func useAndroidHighwayServer(t *testing.T, h *loginHarness, server *httptest.Server) {
	t.Helper()
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(serverURL.Port())
	if err != nil {
		t.Fatal(err)
	}
	h.client.Highway.Host = serverURL.Hostname()
	h.client.Highway.Port = port
	h.client.Highway.SigSession = []byte{1, 2, 3}
}

func TestAndroidHighwayExtendInfoMsgInfoBodyDefaultsWireGolden(t *testing.T) {
	for _, test := range []struct {
		name       string
		serverHex  string
		goldenBody string
	}{
		{
			name: "server omits every nested body message", serverHex: "0a00",
			goldenBody: "0a0012001a0022003200",
		},
		{
			name: "server supplies only index", serverHex: "0a060a0412026964",
			goldenBody: "0a041202696412001a0022003200",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			serverMsgInfo, err := hex.DecodeString(test.serverHex)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := buildAndroidHighwayExtendInfo(mediaservice.UploadResponse{
				MsgInfoBuf: serverMsgInfo, UKey: "key",
			}, nil, []byte{0xaa})
			if err != nil {
				t.Fatal(err)
			}
			extension, err := wire.Unmarshal(acidifyschemas.MessageMediaNTV2RichMediaHighwayExtSchema, encoded)
			if err != nil {
				t.Fatal(err)
			}
			bodies, ok := extension["msgInfoBody"].([]wire.Message)
			if !ok || len(bodies) != 1 {
				t.Fatalf("msgInfoBody = %#v", extension["msgInfoBody"])
			}
			for _, name := range [...]string{"index", "picture", "video", "audio", "hashSum"} {
				if _, present := bodies[0][name].(wire.Message); !present {
					t.Errorf("%s was not materialized: %#v", name, bodies[0])
				}
			}
			body, err := wire.Marshal(acidifyschemas.MessageMediaMsgInfoBodySchema, bodies[0])
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(body); got != test.goldenBody {
				t.Fatalf("re-encoded MsgInfoBody = %s, want %s", got, test.goldenBody)
			}
		})
	}
}

func TestAndroidBotGroupImageUsesRealMsgInfoAndHighway(t *testing.T) {
	h := newLoginHarness(t)
	bot := newAndroidOperationBot(h)
	msgInfo := androidTestMsgInfo(t, "group-image-uuid")
	uploadBody, err := wire.Marshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, wire.Message{
		"upload": wire.Message{
			"uKey": "group-image-key", "iPv4s": []wire.Message{{"outIP": int32(0x0100007f), "outPort": int32(8080)}},
			"msgInfoBuf": msgInfo, "compatQMsg": []byte{4, 5},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	queueAndroidResponses(h,
		androidOIDBResponse(t, 0x11c4, 100, uploadBody, true),
		androidSendResponse(t, 88),
	)

	var highwayBody string
	var highwayCommand int32
	var highwayUUID, highwayKey string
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
		highwayBody = string(body)
		base := head["msgBaseHead"].(wire.Message)
		highwayCommand = base["commandId"].(int32)
		wantUIN := strconv.FormatInt(h.client.Session.UIN, 10)
		if base["uin"] != wantUIN || r.URL.Query().Get("uin") != wantUIN {
			t.Errorf("Highway identity = head %v, URL %q; want %s", base["uin"], r.URL.Query().Get("uin"), wantUIN)
		}
		extend, err := wire.Unmarshal(acidifyschemas.MessageMediaNTV2RichMediaHighwayExtSchema, head["bytesReqExtendInfo"].([]byte))
		if err != nil {
			t.Error(err)
			return
		}
		highwayUUID, _ = extend["fileUuid"].(string)
		highwayKey, _ = extend["uKey"].(string)
		androidHighwayResponse(t, w)
	}))
	defer server.Close()
	useAndroidHighwayServer(t, h, server)

	sequence, random := int64(88), int32(101)
	result, err := bot.SendGroupMessage(context.Background(), 20001, []message.OutgoingSegment{
		message.OutgoingImage{
			Raw: message.NewBytesMediaSource([]byte("group-image-data")), Format: message.ImageFormatPNG,
			Width: 20, Height: 10, SubType: message.ImageSubTypeNormal,
		},
	}, MessageSendOptions{ClientSequence: &sequence, Random: &random})
	if err != nil {
		t.Fatal(err)
	}
	if result.Sequence != 88 || highwayBody != "group-image-data" || highwayCommand != 1004 || highwayUUID != "group-image-uuid" || highwayKey != "group-image-key" {
		t.Fatalf("result=%#v body=%q command=%d uuid=%q key=%q", result, highwayBody, highwayCommand, highwayUUID, highwayKey)
	}
	if len(h.transport.requests) != 2 || h.transport.requests[0].SsoSecureInfo == nil || h.transport.requests[1].SsoSecureInfo == nil {
		t.Fatalf("Android signed media/send requests = %#v", h.transport.requests)
	}
	sendRequest, err := wire.Unmarshal(acidifyschemas.MessageActionPbSendMsgReqSchema, h.transport.requests[1].Payload)
	if err != nil {
		t.Fatal(err)
	}
	elems := sendRequest["messageBody"].(wire.Message)["richText"].(wire.Message)["elems"].([]wire.Message)
	if len(elems) != 2 || !bytes.Equal(elems[0]["customFace"].([]byte), []byte{4, 5}) {
		t.Fatalf("compat media elements = %#v", elems)
	}
	common := elems[1]["commonElem"].(wire.Message)
	if common["businessType"] != int32(20) || !bytes.Equal(common["pbElem"].([]byte), msgInfo) {
		t.Fatalf("group media element = %#v", common)
	}
}

func TestAndroidMediaUploaderSkipsHighwayWhenServerHasMedia(t *testing.T) {
	h := newLoginHarness(t)
	bot := newAndroidOperationBot(h)
	msgInfo := androidTestMsgInfo(t, "existing-image-uuid")
	uploadBody, err := wire.Marshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, wire.Message{
		"upload": wire.Message{"msgInfoBuf": msgInfo, "compatQMsg": []byte{7}},
	})
	if err != nil {
		t.Fatal(err)
	}
	queueAndroidResponses(h, androidOIDBResponse(t, 0x11c5, 100, uploadBody, true))
	source := message.NewBytesMediaSource([]byte("already-uploaded"))
	metadata, err := message.ReadMediaMetadata(source)
	if err != nil {
		t.Fatal(err)
	}
	result, err := bot.MediaUploader().UploadImage(context.Background(), message.ImageUploadRequest{
		Source: source, Metadata: metadata, ImageSize: metadata.Size,
		ImageMD5: hex.EncodeToString(metadata.MD5), ImageSHA1: hex.EncodeToString(metadata.SHA1),
		ImageExt: ".png", Width: 1, Height: 1, PicFormat: message.ImageFormatPNG.Underlying(),
	})
	if err != nil {
		t.Fatalf("empty uKey must not require Highway: %v", err)
	}
	if !bytes.Equal(result.MsgInfoBuf, msgInfo) || !bytes.Equal(result.CompatQMsg, []byte{7}) {
		t.Fatalf("server media metadata was replaced: %#v", result)
	}
	if len(h.transport.requests) != 1 {
		t.Fatalf("requests = %d, want negotiation only", len(h.transport.requests))
	}
}

func TestAndroidVideoUploadUsesFlashMainAndHighwayThumbnail(t *testing.T) {
	for _, test := range []struct {
		name             string
		group            bool
		oidbCommand      int32
		flashAppID       uint32
		thumbnailCommand int32
	}{
		{name: "friend", oidbCommand: 0x11e9, flashAppID: 1413, thumbnailCommand: 1002},
		{name: "group", group: true, oidbCommand: 0x11ea, flashAppID: 1415, thumbnailCommand: 1006},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newLoginHarness(t)
			bot := newAndroidOperationBot(h)
			bot.cacheIdentity(10001, "friend")
			msgInfo := androidTestMsgInfo(t, "video-uuid")
			uploadBody, err := wire.Marshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, wire.Message{
				"upload": wire.Message{
					"uKey": "video-key", "iPv4s": []wire.Message{{"outIP": int32(0x0100007f), "outPort": int32(8080)}},
					"msgInfoBuf": msgInfo,
					"subFileInfos": []wire.Message{{
						"subType": int32(0), "uKey": "thumb-key", "iPv4s": []wire.Message{{"outIP": int32(0x0100007f), "outPort": int32(8081)}},
					}},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			queueAndroidResponses(h,
				androidOIDBResponse(t, test.oidbCommand, 100, uploadBody, true),
				androidSendResponse(t, 89),
			)

			flashSuccess, err := wire.Marshal(protonschemas.OidbActionsFlashTransferFlashSliceUploadRespSchema, wire.Message{"status": "success"})
			if err != nil {
				t.Fatal(err)
			}
			var flashCalls int
			var flashAppID uint32
			var flashKey, flashBody string
			flashServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				request, err := wire.Unmarshal(protonschemas.OidbActionsFlashTransferFlashSliceUploadBodySchema, body)
				if err != nil {
					t.Error(err)
					return
				}
				payload := request["payload"].(wire.Message)
				flashCalls++
				flashAppID, _ = request["appid"].(uint32)
				flashKey, _ = payload["rkey"].(string)
				flashBody = string(payload["chunk"].([]byte))
				_, _ = w.Write(flashSuccess)
			}))
			defer flashServer.Close()
			bot.Flash.HTTPClient = flashServer.Client()
			bot.Flash.SliceUploadURL = flashServer.URL

			type highwayCall struct {
				command int32
				key     string
				body    string
			}
			var highwayCalls []highwayCall
			highwayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
				extend, err := wire.Unmarshal(acidifyschemas.MessageMediaNTV2RichMediaHighwayExtSchema, head["bytesReqExtendInfo"].([]byte))
				if err != nil {
					t.Error(err)
					return
				}
				base := head["msgBaseHead"].(wire.Message)
				wantUIN := strconv.FormatInt(h.client.Session.UIN, 10)
				if base["uin"] != wantUIN || r.URL.Query().Get("uin") != wantUIN {
					t.Errorf("Highway identity = head %v, URL %q; want %s", base["uin"], r.URL.Query().Get("uin"), wantUIN)
				}
				highwayCalls = append(highwayCalls, highwayCall{
					command: base["commandId"].(int32),
					key:     extend["uKey"].(string), body: string(body),
				})
				androidHighwayResponse(t, w)
			}))
			defer highwayServer.Close()
			useAndroidHighwayServer(t, h, highwayServer)

			sequence, random := int64(89), int32(102)
			segment := message.OutgoingVideo{
				Raw: message.NewBytesMediaSource([]byte("video")), Width: 640, Height: 480, Duration: 3,
				Thumb: message.NewBytesMediaSource([]byte("thumb")), ThumbFormat: message.ImageFormatJPEG,
			}
			options := MessageSendOptions{ClientSequence: &sequence, Random: &random}
			if test.group {
				_, err = bot.SendGroupMessage(context.Background(), 20001, []message.OutgoingSegment{segment}, options)
			} else {
				_, err = bot.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{segment}, options)
			}
			if err != nil {
				t.Fatal(err)
			}
			if flashCalls != 1 || flashAppID != test.flashAppID || flashKey != "video-key" || flashBody != "video" {
				t.Fatalf("Flash calls=%d appID=%d key=%q body=%q", flashCalls, flashAppID, flashKey, flashBody)
			}
			if len(highwayCalls) != 1 || highwayCalls[0] != (highwayCall{command: test.thumbnailCommand, key: "thumb-key", body: "thumb"}) {
				t.Fatalf("thumbnail Highway calls = %#v", highwayCalls)
			}
		})
	}
}

func TestAndroidVideoSkipsFlashWithEmptyMainUKey(t *testing.T) {
	h := newLoginHarness(t)
	bot := newAndroidOperationBot(h)
	msgInfo := androidTestMsgInfo(t, "existing-video-uuid")
	uploadBody, err := wire.Marshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, wire.Message{
		"upload": wire.Message{"msgInfoBuf": msgInfo},
	})
	if err != nil {
		t.Fatal(err)
	}
	queueAndroidResponses(h, androidOIDBResponse(t, 0x11e9, 100, uploadBody, true))
	flashCalls := 0
	flashServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		flashCalls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer flashServer.Close()
	bot.Flash.HTTPClient = flashServer.Client()
	bot.Flash.SliceUploadURL = flashServer.URL
	source := message.NewBytesMediaSource([]byte("video"))
	thumbnail := message.NewBytesMediaSource([]byte("thumb"))
	metadata, err := message.ReadMediaMetadata(source)
	if err != nil {
		t.Fatal(err)
	}
	thumbMetadata, err := message.ReadMediaMetadata(thumbnail)
	if err != nil {
		t.Fatal(err)
	}
	result, err := bot.MediaUploader().UploadVideo(context.Background(), message.VideoUploadRequest{
		Source: source, Metadata: metadata, ThumbSource: thumbnail, ThumbMetadata: thumbMetadata,
		VideoSize: metadata.Size, VideoMD5: hex.EncodeToString(metadata.MD5), VideoSHA1: hex.EncodeToString(metadata.SHA1),
		VideoWidth: 640, VideoHeight: 480, VideoDuration: 3,
		ThumbnailSize: thumbMetadata.Size, ThumbnailMD5: hex.EncodeToString(thumbMetadata.MD5),
		ThumbnailSHA1: hex.EncodeToString(thumbMetadata.SHA1), ThumbnailExt: "jpg", ThumbnailPicFormat: message.ImageFormatJPEG.Underlying(),
	})
	if err != nil {
		t.Fatalf("empty main uKey must skip FlashTransfer: %v", err)
	}
	if flashCalls != 0 || !bytes.Equal(result.MsgInfoBuf, msgInfo) || len(h.transport.requests) != 1 {
		t.Fatalf("flashCalls=%d result=%#v requests=%d", flashCalls, result, len(h.transport.requests))
	}
}
