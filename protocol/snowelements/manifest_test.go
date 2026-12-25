package snowelements

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func requireValidation(t *testing.T, err error, code MessageElementValidationCode, elementType, field string) *MessageElementValidationError {
	t.Helper()
	if err == nil {
		t.Fatalf("expected validation error %s", code)
	}
	var validation *MessageElementValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("expected typed validation error, got %T: %v", err, err)
	}
	if validation.Code != code {
		t.Fatalf("code = %s, want %s (%v)", validation.Code, code, err)
	}
	if elementType != "" && validation.ElementType != elementType {
		t.Fatalf("element type = %q, want %q (%v)", validation.ElementType, elementType, err)
	}
	if field != "" && validation.Field != field {
		t.Fatalf("field = %q, want %q (%v)", validation.Field, field, err)
	}
	return validation
}

func sampleFieldValue(field string) any {
	switch field {
	case "replyElements":
		return []any{}
	case "forwardNews":
		return []any{map[string]any{"text": "preview"}}
	case "rows":
		return []any{map[string]any{"buttons": []any{}}}
	case "mediaNode":
		return map[string]any{}
	case "emojiId", "md5Hex":
		return strings.Repeat("ab", 16)
	case "sha1Hex":
		return strings.Repeat("cd", 20)
	case "flash", "noByteFallback", "large":
		return true
	case "botAppid":
		return "1"
	}
	if field == "targetUin" || field == "faceId" || field == "fileSize" || strings.HasPrefix(field, "reply") ||
		field == "subType" || field == "duration" || field == "width" || field == "height" ||
		field == "emojiPackageId" || field == "sceneType" || field == "forwardTSum" || strings.HasSuffix(field, "Format") {
		return 1
	}
	return "value"
}

func TestManifestReconcilesActualFourWaySets(t *testing.T) {
	if err := ReconcileDirection(W, WireBuilderTypes()); err != nil {
		t.Fatalf("W builder registry drifted: %v", err)
	}
	all := TypesForDirection(D)
	if len(all) != 16 {
		t.Fatalf("closed vocabulary has %d types, want 16", len(all))
	}
	if !reflect.DeepEqual(TypesForDirection(S), all) {
		t.Fatal("D and S support sets differ from the source manifest")
	}
	if !reflect.DeepEqual(TypesForDirection(P), TypesForDirection(W)) {
		t.Fatal("P and W support sets differ from the source manifest")
	}
	for _, unsupported := range []ElementType{ElementInlineKeyboard, ElementFlashFile} {
		if err := AssertValidMessageElement(Element{"type": unsupported}, W); err == nil {
			t.Fatalf("%s unexpectedly has a W handler", unsupported)
		}
	}
	handled := map[Direction][]ElementType{D: all, S: all, P: WireBuilderTypes(), W: WireBuilderTypes()}
	if err := ReconcileManifest(handled); err != nil {
		t.Fatalf("four-way reconciliation failed: %v", err)
	}
	if err := ReconcileDirection(W, WireBuilderTypes()[1:]); err == nil || !strings.Contains(err.Error(), "missing=") {
		t.Fatalf("missing handler was not reported: %v", err)
	}
	extra := append(WireBuilderTypes(), ElementInlineKeyboard)
	if err := ReconcileDirection(W, extra); err == nil || !strings.Contains(err.Error(), "unexpected=") {
		t.Fatalf("unexpected handler was not reported: %v", err)
	}
}

func TestManifestFieldsAreExecutableClosedContract(t *testing.T) {
	for elementType, spec := range ElementManifest {
		t.Run(string(elementType), func(t *testing.T) {
			seen := map[string]bool{}
			for _, field := range spec.Fields {
				if seen[field] {
					t.Fatalf("duplicate field %q", field)
				}
				seen[field] = true
			}
			for _, required := range spec.RequiredFields {
				if !seen[required] {
					t.Fatalf("required field %q is not declared", required)
				}
			}
			element := Element{"type": string(elementType)}
			for _, field := range spec.Fields {
				element[field] = sampleFieldValue(field)
			}
			if err := AssertValidMessageElement(element); err != nil {
				t.Fatalf("all declared fields should have validators: %v", err)
			}
		})
	}

	requireValidation(t, AssertValidMessageElement(Element{"type": "poke", "subType": 1, "faceId": 1}), ValidationUnexpectedField, "poke", "faceId")
	requireValidation(t, AssertValidMessageElement(Element{"type": "reply"}), ValidationMissingField, "reply", "replySeq")
	requireValidation(t, AssertValidMessageElement(Element{"type": "toString"}), ValidationUnknownType, "toString", "")
	requireValidation(t, AssertValidMessageElement(Element{"type": "mface", "emojiId": "zz"}, W), ValidationInvalidField, "mface", "emojiId")
	requireValidation(t, AssertValidMessageElement(Element{
		"type": "image", "url": "https://example.com/a.png", "md5Hex": "not-md5",
	}, W), ValidationInvalidField, "image", "md5Hex")
}

func TestValidationErrorsAreStableAndTyped(t *testing.T) {
	err := AssertValidMessageElement(Element{"type": "unknown-segment"}, W)
	validation := requireValidation(t, err, ValidationUnknownType, "unknown-segment", "")
	if validation.Error() != "unknown message element type: unknown-segment" {
		t.Fatalf("unexpected stable error text: %q", validation.Error())
	}
	requireValidation(t, AssertValidMessageElement(nil), ValidationInvalidField, "", "")
	requireValidation(t, AssertValidMessageElement(Element{"type": "inline_keyboard", "botAppid": "1", "rows": []any{}}, W), ValidationUnsendableType, "inline_keyboard", "")
}

func TestWireRangesHashesAndSources(t *testing.T) {
	requireValidation(t, AssertValidMessageElement(Element{"type": "file", "fileId": "fid", "fileSize": -1}, P), ValidationInvalidField, "file", "fileSize")
	requireValidation(t, AssertValidMessageElement(Element{
		"type": "image", "url": "file:///tmp/fallback-must-not-be-used.png", "noByteFallback": true,
	}, W), ValidationMissingField, "image", "md5Hex")
	requireValidation(t, AssertValidMessageElement(Element{
		"type": "record", "url": "voice.amr", "sha1Hex": "bad",
	}, W), ValidationInvalidField, "record", "sha1Hex")
	requireValidation(t, AssertValidMessageElement(Element{"type": "video", "url": "clip.mp4", "width": -1}, W), ValidationInvalidField, "video", "width")
	requireValidation(t, AssertValidMessageElement(Element{"type": "at", "targetUin": 1.5}), ValidationInvalidField, "at", "targetUin")
	requireValidation(t, AssertValidMessageElement(Element{"type": "at", "targetUin": float64(1 << 53)}), ValidationInvalidField, "at", "targetUin")

	validImageURL := Element{"type": "image", "imageUrl": "https://gchat.qpic.cn/received.jpg"}
	if err := AssertValidMessageElement(validImageURL, W); err != nil {
		t.Fatalf("received imageUrl-only re-send regressed: %v", err)
	}
	fingerprintOnly := Element{
		"type": "video", "noByteFallback": true,
		"md5Hex": strings.Repeat("a", 32), "sha1Hex": strings.Repeat("b", 40),
	}
	if err := AssertValidMessageElement(fingerprintOnly, W); err != nil {
		t.Fatalf("complete fast-upload fingerprint should be a source: %v", err)
	}
	requireValidation(t, AssertValidMessageElement(Element{
		"type": "record", "md5Hex": strings.Repeat("a", 32), "sha1Hex": strings.Repeat("b", 40),
	}, W), ValidationMissingField, "record", "url")
	requireValidation(t, AssertValidMessageElement(Element{"type": "file", "fileName": "doc.txt"}, W), ValidationMissingField, "file", "fileId")
}

func TestRecursiveReplyForwardAndKeyboardValidation(t *testing.T) {
	validReply := Element{
		"type": "reply", "replySeq": 1,
		"replyElements": []any{Element{"type": "text", "text": "quoted"}},
	}
	if err := AssertValidMessageElement(validReply, W); err != nil {
		t.Fatalf("valid recursive reply rejected: %v", err)
	}
	invalidReply := validReply
	invalidReply["replyElements"] = []any{Element{"type": "text", "text": "quoted", "extra": true}}
	requireValidation(t, AssertValidMessageElement(invalidReply), ValidationUnexpectedField, "text", "extra")

	validForward := Element{"type": "forward", "resId": "r", "forwardNews": []ForwardNews{{Text: "alice: hi"}}}
	if err := AssertValidMessageElement(validForward, W); err != nil {
		t.Fatalf("typed forward news should normalize: %v", err)
	}
	requireValidation(t, AssertValidMessageElement(Element{
		"type": "forward", "resId": "r", "forwardNews": []any{map[string]any{"text": "hi", "extra": 1}},
	}), ValidationInvalidField, "forward", "forwardNews")
	requireValidation(t, AssertValidMessageElement(Element{
		"type": "forward", "resId": "r", "forwardNews": []any{map[string]any{}},
	}), ValidationInvalidField, "forward", "forwardNews")

	button := InlineKeyboardButton{
		ID: "id", Label: "label", VisitedLabel: "visited", Style: 1, Type: 2, ClickLimit: 0,
		UnsupportedTips: "unsupported", Data: "data", AtBotShowChannelList: false, PermissionType: 0,
		SpecifyRoleIDs: []string{}, SpecifyUserIDs: []string{"1"}, IsReply: true, Enter: false, Anchor: 0,
	}
	keyboard := Element{
		"type": "inline_keyboard", "botAppid": "12345678901234567890",
		"rows": []InlineKeyboardRow{{Buttons: []InlineKeyboardButton{button}}},
	}
	if err := AssertValidMessageElement(keyboard); err != nil {
		t.Fatalf("valid normalized keyboard rejected: %v", err)
	}
	incomplete := map[string]any{"id": "id"}
	requireValidation(t, AssertValidMessageElement(Element{
		"type": "inline_keyboard", "botAppid": "1", "rows": []any{map[string]any{"buttons": []any{incomplete}}},
	}), ValidationInvalidField, "inline_keyboard", "rows")
	requireValidation(t, AssertValidMessageElement(Element{
		"type": "inline_keyboard", "botAppid": "12x", "rows": []any{},
	}), ValidationInvalidField, "inline_keyboard", "botAppid")
}

func TestDirectionSpecificJSONAndFaceSemantics(t *testing.T) {
	json := Element{"type": "json", "text": "not-json"}
	if err := AssertValidMessageElement(json, D); err != nil {
		t.Fatalf("receive-side JSON text must remain opaque: %v", err)
	}
	requireValidation(t, AssertValidMessageElement(json, W), ValidationInvalidField, "json", "text")
	for _, invalid := range []string{"null", "[]", `"text"`} {
		requireValidation(t, AssertValidMessageElement(Element{"type": "json", "text": invalid}, P), ValidationInvalidField, "json", "text")
	}
	if err := AssertValidMessageElement(Element{"type": "json", "text": `{"ok":true}`}, W); err != nil {
		t.Fatalf("valid JSON object rejected: %v", err)
	}
	requireValidation(t, AssertValidMessageElement(Element{"type": "face", "faceId": 1, "resultId": " "}, W), ValidationInvalidField, "face", "resultId")
	requireValidation(t, AssertValidMessageElement(Element{
		"type": "face", "faceId": 1, "large": false, "resultId": "r",
	}, W), ValidationInvalidField, "face", "resultId")
	if err := AssertValidMessageElement(Element{"type": "face", "faceId": 1, "large": false, "resultId": "r"}, D); err != nil {
		t.Fatalf("receive-side face result metadata should remain valid: %v", err)
	}
}

func TestStandaloneMessagePolicies(t *testing.T) {
	requireValidation(t, AssertVideoSendPolicy(2, 2), ValidationUnsendableType, "video", "")
	requireValidation(t, AssertVideoSendPolicy(1, 2), ValidationUnsendableType, "video", "")
	if err := AssertVideoSendPolicy(1, 1); err != nil {
		t.Fatal(err)
	}
	for _, scene := range []OutboundMessageScene{"", SceneGroup, SceneGroupTemp, SceneForward} {
		requireValidation(t, AssertWindowShakeSendPolicy(1, 1, scene), ValidationUnsendableType, "poke", "")
	}
	requireValidation(t, AssertWindowShakeSendPolicy(1, 2, SceneDirectPrivate), ValidationUnsendableType, "poke", "")
	requireValidation(t, AssertWindowShakeSendPolicy(2, 2, SceneDirectPrivate), ValidationUnsendableType, "poke", "")
	if err := AssertWindowShakeSendPolicy(1, 1, SceneDirectPrivate); err != nil {
		t.Fatal(err)
	}
}

func TestInputSugarList(t *testing.T) {
	want := []string{"anonymous", "contact", "dice", "location", "music", "node", "rps", "shake", "share"}
	if got := InputSugarSegments(); !reflect.DeepEqual(got, want) {
		t.Fatalf("input sugar = %v, want %v", got, want)
	}
}
