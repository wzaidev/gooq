package systemservice

import (
	"bytes"
	"encoding/json"
	"fmt"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const CommandFetchCustomFace = "Faceroam.OpReq"

// BotFaceDetail is Acidify's public face-entry model.
type BotFaceDetail struct {
	QSid             string   `json:"qSid"`
	QDes             string   `json:"qDes"`
	EmCode           string   `json:"emCode"`
	QCid             int32    `json:"qCid"`
	AniStickerType   int32    `json:"aniStickerType"`
	AniStickerPackId int32    `json:"aniStickerPackId"`
	AniStickerId     int32    `json:"aniStickerId"`
	BaseUrl          string   `json:"baseUrl"`
	AdvUrl           string   `json:"advUrl"`
	EmojiNameAlias   []string `json:"emojiNameAlias"`
	AniStickerWidth  int32    `json:"aniStickerWidth"`
	AniStickerHeight int32    `json:"aniStickerHeight"`
}

// UnmarshalJSON matches BotFaceDetail's lower-camel, required, non-null Kotlin
// serialization contract. Exact-key lookup prevents case-insensitive aliases.
func (d *BotFaceDetail) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields == nil {
		return fmt.Errorf("system: BotFaceDetail must be a JSON object")
	}
	qSid, err := requiredFaceDetailField[string](fields, "qSid")
	if err != nil {
		return err
	}
	qDes, err := requiredFaceDetailField[string](fields, "qDes")
	if err != nil {
		return err
	}
	emCode, err := requiredFaceDetailField[string](fields, "emCode")
	if err != nil {
		return err
	}
	qCid, err := requiredFaceDetailField[int32](fields, "qCid")
	if err != nil {
		return err
	}
	aniStickerType, err := requiredFaceDetailField[int32](fields, "aniStickerType")
	if err != nil {
		return err
	}
	aniStickerPackID, err := requiredFaceDetailField[int32](fields, "aniStickerPackId")
	if err != nil {
		return err
	}
	aniStickerID, err := requiredFaceDetailField[int32](fields, "aniStickerId")
	if err != nil {
		return err
	}
	baseURL, err := requiredFaceDetailField[string](fields, "baseUrl")
	if err != nil {
		return err
	}
	advURL, err := requiredFaceDetailField[string](fields, "advUrl")
	if err != nil {
		return err
	}
	emojiNameAlias, err := requiredFaceDetailField[[]string](fields, "emojiNameAlias")
	if err != nil {
		return err
	}
	aniStickerWidth, err := requiredFaceDetailField[int32](fields, "aniStickerWidth")
	if err != nil {
		return err
	}
	aniStickerHeight, err := requiredFaceDetailField[int32](fields, "aniStickerHeight")
	if err != nil {
		return err
	}
	*d = BotFaceDetail{
		QSid: qSid, QDes: qDes, EmCode: emCode, QCid: qCid,
		AniStickerType: aniStickerType, AniStickerPackId: aniStickerPackID, AniStickerId: aniStickerID,
		BaseUrl: baseURL, AdvUrl: advURL, EmojiNameAlias: emojiNameAlias,
		AniStickerWidth: aniStickerWidth, AniStickerHeight: aniStickerHeight,
	}
	return nil
}

func requiredFaceDetailField[T any](fields map[string]json.RawMessage, name string) (T, error) {
	var zero T
	raw, ok := fields[name]
	if !ok {
		return zero, fmt.Errorf("system: BotFaceDetail is missing %q", name)
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return zero, fmt.Errorf("system: BotFaceDetail field %q must not be null", name)
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return zero, fmt.Errorf("system: decode BotFaceDetail field %q: %w", name, err)
	}
	return value, nil
}

// FetchFaceDetails fetches common, special-big, and special-magic faces, in
// that order, flattening each common/big emoji pack just like Acidify.
var FetchFaceDetails = service.NewOIDBService(0x9154, 1, false, func(service.NoInput) ([]byte, error) {
	return wire.Marshal(acidifyschemas.OidbFetchFaceDetailsReqSchema, wire.Message{
		"field1": int32(0),
		"field2": int32(7),
		"field3": "0",
	})
}, parseFetchFaceDetails)

func parseFetchFaceDetails(payload []byte) ([]BotFaceDetail, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbFetchFaceDetailsRespSchema, payload)
	if err != nil {
		return nil, err
	}
	details := make([]BotFaceDetail, 0)
	for _, contentName := range []string{"commonFace", "specialBigFace"} {
		content := childMessage(response, contentName)
		for _, pack := range childMessages(content, "emojiList") {
			for _, emoji := range childMessages(pack, "emojiDetail") {
				details = append(details, parseFaceDetail(emoji))
			}
		}
	}
	magicContent := childMessage(response, "specialMagicFace")
	magicList := childMessage(magicContent, "field1")
	for _, emoji := range childMessages(magicList, "emojiList") {
		details = append(details, parseFaceDetail(emoji))
	}
	return details, nil
}

func parseFaceDetail(emoji wire.Message) BotFaceDetail {
	url := childMessage(emoji, "url")
	qSid, _ := emoji["qSid"].(string)
	qDes, _ := emoji["qDes"].(string)
	emCode, _ := emoji["emCode"].(string)
	qCid, _ := emoji["qCid"].(int32)
	aniStickerType, _ := emoji["aniStickerType"].(int32)
	aniStickerPackID, _ := emoji["aniStickerPackId"].(int32)
	aniStickerID, _ := emoji["aniStickerId"].(int32)
	baseURL, _ := url["baseUrl"].(string)
	advURL, _ := url["advUrl"].(string)
	width, _ := emoji["aniStickerWidth"].(int32)
	height, _ := emoji["aniStickerHeight"].(int32)
	return BotFaceDetail{
		QSid:             qSid,
		QDes:             qDes,
		EmCode:           emCode,
		QCid:             qCid,
		AniStickerType:   aniStickerType,
		AniStickerPackId: aniStickerPackID,
		AniStickerId:     aniStickerID,
		BaseUrl:          baseURL,
		AdvUrl:           advURL,
		EmojiNameAlias:   stringValues(emoji, "emojiNameAlias"),
		AniStickerWidth:  width,
		AniStickerHeight: height,
	}
}

// FetchCustomFace constructs the custom-face roaming request for selfUin.
func FetchCustomFace(selfUin int64) *service.FuncService[service.NoInput, []string] {
	return service.NewService(CommandFetchCustomFace, func(service.NoInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.MiscFaceRoamRequestSchema, wire.Message{
			"comm": wire.Message{
				"imPlat":    int32(1),
				"osVersion": "",
				"qVersion":  "",
			},
			"selfUin": selfUin,
			"subCmd":  int32(1),
			"field6":  int32(1),
		})
	}, func(payload []byte) ([]string, error) {
		response, err := wire.Unmarshal(acidifyschemas.MiscFaceRoamResponseSchema, payload)
		if err != nil {
			return nil, err
		}
		retCode, _ := response["retCode"].(int32)
		errMsg, _ := response["errMsg"].(string)
		if err := service.CheckRetCode("FetchCustomFace", retCode, errMsg); err != nil {
			return nil, err
		}
		userInfo := childMessage(response, "userInfo")
		bid, _ := userInfo["bid"].(string)
		fileNames := stringValues(userInfo, "fileName")
		urls := make([]string, 0, len(fileNames))
		for _, fileName := range fileNames {
			urls = append(urls, fmt.Sprintf("https://p.qpic.cn/%s/%d/%s/0", bid, selfUin, fileName))
		}
		return urls, nil
	})
}
