package msgpush

import (
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

var (
	privateHead = Head{MsgType: 166}
	controlHead = Head{MsgType: 166, C2CCmd: 75}
	groupHead   = Head{MsgType: 82}
)

func TestClassifyDropsC2CControlEvenWithElements(t *testing.T) {
	if !IsC2CControlPush(controlHead) {
		t.Fatal("166/75 must be a control push")
	}
	body := &Body{RichText: &RichText{Elems: []wire.Message{{
		"text": wire.Message{"str": "noise"},
	}}}}
	if got := ClassifyMessageSurvival(controlHead, 1, body); got != DropControl {
		t.Fatalf("survival = %q, want %q", got, DropControl)
	}
}

func TestC2CControlRouteTableIsExact(t *testing.T) {
	commands := []uint32{1, 73, 75, 129, 131, 133, 135, 192}
	for _, msgType := range []uint32{141, 166, 167} {
		for _, command := range commands {
			if !IsC2CControlPush(Head{MsgType: msgType, C2CCmd: command}) {
				t.Errorf("expected control route %d/%d", msgType, command)
			}
		}
	}
	for _, head := range []Head{
		{MsgType: 82, C2CCmd: 75}, {MsgType: 166, C2CCmd: 0},
		{MsgType: 166, C2CCmd: 74}, {MsgType: 528, C2CCmd: 75},
	} {
		if IsC2CControlPush(head) {
			t.Errorf("unexpected control route %+v", head)
		}
	}
}

func TestClassifyDropsGenuinelyEmptyNonControlBody(t *testing.T) {
	body := &Body{RichText: &RichText{Elems: []wire.Message{}}}
	if !IsBlankMessage(0, body) {
		t.Fatal("empty body must be blank")
	}
	for _, head := range []Head{privateHead, groupHead} {
		if got := ClassifyMessageSurvival(head, 0, body); got != DropBlank {
			t.Fatalf("survival for %d = %q, want %q", head.MsgType, got, DropBlank)
		}
	}
}

func TestClassifyKeepsUndecodedContent(t *testing.T) {
	body := &Body{RichText: &RichText{Elems: []wire.Message{{
		"commonElem": wire.Message{"serviceType": int32(999), "businessType": uint32(0)},
	}}}}
	if IsBlankMessage(0, body) {
		t.Fatal("undecoded content is not blank")
	}
	if got := ClassifyMessageSurvival(privateHead, 0, body); got != KeepUndecoded {
		t.Fatalf("survival = %q, want %q", got, KeepUndecoded)
	}
}

func TestClassifyKeepsDecodedElements(t *testing.T) {
	body := &Body{RichText: &RichText{Elems: []wire.Message{{
		"text": wire.Message{"str": "hi"},
	}}}}
	if got := ClassifyMessageSurvival(privateHead, 1, body); got != Keep {
		t.Fatalf("survival = %q, want %q", got, Keep)
	}
}

func TestDropsOfflineFileDownloadReceiptDespiteDecodedFile(t *testing.T) {
	body := &Body{MsgContent: wire.MustMarshal(schemas.MessageFileExtraSchema, wire.Message{
		"file": wire.Message{
			"fileUuid": "fid-sent-by-bot", "fileName": "doc.bin", "fileSize": uint64(6119608),
			"subcmd": uint32(1), "downloadFlag": uint32(2),
		},
	})}
	if got := ClassifyMessageSurvival(privateHead, 1, body); got != DropReceipt {
		t.Fatalf("survival = %q, want %q", got, DropReceipt)
	}
	if KeepDecodedMessage(privateHead, 1, body, "friend", 10001) {
		t.Fatal("a receipt with a decoded file must not reach file-event emission")
	}
}

func TestSubcommandReceiptsMatchAcrossBodySlots(t *testing.T) {
	file := wire.Message{
		"fileType": uint32(1), "subcmd": uint32(2), "fileUuid": "already-sent",
		"fileName": "test.json", "fileSize": uint64(42),
	}
	bodies := []*Body{
		{MsgContent: wire.MustMarshal(schemas.MessageFileExtraSchema, wire.Message{"file": file})},
		{RichText: &RichText{NotOnlineFile: &NotOnlineFile{
			FileType: 1, SubCmd: 2, FileUUID: "already-sent", FileName: "test.json", FileSize: 42,
		}}},
	}
	for i, body := range bodies {
		if !IsOfflineFileReceipt(body) {
			t.Errorf("body %d was not detected as a receipt", i)
		}
		if got := ClassifyMessageSurvival(privateHead, 1, body); got != DropReceipt {
			t.Errorf("body %d survival = %q, want %q", i, got, DropReceipt)
		}
	}

	nonReceipt := &Body{RichText: &RichText{NotOnlineFile: &NotOnlineFile{
		FileType: 3, SubCmd: 2, FileUUID: "new-file",
	}}}
	if got := ClassifyMessageSurvival(privateHead, 1, nonReceipt); got != Keep {
		t.Fatalf("fileType 3 survival = %q, want %q", got, Keep)
	}
}

func TestReceiptPrecedesUndecodedAndMalformedContentFailsOpen(t *testing.T) {
	receipt := &Body{
		RichText:   &RichText{NotOnlineFile: &NotOnlineFile{DownloadFlag: 2}},
		MsgContent: []byte{0x80},
	}
	if got := ClassifyMessageSurvival(privateHead, 0, receipt); got != DropReceipt {
		t.Fatalf("receipt survival = %q", got)
	}
	malformed := &Body{MsgContent: []byte{0x80}}
	if IsOfflineFileReceipt(malformed) || !HasDecodableContent(malformed) {
		t.Fatal("malformed non-empty content must fail open as undecoded")
	}
	if got := ClassifyMessageSurvival(privateHead, 0, malformed); got != KeepUndecoded {
		t.Fatalf("malformed survival = %q, want %q", got, KeepUndecoded)
	}
}

func TestPresentVoiceAndFileSlotsCountAsContent(t *testing.T) {
	for name, rt := range map[string]*RichText{
		"voice": {PTT: wire.Message{}},
		"file":  {NotOnlineFile: &NotOnlineFile{}},
	} {
		t.Run(name, func(t *testing.T) {
			if !HasDecodableContent(&Body{RichText: rt}) {
				t.Fatal("present empty metadata must count as content")
			}
		})
	}
}

func TestUndecodedDiagnosticsAndKeepHelper(t *testing.T) {
	body := &Body{
		RichText: &RichText{Elems: []wire.Message{{
			"commonElem": wire.Message{
				"serviceType": int32(999), "businessType": uint32(7), "pbElem": []byte{0x01, 0xab},
			},
		}}, PTT: wire.Message{}},
		MsgContent: []byte{0xff},
	}
	wantDescription := "elems=[commonElem(svc=999,biz=7) pbElem=01ab] ptt msgContent=ff"
	if got := DescribeUndecodedBody(body); got != wantDescription {
		t.Fatalf("description = %q, want %q", got, wantDescription)
	}
	var warning string
	if !KeepDecodedMessage(privateHead, 0, body, "friend", 10001, func(message string) {
		warning = message
	}) {
		t.Fatal("undecoded content must be kept")
	}
	wantWarning := "message had content but decoded to 0 elements — missing decoder? " +
		"(kind=friend seq=0 from=10001 msgType=166/0): " + wantDescription
	if warning != wantWarning {
		t.Fatalf("warning = %q, want %q", warning, wantWarning)
	}
}
