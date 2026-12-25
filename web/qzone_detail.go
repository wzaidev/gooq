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
	"strings"
)

// QzoneCommentReply is one comment or inline reply.
type QzoneCommentReply struct {
	UIN              int64  `json:"uin"`
	Name             string `json:"name"`
	Time             int64  `json:"time"`
	Content          string `json:"content"`
	CommentID        string `json:"comment_id"`
	ParentCommentID  string `json:"parent_comment_id,omitempty"`
	ParentCommentUIN int64  `json:"parent_comment_uin,omitempty"`
}

// QzoneComment is a top-level comment with inline replies.
type QzoneComment struct {
	QzoneCommentReply
	Replies []QzoneCommentReply `json:"replies"`
}

// QzoneMsgDetailResult contains a post and one comment page.
type QzoneMsgDetailResult struct {
	TID        string         `json:"tid"`
	Content    string         `json:"content"`
	CommentNum int64          `json:"comment_num"`
	Comments   []QzoneComment `json:"comments"`
}

func fetchQzoneMsgDetail(ctx context.Context, c *Client, cookies map[string]string, targetUIN, tid string, pos, num int, withPage bool) (JSONObject, error) {
	query := url.Values{
		"tid": {tid}, "uin": {targetUIN}, "t1_source": {"1"}, "not_trunc_con": {"1"}, "need_right": {"1"},
		"not_adapt_outpic": {"1"}, "g_tk": {BKN(cookies)},
	}
	if withPage {
		query.Set("pos", strconv.Itoa(pos))
		query.Set("num", strconv.Itoa(num))
	}
	body, err := c.text(ctx, http.MethodGet, withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/taotao.qq.com/cgi-bin/emotion_cgi_msgdetail_v6"), query), nil, cookieHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	response, err := ParseQzoneJSON(body)
	if err != nil {
		return nil, err
	}
	codeExists := false
	if value, exists := response["code"]; exists {
		codeExists = true
		code, ok := int64Value(value)
		if !ok {
			return nil, errors.New("invalid qzone msg detail: code must be an integer")
		}
		if code != 0 {
			return nil, fmt.Errorf("qzone msg detail failed: code=%d %s", code, responseMessage(response))
		}
	}
	if value, exists := response["subcode"]; exists {
		codeExists = true
		code, ok := int64Value(value)
		if !ok {
			return nil, errors.New("invalid qzone msg detail: subcode must be an integer")
		}
		if code != 0 {
			return nil, fmt.Errorf("qzone msg detail failed: code=%d %s", code, responseMessage(response))
		}
	}
	if !codeExists {
		return nil, errors.New("qzone msg detail failed: missing code")
	}
	return response, nil
}

func mapQzoneComment(raw JSONObject, field string) (QzoneCommentReply, error) {
	id, ok := stringOrNumber(raw["tid"])
	if !ok || id == "" {
		return QzoneCommentReply{}, fmt.Errorf("invalid qzone msg detail: %s.tid is empty or invalid", field)
	}
	if _, numeric := raw["tid"].(json.Number); numeric {
		if _, ok := nonNegativeSafeInteger(raw["tid"]); !ok {
			return QzoneCommentReply{}, fmt.Errorf("invalid qzone msg detail: %s.tid is invalid", field)
		}
	}
	uin, err := requiredInt(raw, "uin", 1)
	if err != nil {
		return QzoneCommentReply{}, fmt.Errorf("invalid qzone msg detail: %s.uin: %w", field, err)
	}
	name, err := requiredString(raw, "name")
	if err != nil {
		return QzoneCommentReply{}, fmt.Errorf("invalid qzone msg detail: %s.name: %w", field, err)
	}
	created, err := requiredInt(raw, "create_time", 0)
	if err != nil {
		return QzoneCommentReply{}, fmt.Errorf("invalid qzone msg detail: %s.create_time: %w", field, err)
	}
	content, err := requiredString(raw, "content")
	if err != nil {
		return QzoneCommentReply{}, fmt.Errorf("invalid qzone msg detail: %s.content: %w", field, err)
	}
	return QzoneCommentReply{UIN: uin, Name: name, Time: created, Content: content, CommentID: id}, nil
}

// GetQzoneMsgDetail gets one post and a page of comments and inline replies.
func (c *Client) GetQzoneMsgDetail(ctx context.Context, targetUIN, tid string, pos, num int) (*QzoneMsgDetailResult, error) {
	if num == 0 {
		num = 20
	}
	if pos < 0 || num < 1 {
		return nil, errors.New("invalid qzone msg detail page")
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	response, err := fetchQzoneMsgDetail(ctx, c, cookies, targetUIN, tid, pos, num, true)
	if err != nil {
		return nil, err
	}
	resultTID, err := requiredString(response, "tid")
	if err != nil || resultTID == "" || resultTID != tid {
		return nil, errors.New("invalid qzone msg detail: tid does not match the requested post")
	}
	content, err := requiredString(response, "content")
	if err != nil {
		return nil, fmt.Errorf("invalid qzone msg detail: %w", err)
	}
	commentNum, err := requiredInt(response, "cmtnum", 0)
	if err != nil {
		return nil, fmt.Errorf("invalid qzone msg detail: %w", err)
	}
	var entries []any
	if value := response["commentlist"]; value != nil {
		var ok bool
		entries, ok = array(value)
		if !ok {
			return nil, errors.New("invalid qzone msg detail: commentlist must be an array")
		}
	}
	comments := make([]QzoneComment, 0, len(entries))
	for index, entry := range entries {
		raw, ok := object(entry)
		if !ok {
			return nil, fmt.Errorf("invalid qzone msg detail: commentlist[%d] must be an object", index)
		}
		comment, err := mapQzoneComment(raw, fmt.Sprintf("commentlist[%d]", index))
		if err != nil {
			return nil, err
		}
		var replyEntries []any
		if value := raw["list_3"]; value != nil {
			var ok bool
			replyEntries, ok = array(value)
			if !ok {
				return nil, fmt.Errorf("invalid qzone msg detail: commentlist[%d].list_3 must be an array", index)
			}
		}
		replies := make([]QzoneCommentReply, 0, len(replyEntries))
		for replyIndex, replyEntry := range replyEntries {
			replyRaw, ok := object(replyEntry)
			if !ok {
				return nil, fmt.Errorf("invalid qzone msg detail: reply must be an object")
			}
			reply, err := mapQzoneComment(replyRaw, fmt.Sprintf("commentlist[%d].list_3[%d]", index, replyIndex))
			if err != nil {
				return nil, err
			}
			reply.ParentCommentID = comment.CommentID
			reply.ParentCommentUIN = comment.UIN
			replies = append(replies, reply)
		}
		comments = append(comments, QzoneComment{QzoneCommentReply: comment, Replies: replies})
	}
	return &QzoneMsgDetailResult{TID: resultTID, Content: content, CommentNum: commentNum, Comments: comments}, nil
}

// BuildQzoneUpdatePayload rebuilds the full, non-partial emotion_cgi_update
// form from a msgdetail response. Unrebuildable image metadata is rejected.
func BuildQzoneUpdatePayload(detail JSONObject, selfUIN string) (url.Values, error) {
	tid, _ := detail["tid"].(string)
	if tid == "" {
		return nil, errors.New("qzone msg detail is missing tid")
	}
	var pics []any
	if value := detail["pic"]; value != nil {
		var ok bool
		pics, ok = array(value)
		if !ok {
			return nil, errors.New("qzone msg detail pic must be an array")
		}
	}
	richType := ""
	if value, exists := detail["richtype"]; exists {
		parsed, ok := int64Value(value)
		if !ok {
			return nil, errors.New("qzone msg detail richtype is invalid")
		}
		richType = strconv.FormatInt(parsed, 10)
	} else if len(pics) != 0 {
		richType = "1"
	}
	richValues := []string{}
	picBOItems := []string{}
	for _, entry := range pics {
		pic, ok := object(entry)
		if !ok {
			return nil, errors.New("qzone msg detail pic entry must be an object")
		}
		picID, _ := pic["pic_id"].(string)
		if picID == "" {
			continue
		}
		parts := strings.Split(picID, ",")
		if len(parts) < 3 || parts[1] == "" || parts[2] == "" {
			return nil, errors.New("qzone msg detail has unsupported pic info")
		}
		albumID, lloc := parts[1], parts[2]
		picType := "22"
		if value := pic["pictype"]; value != nil {
			picType, _ = stringOrNumber(value)
		} else if value := pic["type"]; value != nil {
			picType, _ = stringOrNumber(value)
		}
		height := "0"
		if value := pic["height"]; value != nil {
			height, _ = stringOrNumber(value)
		} else if value := pic["b_height"]; value != nil {
			height, _ = stringOrNumber(value)
		}
		width := "0"
		if value := pic["width"]; value != nil {
			width, _ = stringOrNumber(value)
		} else if value := pic["b_width"]; value != nil {
			width, _ = stringOrNumber(value)
		}
		richValues = append(richValues, fmt.Sprintf(",%s,%s,%s,%s,%s,%s,,0,0", albumID, lloc, lloc, picType, height, width))
		for _, key := range []string{"smallurl", "url1", "url2", "url3"} {
			picURL, _ := pic[key].(string)
			if picURL == "" {
				continue
			}
			if match := regexp.MustCompile(`[?&]bo=([^&#]+)`).FindStringSubmatch(picURL); len(match) == 2 {
				decoded, err := url.PathUnescape(match[1])
				if err != nil {
					return nil, fmt.Errorf("qzone msg detail pic bo: %w", err)
				}
				picBOItems = append(picBOItems, decoded)
				break
			}
		}
	}
	if richType == "1" && len(richValues) == 0 {
		return nil, errors.New("qzone image post detail is missing pic info")
	}
	content, _ := detail["content"].(string)
	if value := detail["conlist"]; value != nil {
		conlist, ok := array(value)
		if !ok {
			return nil, errors.New("qzone msg detail conlist must be an array")
		}
		parts := []string{}
		for _, entry := range conlist {
			item, ok := object(entry)
			if !ok {
				return nil, errors.New("qzone msg detail conlist entry must be an object")
			}
			if text, ok := item["con"].(string); ok {
				parts = append(parts, text)
			}
		}
		if len(parts) != 0 {
			content = strings.TrimSpace(strings.Join(parts, ""))
		}
	}
	subRichType := ""
	if value := detail["t1_subtype"]; value != nil {
		subRichType, _ = stringOrNumber(value)
	} else if value := detail["subrichtype"]; value != nil {
		subRichType, _ = stringOrNumber(value)
	} else if len(richValues) != 0 {
		subRichType = "1"
	}
	boGroup := strings.Join(picBOItems, ",")
	picBO := ""
	if boGroup != "" {
		picBO = boGroup + "\t" + boGroup
	}
	hostUIN := selfUIN
	if value := detail["uin"]; value != nil {
		hostUIN, _ = stringOrNumber(value)
	}
	ugcRight, err := optionalInt(detail, "ugc_right", 1)
	if err != nil {
		return nil, err
	}
	toSign, err := optionalInt(detail, "to_sign", 0)
	if err != nil {
		return nil, err
	}
	feedVersion, _ := stringOrNumber(detail["feedversion"])
	if feedVersion == "" {
		feedVersion = "1"
	}
	version, _ := stringOrNumber(detail["ver"])
	if version == "" {
		version = "1"
	}
	codeVersion, _ := stringOrNumber(detail["code_version"])
	if codeVersion == "" {
		codeVersion = "1"
	}
	ugcRightID, _ := detail["ugcright_id"].(string)
	if ugcRightID == "" {
		ugcRightID = tid
	}
	richVal, _ := detail["richval"].(string)
	if len(richValues) != 0 {
		richVal = strings.Join(richValues, "\t")
	}
	picTemplate, _ := detail["pic_template"].(string)
	specialURL, _ := detail["special_url"].(string)
	return url.Values{
		"syn_tweet_verson": {"1"}, "tid": {tid}, "paramstr": {"1"}, "pic_template": {picTemplate},
		"richtype": {richType}, "richval": {richVal}, "special_url": {specialURL}, "subrichtype": {subRichType},
		"pic_bo": {picBO}, "con": {content}, "feedversion": {feedVersion}, "ver": {version},
		"ugc_right": {strconv.FormatInt(ugcRight, 10)}, "to_sign": {strconv.FormatInt(toSign, 10)}, "ugcright_id": {ugcRightID},
		"hostuin": {hostUIN}, "code_version": {codeVersion}, "format": {"fs"}, "qzreferrer": {endpoint("https://user.qzone.qq.com", hostUIN)},
	}, nil
}

// QzoneUpdateRightResult reports the resulting visibility value.
type QzoneUpdateRightResult struct {
	UGCRight int `json:"ugc_right"`
}

// UpdateQzoneMsgRight performs the required detail-fetch/full-update sequence.
func (c *Client) UpdateQzoneMsgRight(ctx context.Context, selfUIN, tid string, ugcRight int, targetUINs string) (*QzoneUpdateRightResult, error) {
	if tid == "" {
		return nil, errors.New("tid is required")
	}
	right, err := normalizeUGCRight(ugcRight)
	if err != nil {
		return nil, err
	}
	targets, err := visibilityTargets(right, targetUINs)
	if err != nil {
		return nil, err
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	detail, err := fetchQzoneMsgDetail(ctx, c, cookies, selfUIN, tid, 0, 0, false)
	if err != nil {
		return nil, err
	}
	form, err := BuildQzoneUpdatePayload(detail, selfUIN)
	if err != nil {
		return nil, err
	}
	form.Set("ugc_right", strconv.Itoa(right))
	form.Set("qzreferrer", endpoint(c.endpoints.QzoneUser, selfUIN))
	if targets != "" {
		form.Set("allow_uins", targets)
	}
	api := withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_update"), url.Values{"g_tk": {BKN(cookies)}})
	body, err := c.text(ctx, http.MethodPost, api, []byte(form.Encode()), formHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	response, err := ParseQzoneJSON(body)
	if err != nil {
		return nil, err
	}
	if err := qzoneSubcodeFirstCodeError("qzone update right", response); err != nil {
		return nil, err
	}
	result, err := optionalInt(response, "ugc_right", int64(right))
	if err != nil {
		return nil, err
	}
	return &QzoneUpdateRightResult{UGCRight: int(result)}, nil
}
