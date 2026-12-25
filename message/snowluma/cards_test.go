package snowluma

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestLightAppForwardGenericJSONAndCompatibilityText(t *testing.T) {
	forwardJSON := `{"app":"com.tencent.multimsg","meta":{"detail":{"resid":"inner-res-1","uniseq":"uuid-1"}}}`
	body := richBody(wireMessage("lightApp", wire.Message{"data": compressedCard(t, forwardJSON)}))
	forward := requireElement[*ForwardElement](t, DecodeRichBody(body, true), 0)
	if forward.ResID != "inner-res-1" || forward.ForwardUUID != "uuid-1" {
		t.Fatalf("forward = %#v", forward)
	}

	miniApp := `{"app":"com.tencent.miniapp_01","prompt":"[QQ小程序]","meta":{"detail_1":{"title":"哔哩哔哩"}}}`
	body = richBody(
		wireMessage("lightApp", wire.Message{"data": compressedCard(t, miniApp)}),
		wireMessage("text", wire.Message{"str": "当前QQ版本不支持此应用，请升级"}),
		wireMessage("text", wire.Message{"str": "@someone", "attr6Buf": []byte{0, 1, 0, 0, 0, 0, 0, 0, 0x12, 0x34, 0x56, 0x78, 0}}),
	)
	elements := DecodeRichBody(body, true)
	if len(elements) != 2 || elements[0].Type() != ElementJSON || elements[1].Type() != ElementAt {
		t.Fatalf("card compatibility result = %#v", elements)
	}
	if got := requireElement[*AtElement](t, elements, 1).TargetUIN; got != 0x00123456 {
		t.Fatalf("mention UIN = %#x", got)
	}
}

func TestCardsFailOpenWithoutSuppressingFallback(t *testing.T) {
	for _, test := range []struct {
		name string
		elem wire.Message
		want string
	}{
		{"bad rich zlib", wireMessage("richMsg", wire.Message{"serviceId": int32(35), "template1": []byte{1, 1, 2, 3}}), "inflate_failed:Z_DATA_ERROR"},
		{"marker only", wireMessage("richMsg", wire.Message{"serviceId": int32(35), "template1": []byte{0}}), "marker_without_payload"},
		{"non XML", wireMessage("richMsg", wire.Message{"serviceId": int32(35), "template1": plainCard("not xml")}), "invalid_xml"},
		{"non JSON", wireMessage("lightApp", wire.Message{"data": plainCard("not-json")}), "invalid_json"},
		{"JSON array", wireMessage("lightApp", wire.Message{"data": plainCard("[]")}), "invalid_json_object"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := DecodeRichBodyResult(richBody(test.elem, wireMessage("text", wire.Message{"str": "keep me"})), true)
			if len(result.Elements) != 1 || result.Elements[0].Type() != ElementText {
				t.Fatalf("fallback lost: %#v", result.Elements)
			}
			if !diagnosticWithReason(result, test.want) {
				t.Fatalf("missing %q diagnostic: %#v", test.want, result.Diagnostics)
			}
		})
	}
}

func TestRichMsgJSONRequiresObject(t *testing.T) {
	for _, payload := range []string{`{"a":1}`, `[]`, `null`, `1`, `{bad}`} {
		result := DecodeRichBodyResult(richBody(wireMessage("richMsg", wire.Message{"serviceId": int32(1), "template1": plainCard(payload)})), true)
		if payload == `{"a":1}` {
			if got := requireElement[*JSONElement](t, result.Elements, 0).Text; got != payload {
				t.Fatalf("JSON text = %q", got)
			}
		} else if len(result.Elements) != 0 || len(result.Diagnostics) == 0 {
			t.Fatalf("invalid JSON object accepted: %q, %#v", payload, result)
		}
	}
}

func TestMarkdownBusinessTypesAndSiblingSuppression(t *testing.T) {
	markdown := mustMarshal(t, schemas.ActionMarkdownDataSchema, wire.Message{"content": "# Weather\n**Sunny**", "processMsg": "Weather: Sunny"})
	body := richBody(
		wireMessage("text", wire.Message{"str": "Weather: Sunny"}),
		wireMessage("commonElem", wire.Message{"serviceType": int32(45), "businessType": uint32(1), "pbElem": markdown}),
	)
	if got := requireElement[*MarkdownElement](t, DecodeRichBody(body, true), 0).Text; got != "# Weather\n**Sunny**" {
		t.Fatalf("markdown = %q", got)
	}
	for _, businessType := range []uint32{1, 3, 4} {
		content := "## Agent answer"
		if businessType == 3 {
			content = "ordinary business-three markdown"
		}
		payload := mustMarshal(t, schemas.ActionMarkdownDataSchema, wire.Message{"content": content})
		body := richBody(wireMessage("commonElem", wire.Message{"serviceType": int32(45), "businessType": businessType, "pbElem": payload}))
		if got := requireElement[*MarkdownElement](t, DecodeRichBody(body, true), 0).Text; got != content {
			t.Fatalf("business %d = %q", businessType, got)
		}
	}

	malformed := richBody(
		wireMessage("text", wire.Message{"str": "readable fallback"}),
		wireMessage("commonElem", wire.Message{"serviceType": int32(45), "businessType": uint32(1), "pbElem": []byte{0x0a, 0x05, 0x41}}),
	)
	result := DecodeRichBodyResult(malformed, true)
	if len(result.Elements) != 1 || result.Elements[0].Type() != ElementText || !diagnosticWithReason(result, "protobuf_truncated") {
		t.Fatalf("malformed markdown result = %#v", result)
	}
}

func TestInlineKeyboardPortedFixture(t *testing.T) {
	payload := mustMarshal(t, schemas.ElementInlineKeyboardExtraSchema, wire.Message{"keyboard": wire.Message{
		"botAppid": uint64(9007199254740993),
		"rows": []wire.Message{{"buttons": []wire.Message{{
			"id":         "btn-1",
			"renderData": wire.Message{"label": "Run", "visitedLabel": "Done", "style": uint32(1)},
			"action": wire.Message{
				"type": uint32(2), "permission": wire.Message{"type": uint32(2), "specifyRoleIds": []string{"admin"}, "specifyUserIds": []string{"u_10001"}},
				"clickLimit": uint32(3), "unsupportedTips": "Admins only", "data": "callback-data", "atBotShowChannelList": true,
				"reply": false, "enter": true, "anchor": uint32(9),
			},
		}}}},
	}})
	wantRows := []InlineKeyboardRow{{Buttons: []InlineKeyboardButton{{
		ID: "btn-1", Label: "Run", VisitedLabel: "Done", Style: 1, Type: 2, ClickLimit: 3,
		UnsupportedTips: "Admins only", Data: "callback-data", AtBotShowChannelList: true,
		PermissionType: 2, SpecifyRoleIDs: []string{"admin"}, SpecifyUserIDs: []string{"u_10001"},
		IsReply: false, Enter: true, Anchor: 9,
	}}}}
	for _, serviceType := range []int32{46, 50, 51} {
		body := richBody(wireMessage("commonElem", wire.Message{"serviceType": serviceType, "businessType": uint32(1), "pbElem": payload}))
		keyboard := requireElement[*InlineKeyboardElement](t, DecodeRichBody(roundTripBody(t, body), true), 0)
		if keyboard.BotAppID != "9007199254740993" || !reflect.DeepEqual(keyboard.Rows, wantRows) {
			t.Fatalf("service %d keyboard = %#v", serviceType, keyboard)
		}
	}
	unsupported := richBody(wireMessage("commonElem", wire.Message{"serviceType": int32(46), "businessType": uint32(2), "pbElem": payload}))
	if elements := DecodeRichBody(unsupported, true); len(elements) != 0 {
		t.Fatalf("unsupported keyboard emitted %#v", elements)
	}
}

func TestCardOutputBudgets(t *testing.T) {
	tooLarge := strings.Repeat("a", MaxRichCardOutputBytes+1)
	result := DecodeRichBodyResult(richBody(
		wireMessage("lightApp", wire.Message{"data": compressedCard(t, tooLarge)}),
		wireMessage("text", wire.Message{"str": "bounded fallback"}),
	), true)
	if len(result.Elements) != 1 || result.Elements[0].Type() != ElementText || !diagnosticWithReason(result, "output_limit_exceeded") {
		t.Fatalf("per-card bound result: %d elements, %#v", len(result.Elements), result.Diagnostics)
	}

	payloadBytes, err := json.Marshal(map[string]any{"app": "budget-test", "data": strings.Repeat("x", 3*1024*1024)})
	if err != nil {
		t.Fatal(err)
	}
	card := compressedCard(t, string(payloadBytes))
	result = DecodeRichBodyResult(richBody(
		wireMessage("lightApp", wire.Message{"data": card}),
		wireMessage("lightApp", wire.Message{"data": card}),
		wireMessage("lightApp", wire.Message{"data": card}),
	), true)
	if len(result.Elements) != 2 || !diagnosticWithReason(result, "message_output_budget_exceeded") {
		t.Fatalf("message budget = %d elements, %#v", len(result.Elements), result.Diagnostics)
	}

	malformedJSON := compressedCard(t, strings.Repeat("x", 3*1024*1024))
	result = DecodeRichBodyResult(richBody(
		wireMessage("lightApp", wire.Message{"data": malformedJSON}),
		wireMessage("lightApp", wire.Message{"data": malformedJSON}),
		wireMessage("lightApp", wire.Message{"data": malformedJSON}),
		wireMessage("lightApp", wire.Message{"data": malformedJSON}),
	), true)
	exhausted := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Reason == "message_output_budget_exceeded" {
			exhausted++
		}
	}
	if len(result.Elements) != 0 || exhausted != 2 {
		t.Fatalf("malformed budget charges = %d exhausted (%#v)", exhausted, result.Diagnostics)
	}
}
