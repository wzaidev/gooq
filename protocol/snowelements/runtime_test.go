package snowelements

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/protocol/ext"
	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	snowprotocol "github.com/wzaidev/gooq/protocol/snowluma"
	"github.com/wzaidev/gooq/snowluma/bridge"
	"github.com/wzaidev/gooq/snowluma/identity"
	"github.com/wzaidev/gooq/wire"
)

type runtimeUploadSender struct {
	response    wire.Message
	oidbCommand int32
	command     string
	calls       int
}

func (s *runtimeUploadSender) SendRawPacket(_ context.Context, command string, _ []byte, _ ...time.Duration) (ext.SendPacketResult, error) {
	s.calls++
	s.command = command
	oidbCommand := s.oidbCommand
	if oidbCommand == 0 {
		oidbCommand = 0x11c4
	}
	payload, err := ext.EncodeOidbEnvelope(proton.HighwayNTV2UploadRichMediaRespSchema, ext.OidbEnvelope{
		Command: oidbCommand, SubCommand: 100,
		Body: wire.Message{"respHead": wire.Message{"retCode": uint32(0)}, "upload": s.response},
	})
	if err != nil {
		return ext.SendPacketResult{}, err
	}
	return ext.SendPacketResult{Success: true, GotResponse: true, ResponseData: payload}, nil
}

func runtimePNG(t *testing.T) []byte {
	t.Helper()
	var output bytes.Buffer
	if err := png.Encode(&output, image.NewNRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestRuntimeBindUsesRealImageServiceAndFaceResolver(t *testing.T) {
	groupID := uint64(99)
	sender := &runtimeUploadSender{response: wire.Message{
		"msgInfo": wire.Message{"msgInfoBody": []wire.Message{{
			"index": wire.Message{
				"fileUuid": "runtime-resource", "info": wire.Message{"fileHash": "hash", "fileName": "runtime.png"},
			},
			"picture": wire.Message{
				"domain": "cdn.example.test", "urlPath": "/download", "ext": wire.Message{"originalParameter": "?rkey=runtime"},
			},
		}}},
	}}
	account := bridge.NewContext(identity.NewMemory("10001"), nil, time.Now())
	send := &SendContext{GroupID: &groupID}
	runtime := Runtime{
		Account: account, Extensions: ext.NewContext(sender), Uploader: &highway.Uploader{},
		Faces: snowprotocol.NewSysFaceStore(snowprotocol.SysFaceStoreOptions{
			FetchCatalog: func(context.Context, snowprotocol.OidbSender) ([]snowprotocol.SysFacePackEntry, error) {
				return []snowprotocol.SysFacePackEntry{{PackName: "classic", Emojis: []snowprotocol.SysFaceEntry{{QSid: "1", QDes: "/微笑"}}}}, nil
			},
			FetchFace: func(context.Context, snowprotocol.OidbSender, int) (*snowprotocol.SysFaceEntry, error) {
				return &snowprotocol.SysFaceEntry{QSid: "1", QDes: "/微笑"}, nil
			},
		}),
	}
	if err := runtime.Bind(send); err != nil {
		t.Fatal(err)
	}
	if send.UploadVideo == nil || send.UploadVoice == nil || send.ResolveFace == nil || send.Identity == nil || send.Files == nil {
		t.Fatal("production capabilities were not all installed")
	}
	element := Element{
		"type": "image", "url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(runtimePNG(t)),
		"fileId": "old-id", "imageUrl": "old-url", "subType": 1,
	}
	content, err := BuildSendContent(context.Background(), []Element{element}, send)
	if err != nil {
		t.Fatalf("normal bound image send failed: %v", err)
	}
	if sender.calls != 1 || sender.command != "OidbSvcTrpcTcp.0x11c4_100" {
		t.Fatalf("OIDB calls = %d, command = %q", sender.calls, sender.command)
	}
	if len(content.Elems) != 1 {
		t.Fatalf("elements = %#v", content.Elems)
	}
	if element["imageUrl"] != "https://cdn.example.test/download?rkey=runtime" {
		t.Fatalf("image URL = %v", element["imageUrl"])
	}
	if element["fileId"] == "old-id" || element["mediaNode"] == nil || element["width"] != uint32(2) || element["height"] != uint32(3) {
		t.Fatalf("self-sent metadata was not updated: %#v", element)
	}
	face, err := send.ResolveFace(context.Background(), 1)
	if err != nil || face.Kind != FaceWireClassic {
		t.Fatalf("face = %#v, %v", face, err)
	}
}

type runtimeSilkAddon struct{ conversions int }

func (a *runtimeSilkAddon) GetDuration(context.Context, string) (float64, error) { return 2, nil }
func (a *runtimeSilkAddon) ConvertToNTSilkTCT(_ context.Context, _, output string) error {
	a.conversions++
	return os.WriteFile(output, []byte("#!SILK_V3converted"), 0o600)
}

func TestRuntimeBindStagesVoiceBeforeSilkValidation(t *testing.T) {
	sender := &runtimeUploadSender{oidbCommand: 0x126d, response: wire.Message{
		"msgInfo": wire.Message{"msgInfoBody": []wire.Message{{
			"index": wire.Message{"fileUuid": "voice-resource", "info": wire.Message{}},
		}}}, "compatQMsg": []byte{0x22, 0x01, 0x00},
	}}
	account := bridge.NewContext(identity.NewMemory("10001"), nil, time.Now())
	send := &SendContext{UserUID: "friend", Scene: SceneDirectPrivate}
	addon := &runtimeSilkAddon{}
	if err := (Runtime{Account: account, Extensions: ext.NewContext(sender), Uploader: &highway.Uploader{}, FFmpeg: addon, PTTTempDir: t.TempDir()}).Bind(send); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "voice.silk")
	if err := os.WriteFile(source, []byte("#!SILK_V3\x02voice"), 0o600); err != nil {
		t.Fatal(err)
	}
	element := Element{"type": "record", "url": source}
	content, err := BuildSendContent(context.Background(), []Element{element}, send)
	if err != nil {
		t.Fatal(err)
	}
	if sender.command != "OidbSvcTrpcTcp.0x126d_100" || addon.conversions != 0 {
		t.Fatalf("voice command = %q, conversions = %d", sender.command, addon.conversions)
	}
	if !bytes.Equal(content.VoiceCompatibility, []byte{0x22, 0x01, 0x00}) || element["duration"] != uint32(2) || element["mediaNode"] == nil {
		t.Fatalf("voice result = %#v, element = %#v", content, element)
	}
}

func TestRuntimeBindRejectsMissingRealCapabilities(t *testing.T) {
	if err := (Runtime{}).Bind(&SendContext{}); err == nil {
		t.Fatal("missing account unexpectedly bound")
	}
	account := bridge.NewContext(identity.NewMemory("10001"), nil, time.Now())
	if err := (Runtime{Account: account}).Bind(&SendContext{}); err == nil {
		t.Fatal("missing extension sender unexpectedly bound")
	}
	if err := (Runtime{Account: account, Extensions: ext.NewContext(&runtimeUploadSender{})}).Bind(&SendContext{}); err == nil {
		t.Fatal("missing Highway uploader unexpectedly bound")
	}
}

func TestRuntimeBindDoesNotMutateElementAfterFailure(t *testing.T) {
	groupID := uint64(99)
	sender := &runtimeUploadSender{response: wire.Message{
		"msgInfo": wire.Message{"msgInfoBody": []wire.Message{{
			"index": wire.Message{"fileUuid": "", "info": wire.Message{}},
		}}},
	}}
	account := bridge.NewContext(identity.NewMemory("10001"), nil, time.Now())
	send := &SendContext{GroupID: &groupID}
	if err := (Runtime{Account: account, Extensions: ext.NewContext(sender), Uploader: &highway.Uploader{}}).Bind(send); err != nil {
		t.Fatal(err)
	}
	element := Element{
		"type": "image", "url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(runtimePNG(t)), "imageUrl": "old-url",
	}
	_, err := BuildSendContent(context.Background(), []Element{element}, send)
	if err == nil {
		t.Fatal("missing image download reference became success")
	}
	if element["imageUrl"] != "old-url" || element["mediaNode"] != nil {
		t.Fatalf("failed upload mutated source metadata: %#v", element)
	}
}
