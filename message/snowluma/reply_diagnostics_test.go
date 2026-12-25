package snowluma

import (
	"bytes"
	"strings"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestReplyUsesOriginalSequenceAndNestedElements(t *testing.T) {
	for _, isGroup := range []bool{false, true} {
		reserve := mustMarshal(t, schemas.ElementSrcMsgPbReserveSchema, wire.Message{"friendSequence": uint32(888)})
		body := richBody(wireMessage("srcMsg", wire.Message{"origSeqs": []uint32{23188}, "pbReserve": reserve}))
		reply := requireElement[*ReplyElement](t, DecodeRichBody(roundTripBody(t, body), isGroup), 0)
		if reply.ReplySeq != 23188 {
			t.Fatalf("group=%v reply sequence = %d", isGroup, reply.ReplySeq)
		}
	}

	nestedText := mustMarshal(t, schemas.ElementElemSchema, wire.Message{"text": wire.Message{"str": "quoted text"}})
	sourceMessage := mustMarshal(t, schemas.MessagePushMsgBodySchema, wire.Message{"body": wire.Message{
		"richText": wire.Message{"notOnlineFile": wire.Message{"fileUuid": "quoted-file-id", "fileName": "quoted.bin", "fileSize": uint64(55)}},
	}})
	body := richBody(wireMessage("srcMsg", wire.Message{
		"origSeqs": []uint32{77}, "senderUin": uint64(10001), "time": int32(1234),
		"elemsRaw": [][]byte{nestedText, {0x0a, 0x05, 0x41}}, "sourceMsg": sourceMessage,
	}))
	result := DecodeRichBodyResult(roundTripBody(t, body), false)
	reply := requireElement[*ReplyElement](t, result.Elements, 0)
	if reply.ReplySenderUIN != 10001 || reply.ReplyTime != 1234 || len(reply.ReplyElements) != 2 {
		t.Fatalf("reply = %#v", reply)
	}
	if reply.ReplyElements[0].Type() != ElementText || reply.ReplyElements[1].Type() != ElementFile {
		t.Fatalf("nested elements = %#v", reply.ReplyElements)
	}
	if file := requireElement[*FileElement](t, reply.ReplyElements, 1); file.FileID != "quoted-file-id" || file.FileName != "quoted.bin" || file.FileSize != 55 {
		t.Fatalf("quoted C2C file = %#v", file)
	}
	if !diagnosticWithReason(result, "protobuf_truncated") {
		t.Fatalf("malformed nested raw element not diagnosed: %#v", result.Diagnostics)
	}
}

func TestReplyStructuralMentionSuppression(t *testing.T) {
	autoMention := mustMarshal(t, schemas.ElementMentionExtraSchema, wire.Message{"type": int32(2), "uin": uint32(0)})
	realMention := mustMarshal(t, schemas.ElementMentionExtraSchema, wire.Message{"type": int32(2), "uin": uint32(20002), "uid": "u_20002"})
	body := richBody(
		wireMessage("srcMsg", wire.Message{"origSeqs": []uint32{9}}),
		wireMessage("text", wire.Message{"str": "@quoted sender", "pbReserve": autoMention}),
		wireMessage("text", wire.Message{"str": " \t\n"}),
		wireMessage("text", wire.Message{"str": "@real", "pbReserve": realMention}),
		wireMessage("text", wire.Message{"str": "body"}),
	)
	elements := DecodeRichBody(body, false)
	if len(elements) != 3 || elements[0].Type() != ElementReply || elements[1].Type() != ElementAt || elements[2].Type() != ElementText {
		t.Fatalf("reply structural elements = %#v", elements)
	}
	at := requireElement[*AtElement](t, elements, 1)
	if at.TargetUIN != 20002 || at.UID != "u_20002" {
		t.Fatalf("real mention = %#v", at)
	}
}

func TestBigFaceCompatibilityReserve(t *testing.T) {
	extra := mustMarshal(t, schemas.ElementQFaceExtraSchema, wire.Message{"qsid": int32(311), "text": "/打call", "resultId": "result"})
	reserve := mustMarshal(t, schemas.ElementTextElemSchema, wire.Message{"str": "[打call]请使用最新版手机QQ体验新功能"})
	body := richBody(
		wireMessage("commonElem", wire.Message{"serviceType": int32(37), "businessType": uint32(1), "pbElem": extra}),
		wireMessage("text", wire.Message{"str": "/打call", "pbReserve": reserve}),
		wireMessage("text", wire.Message{"str": "/打call"}),
	)
	elements := DecodeRichBody(roundTripBody(t, body), true)
	if len(elements) != 2 || elements[0].Type() != ElementFace || elements[1].Type() != ElementText {
		t.Fatalf("big face compatibility = %#v", elements)
	}
	face := requireElement[*FaceElement](t, elements, 0)
	if face.FaceID != 311 || face.ResultID != "result" {
		t.Fatalf("big face = %#v", face)
	}

	nonCanonical := append(append([]byte(nil), reserve...), 0x12, 0x00)
	body = richBody(
		wireMessage("commonElem", wire.Message{"serviceType": int32(37), "pbElem": extra}),
		wireMessage("text", wire.Message{"str": "/打call", "pbReserve": nonCanonical}),
	)
	if elements := DecodeRichBody(body, true); len(elements) != 2 {
		t.Fatalf("non-canonical reserve was over-suppressed: %#v", elements)
	}

	missingID := mustMarshal(t, schemas.ElementQFaceExtraSchema, wire.Message{"text": "/打call"})
	body = richBody(
		wireMessage("commonElem", wire.Message{"serviceType": int32(37), "pbElem": missingID}),
		wireMessage("text", wire.Message{"str": "/打call", "pbReserve": reserve}),
	)
	if elements := DecodeRichBody(body, true); len(elements) != 1 || elements[0].Type() != ElementText {
		t.Fatalf("invalid big face consumed fallback: %#v", elements)
	}
}

func TestUnknownAndUnsupportedWireDiagnostics(t *testing.T) {
	unsupported := richBody(wireMessage("onlineImage", wire.Message{"filePath": []byte("/unknown")}))
	result := DecodeRichBodyResult(unsupported, true)
	if len(result.Elements) != 0 || len(result.Diagnostics) != 1 || !strings.Contains(result.Diagnostics[0].Message, "fields=onlineImage reason=no MessageElement decoder") {
		t.Fatalf("unsupported field diagnostics = %#v", result.Diagnostics)
	}

	known := mustMarshal(t, schemas.ElementElemSchema, wire.Message{"text": wire.Message{"str": "known text"}})
	unknown := lengthDelimited(60, []byte{1, 2, 3})
	richText := append(lengthDelimited(2, known), lengthDelimited(2, unknown)...)
	decoded := mustUnmarshal(t, schemas.MessageMessageBodySchema, lengthDelimited(1, richText))
	result = DecodeRichBodyResult(decoded, true)
	if len(result.Elements) != 1 {
		t.Fatalf("known sibling lost: %#v", result.Elements)
	}
	found := false
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.UnknownTag == 60 && diagnostic.WireType == 2 && diagnostic.Count == 1 && diagnostic.Bytes == 4 && diagnostic.Path == "elem" {
			found = true
		}
	}
	if !found {
		t.Fatalf("unknown tag diagnostic = %#v", result.Diagnostics)
	}

	repeatedUnknown := lengthDelimited(60, []byte{7})
	elemBytes := mustMarshal(t, schemas.ElementElemSchema, wire.Message{"text": wire.Message{"str": "known"}})
	for range 1000 {
		elemBytes = append(elemBytes, repeatedUnknown...)
	}
	decoded = mustUnmarshal(t, schemas.MessageMessageBodySchema, lengthDelimited(1, lengthDelimited(2, elemBytes)))
	result = DecodeRichBodyResult(decoded, true)
	found = false
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.UnknownTag == 60 && diagnostic.Count == 1000 && diagnostic.Bytes == 2000 {
			found = true
		}
	}
	if !found {
		t.Fatalf("unknown tags were not aggregated: %#v", result.Diagnostics)
	}
}

func TestNestedAndRootUnknownMetadata(t *testing.T) {
	textPayload := append(lengthDelimited(1, []byte("nested known text")), lengthDelimited(60, []byte{9, 8, 7})...)
	elemPayload := lengthDelimited(1, textPayload)
	richTextPayload := append(lengthDelimited(2, elemPayload), lengthDelimited(61, []byte{4, 5})...)
	rawBody := append(lengthDelimited(1, richTextPayload), lengthDelimited(60, []byte{6})...)
	body := mustUnmarshal(t, schemas.MessageMessageBodySchema, rawBody)
	result := DecodeRichBodyResult(body, true)
	if len(result.Elements) != 1 {
		t.Fatalf("known nested text lost: %#v", result.Elements)
	}
	paths := map[string]bool{}
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Reason == "no schema decoder" {
			paths[diagnostic.Path] = true
		}
	}
	for _, path := range []string{"body", "body.richText", "elem.text"} {
		if !paths[path] {
			t.Errorf("missing unknown-field path %q: %#v", path, result.Diagnostics)
		}
	}
}

func TestMalformedPayloadFailsOpenAndTopLevelBytesFailClosed(t *testing.T) {
	body := richBody(
		wireMessage("commonElem", wire.Message{"serviceType": int32(37), "pbElem": []byte{0x18, 0x80}}),
		wireMessage("text", wire.Message{"str": "keep after malformed face"}),
	)
	result := DecodeRichBodyResult(body, true)
	if len(result.Elements) != 1 || result.Elements[0].Type() != ElementText || !diagnosticWithReason(result, "protobuf_truncated") {
		t.Fatalf("embedded malformed protobuf = %#v", result)
	}
	if _, err := DecodeRichBodyBytes([]byte{0x0a, 0x05, 0x41}, true); err == nil {
		t.Fatal("malformed top-level MessageBody silently succeeded")
	}

	validBody := mustMarshal(t, schemas.MessageMessageBodySchema, richBody(wireMessage("text", wire.Message{"str": "round trip"})))
	elements, err := DecodeRichBodyBytes(validBody, true)
	if err != nil || len(elements) != 1 || requireElement[*TextElement](t, elements, 0).Text != "round trip" {
		t.Fatalf("valid byte body = %#v, %v", elements, err)
	}
}

func TestBigFaceCompatibilityLabelVariants(t *testing.T) {
	for _, test := range []struct {
		label, reserveText string
	}{
		{"/打call", "[打call]请使用最新版手机QQ体验新功能"},
		{"[蛇年快乐]", "[蛇年快乐]]请使用最新版手机QQ体验新功能"},
		{"name", "[ame]请使用最新版手机QQ体验新功能"},
		{"😀face", "[\uFFFDface]请使用最新版手机QQ体验新功能"},
	} {
		extra := mustMarshal(t, schemas.ElementQFaceExtraSchema, wire.Message{"qsid": int32(429), "text": test.label})
		reserve := mustMarshal(t, schemas.ElementTextElemSchema, wire.Message{"str": test.reserveText})
		body := richBody(
			wireMessage("commonElem", wire.Message{"serviceType": int32(37), "pbElem": extra}),
			wireMessage("text", wire.Message{"str": test.label, "pbReserve": reserve}),
		)
		elements := DecodeRichBody(body, false)
		if len(elements) != 1 || elements[0].Type() != ElementFace {
			t.Errorf("label %q compatibility was not suppressed: %#v", test.label, elements)
		}
	}
}

func TestBigFaceCompatibilityBytesMatchSourceEncoding(t *testing.T) {
	reserve := mustMarshal(t, schemas.ElementTextElemSchema, wire.Message{"str": "[打call]请使用最新版手机QQ体验新功能"})
	if len(reserve) != 52 || !bytes.Equal(reserve[:2], []byte{0x0a, 50}) {
		t.Fatalf("reserve encoding = %x (%d bytes)", reserve, len(reserve))
	}
}
