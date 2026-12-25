package message

import (
	"encoding/binary"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func mustWire(t *testing.T, schema *wire.Schema, message wire.Message) []byte {
	t.Helper()
	encoded, err := wire.Marshal(schema, message)
	if err != nil {
		t.Fatalf("wire.Marshal(%s): %v", schema.Name, err)
	}
	return encoded
}

func roundTripElement(t *testing.T, elem wire.Message) wire.Message {
	t.Helper()
	encoded, err := MarshalElement(elem)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := UnmarshalElement(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func mustCompressed(t *testing.T, payload string) []byte {
	t.Helper()
	compressed, err := compressLightApp(payload)
	if err != nil {
		t.Fatal(err)
	}
	return compressed
}

func makeMediaElement(t *testing.T, businessType int32, fileID string, width, height, duration int32, bizType int32, summary string) wire.Message {
	t.Helper()
	msgInfo := wire.Message{
		"msgInfoBody": []wire.Message{{
			"index": wire.Message{
				"fileUuid": fileID,
				"info":     wire.Message{"width": width, "height": height, "time": duration},
			},
		}},
		"extBizInfo": wire.Message{"pic": wire.Message{"bizType": bizType, "textSummary": summary}},
	}
	return wire.Message{"commonElem": wire.Message{
		"serviceType": int32(48), "businessType": businessType,
		"pbElem": mustWire(t, schemas.MessageMediaMsgInfoSchema, msgInfo),
	}}
}

func groupFileElement(t *testing.T, fileID, name string, size int64) wire.Message {
	t.Helper()
	extra := mustWire(t, schemas.MessageExtraGroupFileExtraSchema, wire.Message{
		"inner": wire.Message{"info": wire.Message{"fileId": fileID, "fileName": name, "fileSize": size}},
	})
	payload := []byte{1, 0, 0}
	binary.BigEndian.PutUint16(payload[1:], uint16(len(extra)))
	payload = append(payload, extra...)
	return wire.Message{"transElemInfo": wire.Message{"elemType": int32(24), "elemValue": payload}}
}

func forwardJSON(resID, fileName, uniseq string) string {
	extra := `{"filename":"` + fileName + `","tsum":2}`
	encodedExtra, _ := marshalJSONNoEscape(extra)
	return `{"app":"com.tencent.multimsg","meta":{"detail":{"news":[{"text":"A: one"},{"text":"B: two"}],` +
		`"resid":"` + resID + `","source":"Chat title","summary":"查看2条转发消息","uniseq":"` + uniseq + `"}},` +
		`"extra":` + string(encodedExtra) + `,"prompt":"[聊天记录]"}`
}

func validForwardXML(resID, fileName string) string {
	return `<?xml version="1.0" encoding="utf-8"?><msg serviceID="35" templateID="1" action="viewMultiMsg" ` +
		`m_resid="` + resID + `" m_fileName="` + fileName + `" tSum="2"><item><title color="#000" size="34">XML title</title>` +
		`<title color="#777" size="26">A: one</title><title color="#777" size="26">B: two</title>` +
		`<summary color="#777">查看2条转发消息</summary></item></msg>`
}

func commonMessageWithElements(messageType int32, elems ...wire.Message) wire.Message {
	return wire.Message{
		"routingHead": wire.Message{
			"fromUin": int64(10001), "fromUid": "sender", "toUin": int64(20002), "toUid": "peer",
			"group":     wire.Message{"groupCode": int64(30003), "groupCard": "Sender card"},
			"commonC2C": wire.Message{"name": "Sender name"},
		},
		"contentHead": wire.Message{
			"type": messageType, "random": int32(-55), "sequence": int64(101), "time": int64(1700000000),
			"clientSequence": int64(202), "msgUid": int64(900000000001),
			"forwardExt": wire.Message{"avatar": "https://avatar.test/x"},
		},
		"messageBody": wire.Message{"richText": wire.Message{"elems": elems}},
	}
}
