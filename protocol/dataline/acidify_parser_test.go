package dataline

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/wzaidev/gooq/message"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func datalineTestHeader(srcTer, dstTer int32, srcApp, dstApp, srcInst, dstInst int32) wire.Message {
	return wire.Message{
		"srcAppId": srcApp, "srcInstId": srcInst, "dstAppId": dstApp, "dstInstId": dstInst,
		"srcTerType": srcTer, "dstTerType": dstTer,
	}
}

func datalineTestCommon(t *testing.T, body wire.Message) wire.Message {
	t.Helper()
	bodyBytes, err := wire.Marshal(schemas.MessageExtraDatalineMsgBodySchema, body)
	if err != nil {
		t.Fatal(err)
	}
	return wire.Message{
		"contentHead": wire.Message{
			"type": int32(529), "c2CCommand": int32(7),
			"clientSequence": int64(11), "sequence": int64(22), "time": int64(1710000000),
			"random": int32(-55), "msgUid": int64(33),
		},
		"messageBody": wire.Message{"msgContent": bodyBytes},
	}
}

func datalineTestTextMsg(t *testing.T, chunks ...string) wire.Message {
	t.Helper()
	items := make([]wire.Message, 0, len(chunks))
	for _, chunk := range chunks {
		items = append(items, wire.Message{"text": []byte(chunk)})
	}
	return wire.Message{"items": items}
}

func TestDatalineDeviceTypes(t *testing.T) {
	for _, test := range []struct {
		device     DatalineDeviceType
		terminal   int32
		virtualUID string
	}{
		{DatalineDeviceTypePC, 1, "u_rK7NMsbv2ZjEGPdCuOiCfw"},
		{DatalineDeviceTypePhone, 2, "u_Wcc5rknRRqRO8y5gxMD6sA"},
		{DatalineDeviceTypePad, 3, "u_l7jpPIZxQo0mzJwoEt-SKw"},
		{DatalineDeviceTypeUnknown, 0, ""},
	} {
		if test.device.TerminalType() != test.terminal || test.device.VirtualUID() != test.virtualUID {
			t.Errorf("device %d terminal=%d uid=%q", test.device, test.device.TerminalType(), test.device.VirtualUID())
		}
		if got := DatalineDeviceTypeFromTerminalType(test.terminal); got != test.device {
			t.Errorf("from terminal %d = %d", test.terminal, got)
		}
		if got := DatalineDeviceTypeFromVirtualUID(test.virtualUID); got != test.device {
			t.Errorf("from virtual uid %q = %d", test.virtualUID, got)
		}
	}
	for clientType, want := range map[int32]DatalineDeviceType{
		1: DatalineDeviceTypePC, 5: DatalineDeviceTypePC, 15: DatalineDeviceTypePC,
		2: DatalineDeviceTypePhone, 3: DatalineDeviceTypePhone, 4: DatalineDeviceTypePhone,
		6: DatalineDeviceTypePhone, 7: DatalineDeviceTypePhone, 12: DatalineDeviceTypePhone,
		8: DatalineDeviceTypePad, 9: DatalineDeviceTypePad, 10: DatalineDeviceTypePad,
		11: DatalineDeviceTypePad, 13: DatalineDeviceTypePad, 0: DatalineDeviceTypeUnknown,
		14: DatalineDeviceTypeUnknown, -1: DatalineDeviceTypeUnknown,
	} {
		if got := DatalineDeviceTypeFromClientType(clientType); got != want {
			t.Errorf("from client type %d = %d, want %d", clientType, got, want)
		}
	}
	if DatalineDeviceTypeFromAppID(1) != DatalineDeviceTypePC || DatalineDeviceTypeFromAppID(1001) != DatalineDeviceTypePhone ||
		DatalineDeviceTypeFromAppID(2) != DatalineDeviceTypeUnknown {
		t.Fatal("from app id mismatch")
	}
}

func TestParseDatalineGenericTextAndFaces(t *testing.T) {
	common := datalineTestCommon(t, wire.Message{
		"subCmd":    int32(4),
		"msgHeader": datalineTestHeader(3, 1, 1001, 1, 1, 1),
		"genericSubCmd": wire.Message{
			"sessionId": int64(42), "size": int32(1), "index": int32(0), "type": int32(1),
			"textMsg": datalineTestTextMsg(t, "hello ", "\x14", "\x0a", "world"),
		},
	})
	if !IsDatalineMessage(common) {
		t.Fatal("IsDatalineMessage = false")
	}
	if IsDatalineMessage(wire.Message{"contentHead": wire.Message{"type": int32(529), "c2CCommand": int32(8)}}) {
		t.Fatal("IsDatalineMessage accepted wrong c2c command")
	}
	parsed, err := ParseDatalineMessage(common, ParseOptions{
		SelfDevice: DatalineDeviceTypePC,
		FaceDetails: map[string]message.BotFaceDetail{
			"10": {QDes: "/smile", EmCode: "/1"},
		},
	})
	if err != nil || parsed == nil {
		t.Fatalf("parsed=%+v err=%v", parsed, err)
	}
	if parsed.PeerDevice != DatalineDeviceTypePad || parsed.PeerUID != "u_l7jpPIZxQo0mzJwoEt-SKw" || parsed.IsSelfSend ||
		parsed.SubCmd != 4 || parsed.SessionID != 42 || parsed.Sequence != 11 || parsed.ClientSequence != 22 ||
		parsed.Timestamp != 1710000000 || parsed.Random != -55 || parsed.MessageUID != 33 {
		t.Fatalf("parsed metadata = %+v", parsed)
	}
	wantHeader := DatalineHeader{
		SrcAppID: 1001, SrcInstID: 1, DstAppID: 1, DstInstID: 1,
		SrcTerminalType: 3, DstTerminalType: 1,
		SrcDevice: DatalineDeviceTypePad, DstDevice: DatalineDeviceTypePC,
	}
	if parsed.Header != wantHeader {
		t.Fatalf("header = %+v, want %+v", parsed.Header, wantHeader)
	}
	wantSegments := []message.IncomingSegment{
		&message.IncomingText{Text: "hello "},
		&message.IncomingFace{FaceID: 10, Summary: "/smile", IsLarge: false},
		&message.IncomingText{Text: "world"},
	}
	if !reflect.DeepEqual(parsed.Segments, wantSegments) {
		t.Fatalf("segments = %#v, want %#v", parsed.Segments, wantSegments)
	}

	selfCommon := datalineTestCommon(t, wire.Message{
		"subCmd": int32(4), "msgHeader": datalineTestHeader(1, 2, 1, 1001, 1, 1),
		"genericSubCmd": wire.Message{
			"sessionId": int64(1), "size": int32(1), "type": int32(1),
			"textMsg": datalineTestTextMsg(t, "self text"),
		},
	})
	selfParsed, err := ParseDatalineMessage(selfCommon, ParseOptions{SelfDevice: DatalineDeviceTypePC})
	if err != nil || selfParsed == nil || !selfParsed.IsSelfSend ||
		selfParsed.PeerDevice != DatalineDeviceTypePhone || selfParsed.PeerUID != "u_Wcc5rknRRqRO8y5gxMD6sA" ||
		selfParsed.Header.SrcDevice != DatalineDeviceTypePC || selfParsed.Header.DstDevice != DatalineDeviceTypePhone {
		t.Fatalf("self parsed = %+v, err = %v", selfParsed, err)
	}
	if len(selfParsed.Segments) != 1 || selfParsed.Segments[0].(*message.IncomingText).Text != "self text" {
		t.Fatalf("self segments = %#v", selfParsed.Segments)
	}
}

func TestParseDatalineDeviceResolutionFallbacks(t *testing.T) {
	context := NewDatalineContext()
	context.UpdateOnlineDevices([]OnlineDevice{
		{InstanceID: 0, ClientType: 1},
		{InstanceID: 5, ClientType: 1, NewClientType: 8},
		{InstanceID: 6, ClientType: 0, NewClientType: 0},
		{InstanceID: 7, ClientType: 3},
	})
	if clientType, ok := context.GetClientTypeByInstID(5); !ok || clientType != 8 {
		t.Fatalf("client type = %d, %v", clientType, ok)
	}
	if _, ok := context.GetClientTypeByInstID(0); ok {
		t.Fatal("instance 0 resolved")
	}
	common := datalineTestCommon(t, wire.Message{
		"subCmd": int32(4), "msgHeader": datalineTestHeader(0, 1, 1, 1, 5, 1),
		"genericSubCmd": wire.Message{
			"sessionId": int64(1), "size": int32(1), "type": int32(1), "textMsg": datalineTestTextMsg(t, "x"),
		},
	})
	parsed, err := ParseDatalineMessage(common, ParseOptions{SelfDevice: DatalineDeviceTypePC, Context: context})
	if err != nil || parsed == nil || parsed.Header.SrcDevice != DatalineDeviceTypePad {
		t.Fatalf("context fallback parsed = %+v, err = %v", parsed, err)
	}
	appFallback := datalineTestCommon(t, wire.Message{
		"subCmd": int32(4), "msgHeader": datalineTestHeader(0, 0, 1001, 2, 6, 6),
		"genericSubCmd": wire.Message{
			"sessionId": int64(1), "size": int32(1), "type": int32(1), "textMsg": datalineTestTextMsg(t, "x"),
		},
	})
	parsed, err = ParseDatalineMessage(appFallback, ParseOptions{Context: context})
	if err != nil || parsed == nil || parsed.Header.SrcDevice != DatalineDeviceTypePhone ||
		parsed.Header.DstDevice != DatalineDeviceTypeUnknown {
		t.Fatalf("app fallback parsed = %+v, err = %v", parsed, err)
	}
}

func TestParseDatalineMultiPacketTextAndWifiPhotos(t *testing.T) {
	context := NewDatalineContext()
	first := datalineTestCommon(t, wire.Message{
		"subCmd": int32(4), "msgHeader": datalineTestHeader(3, 1, 1001, 1, 1, 1),
		"genericSubCmd": wire.Message{
			"sessionId": int64(77), "size": int32(2), "index": int32(1), "type": int32(1),
			"textMsg": datalineTestTextMsg(t, "world"),
		},
	})
	if parsed, err := ParseDatalineMessage(first, ParseOptions{Context: context}); err != nil || parsed != nil {
		t.Fatalf("first fragment parsed=%+v err=%v", parsed, err)
	}
	second := datalineTestCommon(t, wire.Message{
		"subCmd": int32(4), "msgHeader": datalineTestHeader(3, 1, 1001, 1, 1, 1),
		"genericSubCmd": wire.Message{
			"sessionId": int64(77), "size": int32(2), "index": int32(0), "type": int32(1),
			"textMsg": datalineTestTextMsg(t, "hello "),
		},
	})
	parsed, err := ParseDatalineMessage(second, ParseOptions{Context: context})
	if err != nil || parsed == nil || parsed.SessionID != 77 || len(parsed.Segments) != 1 ||
		parsed.Segments[0].(*message.IncomingText).Text != "hello world" {
		t.Fatalf("assembled parsed=%+v err=%v", parsed, err)
	}
	if parsed, err := ParseDatalineMessage(first, ParseOptions{}); err != nil || parsed != nil {
		t.Fatalf("missing context multi fragment parsed=%+v err=%v", parsed, err)
	}
	// sessionId 0 bypasses reassembly and returns the chunk immediately.
	zeroSession := datalineTestCommon(t, wire.Message{
		"subCmd": int32(4), "msgHeader": datalineTestHeader(3, 1, 1001, 1, 1, 1),
		"genericSubCmd": wire.Message{
			"sessionId": int64(0), "size": int32(2), "index": int32(0), "type": int32(1),
			"textMsg": datalineTestTextMsg(t, "direct"),
		},
	})
	parsed, err = ParseDatalineMessage(zeroSession, ParseOptions{})
	if err != nil || parsed == nil || len(parsed.Segments) != 1 || parsed.Segments[0].(*message.IncomingText).Text != "direct" {
		t.Fatalf("zero session parsed=%+v err=%v", parsed, err)
	}
	for _, genericType := range []int32{3, 5} {
		wifiCommon := datalineTestCommon(t, wire.Message{
			"subCmd": int32(4), "msgHeader": datalineTestHeader(3, 1, 1001, 1, 1, 1),
			"genericSubCmd": wire.Message{
				"sessionId": int64(9), "size": int32(1), "type": genericType,
				"textMsg": datalineTestTextMsg(t, "wifi photo"),
			},
		})
		parsed, err := ParseDatalineMessage(wifiCommon, ParseOptions{})
		if err != nil || parsed == nil || parsed.SessionID != 9 || len(parsed.Segments) != 1 ||
			parsed.Segments[0].(*message.IncomingText).Text != "wifi photo" {
			t.Fatalf("wifi %d parsed=%+v err=%v", genericType, parsed, err)
		}
		emptyWifi := datalineTestCommon(t, wire.Message{
			"subCmd": int32(4), "msgHeader": datalineTestHeader(3, 1, 1001, 1, 1, 1),
			"genericSubCmd": wire.Message{
				"sessionId": int64(9), "size": int32(1), "type": genericType, "textMsg": datalineTestTextMsg(t),
			},
		})
		if parsed, err := ParseDatalineMessage(emptyWifi, ParseOptions{}); err != nil || parsed != nil {
			t.Fatalf("empty wifi %d parsed=%+v err=%v", genericType, parsed, err)
		}
	}
	unsupported := datalineTestCommon(t, wire.Message{
		"subCmd": int32(4), "msgHeader": datalineTestHeader(3, 1, 1001, 1, 1, 1),
		"genericSubCmd": wire.Message{
			"sessionId": int64(9), "size": int32(1), "type": int32(7), "textMsg": datalineTestTextMsg(t, "x"),
		},
	})
	if parsed, err := ParseDatalineMessage(unsupported, ParseOptions{}); err != nil || parsed != nil {
		t.Fatalf("unsupported generic parsed=%+v err=%v", parsed, err)
	}
	if parsed, err := ParseDatalineMessage(datalineTestCommon(t, wire.Message{
		"subCmd": int32(4), "msgHeader": datalineTestHeader(3, 1, 1001, 1, 1, 1),
		"genericSubCmd": wire.Message{"sessionId": int64(9), "size": int32(1), "type": int32(1)},
	}), ParseOptions{}); err != nil || parsed != nil {
		t.Fatalf("missing textMsg parsed=%+v err=%v", parsed, err)
	}
	if parsed, err := ParseDatalineMessage(datalineTestCommon(t, wire.Message{
		"subCmd": int32(4), "msgHeader": datalineTestHeader(3, 1, 1001, 1, 1, 1),
		"genericSubCmd": wire.Message{
			"sessionId": int64(9), "size": int32(1), "type": int32(1), "textMsg": datalineTestTextMsg(t, ""),
		},
	}), ParseOptions{}); err != nil || parsed != nil {
		t.Fatalf("empty text parsed=%+v err=%v", parsed, err)
	}
}

func TestParseDatalineFtnAndNfcNotifications(t *testing.T) {
	ftnCommon := datalineTestCommon(t, wire.Message{
		"subCmd": int32(1), "msgHeader": datalineTestHeader(2, 1, 1001, 1, 1, 1),
		"ftnNotifies": []wire.Message{{
			"sessionId": int64(100), "fileName": "a.txt", "fileIndex": "file-uuid",
			"fileMd5": []byte{0xab, 0xcd}, "fileKey": []byte{0x01, 0x02}, "fileLen": int64(123),
			"groupId": int32(1), "groupSize": int32(3), "groupCurIndex": int32(2), "batchId": int32(4),
			"groupFlag":  int32(5),
			"actionInfo": wire.Message{"serviceName": "svc", "buf": []byte{0xde, 0xad}},
		}},
	})
	parsed, err := ParseDatalineMessage(ftnCommon, ParseOptions{SelfDevice: DatalineDeviceTypePC})
	if err != nil || parsed == nil || parsed.SubCmd != 1 || parsed.SessionID != 100 || parsed.IsThumb ||
		len(parsed.FtnFiles) != 1 || len(parsed.Segments) != 1 || len(parsed.NfcFiles) != 0 {
		t.Fatalf("ftn parsed = %+v, err = %v", parsed, err)
	}
	file := parsed.FtnFiles[0]
	if file.FileID != "file-uuid" || file.FileName != "a.txt" || file.FileSize != 123 || file.FileMD5 != "abcd" ||
		file.FileKey != "0102" || file.IsThumb || file.GroupID != 1 || file.GroupSize != 3 || file.GroupIndex != 2 ||
		file.BatchID != 4 || file.GroupFlag != 5 || file.ActionInfo == nil ||
		file.ActionInfo.ServiceName != "svc" || file.ActionInfo.PayloadHex != "dead" {
		t.Fatalf("ftn file = %+v", file)
	}
	segment := parsed.Segments[0].(*message.IncomingFile)
	if segment.FileID != "file-uuid" || segment.FileName != "a.txt" || segment.FileSize != 123 ||
		segment.FileHash == nil || *segment.FileHash != "abcd" {
		t.Fatalf("ftn segment = %+v", segment)
	}

	ftnThumb := datalineTestCommon(t, wire.Message{
		"subCmd": int32(9), "msgHeader": datalineTestHeader(2, 1, 1001, 1, 1, 1),
		"ftnNotifies": []wire.Message{{
			"sessionId": int64(101), "fileName": "thumb.jpg", "fileIndex": "thumb-uuid",
			"fileMd5": []byte{0x00}, "fileLen": int64(1),
		}},
	})
	parsed, err = ParseDatalineMessage(ftnThumb, ParseOptions{})
	if err != nil || parsed == nil || !parsed.IsThumb || len(parsed.FtnFiles) != 1 || !parsed.FtnFiles[0].IsThumb ||
		parsed.FtnFiles[0].ActionInfo != nil || len(parsed.Segments) != 0 {
		t.Fatalf("ftn thumb parsed = %+v, err = %v", parsed, err)
	}

	nfcCommon := datalineTestCommon(t, wire.Message{
		"subCmd": int32(2), "msgHeader": datalineTestHeader(3, 1, 1001, 1, 1, 1),
		"nfcNotifies": []wire.Message{{
			"sessionId": int64(200), "fileName": "nfc.bin", "fileMd5": []byte{0xbe, 0xef},
			"fixed32Ip": uint32(0x0100007f), "port": int32(8080),
			"urlNotify": []byte{0x0a, 0x0b}, "tokenKey": []byte{0x0c, 0x0d},
			"fileLen": int64(999), "groupId": int32(6), "groupSize": int32(7), "groupCurIndex": int32(8),
			"actionInfo": wire.Message{"serviceName": "", "buf": []byte{}},
		}},
	})
	parsed, err = ParseDatalineMessage(nfcCommon, ParseOptions{})
	if err != nil || parsed == nil || parsed.SubCmd != 2 || parsed.SessionID != 200 || parsed.IsThumb ||
		len(parsed.NfcFiles) != 1 || len(parsed.Segments) != 0 {
		t.Fatalf("nfc parsed = %+v, err = %v", parsed, err)
	}
	nfc := parsed.NfcFiles[0]
	if nfc.IP != "127.0.0.1" || nfc.Port != 8080 || nfc.FileName != "nfc.bin" || nfc.FileSize != 999 ||
		nfc.FileMD5 != "beef" || nfc.URLNotify != "0a0b" || nfc.TokenKey != "0c0d" || nfc.IsThumb ||
		nfc.GroupID != 6 || nfc.GroupSize != 7 || nfc.GroupIndex != 8 || nfc.ActionInfo != nil {
		t.Fatalf("nfc file = %+v", nfc)
	}
	emptyNFCIP := datalineTestCommon(t, wire.Message{
		"subCmd": int32(10), "msgHeader": datalineTestHeader(3, 1, 1001, 1, 1, 1),
		"nfcNotifies": []wire.Message{{"sessionId": int64(201), "fileName": "t", "fixed32Ip": uint32(0)}},
	})
	parsed, err = ParseDatalineMessage(emptyNFCIP, ParseOptions{})
	if err != nil || parsed == nil || !parsed.IsThumb || len(parsed.NfcFiles) != 1 || parsed.NfcFiles[0].IP != "" ||
		!parsed.NfcFiles[0].IsThumb {
		t.Fatalf("nfc thumb parsed = %+v, err = %v", parsed, err)
	}

	for _, body := range []wire.Message{
		{"subCmd": int32(1), "msgHeader": datalineTestHeader(2, 1, 1001, 1, 1, 1)},
		{"subCmd": int32(2), "msgHeader": datalineTestHeader(2, 1, 1001, 1, 1, 1)},
		{"subCmd": int32(3), "msgHeader": datalineTestHeader(2, 1, 1001, 1, 1, 1)},
		{"subCmd": int32(99), "msgHeader": datalineTestHeader(2, 1, 1001, 1, 1, 1)},
		{"subCmd": int32(4)},
	} {
		if parsed, err := ParseDatalineMessage(datalineTestCommon(t, body), ParseOptions{}); err != nil || parsed != nil {
			t.Fatalf("body %#v parsed=%+v err=%v", body, parsed, err)
		}
	}
	if parsed, err := ParseDatalineMessage(wire.Message{
		"contentHead": wire.Message{"type": int32(529), "c2CCommand": int32(7)},
		"messageBody": wire.Message{"msgContent": []byte{0xff, 0xff}},
	}, ParseOptions{}); err != nil || parsed != nil {
		t.Fatalf("malformed parsed=%+v err=%v", parsed, err)
	}
	if parsed, err := ParseDatalineMessage(wire.Message{
		"contentHead": wire.Message{"type": int32(529), "c2CCommand": int32(7)},
		"messageBody": wire.Message{"msgContent": []byte{}},
	}, ParseOptions{}); err != nil || parsed != nil {
		t.Fatalf("empty parsed=%+v err=%v", parsed, err)
	}
	nonDataline := wire.Message{"contentHead": wire.Message{"type": int32(166), "c2CCommand": int32(7)}}
	if parsed, err := ParseDatalineMessage(nonDataline, ParseOptions{}); err != nil || parsed != nil {
		t.Fatalf("non-dataline parsed=%+v err=%v", parsed, err)
	}
}

func TestDatalineContextFragmentsEvictionAndClear(t *testing.T) {
	context := NewDatalineContext()
	if got := context.AccumulateTextFragment(0, 2, 0, []byte("direct")); string(got) != "direct" {
		t.Fatalf("session 0 fragment = %q", got)
	}
	if got := context.AccumulateTextFragment(1, 1, 0, []byte("single")); string(got) != "single" {
		t.Fatalf("single fragment = %q", got)
	}
	if got := context.AccumulateTextFragment(2, 2, 0, []byte("zero")); got != nil {
		t.Fatalf("incomplete fragment = %q", got)
	}
	if got := context.AccumulateTextFragment(2, 2, 1, []byte("one")); string(got) != "zeroone" {
		t.Fatalf("assembled = %q", got)
	}
	// Out-of-order and duplicate overwrite by index before all slots are filled.
	if got := context.AccumulateTextFragment(3, 4, 2, []byte("c")); got != nil {
		t.Fatalf("fragment 2 = %q", got)
	}
	if got := context.AccumulateTextFragment(3, 4, 0, []byte("a")); got != nil {
		t.Fatalf("fragment 0 = %q", got)
	}
	if got := context.AccumulateTextFragment(3, 4, 1, []byte("old")); got != nil {
		t.Fatalf("fragment old = %q", got)
	}
	if got := context.AccumulateTextFragment(3, 4, 1, []byte("b")); got != nil {
		t.Fatalf("overwrite fragment = %q", got)
	}
	if got := context.AccumulateTextFragment(3, 4, 3, []byte("d")); string(got) != "abcd" {
		t.Fatalf("reordered assembled = %q", got)
	}
	if got := context.AccumulateTextFragment(3, 2, 0, []byte("x")); got != nil {
		t.Fatalf("unknown pending session = %q", got)
	}
	// New completed assembly removes the session from pending state.
	if got := context.AccumulateTextFragment(3, 2, 0, []byte("x")); got != nil {
		t.Fatalf("reused completed session = %q", got)
	}
	// Evict the oldest pending session once more than 128 are buffered.
	for session := int64(1000); session < 1000+maxPendingDatalineSessions+1; session++ {
		if got := context.AccumulateTextFragment(session, 2, 0, []byte("p")); got != nil {
			t.Fatalf("pending session %d completed early", session)
		}
	}
	if _, ok := context.textFragments[3]; ok {
		t.Fatal("oldest pending session was not evicted")
	}
	context.Clear()
	if len(context.textFragments) != 0 || len(context.instClientTypes) != 0 || len(context.fragmentOrder) != 0 {
		t.Fatal("Clear left context state")
	}
	var nilContext *DatalineContext
	nilContext.UpdateOnlineDevices([]OnlineDevice{{InstanceID: 1, ClientType: 1}})
	if _, ok := nilContext.GetClientTypeByInstID(1); ok {
		t.Fatal("nil context resolved device")
	}
	if got := nilContext.AccumulateTextFragment(1, 2, 0, []byte("x")); got != nil {
		t.Fatalf("nil context multi fragment = %q", got)
	}
	if got := nilContext.AccumulateTextFragment(1, 1, 0, []byte("x")); !bytes.Equal(got, []byte("x")) {
		t.Fatalf("nil context single fragment = %q", got)
	}
	nilContext.Clear()
}

func TestDecodeTextAndFacesEdgeCases(t *testing.T) {
	empty := DecodeTextAndFaces(nil, nil)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty segments = %#v", empty)
	}
	segments := DecodeTextAndFaces([]byte{'a', 0x14, 0x14, 0x14, 0x01, 'b', 0x14}, nil)
	if len(segments) != 4 {
		t.Fatalf("segments = %#v", segments)
	}
	if segments[0].(*message.IncomingText).Text != "a" ||
		segments[1].(*message.IncomingFace).FaceID != 20 ||
		segments[2].(*message.IncomingFace).FaceID != 1 ||
		segments[3].(*message.IncomingText).Text != "b\x14" {
		t.Fatalf("segments = %#v", segments)
	}
}
