package snowelements

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/snowluma/bridge"
	"github.com/wzaidev/gooq/wire"
)

func uint64Pointer(value uint64) *uint64 { return &value }

func nestedMessage(t *testing.T, message wire.Message, field string) wire.Message {
	t.Helper()
	child, ok := message[field].(wire.Message)
	if !ok {
		t.Fatalf("%s is %T, want wire.Message (message=%v)", field, message[field], message)
	}
	return child
}

func commonElement(t *testing.T, message wire.Message) wire.Message {
	t.Helper()
	return nestedMessage(t, message, "commonElem")
}

func inflatePrefixed(t *testing.T, data []byte) string {
	t.Helper()
	if len(data) == 0 || data[0] != 1 {
		t.Fatalf("payload lacks 0x01 prefix: %x", data)
	}
	reader, err := zlib.NewReader(bytes.NewReader(data[1:]))
	if err != nil {
		t.Fatalf("inflate: %v", err)
	}
	decoded, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read inflated payload: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("close inflater: %v", err)
	}
	return string(decoded)
}

func mustMarshal(t *testing.T, schema *wire.Schema, message wire.Message) []byte {
	t.Helper()
	encoded, err := wire.Marshal(schema, message)
	if err != nil {
		t.Fatalf("marshal %s: %v", schema.Name, err)
	}
	return encoded
}

func mustUnmarshal(t *testing.T, schema *wire.Schema, encoded []byte) wire.Message {
	t.Helper()
	message, err := wire.Unmarshal(schema, encoded)
	if err != nil {
		t.Fatalf("unmarshal %s: %v", schema.Name, err)
	}
	return message
}

func TestRichCardGoldenEncodings(t *testing.T) {
	card := `{"app":"com.tencent.structmsg","view":"music","prompt":"[音乐]起风了","meta":{"music":{"title":"起风了","desc":"买辣椒也用券"}}}`
	elems, err := BuildSendElems(context.Background(), []Element{{"type": "json", "text": card}}, &SendContext{GroupID: uint64Pointer(12345)})
	if err != nil {
		t.Fatal(err)
	}
	if len(elems) != 1 {
		t.Fatalf("got %d elems", len(elems))
	}
	if _, exists := elems[0]["richMsg"]; exists {
		t.Fatal("JSON must use lightApp, not richMsg")
	}
	lightApp := nestedMessage(t, elems[0], "lightApp")
	if got := inflatePrefixed(t, lightApp["data"].([]byte)); got != card {
		t.Fatalf("JSON payload = %q, want %q", got, card)
	}

	xml := `<msg serviceID="35" brief="[分享]中文卡片"></msg>`
	xmlElems, err := BuildSendElems(context.Background(), []Element{{"type": "xml", "text": xml, "subType": 35}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	richMsg := nestedMessage(t, xmlElems[0], "richMsg")
	if richMsg["serviceId"] != int32(35) {
		t.Fatalf("serviceId = %v", richMsg["serviceId"])
	}
	if got := inflatePrefixed(t, richMsg["template1"].([]byte)); got != xml {
		t.Fatalf("XML payload = %q, want %q", got, xml)
	}

	markdown, err := BuildMarkdownElement(Element{"type": "markdown", "text": "**中文 Markdown**"})
	if err != nil {
		t.Fatal(err)
	}
	common := commonElement(t, markdown)
	if common["serviceType"] != int32(45) || common["businessType"] != uint32(1) {
		t.Fatalf("markdown common elem = %v", common)
	}
	data := mustUnmarshal(t, proton.ActionMarkdownDataSchema, common["pbElem"].([]byte))
	if data["content"] != "**中文 Markdown**" {
		t.Fatalf("markdown content = %v", data["content"])
	}
}

func TestMarketFaceGoldenEncoding(t *testing.T) {
	emojiID := "00112233445566778899aabbccddeeff"
	message, err := BuildMarketFaceElement(Element{
		"type": "mface", "emojiId": emojiID, "emojiPackageId": 12, "emojiKey": "secret", "text": "[商城表情]",
	})
	if err != nil {
		t.Fatal(err)
	}
	face := nestedMessage(t, message, "marketFace")
	if face["faceName"] != "[商城表情]" || face["itemType"] != uint32(6) || face["faceInfo"] != uint32(1) ||
		face["tabId"] != uint32(12) || face["subType"] != uint32(3) || face["key"] != "secret" ||
		face["imageWidth"] != uint32(300) || face["imageHeight"] != uint32(300) {
		t.Fatalf("market face fields = %v", face)
	}
	if got := face["faceId"].([]byte); !bytes.Equal(got, []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}) {
		t.Fatalf("faceId = %x", got)
	}
	reserve := mustUnmarshal(t, proton.ElementMarketFacePbReserveSchema, face["pbReserve"].([]byte))
	if reserve["field8"] != uint32(1) {
		t.Fatalf("pbReserve = %v", reserve)
	}
}

func TestPrivateWindowShakeGoldenAndPolicy(t *testing.T) {
	message, err := BuildWindowShakeElement(Element{"type": "poke", "subType": 1}, SceneDirectPrivate)
	if err != nil {
		t.Fatal(err)
	}
	common := commonElement(t, message)
	if common["serviceType"] != int32(2) || common["businessType"] != uint32(1) {
		t.Fatalf("window shake common elem = %v", common)
	}
	if got := common["pbElem"].([]byte); !bytes.Equal(got, []byte{0x08, 0x01}) {
		t.Fatalf("PokeExtra = %x, want 0801", got)
	}
	_, err = BuildWindowShakeElement(Element{"type": "poke", "subType": 1}, SceneGroupTemp)
	requireValidation(t, err, ValidationUnsendableType, "poke", "")

	uploads := 0
	_, err = BuildSendElems(context.Background(), []Element{
		{"type": "image", "url": "file:///tmp/must-not-upload.png"}, {"type": "poke", "subType": 1},
	}, &SendContext{
		UserUID: "u_peer", Scene: SceneDirectPrivate,
		UploadImage: func(context.Context, MediaUploadRequest) ([]byte, error) { uploads++; return []byte{7}, nil },
	})
	requireValidation(t, err, ValidationUnsendableType, "poke", "")
	if uploads != 0 {
		t.Fatalf("mixed window shake caused %d uploads", uploads)
	}
}

func TestMediaBusinessTypesAndTempScene(t *testing.T) {
	tests := []struct {
		name         string
		element      Element
		group        bool
		businessType uint32
	}{
		{name: "private image", element: Element{"type": "image", "url": "a.png"}, businessType: 10},
		{name: "group image", element: Element{"type": "image", "url": "a.png"}, group: true, businessType: 20},
		{name: "private video", element: Element{"type": "video", "url": "clip.mp4"}, businessType: 11},
		{name: "group video", element: Element{"type": "video", "url": "clip.mp4"}, group: true, businessType: 21},
		{name: "private record", element: Element{"type": "record", "url": "voice.amr"}, businessType: 12},
		{name: "group record", element: Element{"type": "record", "url": "voice.amr"}, group: true, businessType: 22},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			send := &SendContext{
				UploadImage: func(context.Context, MediaUploadRequest) ([]byte, error) { return []byte{7, 8, 9}, nil },
				UploadVideo: func(context.Context, MediaUploadRequest) ([]byte, error) { return []byte{1, 2, 3}, nil },
				UploadVoice: func(context.Context, MediaUploadRequest) (VoiceUploadResult, error) {
					return VoiceUploadResult{MsgInfo: []byte{4, 5, 6}}, nil
				},
			}
			if test.group {
				send.GroupID = uint64Pointer(12345)
			} else {
				send.UserUID = "u_peer"
			}
			elems, err := BuildSendElems(context.Background(), []Element{test.element}, send)
			if err != nil {
				t.Fatal(err)
			}
			common := commonElement(t, elems[0])
			if common["serviceType"] != int32(48) || common["businessType"] != test.businessType {
				t.Fatalf("common elem = %v, want business %d", common, test.businessType)
			}
		})
	}

	var captured MediaUploadRequest
	send := &SendContext{
		UserUID: "u_temp", Scene: SceneGroupTemp, TempGroupID: uint64Pointer(54321),
		UploadImage: func(_ context.Context, request MediaUploadRequest) ([]byte, error) {
			captured = request
			return []byte{7}, nil
		},
	}
	if _, err := BuildSendElems(context.Background(), []Element{{"type": "image", "imageUrl": "https://gchat.qpic.cn/received.jpg"}}, send); err != nil {
		t.Fatal(err)
	}
	if captured.TempGroupID == nil || *captured.TempGroupID != 54321 || captured.UserUID != "u_temp" {
		t.Fatalf("temp image request = %+v", captured)
	}
	send.TempGroupID = nil
	_, err := BuildSendElems(context.Background(), []Element{{"type": "image", "url": "a.png"}}, send)
	requireValidation(t, err, ValidationMissingField, "image", "tempGroupId")

	voiceSend := &SendContext{
		UserUID: "u_temp", Scene: SceneGroupTemp, TempGroupID: uint64Pointer(54321),
		UploadVoice: func(_ context.Context, request MediaUploadRequest) (VoiceUploadResult, error) {
			if request.TempGroupID != nil {
				t.Fatal("voice upload unexpectedly received the image-only temp source group")
			}
			return VoiceUploadResult{MsgInfo: []byte{4}}, nil
		},
	}
	if _, err := BuildSendElems(context.Background(), []Element{{"type": "record", "url": "voice.amr"}}, voiceSend); err != nil {
		t.Fatal(err)
	}
}

func TestAllMessageValidationPreflight(t *testing.T) {
	videoUploads := 0
	send := &SendContext{
		GroupID: uint64Pointer(12345),
		UploadVideo: func(context.Context, MediaUploadRequest) ([]byte, error) {
			videoUploads++
			return []byte{1}, nil
		},
	}
	_, err := BuildSendElems(context.Background(), []Element{
		{"type": "video", "url": "clip.mp4"}, {"type": "text", "text": "hidden"},
	}, send)
	requireValidation(t, err, ValidationUnsendableType, "video", "")
	_, err = BuildSendElems(context.Background(), []Element{
		{"type": "video", "url": "first.mp4"}, {"type": "video", "url": "second.mp4"},
	}, send)
	requireValidation(t, err, ValidationUnsendableType, "video", "")
	_, err = BuildSendElems(context.Background(), []Element{
		{"type": "text", "text": ""}, {"type": "video", "url": "clip.mp4"},
	}, send)
	requireValidation(t, err, ValidationInvalidField, "text", "")
	if videoUploads != 0 {
		t.Fatalf("invalid video messages caused %d uploads", videoUploads)
	}

	send.Scene = SceneForward
	send.ForwardFake = true
	_, err = BuildSendElems(context.Background(), []Element{
		{"type": "video", "url": "clip.mp4"}, {"type": "text", "text": "hidden"},
	}, send)
	requireValidation(t, err, ValidationUnsendableType, "video", "")
	if videoUploads != 0 {
		t.Fatal("forward video policy did not run before upload")
	}

	imageUploads := 0
	imageSend := &SendContext{
		GroupID:     uint64Pointer(12345),
		UploadImage: func(context.Context, MediaUploadRequest) ([]byte, error) { imageUploads++; return []byte{7}, nil },
	}
	_, err = BuildSendElems(context.Background(), []Element{
		{"type": "image", "url": "valid-before-invalid.png"}, {"type": "poke", "subType": 1},
	}, imageSend)
	requireValidation(t, err, ValidationUnsendableType, "poke", "")
	_, err = BuildSendElems(context.Background(), []Element{
		{"type": "image", "url": "valid-before-invalid.png"},
		{"type": "image", "url": "must-not-fallback.png", "noByteFallback": true},
	}, imageSend)
	requireValidation(t, err, ValidationMissingField, "image", "md5Hex")
	if imageUploads != 0 {
		t.Fatalf("invalid later elements caused %d early uploads", imageUploads)
	}
}

func TestForwardOnlyImageCompatibility(t *testing.T) {
	md5Hex := strings.Repeat("a", 32)
	msgInfo := mustMarshal(t, proton.ElementMsgInfoSchema, wire.Message{
		"msgInfoBody": []wire.Message{{"index": wire.Message{
			"fileUuid": "EhRimg",
			"info": wire.Message{
				"fileHash": md5Hex, "fileName": md5Hex + ".png", "fileSize": uint32(12),
				"width": uint32(10), "height": uint32(10), "type": wire.Message{"picFormat": uint32(1001)},
			},
		}}},
	})
	send := &SendContext{
		GroupID: uint64Pointer(12345), ForwardFake: true, Scene: SceneForward,
		UploadImage: func(context.Context, MediaUploadRequest) ([]byte, error) { return msgInfo, nil },
	}
	elems, err := BuildSendElems(context.Background(), []Element{{"type": "image", "url": "a.png"}}, send)
	if err != nil {
		t.Fatal(err)
	}
	if len(elems) != 2 {
		t.Fatalf("forward image emitted %d elems, want modern + legacy", len(elems))
	}
	legacy := nestedMessage(t, elems[1], "customFace")
	if legacy["filePath"] != md5Hex+".png" || len(legacy["md5"].([]byte)) != 16 {
		t.Fatalf("legacy forward image = %v", legacy)
	}

	send.ForwardFake = false
	elems, err = BuildSendElems(context.Background(), []Element{{"type": "image", "url": "a.png"}}, send)
	if err != nil {
		t.Fatal(err)
	}
	if len(elems) != 1 || elems[0]["customFace"] != nil {
		t.Fatalf("ordinary image send gained compatibility content: %v", elems)
	}

	private := &SendContext{
		UserUID: "u_peer", ForwardFake: true, Scene: SceneForward,
		UploadImage: func(context.Context, MediaUploadRequest) ([]byte, error) { return []byte{7}, nil },
	}
	elems, err = BuildSendElems(context.Background(), []Element{{
		"type": "image", "url": "a.png", "md5Hex": md5Hex, "fileName": "private.png", "fileSize": 9, "width": 3, "height": 4,
	}}, private)
	if err != nil {
		t.Fatal(err)
	}
	if len(elems) != 2 {
		t.Fatalf("private forward image emitted %d elems", len(elems))
	}
	offline := nestedMessage(t, elems[1], "notOnlineImage")
	if offline["filePath"] != "private.png" || offline["fileLen"] != uint32(9) || offline["picWidth"] != uint32(3) || offline["picHeight"] != uint32(4) {
		t.Fatalf("private legacy image = %v", offline)
	}
}

type fileCacheStub struct {
	meta   UploadedFileMeta
	ok     bool
	called string
}

func (c *fileCacheStub) RecallUploadedFile(fileID string) (UploadedFileMeta, bool) {
	c.called = fileID
	return c.meta, c.ok
}

func decodeGroupFileExtra(t *testing.T, message wire.Message) (wire.Message, []byte) {
	t.Helper()
	trans := nestedMessage(t, message, "transElem")
	if trans["elemType"] != int32(24) {
		t.Fatalf("elemType = %v", trans["elemType"])
	}
	value := trans["elemValue"].([]byte)
	if len(value) < 3 || value[0] != 1 || int(value[1])<<8|int(value[2]) != len(value)-3 {
		t.Fatalf("invalid transElem framing: %x", value)
	}
	return mustUnmarshal(t, proton.ElementGroupFileExtraSchema, value[3:]), value
}

func TestForwardFakeGroupFileUsesScopedUploadedCache(t *testing.T) {
	for _, cachedGroupID := range []uint64{12345, 54321} {
		t.Run(strconv.FormatUint(cachedGroupID, 10), func(t *testing.T) {
			cache := &fileCacheStub{ok: true, meta: UploadedFileMeta{
				FileID: "temp", Scope: bridge.FileScopeGroup, GroupID: cachedGroupID, BusID: 104,
				FileName: "doc.pdf", FileSize: 3, FileMD5: bytes.Repeat([]byte{0xaa}, 16), FileSHA1: bytes.Repeat([]byte{0xbb}, 20),
			}}
			message, err := BuildForwardFakeGroupFile(Element{"type": "file", "fileId": "temp"}, &SendContext{
				GroupID: uint64Pointer(12345), ForwardFake: true, Files: cache,
			})
			if err != nil {
				t.Fatal(err)
			}
			if cache.called != "temp" {
				t.Fatalf("cache lookup = %q", cache.called)
			}
			extra, _ := decodeGroupFileExtra(t, message)
			if extra["field1"] != uint32(6) || extra["fileName"] != "doc.pdf" {
				t.Fatalf("group file extra = %v", extra)
			}
			inner := nestedMessage(t, extra, "inner")
			info := nestedMessage(t, inner, "info")
			wantBusID := uint32(102)
			if cachedGroupID == 12345 {
				wantBusID = 104
			}
			if info["busId"] != wantBusID || info["fileSize"] != uint64(3) || info["fileName"] != "doc.pdf" {
				t.Fatalf("cached group file info = %v, want busId %d", info, wantBusID)
			}
			if len(info["fileMd5"].([]byte)) != 16 || len(info["fileSha"].([]byte)) != 20 {
				t.Fatalf("cache hashes were not restored: %v", info)
			}
		})
	}
}

func TestFileRoutingAndPrivateForwardSurface(t *testing.T) {
	_, err := BuildSendElems(context.Background(), []Element{{
		"type": "file", "fileId": "fid-abc", "fileName": "doc.txt", "fileSize": 123,
		"md5Hex": "aabbccddeeff00112233445566778899", "sha1Hex": "0102030405060708090a0b0c0d0e0f1011121314",
	}}, &SendContext{GroupID: uint64Pointer(12345)})
	requireValidation(t, err, ValidationUnsendableType, "file", "")

	content, err := BuildSendContent(context.Background(), []Element{{"type": "file", "fileId": "private-fid"}}, &SendContext{
		UserUID: "u_peer", ForwardFake: true, Scene: SceneForward,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(content.Elems) != 0 || len(content.PrivateForwardFiles) != 1 || content.PrivateForwardFiles[0]["fileId"] != "private-fid" {
		t.Fatalf("private forward file was dropped or encoded in elems: %+v", content)
	}
	_, err = BuildForwardFakeGroupFile(Element{"type": "file", "fileId": "private-fid"}, &SendContext{
		UserUID: "u_peer", ForwardFake: true,
	})
	if !errors.Is(err, ErrUnsupportedBehavior) {
		t.Fatalf("private outer-body encoding must be explicit, got %v", err)
	}
}

func TestForwardPreviewGoldenShapes(t *testing.T) {
	send := &SendContext{NewUUID: func() (string, error) { return "fixed-flat-uuid", nil }}
	message, err := BuildForwardElement(Element{"type": "forward", "resId": "res-XYZ"}, send)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := message["lightApp"]; exists {
		t.Fatal("flat forward must use richMsg")
	}
	rich := nestedMessage(t, message, "richMsg")
	if rich["serviceId"] != int32(35) {
		t.Fatalf("forward serviceId = %v", rich["serviceId"])
	}
	xml := inflatePrefixed(t, rich["template1"].([]byte))
	for _, expected := range []string{`action="viewMultiMsg"`, `m_resid="res-XYZ"`, `m_fileName="fixed-flat-uuid"`} {
		expected = strings.ReplaceAll(expected, `\"`, `"`)
		if !strings.Contains(xml, expected) {
			t.Fatalf("flat forward XML %q lacks %q", xml, expected)
		}
	}

	nested, err := BuildForwardElement(Element{"type": "forward", "resId": "res-XYZ", "forwardUuid": "fixed-uuid-1234"})
	if err != nil {
		t.Fatal(err)
	}
	light := nestedMessage(t, nested, "lightApp")
	var app map[string]any
	if err := json.Unmarshal([]byte(inflatePrefixed(t, light["data"].([]byte))), &app); err != nil {
		t.Fatal(err)
	}
	if app["app"] != "com.tencent.multimsg" {
		t.Fatalf("nested app = %v", app)
	}
	detail := app["meta"].(map[string]any)["detail"].(map[string]any)
	if detail["resid"] != "res-XYZ" || detail["uniseq"] != "fixed-uuid-1234" {
		t.Fatalf("nested detail = %v", detail)
	}
	var extra map[string]any
	if err := json.Unmarshal([]byte(app["extra"].(string)), &extra); err != nil {
		t.Fatal(err)
	}
	if extra["filename"] != "fixed-uuid-1234" {
		t.Fatalf("nested extra = %v", extra)
	}

	generated, err := BuildForwardElement(Element{"type": "forward", "resId": "res-flat"})
	if err != nil {
		t.Fatal(err)
	}
	generatedXML := inflatePrefixed(t, nestedMessage(t, generated, "richMsg")["template1"].([]byte))
	if !regexp.MustCompile(`m_fileName="[0-9a-f-]{36}"`).MatchString(generatedXML) {
		t.Fatalf("generated UUID missing from %q", generatedXML)
	}
}

func TestForwardEscapingNormalizationAndThreading(t *testing.T) {
	message, err := BuildForwardElement(Element{
		"type": "forward", "resId": `res&<>"'`, "forwardSource": "Alice & <Bob>",
		"forwardSummary": `summary "quoted" & more`, "forwardPrompt": "[A & B]",
		"forwardNews": []ForwardNews{{Text: "Alice: <hello>"}, {Text: `Bob: it's "ok"`}}, "forwardTSum": 2,
	}, &SendContext{NewUUID: func() (string, error) { return "uuid", nil }})
	if err != nil {
		t.Fatal(err)
	}
	xml := inflatePrefixed(t, nestedMessage(t, message, "richMsg")["template1"].([]byte))
	for _, expected := range []string{
		`m_resid="res&amp;&lt;&gt;&quot;&apos;"`, `brief="[A &amp; B]"`, "Alice &amp; &lt;Bob&gt;",
		`summary &quot;quoted&quot; &amp; more`, "Alice: &lt;hello&gt;", `Bob: it&apos;s &quot;ok&quot;`, `tSum="2"`,
	} {
		expected = strings.ReplaceAll(expected, `\"`, `"`)
		if !strings.Contains(xml, expected) {
			t.Errorf("forward XML %q lacks %q", xml, expected)
		}
	}

	var normalizedFields []string
	element := Element{
		"type": "forward", "resId": "preview-controls", "forwardSource": "source\x00",
		"forwardSummary": "summary\ufffe", "forwardPrompt": "prompt\uffff",
		"forwardNews": []ForwardNews{{Text: "a\x01b\x0bc\x1fd\ue000f😀中文\t\n\r"}},
	}
	original := Element{
		"type": "forward", "resId": "preview-controls", "forwardSource": "source\x00",
		"forwardSummary": "summary\ufffe", "forwardPrompt": "prompt\uffff",
		"forwardNews": []ForwardNews{{Text: "a\x01b\x0bc\x1fd\ue000f😀中文\t\n\r"}},
	}
	message, err = BuildForwardElement(element, &SendContext{
		NewUUID:             func() (string, error) { return "uuid", nil },
		OnPreviewNormalized: func(field string) { normalizedFields = append(normalizedFields, field) },
	})
	if err != nil {
		t.Fatal(err)
	}
	xml = inflatePrefixed(t, nestedMessage(t, message, "richMsg")["template1"].([]byte))
	for _, expected := range []string{"brief=\"prompt�\"", "source�</title>", "summary�</summary>", "a�b�c�d\ue000f😀中文&#x9;&#xA;&#xD;</title>"} {
		expected = strings.ReplaceAll(expected, `\"`, `"`)
		if !strings.Contains(xml, expected) {
			t.Errorf("normalized XML %q lacks %q", xml, expected)
		}
	}
	if !reflect.DeepEqual(element, original) {
		t.Fatal("forward preview normalization mutated its input")
	}
	if !reflect.DeepEqual(normalizedFields, []string{"source", "news[0]", "prompt", "summary"}) {
		t.Fatalf("normalization fields = %v", normalizedFields)
	}

	_, err = BuildForwardElement(Element{"type": "forward", "resId": "res\x01id"})
	requireValidation(t, err, ValidationInvalidField, "forward", "resId")

	validUnicode := "\u0009\u000A\u000D\u0020\ud7ff\ue000\ufffd\U00010000\U0010ffff"
	message, err = BuildForwardElement(Element{
		"type": "forward", "resId": "valid-unicode", "forwardNews": []ForwardNews{{Text: validUnicode}},
	}, &SendContext{NewUUID: func() (string, error) { return "uuid", nil }})
	if err != nil {
		t.Fatal(err)
	}
	xml = inflatePrefixed(t, nestedMessage(t, message, "richMsg")["template1"].([]byte))
	if !strings.Contains(xml, "&#x9;&#xA;&#xD; \ud7ff\ue000\ufffd\U00010000\U0010ffff</title>") {
		t.Fatalf("valid Unicode boundary was not preserved: %q", xml)
	}

	message, err = BuildForwardElement(Element{
		"type": "forward", "resId": "r1", "forwardUuid": "u1", "forwardSource": "alice和bob的聊天记录",
		"forwardSummary": "查看3条转发消息", "forwardPrompt": "[聊天记录]",
		"forwardNews": []ForwardNews{{Text: "alice: <hi>"}, {Text: "bob: hey"}}, "forwardTSum": 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	rawJSON := inflatePrefixed(t, nestedMessage(t, message, "lightApp")["data"].([]byte))
	if strings.Contains(rawJSON, `\u003c`) {
		t.Fatalf("nested JSON used Go HTML escaping instead of JSON.stringify semantics: %s", rawJSON)
	}
	var nestedApp map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &nestedApp); err != nil {
		t.Fatal(err)
	}
	detail := nestedApp["meta"].(map[string]any)["detail"].(map[string]any)
	if detail["source"] != "alice和bob的聊天记录" || detail["summary"] != "查看3条转发消息" || nestedApp["desc"] != "[聊天记录]" || nestedApp["prompt"] != "[聊天记录]" {
		t.Fatalf("threaded nested preview = %v", nestedApp)
	}
	var nestedExtra map[string]any
	if err := json.Unmarshal([]byte(nestedApp["extra"].(string)), &nestedExtra); err != nil || nestedExtra["tsum"] != float64(3) {
		t.Fatalf("threaded nested extra = %v, %v", nestedExtra, err)
	}
}

func voiceCompatibility(t *testing.T) []byte {
	t.Helper()
	return mustMarshal(t, proton.MessageRichTextSchema, wire.Message{"ptt": wire.Message{"fileType": uint32(4)}})
}

func TestPrivateVoiceCompatibilityConcatenation(t *testing.T) {
	record := Element{"type": "record", "url": "voice.amr"}
	contextDirect := &SendContext{
		UserUID: "u_peer", Scene: SceneDirectPrivate,
		UploadVoice: func(context.Context, MediaUploadRequest) (VoiceUploadResult, error) {
			return VoiceUploadResult{MsgInfo: []byte{4, 5, 6}, CompatQMsg: voiceCompatibility(t)}, nil
		},
	}
	rich, err := EncodePrivateRichText(context.Background(), []Element{record, record}, contextDirect)
	if err != nil {
		t.Fatal(err)
	}
	decoded := mustUnmarshal(t, proton.MessageRichTextSchema, rich)
	if _, exists := decoded["ptt"]; exists {
		t.Fatal("two modern voices must not share one legacy playback slot")
	}
	if len(decoded["elems"].([]wire.Message)) != 2 {
		t.Fatalf("modern voices = %v", decoded["elems"])
	}

	rich, err = EncodePrivateRichText(context.Background(), []Element{record}, contextDirect)
	if err != nil {
		t.Fatal(err)
	}
	decoded = mustUnmarshal(t, proton.MessageRichTextSchema, rich)
	if _, exists := decoded["ptt"]; !exists || len(decoded["elems"].([]wire.Message)) != 1 {
		t.Fatalf("single private voice lost modern or compatibility data: %v", decoded)
	}

	contextDirect.UploadVoice = func(context.Context, MediaUploadRequest) (VoiceUploadResult, error) {
		return VoiceUploadResult{MsgInfo: []byte{4, 5, 6}}, nil
	}
	rich, err = EncodePrivateRichText(context.Background(), []Element{record}, contextDirect)
	if err != nil {
		t.Fatal(err)
	}
	decoded = mustUnmarshal(t, proton.MessageRichTextSchema, rich)
	if _, exists := decoded["ptt"]; exists {
		t.Fatal("modern-only voice gained a fake ptt")
	}

	contextDirect.UploadVoice = func(context.Context, MediaUploadRequest) (VoiceUploadResult, error) {
		return VoiceUploadResult{MsgInfo: []byte{4, 5, 6}, CompatQMsg: []byte{0x12, 0}}, nil
	}
	_, err = EncodePrivateRichText(context.Background(), []Element{record}, contextDirect)
	if err == nil || !strings.Contains(err.Error(), "incomplete playback information") {
		t.Fatalf("malformed compatibility data error = %v", err)
	}

	// Field 4 is opaque playback data at this boundary. Even a body that the
	// receive-side Ptt schema cannot interpret must not be rejected or rewritten.
	opaqueCompatibility := []byte{0x22, 0x01, 0x00}
	contextDirect.UploadVoice = func(context.Context, MediaUploadRequest) (VoiceUploadResult, error) {
		return VoiceUploadResult{MsgInfo: []byte{4, 5, 6}, CompatQMsg: opaqueCompatibility}, nil
	}
	rich, err = EncodePrivateRichText(context.Background(), []Element{record}, contextDirect)
	if err != nil {
		t.Fatalf("opaque playback data was rejected: %v", err)
	}
	if !bytes.HasSuffix(rich, opaqueCompatibility) {
		t.Fatalf("opaque playback data was not appended verbatim: %x", rich)
	}
}

func TestMissingCapabilitiesReturnUnsupportedInsteadOfStub(t *testing.T) {
	_, err := BuildSendElems(context.Background(), []Element{{"type": "image", "url": "a.png"}}, &SendContext{GroupID: uint64Pointer(1)})
	if !errors.Is(err, ErrUnsupportedBehavior) {
		t.Fatalf("missing image uploader error = %v", err)
	}
	_, err = BuildSendElems(context.Background(), []Element{{"type": "face", "faceId": 424}}, &SendContext{})
	if !errors.Is(err, ErrUnsupportedBehavior) {
		t.Fatalf("missing authoritative face resolver error = %v", err)
	}
	uploads := 0
	_, err = BuildSendElems(context.Background(), []Element{
		{"type": "image", "url": "must-not-upload.png"}, {"type": "face", "faceId": 424},
	}, &SendContext{
		GroupID:     uint64Pointer(1),
		UploadImage: func(context.Context, MediaUploadRequest) ([]byte, error) { uploads++; return []byte{7}, nil },
	})
	if !errors.Is(err, ErrUnsupportedBehavior) || uploads != 0 {
		t.Fatalf("later missing face capability caused early side effects: uploads=%d err=%v", uploads, err)
	}
}
