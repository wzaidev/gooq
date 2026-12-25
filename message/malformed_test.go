package message

import (
	"strings"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestMalformedRecognizedElementsReturnErrors(t *testing.T) {
	invalid := []byte{0x80}
	validMention := mustWire(t, schemas.MessageExtraTextResvAttrSchema, wire.Message{"atType": int32(1)})
	_ = validMention
	tests := []struct {
		name  string
		elem  wire.Message
		scene MessageScene
	}{
		{name: "mention reserve", scene: MessageSceneGroup, elem: wire.Message{"text": wire.Message{
			"textMsg": "@x", "attr6Buf": make([]byte, 11), "pbReserve": invalid,
		}}},
		{name: "small face", scene: MessageSceneGroup, elem: wire.Message{"commonElem": wire.Message{
			"serviceType": int32(33), "pbElem": invalid,
		}}},
		{name: "big face", scene: MessageSceneGroup, elem: wire.Message{"commonElem": wire.Message{
			"serviceType": int32(37), "pbElem": invalid,
		}}},
		{name: "friend reply reserve", scene: MessageSceneFriend, elem: wire.Message{"srcMsg": wire.Message{
			"pbReserve": invalid,
		}}},
		{name: "reply embedded message", scene: MessageSceneGroup, elem: wire.Message{"srcMsg": wire.Message{
			"origSeqs": []int64{1}, "srcMsg": invalid,
		}}},
		{name: "image MsgInfo", scene: MessageSceneGroup, elem: wire.Message{"commonElem": wire.Message{
			"businessType": int32(10), "pbElem": invalid,
		}}},
		{name: "record MsgInfo", scene: MessageSceneGroup, elem: wire.Message{"commonElem": wire.Message{
			"businessType": int32(12), "pbElem": invalid,
		}}},
		{name: "video MsgInfo", scene: MessageSceneGroup, elem: wire.Message{"commonElem": wire.Message{
			"businessType": int32(11), "pbElem": invalid,
		}}},
		{name: "markdown", scene: MessageSceneGroup, elem: wire.Message{"commonElem": wire.Message{
			"serviceType": int32(45), "businessType": int32(1), "pbElem": invalid,
		}}},
		{name: "forward zlib", scene: MessageSceneGroup, elem: wire.Message{"richMsg": wire.Message{
			"bytesTemplate1": []byte{1, 2, 3},
		}}},
		{name: "light app zlib", scene: MessageSceneGroup, elem: wire.Message{"lightAppElem": wire.Message{
			"bytesData": nil,
		}}},
		{name: "light app JSON", scene: MessageSceneGroup, elem: wire.Message{"lightAppElem": wire.Message{
			"bytesData": mustCompressed(t, "{"),
		}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			segments, err := ParseElements([]wire.Message{test.elem}, test.scene, ParseOptions{})
			if err == nil || segments != nil {
				t.Fatalf("ParseElements = %#v, %v; want error", segments, err)
			}
		})
	}
}

func TestMalformedGroupFilePayloads(t *testing.T) {
	valid := groupFileElement(t, "id", "name", 1)
	validPayload := bytesField(childMessage(valid, "transElemInfo"), "elemValue")
	for _, payload := range [][]byte{nil, {1}, {1, 0}, {1, 0, 20, 1, 2}} {
		_, err := ParseElements([]wire.Message{{"transElemInfo": wire.Message{
			"elemType": int32(24), "elemValue": payload,
		}}}, MessageSceneGroup, ParseOptions{})
		if err == nil {
			t.Errorf("truncated payload %v was accepted", payload)
		}
	}
	invalidPB := append([]byte(nil), validPayload...)
	invalidPB = invalidPB[:3]
	invalidPB = append(invalidPB, 0x80)
	invalidPB[2] = 1
	_, err := ParseElements([]wire.Message{{"transElemInfo": wire.Message{
		"elemType": int32(24), "elemValue": invalidPB,
	}}}, MessageSceneGroup, ParseOptions{})
	if err == nil {
		t.Fatal("invalid GroupFileExtra protobuf was accepted")
	}
}

func TestMalformedForwardXMLShapes(t *testing.T) {
	for _, xml := range []string{
		`<msg serviceID="35"></msg>`,
		`<msg serviceID="35"><item><summary>s</summary></item></msg>`,
		`<msg serviceID="35"><item><title>t</title></item></msg>`,
		`<msg><item><title>t</title><summary>s</summary></wrong></msg>`,
	} {
		_, err := ParseElements([]wire.Message{{"richMsg": wire.Message{
			"bytesTemplate1": mustCompressed(t, xml),
		}}}, MessageSceneFriend, ParseOptions{})
		if err == nil {
			t.Errorf("malformed XML accepted: %s", xml)
		}
	}
}

func TestEmptyMediaBodyAndMissingLightAppNameAreUnsupported(t *testing.T) {
	for _, businessType := range []int32{10, 11, 12, 20, 21, 22} {
		segments, err := ParseElements([]wire.Message{{"commonElem": wire.Message{
			"businessType": businessType, "pbElem": []byte{},
		}}}, MessageSceneGroup, ParseOptions{})
		if err != nil || len(segments) != 0 {
			t.Errorf("business %d empty MsgInfo = %#v, %v", businessType, segments, err)
		}
	}
	segments, err := ParseElements([]wire.Message{{"lightAppElem": wire.Message{
		"bytesData": mustCompressed(t, `{"detail":{}}`),
	}}}, MessageSceneGroup, ParseOptions{})
	if err != nil || len(segments) != 0 {
		t.Fatalf("missing light app name = %#v, %v", segments, err)
	}
}

func TestMalformedWireAndOutgoingValues(t *testing.T) {
	if _, err := UnmarshalElement([]byte{0x80}); err == nil {
		t.Fatal("truncated Elem accepted")
	}
	if _, err := UnmarshalElements([]byte{0x80}); err == nil {
		t.Fatal("truncated RichText accepted")
	}
	if _, err := UnmarshalCommonMessage([]byte{0x80}); err == nil {
		t.Fatal("truncated CommonMessage accepted")
	}
	var nilText *OutgoingText
	if _, err := BuildElements(nil, []OutgoingSegment{nilText}, BuildOptions{}); err == nil {
		t.Fatal("typed nil outgoing segment accepted")
	}
	if _, err := BuildElements(nil, []OutgoingSegment{OutgoingImage{
		Raw: NewBytesMediaSource(nil), Format: ImageFormat(255),
	}}, BuildOptions{Scene: MessageSceneFriend, MediaUploader: &fakeMediaUploader{}}); err == nil || !strings.Contains(err.Error(), "format") {
		t.Fatalf("invalid outgoing image format = %v", err)
	}
}
