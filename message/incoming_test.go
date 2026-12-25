package message

import (
	"reflect"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func parseOne[T IncomingSegment](t *testing.T, elems []wire.Message, scene MessageScene, options ParseOptions) T {
	t.Helper()
	segments, err := ParseElements(elems, scene, options)
	if err != nil {
		t.Fatalf("ParseElements: %v", err)
	}
	if len(segments) != 1 {
		t.Fatalf("ParseElements returned %d segments (%#v), want one", len(segments), segments)
	}
	segment, ok := segments[0].(T)
	if !ok {
		t.Fatalf("segment has type %T, want %T", segments[0], *new(T))
	}
	return segment
}

func TestTextAndMentionFactories(t *testing.T) {
	plain := roundTripElement(t, wire.Message{"text": wire.Message{"textMsg": "hello"}})
	text := parseOne[*IncomingText](t, []wire.Message{plain}, MessageSceneGroup, ParseOptions{})
	if text.Text != "hello" {
		t.Fatalf("text = %q", text.Text)
	}

	for _, test := range []struct {
		name     string
		atType   int32
		uin      int64
		uid      string
		wantUser bool
	}{
		{name: "all", atType: 1},
		{name: "user", atType: 2, uin: 12345, uid: "u-target", wantUser: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			reserve := mustWire(t, schemas.MessageExtraTextResvAttrSchema, wire.Message{
				"atType": test.atType, "atMemberUin": test.uin, "atMemberUid": test.uid,
			})
			elem := roundTripElement(t, wire.Message{"text": wire.Message{
				"textMsg": "@target", "attr6Buf": make([]byte, 11), "pbReserve": reserve,
			}})
			mention := parseOne[*IncomingMention](t, []wire.Message{elem}, MessageSceneGroup, ParseOptions{})
			if mention.Name != "@target" {
				t.Fatalf("mention name = %q", mention.Name)
			}
			if !test.wantUser {
				if mention.UIN != nil || mention.UID != nil {
					t.Fatalf("mention-all has nonnil IDs: %+v", mention)
				}
				return
			}
			if mention.UIN == nil || *mention.UIN != test.uin || mention.UID == nil || *mention.UID != test.uid {
				t.Fatalf("user IDs not preserved: %+v", mention)
			}
		})
	}

	// Reserved text that is not a valid mention is unsupported, not plain text.
	reserve := mustWire(t, schemas.MessageExtraTextResvAttrSchema, wire.Message{"atType": int32(99)})
	segments, err := ParseElements([]wire.Message{{"text": wire.Message{
		"textMsg": "unknown", "attr6Buf": make([]byte, 11), "pbReserve": reserve,
	}}}, MessageSceneGroup, ParseOptions{})
	if err != nil || len(segments) != 0 {
		t.Fatalf("unknown atType = %#v, %v", segments, err)
	}
}

func TestFaceFactories(t *testing.T) {
	options := ParseOptions{FaceDetails: map[string]BotFaceDetail{
		"14": {QDes: "/微笑"}, "260": {QDes: "/偷看"}, "5": {QDes: "/超级"},
	}}
	basic := parseOne[*IncomingFace](t, []wire.Message{
		roundTripElement(t, wire.Message{"face": wire.Message{"index": int32(14)}}),
	}, MessageSceneGroup, options)
	if basic.FaceID != 14 || basic.Summary != "[微笑]" || basic.IsLarge {
		t.Fatalf("basic face = %+v", basic)
	}
	fallback := parseOne[*IncomingFace](t, []wire.Message{{"face": wire.Message{"index": int32(15)}}}, MessageSceneGroup, options)
	if fallback.Summary != "[表情]" {
		t.Fatalf("basic fallback = %+v", fallback)
	}

	smallPayload := mustWire(t, schemas.MessageExtraQSmallFaceExtraSchema, wire.Message{
		"faceId": int32(260), "text": "/fallback", "compatText": "/fallback",
	})
	small := parseOne[*IncomingFace](t, []wire.Message{{"commonElem": wire.Message{
		"serviceType": int32(33), "pbElem": smallPayload,
	}}}, MessageSceneGroup, options)
	if small.FaceID != 260 || small.Summary != "[偷看]" || small.IsLarge {
		t.Fatalf("small face = %+v", small)
	}
	smallNoDetail := parseOne[*IncomingFace](t, []wire.Message{{"commonElem": wire.Message{
		"serviceType": int32(33), "pbElem": smallPayload,
	}}}, MessageSceneGroup, ParseOptions{})
	if smallNoDetail.Summary != "[fallback]" {
		t.Fatalf("small face fallback = %+v", smallNoDetail)
	}

	bigPayload := mustWire(t, schemas.MessageExtraQBigFaceExtraSchema, wire.Message{
		"faceId": int32(5), "preview": "/big fallback",
	})
	bigSegments, err := ParseElements([]wire.Message{
		{"commonElem": wire.Message{"serviceType": int32(37), "pbElem": bigPayload}},
		{"text": wire.Message{"textMsg": "compatibility"}},
		{"text": wire.Message{"textMsg": "after"}},
	}, MessageSceneGroup, options)
	if err != nil || len(bigSegments) != 2 {
		t.Fatalf("big face layout = %#v, %v", bigSegments, err)
	}
	big := bigSegments[0].(*IncomingFace)
	if big.FaceID != 5 || big.Summary != "[超级]" || !big.IsLarge || bigSegments[1].(*IncomingText).Text != "after" {
		t.Fatalf("big face = %+v", big)
	}
	// The big-face factory consumes one following text compatibility element.
	segments, err := ParseElements([]wire.Message{
		{"commonElem": wire.Message{"serviceType": int32(37), "pbElem": bigPayload}},
		{"text": wire.Message{"textMsg": "compatibility"}},
	}, MessageSceneGroup, ParseOptions{})
	if err != nil || len(segments) != 1 || segments[0].(*IncomingFace).Summary != "[big fallback]" {
		t.Fatalf("big fallback = %#v, %v", segments, err)
	}
}

func TestReplyFactoriesAndNestedSegments(t *testing.T) {
	embedded := commonMessageWithElements(pushMsgGroupMessage, wire.Message{"text": wire.Message{"textMsg": "embedded"}})
	embeddedBytes := mustWire(t, schemas.MessageCommonMessageSchema, embedded)
	friendReserve := mustWire(t, schemas.MessageElemSourceMsgPbReserveSchema, wire.Message{"friendSequence": int64(765)})
	friendElem := roundTripElement(t, wire.Message{"srcMsg": wire.Message{
		"origSeqs": []int64{999}, "senderUin": int64(123), "time": int64(456), "pbReserve": friendReserve,
		"srcMsg": embeddedBytes, "elems": []wire.Message{{"text": wire.Message{"textMsg": "quoted"}}},
	}})
	friend := parseOne[*IncomingReply](t, []wire.Message{friendElem}, MessageSceneFriend, ParseOptions{})
	if friend.Sequence != 765 || friend.SenderUIN != 123 || friend.Timestamp != 456 || friend.SenderName == nil ||
		*friend.SenderName != "Sender card" || len(friend.Segments) != 1 || friend.Segments[0].(*IncomingText).Text != "quoted" {
		t.Fatalf("friend reply = %+v", friend)
	}

	groupElem := wire.Message{"srcMsg": wire.Message{
		"origSeqs": []int64{999, 1000}, "senderUin": int64(123), "time": int64(456),
		"elems": []wire.Message{{"text": wire.Message{"textMsg": "quoted"}}},
	}}
	group := parseOne[*IncomingReply](t, []wire.Message{groupElem}, MessageSceneGroup, ParseOptions{})
	if group.Sequence != 999 || group.SenderName != nil {
		t.Fatalf("group reply = %+v", group)
	}

	mentionReserve := mustWire(t, schemas.MessageExtraTextResvAttrSchema, wire.Message{"atType": int32(2)})
	segments, err := ParseElements([]wire.Message{
		groupElem,
		{"text": wire.Message{"textMsg": "@123", "attr6Buf": make([]byte, 11), "pbReserve": mentionReserve}},
		{"text": wire.Message{"textMsg": " "}},
		{"text": wire.Message{"textMsg": "answer"}},
	}, MessageSceneGroup, ParseOptions{})
	if err != nil || len(segments) != 2 {
		t.Fatalf("group reply compatibility parsing = %#v, %v", segments, err)
	}
	if _, ok := segments[0].(*IncomingReply); !ok || segments[1].(*IncomingText).Text != "answer" {
		t.Fatalf("group reply compatibility segments = %#v", segments)
	}
}

func TestMediaFactoriesAndWireRoundTrips(t *testing.T) {
	for _, businessType := range []int32{10, 20} {
		elem := roundTripElement(t, makeMediaElement(t, businessType, "image-id", 640, 480, 0, 0, ""))
		image := parseOne[*IncomingImage](t, []wire.Message{elem}, MessageSceneGroup, ParseOptions{})
		if image.FileID != "image-id" || image.Width != 640 || image.Height != 480 ||
			image.SubType != ImageSubTypeNormal || image.Summary != "[图片]" {
			t.Fatalf("image business %d = %+v", businessType, image)
		}
	}
	sticker := parseOne[*IncomingImage](t, []wire.Message{
		makeMediaElement(t, 10, "sticker", 1, 2, 0, 7, "[动画表情]"),
	}, MessageSceneFriend, ParseOptions{})
	if sticker.SubType != ImageSubTypeSticker || sticker.Summary != "[动画表情]" {
		t.Fatalf("sticker = %+v", sticker)
	}

	for _, businessType := range []int32{12, 22} {
		record := parseOne[*IncomingRecord](t, []wire.Message{
			roundTripElement(t, makeMediaElement(t, businessType, "record-id", 0, 0, 12, 0, "")),
		}, MessageSceneGroup, ParseOptions{})
		if record.FileID != "record-id" || record.Duration != 12 {
			t.Fatalf("record business %d = %+v", businessType, record)
		}
	}
	for _, businessType := range []int32{11, 21} {
		video := parseOne[*IncomingVideo](t, []wire.Message{
			roundTripElement(t, makeMediaElement(t, businessType, "video-id", 1920, 1080, 31, 0, "")),
		}, MessageSceneGroup, ParseOptions{})
		if video.FileID != "video-id" || video.Duration != 31 || video.Width != 1920 || video.Height != 1080 {
			t.Fatalf("video business %d = %+v", businessType, video)
		}
	}
}

func TestGroupFileFactory(t *testing.T) {
	elem := roundTripElement(t, groupFileElement(t, "file-id", "report.pdf", 987654321))
	file := parseOne[*IncomingFile](t, []wire.Message{elem}, MessageSceneGroup, ParseOptions{})
	if file.FileID != "file-id" || file.FileName != "report.pdf" || file.FileSize != 987654321 || file.FileHash != nil {
		t.Fatalf("group file = %+v", file)
	}
	segments, err := ParseElements([]wire.Message{elem}, MessageSceneFriend, ParseOptions{})
	if err != nil || len(segments) != 0 {
		t.Fatalf("group file in friend scene = %#v, %v", segments, err)
	}
}

func TestMarketFaceLightAppAndMarkdownFactories(t *testing.T) {
	market := wire.Message{"marketFace": wire.Message{
		"summary": "[市场表情]", "faceId": []byte{0xab, 0x01, 0xff}, "tabId": int32(77), "key": "secret",
	}}
	parsedMarket := parseOne[*IncomingMarketFace](t, []wire.Message{
		roundTripElement(t, market), {"text": wire.Message{"textMsg": "[市场表情]"}},
	}, MessageSceneGroup, ParseOptions{})
	if parsedMarket.EmojiID != "ab01ff" || parsedMarket.EmojiPackageID != 77 || parsedMarket.Key != "secret" ||
		parsedMarket.URL != "https://gxh.vip.qq.com/club/item/parcel/item/ab/ab01ff/raw300.gif" {
		t.Fatalf("market face = %+v", parsedMarket)
	}
	// A final MarketFace must not perform an out-of-range companion peek.
	if got := parseOne[*IncomingMarketFace](t, []wire.Message{market}, MessageSceneGroup, ParseOptions{}); got.Summary != "[市场表情]" {
		t.Fatalf("last market face = %+v", got)
	}

	jsonPayload := `{"app":"com.example.demo","detail":{"x":"<&>"}}`
	light := parseOne[*IncomingLightApp](t, []wire.Message{
		{"lightAppElem": wire.Message{"bytesData": mustCompressed(t, jsonPayload)}},
		{"text": wire.Message{"textMsg": "compatibility"}},
	}, MessageSceneGroup, ParseOptions{})
	if light.AppName != "com.example.demo" || light.JSONPayload != jsonPayload {
		t.Fatalf("light app = %+v", light)
	}
	// A final LightApp is also safe and retains the exact JSON payload.
	if got := parseOne[*IncomingLightApp](t, []wire.Message{
		{"lightAppElem": wire.Message{"bytesData": mustCompressed(t, jsonPayload)}},
	}, MessageSceneGroup, ParseOptions{}); !reflect.DeepEqual(got, light) {
		t.Fatalf("last light app = %+v, want %+v", got, light)
	}

	markdownPayload := mustWire(t, schemas.MessageExtraMarkdownExtraSchema, wire.Message{"content": "**bold**"})
	segments, err := ParseElements([]wire.Message{
		{"text": wire.Message{"textMsg": "compatibility"}},
		{"commonElem": wire.Message{"serviceType": int32(45), "businessType": int32(1), "pbElem": markdownPayload}},
	}, MessageSceneGroup, ParseOptions{})
	if err != nil || len(segments) != 1 {
		t.Fatalf("Markdown layout = %#v, %v", segments, err)
	}
	markdown, ok := segments[0].(*IncomingMarkdown)
	if !ok || markdown.Content != "**bold**" {
		t.Fatalf("Markdown = %#v", segments[0])
	}
}

func TestIncomingLightAppDistinguishesEmptyAndAbsentApp(t *testing.T) {
	const emptyApp = `{"app":""}`
	light := parseOne[*IncomingLightApp](t, []wire.Message{
		{"lightAppElem": wire.Message{"bytesData": mustCompressed(t, emptyApp)}},
	}, MessageSceneGroup, ParseOptions{})
	if light.AppName != "" || light.JSONPayload != emptyApp {
		t.Fatalf("explicit empty light app = %+v", light)
	}

	segments, err := ParseElements([]wire.Message{
		{"lightAppElem": wire.Message{"bytesData": mustCompressed(t, `{}`)}},
	}, MessageSceneGroup, ParseOptions{})
	if err != nil || len(segments) != 0 {
		t.Fatalf("absent light app name = %#v, %v", segments, err)
	}
}

func TestUnknownAndUnsupportedElementsAreSkipped(t *testing.T) {
	segments, err := ParseElements([]wire.Message{
		{"videoFile": wire.Message{}},
		{"commonElem": wire.Message{"serviceType": int32(48), "businessType": int32(99), "pbElem": []byte{1}}},
		{"text": wire.Message{"textMsg": "kept"}},
	}, MessageSceneGroup, ParseOptions{})
	if err != nil || len(segments) != 1 || segments[0].(*IncomingText).Text != "kept" {
		t.Fatalf("unknown elements = %#v, %v", segments, err)
	}
}
