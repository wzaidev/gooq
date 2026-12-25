package client

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/wzaidev/gooq/flash"
	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/message"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	protonschemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/service"
	mediaservice "github.com/wzaidev/gooq/protocol/service/media"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestVideoMessageUploadsMainAndThumbnailWithDistinctKeys(t *testing.T) {
	msgInfoBuf, err := wire.Marshal(acidifyschemas.MessageMediaMsgInfoSchema, wire.Message{
		"msgInfoBody": []wire.Message{{"index": wire.Message{"fileUuid": "video-uuid"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	uploadBody, err := wire.Marshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, wire.Message{
		"upload": wire.Message{
			"uKey": "video-key", "iPv4s": []wire.Message{{"outIP": int32(0x0100007f), "outPort": int32(8080)}},
			"msgInfoBuf": msgInfoBuf,
			"subFileInfos": []wire.Message{{
				"subType": int32(0), "uKey": "thumb-key", "iPv4s": []wire.Message{{"outIP": int32(0x0100007f), "outPort": int32(8081)}},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	uploadResponse, err := service.EncodeOIDBEnvelope(0x11e9, 100, uploadBody, true)
	if err != nil {
		t.Fatal(err)
	}
	sendBody, err := wire.Marshal(acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{
		"result": int32(0), "sendTime": int64(1234), "clientSequence": int64(77),
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{{Response: uploadResponse}, {Response: sendBody}}}
	var flashAppID uint32
	var flashKey, flashBody string
	flashServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		message, err := wire.Unmarshal(protonschemas.OidbActionsFlashTransferFlashSliceUploadBodySchema, payload)
		if err != nil {
			t.Error(err)
			return
		}
		flashAppID = message["appid"].(uint32)
		payloadMessage := message["payload"].(wire.Message)
		flashKey = payloadMessage["rkey"].(string)
		flashBody = string(payloadMessage["chunk"].([]byte))
		response, _ := wire.Marshal(protonschemas.OidbActionsFlashTransferFlashSliceUploadRespSchema, wire.Message{"status": "success"})
		_, _ = w.Write(response)
	}))
	defer flashServer.Close()
	type uploadCall struct {
		command int32
		uKey    string
		body    string
	}
	var highwayCalls []uploadCall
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
		highwayCalls = append(highwayCalls, uploadCall{
			command: head["msgBaseHead"].(wire.Message)["commandId"].(int32), uKey: extend["uKey"].(string), body: string(body),
		})
		responseHead, _ := wire.Marshal(acidifyschemas.MessageMediaRespDataHighwayHeadSchema, wire.Message{"errorCode": int32(0)})
		_, _ = w.Write(highway.PackFrame(responseHead, nil))
	}))
	defer highwayServer.Close()
	serverURL, _ := url.Parse(highwayServer.URL)
	port, _ := strconv.Atoi(serverURL.Port())
	client := newContactTestClient(t, sender)
	client.cacheIdentity(10001, "friend")
	client.highway = &highway.Uploader{Host: serverURL.Hostname(), Port: port, UIN: 90001}
	client.Flash = flash.NewClient(client.Dispatcher, flash.UploaderInfo{UIN: "90001", UID: "self"})
	client.Flash.SliceUploadURL = flashServer.URL
	client.media = &pcMediaUploader{client: client}
	sequence, random := int64(77), int32(99)
	_, err = client.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{
		message.OutgoingVideo{
			Raw: message.NewBytesMediaSource([]byte("video")), Width: 640, Height: 480, Duration: 3,
			Thumb: message.NewBytesMediaSource([]byte("thumb")), ThumbFormat: message.ImageFormatJPEG,
		},
	}, MessageSendOptions{ClientSequence: &sequence, Random: &random})
	if err != nil {
		t.Fatal(err)
	}
	if flashAppID != 1413 || flashKey != "video-key" || flashBody != "video" {
		t.Errorf("Flash upload = appID %d, key %q, body %q", flashAppID, flashKey, flashBody)
	}
	if len(highwayCalls) != 1 || highwayCalls[0].command != 1002 || highwayCalls[0].uKey != "thumb-key" || highwayCalls[0].body != "thumb" {
		t.Errorf("thumbnail upload = %#v", highwayCalls)
	}
}

func TestVideoMessageSkipsUploadWhenKeysAreEmpty(t *testing.T) {
	msgInfoBuf, err := wire.Marshal(acidifyschemas.MessageMediaMsgInfoSchema, wire.Message{
		"msgInfoBody": []wire.Message{{"index": wire.Message{"fileUuid": "existing-video"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	uploadBody, err := wire.Marshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, wire.Message{
		"upload": wire.Message{"uKey": "", "msgInfoBuf": msgInfoBuf},
	})
	if err != nil {
		t.Fatal(err)
	}
	uploadResponse, err := service.EncodeOIDBEnvelope(0x11e9, 100, uploadBody, true)
	if err != nil {
		t.Fatal(err)
	}
	sendBody, err := wire.Marshal(acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{
		"result": int32(0), "clientSequence": int64(77),
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{{Response: uploadResponse}, {Response: sendBody}}}
	client := newContactTestClient(t, sender)
	client.cacheIdentity(10001, "friend")
	client.media = &pcMediaUploader{client: client}
	sequence, random := int64(77), int32(99)
	if _, err := client.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{
		message.OutgoingVideo{
			Raw: message.NewBytesMediaSource([]byte("video")), Thumb: message.NewBytesMediaSource([]byte("thumb")), ThumbFormat: message.ImageFormatJPEG,
		},
	}, MessageSendOptions{ClientSequence: &sequence, Random: &random}); err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 2 {
		t.Fatalf("unexpected network requests: %d", len(sender.requests))
	}
}

func TestImageMessageRunsOIDBHighwayAndSend(t *testing.T) {
	msgInfoBuf, err := wire.Marshal(acidifyschemas.MessageMediaMsgInfoSchema, wire.Message{
		"msgInfoBody": []wire.Message{{
			"index": wire.Message{"fileUuid": "uuid"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	uploadBody, err := wire.Marshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, wire.Message{
		"upload": wire.Message{
			"uKey": "key", "iPv4s": []wire.Message{{"outIP": int32(0x0100007f), "outPort": int32(8080)}},
			"msgInfoBuf": msgInfoBuf, "compatQMsg": []byte{9},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	uploadResponse, err := service.EncodeOIDBEnvelope(0x11c5, 100, uploadBody, true)
	if err != nil {
		t.Fatal(err)
	}
	sendBody, err := wire.Marshal(acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{
		"result": int32(0), "sendTime": int64(1234), "clientSequence": int64(77),
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{{Response: uploadResponse}, {Response: sendBody}}}

	highwayCalls := 0
	highwayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		highwayCalls++
		if r.URL.Query().Get("uin") != "90001" {
			t.Errorf("upload UIN = %q", r.URL.Query().Get("uin"))
		}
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
		if string(body) != "image-data" {
			t.Errorf("upload body = %q", body)
		}
		head, err := wire.Unmarshal(acidifyschemas.MessageMediaReqDataHighwayHeadSchema, headBytes)
		if err != nil {
			t.Error(err)
			return
		}
		base := head["msgBaseHead"].(wire.Message)
		if base["commandId"] != int32(1003) || base["uin"] != "90001" {
			t.Errorf("base head = %#v", base)
		}
		extend, err := wire.Unmarshal(acidifyschemas.MessageMediaNTV2RichMediaHighwayExtSchema, head["bytesReqExtendInfo"].([]byte))
		if err != nil {
			t.Error(err)
			return
		}
		if extend["fileUuid"] != "uuid" || extend["uKey"] != "key" || extend["blockSize"] != int32(highway.MaxBlockSize) {
			t.Errorf("extend = %#v", extend)
		}
		hash := md5.Sum(body)
		if !bytes.Equal(head["msgSegHead"].(wire.Message)["fileMd5"].([]byte), hash[:]) {
			t.Errorf("file MD5 mismatch")
		}
		responseHead, err := wire.Marshal(acidifyschemas.MessageMediaRespDataHighwayHeadSchema, wire.Message{"errorCode": int32(0)})
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = w.Write(highway.PackFrame(responseHead, nil))
	}))
	defer highwayServer.Close()
	serverURL, _ := url.Parse(highwayServer.URL)
	port, _ := strconv.Atoi(serverURL.Port())
	client := newContactTestClient(t, sender)
	client.cacheIdentity(10001, "friend")
	client.highway = &highway.Uploader{
		Host: serverURL.Hostname(), Port: port, BlockSize: 1024,
		UINFunc: func() int64 { return client.Session.Clone().UIN },
	}
	client.media = &pcMediaUploader{client: client}
	sequence, random := int64(77), int32(99)
	result, err := client.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{
		message.OutgoingImage{
			Raw: message.NewBytesMediaSource([]byte("image-data")), Format: message.ImageFormatPNG,
			Width: 10, Height: 20, SubType: message.ImageSubTypeNormal, Summary: "[图片]",
		},
	}, MessageSendOptions{ClientSequence: &sequence, Random: &random})
	if err != nil {
		t.Fatal(err)
	}
	if result.Sequence != 77 || highwayCalls != 1 {
		t.Fatalf("result=%#v highwayCalls=%d", result, highwayCalls)
	}
	if len(sender.requests) != 2 {
		t.Fatalf("requests = %d, want upload negotiation + send", len(sender.requests))
	}
	sendMessage, err := wire.Unmarshal(acidifyschemas.MessageActionPbSendMsgReqSchema, sender.requests[1].Payload)
	if err != nil {
		t.Fatal(err)
	}
	elems := sendMessage["messageBody"].(wire.Message)["richText"].(wire.Message)["elems"].([]wire.Message)
	if len(elems) != 2 {
		t.Fatalf("elements = %#v", elems)
	}
	if !bytes.Equal(elems[0]["notOnlineImage"].([]byte), []byte{9}) {
		t.Fatalf("compat element = %#v", elems[0])
	}
	common := elems[1]["commonElem"].(wire.Message)
	if common["serviceType"] != int32(48) || common["businessType"] != int32(10) || !bytes.Equal(common["pbElem"].([]byte), msgInfoBuf) {
		t.Fatalf("media element = %#v", common)
	}
}

func TestHighwayExtendInfoMsgInfoBodyDefaultsWireGolden(t *testing.T) {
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
			encoded, err := buildHighwayExtendInfo(mediaservice.UploadResponse{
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

type openTrackingMediaSource struct {
	data  []byte
	opens int
}

func (s *openTrackingMediaSource) Size() int64 { return int64(len(s.data)) }

func (s *openTrackingMediaSource) Open() (io.ReadCloser, error) {
	s.opens++
	return io.NopCloser(bytes.NewReader(s.data)), nil
}

func (*openTrackingMediaSource) Dispose() error { return nil }

func TestPCMediaUploadUKeyControlsHighway(t *testing.T) {
	tests := []struct {
		name           string
		oidbCommand    int32
		highwayCommand int32
		upload         func(context.Context, *pcMediaUploader, message.MediaSource, message.MediaMetadata) (message.MediaUploadResult, error)
	}{
		{
			name: "image", oidbCommand: 0x11c5, highwayCommand: 1003,
			upload: func(ctx context.Context, uploader *pcMediaUploader, source message.MediaSource, metadata message.MediaMetadata) (message.MediaUploadResult, error) {
				return uploader.UploadImage(ctx, message.ImageUploadRequest{
					Source: source, Metadata: metadata, ImageSize: metadata.Size,
					ImageMD5: hex.EncodeToString(metadata.MD5), ImageSHA1: hex.EncodeToString(metadata.SHA1),
					ImageExt: ".png", Width: 1, Height: 1, PicFormat: message.ImageFormatPNG.Underlying(),
				})
			},
		},
		{
			name: "record", oidbCommand: 0x126d, highwayCommand: 1007,
			upload: func(ctx context.Context, uploader *pcMediaUploader, source message.MediaSource, metadata message.MediaMetadata) (message.MediaUploadResult, error) {
				return uploader.UploadRecord(ctx, message.RecordUploadRequest{
					Source: source, Metadata: metadata, AudioSize: metadata.Size,
					AudioMD5: hex.EncodeToString(metadata.MD5), AudioSHA1: hex.EncodeToString(metadata.SHA1), AudioDuration: 1,
				})
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, mode := range []struct {
				name string
				uKey string
			}{
				{name: "empty uKey skips Highway and source opening"},
				{name: "nonempty uKey uploads", uKey: "fresh-key"},
			} {
				t.Run(mode.name, func(t *testing.T) {
					payload := []byte(test.name + "-payload")
					md5Sum := md5.Sum(payload)
					sha1Sum := sha1.Sum(payload)
					metadata := message.MediaMetadata{Size: int64(len(payload)), MD5: md5Sum[:], SHA1: sha1Sum[:]}
					msgInfoBuf := []byte{0xff} // Opaque fast-upload data must not be decoded as MsgInfo.
					if mode.uKey != "" {
						var err error
						msgInfoBuf, err = wire.Marshal(acidifyschemas.MessageMediaMsgInfoSchema, wire.Message{
							"msgInfoBody": []wire.Message{{"index": wire.Message{"fileUuid": test.name + "-uuid"}}},
						})
						if err != nil {
							t.Fatal(err)
						}
					}
					compatQMsg := []byte{7, 8}
					uploadBody, err := wire.Marshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, wire.Message{
						"upload": wire.Message{
							"uKey": mode.uKey, "iPv4s": []wire.Message{{"outIP": int32(0x0100007f), "outPort": int32(8080)}},
							"msgInfoBuf": msgInfoBuf, "compatQMsg": compatQMsg,
						},
					})
					if err != nil {
						t.Fatal(err)
					}
					uploadResponse, err := service.EncodeOIDBEnvelope(test.oidbCommand, 100, uploadBody, true)
					if err != nil {
						t.Fatal(err)
					}
					sender := &contactSender{responses: []system.SsoResponse{{Response: uploadResponse}}}

					highwayCalls := 0
					highwayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						highwayCalls++
						if mode.uKey == "" {
							t.Error("Highway invoked for an empty uKey")
							w.WriteHeader(http.StatusInternalServerError)
							return
						}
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
						if !bytes.Equal(body, payload) {
							t.Errorf("Highway body = %q, want %q", body, payload)
						}
						head, err := wire.Unmarshal(acidifyschemas.MessageMediaReqDataHighwayHeadSchema, headBytes)
						if err != nil {
							t.Error(err)
							return
						}
						base := head["msgBaseHead"].(wire.Message)
						if command := base["commandId"]; command != test.highwayCommand {
							t.Errorf("Highway command = %v, want %d", command, test.highwayCommand)
						}
						if uin := base["uin"]; uin != "90001" || r.URL.Query().Get("uin") != "90001" {
							t.Errorf("Highway identity = head %v, URL %q; want 90001", uin, r.URL.Query().Get("uin"))
						}
						extend, err := wire.Unmarshal(acidifyschemas.MessageMediaNTV2RichMediaHighwayExtSchema, head["bytesReqExtendInfo"].([]byte))
						if err != nil {
							t.Error(err)
							return
						}
						if extend["uKey"] != mode.uKey {
							t.Errorf("Highway uKey = %v, want %q", extend["uKey"], mode.uKey)
						}
						responseHead, err := wire.Marshal(acidifyschemas.MessageMediaRespDataHighwayHeadSchema, wire.Message{"errorCode": int32(0)})
						if err != nil {
							t.Error(err)
							return
						}
						_, _ = w.Write(highway.PackFrame(responseHead, nil))
					}))
					defer highwayServer.Close()
					serverURL, err := url.Parse(highwayServer.URL)
					if err != nil {
						t.Fatal(err)
					}
					port, err := strconv.Atoi(serverURL.Port())
					if err != nil {
						t.Fatal(err)
					}
					client := newContactTestClient(t, sender)
					client.highway = &highway.Uploader{
						Host: serverURL.Hostname(), Port: port, BlockSize: 1024,
						UINFunc: func() int64 { return client.Session.Clone().UIN },
					}
					source := &openTrackingMediaSource{data: payload}
					result, err := test.upload(context.Background(), &pcMediaUploader{client: client}, source, metadata)
					if err != nil {
						t.Fatal(err)
					}

					wantUploads := 0
					if mode.uKey != "" {
						wantUploads = 1
					}
					if highwayCalls != wantUploads {
						t.Errorf("Highway calls = %d, want %d", highwayCalls, wantUploads)
					}
					if source.opens != wantUploads {
						t.Errorf("source opens = %d, want %d", source.opens, wantUploads)
					}
					if !bytes.Equal(result.MsgInfoBuf, msgInfoBuf) || !bytes.Equal(result.CompatQMsg, compatQMsg) {
						t.Errorf("negotiated media metadata changed: %#v", result)
					}
					if len(sender.requests) != 1 {
						t.Errorf("negotiation requests = %d, want 1", len(sender.requests))
					}
				})
			}
		})
	}
}
