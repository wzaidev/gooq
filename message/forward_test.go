package message

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestDecompressLightAppRejectsOversizedPayload(t *testing.T) {
	var encoded bytes.Buffer
	encoded.WriteByte(1)
	writer := zlib.NewWriter(&encoded)
	chunk := make([]byte, 1<<20)
	for written := 0; written < maxLightAppPayloadBytes+1; {
		n := min(len(chunk), maxLightAppPayloadBytes+1-written)
		if _, err := writer.Write(chunk[:n]); err != nil {
			t.Fatal(err)
		}
		written += n
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := decompressLightApp(encoded.Bytes()); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("error = %v, want payload size rejection", err)
	}
}

func TestIncomingForwardJSONAndNestedResID(t *testing.T) {
	payload := forwardJSON("", "inner-file", "inner-uniseq")
	elem := roundTripElement(t, wire.Message{"lightAppElem": wire.Message{"bytesData": mustCompressed(t, payload)}})
	forward := parseOne[*IncomingForward](t, []wire.Message{elem}, MessageSceneFriend, ParseOptions{
		ForwardOuterResID: "outer-res", ForwardAvailableFileNames: []string{"inner-file", "inner-uniseq"},
	})
	if forward.ResID != "outer-res:inner-file" || forward.Title != "Chat title" ||
		!reflect.DeepEqual(forward.Preview, []string{"A: one", "B: two"}) || forward.Summary != "查看2条转发消息" {
		t.Fatalf("JSON forward = %+v", forward)
	}
	// extra.filename has priority; uniseq is the fallback when it is absent
	// from the containing package's item names.
	fallback := parseOne[*IncomingForward](t, []wire.Message{elem}, MessageSceneFriend, ParseOptions{
		ForwardOuterResID: "outer-res", ForwardAvailableFileNames: []string{"inner-uniseq"},
	})
	if fallback.ResID != "outer-res:inner-uniseq" {
		t.Fatalf("uniseq fallback = %+v", fallback)
	}
	unmatched := parseOne[*IncomingForward](t, []wire.Message{elem}, MessageSceneFriend, ParseOptions{
		ForwardOuterResID: "outer-res", ForwardAvailableFileNames: []string{"other"},
	})
	if unmatched.ResID != "" {
		t.Fatalf("unmatched nested resID was fabricated: %q", unmatched.ResID)
	}
	direct := parseOne[*IncomingForward](t, []wire.Message{
		{"lightAppElem": wire.Message{"bytesData": mustCompressed(t, forwardJSON("remote-res", "inner-file", "inner-uniseq"))}},
	}, MessageSceneFriend, ParseOptions{ForwardOuterResID: "outer-res", ForwardAvailableFileNames: []string{"inner-file"}})
	if direct.ResID != "remote-res" {
		t.Fatalf("remote resID did not win: %+v", direct)
	}

	objectExtra := `{"app":"com.tencent.multimsg","meta":{"detail":{"resid":"","source":"t","news":[],"summary":"s","uniseq":"u"}},"extra":{"filename":"object-file"}}`
	objectForward := parseOne[*IncomingForward](t, []wire.Message{
		{"lightAppElem": wire.Message{"bytesData": mustCompressed(t, objectExtra)}},
	}, MessageSceneFriend, ParseOptions{ForwardOuterResID: "outer", ForwardAvailableFileNames: []string{"object-file"}})
	if objectForward.ResID != "outer:object-file" {
		t.Fatalf("object extra = %+v", objectForward)
	}
}

func TestIncomingForwardXMLAndNestedResID(t *testing.T) {
	elem := roundTripElement(t, wire.Message{"richMsg": wire.Message{
		"bytesTemplate1": mustCompressed(t, validForwardXML("", "xml-inner")),
	}})
	forward := parseOne[*IncomingForward](t, []wire.Message{elem}, MessageSceneFriend, ParseOptions{
		ForwardOuterResID: "outer", ForwardAvailableFileNames: []string{"xml-inner"},
	})
	if forward.ResID != "outer:xml-inner" || forward.Title != "XML title" ||
		!reflect.DeepEqual(forward.Preview, []string{"A: one", "B: two"}) || forward.Summary != "查看2条转发消息" {
		t.Fatalf("XML forward = %+v", forward)
	}
	direct := parseOne[*IncomingForward](t, []wire.Message{{"richMsg": wire.Message{
		"bytesTemplate1": mustCompressed(t, validForwardXML("xml-remote", "xml-inner")),
	}}}, MessageSceneFriend, ParseOptions{})
	if direct.ResID != "xml-remote" {
		t.Fatalf("direct XML resID = %+v", direct)
	}
}

func TestForwardResIDCompositionAndSplitting(t *testing.T) {
	if got := EncodeNestedResID("outer", "deep:file"); got != "outer:deep:file" {
		t.Fatalf("EncodeNestedResID = %q", got)
	}
	for _, test := range []struct {
		input, outer, file string
	}{
		{"plain", "plain", "MultiMsg"},
		{"outer:file", "outer", "file"},
		{"outer:deep:file", "outer", "deep:file"},
		{":file", ":file", "MultiMsg"},
		{"outer:", "outer:", "MultiMsg"},
		{"", "", "MultiMsg"},
	} {
		outer, file := DecodeForwardResID(test.input)
		if outer != test.outer || file != test.file {
			t.Errorf("DecodeForwardResID(%q) = %q, %q; want %q, %q", test.input, outer, file, test.outer, test.file)
		}
	}
}

type fakeForwardUploader struct {
	requests []ForwardUploadRequest
	results  []string
	err      error
}

func (f *fakeForwardUploader) UploadForward(_ context.Context, request ForwardUploadRequest) (string, error) {
	f.requests = append(f.requests, request)
	if f.err != nil {
		return "", f.err
	}
	if len(f.results) == 0 {
		return "", nil
	}
	result := f.results[0]
	f.results = f.results[1:]
	return result, nil
}

func TestBuildForwardJSONAndCommonMessages(t *testing.T) {
	forward := NewOutgoingForward([]OutgoingForwardNode{{
		SenderUIN: 10086, SenderName: "Alice", Timestamp: 1234,
		Segments: []OutgoingSegment{OutgoingText{Text: "forwarded"}},
	}})
	uploader := &fakeForwardUploader{results: []string{"remote-res"}}
	elems, err := BuildElements(context.Background(), []OutgoingSegment{forward}, BuildOptions{
		Scene: MessageSceneGroup, PeerUIN: 30003, PeerUID: "30003", BotUID: "bot-uid",
		Rand: rand.New(rand.NewSource(7)), ForwardUploader: uploader,
	})
	if err != nil || len(elems) != 1 || len(uploader.requests) != 1 {
		t.Fatalf("forward build = %#v, requests=%d, err=%v", elems, len(uploader.requests), err)
	}
	request := uploader.requests[0]
	if request.Scene != MessageSceneGroup || request.PeerUIN != 30003 || len(request.Messages) != 1 || len(request.NestedForwardTrace) != 0 {
		t.Fatalf("forward upload request = %+v", request)
	}
	message := request.Messages[0]
	routing := childMessage(message, "routingHead")
	content := childMessage(message, "contentHead")
	if int64Field(routing, "fromUin") != 10086 || stringField(routing, "toUid") != "bot-uid" ||
		stringField(childMessage(routing, "group"), "groupCard") != "Alice" || int32Field(content, "type") != 82 ||
		int64Field(content, "time") != 1234 || int64Field(content, "sequence") < 1000000 || int64Field(content, "sequence") >= 9999999 ||
		stringField(childMessage(content, "forwardExt"), "avatar") != "https://q.qlogo.cn/headimg_dl?dst_uin=10086&spec=640&img_type=jpg" {
		t.Fatalf("forward CommonMessage = %+v", message)
	}
	encoded, err := MarshalCommonMessage(message)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UnmarshalCommonMessage(encoded); err != nil {
		t.Fatal(err)
	}

	cardJSON, err := decompressLightApp(bytesField(childMessage(elems[0], "lightAppElem"), "bytesData"))
	if err != nil {
		t.Fatal(err)
	}
	card, err := parseForwardJSON(cardJSON)
	if err != nil {
		t.Fatal(err)
	}
	if card.Meta.Detail.ResID != "remote-res" || card.Meta.Detail.Source != "群聊的聊天记录" ||
		card.Meta.Detail.Summary != "查看1条转发消息" || len(card.Meta.Detail.News) != 1 ||
		card.Meta.Detail.News[0].Text != "Alice: forwarded" || extractExtraFileName(card.Extra) != card.Meta.Detail.Uniseq {
		t.Fatalf("forward card = %+v, json=%s", card, cardJSON)
	}
	parsed := parseOne[*IncomingForward](t, []wire.Message{roundTripElement(t, elems[0])}, MessageSceneGroup, ParseOptions{})
	if parsed.ResID != "remote-res" || parsed.Title != "群聊的聊天记录" {
		t.Fatalf("forward wire roundtrip = %+v", parsed)
	}
}

func TestForwardEmptyByteDefaultsGoldenWire(t *testing.T) {
	elems, err := BuildElements(context.Background(), []OutgoingSegment{NewOutgoingForward(nil)}, BuildOptions{
		Rand: rand.New(rand.NewSource(1)), ForwardUploader: &fakeForwardUploader{results: []string{"remote-res"}},
	})
	if err != nil || len(elems) != 1 {
		t.Fatalf("forward = %#v, %v", elems, err)
	}
	lightApp := childMessage(elems[0], "lightAppElem")
	compressed := bytesField(lightApp, "bytesData")
	encodedLightApp := []byte{0x0a}
	encodedLightApp = binary.AppendUvarint(encodedLightApp, uint64(len(compressed)))
	encodedLightApp = append(encodedLightApp, compressed...)
	encodedLightApp = append(encodedLightApp, 0x12, 0x00)
	want := []byte{0x9a, 0x03}
	want = binary.AppendUvarint(want, uint64(len(encodedLightApp)))
	want = append(want, encodedLightApp...)
	got, err := MarshalElement(elems[0])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("forward light app wire = %x, want %x", got, want)
	}

	builder := messageBuildContext{options: BuildOptions{
		Scene: MessageSceneFriend, BotUID: "bot", Rand: rand.New(rand.NewSource(1)),
	}}
	forged := builder.buildForwardNode(OutgoingForwardNode{}, nil)
	body := mustWire(t, schemas.MessageMessageBodySchema, childMessage(forged, "messageBody"))
	if wantBody := []byte{0x0a, 0x00, 0x12, 0x00, 0x1a, 0x00}; !bytes.Equal(body, wantBody) {
		t.Fatalf("forged message body wire = %x, want %x", body, wantBody)
	}
}

func TestBuildNestedForwardTraceAndEmptyRemoteResID(t *testing.T) {
	inner := NewOutgoingForward([]OutgoingForwardNode{{
		SenderUIN: 2, SenderName: "Inner", Timestamp: 20, Segments: []OutgoingSegment{OutgoingText{Text: "inner text"}},
	}})
	outer := NewOutgoingForward([]OutgoingForwardNode{{
		SenderUIN: 1, SenderName: "Outer", Timestamp: 10, Segments: []OutgoingSegment{inner},
	}})
	// An empty nested upload result must remain empty in the card. It must not
	// be replaced by a UUID or a fabricated remote resource ID.
	uploader := &fakeForwardUploader{results: []string{"", "outer-res"}}
	elems, err := BuildElements(context.Background(), []OutgoingSegment{outer}, BuildOptions{
		Scene: MessageSceneFriend, BotUID: "bot", Rand: rand.New(rand.NewSource(11)), ForwardUploader: uploader,
	})
	if err != nil || len(uploader.requests) != 2 {
		t.Fatalf("nested forward = %#v, %d requests, %v", elems, len(uploader.requests), err)
	}
	nestedRequest, outerRequest := uploader.requests[0], uploader.requests[1]
	if len(nestedRequest.NestedForwardTrace) != 0 || len(outerRequest.NestedForwardTrace) != 1 {
		t.Fatalf("nested traces = %#v / %#v", nestedRequest.NestedForwardTrace, outerRequest.NestedForwardTrace)
	}
	nestedElems := childMessages(childMessage(childMessage(outerRequest.Messages[0], "messageBody"), "richText"), "elems")
	if len(nestedElems) != 1 {
		t.Fatalf("nested CommonMessage elems = %#v", nestedElems)
	}
	nestedJSON, err := decompressLightApp(bytesField(childMessage(nestedElems[0], "lightAppElem"), "bytesData"))
	if err != nil {
		t.Fatal(err)
	}
	nestedCard, err := parseForwardJSON(nestedJSON)
	if err != nil {
		t.Fatal(err)
	}
	uuid := nestedCard.Meta.Detail.Uniseq
	if nestedCard.Meta.Detail.ResID != "" || uuid == "" {
		t.Fatalf("nested card = %+v", nestedCard.Meta.Detail)
	}
	traced, ok := outerRequest.NestedForwardTrace[uuid]
	if !ok || len(traced) != 1 {
		t.Fatalf("outer trace does not contain nested UUID %q: %#v", uuid, outerRequest.NestedForwardTrace)
	}
	composed := parseOne[*IncomingForward](t, nestedElems, MessageSceneFriend, ParseOptions{
		ForwardOuterResID: "outer-res", ForwardAvailableFileNames: []string{uuid},
	})
	if composed.ResID != "outer-res:"+uuid {
		t.Fatalf("nested composed resID = %q, want outer-res:%s", composed.ResID, uuid)
	}
}

func TestForwardedMessageUsesContainingPackageContext(t *testing.T) {
	nestedCard := forwardJSON("", "inner-key", "other-key")
	raw := commonMessageWithElements(pushMsgFriendMessage,
		wire.Message{"lightAppElem": wire.Message{"bytesData": mustCompressed(t, nestedCard)}},
	)
	message, err := ParseForwardedMessage(raw, ParseOptions{
		ForwardOuterResID: "real-outer", ForwardAvailableFileNames: []string{"inner-key"},
	})
	if err != nil || message == nil {
		t.Fatalf("ParseForwardedMessage = %+v, %v", message, err)
	}
	forward := message.Segments[0].(*IncomingForward)
	if forward.ResID != "real-outer:inner-key" || message.SenderName != "Sender name" ||
		message.AvatarURL != "https://avatar.test/x" || message.Sequence != 101 || message.Timestamp != 1700000000 {
		t.Fatalf("forwarded message = %+v, card=%+v", message, forward)
	}
}

func TestForwardUploaderRequiredAndErrorsPreserved(t *testing.T) {
	forward := NewOutgoingForward(nil)
	_, err := BuildElements(context.Background(), []OutgoingSegment{forward}, BuildOptions{})
	if !errors.Is(err, ErrForwardUploaderRequired) {
		t.Fatalf("missing forward uploader = %v", err)
	}
	failure := errors.New("SendLongMsg failed")
	_, err = BuildElements(context.Background(), []OutgoingSegment{forward}, BuildOptions{
		ForwardUploader: &fakeForwardUploader{err: failure}, Rand: rand.New(rand.NewSource(1)),
	})
	if !errors.Is(err, failure) {
		t.Fatalf("forward upload failure = %v", err)
	}
}
