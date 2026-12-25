package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

const MaxGroupEssencePages = 20

// GroupEssenceContent is one message segment in an essence message. Numeric
// values that QQ may encode as strings remain any to preserve the wire shape.
type GroupEssenceContent struct {
	MsgType          int    `json:"msg_type"`
	Text             string `json:"text,omitempty"`
	FaceIndex        int64  `json:"face_index,omitempty"`
	ImageURL         string `json:"image_url,omitempty"`
	FileName         string `json:"file_name,omitempty"`
	FileBusID        any    `json:"file_bus_id,omitempty"`
	FileID           string `json:"file_id,omitempty"`
	FileThumbnailURL string `json:"file_thumbnail_url,omitempty"`
	FileSize         any    `json:"file_size,omitempty"`
	ShareTitle       string `json:"share_title,omitempty"`
	ShareSummary     string `json:"share_summary,omitempty"`
	ShareBrief       string `json:"share_brief,omitempty"`
	ShareURL         string `json:"share_url,omitempty"`
}

// UnmarshalJSON accepts the numeric strings consumed by JsonPrimitive.int in
// Acidify's essence converter while retaining the public integer fields.
func (c *GroupEssenceContent) UnmarshalJSON(data []byte) error {
	type contentAlias GroupEssenceContent
	decoded := struct {
		MsgType   json.RawMessage `json:"msg_type"`
		FaceIndex json.RawMessage `json:"face_index"`
		*contentAlias
	}{contentAlias: (*contentAlias)(c)}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if decoded.MsgType != nil {
		value, err := essenceJSONInt(decoded.MsgType)
		if err != nil {
			return fmt.Errorf("msg_type: %w", err)
		}
		c.MsgType = int(value)
	}
	if decoded.FaceIndex != nil {
		value, err := essenceJSONInt(decoded.FaceIndex)
		if err != nil {
			return fmt.Errorf("face_index: %w", err)
		}
		c.FaceIndex = value
	}
	return nil
}

func essenceJSONInt(raw json.RawMessage) (int64, error) {
	text := string(raw)
	if len(raw) != 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0, err
		}
	}
	// JsonPrimitive.int is a signed 32-bit conversion on every platform.
	return strconv.ParseInt(text, 10, 32)
}

// GroupEssenceMessage is one group digest message.
type GroupEssenceMessage struct {
	GroupCode     string                `json:"group_code"`
	MsgSeq        int64                 `json:"msg_seq"`
	MsgRandom     int64                 `json:"msg_random"`
	SenderUIN     string                `json:"sender_uin"`
	SenderNick    string                `json:"sender_nick"`
	SenderTime    int64                 `json:"sender_time"`
	AddDigestUIN  string                `json:"add_digest_uin"`
	AddDigestNick string                `json:"add_digest_nick"`
	AddDigestTime int64                 `json:"add_digest_time"`
	MsgContent    []GroupEssenceContent `json:"msg_content"`
	CanBeRemoved  bool                  `json:"can_be_removed"`
}

// GroupEssenceData is one validated digest page. Null entries in msg_list are
// retained as nil pointers, matching the upstream collection.
type GroupEssenceData struct {
	IsEnd         bool                   `json:"is_end"`
	MsgList       []*GroupEssenceMessage `json:"msg_list"`
	GroupRole     int                    `json:"group_role,omitempty"`
	ConfigPageURL string                 `json:"config_page_url,omitempty"`
}

// GroupEssenceResult is a digest_list response.
type GroupEssenceResult struct {
	RetCode int              `json:"retcode"`
	RetMsg  string           `json:"retmsg,omitempty"`
	Data    GroupEssenceData `json:"data"`
}

// GetGroupEssenceMsg gets one zero-based page of group essence messages.
func (c *Client) GetGroupEssenceMsg(ctx context.Context, groupCode string, pageStart, pageLimit int) (*GroupEssenceResult, error) {
	if pageStart < 0 || pageLimit <= 0 {
		return nil, errors.New("group essence page_start must be non-negative and page_limit positive")
	}
	cookies, err := c.getCookies(ctx, "qun.qq.com")
	if err != nil {
		return nil, err
	}
	_, urlBKN := c.noticeTokens(cookies)
	query := url.Values{"bkn": {urlBKN}, "page_start": {strconv.Itoa(pageStart)}, "page_limit": {strconv.Itoa(pageLimit)}, "group_code": {groupCode}}
	if c.profile == ProtocolAcidify {
		query.Set("random", "7800")
		query.Set("X-CROSS-ORIGIN", "fetch")
	}
	body, err := c.do(ctx, http.MethodGet, withQuery(endpoint(c.endpoints.Qun, "/cgi-bin/group_digest/digest_list"), query), nil, cookieHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	var envelope struct {
		RetCode *int   `json:"retcode"`
		RetMsg  string `json:"retmsg"`
		Data    *struct {
			IsEnd         *bool           `json:"is_end"`
			MsgList       json.RawMessage `json:"msg_list"`
			GroupRole     int             `json:"group_role"`
			ConfigPageURL string          `json:"config_page_url"`
		} `json:"data"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&envelope); err != nil {
		return nil, fmt.Errorf("invalid group essence response: %w", err)
	}
	retCode := 0
	if envelope.RetCode != nil {
		retCode = *envelope.RetCode
	} else if c.profile != ProtocolAcidify {
		return nil, errors.New("invalid group essence response: retcode is missing")
	}
	if retCode != 0 {
		return nil, fmt.Errorf("group essence request failed with retcode %d: %s", retCode, envelope.RetMsg)
	}
	if c.profile != ProtocolAcidify && (envelope.Data == nil || envelope.Data.IsEnd == nil) {
		return nil, errors.New("invalid group essence response: data.is_end is missing")
	}
	result := &GroupEssenceResult{RetCode: retCode, RetMsg: envelope.RetMsg}
	var rawList json.RawMessage
	if envelope.Data != nil {
		if envelope.Data.IsEnd != nil {
			result.Data.IsEnd = *envelope.Data.IsEnd
		}
		result.Data.GroupRole = envelope.Data.GroupRole
		result.Data.ConfigPageURL = envelope.Data.ConfigPageURL
		rawList = envelope.Data.MsgList
	}
	if len(rawList) == 0 || bytes.Equal(bytes.TrimSpace(rawList), []byte("null")) {
		if c.profile != ProtocolAcidify && !result.Data.IsEnd {
			return nil, errors.New("invalid group essence response: data.msg_list is missing before the end")
		}
		result.Data.MsgList = []*GroupEssenceMessage{}
		return result, nil
	}
	if err := json.Unmarshal(rawList, &result.Data.MsgList); err != nil {
		return nil, fmt.Errorf("invalid group essence response: data.msg_list: %w", err)
	}
	if result.Data.MsgList == nil {
		result.Data.MsgList = []*GroupEssenceMessage{}
	}
	return result, nil
}

// GetGroupEssenceMsgAll reads at most 20 pages and never returns a partial
// result when a later page fails or pagination cannot reach the end.
func (c *Client) GetGroupEssenceMsgAll(ctx context.Context, groupCode string) ([]GroupEssenceResult, error) {
	pages := make([]GroupEssenceResult, 0, MaxGroupEssencePages)
	for page := 0; page < MaxGroupEssencePages; page++ {
		result, err := c.GetGroupEssenceMsg(ctx, groupCode, page, 50)
		if err != nil {
			return nil, err
		}
		pages = append(pages, *result)
		if result.Data.IsEnd {
			return pages, nil
		}
	}
	return nil, fmt.Errorf("group essence pagination exceeded %d pages for group %s", MaxGroupEssencePages, groupCode)
}
