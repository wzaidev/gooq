package msgpush

import (
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestDecodeContextAdaptsSnowLumaPushSchema(t *testing.T) {
	packet := wire.MustMarshal(schemas.MessagePushMsgSchema, wire.Message{
		"message": wire.Message{
			"responseHead": wire.Message{"fromUin": uint32(10001), "fromUid": "u_peer"},
			"contentHead": wire.Message{
				"msgType": uint32(166), "subType": uint32(7), "c2cCmd": uint32(3),
				"msgId": uint32(11), "sequence": uint32(22), "ntMsgSeq": uint32(33),
				"timestamp": uint32(1710000000), "autoReply": uint32(1),
			},
			"body": wire.Message{
				"richText": wire.Message{
					"elems": []wire.Message{{"commonElem": wire.Message{"serviceType": int32(999)}}},
					"ptt":   wire.Message{},
					"notOnlineFile": wire.Message{
						"fileType": uint32(1), "subcmd": uint32(2), "downloadFlag": uint32(0),
					},
				},
				"msgContent": []byte{0x01, 0x02},
			},
		},
	})
	ctx, ok, err := DecodeContext(packet, 2000000001)
	if err != nil || !ok {
		t.Fatalf("DecodeContext = %+v, %v, %v", ctx, ok, err)
	}
	if ctx.SelfUIN != 2000000001 || ctx.FromUIN != 10001 || ctx.FromUID != "u_peer" ||
		ctx.Head.MsgType != 166 || ctx.Head.SubType != 7 || ctx.Head.C2CCmd != 3 ||
		ctx.Head.MsgID != 11 || ctx.Head.Sequence != 22 || ctx.Head.NTMsgSeq != 33 ||
		ctx.Head.Timestamp != 1710000000 || !ctx.Head.AutoReply {
		t.Fatalf("context routing = %+v", ctx)
	}
	if ctx.Body == nil || ctx.Body.RichText == nil || len(ctx.Body.RichText.Elems) != 1 ||
		ctx.Body.RichText.PTT == nil || ctx.Body.RichText.NotOnlineFile == nil {
		t.Fatalf("context body = %+v", ctx.Body)
	}
	file := ctx.Body.RichText.NotOnlineFile
	if file.FileType != 1 || file.SubCmd != 2 || !IsOfflineFileReceipt(ctx.Body) {
		t.Fatalf("offline file = %+v", file)
	}
	if !HasDecodableContent(ctx.Body) {
		t.Fatal("adapted body lost decodable content")
	}
}

func TestDecodeContextFailsOpenForMissingMessageOrHead(t *testing.T) {
	for _, packet := range [][]byte{
		wire.MustMarshal(schemas.MessagePushMsgSchema, wire.Message{}),
		wire.MustMarshal(schemas.MessagePushMsgSchema, wire.Message{"message": wire.Message{}}),
	} {
		if ctx, ok, err := DecodeContext(packet, 1); err != nil || ok || ctx != (Context{}) {
			t.Fatalf("DecodeContext = %+v, %v, %v", ctx, ok, err)
		}
	}
}
