package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// SignedListMember is one normalized group sign-in entry.
type SignedListMember struct {
	UserID int64  `json:"user_id"`
	Nick   string `json:"nick"`
	Time   int64  `json:"time"`
	// Rank retains SnowLuma's fractional de-skew result for even wire ranks.
	Rank float64 `json:"rank"`
}

func mapDaySignedList(value any) ([]SignedListMember, error) {
	response, ok := object(value)
	if !ok {
		return nil, errors.New("group sign-in response must be an object")
	}
	nested, ok := childObject(response, "response")
	if !ok {
		return nil, errors.New("无法获取该群组打卡列表")
	}
	pages, ok := array(nested["page"])
	if !ok {
		return nil, errors.New("无法获取该群组打卡列表")
	}
	if len(pages) == 0 {
		return []SignedListMember{}, nil
	}
	page, ok := object(pages[0])
	if !ok {
		return nil, errors.New("group sign-in page must be an object")
	}
	infosValue, exists := page["infos"]
	if !exists || infosValue == nil {
		return []SignedListMember{}, nil
	}
	infos, ok := array(infosValue)
	if !ok {
		return nil, errors.New("group sign-in infos must be an array")
	}
	members := make([]SignedListMember, 0, len(infos))
	for index, entry := range infos {
		info, ok := object(entry)
		if !ok {
			return nil, fmt.Errorf("group sign-in infos[%d] must be an object", index)
		}
		uin, valid := nonNegativeSafeInteger(info["uid"])
		if !valid {
			return nil, fmt.Errorf("group sign-in infos[%d].uid is invalid", index)
		}
		timestamp, valid := nonNegativeSafeInteger(info["signedTimeStamp"])
		if !valid {
			return nil, fmt.Errorf("group sign-in infos[%d].signedTimeStamp is invalid", index)
		}
		wireRank, valid := safeInteger(info["signInRank"])
		if !valid || wireRank < 1 {
			return nil, fmt.Errorf("group sign-in infos[%d].signInRank is invalid", index)
		}
		nick, err := requiredString(info, "uidGroupNick")
		if err != nil {
			return nil, err
		}
		members = append(members, SignedListMember{UserID: uin, Nick: nick, Time: timestamp, Rank: (float64(wireRank)-1)/2 + 1})
	}
	return members, nil
}

// GetDaySignedList gets one day's group sign-in list. A zero day uses the
// client's local calendar date, matching SnowLuma's CN-day behavior.
func (c *Client) GetDaySignedList(ctx context.Context, groupCode, selfUIN string, day time.Time) ([]SignedListMember, error) {
	if day.IsZero() {
		day = c.now()
	}
	cookies, err := c.getCookies(ctx, "qun.qq.com")
	if err != nil {
		return nil, err
	}
	request := JSONObject{
		"dayYmd": day.Format("20060102"), "offset": 0, "limit": 100,
		"uid": selfUIN, "groupId": groupCode,
	}
	body, err := marshalJSON(request)
	if err != nil {
		return nil, err
	}
	value, err := c.json(ctx, http.MethodPost, withQuery(endpoint(c.endpoints.Qun, "/v2/signin/trpc/GetDaySignedList"), url.Values{"g_tk": {BKN(cookies)}}), body, jsonHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	return mapDaySignedList(value)
}
