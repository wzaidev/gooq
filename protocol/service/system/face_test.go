package systemservice

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/protocol/service"
)

const goldenFaceDetailsResponse = `
08d4a202100122950212670a5a0a0b636f6d6d6f6e2d7061636b124b0a013112062f736d696c651a022f
312004280530063807421d0a0d68747470733a2f2f626173652f120c68747470733a2f2f6164762f4a05
736d696c654a0568617070795063686470c80112090a0769676e6f7265641a590a570a086269672d706163
6b124b0a013212062f736d696c651a022f312004280530063807421d0a0d68747470733a2f2f626173652f
120c68747470733a2f2f6164762f4a05736d696c654a0568617070795063686470c801224f0a4d124b0a01
3312062f736d696c651a022f312004280530063807421d0a0d68747470733a2f2f626173652f120c687474
70733a2f2f6164762f4a05736d696c654a0568617070795063686470c801
`

func TestFetchFaceDetailsGoldenWire(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, goldenFaceDetailsResponse)
	faces, err := service.CallNoInput(context.Background(), dispatcher, FetchFaceDetails)
	if err != nil {
		t.Fatal(err)
	}
	assertGoldenPacket(t, sender.request, "OidbSvcTrpcTcp.0x9154_1", 32, `08d4a2021001220510071a0130`)
	common := BotFaceDetail{
		QSid: "1", QDes: "/smile", EmCode: "/1", QCid: 4,
		AniStickerType: 5, AniStickerPackId: 6, AniStickerId: 7,
		BaseUrl: "https://base/", AdvUrl: "https://adv/", EmojiNameAlias: []string{"smile", "happy"},
		AniStickerWidth: 100, AniStickerHeight: 200,
	}
	big := common
	big.QSid = "2"
	magic := common
	magic.QSid = "3"
	want := []BotFaceDetail{common, big, magic}
	if !reflect.DeepEqual(faces, want) {
		t.Fatalf("face details = %#v, want %#v", faces, want)
	}
}

func TestBotFaceDetailExactRequiredLowerCamelJSON(t *testing.T) {
	const valid = `{"qSid":"1","qDes":"/smile","emCode":"/1","qCid":4,"aniStickerType":5,"aniStickerPackId":6,"aniStickerId":7,"baseUrl":"base","advUrl":"adv","emojiNameAlias":["smile"],"aniStickerWidth":100,"aniStickerHeight":200}`
	want := BotFaceDetail{
		QSid: "1", QDes: "/smile", EmCode: "/1", QCid: 4,
		AniStickerType: 5, AniStickerPackId: 6, AniStickerId: 7,
		BaseUrl: "base", AdvUrl: "adv", EmojiNameAlias: []string{"smile"},
		AniStickerWidth: 100, AniStickerHeight: 200,
	}
	encoded, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != valid {
		t.Fatalf("JSON = %s, want %s", encoded, valid)
	}
	var decoded BotFaceDetail
	if err := json.Unmarshal([]byte(valid), &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, want) {
		t.Fatalf("decoded = %#v, want %#v", decoded, want)
	}
	fieldNames := []string{
		"qSid", "qDes", "emCode", "qCid", "aniStickerType", "aniStickerPackId",
		"aniStickerId", "baseUrl", "advUrl", "emojiNameAlias", "aniStickerWidth", "aniStickerHeight",
	}
	for _, name := range fieldNames {
		t.Run("wrong case "+name, func(t *testing.T) {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(valid), &fields); err != nil {
				t.Fatal(err)
			}
			wrongName := strings.ToUpper(name[:1]) + name[1:]
			fields[wrongName] = fields[name]
			delete(fields, name)
			data, _ := json.Marshal(fields)
			if err := json.Unmarshal(data, &BotFaceDetail{}); err == nil {
				t.Fatalf("wrong-case field %q was accepted", wrongName)
			}
		})
		t.Run("null "+name, func(t *testing.T) {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(valid), &fields); err != nil {
				t.Fatal(err)
			}
			fields[name] = json.RawMessage("null")
			data, _ := json.Marshal(fields)
			if err := json.Unmarshal(data, &BotFaceDetail{}); err == nil {
				t.Fatalf("null field %q was accepted", name)
			}
		})
		t.Run("missing "+name, func(t *testing.T) {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(valid), &fields); err != nil {
				t.Fatal(err)
			}
			delete(fields, name)
			data, _ := json.Marshal(fields)
			if err := json.Unmarshal(data, &BotFaceDetail{}); err == nil {
				t.Fatalf("missing field %q was accepted", name)
			}
		})
	}
}

func TestFetchCustomFaceGoldenWire(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, `1801221e0a05612e706e670a05622e6a706712036f6c641a0362696420142a020102`)
	urls, err := service.CallNoInput(context.Background(), dispatcher, FetchCustomFace(123456789))
	if err != nil {
		t.Fatal(err)
	}
	assertGoldenPacket(t, sender.request, CommandFetchCustomFace, 32, `0a02080110959aef3a18013001`)
	want := []string{
		"https://p.qpic.cn/bid/123456789/a.png/0",
		"https://p.qpic.cn/bid/123456789/b.jpg/0",
	}
	if !reflect.DeepEqual(urls, want) {
		t.Fatalf("custom face URLs = %#v, want %#v", urls, want)
	}
}

func TestFetchCustomFaceBusinessError(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, `0809120664656e696564`)
	_, err := service.CallNoInput(context.Background(), dispatcher, FetchCustomFace(123456789))
	var internalError *service.ServiceInternalException
	if !errors.As(err, &internalError) || internalError.ServiceName != "FetchCustomFace" || internalError.RetCode != 9 || internalError.RetMsg != "denied" {
		t.Fatalf("custom face error = %#v (%v)", internalError, err)
	}
	if got, want := err.Error(), "FetchCustomFace failed with 9: denied"; got != want {
		t.Fatalf("error = %q, want %q", got, want)
	}

	sender.response.Response = []byte{0x22, 0x02, 0x0a}
	if _, err := service.CallNoInput(context.Background(), dispatcher, FetchCustomFace(1)); err == nil {
		t.Fatal("malformed FaceRoam response unexpectedly succeeded")
	}
}
