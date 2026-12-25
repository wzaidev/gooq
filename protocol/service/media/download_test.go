package media

import (
	"errors"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

func TestAllRichMediaDownloadCommandAndRequestWire(t *testing.T) {
	request := DownloadRequest{SelfUID: "u_self", Node: IndexNode{
		Info: FileInfo{
			FileSize: 1, FileHash: "md5", FileSHA1: "sha1", FileName: "file.bin",
			Type:  FileType{Type: 2, PicFormat: 3, VideoFormat: 4, VoiceFormat: 5},
			Width: 6, Height: 7, Time: 8, Original: 9,
		},
		FileUUID: "uuid", StoreID: 10, UploadTime: 11, TTL: 12, SubType: 13, AppID: 14,
	}}
	tests := []struct {
		name        string
		command     string
		oidbCommand int32
		service     *service.FuncService[DownloadRequest, string]
		requestType int32
		business    int32
		group       bool
	}{
		{name: "PrivateImage", command: CommandPrivateImageDownload, oidbCommand: 0x11c5, service: RichMediaDownload.PrivateImage, requestType: 2, business: 1},
		{name: "GroupImage", command: CommandGroupImageDownload, oidbCommand: 0x11c4, service: RichMediaDownload.GroupImage, requestType: 2, business: 1, group: true},
		{name: "PrivateRecord", command: CommandPrivateRecordDownload, oidbCommand: 0x126d, service: RichMediaDownload.PrivateRecord, requestType: 1, business: 3},
		{name: "GroupRecord", command: CommandGroupRecordDownload, oidbCommand: 0x126e, service: RichMediaDownload.GroupRecord, requestType: 1, business: 3, group: true},
		{name: "PrivateVideo", command: CommandPrivateVideoDownload, oidbCommand: 0x11e9, service: RichMediaDownload.PrivateVideo, requestType: 2, business: 2},
		{name: "GroupVideo", command: CommandGroupVideoDownload, oidbCommand: 0x11ea, service: RichMediaDownload.GroupVideo, requestType: 2, business: 2, group: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.service.Command(); got != test.command {
				t.Fatalf("Command() = %q, want %q", got, test.command)
			}
			encoded, err := test.service.Build(request)
			if err != nil {
				t.Fatal(err)
			}
			envelope, err := service.DecodeOIDBEnvelope(encoded)
			if err != nil {
				t.Fatal(err)
			}
			if envelope.Command != test.oidbCommand || envelope.Service != 200 || envelope.Reserved {
				t.Fatalf("OIDB envelope = command %#x service %d reserved %v", envelope.Command, envelope.Service, envelope.Reserved)
			}
			message, err := wire.Unmarshal(acidifyschemas.MessageMediaNTV2RichMediaReqSchema, envelope.Body)
			if err != nil {
				t.Fatal(err)
			}
			checkKotlinDefaultRequestFields(t, message)
			head := childMessage(message, "reqHead")
			common := childMessage(head, "common")
			if int32Value(common, "requestId") != 1 || int32Value(common, "command") != 200 ||
				int32Value(childMessage(head, "client"), "agentType") != 2 {
				t.Fatalf("request head = %#v", head)
			}
			scene := childMessage(head, "scene")
			if int32Value(scene, "requestType") != test.requestType || int32Value(scene, "businessType") != test.business {
				t.Fatalf("scene = %#v", scene)
			}
			if test.group {
				if int32Value(scene, "sceneType") != 2 {
					t.Fatal("group sceneType is not 2")
				}
				if c2c, present := scene["c2C"].(wire.Message); !present || len(c2c) != 0 {
					t.Fatalf("group download default c2C = %#v, present %v", c2c, present)
				}
				if group, present := scene["group"].(wire.Message); !present || len(group) != 0 {
					t.Fatalf("Acidify group download group = %#v, present %v", group, present)
				}
			} else {
				c2c := childMessage(scene, "c2C")
				if int32Value(scene, "sceneType") != 1 || int32Value(c2c, "accountType") != 2 || stringValue(c2c, "targetUid") != "u_self" {
					t.Fatalf("private scene = %#v", scene)
				}
				if group, present := scene["group"].(wire.Message); !present || len(group) != 0 {
					t.Fatalf("private download default group = %#v, present %v", group, present)
				}
			}
			download := childMessage(message, "download")
			node := childMessage(download, "node")
			if stringValue(node, "fileUuid") != "uuid" || int32Value(node, "storeId") != 10 ||
				int32Value(node, "uploadTime") != 11 || int32Value(node, "ttl") != 12 ||
				int32Value(node, "subType") != 13 || int32Value(node, "appId") != 14 {
				t.Fatalf("IndexNode = %#v", node)
			}
			info := childMessage(node, "info")
			if int64Value(info, "fileSize") != 1 || stringValue(info, "fileHash") != "md5" ||
				stringValue(info, "fileSha1") != "sha1" || stringValue(info, "fileName") != "file.bin" ||
				int32Value(info, "width") != 6 || int32Value(info, "height") != 7 ||
				int32Value(info, "time") != 8 || int32Value(info, "original") != 9 {
				t.Fatalf("download FileInfo = %#v", info)
			}
			fileType := childMessage(info, "type")
			if int32Value(fileType, "type") != 2 || int32Value(fileType, "picFormat") != 3 ||
				int32Value(fileType, "videoFormat") != 4 || int32Value(fileType, "voiceFormat") != 5 {
				t.Fatalf("download FileType = %#v", fileType)
			}
			extension, present := download["download"].(wire.Message)
			if !present {
				t.Fatal("Acidify default DownloadExt is absent")
			}
			for _, name := range []string{"pic", "video", "ptt"} {
				if _, present := extension[name].(wire.Message); !present {
					t.Errorf("Acidify default DownloadExt.%s is absent", name)
				}
			}
			if _, present := childMessage(extension, "video")["busiType"]; present {
				t.Fatal("download video busiType unexpectedly has SnowLuma's explicit zero value")
			}
		})
	}
}

func TestAllRichMediaDownloadResponseURLWire(t *testing.T) {
	body := wire.MustMarshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, wire.Message{
		"respHead": wire.Message{"retCode": int32(0)},
		"download": wire.Message{
			"rKeyParam": "?rkey=abc", "rKeyTtlSecond": int32(60), "rKeyCreateTime": int32(123),
			"info": wire.Message{"domain": "cdn.example.test", "urlPath": "/media/file", "httpsPort": int32(443)},
		},
	})
	for _, test := range downloadResponseServices() {
		t.Run(test.name, func(t *testing.T) {
			envelope, err := service.EncodeOIDBEnvelope(test.command, 200, body, false)
			if err != nil {
				t.Fatal(err)
			}
			got, err := test.parse(envelope)
			if err != nil {
				t.Fatal(err)
			}
			if want := "https://cdn.example.test/media/file?rkey=abc"; got != want {
				t.Fatalf("URL = %q, want %q", got, want)
			}
		})
	}
}

type downloadResponseService struct {
	name    string
	command int32
	parse   func([]byte) (string, error)
}

func downloadResponseServices() []downloadResponseService {
	return []downloadResponseService{
		{name: "PrivateImage", command: 0x11c5, parse: RichMediaDownload.PrivateImage.Parse},
		{name: "GroupImage", command: 0x11c4, parse: RichMediaDownload.GroupImage.Parse},
		{name: "PrivateRecord", command: 0x126d, parse: RichMediaDownload.PrivateRecord.Parse},
		{name: "GroupRecord", command: 0x126e, parse: RichMediaDownload.GroupRecord.Parse},
		{name: "PrivateVideo", command: 0x11e9, parse: RichMediaDownload.PrivateVideo.Parse},
		{name: "GroupVideo", command: 0x11ea, parse: RichMediaDownload.GroupVideo.Parse},
	}
}

func TestDownloadResponseRejectsUntrustedURL(t *testing.T) {
	t.Run("business retCode", func(t *testing.T) {
		body := wire.MustMarshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, wire.Message{
			"respHead": wire.Message{"retCode": int32(99), "message": "gone"},
			"download": wire.Message{"info": wire.Message{"domain": "d", "urlPath": "/p"}},
		})
		envelope, err := service.EncodeOIDBEnvelope(0x11ea, 200, body, false)
		if err != nil {
			t.Fatal(err)
		}
		_, err = RichMediaDownload.GroupVideo.Parse(envelope)
		var internalError *service.ServiceInternalException
		if !errors.As(err, &internalError) || internalError.RetCode != 99 || internalError.RetMsg != "gone" {
			t.Fatalf("retCode error = %#v (%v)", internalError, err)
		}
	})
	for _, test := range []struct {
		name     string
		download wire.Message
	}{
		{name: "missing download"},
		{name: "missing info", download: wire.Message{}},
		{name: "missing domain", download: wire.Message{"info": wire.Message{"urlPath": "/p"}}},
		{name: "missing path", download: wire.Message{"info": wire.Message{"domain": "d"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := wire.Message{}
			if test.download != nil {
				root["download"] = test.download
			}
			body := wire.MustMarshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, root)
			envelope, err := service.EncodeOIDBEnvelope(0x11e9, 200, body, false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := RichMediaDownload.PrivateVideo.Parse(envelope); !errors.Is(err, ErrInvalidDownloadResponse) {
				t.Fatalf("error = %v, want ErrInvalidDownloadResponse", err)
			}
		})
	}
}

func TestDownloadResponseValidationErrors(t *testing.T) {
	t.Run("malformed protobuf", func(t *testing.T) {
		envelope, err := service.EncodeOIDBEnvelope(0x11e9, 200, []byte{0x1a, 0x05, 0x00}, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := RichMediaDownload.PrivateVideo.Parse(envelope); err == nil {
			t.Fatal("malformed download response unexpectedly succeeded")
		}
	})

	t.Run("OIDB rejection", func(t *testing.T) {
		rejection := wire.MustMarshal(acidifyschemas.OidbOidbSchema, wire.Message{
			"command": int32(0x11e9), "service": int32(200), "result": int32(42), "message": "denied",
		})
		_, err := RichMediaDownload.PrivateVideo.Parse(rejection)
		var oidbError *service.OidbException
		if !errors.As(err, &oidbError) || oidbError.OidbResult != 42 {
			t.Fatalf("OIDB rejection error = %#v (%v)", oidbError, err)
		}
	})
}
