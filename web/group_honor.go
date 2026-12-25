package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

// WebHonorItem is one normalized group honor entry.
type WebHonorItem struct {
	UserID      any    `json:"user_id"`
	Nickname    string `json:"nickname"`
	Avatar      string `json:"avatar"`
	Description string `json:"description"`
}

var honorStatePattern = regexp.MustCompile(`window\.__INITIAL_STATE__=(.*?);`)

// GetHonorList reads honor types used by QQ (1=talkative, 2=performer,
// 3=legend, 6=emotion). SnowLuma converts transport and HTML/JSON/mapping
// failures to an empty list. Go cancellation remains an error so callers do not
// mistake an aborted operation for a successful empty response.
func (c *Client) GetHonorList(ctx context.Context, groupCode string, honorType int) ([]WebHonorItem, error) {
	cookies, err := c.getCookies(ctx, "qun.qq.com")
	if err != nil {
		return nil, err
	}
	items, err := c.getHonorList(ctx, cookies, groupCode, honorType)
	if err == nil {
		return items, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return []WebHonorItem{}, ctxErr
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return []WebHonorItem{}, err
	}
	return []WebHonorItem{}, nil
}

func (c *Client) getHonorList(ctx context.Context, cookies map[string]string, groupCode string, honorType int) ([]WebHonorItem, error) {
	query := url.Values{"gc": {groupCode}, "type": {strconv.Itoa(honorType)}}
	text, err := c.text(ctx, http.MethodGet, withQuery(endpoint(c.endpoints.Qun, "/interactive/honorlist"), query), nil, cookieHeader(cookies), requestOptions{})
	if err != nil {
		return nil, fmt.Errorf("获取群 %s 类型 %d 的荣誉信息失败: %w", groupCode, honorType, err)
	}
	match := honorStatePattern.FindStringSubmatch(text)
	if len(match) != 2 {
		return nil, fmt.Errorf("获取群 %s 类型 %d 的荣誉信息失败: window.__INITIAL_STATE__ is missing", groupCode, honorType)
	}
	value, err := decodeJSON([]byte(match[1]))
	if err != nil {
		return nil, fmt.Errorf("获取群 %s 类型 %d 的荣誉信息失败: %w", groupCode, honorType, err)
	}
	state, ok := object(value)
	if !ok {
		return nil, errors.New("group honor initial state must be an object")
	}
	key := "actorList"
	if honorType == 1 {
		key = "talkativeList"
	}
	if state[key] == nil {
		return []WebHonorItem{}, nil
	}
	entries, ok := array(state[key])
	if !ok {
		return nil, fmt.Errorf("group honor %s must be an array", key)
	}
	items := make([]WebHonorItem, 0, len(entries))
	for index, entry := range entries {
		raw, ok := object(entry)
		if !ok {
			return nil, fmt.Errorf("group honor %s[%d] must be an object", key, index)
		}
		item := WebHonorItem{UserID: nil}
		if uin, exists := raw["uin"]; exists {
			switch uin.(type) {
			case string, json.Number:
				item.UserID = uin
			default:
				return nil, fmt.Errorf("group honor %s[%d].uin must be a string or number", key, index)
			}
		}
		item.Nickname, _ = raw["name"].(string)
		item.Avatar, _ = raw["avatar"].(string)
		item.Description, _ = raw["desc"].(string)
		items = append(items, item)
	}
	return items, nil
}
