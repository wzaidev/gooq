package ext

import (
	"context"
	"encoding/binary"
	"fmt"
	"sort"
	"time"

	"github.com/wzaidev/gooq/wire"
)

// This file ports Acidify 2.0 capabilities that are absent from the original
// SnowLuma-derived extension set. Wire schemas follow upstream Kotlin proto
// declarations. Existing gooq service names remain intact.

type FriendCategory struct {
	ID     uint32 `json:"id"`
	Name   string `json:"name"`
	SortID uint32 `json:"sort_id"`
}

var (
	pullFriendCategoriesRespSchema = wire.NewSchema("PullFriendCategoriesResp",
		wire.MRL("categories", 1, func() *wire.Schema { return friendCategorySchema }),
	)
	friendCategorySchema = wire.NewSchema("FriendCategory",
		wire.F("id", 1, wire.Uint64),
		wire.F("name", 2, wire.String),
		wire.F("sortId", 3, wire.Uint64),
	)
	addFriendCategoryReqSchema = wire.NewSchema("AddFriendCategoryReq",
		wire.F("name", 1, wire.String),
		wire.F("sortId", 2, wire.Uint64),
	)
	addFriendCategoryRespSchema = wire.NewSchema("AddFriendCategoryResp",
		wire.ML("groupInfo", 1, func() *wire.Schema { return friendCategorySchema }),
	)
	deleteFriendCategoryReqSchema = wire.NewSchema("DeleteFriendCategoryReq",
		wire.F("id", 1, wire.Uint64),
	)
	updateFriendCategoriesItemSchema = wire.NewSchema("UpdateFriendCategoryItem",
		wire.F("id", 1, wire.Uint64),
		wire.F("name", 2, wire.String),
		wire.F("sortId", 3, wire.Uint64),
	)
	updateFriendCategoriesReqSchema = wire.NewSchema("UpdateFriendCategoriesReq",
		wire.MRL("items", 1, func() *wire.Schema { return updateFriendCategoriesItemSchema }),
	)
	setFriendCategoryV2ReqSchema = wire.NewSchema("SetFriendCategoryReq",
		wire.F("targetUid", 1, wire.String),
		wire.F("categoryId", 2, wire.Uint32),
	)
	setFriendDoNotDisturbReqSchema = wire.NewSchema("SetFriendDoNotDisturbReq",
		wire.F("domain", 1, wire.Uint32),
		wire.ML("info", 2, func() *wire.Schema { return setFriendDNDInfoSchema }),
		wire.F("type", 3, wire.Uint32),
	)
	setFriendDNDInfoSchema = wire.NewSchema("SetFriendDoNotDisturbInfo",
		wire.F("friendUid", 1, wire.String),
		wire.ML("field400", 400, func() *wire.Schema { return setFriendDNDField400Schema }),
	)
	setFriendDNDField400Schema = wire.NewSchema("SetFriendDoNotDisturbField400",
		wire.F("field1", 1, wire.Uint32),
		wire.F("value", 2, wire.Bytes),
	)
	fetchPtloginCipherReqSchema  = wire.NewSchema("FetchPtloginCipherReq", wire.F("flag", 1, wire.Uint32))
	fetchPtloginCipherRespSchema = wire.NewSchema("FetchPtloginCipherResp",
		wire.F("flag", 1, wire.Uint32),
		wire.F("aesKey", 9, wire.Bytes),
		wire.F("cipherTicket", 10, wire.Bytes),
	)
)

var FetchFriendCategories = NewExtensionService(NewOidbCallSpec(0x1121, 1,
	pullFriendCategoriesRespSchema, pullFriendCategoriesRespSchema,
	func(_ context.Context, _ *Context, _ NoInput) (wire.Message, error) { return wire.Message{}, nil },
	func(_ context.Context, _ *Context, body wire.Message) ([]FriendCategory, error) {
		categories := make([]FriendCategory, 0, len(Messages(body, "categories")))
		for _, raw := range Messages(body, "categories") {
			categories = append(categories, FriendCategory{ID: Uint32(raw, "id"), Name: String(raw, "name"), SortID: Uint32(raw, "sortId")})
		}
		sort.SliceStable(categories, func(i, j int) bool { return categories[i].SortID < categories[j].SortID })
		return categories, nil
	}))

type CreateFriendCategoryParams struct {
	Name   string
	SortID uint32
}

var CreateFriendCategory = NewExtensionService(NewOidbCallSpec(0x1124, 1,
	addFriendCategoryReqSchema, addFriendCategoryRespSchema,
	func(_ context.Context, _ *Context, p CreateFriendCategoryParams) (wire.Message, error) {
		if p.Name == "" {
			return nil, fmt.Errorf("friend category name is required")
		}
		return wire.Message{"name": p.Name, "sortId": uint64(p.SortID)}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (FriendCategory, error) {
		info := Message(body, "groupInfo")
		if info == nil {
			return FriendCategory{}, fmt.Errorf("missing groupInfo in 0x1124_1 response")
		}
		return FriendCategory{ID: Uint32(info, "id"), Name: String(info, "name"), SortID: Uint32(info, "sortId")}, nil
	}))

type DeleteFriendCategoryParams struct{ CategoryID uint32 }

var DeleteFriendCategory = NewExtensionService(NewOidbCallSpec(0x1125, 1,
	deleteFriendCategoryReqSchema, wire.NewSchema("Empty"),
	func(_ context.Context, _ *Context, p DeleteFriendCategoryParams) (wire.Message, error) {
		return wire.Message{"id": uint64(p.CategoryID)}, nil
	}, IgnoreBody[*Context]))

type UpdateFriendCategoryItem struct {
	ID     uint32
	Name   *string
	SortID *uint32
}
type UpdateFriendCategoriesParams struct{ Items []UpdateFriendCategoryItem }

var UpdateFriendCategories = NewExtensionService(NewOidbCallSpec(0x1126, 1,
	updateFriendCategoriesReqSchema, wire.NewSchema("Empty"),
	func(_ context.Context, _ *Context, p UpdateFriendCategoriesParams) (wire.Message, error) {
		if len(p.Items) == 0 {
			return nil, fmt.Errorf("friend category update list is empty")
		}
		items := make([]wire.Message, 0, len(p.Items))
		for _, item := range p.Items {
			entry := wire.Message{"id": uint64(item.ID)}
			if item.Name != nil {
				if *item.Name == "" {
					return nil, fmt.Errorf("friend category name must not be empty")
				}
				entry["name"] = *item.Name
			}
			if item.SortID != nil {
				entry["sortId"] = uint64(*item.SortID)
			}
			items = append(items, entry)
		}
		return wire.Message{"items": items}, nil
	}, IgnoreBody[*Context]))

type SetFriendCategoryParams struct {
	TargetUID  string
	CategoryID uint32
}

var SetFriendCategory = NewExtensionService(NewOidbCallSpec(0x10eb, 1,
	setFriendCategoryV2ReqSchema, wire.NewSchema("Empty"),
	func(_ context.Context, _ *Context, p SetFriendCategoryParams) (wire.Message, error) {
		if p.TargetUID == "" {
			return nil, fmt.Errorf("target uid is required")
		}
		return wire.Message{"targetUid": p.TargetUID, "categoryId": p.CategoryID}, nil
	}, IgnoreBody[*Context]))

type SetFriendDoNotDisturbParams struct {
	FriendUID       string
	IsDoNotDisturb  bool
	TimestampMillis int64 // zero uses current time
}

var SetFriendDoNotDisturb = NewExtensionService(NewOidbCallSpec(0x5d6, 19,
	setFriendDoNotDisturbReqSchema, wire.NewSchema("Empty"),
	func(_ context.Context, _ *Context, p SetFriendDoNotDisturbParams) (wire.Message, error) {
		if p.FriendUID == "" {
			return nil, fmt.Errorf("friend uid is required")
		}
		field400 := wire.Message{"field1": uint32(13579)}
		if p.IsDoNotDisturb {
			timestamp := p.TimestampMillis
			if timestamp == 0 {
				timestamp = time.Now().UnixMilli()
			}
			value := make([]byte, 8)
			binary.BigEndian.PutUint32(value[0:4], uint32(timestamp/1000))
			binary.BigEndian.PutUint32(value[4:8], 0xffffffff)
			field400["value"] = value
		}
		return wire.Message{"domain": uint32(0), "type": uint32(1), "info": wire.Message{"friendUid": p.FriendUID, "field400": field400}}, nil
	}, IgnoreBody[*Context]))

type PtloginCipher struct {
	AESKey       []byte
	CipherTicket []byte
}

var FetchPtloginCipher = NewExtensionService(NewOidbCallSpec(0x773, 0,
	fetchPtloginCipherReqSchema, fetchPtloginCipherRespSchema,
	func(_ context.Context, _ *Context, _ NoInput) (wire.Message, error) {
		return wire.Message{"flag": uint32(255)}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (PtloginCipher, error) {
		return PtloginCipher{AESKey: Bytes(body, "aesKey"), CipherTicket: Bytes(body, "cipherTicket")}, nil
	}))

const MarketEmoticonCommand = "BQMallSvc.TabOpReq"

type MarketFaceTabType uint32

const (
	MarketFaceTabNormal MarketFaceTabType = 1
	MarketFaceTabMagic  MarketFaceTabType = 2
	MarketFaceTabSmall  MarketFaceTabType = 3
)

type MarketFacePackage struct {
	EmojiPackageID uint32
	Name           string
	ExpireTime     uint32
	Flags          int32
	WordingID      int32
	TabType        MarketFaceTabType
	IsHide         bool
}

type FetchMarketFacePackagesParams struct {
	TimeStamp   uint32
	SegmentFlag int32
	BusinessID  uint32
	PlatformID  uint32
	AppVersion  string
}

type FetchMarketFacePackagesResult struct {
	TimeStamp   uint32
	SegmentFlag int32
	Packages    []MarketFacePackage
}

type FetchMarketFaceKeysParams struct {
	EmojiPackageID uint32
	EmojiIDs       []string
	BusinessID     uint32
	PlatformID     uint32
	AppVersion     string
}

func marketPlatformID(name string) uint32 {
	switch name {
	case "android", "":
		return 109
	case "ios", "mac", "macos":
		return 110
	case "windows":
		return 1024
	case "linux":
		return 1031
	default:
		return 109
	}
}

var (
	marketTabReqSchema = wire.NewSchema("MarketEmoticonFetchTabReq",
		wire.F("timeStamp", 1, wire.Uint32),
		wire.F("segmentFlag", 2, wire.Int32),
	)
	marketKeyReqSchema = wire.NewSchema("MarketEmoticonFetchKeyReq",
		wire.F("tabId", 1, wire.Uint32),
		wire.R("ids", 2, wire.Bytes),
		wire.R("strIds", 3, wire.String),
	)
	marketRequestSchema = wire.NewSchema("MarketEmoticonRequest",
		wire.F("subCmd", 1, wire.Uint32),
		wire.F("uin", 2, wire.Uint64),
		wire.ML("fetchTabReq", 4, func() *wire.Schema { return marketTabReqSchema }),
		wire.ML("fetchKeyReq", 5, func() *wire.Schema { return marketKeyReqSchema }),
		wire.F("platId", 6, wire.Uint32),
		wire.F("appVersion", 7, wire.String),
		wire.F("businessId", 20, wire.Uint32),
	)
	marketTabInfoSchema = wire.NewSchema("MarketEmoticonTabInfo",
		wire.F("tabId", 1, wire.Uint32),
		wire.F("expireTime", 2, wire.Fixed32),
		wire.F("flags", 3, wire.Int32),
		wire.F("wordingId", 4, wire.Int32),
		wire.F("tabType", 5, wire.Int32),
		wire.F("tabName", 6, wire.String),
	)
	marketNewTabInfoSchema = wire.NewSchema("MarketEmoticonNewTabInfo",
		wire.F("tabId", 1, wire.Uint32),
		wire.F("expireTime", 2, wire.Fixed32),
		wire.F("flags", 3, wire.Int32),
		wire.F("wordingId", 4, wire.Int32),
		wire.F("tabType", 5, wire.Int32),
		wire.F("tabName", 6, wire.String),
		wire.F("isHide", 7, wire.Bool),
	)
	marketFetchTabRspSchema = wire.NewSchema("MarketEmoticonFetchTabRsp",
		wire.F("timeStamp", 1, wire.Fixed32),
		wire.F("segmentFlag", 2, wire.Int32),
		wire.MRL("ordinaryTabs", 3, func() *wire.Schema { return marketTabInfoSchema }),
		wire.MRL("magicTabs", 4, func() *wire.Schema { return marketTabInfoSchema }),
		wire.MRL("smallTabs", 5, func() *wire.Schema { return marketTabInfoSchema }),
		wire.R("tabIds", 6, wire.Uint32),
		wire.MRL("emojiNewTabs", 7, func() *wire.Schema { return marketNewTabInfoSchema }),
	)
	marketFetchKeyRspSchema = wire.NewSchema("MarketEmoticonFetchKeyRsp",
		wire.R("keys", 1, wire.String),
	)
	marketResponseSchema = wire.NewSchema("MarketEmoticonResponse",
		wire.F("subCmd", 1, wire.Uint32),
		wire.F("result", 2, wire.Int32),
		wire.ML("fetchTabRsp", 4, func() *wire.Schema { return marketFetchTabRspSchema }),
		wire.ML("fetchKeyRsp", 5, func() *wire.Schema { return marketFetchKeyRspSchema }),
		wire.F("businessId", 20, wire.Uint32),
	)
)

func marketSend(ctx context.Context, deps *Context, request []byte, timeout ...time.Duration) (wire.Message, error) {
	result, err := deps.SendRawPacket(ctx, MarketEmoticonCommand, request, timeout...)
	if err != nil {
		return nil, err
	}
	if !result.Success || !result.GotResponse || result.ResponseData == nil {
		return nil, fmt.Errorf("market emoticon request failed: %s", result.ErrorMessage)
	}
	response, err := wire.Unmarshal(marketResponseSchema, result.ResponseData)
	if err != nil {
		return nil, err
	}
	if code := int32Value(response, "result"); code != 0 {
		return nil, fmt.Errorf("market emoticon error: %d", code)
	}
	return response, nil
}

func int32Value(message wire.Message, key string) int32 {
	if value, ok := message[key].(int32); ok {
		return value
	}
	if value, ok := message[key].(uint32); ok {
		return int32(value)
	}
	if value, ok := message[key].(int64); ok {
		return int32(value)
	}
	if value, ok := message[key].(uint64); ok {
		return int32(value)
	}
	return 0
}

func marketTabToPackage(tab wire.Message, defaultType MarketFaceTabType, isNew bool) MarketFacePackage {
	tabType := int32Value(tab, "tabType")
	resolved := defaultType
	if tabType != 0 {
		switch MarketFaceTabType(tabType) {
		case MarketFaceTabNormal:
			resolved = MarketFaceTabNormal
		case MarketFaceTabMagic:
			resolved = MarketFaceTabMagic
		case MarketFaceTabSmall:
			resolved = MarketFaceTabSmall
		default:
			resolved = MarketFaceTabType(tabType)
		}
	}
	hide, _ := tab["isHide"].(bool)
	return MarketFacePackage{
		EmojiPackageID: Uint32(tab, "tabId"), Name: String(tab, "tabName"),
		ExpireTime: Uint32(tab, "expireTime"), Flags: int32Value(tab, "flags"),
		WordingID: int32Value(tab, "wordingId"), TabType: resolved, IsHide: isNew && hide,
	}
}

func FetchMarketFacePackages(ctx context.Context, deps *Context, p FetchMarketFacePackagesParams, timeout ...time.Duration) (FetchMarketFacePackagesResult, error) {
	uin, err := deps.SelfUIN()
	if err != nil {
		return FetchMarketFacePackagesResult{}, err
	}
	platform := p.PlatformID
	if platform == 0 {
		platform = marketPlatformID("linux")
	}
	request, err := wire.Marshal(marketRequestSchema, wire.Message{
		"subCmd": uint32(2), "uin": uin,
		"fetchTabReq": wire.Message{"timeStamp": p.TimeStamp, "segmentFlag": p.SegmentFlag},
		"platId":      platform, "appVersion": p.AppVersion, "businessId": p.BusinessID,
	})
	if err != nil {
		return FetchMarketFacePackagesResult{}, err
	}
	response, err := marketSend(ctx, deps, request, timeout...)
	if err != nil {
		return FetchMarketFacePackagesResult{}, err
	}
	tabRsp := Message(response, "fetchTabRsp")
	result := FetchMarketFacePackagesResult{TimeStamp: Uint32(tabRsp, "timeStamp"), SegmentFlag: int32Value(tabRsp, "segmentFlag")}
	if tabs := Messages(tabRsp, "emojiNewTabs"); len(tabs) > 0 {
		for _, tab := range tabs {
			result.Packages = append(result.Packages, marketTabToPackage(tab, 0, true))
		}
		return result, nil
	}
	for _, group := range []struct {
		key  string
		kind MarketFaceTabType
	}{{"ordinaryTabs", MarketFaceTabNormal}, {"magicTabs", MarketFaceTabMagic}, {"smallTabs", MarketFaceTabSmall}} {
		for _, tab := range Messages(tabRsp, group.key) {
			result.Packages = append(result.Packages, marketTabToPackage(tab, group.kind, false))
		}
	}
	return result, nil
}

func FetchMarketFaceKeys(ctx context.Context, deps *Context, p FetchMarketFaceKeysParams, timeout ...time.Duration) ([]string, error) {
	uin, err := deps.SelfUIN()
	if err != nil {
		return nil, err
	}
	platform := p.PlatformID
	if platform == 0 {
		platform = marketPlatformID("linux")
	}
	request, err := wire.Marshal(marketRequestSchema, wire.Message{
		"subCmd": uint32(3), "uin": uin,
		"fetchKeyReq": wire.Message{"tabId": p.EmojiPackageID, "strIds": p.EmojiIDs},
		"platId":      platform, "appVersion": p.AppVersion, "businessId": p.BusinessID,
	})
	if err != nil {
		return nil, err
	}
	response, err := marketSend(ctx, deps, request, timeout...)
	if err != nil {
		return nil, err
	}
	raw := Strings(Message(response, "fetchKeyRsp"), "keys")
	return append([]string(nil), raw...), nil
}

func init() {
	DefaultRegistry.MustRegister("friend-v2", "fetch-friend-categories", FetchFriendCategories)
	DefaultRegistry.MustRegister("friend-v2", "create-friend-category", CreateFriendCategory)
	DefaultRegistry.MustRegister("friend-v2", "delete-friend-category", DeleteFriendCategory)
	DefaultRegistry.MustRegister("friend-v2", "update-friend-categories", UpdateFriendCategories)
	DefaultRegistry.MustRegister("friend-v2", "set-friend-do-not-disturb", SetFriendDoNotDisturb)
	DefaultRegistry.MustRegister("web", "fetch-ptlogin-cipher", FetchPtloginCipher)
}
