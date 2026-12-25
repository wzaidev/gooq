package media

import (
	"bytes"
	"errors"
	"reflect"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

func TestAllRichMediaUploadCommandAndRequestWire(t *testing.T) {
	randomID := int64(-0x0102030405060708)
	image := ImageUploadRequest{
		SelfUID: "u_self", GroupUIN: 123456789, ClientRandomID: &randomID,
		ImageSize: 123456, ImageMD5: "aBcD09eF", ImageSHA1: "1122334455667788",
		ImageExt: ".png", Width: 640, Height: 480, PicFormat: 7, SubType: 1,
	}
	record := RecordUploadRequest{
		SelfUID: "u_self", GroupUIN: 123456789, ClientRandomID: &randomID,
		AudioSize: 2222, AudioMD5: "a0b1c2d3", AudioSHA1: "e4f5a6b7", AudioDuration: 9,
	}
	video := VideoUploadRequest{
		SelfUID: "u_self", GroupUIN: 123456789, ClientRandomID: &randomID,
		VideoSize: 999999, VideoMD5: "11112222", VideoSHA1: "33334444",
		VideoWidth: 1920, VideoHeight: 1080, VideoDuration: 31,
		ThumbnailSize: 8888, ThumbnailMD5: "55556666", ThumbnailSHA1: "77778888",
		ThumbnailExt: "jpg", ThumbnailPicFormat: 5,
	}
	tests := []struct {
		name          string
		command       string
		actualCommand string
		oidbCommand   int32
		build         func() ([]byte, error)
		requestID     int32
		business      int32
		compat        int32
		group         bool
		checkUpload   func(*testing.T, wire.Message)
	}{
		{name: "PrivateImage", command: CommandPrivateImageUpload, actualCommand: RichMediaUpload.PrivateImage.Command(), oidbCommand: 0x11c5,
			build:     func() ([]byte, error) { return RichMediaUpload.PrivateImage.Build(image) },
			requestID: 1, business: 1, compat: 1, checkUpload: checkImageUpload(false)},
		{name: "GroupImage", command: CommandGroupImageUpload, actualCommand: RichMediaUpload.GroupImage.Command(), oidbCommand: 0x11c4,
			build:     func() ([]byte, error) { return RichMediaUpload.GroupImage.Build(image) },
			requestID: 1, business: 1, compat: 2, group: true, checkUpload: checkImageUpload(true)},
		{name: "PrivateRecord", command: CommandPrivateRecordUpload, actualCommand: RichMediaUpload.PrivateRecord.Command(), oidbCommand: 0x126d,
			build:     func() ([]byte, error) { return RichMediaUpload.PrivateRecord.Build(record) },
			requestID: 4, business: 3, compat: 1, checkUpload: checkRecordUpload(false)},
		{name: "GroupRecord", command: CommandGroupRecordUpload, actualCommand: RichMediaUpload.GroupRecord.Command(), oidbCommand: 0x126e,
			build:     func() ([]byte, error) { return RichMediaUpload.GroupRecord.Build(record) },
			requestID: 1, business: 3, compat: 2, group: true, checkUpload: checkRecordUpload(true)},
		{name: "PrivateVideo", command: CommandPrivateVideoUpload, actualCommand: RichMediaUpload.PrivateVideo.Command(), oidbCommand: 0x11e9,
			build:     func() ([]byte, error) { return RichMediaUpload.PrivateVideo.Build(video) },
			requestID: 3, business: 2, compat: 2, checkUpload: checkVideoUpload},
		{name: "GroupVideo", command: CommandGroupVideoUpload, actualCommand: RichMediaUpload.GroupVideo.Command(), oidbCommand: 0x11ea,
			build:     func() ([]byte, error) { return RichMediaUpload.GroupVideo.Build(video) },
			requestID: 3, business: 2, compat: 2, group: true, checkUpload: checkVideoUpload},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.actualCommand != test.command {
				t.Fatalf("Command() = %q, want %q", test.actualCommand, test.command)
			}
			encoded, err := test.build()
			if err != nil {
				t.Fatal(err)
			}
			envelope, err := service.DecodeOIDBEnvelope(encoded)
			if err != nil {
				t.Fatal(err)
			}
			if envelope.Command != test.oidbCommand || envelope.Service != 100 || !envelope.Reserved {
				t.Fatalf("OIDB envelope = command %#x service %d reserved %v", envelope.Command, envelope.Service, envelope.Reserved)
			}
			message, err := wire.Unmarshal(acidifyschemas.MessageMediaNTV2RichMediaReqSchema, envelope.Body)
			if err != nil {
				t.Fatal(err)
			}
			checkKotlinDefaultRequestFields(t, message)
			head := childMessage(message, "reqHead")
			common := childMessage(head, "common")
			if int32Value(common, "requestId") != test.requestID || int32Value(common, "command") != 100 {
				t.Fatalf("common head = %#v", common)
			}
			if int32Value(childMessage(head, "client"), "agentType") != 2 {
				t.Fatal("client.agentType is not 2")
			}
			scene := childMessage(head, "scene")
			if int32Value(scene, "requestType") != 2 || int32Value(scene, "businessType") != test.business {
				t.Fatalf("scene = %#v", scene)
			}
			if test.group {
				if int32Value(scene, "sceneType") != 2 || int64Value(childMessage(scene, "group"), "groupUin") != 123456789 {
					t.Fatalf("group scene = %#v", scene)
				}
				if c2c, present := scene["c2C"].(wire.Message); !present || len(c2c) != 0 {
					t.Fatalf("group upload default c2C = %#v, present %v", c2c, present)
				}
			} else {
				c2c := childMessage(scene, "c2C")
				if int32Value(scene, "sceneType") != 1 || int32Value(c2c, "accountType") != 2 || stringValue(c2c, "targetUid") != "u_self" {
					t.Fatalf("private scene = %#v", scene)
				}
				if group, present := scene["group"].(wire.Message); !present || len(group) != 0 {
					t.Fatalf("private upload default group = %#v, present %v", group, present)
				}
			}
			upload := childMessage(message, "upload")
			if value, _ := upload["tryFastUploadCompleted"].(bool); !value {
				t.Fatal("tryFastUploadCompleted is not true")
			}
			if int64Value(upload, "clientRandomId") != randomID || int32Value(upload, "compatQMsgSceneType") != test.compat {
				t.Fatalf("upload common fields = %#v", upload)
			}
			if _, present := upload["srvSendMsg"]; present {
				t.Fatal("default srvSendMsg was unexpectedly encoded")
			}
			if _, present := upload["noNeedCompatMsg"]; present {
				t.Fatal("default noNeedCompatMsg was unexpectedly encoded")
			}
			test.checkUpload(t, upload)
		})
	}
}

func checkImageUpload(group bool) func(*testing.T, wire.Message) {
	return func(t *testing.T, upload wire.Message) {
		infos := messageList(upload, "uploadInfo")
		if len(infos) != 1 {
			t.Fatalf("uploadInfo count = %d, want 1", len(infos))
		}
		info := childMessage(infos[0], "fileInfo")
		if int64Value(info, "fileSize") != 123456 || stringValue(info, "fileHash") != "aBcD09eF" ||
			stringValue(info, "fileSha1") != "1122334455667788" || stringValue(info, "fileName") != "ABCD09EF.png" ||
			int32Value(info, "width") != 640 || int32Value(info, "height") != 480 || int32Value(info, "original") != 1 {
			t.Fatalf("image FileInfo = %#v", info)
		}
		fileType := childMessage(info, "type")
		if int32Value(fileType, "type") != 1 || int32Value(fileType, "picFormat") != 7 {
			t.Fatalf("image FileType = %#v", fileType)
		}
		pic := childMessage(childMessage(upload, "extBizInfo"), "pic")
		if int32Value(pic, "bizType") != 1 || stringValue(pic, "textSummary") != "[动画表情]" {
			t.Fatalf("image ExtBizInfo = %#v", pic)
		}
		reserveName := "bytesPbReserveC2C"
		absentName := "bytesPbReserveTroop"
		if group {
			reserveName, absentName = absentName, reserveName
		}
		if int32Value(childMessage(pic, reserveName), "subType") != 1 {
			t.Fatalf("image %s missing", reserveName)
		}
		if reserve, present := pic[absentName].(wire.Message); !present || len(reserve) != 0 {
			t.Fatalf("image default %s = %#v, present %v", absentName, reserve, present)
		}
	}
}

func checkRecordUpload(group bool) func(*testing.T, wire.Message) {
	return func(t *testing.T, upload wire.Message) {
		infos := messageList(upload, "uploadInfo")
		if len(infos) != 1 {
			t.Fatalf("uploadInfo count = %d, want 1", len(infos))
		}
		info := childMessage(infos[0], "fileInfo")
		if int64Value(info, "fileSize") != 2222 || stringValue(info, "fileHash") != "a0b1c2d3" ||
			stringValue(info, "fileSha1") != "e4f5a6b7" || stringValue(info, "fileName") != "a0b1c2d3.amr" ||
			int32Value(info, "time") != 9 {
			t.Fatalf("record FileInfo = %#v", info)
		}
		fileType := childMessage(info, "type")
		if int32Value(fileType, "type") != 3 || int32Value(fileType, "voiceFormat") != 1 {
			t.Fatalf("record FileType = %#v", fileType)
		}
		ptt := childMessage(childMessage(upload, "extBizInfo"), "ptt")
		if group {
			assertBytes(t, ptt, "bytesPbReserve", []byte{0x08, 0x00, 0x38, 0x00})
			assertBytes(t, ptt, "bytesGeneralFlags", []byte{0x9a, 0x01, 0x07, 0xaa, 0x03, 0x04, 0x08, 0x08, 0x12, 0x00})
			assertBytes(t, ptt, "bytesReserve", []byte{})
			assertBytes(t, ptt, "waveform", []byte{})
		} else {
			assertBytes(t, ptt, "bytesReserve", []byte{0x08, 0x00, 0x38, 0x00})
			assertBytes(t, ptt, "bytesGeneralFlags", []byte{0x9a, 0x01, 0x0b, 0xaa, 0x03, 0x08, 0x08, 0x04, 0x12, 0x04, 0x00, 0x00, 0x00, 0x00})
			assertBytes(t, ptt, "bytesPbReserve", []byte{})
			assertBytes(t, ptt, "waveform", []byte{})
		}
	}
}

func checkVideoUpload(t *testing.T, upload wire.Message) {
	infos := messageList(upload, "uploadInfo")
	if len(infos) != 2 {
		t.Fatalf("uploadInfo count = %d, want 2", len(infos))
	}
	video := childMessage(infos[0], "fileInfo")
	if int64Value(video, "fileSize") != 999999 || stringValue(video, "fileHash") != "11112222" ||
		stringValue(video, "fileSha1") != "33334444" || stringValue(video, "fileName") != "video.mp4" ||
		int32Value(video, "width") != 1920 || int32Value(video, "height") != 1080 || int32Value(video, "time") != 31 {
		t.Fatalf("video FileInfo = %#v", video)
	}
	if int32Value(childMessage(video, "type"), "type") != 2 {
		t.Fatal("video FileType.type is not 2")
	}
	thumbnail := childMessage(infos[1], "fileInfo")
	if int64Value(thumbnail, "fileSize") != 8888 || stringValue(thumbnail, "fileHash") != "55556666" ||
		stringValue(thumbnail, "fileSha1") != "77778888" || stringValue(thumbnail, "fileName") != "video.jpg" ||
		int32Value(thumbnail, "width") != 1920 || int32Value(thumbnail, "height") != 1080 {
		t.Fatalf("thumbnail FileInfo = %#v", thumbnail)
	}
	thumbnailType := childMessage(thumbnail, "type")
	if int32Value(thumbnailType, "type") != 1 || int32Value(thumbnailType, "picFormat") != 5 {
		t.Fatalf("thumbnail FileType = %#v", thumbnailType)
	}
	if int32Value(infos[1], "subFileType") != 100 {
		t.Fatal("thumbnail subFileType is not 100")
	}
	ext := childMessage(upload, "extBizInfo")
	assertBytes(t, childMessage(ext, "video"), "bytesPbReserve", []byte{0x80, 0x01, 0x00})
	pic, picPresent := ext["pic"].(wire.Message)
	if !picPresent {
		t.Fatal("default video pic extension is absent")
	}
	if _, present := pic["bizType"]; present {
		t.Fatal("default video pic.bizType was unexpectedly encoded")
	}
	ptt, pttPresent := ext["ptt"].(wire.Message)
	if !pttPresent {
		t.Fatal("default video ptt extension is absent")
	}
	assertBytes(t, ptt, "bytesReserve", []byte{})
	assertBytes(t, ptt, "bytesPbReserve", []byte{})
	assertBytes(t, ptt, "bytesGeneralFlags", []byte{})
}

func TestImageUploadSummaryRules(t *testing.T) {
	for _, test := range []struct {
		name    string
		subType int32
		summary string
		want    string
	}{
		{name: "ordinary default", want: "[图片]"},
		{name: "sticker default", subType: 1, want: "[动画表情]"},
		{name: "explicit", subType: 1, summary: "custom", want: "custom"},
	} {
		t.Run(test.name, func(t *testing.T) {
			zero := int64(0)
			encoded, err := RichMediaUpload.PrivateImage.Build(ImageUploadRequest{
				ClientRandomID: &zero, SubType: test.subType, TextSummary: test.summary, ImageExt: ".jpg",
			})
			if err != nil {
				t.Fatal(err)
			}
			envelope, err := service.DecodeOIDBEnvelope(encoded)
			if err != nil {
				t.Fatal(err)
			}
			message, err := wire.Unmarshal(acidifyschemas.MessageMediaNTV2RichMediaReqSchema, envelope.Body)
			if err != nil {
				t.Fatal(err)
			}
			pic := childMessage(childMessage(childMessage(message, "upload"), "extBizInfo"), "pic")
			if got := stringValue(pic, "textSummary"); got != test.want {
				t.Fatalf("textSummary = %q, want %q", got, test.want)
			}
			if _, present := childMessage(message, "upload")["clientRandomId"]; present {
				t.Fatal("explicit zero clientRandomId should use normal proto3 zero omission")
			}
		})
	}
}

func TestAllRichMediaUploadResponseWire(t *testing.T) {
	body := wire.MustMarshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, wire.Message{
		"respHead": wire.Message{"retCode": int32(0)},
		"upload": wire.Message{
			"uKey": "upload-key", "uKeyTtlSecond": int32(3600),
			"iPv4s":  []wire.Message{{"outIP": int32(1), "outPort": int32(2), "inIP": int32(3), "inPort": int32(4), "iPType": int32(5)}},
			"iPv6s":  []wire.Message{{"outIP": []byte{1, 2}, "outPort": int32(6), "inIP": []byte{3, 4}, "inPort": int32(7), "iPType": int32(8)}},
			"msgSeq": int64(1234567890123), "msgInfoBuf": []byte{9, 10}, "compatQMsg": []byte{11, 12},
			"ext": []wire.Message{{"subType": int32(13), "extType": int32(14), "extValue": []byte{15, 16}}},
			"subFileInfos": []wire.Message{{
				"subType": int32(100), "uKey": "thumb-key", "uKeyTtlSecond": int32(7200),
				"iPv4s": []wire.Message{{"outIP": int32(17)}},
				"iPv6s": []wire.Message{{"outIP": []byte{18}}},
			}},
		},
	})
	want := UploadResponse{
		UKey: "upload-key", UKeyTTLSecond: 3600,
		IPv4s:  []IPv4{{OutIP: 1, OutPort: 2, InIP: 3, InPort: 4, IPType: 5}},
		IPv6s:  []IPv6{{OutIP: []byte{1, 2}, OutPort: 6, InIP: []byte{3, 4}, InPort: 7, IPType: 8}},
		MsgSeq: 1234567890123, MsgInfoBuf: []byte{9, 10}, CompatQMsg: []byte{11, 12},
		Ext: []RichMediaStorageTransInfo{{SubType: 13, ExtType: 14, ExtValue: []byte{15, 16}}},
		SubFileInfos: []SubFileInfo{{SubType: 100, UKey: "thumb-key", UKeyTTLSecond: 7200,
			IPv4s: []IPv4{{OutIP: 17}}, IPv6s: []IPv6{{OutIP: []byte{18}}}}},
	}
	for _, test := range uploadResponseServices() {
		t.Run(test.name, func(t *testing.T) {
			envelope, err := service.EncodeOIDBEnvelope(test.command, 100, body, false)
			if err != nil {
				t.Fatal(err)
			}
			got, err := test.parse(envelope)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("UploadResponse mismatch\n got: %#v\nwant: %#v", got, want)
			}
		})
	}
}

type uploadResponseService struct {
	name    string
	command int32
	parse   func([]byte) (UploadResponse, error)
}

func uploadResponseServices() []uploadResponseService {
	return []uploadResponseService{
		{name: "PrivateImage", command: 0x11c5, parse: RichMediaUpload.PrivateImage.Parse},
		{name: "GroupImage", command: 0x11c4, parse: RichMediaUpload.GroupImage.Parse},
		{name: "PrivateRecord", command: 0x126d, parse: RichMediaUpload.PrivateRecord.Parse},
		{name: "GroupRecord", command: 0x126e, parse: RichMediaUpload.GroupRecord.Parse},
		{name: "PrivateVideo", command: 0x11e9, parse: RichMediaUpload.PrivateVideo.Parse},
		{name: "GroupVideo", command: 0x11ea, parse: RichMediaUpload.GroupVideo.Parse},
	}
}

func TestUploadResponseErrors(t *testing.T) {
	envelope, err := service.EncodeOIDBEnvelope(0x11c5, 100, []byte{0x12, 0x05, 0x00}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RichMediaUpload.PrivateImage.Parse(envelope); err == nil {
		t.Fatal("malformed upload response unexpectedly succeeded")
	}
	rejection := wire.MustMarshal(acidifyschemas.OidbOidbSchema, wire.Message{
		"command": int32(0x11c5), "service": int32(100), "result": int32(42), "message": "denied",
	})
	_, err = RichMediaUpload.PrivateImage.Parse(rejection)
	var oidbError *service.OidbException
	if !errors.As(err, &oidbError) || oidbError.OidbResult != 42 || oidbError.OidbErrorMsg != "denied" {
		t.Fatalf("OIDB rejection error = %#v (%v)", oidbError, err)
	}
}

func checkKotlinDefaultRequestFields(t *testing.T, message wire.Message) {
	t.Helper()
	for _, name := range []string{
		"reqHead", "upload", "download", "downloadRKey", "delete", "uploadCompleted",
		"msgInfoAuth", "uploadKeyRenewal", "downloadSafe",
	} {
		if _, present := message[name].(wire.Message); !present {
			t.Errorf("non-null Kotlin default message %s is absent", name)
		}
	}
	assertBytes(t, message, "extension", []byte{})
}

func assertBytes(t *testing.T, message wire.Message, name string, want []byte) {
	t.Helper()
	got, present := message[name].([]byte)
	if !present {
		t.Fatalf("%s is absent, want %x", name, want)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s = %x, want %x", name, got, want)
	}
}
