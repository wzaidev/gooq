package message

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestLongMessageSendReceiveAndNestedIDs(t *testing.T) {
	rootMessages := []wire.Message{{"contentHead": wire.Message{"sequence": int64(1)}}}
	nestedMessages := []wire.Message{{"contentHead": wire.Message{"sequence": int64(2)}}}
	request := SendLongMessageRequest{
		Scene: MessageSceneGroup, PeerUin: 10001, PeerUid: "group", OS: "Linux", Messages: rootMessages,
		NestedForwardTrace: []ForwardTrace{{FileName: "nested-id", Messages: nestedMessages}},
	}
	svc := SendLongMessage(request)
	body, err := svc.Build(request)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := wire.Unmarshal(acidifyschemas.MessageActionLongMsgInterfaceReqSchema, body)
	if err != nil {
		t.Fatal(err)
	}
	send := decoded["sendReq"].(wire.Message)
	if send["msgType"] != int32(3) || send["groupUin"] != int64(10001) {
		t.Fatalf("sendReq = %#v", send)
	}
	attr := decoded["attr"].(wire.Message)
	if attr["subCmd"] != int32(4) || attr["clientType"] != int32(1) || attr["platform"] != int32(6) {
		t.Fatalf("attr = %#v", attr)
	}
	compressed := send["payload"].([]byte)
	if len(compressed) < 10 || !bytes.Equal(compressed[:10], []byte{0x1f, 0x8b, 0x08, 0, 0, 0, 0, 0, 0, 0xff}) {
		t.Fatalf("gzip header = %x", compressed)
	}
	contentBytes, err := gzipUncompress(compressed)
	if err != nil {
		t.Fatal(err)
	}
	content, err := wire.Unmarshal(acidifyschemas.MessageActionPbMultiMsgTransmitSchema, contentBytes)
	if err != nil {
		t.Fatal(err)
	}
	items := content["items"].([]wire.Message)
	if len(items) != 2 || items[0]["fileName"] != RootForwardFileName || items[1]["fileName"] != "nested-id" {
		t.Fatalf("items = %#v", items)
	}

	recvResponse, err := wire.Marshal(acidifyschemas.MessageActionLongMsgInterfaceRespSchema, wire.Message{
		"recvResp": wire.Message{"payload": compressed},
	})
	if err != nil {
		t.Fatal(err)
	}
	receiver := RecvLongMessage(RecvLongMessageRequest{})
	parsed, err := receiver.Parse(recvResponse)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed[RootForwardFileName]) != 1 || len(parsed["nested-id"]) != 1 {
		t.Fatalf("forward map = %#v", parsed)
	}

	sendResponse, err := wire.Marshal(acidifyschemas.MessageActionLongMsgInterfaceRespSchema, wire.Message{
		"sendResp": wire.Message{"resId": "outer-id"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resID, err := svc.Parse(sendResponse); err != nil || resID != "outer-id" {
		t.Fatalf("resId = %q, %v", resID, err)
	}
	if _, err := svc.Parse(nil); err == nil {
		t.Fatal("missing sendResp was accepted")
	}
	if got := EncodeNestedResID("outer-id", "nested-id"); got != "outer-id:nested-id" {
		t.Fatalf("nested resId = %q", got)
	}
	outer, target := DecodeResID("outer-id:nested-id")
	if outer != "outer-id" || target != "nested-id" {
		t.Fatalf("decoded resId = %q, %q", outer, target)
	}
	outer, target = DecodeResID("plain")
	if outer != "plain" || target != RootForwardFileName {
		t.Fatalf("plain resId = %q, %q", outer, target)
	}
}

func TestSendLongMessageTempSceneUsesNonGroupRouting(t *testing.T) {
	request := SendLongMessageRequest{Scene: MessageSceneTemp, PeerUin: 10001, PeerUid: "temp", OS: "Linux"}
	body, err := SendLongMessage(request).Build(request)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := wire.Unmarshal(acidifyschemas.MessageActionLongMsgInterfaceReqSchema, body)
	if err != nil {
		t.Fatal(err)
	}
	send := decoded["sendReq"].(wire.Message)
	groupUin, _ := send["groupUin"].(int64)
	if send["msgType"] != int32(3) || groupUin != 0 {
		t.Fatalf("TEMP sendReq = %#v, want msgType=3 and groupUin=0", send)
	}
}

func TestGzipUncompressRejectsOversizedPayload(t *testing.T) {
	var encoded bytes.Buffer
	writer := gzip.NewWriter(&encoded)
	chunk := make([]byte, 1<<20)
	for written := 0; written < MaxLongMessageBytes+1; {
		n := min(len(chunk), MaxLongMessageBytes+1-written)
		if _, err := writer.Write(chunk[:n]); err != nil {
			t.Fatal(err)
		}
		written += n
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := gzipUncompress(encoded.Bytes()); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("error = %v, want payload size rejection", err)
	}
}

func TestLongMessageReceiveRequestAndGzipErrors(t *testing.T) {
	request := RecvLongMessageRequest{ResId: "res", IsGroup: true, SelfUID: "self", OS: "AndroidPad"}
	svc := RecvLongMessage(request)
	body, err := svc.Build(request)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := wire.Unmarshal(acidifyschemas.MessageActionLongMsgInterfaceReqSchema, body)
	if err != nil {
		t.Fatal(err)
	}
	receive := decoded["recvReq"].(wire.Message)
	if receive["msgType"] != int32(1) || receive["resId"] != "res" || receive["peerInfo"].(wire.Message)["peerUid"] != "self" {
		t.Fatalf("recvReq = %#v", receive)
	}
	attr := decoded["attr"].(wire.Message)
	if attr["clientType"] != int32(5) || attr["platform"] != int32(9) {
		t.Fatalf("attr = %#v", attr)
	}
	compressed, err := gzipCompress([]byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gzipUncompress(compressed)
	if err != nil || string(plain) != "payload" {
		t.Fatalf("gzip = %q, %v", plain, err)
	}
	compressed[len(compressed)-1]++
	if _, err := gzipUncompress(compressed); err == nil {
		t.Fatal("accepted corrupt gzip trailer")
	}
	if _, err := gzipUncompress([]byte("not gzip")); err == nil {
		t.Fatal("accepted invalid gzip header")
	}
}
