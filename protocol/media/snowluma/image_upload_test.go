package snowluma

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/protocol/ext"
	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func imageTestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewNRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

func imageTestSource(data []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
}

func imageTestResponse(body wire.Message) wire.Message {
	return wire.Message{"msgInfo": wire.Message{"msgInfoBody": []wire.Message{body}}}
}

func TestImagePrepareSniffsBytesAndNamesFromSource(t *testing.T) {
	data := imageTestPNG(t, 3, 2)
	service := ImageService{MaxBytes: 1 << 20}
	prepared, err := service.Prepare(context.Background(), ImageInput{Source: imageTestSource(data), SubType: 1})
	if err != nil {
		t.Fatal(err)
	}
	hashes := ComputeMediaHashes(data)
	if !bytes.Equal(prepared.Body.Bytes, data) || prepared.Body.Size != int64(len(data)) || prepared.FastOnly {
		t.Fatalf("source body was not retained: %#v", prepared.Body)
	}
	if prepared.PicFormat != 1001 || prepared.Width != 3 || prepared.Height != 2 {
		t.Fatalf("sniffed format = %#v", prepared)
	}
	if prepared.Hashes.MD5Hex != hashes.MD5Hex || prepared.Hashes.SHA1Hex != hashes.SHA1Hex {
		t.Fatalf("hashes = %#v", prepared.Hashes)
	}
	if prepared.FileName != hashes.MD5Hex+".png" || prepared.Summary != "[动画表情]" {
		t.Fatalf("derived metadata = %#v", prepared)
	}

	// The filename extension is not trusted for format detection, while the
	// loaded local basename remains SnowLuma's preferred source filename.
	path := filepath.Join(t.TempDir(), "actually-a-png.jpg")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	local, err := service.Prepare(context.Background(), ImageInput{Source: path})
	if err != nil {
		t.Fatal(err)
	}
	if local.FileName != "actually-a-png.jpg" || local.PicFormat != 1001 || local.Summary != "[图片]" {
		t.Fatalf("local source metadata = %#v", local)
	}
	explicit, err := service.Prepare(context.Background(), ImageInput{Source: path, FileName: "chosen.bin", Summary: "custom"})
	if err != nil {
		t.Fatal(err)
	}
	if explicit.FileName != "chosen.bin" || explicit.Summary != "custom" {
		t.Fatalf("explicit metadata was not preferred: %#v", explicit)
	}

	if _, err := service.Prepare(context.Background(), ImageInput{}); err == nil || !strings.Contains(err.Error(), "image source is empty") {
		t.Fatalf("empty source error = %v", err)
	}
	if _, err := service.Prepare(context.Background(), ImageInput{Source: "base64://A"}); err == nil {
		t.Fatal("invalid base64 source unexpectedly succeeded")
	}
}

func TestImagePrepareFingerprintDefaultsAndValidation(t *testing.T) {
	md5Hex := strings.Repeat("a1", 16)
	sha1Hex := strings.Repeat("b2", 20)
	prepared, err := (ImageService{}).Prepare(context.Background(), ImageInput{
		NoByteFallback: true, MD5Hex: md5Hex, SHA1Hex: sha1Hex, FileSize: 123,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !prepared.FastOnly || prepared.Body.Size != 0 || prepared.Body.Bytes != nil {
		t.Fatalf("fast-only body = %#v", prepared.Body)
	}
	if prepared.FileName != md5Hex+".jpg" || prepared.PicFormat != 1000 || prepared.Summary != "[图片]" || prepared.FileSize != 123 {
		t.Fatalf("fingerprint defaults = %#v", prepared)
	}
	if len(prepared.Hashes.MD5) != 16 || len(prepared.Hashes.SHA1) != 20 {
		t.Fatalf("decoded fingerprints = %#v", prepared.Hashes)
	}
	for _, input := range []ImageInput{
		{NoByteFallback: true, SHA1Hex: sha1Hex},
		{NoByteFallback: true, MD5Hex: md5Hex},
	} {
		if _, err := (ImageService{}).Prepare(context.Background(), input); err == nil || !strings.Contains(err.Error(), "requires md5Hex + sha1Hex") {
			t.Fatalf("incomplete fingerprint error = %v", err)
		}
	}
	if _, err := (ImageService{}).Prepare(context.Background(), ImageInput{
		NoByteFallback: true, MD5Hex: "not-hex", SHA1Hex: sha1Hex,
	}); err == nil || !strings.Contains(err.Error(), "invalid hexadecimal fingerprint") {
		t.Fatalf("invalid fingerprint error = %v", err)
	}
}

func TestBuildImageUploadGroupAndPrivateReserveShapes(t *testing.T) {
	image, err := prepareImageFingerprint(ImageInput{
		NoByteFallback: true, MD5Hex: strings.Repeat("01", 16), SHA1Hex: strings.Repeat("23", 20),
		FileName: "sticker.png", FileSize: 321, Width: 64, Height: 32, PicFormat: 1001, SubType: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	params, uploads, err := BuildImageUpload(image, true, uint64(12345))
	if err != nil {
		t.Fatal(err)
	}
	if params.OIDBCmd != 0x11c4 || !params.IsGroup || params.TargetIDOrUID != uint64(12345) || params.TempGroupID != nil ||
		params.RequestID != 1 || params.BusinessType != 1 || params.CompatQmsgSceneType != 2 || params.Label != "image" {
		t.Fatalf("group request head = %#v", params)
	}
	wantUploadInfo := []wire.Message{{
		"fileInfo": wire.Message{
			"fileSize": uint32(321), "fileHash": strings.Repeat("01", 16), "fileSha1": strings.Repeat("23", 20),
			"fileName": "sticker.png",
			"type":     wire.Message{"type": uint32(1), "picFormat": uint32(1001), "videoFormat": uint32(0), "voiceFormat": uint32(0)},
			"width":    uint32(64), "height": uint32(32), "time": uint32(0), "original": uint32(1),
		},
		"subFileType": uint32(0),
	}}
	if !reflect.DeepEqual(params.UploadInfo, wantUploadInfo) {
		t.Fatalf("group uploadInfo = %#v", params.UploadInfo)
	}
	wantGroupPic := wire.Message{
		"bizType": uint32(1), "textSummary": "[动画表情]",
		"extData": wire.Message{"subType": uint32(1), "textSummary": "[动画表情]"},
	}
	if !reflect.DeepEqual(messageField(params.ExtBizInfo, "pic"), wantGroupPic) {
		t.Fatalf("group pic = %#v", messageField(params.ExtBizInfo, "pic"))
	}
	if _, present := messageField(params.ExtBizInfo, "pic")["bytesPbReserveC2c"]; present {
		t.Fatal("group pic unexpectedly contains a C2C reserve")
	}
	wantOtherExt := wire.Message{
		"video": wire.Message{"bytesPbReserve": []byte{}},
		"ptt":   wire.Message{"bytesReserve": []byte{}, "bytesPbReserve": []byte{}, "bytesGeneralFlags": []byte{}},
	}
	for _, name := range []string{"video", "ptt"} {
		if !reflect.DeepEqual(messageField(params.ExtBizInfo, name), messageField(wantOtherExt, name)) {
			t.Fatalf("group %s extension = %#v", name, params.ExtBizInfo[name])
		}
	}
	if len(uploads) != 1 || uploads[0].CommandID != GroupImageCommandID || uploads[0].SubFileInfoSource != nil ||
		uploads[0].SubFileInfoIndex != 0 || uploads[0].Body.Size != 0 || uploads[0].FastOnlyError != "image fast-upload not available (server requires bytes)" {
		t.Fatalf("group upload descriptor = %#v", uploads)
	}
	if len(uploads[0].SHA1Blocks) != 1 || !bytes.Equal(uploads[0].SHA1Blocks[0], image.Hashes.SHA1) || !bytes.Equal(uploads[0].MD5, image.Hashes.MD5) {
		t.Fatalf("group upload hashes = %#v", uploads[0])
	}

	tempGroup := uint64(777)
	private, privateUploads, err := BuildImageUpload(image, false, "friend-uid", &tempGroup)
	if err != nil {
		t.Fatal(err)
	}
	if private.OIDBCmd != 0x11c5 || private.IsGroup || private.TargetIDOrUID != "friend-uid" || private.TempGroupID != &tempGroup ||
		private.CompatQmsgSceneType != 1 || privateUploads[0].CommandID != PrivateImageCommandID {
		t.Fatalf("private request = %#v uploads=%#v", private, privateUploads)
	}
	privatePic := messageField(private.ExtBizInfo, "pic")
	if _, present := privatePic["extData"]; present {
		t.Fatal("private pic unexpectedly contains group extData")
	}
	summary := []byte("[动画表情]")
	wantReserve := append([]byte{0x08, 0x01, 0x42, byte(len(summary))}, summary...)
	if got := bytesField(privatePic, "bytesPbReserveC2c"); !bytes.Equal(got, wantReserve) {
		t.Fatalf("C2C reserve = %x, want %x", got, wantReserve)
	}
	decodedReserve, err := wire.Unmarshal(proton.ElementNotOnlineImagePbReserveSchema, bytesField(privatePic, "bytesPbReserveC2c"))
	if err != nil {
		t.Fatal(err)
	}
	if uint32Field(decodedReserve, "subType") != 1 || stringField(decodedReserve, "summary") != "[动画表情]" {
		t.Fatalf("decoded C2C reserve = %#v", decodedReserve)
	}
}

func TestImageUploadGroupFinalizesModernMsgInfoAndUpdatesSource(t *testing.T) {
	data := imageTestPNG(t, 5, 4)
	hashes := ComputeMediaHashes(data)
	response := wire.Message{
		"uKey": "group-upload-key",
		"msgInfo": wire.Message{
			"msgInfoBody": []wire.Message{{
				"index": wire.Message{
					"fileUuid": "group-resource-uuid",
					"info":     wire.Message{"fileHash": "server-hash", "fileName": "server-name"},
				},
				"picture": wire.Message{
					"domain": "cdn.example.test", "urlPath": "/download",
					"ext": wire.Message{"originalParameter": "?rkey=group-key"},
				},
				"fileExist":    true,
				"responseOnly": wire.Message{"must": "not leak"},
			}},
			"extBizInfo": wire.Message{
				"pic": wire.Message{
					"bizType": uint32(0), "textSummary": "cached", "fromScene": uint32(7),
					"extData": wire.Message{"subType": uint32(0), "textSummary": "cached"},
				},
				"video":    wire.Message{"bytesPbReserve": []byte{1}},
				"ptt":      wire.Message{"bytesReserve": []byte{2}},
				"busiType": uint32(9),
			},
		},
	}
	var captured ext.Ntv2UploadRequestParams
	highway := &recordingHighway{}
	service := ImageService{Pipeline: Pipeline{
		Requester: requesterFunc(func(_ context.Context, params ext.Ntv2UploadRequestParams) (wire.Message, error) {
			captured = params
			return response, nil
		}),
		Highway: highway, RandomID: func() uint64 { return 0x1234 },
	}, MaxBytes: 1 << 20}
	input := ImageInput{Source: imageTestSource(data), FileID: "old-id", ImageURL: "old-url", SubType: 1}
	result, err := service.UploadAndUpdate(context.Background(), true, uint64(99), &input)
	if err != nil {
		t.Fatal(err)
	}
	if !captured.TryFast || captured.ClientRandomID != 0x1234 || captured.OIDBCmd != 0x11c4 {
		t.Fatalf("pipeline request = %#v", captured)
	}
	if len(highway.requests) != 1 || highway.requests[0].CommandID != GroupImageCommandID ||
		!bytes.Equal(highway.requests[0].Body.Bytes, data) || !bytes.Equal(highway.requests[0].MD5, hashes.MD5) {
		t.Fatalf("Highway requests = %#v", highway.requests)
	}
	if result.ImageURL != "https://cdn.example.test/download?rkey=group-key" {
		t.Fatalf("image URL = %q", result.ImageURL)
	}
	if result.FileID != "group-resource-uuid" || stringField(result.MediaNode, "fileUuid") != "group-resource-uuid" {
		t.Fatalf("server resource identity = %#v", result)
	}
	if input.ImageURL != result.ImageURL || input.FileID != hashes.MD5Hex+".png" || input.FileName != hashes.MD5Hex+".png" ||
		input.MD5Hex != hashes.MD5Hex || input.SHA1Hex != hashes.SHA1Hex || input.FileSize != int64(len(data)) ||
		input.Width != 5 || input.Height != 4 || input.PicFormat != 1001 || input.SubType != 1 || input.Summary != "[动画表情]" {
		t.Fatalf("self-sent metadata = %#v", input)
	}
	if input.Source == "" {
		t.Fatal("self-sent update discarded the original source")
	}

	modern, err := wire.Unmarshal(proton.HighwayEncodableMediaMsgInfoSchema, result.MsgInfo)
	if err != nil {
		t.Fatal(err)
	}
	bodies := messagesField(modern, "msgInfoBody")
	if len(bodies) != 1 || stringField(messageField(bodies[0], "index"), "fileUuid") != "group-resource-uuid" {
		t.Fatalf("modern bodies = %#v", bodies)
	}
	if _, present := bodies[0]["responseOnly"]; present {
		t.Fatal("response-only MsgInfo body data leaked into the modern element")
	}
	if value, ok := bodies[0]["fileExist"].(bool); !ok || !value {
		t.Fatalf("modern fileExist = %#v", bodies[0]["fileExist"])
	}
	extInfo := messageField(modern, "extBizInfo")
	pic := messageField(extInfo, "pic")
	if uint32Field(pic, "bizType") != 1 || stringField(pic, "textSummary") != "[动画表情]" || uint32Field(pic, "fromScene") != 7 {
		t.Fatalf("modern requested pic = %#v", pic)
	}
	if got := messageField(pic, "extData"); uint32Field(got, "subType") != 1 || stringField(got, "textSummary") != "[动画表情]" {
		t.Fatalf("modern group extData = %#v", got)
	}
	if uint32Field(extInfo, "busiType") != 9 || !bytes.Equal(bytesField(messageField(extInfo, "video"), "bytesPbReserve"), []byte{1}) ||
		!bytes.Equal(bytesField(messageField(extInfo, "ptt"), "bytesReserve"), []byte{2}) {
		t.Fatalf("modern response extensions = %#v", extInfo)
	}
	common := messageField(ImageCommonElement(true, result.MsgInfo), "commonElem")
	if int32(common["serviceType"].(int32)) != 48 || uint32Field(common, "businessType") != 20 || !bytes.Equal(bytesField(common, "pbElem"), result.MsgInfo) {
		t.Fatalf("group common element = %#v", common)
	}
	privateCommon := messageField(ImageCommonElement(false, result.MsgInfo), "commonElem")
	if uint32Field(privateCommon, "businessType") != 10 {
		t.Fatalf("private common element = %#v", privateCommon)
	}
}

func TestImageFastOnlyUploadUsesUUIDURLAndPrivateReserve(t *testing.T) {
	md5Hex := strings.Repeat("aa", 16)
	sha1Hex := strings.Repeat("bb", 20)
	response := imageTestResponse(wire.Message{"index": wire.Message{"fileUuid": "c2c / + ?"}})
	var captured ext.Ntv2UploadRequestParams
	tempGroup := uint64(456)
	service := ImageService{Pipeline: Pipeline{Requester: requesterFunc(func(_ context.Context, params ext.Ntv2UploadRequestParams) (wire.Message, error) {
		captured = params
		return response, nil
	})}}
	input := ImageInput{
		NoByteFallback: true, MD5Hex: md5Hex, SHA1Hex: sha1Hex, FileSize: 88,
		Width: 10, Height: 20, PicFormat: 1002, SubType: 1,
	}
	result, err := service.UploadAndUpdate(context.Background(), false, "friend", &input, &tempGroup)
	if err != nil {
		t.Fatal(err)
	}
	if captured.TempGroupID != &tempGroup || captured.OIDBCmd != 0x11c5 {
		t.Fatalf("private temp-session request = %#v", captured)
	}
	wantURL := "https://multimedia.nt.qq.com.cn/download?appid=1406&fileid=c2c%20%2F%20%2B%20%3F"
	if result.ImageURL != wantURL || input.ImageURL != wantURL {
		t.Fatalf("C2C UUID URL = %q, input %q", result.ImageURL, input.ImageURL)
	}
	if input.FileID != md5Hex+".jpg" || input.FileName != md5Hex+".jpg" || input.FileSize != 88 || input.Width != 10 || input.Height != 20 || input.PicFormat != 1002 {
		t.Fatalf("fast-only self-sent metadata = %#v", input)
	}
	modern, err := wire.Unmarshal(proton.HighwayEncodableMediaMsgInfoSchema, result.MsgInfo)
	if err != nil {
		t.Fatal(err)
	}
	pic := messageField(messageField(modern, "extBizInfo"), "pic")
	reserve, err := wire.Unmarshal(proton.ElementNotOnlineImagePbReserveSchema, bytesField(pic, "bytesPbReserveC2c"))
	if err != nil {
		t.Fatal(err)
	}
	if uint32Field(reserve, "subType") != 1 || stringField(reserve, "summary") != "[动画表情]" {
		t.Fatalf("final private reserve = %#v", reserve)
	}
	if got := NTImageURLFromMsgInfo(wire.Message{"index": wire.Message{"fileUuid": "group/id"}}, true); got !=
		"https://multimedia.nt.qq.com.cn/download?appid=1407&fileid=group%2Fid" {
		t.Fatalf("group UUID URL = %q", got)
	}
}

func TestImageFastOnlyServerRequiringBytesFailsWithoutMetadataUpdate(t *testing.T) {
	input := ImageInput{
		NoByteFallback: true, MD5Hex: strings.Repeat("aa", 16), SHA1Hex: strings.Repeat("bb", 20),
		FileSize: 100, ImageURL: "old-url", FileID: "old-id",
	}
	before := input
	response := imageTestResponse(wire.Message{"index": wire.Message{"fileUuid": "resource"}})
	response["uKey"] = "bytes-required"
	highway := &recordingHighway{}
	service := ImageService{Pipeline: Pipeline{
		Requester: requesterFunc(func(context.Context, ext.Ntv2UploadRequestParams) (wire.Message, error) { return response, nil }),
		Highway:   highway,
	}}
	result, err := service.UploadAndUpdate(context.Background(), true, uint64(1), &input)
	if err == nil || err.Error() != "image fast-upload not available (server requires bytes)" {
		t.Fatalf("fast-only required-bytes error = %v", err)
	}
	if len(result.MsgInfo) != 0 || result.ImageURL != "" || len(highway.requests) != 0 {
		t.Fatalf("failed fast-only upload produced output: result=%#v Highway=%#v", result, highway.requests)
	}
	if !reflect.DeepEqual(input, before) {
		t.Fatalf("failed upload mutated source: before=%#v after=%#v", before, input)
	}
}

func TestImageUploadMissingDownloadReferenceIsFailure(t *testing.T) {
	for _, test := range []struct {
		name     string
		response wire.Message
	}{
		{name: "no msgInfo body", response: wire.Message{"msgInfo": wire.Message{}}},
		{name: "no path or UUID", response: imageTestResponse(wire.Message{"index": wire.Message{"fileUuid": ""}})},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := ImageInput{
				NoByteFallback: true, MD5Hex: strings.Repeat("aa", 16), SHA1Hex: strings.Repeat("bb", 20),
				ImageURL: "old-url", FileID: "old-id",
			}
			before := input
			service := ImageService{Pipeline: Pipeline{Requester: requesterFunc(func(context.Context, ext.Ntv2UploadRequestParams) (wire.Message, error) {
				return test.response, nil
			})}}
			result, err := service.UploadAndUpdate(context.Background(), false, "friend", &input)
			if err == nil || !strings.Contains(err.Error(), "image upload response is missing a download reference") {
				t.Fatalf("missing URL error = %v", err)
			}
			if len(result.MsgInfo) != 0 || result.ImageURL != "" || !reflect.DeepEqual(input, before) {
				t.Fatalf("missing URL became success or mutated input: result=%#v input=%#v", result, input)
			}
		})
	}
}

func TestImageUploadPropagatesRequestAndStrictHighwayFailures(t *testing.T) {
	data := imageTestPNG(t, 1, 1)
	for _, test := range []struct {
		name         string
		requestError error
		highwayError error
		noHighway    bool
		want         string
	}{
		{name: "OIDB failure", requestError: errors.New("OIDB denied"), want: "OIDB denied"},
		{name: "Highway ACK failure", highwayError: errors.New("ACK mismatch"), want: "ACK mismatch"},
		{name: "missing strict uploader", noHighway: true, want: "no strict uploader"},
	} {
		t.Run(test.name, func(t *testing.T) {
			highway := &recordingHighway{err: test.highwayError}
			var uploader StrictHighwayUploader = highway
			if test.noHighway {
				uploader = nil
			}
			response := imageTestResponse(wire.Message{"index": wire.Message{"fileUuid": "resource"}})
			response["uKey"] = "required"
			service := ImageService{Pipeline: Pipeline{
				Requester: requesterFunc(func(context.Context, ext.Ntv2UploadRequestParams) (wire.Message, error) {
					if test.requestError != nil {
						return nil, test.requestError
					}
					return response, nil
				}),
				Highway: uploader,
			}, MaxBytes: 1 << 20}
			input := ImageInput{Source: imageTestSource(data), ImageURL: "old-url", FileID: "old-id"}
			before := input
			result, err := service.UploadAndUpdate(context.Background(), true, uint64(1), &input)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
			if test.requestError != nil && !errors.Is(err, test.requestError) {
				t.Fatalf("request error was not preserved: %v", err)
			}
			if test.highwayError != nil && !errors.Is(err, test.highwayError) {
				t.Fatalf("Highway error was not preserved: %v", err)
			}
			if len(result.MsgInfo) != 0 || result.ImageURL != "" || !reflect.DeepEqual(input, before) {
				t.Fatalf("transport failure became success or mutated input: result=%#v input=%#v", result, input)
			}
		})
	}
}

func TestNewImageServiceUsesProductionAdapters(t *testing.T) {
	service := NewImageService(nil, nil)
	if _, ok := service.Pipeline.Requester.(ExtensionRequester); !ok {
		t.Fatalf("requester type = %T", service.Pipeline.Requester)
	}
	if _, ok := service.Pipeline.Highway.(HighwayAdapter); !ok {
		t.Fatalf("Highway type = %T", service.Pipeline.Highway)
	}
	input := ImageInput{NoByteFallback: true, MD5Hex: strings.Repeat("aa", 16), SHA1Hex: strings.Repeat("bb", 20)}
	if _, err := service.Upload(context.Background(), true, uint64(1), input); err == nil || !strings.Contains(err.Error(), "nil extension context") {
		t.Fatalf("nil production context became a fake success: %v", err)
	}
}
