package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// QzoneFeed is one normalized legacy friend-feed entry.
type QzoneFeed struct {
	UIN      int64  `json:"uin"`
	Nickname string `json:"nickname"`
	Time     int64  `json:"time"`
	AppID    int64  `json:"appid"`
	Key      string `json:"key"`
	HTML     string `json:"html"`
	QzoneFeedContent
}

// QzoneFeedsPage is one friend-feed page and its account-bound continuation.
type QzoneFeedsPage struct {
	Feeds      []QzoneFeed `json:"feeds"`
	HasMore    bool        `json:"has_more"`
	NextCursor *string     `json:"next_cursor"`
}

// QzoneFeedsOptions controls legacy page traversal. Cursor, when non-nil,
// takes precedence over PageNum (which must be 1 or the cursor's page).
type QzoneFeedsOptions struct {
	PageNum int
	Count   int
	Cursor  *string
}

var feedNumericFields = []string{"begintime", "dayspac", "pagenum", "aisortEndTime", "aisortOffset", "aisortBeginTime", "aisortNextTime", "icServerTime"}
var feedStringFields = []string{"externparam", "daylist", "uinlist"}
var feedStateFields = append(append([]string{}, feedNumericFields...), feedStringFields...)
var feedDigits = regexp.MustCompile(`^[0-9]+$`)

type qzoneFeedState map[string]string

func initialQzoneFeedState() qzoneFeedState {
	return qzoneFeedState{
		"begintime": "0", "dayspac": "0", "pagenum": "1", "aisortEndTime": "0", "aisortOffset": "0",
		"aisortBeginTime": "0", "aisortNextTime": "0", "icServerTime": "0", "externparam": "", "daylist": "", "uinlist": "",
	}
}

func cloneFeedState(state qzoneFeedState) qzoneFeedState {
	next := qzoneFeedState{}
	for key, value := range state {
		next[key] = value
	}
	return next
}

func nextQzoneFeedState(main JSONObject, previous qzoneFeedState) (qzoneFeedState, error) {
	next := cloneFeedState(previous)
	for _, field := range feedNumericFields {
		value, exists := main[field]
		if !exists || value == "" {
			continue
		}
		text, ok := numberString(value)
		if !ok || !feedDigits.MatchString(text) {
			return nil, fmt.Errorf("空间好友动态分页字段异常: %s", field)
		}
		number, err := strconv.ParseUint(text, 10, 53)
		if err != nil || (field == "pagenum" && number < 1) {
			return nil, fmt.Errorf("空间好友动态分页字段异常: %s", field)
		}
		next[field] = strconv.FormatUint(number, 10)
	}
	for _, field := range feedStringFields {
		value, exists := main[field]
		if !exists || (value == "" && field != "uinlist") {
			continue
		}
		text, ok := value.(string)
		if !ok || len(text) > 32768 {
			return nil, fmt.Errorf("空间好友动态分页字段异常: %s", field)
		}
		next[field] = text
	}
	return next, nil
}

func feedPosition(state qzoneFeedState) string {
	values := make([]string, 0, len(feedStateFields)-1)
	for _, field := range feedStateFields {
		if field != "icServerTime" {
			values = append(values, state[field])
		}
	}
	encoded, _ := json.Marshal(values)
	return string(encoded)
}

type qzoneFeedCursor struct {
	Version int            `json:"version"`
	UIN     string         `json:"uin"`
	Page    int            `json:"page"`
	State   qzoneFeedState `json:"state"`
}

func encodeQzoneFeedCursor(uin string, page int, state qzoneFeedState) (string, error) {
	if page < 2 {
		return "", errors.New("空间好友动态分页页码超出范围")
	}
	encoded, err := json.Marshal(qzoneFeedCursor{Version: 1, UIN: uin, Page: page, State: state})
	if err != nil {
		return "", err
	}
	cursor := base64.RawURLEncoding.EncodeToString(encoded)
	if len(cursor) > 65536 {
		return "", errors.New("空间好友动态分页游标过大")
	}
	return cursor, nil
}

func decodeQzoneFeedCursor(cursor, uin string) (int, qzoneFeedState, error) {
	if cursor == "" || len(cursor) > 65536 || !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(cursor) {
		return 0, nil, errors.New("无效的空间好友动态 cursor")
	}
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || base64.RawURLEncoding.EncodeToString(data) != cursor {
		return 0, nil, errors.New("无效的空间好友动态 cursor")
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	var raw struct {
		Version json.Number    `json:"version"`
		UIN     string         `json:"uin"`
		Page    json.Number    `json:"page"`
		State   map[string]any `json:"state"`
	}
	if err := decoder.Decode(&raw); err != nil {
		return 0, nil, errors.New("无效的空间好友动态 cursor")
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return 0, nil, errors.New("无效的空间好友动态 cursor")
	}
	page, pageOK := safeInteger(raw.Page)
	if raw.Version.String() != "1" || raw.UIN != uin || !pageOK || page < 2 || raw.State == nil {
		return 0, nil, errors.New("空间好友动态 cursor 无效或不属于当前账号")
	}
	if len(raw.State) != len(feedStateFields) {
		return 0, nil, errors.New("无效的空间好友动态 cursor 状态")
	}
	state := qzoneFeedState{}
	for _, field := range feedStateFields {
		value, exists := raw.State[field]
		text, ok := value.(string)
		if !exists || !ok {
			return 0, nil, errors.New("无效的空间好友动态 cursor 状态")
		}
		state[field] = text
	}
	rawState := JSONObject{}
	for key, value := range state {
		rawState[key] = value
	}
	validated, err := nextQzoneFeedState(rawState, initialQzoneFeedState())
	if err != nil {
		return 0, nil, errors.New("无效的空间好友动态 cursor 状态")
	}
	for _, field := range feedStateFields {
		if validated[field] != state[field] {
			return 0, nil, errors.New("无效的空间好友动态 cursor 状态")
		}
	}
	return int(page), state, nil
}

func feedNonNegativeField(item JSONObject, key string) (int64, bool) {
	value, exists := item[key]
	if !exists || value == nil || value == "" {
		return 0, true
	}
	return nonNegativeSafeInteger(value)
}

func mapQzoneFeeds(response JSONObject) (QzoneFeedsPage, error) {
	data, ok := childObject(response, "data")
	if !ok {
		return QzoneFeedsPage{}, errors.New("无法获取空间好友动态（响应结构异常）")
	}
	entries, ok := array(data["data"])
	if !ok {
		return QzoneFeedsPage{}, errors.New("无法获取空间好友动态（响应结构异常）")
	}
	main, mainExists := childObject(data, "main")
	var moreValue any
	if mainExists {
		moreValue = main["hasMoreFeeds"]
	} else {
		moreValue = data["hasmore"]
	}
	more, ok := hasMoreValue(moreValue)
	if !ok {
		return QzoneFeedsPage{}, errors.New("空间好友动态缺少有效的分页结束标志")
	}
	feeds := make([]QzoneFeed, 0, len(entries))
	for _, entry := range entries {
		if entry == nil {
			continue
		}
		item, ok := object(entry)
		if !ok {
			return QzoneFeedsPage{}, errors.New("空间好友动态条目结构异常")
		}
		uin, validUIN := feedNonNegativeField(item, "uin")
		timestamp, validTime := feedNonNegativeField(item, "abstime")
		appid, validApp := feedNonNegativeField(item, "appid")
		if !validUIN || !validTime || !validApp {
			return QzoneFeedsPage{}, errors.New("空间好友动态条目字段异常")
		}
		nickname := ""
		if value, exists := item["nickname"]; exists && value != nil {
			var valid bool
			nickname, valid = value.(string)
			if !valid {
				return QzoneFeedsPage{}, errors.New("空间好友动态条目字段异常")
			}
		}
		htmlText := ""
		if value, exists := item["html"]; exists && value != nil {
			var valid bool
			htmlText, valid = value.(string)
			if !valid {
				return QzoneFeedsPage{}, errors.New("空间好友动态条目字段异常")
			}
		}
		key := ""
		if value, exists := item["key"]; exists && value != nil {
			key, _ = stringOrNumber(value)
		} else if value, exists := item["feedskey"]; exists && value != nil {
			key, _ = stringOrNumber(value)
		}
		content := ParseQzoneFeedContent(htmlText, key, uin, appid, item["likecnt"], item["commentcnt"])
		feeds = append(feeds, QzoneFeed{UIN: uin, Nickname: nickname, Time: timestamp, AppID: appid, Key: key, HTML: htmlText, QzoneFeedContent: content})
	}
	return QzoneFeedsPage{Feeds: feeds, HasMore: more}, nil
}

// GetQzoneFeeds reads friend feeds using server continuation state. Legacy
// page numbers walk continuations from the beginning rather than restarting.
func (c *Client) GetQzoneFeeds(ctx context.Context, selfUIN string, options QzoneFeedsOptions) (*QzoneFeedsPage, error) {
	pageNum := options.PageNum
	if pageNum == 0 {
		pageNum = 1
	}
	count := options.Count
	if count == 0 {
		count = 10
	}
	if pageNum < 1 || count < 1 || count > 50 {
		return nil, errors.New("空间好友动态页码或数量无效")
	}
	startPage := 1
	state := initialQzoneFeedState()
	if options.Cursor != nil {
		var err error
		startPage, state, err = decodeQzoneFeedCursor(*options.Cursor, selfUIN)
		if err != nil {
			return nil, err
		}
		if pageNum != 1 && pageNum != startPage {
			return nil, errors.New("page_num 与空间好友动态 cursor 不匹配")
		}
	}
	target := pageNum
	if options.Cursor != nil {
		target = startPage
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{feedPosition(state): true}
	for page := startPage; page <= target; page++ {
		query := url.Values{
			"uin": {selfUIN}, "scope": {"0"}, "view": {"1"}, "gid": {""}, "flag": {"1"}, "filter": {"all"},
			"applist": {"all"}, "refresh": {"0"}, "firstGetGroup": {"0"}, "mixnocache": {"0"}, "scene": {"0"},
			"sidomain": {"qzonestyle.gtimg.cn"}, "count": {strconv.Itoa(count)}, "getAisort": {state["aisortNextTime"]},
			"g_tk": {BKN(cookies)}, "callback": {"_preloadCallback"}, "format": {"jsonp"}, "useutf8": {"1"},
			"outputhtmlfeed": {"1"}, "usertime": {strconv.FormatInt(c.now().UnixMilli(), 10)},
			"rd": {strconv.FormatFloat(c.random(), 'g', -1, 64)}, "windowId": {strconv.FormatFloat(c.random(), 'g', -1, 64)},
		}
		for _, field := range feedStateFields {
			if field != "aisortNextTime" {
				query.Set(field, state[field])
			}
		}
		body, err := c.text(ctx, http.MethodGet, withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/ic2.qzone.qq.com/cgi-bin/feeds/feeds3_html_more"), query), nil, cookieHeader(cookies), requestOptions{})
		if err != nil {
			return nil, err
		}
		response, err := ParseQzoneCallback(body)
		if err != nil {
			return nil, err
		}
		if err := requiredZeroCode("qzone feeds", response); err != nil {
			return nil, err
		}
		data, _ := childObject(response, "data")
		if rawMain, exists := data["main"]; exists {
			main, ok := object(rawMain)
			if !ok {
				return nil, errors.New("空间好友动态分页信息结构异常")
			}
			if errorValue, exists := main["error"]; exists && errorValue != "" {
				return nil, errors.New("空间好友动态服务端报告拉取失败")
			}
		}
		result, err := mapQzoneFeeds(response)
		if err != nil {
			return nil, err
		}
		if result.HasMore {
			main, ok := childObject(data, "main")
			if !ok {
				return nil, errors.New("空间好友动态缺少下一页游标")
			}
			state, err = nextQzoneFeedState(main, state)
			if err != nil {
				return nil, err
			}
			position := feedPosition(state)
			if seen[position] {
				return nil, errors.New("空间好友动态分页游标未推进")
			}
			seen[position] = true
			cursor, err := encodeQzoneFeedCursor(selfUIN, page+1, state)
			if err != nil {
				return nil, err
			}
			result.NextCursor = &cursor
		}
		if page == target {
			return &result, nil
		}
		if !result.HasMore {
			return &QzoneFeedsPage{Feeds: []QzoneFeed{}, HasMore: false}, nil
		}
	}
	return nil, errors.New("空间好友动态分页未完成")
}
