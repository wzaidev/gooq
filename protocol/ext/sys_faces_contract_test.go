package ext

import (
	"context"
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestFetchSysFacesRealServiceCatalogAndHelpers(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsSysFacesOidbFetchSysFacesRespSchema, wire.Message{
		"commonFace": wire.Message{"emojiList": []wire.Message{{
			"emojiPackName": "经典",
			"emojiDetail": []wire.Message{{
				"qSid": "14", "qDes": "/微笑", "emCode": "10014", "qCid": int32(0),
				"url": wire.Message{"baseUrl": "https://face/14"}, "emojiNameAlias": []string{"smile"},
			}},
		}}},
		"specialBigFace": wire.Message{"emojiList": []wire.Message{{
			"emojiPackName": "超级表情",
			"emojiDetail": []wire.Message{{
				"qSid": "392", "qDes": "/龙年快乐", "aniStickerType": int32(3), "aniStickerPackId": int32(2), "aniStickerId": int32(38),
				"aniStickerWidth": int32(0), "aniStickerHeight": int32(240),
			}},
		}}},
		"specialMagicFace": wire.Message{"emojiList": []wire.Message{
			{"emojiPackName": "MagicFace", "emojiDetail": []wire.Message{{"qSid": "358"}}},
			{"emojiDetail": []wire.Message{{"qDes": "/目录占位"}, {"qSid": "504", "unknown10": uint32(1)}, {"qSid": "505"}}},
			{"emojiPackName": "Limited", "emojiDetail": []wire.Message{{"qSid": "506"}, {"qSid": "507"}}},
		}},
	})
	packs := invokeContract(t, FetchSysFaces, NewContext(sender), NoInput{})
	checkContractCall(t, sender, proton.OidbActionsSysFacesOidbFetchSysFacesReqSchema, "OidbSvcTrpcTcp.0x9154_1", 0x9154, 1, false, wire.Message{"field2": int32(7)})
	if len(packs) != 5 {
		t.Fatalf("packs = %d, want 5: %#v", len(packs), packs)
	}
	names := make([]string, len(packs))
	for i := range packs {
		names[i] = packs[i].PackName
	}
	if !reflect.DeepEqual(names, []string{"经典", "超级表情", "MagicFace", "MagicFace", "Limited"}) {
		t.Errorf("pack names = %#v", names)
	}
	classic := packs[0].Emojis[0]
	if classic.QSid != "14" || classic.QDes != "/微笑" || classic.EmCode != "10014" || classic.QCid != nil || classic.URL == nil || *classic.URL != "https://face/14" || !reflect.DeepEqual(classic.EmojiNameAlias, []string{"smile"}) {
		t.Errorf("classic = %#v", classic)
	}
	animated := packs[1].Emojis[0]
	if animated.AniStickerType == nil || *animated.AniStickerType != 3 || animated.AniStickerPackID == nil || *animated.AniStickerPackID != 2 || animated.AniStickerID == nil || *animated.AniStickerID != 38 || animated.AniStickerWidth != nil || animated.AniStickerHeight == nil || *animated.AniStickerHeight != 240 {
		t.Errorf("animated = %#v", animated)
	}
	if len(packs[3].Emojis) != 2 || packs[3].Emojis[0].QSid != "504" || packs[3].Emojis[1].QSid != "505" {
		t.Errorf("magic pack dropped or retained wrong entries: %#v", packs[3].Emojis)
	}
	if FindFaceEntity(packs, 392) == nil || FindFaceEntity(packs, 99999) != nil || !IsSuperFaceID(packs, 392) || IsSuperFaceID(packs, 14) || IsSuperFaceID(packs, 99999) || IsSuperFaceEntry(nil) {
		t.Error("face lookup/classification mismatch")
	}
}

func TestFetchSysFaceRealServiceSingleAndMissingIDs(t *testing.T) {
	t.Run("single face preserves all metadata", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsSysFacesOidbFetchSysFaceRespSchema, wire.Message{"emoji": wire.Message{
			"qSid": "507", "qDes": "/test", "emCode": "400507", "qCid": int32(128522),
			"aniStickerType": int32(1), "aniStickerPackId": int32(4), "aniStickerId": int32(107),
			"url": wire.Message{"baseUrl": ""}, "emojiNameAlias": []string{"test", " Testing "},
			"aniStickerWidth": int32(200), "aniStickerHeight": int32(240),
		}})
		entry := invokeContract(t, FetchSysFace, NewContext(sender), FetchSysFaceParams{FaceID: 507})
		checkContractCall(t, sender, proton.OidbActionsSysFacesOidbFetchSysFaceReqSchema, "OidbSvcTrpcTcp.0x9155_1", 0x9155, 1, false, wire.Message{"qSid": "507"})
		if entry == nil || entry.QSid != "507" || entry.QDes != "/test" || entry.EmCode != "400507" || entry.QCid == nil || *entry.QCid != 128522 || entry.AniStickerType == nil || *entry.AniStickerType != 1 || entry.AniStickerPackID == nil || *entry.AniStickerPackID != 4 || entry.AniStickerID == nil || *entry.AniStickerID != 107 || entry.URL != nil || !reflect.DeepEqual(entry.EmojiNameAlias, []string{"test", " Testing "}) || entry.AniStickerWidth == nil || *entry.AniStickerWidth != 200 || entry.AniStickerHeight == nil || *entry.AniStickerHeight != 240 {
			t.Errorf("entry = %#v", entry)
		}
		if !IsSuperFaceEntry(entry) {
			t.Error("type-1 animated sticker was not classified as super face")
		}
	})

	t.Run("missing emoji is authoritative not-found", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsSysFacesOidbFetchSysFaceRespSchema, wire.Message{})
		entry := invokeContract(t, FetchSysFace, NewContext(sender), FetchSysFaceParams{FaceID: 99999})
		if entry != nil {
			t.Errorf("entry = %#v, want nil", entry)
		}
		checkContractCall(t, sender, proton.OidbActionsSysFacesOidbFetchSysFaceReqSchema, "OidbSvcTrpcTcp.0x9155_1", 0x9155, 1, false, wire.Message{"qSid": "99999"})
	})

	t.Run("present emoji without id is malformed", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsSysFacesOidbFetchSysFaceRespSchema, wire.Message{"emoji": wire.Message{"qDes": "/broken"}})
		_, err := FetchSysFace.Invoke(context.Background(), NewContext(sender), FetchSysFaceParams{FaceID: 507})
		checkContractError(t, err, "missing its id")
	})
}
