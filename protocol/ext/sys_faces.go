package ext

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type SysFaceEntry struct {
	QSid             string
	QDes             string
	EmCode           string
	QCid             *int32
	AniStickerType   *int32
	AniStickerPackID *int32
	AniStickerID     *int32
	URL              *string
	EmojiNameAlias   []string
	AniStickerWidth  *int32
	AniStickerHeight *int32
}

type SysFacePackEntry struct {
	PackName string
	Emojis   []SysFaceEntry
}

func optionalInt32(message wire.Message, key string) *int32 {
	if !Has(message, key) {
		return nil
	}
	value := int32(Int64(message, key))
	return &value
}

func emojiToEntry(emoji wire.Message, source string, packIndex, faceIndex int) (*SysFaceEntry, error) {
	qsid := String(emoji, "qSid")
	if qsid == "" {
		var wireTypes []string
		for _, field := range wire.Unknown(emoji) {
			if field.Number == 1 {
				wireTypes = append(wireTypes, strconv.Itoa(field.Wire))
			}
		}
		if len(wireTypes) > 0 {
			return nil, fmt.Errorf("system face id uses unsupported wire encoding at source %s, pack %d, face %d: wireTypes=%s", source, packIndex, faceIndex, strings.Join(wireTypes, ","))
		}
		// SnowLuma logs and skips catalog entries without an ID.
		return nil, nil
	}
	entry := &SysFaceEntry{
		QSid: qsid, QDes: String(emoji, "qDes"), EmCode: String(emoji, "emCode"),
		QCid: optionalInt32(emoji, "qCid"), AniStickerType: optionalInt32(emoji, "aniStickerType"),
		AniStickerPackID: optionalInt32(emoji, "aniStickerPackId"), AniStickerID: optionalInt32(emoji, "aniStickerId"),
		EmojiNameAlias: Strings(emoji, "emojiNameAlias"), AniStickerWidth: optionalInt32(emoji, "aniStickerWidth"),
		AniStickerHeight: optionalInt32(emoji, "aniStickerHeight"),
	}
	if url := Message(emoji, "url"); Has(url, "baseUrl") {
		value := String(url, "baseUrl")
		entry.URL = &value
	}
	if entry.EmojiNameAlias == nil {
		entry.EmojiNameAlias = []string{}
	}
	return entry, nil
}

func appendFacePanel(packs []SysFacePackEntry, content wire.Message, source string) ([]SysFacePackEntry, error) {
	for _, list := range Messages(content, "emojiList") {
		packIndex := len(packs)
		pack := SysFacePackEntry{PackName: String(list, "emojiPackName"), Emojis: []SysFaceEntry{}}
		if pack.PackName == "" && source == "magic" {
			pack.PackName = "MagicFace"
		}
		for faceIndex, emoji := range Messages(list, "emojiDetail") {
			entry, err := emojiToEntry(emoji, source, packIndex, faceIndex)
			if err != nil {
				return nil, err
			}
			if entry != nil {
				pack.Emojis = append(pack.Emojis, *entry)
			}
		}
		packs = append(packs, pack)
	}
	return packs, nil
}

var FetchSysFaces = NewExtensionService(NewOidbCallSpec(0x9154, 1,
	proton.OidbActionsSysFacesOidbFetchSysFacesReqSchema, proton.OidbActionsSysFacesOidbFetchSysFacesRespSchema,
	func(_ context.Context, _ *Context, _ NoInput) (wire.Message, error) {
		return wire.Message{"field1": int32(0), "field2": int32(7), "field3": int32(0)}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) ([]SysFacePackEntry, error) {
		packs := []SysFacePackEntry{}
		var err error
		for _, panel := range []struct {
			source string
			body   wire.Message
		}{{"common", Message(body, "commonFace")}, {"special-big", Message(body, "specialBigFace")}, {"magic", Message(body, "specialMagicFace")}} {
			packs, err = appendFacePanel(packs, panel.body, panel.source)
			if err != nil {
				return nil, err
			}
		}
		return packs, nil
	}))

type FetchSysFaceParams struct{ FaceID int }

var FetchSysFace = NewExtensionService(NewOidbCallSpec(0x9155, 1,
	proton.OidbActionsSysFacesOidbFetchSysFaceReqSchema, proton.OidbActionsSysFacesOidbFetchSysFaceRespSchema,
	func(_ context.Context, _ *Context, p FetchSysFaceParams) (wire.Message, error) {
		return wire.Message{"qSid": strconv.Itoa(p.FaceID)}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (*SysFaceEntry, error) {
		emoji := Message(body, "emoji")
		if emoji == nil {
			return nil, nil
		}
		entry, err := emojiToEntry(emoji, "single", 0, 0)
		if err != nil {
			return nil, err
		}
		if entry == nil {
			return nil, fmt.Errorf("system face lookup response is missing its id")
		}
		return entry, nil
	}))

func FindFaceEntity(packs []SysFacePackEntry, faceID int) *SysFaceEntry {
	id := strconv.Itoa(faceID)
	for i := range packs {
		for j := range packs[i].Emojis {
			if packs[i].Emojis[j].QSid == id {
				return &packs[i].Emojis[j]
			}
		}
	}
	return nil
}

func IsSuperFaceEntry(entry *SysFaceEntry) bool {
	return entry != nil && entry.AniStickerType != nil && *entry.AniStickerType > 0
}

func IsSuperFaceID(packs []SysFacePackEntry, faceID int) bool {
	return IsSuperFaceEntry(FindFaceEntity(packs, faceID))
}
