package snowluma

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func flashBody(t *testing.T, value any) wire.Message {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	content := `[闪传](mqqapi://markdown/node?nodeType=richui&json=` + encodeURIComponent(string(encoded)) + `)`
	markdown := mustMarshal(t, schemas.ActionMarkdownDataSchema, wire.Message{"content": content})
	return richBody(wireMessage("commonElem", wire.Message{"serviceType": int32(45), "businessType": uint32(3), "pbElem": markdown}))
}

func TestFlashTransferLegacyCards(t *testing.T) {
	flash := requireElement[*FlashFileElement](t, DecodeRichBody(flashBody(t, map[string]any{
		"busId": "FlashTransfer", "templateId": "flash", "version": 2,
		"layout": map[string]any{"viewId": "flash_file", "width": -2, "height": -2},
		"data":   map[string]any{"fileSetId": "fs-abc-123", "title": "report.pdf", "sceneType": 2},
	}), true), 0)
	if flash.FilesetID != "fs-abc-123" || flash.FileName != "report.pdf" || flash.SceneType != 2 {
		t.Fatalf("flash = %#v", flash)
	}

	flash = requireElement[*FlashFileElement](t, DecodeRichBody(flashBody(t, map[string]any{
		"busId": "FlashTransfer", "templateId": "flash",
		"layout": map[string]any{"deep": map[string]any{"nested": map[string]any{"filesetId": "fs-deep", "name": "a.zip"}}},
	}), true), 0)
	if flash.FilesetID != "fs-deep" || flash.FileName != "a.zip" || flash.SceneType != 0 {
		t.Fatalf("deep flash = %#v", flash)
	}

	if elements := DecodeRichBody(flashBody(t, map[string]any{"busId": "FlashTransfer", "templateId": "flash"}), true); len(elements) != 0 {
		t.Fatalf("identity-less flash emitted %#v", elements)
	}
	if elements := DecodeRichBody(flashBody(t, map[string]any{"busId": "SomethingElse", "templateId": "button"}), true); len(elements) != 1 || elements[0].Type() != ElementMarkdown {
		t.Fatalf("ordinary markdown misclassified: %#v", elements)
	}
}

var currentNTCardJSON = map[string]any{
	"busId": "FlashTransfer", "templateId": "flash", "version": 2,
	"layout": map[string]any{"viewId": "flash_file", "width": -2, "height": -2, "direction": "horizontal"},
	"attributes": map[string]any{
		"viewId": "flash_file",
		"attributes": []any{map[string]any{
			"viewId": "file",
			"scheme": "mqqrouter://flash_transfer/open_fileset?fileset_id=fs-nt-358&version=1&channel_id=1&src_type=internal&scene_type=1",
		}},
	},
}

func currentNTFlashBody(t *testing.T, ext wire.Message, summary string) wire.Message {
	t.Helper()
	encoded, err := json.Marshal(currentNTCardJSON)
	if err != nil {
		t.Fatal(err)
	}
	markdown := wire.Message{
		"content": `[闪传](mqqapi://markdown/node?nodeType=richui&json=` + encodeURIComponent(string(encoded)) + `)`,
		"summary": summary,
	}
	if ext != nil {
		markdown["extType"] = uint32(1)
		markdown["extInfo"] = ext
	}
	payload := mustMarshal(t, schemas.ActionMarkdownDataSchema, markdown)
	return richBody(wireMessage("commonElem", wire.Message{"serviceType": int32(45), "businessType": uint32(3), "pbElem": payload}))
}

func TestFlashTransferCurrentNTCards(t *testing.T) {
	body := currentNTFlashBody(t, wire.Message{"filesetId": "fs-nt-358", "name": "cpwd截图.zip", "fileSize": uint32(9196055)}, "[QQ闪传] cpwd截图.zip")
	flash := requireElement[*FlashFileElement](t, DecodeRichBody(body, true), 0)
	if flash.FilesetID != "fs-nt-358" || flash.FileName != "cpwd截图.zip" || flash.SceneType != 1 {
		t.Fatalf("current flash = %#v", flash)
	}

	body = currentNTFlashBody(t, wire.Message{
		"filesetId": "fs-nt-358", "name": "a.zip",
		"thumbnail": wire.Message{"download": wire.Message{"field1": uint32(2), "downloadUrl": "https://example.test/cover.jpg"}},
	}, "")
	flash = requireElement[*FlashFileElement](t, DecodeRichBody(body, true), 0)
	if flash.ThumbURL != "https://example.test/cover.jpg" {
		t.Fatalf("cover URL = %q", flash.ThumbURL)
	}

	flash = requireElement[*FlashFileElement](t, DecodeRichBody(currentNTFlashBody(t, nil, ""), true), 0)
	if flash.FilesetID != "fs-nt-358" || flash.FileName != "" || flash.SceneType != 1 {
		t.Fatalf("scheme fallback = %#v", flash)
	}

	truncated := `[闪传](mqqapi://markdown/node?nodeType=richui&json=%7B%22busId%22%3A%22FlashTransfer%22%2C%22src%22%3A%22`
	payload := mustMarshal(t, schemas.ActionMarkdownDataSchema, wire.Message{
		"content": truncated, "summary": "[QQ闪传] report.pdf", "extType": uint32(1),
		"extInfo": wire.Message{"filesetId": "fs-from-ext", "name": "report.pdf"},
	})
	body = richBody(wireMessage("commonElem", wire.Message{"serviceType": int32(45), "businessType": uint32(3), "pbElem": payload}))
	flash = requireElement[*FlashFileElement](t, DecodeRichBody(body, true), 0)
	if flash.FilesetID != "fs-from-ext" || flash.FileName != "report.pdf" || flash.SceneType != 0 {
		t.Fatalf("truncated richui fallback = %#v", flash)
	}
}

func TestIssue358SourceFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/issue-358-flash-push.hex")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hex.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	push := mustUnmarshal(t, schemas.MessagePushMsgSchema, raw)
	body := child(child(push, "message"), "body")
	elements := DecodeRichBody(body, false)
	flash := requireElement[*FlashFileElement](t, elements, 0)
	if len(elements) != 1 || flash.FilesetID != "[UUID]" || flash.FileName != "cpwd截图.zip" || flash.SceneType != 0 || flash.ThumbURL != "[FILE_URL]" {
		t.Fatalf("source fixture = %#v", elements)
	}
}
