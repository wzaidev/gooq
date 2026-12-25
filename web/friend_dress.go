package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

// FriendDressErrorKind identifies the failing stage of a friend-dress lookup.
type FriendDressErrorKind string

const (
	FriendDressNetwork     FriendDressErrorKind = "network"
	FriendDressParse       FriendDressErrorKind = "parse"
	FriendDressStructure   FriendDressErrorKind = "structure"
	FriendDressUINMismatch FriendDressErrorKind = "uin_mismatch"
)

// FriendDressError preserves both a machine-readable stage and the cause.
type FriendDressError struct {
	Kind  FriendDressErrorKind
	Msg   string
	Cause error
}

func (e *FriendDressError) Error() string { return e.Msg }
func (e *FriendDressError) Unwrap() error { return e.Cause }

func dressError(kind FriendDressErrorKind, message string, cause error) *FriendDressError {
	return &FriendDressError{Kind: kind, Msg: message, Cause: cause}
}

// WebFriendDressItem is one resolvable dress item.
type WebFriendDressItem struct {
	AppID      int64   `json:"app_id"`
	Kind       string  `json:"kind"`
	ItemID     int64   `json:"item_id"`
	Name       string  `json:"name"`
	PreviewURL string  `json:"preview_url"`
	VideoURL   string  `json:"video_url"`
	Price      float64 `json:"price"`
}

// WebFriendDress is the target account's currently used dress items.
type WebFriendDress struct {
	TargetUIN string               `json:"target_uin"`
	IsSVIP    bool                 `json:"is_svip"`
	AvatarURL string               `json:"avatar_url"`
	Items     []WebFriendDressItem `json:"items"`
}

var dressKinds = map[int64]string{
	2: "气泡", 4: "挂件", 5: "字体", 15: "名片", 17: "来电", 22: "彩色屏保",
	23: "头像", 47: "头像双击动作", 352: "输入状态",
}

var unresolvableDressApps = map[int64]bool{2: true, 5: true, 23: true}

const dressTraceDetail = "base64-eyJhcHBpZCI6InRvYWlvIiwicGFnZV9pZCI6IjM3IiwiaXRlbV9pZCI6IiIsIml0ZW1fdHlwZSI6%0AIiJ9%0A"
const dressUserAgent = "Mozilla/5.0 (Linux; Android 13; 2109119BC Build/TKQ1.221114.001; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/121.0.6167.71 MQQBrowser/6.2 TBS/047925 Mobile Safari/537.36 V1_AND_SQ_9.2.66_13188_YYB_D QQ/9.2.66.33870 NetType/WIFI WebP/0.3.0 AppId/537339358"

func buildDressURL(origin, targetUIN string) string {
	inner := "https://zb.vip.qq.com/v2/pages/aioDressPage?fromPage=1&targetUin=" + targetUIN +
		"&widgetId=0&fontEffectId=0&bgId=custom&chatId=" + targetUIN +
		"&isGroup=0&traceDetail=" + dressTraceDetail
	params := url.Values{
		"fromPage": {"1"}, "enteranceId": {"aio"}, "url": {inner}, "fontEffectId": {"0"},
		"chatId": {targetUIN}, "widgetId": {"0"}, "targetUin": {targetUIN}, "isGroup": {"0"}, "bgId": {"custom"},
	}
	return endpoint(origin, "/v2/pages/aioDressPage") + "?" + params.Encode() + "&traceDetail=" + dressTraceDetail
}

var asyncDressPattern = regexp.MustCompile(`window\.__INITIAL_ASYNCDATA__\s*=\s*(\{[\s\S]*?\});\(function`)
var funcallImagePattern = regexp.MustCompile(`/(?:web_)?image\.jpg$`)

func parseDressAsyncData(document string) (JSONObject, error) {
	match := asyncDressPattern.FindStringSubmatch(document)
	if len(match) != 2 {
		return nil, dressError(FriendDressParse, "装扮页中未找到 __INITIAL_ASYNCDATA__（未登录态/风控/页面改版）", nil)
	}
	value, err := decodeJSON([]byte(match[1]))
	if err != nil {
		return nil, dressError(FriendDressParse, "__INITIAL_ASYNCDATA__ 不是合法 JSON", err)
	}
	data, ok := object(value)
	if !ok {
		return nil, dressError(FriendDressStructure, "__INITIAL_ASYNCDATA__ 顶层不是对象", nil)
	}
	return data, nil
}

func validateDressData(data JSONObject) error {
	target, ok := data["targetUin"].(string)
	if !ok || target == "" {
		return dressError(FriendDressStructure, "targetUin 缺失或不是非空字符串", nil)
	}
	if value, exists := data["isSvip"]; exists {
		if _, ok := value.(bool); !ok {
			return dressError(FriendDressStructure, "isSvip 不是布尔值", nil)
		}
	}
	if value, exists := data["avatarImage"]; exists {
		if _, ok := value.(string); !ok {
			return dressError(FriendDressStructure, "avatarImage 不是字符串", nil)
		}
	}
	entries, ok := array(data["rawUsingList"])
	if !ok {
		return dressError(FriendDressStructure, "rawUsingList 缺失或不是数组", nil)
	}
	for index, entry := range entries {
		item, ok := object(entry)
		if !ok {
			return dressError(FriendDressStructure, fmt.Sprintf("rawUsingList[%d] 不是对象", index), nil)
		}
		if _, ok := safeInteger(item["appId"]); !ok {
			return dressError(FriendDressStructure, fmt.Sprintf("rawUsingList[%d].appId 缺失或不是数字", index), nil)
		}
		for _, field := range []string{"itemId"} {
			if value, exists := item[field]; exists {
				if _, ok := safeInteger(value); !ok {
					return dressError(FriendDressStructure, fmt.Sprintf("rawUsingList[%d].%s 不是数字", index, field), nil)
				}
			}
		}
		for _, field := range []string{"name", "image"} {
			if value, exists := item[field]; exists {
				if _, ok := value.(string); !ok {
					return dressError(FriendDressStructure, fmt.Sprintf("rawUsingList[%d].%s 不是字符串", index, field), nil)
				}
			}
		}
		if extra, exists := item["extraappinfo"]; exists {
			extraObject, ok := object(extra)
			if !ok {
				return dressError(FriendDressStructure, fmt.Sprintf("rawUsingList[%d].extraappinfo 不是对象", index), nil)
			}
			if info, exists := extraObject["extraInfo"]; exists {
				infoObject, ok := object(info)
				if !ok {
					return dressError(FriendDressStructure, fmt.Sprintf("rawUsingList[%d].extraappinfo.extraInfo 不是对象", index), nil)
				}
				if material, exists := infoObject["immersiveMaterial"]; exists {
					if _, ok := material.(string); !ok {
						return dressError(FriendDressStructure, fmt.Sprintf("rawUsingList[%d].extraappinfo.extraInfo.immersiveMaterial 不是字符串", index), nil)
					}
				}
			}
		}
	}
	return nil
}

func dressVideoURL(item JSONObject, appID, itemID int64) (string, error) {
	if appID == 15 {
		extra, _ := childObject(item, "extraappinfo")
		info, _ := childObject(extra, "extraInfo")
		raw, exists := info["immersiveMaterial"]
		if !exists {
			return "", nil
		}
		text, _ := raw.(string)
		value, err := decodeJSON([]byte(text))
		if err != nil {
			return "", dressError(FriendDressStructure, fmt.Sprintf("装扮 appId=%d itemId=%d 的 immersiveMaterial 不是合法 JSON", appID, itemID), err)
		}
		material, ok := object(value)
		if !ok {
			return "", dressError(FriendDressStructure, fmt.Sprintf("装扮 appId=%d itemId=%d 的 immersiveMaterial 不是对象", appID, itemID), nil)
		}
		video, ok := material["videoUrl"].(string)
		if !ok || video == "" {
			return "", dressError(FriendDressStructure, fmt.Sprintf("装扮 appId=%d itemId=%d 的 immersiveMaterial.videoUrl 缺失或不是非空字符串", appID, itemID), nil)
		}
		return video, nil
	}
	if appID == 17 {
		image, _ := item["image"].(string)
		if funcallImagePattern.MatchString(image) {
			return funcallImagePattern.ReplaceAllString(image, "/media.mp4"), nil
		}
	}
	return "", nil
}

func mapDressItem(item JSONObject) (WebFriendDressItem, error) {
	appID, _ := safeInteger(item["appId"])
	itemID := int64(0)
	if value, exists := item["itemId"]; exists {
		itemID, _ = safeInteger(value)
	}
	kind := dressKinds[appID]
	if kind == "" {
		kind = fmt.Sprintf("appId=%d", appID)
	}
	video, err := dressVideoURL(item, appID, itemID)
	if err != nil {
		return WebFriendDressItem{}, err
	}
	price := float64(0)
	if extra, ok := childObject(item, "extrainfo"); ok {
		if value, exists := extra["price"]; exists {
			if number, ok := value.(json.Number); ok {
				parsed, err := number.Float64()
				if err != nil {
					return WebFriendDressItem{}, dressError(FriendDressStructure, "装扮价格不是数字", err)
				}
				price = parsed
			}
		}
	}
	name, _ := item["name"].(string)
	image, _ := item["image"].(string)
	return WebFriendDressItem{AppID: appID, Kind: kind, ItemID: itemID, Name: name, PreviewURL: image, VideoURL: video, Price: price}, nil
}

// GetFriendDress queries the mobile aio dress page without executing its SSR
// JavaScript. Only app types whose server values are meaningful are returned.
func (c *Client) GetFriendDress(ctx context.Context, targetUIN string) (*WebFriendDress, error) {
	if targetUIN == "" {
		return nil, errors.New("target uin is required")
	}
	cookies, err := c.getCookies(ctx, "vip.qq.com")
	if err != nil {
		return nil, dressError(FriendDressNetwork, "装扮页请求失败: "+err.Error(), err)
	}
	headers := cookieHeader(cookies)
	headers.Set("User-Agent", dressUserAgent)
	headers.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	headers.Set("Accept-Language", "zh-CN,zh;q=0.9")
	document, err := c.text(ctx, http.MethodGet, buildDressURL(c.endpoints.VIP, targetUIN), nil, headers, requestOptions{timeout: 10 * time.Second, maxBytes: 2 * 1024 * 1024})
	if err != nil {
		return nil, dressError(FriendDressNetwork, "装扮页请求失败: "+err.Error(), err)
	}
	data, err := parseDressAsyncData(document)
	if err != nil {
		return nil, err
	}
	if err := validateDressData(data); err != nil {
		return nil, err
	}
	actualUIN := data["targetUin"].(string)
	if actualUIN != targetUIN {
		return nil, dressError(FriendDressUINMismatch, fmt.Sprintf("装扮页返回账号 %s 与请求账号 %s 不一致", actualUIN, targetUIN), nil)
	}
	entries, _ := array(data["rawUsingList"])
	items := make([]WebFriendDressItem, 0, len(entries))
	for _, entry := range entries {
		raw, _ := object(entry)
		appID, _ := safeInteger(raw["appId"])
		if unresolvableDressApps[appID] {
			continue
		}
		item, err := mapDressItem(raw)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	isSVIP, _ := data["isSvip"].(bool)
	avatar, _ := data["avatarImage"].(string)
	return &WebFriendDress{TargetUIN: actualUIN, IsSVIP: isSVIP, AvatarURL: avatar, Items: items}, nil
}

var _ error = (*FriendDressError)(nil)
