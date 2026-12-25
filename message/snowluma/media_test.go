package snowluma

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestLegacyAndDirectElements(t *testing.T) {
	md5 := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	notOnline := wireMessage("notOnlineImage", wire.Message{
		"filePath": "c2c-image", "picMd5": md5, "fileLen": uint32(123), "picWidth": uint32(640), "picHeight": uint32(480),
		"pbRes": wire.Message{"subType": int32(1)},
	})
	custom := wireMessage("customFace", wire.Message{
		"filePath": "group-image", "md5": []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
		"origUrl": "/gchatpic_new/0/0-0-AABB/0", "size": uint32(456), "width": int32(800), "height": int32(600),
	})
	video := wireMessage("videoFile", wire.Message{
		"fileUuid": "video-uuid", "fileMd5": md5, "fileName": "video.mp4", "fileFormat": int32(4),
		"fileTime": int32(12), "fileSize": int32(999), "fileWidth": int32(1920), "fileHeight": int32(1080),
	})
	groupFile := wireMessage("groupFile", wire.Message{"fileId": "group-file-id", "filename": "direct.bin", "fileSize": uint64(9007199254740993)})
	poke := wireMessage("commonElem", wire.Message{"serviceType": int32(2), "businessType": uint32(7)})
	elements := DecodeRichBody(roundTripBody(t, richBody(notOnline, custom, video, groupFile, poke)), true)
	if len(elements) != 5 {
		t.Fatalf("got %d elements: %#v", len(elements), elements)
	}
	privateImage := requireElement[*ImageElement](t, elements, 0)
	if privateImage.FileID != "c2c-image" || privateImage.MD5Hex != "000102030405060708090A0B0C0D0E0F" || privateImage.SubType != 1 || privateImage.Summary != "[动画表情]" || !strings.Contains(privateImage.ImageURL, "000102030405060708090A0B0C0D0E0F") {
		t.Fatalf("NotOnlineImage = %#v", privateImage)
	}
	groupImage := requireElement[*ImageElement](t, elements, 1)
	if groupImage.ImageURL != "http://gchat.qpic.cn/gchatpic_new/0/0-0-AABB/0" || groupImage.FileSize != 456 || groupImage.Summary != "[图片]" {
		t.Fatalf("CustomFace = %#v", groupImage)
	}
	legacyVideo := requireElement[*VideoElement](t, elements, 2)
	if legacyVideo.FileID != "video-uuid" || legacyVideo.FileHash != "000102030405060708090A0B0C0D0E0F" || legacyVideo.VideoFormat != 4 || legacyVideo.MediaNode.Info.Type.Type != 2 {
		t.Fatalf("VideoFile = %#v", legacyVideo)
	}
	if file := requireElement[*FileElement](t, elements, 3); file.FileSize != 9007199254740993 || file.FileName != "direct.bin" {
		t.Fatalf("GroupFile = %#v", file)
	}
	if got := requireElement[*PokeElement](t, elements, 4).SubType; got != 7 {
		t.Fatalf("Poke = %d", got)
	}
}

func TestMarketFaceAndSmallFace(t *testing.T) {
	emojiID := "235a82d9c0acd2e2db6e0b94e1a1c4f3"
	faceBytes := make([]byte, 16)
	for index := range faceBytes {
		var value int
		if _, err := fmt.Sscanf(emojiID[index*2:index*2+2], "%02x", &value); err != nil {
			t.Fatal(err)
		}
		faceBytes[index] = byte(value)
	}
	market := wireMessage("marketFace", wire.Message{"faceName": "可爱", "faceId": faceBytes, "tabId": uint32(12), "key": "abc"})
	sticker := requireElement[*MarketFaceElement](t, DecodeRichBody(richBody(market), true), 0)
	if sticker.EmojiID != emojiID || sticker.EmojiPackageID != 12 || sticker.EmojiKey != "abc" || sticker.Text != "可爱" {
		t.Fatalf("market face = %#v", sticker)
	}

	payload := mustMarshal(t, schemas.ElementQSmallFaceExtraSchema, wire.Message{"faceId": uint32(0xffffffff)})
	common := wireMessage("commonElem", wire.Message{"serviceType": int32(33), "pbElem": payload})
	face := requireElement[*FaceElement](t, DecodeRichBody(roundTripBody(t, richBody(common)), true), 0)
	if face.FaceID != 0xffffffff {
		t.Fatalf("uint32 small face ID = %d", face.FaceID)
	}
}

func TestTransportGroupFile(t *testing.T) {
	extra := mustMarshal(t, schemas.ElementGroupFileExtraSchema, wire.Message{
		"inner": wire.Message{"info": wire.Message{"fileId": "transport-id", "fileName": "transport.zip", "fileSize": uint64(321)}},
	})
	value := []byte{0, 0, 0}
	binary.BigEndian.PutUint16(value[1:3], uint16(len(extra)))
	value = append(value, extra...)
	// A trailing byte is explicitly allowed by SnowLuma's prefixed decoder.
	value = append(value, 0xff)
	body := richBody(wireMessage("transElem", wire.Message{"elemType": int32(24), "elemValue": value}))
	file := requireElement[*FileElement](t, DecodeRichBody(roundTripBody(t, body), true), 0)
	if file.FileID != "transport-id" || file.FileName != "transport.zip" || file.FileSize != 321 {
		t.Fatalf("transport file = %#v", file)
	}
}

func TestFlashImageServiceThree(t *testing.T) {
	payload := mustMarshal(t, schemas.ElementNotOnlineImageSchema, wire.Message{
		"filePath": "flash-id", "picMd5": []byte{0xaa, 0xbb}, "fileLen": uint32(10), "picWidth": uint32(20), "picHeight": uint32(30),
		"pbRes": wire.Message{"subType": int32(1)},
	})
	prefixed := []byte{0x0a}
	prefixed = binary.AppendUvarint(prefixed, uint64(len(payload)))
	prefixed = append(prefixed, payload...)
	body := richBody(
		wireMessage("commonElem", wire.Message{"serviceType": int32(3), "pbElem": prefixed}),
		wireMessage("text", wire.Message{"str": "independent sibling"}),
	)
	elements := DecodeRichBody(roundTripBody(t, body), false)
	image := requireElement[*ImageElement](t, elements, 0)
	if !image.Flash || image.FileID != "flash-id" || image.SubType != 1 || image.Summary != "[flash image]" || !strings.Contains(image.ImageURL, "AABB") {
		t.Fatalf("flash image = %#v", image)
	}
	if elements[1].Type() != ElementText {
		t.Fatalf("sibling lost: %#v", elements)
	}

	malformed := richBody(
		wireMessage("commonElem", wire.Message{"serviceType": int32(3), "pbElem": []byte{0, 5}}),
		wireMessage("text", wire.Message{"str": "keep next"}),
	)
	if elements := DecodeRichBody(malformed, true); len(elements) != 1 || elements[0].Type() != ElementText {
		t.Fatalf("malformed flash consumed sibling: %#v", elements)
	}
}

func ntImageElement(t *testing.T, fileName string) wire.Message {
	t.Helper()
	payload := mustMarshal(t, schemas.ElementMsgInfoSchema, wire.Message{
		"msgInfoBody": []wire.Message{{
			"index": wire.Message{"info": wire.Message{
				"fileSize": uint32(10711), "fileHash": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "fileSha1": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
				"fileName": fileName, "width": uint32(1080), "height": uint32(1080), "type": wire.Message{"picFormat": uint32(1001)},
			}},
			"picture": wire.Message{
				"urlPath": "/download?appid=1407&fileid=EhRgood", "domain": "multimedia.nt.qq.com.cn",
				"ext": wire.Message{"originalParameter": "&rkey=good"},
			},
		}},
		"extBizInfo": wire.Message{"pic": wire.Message{"bizType": uint32(0), "textSummary": "[图片]"}},
	})
	return wireMessage("commonElem", wire.Message{"serviceType": int32(48), "businessType": uint32(20), "pbElem": payload})
}

func customImageElement(filePath, original string, md5 []byte) wire.Message {
	return wireMessage("customFace", wire.Message{
		"filePath": filePath, "origUrl": original, "md5": md5, "size": uint32(10711), "width": int32(1080), "height": int32(1080),
	})
}

func TestNTImageCompatibilityDeduplication(t *testing.T) {
	fileName := "bcc7bbcc76a1a9d940c57346a5d223e8.png"
	otherMD5 := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	for _, original := range []string{"&rkey=xxx&spec=0", "/gchatpic_new/0/0-0-AABB/0"} {
		elements := DecodeRichBody(richBody(ntImageElement(t, fileName), customImageElement(fileName, original, otherMD5)), true)
		if len(elements) != 1 {
			t.Fatalf("duplicate legacy sibling survived: %#v", elements)
		}
		image := requireElement[*ImageElement](t, elements, 0)
		if image.FileID != fileName || image.PicFormat != 1001 || image.ImageURL != "https://multimedia.nt.qq.com.cn/download?appid=1407&fileid=EhRgood&rkey=good" || image.MD5Hex != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" || image.SHA1Hex != "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" {
			t.Fatalf("NT image = %#v", image)
		}
	}

	standalone := requireElement[*ImageElement](t, DecodeRichBody(richBody(customImageElement(fileName, "", otherMD5)), true), 0)
	if standalone.ImageURL != "http://gchat.qpic.cn/gchatpic_new/0/0-0-0102030405060708090A0B0C0D0E0F10/0" {
		t.Fatalf("MD5 URL = %q", standalone.ImageURL)
	}
	if elements := DecodeRichBody(richBody(customImageElement(fileName, "&rkey=xxx&spec=0", otherMD5)), true); len(elements) != 0 {
		t.Fatalf("query-only image emitted %#v", elements)
	}
	elements := DecodeRichBody(richBody(ntImageElement(t, fileName), customImageElement("other.png", "/gchatpic_new/0/0-0-CCDD/0", otherMD5)), true)
	if len(elements) != 2 {
		t.Fatalf("distinct pictures collapsed: %#v", elements)
	}
}

func TestNTImageFallbacksAndHollowStub(t *testing.T) {
	payload := mustMarshal(t, schemas.ElementMsgInfoSchema, wire.Message{
		"msgInfoBody": []wire.Message{{"index": wire.Message{
			"fileUuid": "EhRforward", "info": wire.Message{"fileSize": uint32(1), "fileHash": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "type": wire.Message{"picFormat": uint32(1001)}},
		}}},
		"extBizInfo": wire.Message{"pic": wire.Message{"textSummary": "[图片]"}},
	})
	body := richBody(wireMessage("commonElem", wire.Message{"serviceType": int32(48), "businessType": uint32(20), "pbElem": payload}))
	image := requireElement[*ImageElement](t, DecodeRichBody(body, true), 0)
	if image.FileID != "EhRforward" || image.ImageURL != "https://multimedia.nt.qq.com.cn/download?appid=1407&fileid=EhRforward" {
		t.Fatalf("file-id fallback = %#v", image)
	}

	payload = mustMarshal(t, schemas.ElementMsgInfoSchema, wire.Message{
		"msgInfoBody": []wire.Message{{"index": wire.Message{"info": wire.Message{"fileHash": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "type": wire.Message{"picFormat": uint32(1001)}}}}},
	})
	body = richBody(wireMessage("commonElem", wire.Message{"serviceType": int32(48), "businessType": uint32(20), "pbElem": payload}))
	image = requireElement[*ImageElement](t, DecodeRichBody(body, true), 0)
	if image.FileID != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.png" || !strings.Contains(image.ImageURL, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA") {
		t.Fatalf("hash fallback = %#v", image)
	}

	hollowPayload := mustMarshal(t, schemas.ElementMsgInfoSchema, wire.Message{
		"msgInfoBody": []wire.Message{{"index": wire.Message{"info": wire.Message{"type": wire.Message{"picFormat": uint32(1001)}}}}},
	})
	hollow := wireMessage("commonElem", wire.Message{"serviceType": int32(48), "businessType": uint32(20), "pbElem": hollowPayload})
	if elements := DecodeRichBody(richBody(hollow), true); len(elements) != 0 {
		t.Fatalf("hollow NT image emitted %#v", elements)
	}
	legacy := customImageElement("usable.png", "", otherTestMD5())
	if elements := DecodeRichBody(richBody(hollow, legacy), true); len(elements) != 1 || requireElement[*ImageElement](t, elements, 0).FileID != "usable.png" {
		t.Fatalf("hollow NT stub suppressed legacy image: %#v", elements)
	}
}

func otherTestMD5() []byte {
	return []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
}

func TestNTRecordAndVideoWithLegacyPTTPreference(t *testing.T) {
	fileHash := "469e23ff66ae3ebbf4c78d616e0df18b"
	fileSHA1 := "a00c7fbe3bfa92773ae17a2f6d381375810972e2"
	info := func(kind uint32) []byte {
		return mustMarshal(t, schemas.ElementMsgInfoSchema, wire.Message{"msgInfoBody": []wire.Message{{"index": wire.Message{
			"fileUuid": "media-uuid", "storeId": uint32(1), "uploadTime": uint32(1785116936), "ttl": uint32(604800),
			"info": wire.Message{
				"fileName": "media-file", "fileSize": uint32(2015), "fileHash": fileHash, "fileSha1": fileSHA1, "time": uint32(3),
				"width": uint32(640), "height": uint32(480), "type": wire.Message{"type": kind, "voiceFormat": uint32(1), "videoFormat": uint32(2)},
			},
		}}}})
	}
	body := richBody(wireMessage("commonElem", wire.Message{"serviceType": int32(48), "businessType": uint32(22), "pbElem": info(3)}))
	body["richText"].(wire.Message)["ptt"] = wire.Message{}
	elements := DecodeRichBody(roundTripBody(t, body), false)
	if len(elements) != 1 {
		t.Fatalf("legacy PTT placeholder duplicated NTV2 record: %#v", elements)
	}
	record := requireElement[*RecordElement](t, elements, 0)
	if record.FileID != "media-uuid" || record.MD5Hex != fileHash || record.SHA1Hex != fileSHA1 || record.MediaNode.Info.Type.VoiceFormat != 1 {
		t.Fatalf("NT record = %#v", record)
	}

	body = richBody(wireMessage("commonElem", wire.Message{"serviceType": int32(48), "businessType": uint32(21), "pbElem": info(2)}))
	video := requireElement[*VideoElement](t, DecodeRichBody(roundTripBody(t, body), true), 0)
	if video.FileID != "media-uuid" || video.VideoFormat != 2 || video.MediaNode.Info.FileSHA1 != fileSHA1 || video.Duration != 3 {
		t.Fatalf("NT video = %#v", video)
	}
}

func TestLegacyPTTAndC2CFiles(t *testing.T) {
	body := wire.Message{"richText": wire.Message{"ptt": wire.Message{
		"fileName": "voice.silk", "fileSize": uint32(12), "time": uint32(1), "fileMd5": []byte{},
		"fileUuid": []byte("voice-uuid"), "format": uint32(1),
	}}}
	record := requireElement[*RecordElement](t, DecodeRichBody(body, false), 0)
	if record.FileID != "voice-uuid" || record.MD5Hex != "" || record.MediaNode.Info.Type.Type != 3 {
		t.Fatalf("legacy PTT = %#v", record)
	}

	body = wire.Message{"richText": wire.Message{"notOnlineFile": wire.Message{
		"fileUuid": "file-uuid", "fileName": "private.bin", "fileSize": uint64(42), "fileHash": "hash",
	}}}
	file := requireElement[*FileElement](t, DecodeRichBody(body, false), 0)
	if file.FileID != "file-uuid" || file.FileSize != 42 || file.FileHash != "hash" {
		t.Fatalf("RichText.notOnlineFile = %#v", file)
	}

	extra := mustMarshal(t, schemas.MessageFileExtraSchema, wire.Message{"file": wire.Message{
		"fileUuid": "content-uuid", "fileName": "content.bin", "fileSize": uint64(43),
	}})
	file = requireElement[*FileElement](t, DecodeRichBody(wire.Message{"msgContent": extra}, false), 0)
	if file.FileID != "content-uuid" || file.FileSize != 43 {
		t.Fatalf("msgContent file = %#v", file)
	}

	receipt := wire.Message{"richText": wire.Message{"notOnlineFile": wire.Message{"fileUuid": "receipt", "downloadFlag": uint32(2)}}}
	if !IsOfflineFileReceipt(receipt) || len(DecodeRichBody(receipt, false)) != 0 {
		t.Fatal("download receipt treated as a new file")
	}
	if HasDecodableContent(wire.Message{}) || !HasDecodableContent(body) || !HasDecodableContent(wire.Message{"msgContent": []byte{1}}) {
		t.Fatal("HasDecodableContent presence semantics differ")
	}
}
