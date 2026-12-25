package dataline

import (
	"errors"
	"reflect"
	"testing"

	"github.com/wzaidev/gooq/protocol/msgpush"
	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const testSelfUIN uint32 = 2000000001

func datalineContext(body wire.Message) msgpush.Context {
	return msgpush.Context{
		Head: msgpush.Head{
			MsgType: 529, SubType: 7, Sequence: 11, NTMsgSeq: 22,
			Timestamp: 1710000000, MsgID: 33,
		},
		FromUIN: testSelfUIN,
		FromUID: "u_self",
		SelfUIN: testSelfUIN,
		Body: &msgpush.Body{MsgContent: wire.MustMarshal(
			schemas.DatalineDatalineMsgBodySchema, body,
		)},
	}
}

func textBuf(text string) []byte {
	return wire.MustMarshal(schemas.DatalineDatalineTextMsgSchema, wire.Message{
		"items": []wire.Message{{"type": uint32(1), "text": []byte(text)}},
	})
}

func TestIncomingPadTextUsesNamedDevicePeer(t *testing.T) {
	out, err := TryDecodeFriendMessage(datalineContext(wire.Message{
		"subCmd": uint32(4),
		"header": wire.Message{
			"srcAppId": uint32(1001), "srcInstId": uint32(1),
			"dstAppId": uint32(1), "dstInstId": uint32(1),
			"dstUin": uint64(testSelfUIN), "srcUin": uint64(testSelfUIN),
			"srcTerType": uint32(3), "dstTerType": uint32(1),
		},
		"generic": wire.Message{
			"sessionId": uint64(1), "size": uint32(1), "index": uint32(0),
			"type": uint32(1), "buf": textBuf("from pad"),
		},
	}))
	if err != nil {
		t.Fatalf("TryDecodeFriendMessage: %v", err)
	}
	if out == nil {
		t.Fatal("expected a dataline friend message")
	}
	if out.Kind != FriendMessageKind || out.SenderUIN != UINPad ||
		out.SenderUID != "u_l7jpPIZxQo0mzJwoEt-SKw" || out.SenderNick != "我的Pad" {
		t.Fatalf("device sender = %+v", out)
	}
	if out.PeerUIN == nil || *out.PeerUIN != UINPad {
		t.Fatalf("peer UIN = %v", out.PeerUIN)
	}
	wantElements := []Element{{Type: ElementText, Text: "from pad"}}
	if !reflect.DeepEqual(out.Elements, wantElements) {
		t.Fatalf("elements = %#v, want %#v", out.Elements, wantElements)
	}
	if out.Time != 1710000000 || out.MsgSeq != 11 || out.ClientSeq != 11 ||
		out.NTMsgSeq != 22 || !out.SequenceAuthoritative || out.MsgID != 33 {
		t.Fatalf("message metadata = %+v", out)
	}
}

func TestSelfOriginatedTextRewritesPeerButKeepsSelfSender(t *testing.T) {
	out, err := TryDecodeFriendMessage(datalineContext(wire.Message{
		"subCmd": uint32(4),
		"header": wire.Message{
			"srcAppId": uint32(1), "srcInstId": uint32(1),
			"dstAppId": uint32(1001), "dstInstId": uint32(1),
			"dstUin": uint64(testSelfUIN), "srcUin": uint64(testSelfUIN),
			"srcTerType": uint32(1), "dstTerType": uint32(2),
		},
		"generic": wire.Message{
			"sessionId": uint64(2), "size": uint32(1), "type": uint32(1),
			"buf": textBuf("to phone"),
		},
	}))
	if err != nil || out == nil {
		t.Fatalf("decode = %+v, %v", out, err)
	}
	if out.SenderUIN != testSelfUIN || out.SenderUID != "u_self" || out.SenderNick != "" {
		t.Fatalf("self sender = %+v", out)
	}
	if out.PeerUIN == nil || *out.PeerUIN != UINPhone {
		t.Fatalf("rewritten peer = %v", out.PeerUIN)
	}
	if !reflect.DeepEqual(out.Elements, []Element{{Type: ElementText, Text: "to phone"}}) {
		t.Fatalf("elements = %#v", out.Elements)
	}
}

func TestFTNNotificationPreservesFileMetadata(t *testing.T) {
	out, err := TryDecodeFriendMessage(datalineContext(wire.Message{
		"subCmd": uint32(1),
		"header": wire.Message{
			"srcTerType": uint32(2), "dstTerType": uint32(1),
			"srcUin": uint64(testSelfUIN), "dstUin": uint64(testSelfUIN),
		},
		"ftn": []wire.Message{{
			"sessionId": uint64(9), "fileName": "  shot.png  ", "fileIndex": "ftn-1",
			"fileLen": uint64(32), "fileMd5": []byte{0x00, 0xab, 0xff},
		}},
	}))
	if err != nil || out == nil {
		t.Fatalf("decode = %+v, %v", out, err)
	}
	if out.SenderUIN != UINPhone || out.SenderNick != "我的手机" {
		t.Fatalf("phone sender = %+v", out)
	}
	fileSize := uint64(32)
	want := []Element{{
		Type: ElementFile, FileID: "ftn-1", FileName: "shot.png",
		FileSize: &fileSize, MD5Hex: "00abff",
	}}
	if !reflect.DeepEqual(out.Elements, want) {
		t.Fatalf("file elements = %#v, want %#v", out.Elements, want)
	}
}

func TestFTNFallsBackToSessionIDAndSkipsEmptyNotify(t *testing.T) {
	body := &MsgBody{FTN: []FTNNotify{
		{},
		{SessionID: ptr(uint64(9))},
	}}
	elements, err := ElementsFromBody(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(elements) != 1 || elements[0].FileID != "9" || elements[0].Type != ElementFile {
		t.Fatalf("elements = %#v", elements)
	}
}

func TestOutboundTextEncodingAndRoundTrip(t *testing.T) {
	encoded, err := EncodeText(TextParams{
		SelfUIN: testSelfUIN, DstTerType: TerPhone, Text: "hello phone",
		SessionID: ptr(uint64(123456789)),
	})
	if err != nil {
		t.Fatalf("EncodeText: %v", err)
	}
	body, err := DecodeMsgBody(encoded)
	if err != nil {
		t.Fatalf("DecodeMsgBody: %v", err)
	}
	if body.SubCmd == nil || *body.SubCmd != SubCmdGeneric || body.Header == nil || body.Generic == nil {
		t.Fatalf("encoded body = %+v", body)
	}
	header := body.Header
	if header.SrcTerType != SelfTerType || header.DstTerType != TerPhone ||
		header.SrcAppID != 1 || header.DstAppID != 1001 ||
		header.SrcInstID != 1 || header.DstInstID != 1 ||
		header.SrcUIN != uint64(testSelfUIN) || header.DstUIN != uint64(testSelfUIN) {
		t.Fatalf("routing header = %+v", header)
	}
	if body.Generic.SessionID != 123456789 || body.Generic.Size != 1 ||
		body.Generic.Index != 0 || body.Generic.Type != GenericText {
		t.Fatalf("generic metadata = %+v", body.Generic)
	}

	ctx := msgpush.Context{
		Head:    msgpush.Head{MsgType: 529, SubType: 7, Sequence: 1, Timestamp: 1, MsgID: 1},
		FromUIN: testSelfUIN, FromUID: "u_self", SelfUIN: testSelfUIN,
		Body: &msgpush.Body{MsgContent: encoded},
	}
	out, err := TryDecodeFriendMessage(ctx)
	if err != nil || out == nil {
		t.Fatalf("round trip = %+v, %v", out, err)
	}
	if out.SenderUIN != testSelfUIN || out.PeerUIN == nil || *out.PeerUIN != UINPhone ||
		out.SequenceAuthoritative {
		t.Fatalf("round-trip metadata = %+v", out)
	}
	if !reflect.DeepEqual(out.Elements, []Element{{Type: ElementText, Text: "hello phone"}}) {
		t.Fatalf("round-trip elements = %#v", out.Elements)
	}
}

func TestOutboundDefaultSessionIDIsUnixMilliseconds(t *testing.T) {
	encoded, err := EncodeText(TextParams{SelfUIN: testSelfUIN, DstTerType: TerPC, Text: "time"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := DecodeMsgBody(encoded)
	if err != nil {
		t.Fatal(err)
	}
	// The exact clock value is intentionally not mocked in production code.
	// A session after 2020 distinguishes Unix milliseconds from Unix seconds.
	if body.Generic == nil || body.Generic.SessionID < 1577836800000 {
		t.Fatalf("session ID = %+v", body.Generic)
	}
}

func TestTextOnlyValidation(t *testing.T) {
	text, err := TextFromElements([]Element{
		{Type: ElementText, Text: "hello "}, {Type: ElementText, Text: "phone"},
	})
	if err != nil || text != "hello phone" {
		t.Fatalf("joined text = %q, %v", text, err)
	}
	for _, elements := range [][]Element{
		nil,
		{{Type: ElementText, Text: ""}, {Type: ElementText, Text: ""}},
	} {
		if _, err := TextFromElements(elements); !errors.Is(err, ErrEmptyMessage) {
			t.Fatalf("empty error = %v", err)
		}
	}
	_, err = TextFromElements([]Element{{Type: ElementFile, FileName: "x"}})
	var unsupported *UnsupportedElementError
	if !errors.As(err, &unsupported) || unsupported.Type != ElementFile ||
		err.Error() != "this contact only accepts text messages, got file" {
		t.Fatalf("unsupported error = %v", err)
	}
}

func TestStableDeviceContacts(t *testing.T) {
	devices := Devices()
	if len(devices) != 3 || devices[0].UIN != UINPC || devices[1].UIN != UINPhone || devices[2].UIN != UINPad {
		t.Fatalf("devices = %+v", devices)
	}
	if AppIDForTerType(TerPC) != 1 || AppIDForTerType(TerPhone) != 1001 || AppIDForTerType(TerPad) != 1001 {
		t.Fatal("terminal app IDs do not match SnowLuma")
	}
	device, ok := FindDeviceByUIN(UINPad)
	if !ok || device.TerType != TerPad || device.Name != "我的Pad" {
		t.Fatalf("UIN lookup = %+v, %v", device, ok)
	}
	device, ok = FindDeviceByTerType(TerPhone)
	if !ok || device.UIN != UINPhone || device.UID != "u_Wcc5rknRRqRO8y5gxMD6sA" {
		t.Fatalf("terminal lookup = %+v, %v", device, ok)
	}
	entries := FriendListEntries()
	if len(entries) != 3 || entries[0].Nickname != entries[0].Remark || entries[2].UserID != UINPad {
		t.Fatalf("friend entries = %+v", entries)
	}
	devices[0].Name = "changed"
	fresh, _ := FindDeviceByTerType(TerPC)
	if fresh.Name != "我的电脑" {
		t.Fatal("Devices exposed mutable registry storage")
	}
}

func TestTryDecodeFriendMessageFailsOpenOutsideDataline(t *testing.T) {
	ctx := datalineContext(wire.Message{})
	ctx.Head.MsgType = 166
	out, err := TryDecodeFriendMessage(ctx)
	if err != nil || out != nil {
		t.Fatalf("ordinary route = %+v, %v", out, err)
	}
	ctx = datalineContext(wire.Message{})
	out, err = TryDecodeFriendMessage(ctx)
	if err != nil || out != nil {
		t.Fatalf("empty dataline body = %+v, %v", out, err)
	}
}

func ptr[T any](value T) *T { return &value }
