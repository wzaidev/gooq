package web

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	qzoneReaderService      = "trpc.qzone.feeds_reader.FeedsReader"
	qzoneInteractionService = "trpc.qzone.interaction_writer.InteractionWriter"
	qzoneUpvoteService      = "trpc.public_qzone.interaction.UFOComment"
	qzoneRelationService    = "trpc.public_qzone.relation.RelationService"
)

func (c *Client) publicRequest(ctx context.Context, service, method, oidb string, params JSONObject) (JSONObject, error) {
	separator := strings.LastIndex(oidb, "_")
	if separator <= 0 || separator == len(oidb)-1 {
		return nil, errors.New("invalid qzone oidb command")
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	body, err := marshalJSON(params)
	if err != nil {
		return nil, err
	}
	headers := jsonHeader(cookies)
	headers.Set("Referer", "https://h5.qzone.qq.com/pc-qzone/index.html")
	headers.Set("x-web-qua", "V1_HT5_QZ_9.9.32_001_IDC_B")
	oidbHeader, _ := json.Marshal(JSONObject{"uint32_command": oidb[:separator], "uint32_service_type": oidb[separator+1:]})
	headers.Set("x-oidb", string(oidbHeader))
	path := "/http2rpc/gotrpc/v1/" + service + "/" + method
	value, err := c.json(ctx, http.MethodPost, withQuery(endpoint(c.endpoints.QzoneH5, path), url.Values{"g_tk": {BKN(cookies)}}), body, headers, requestOptions{})
	if err != nil {
		return nil, err
	}
	response, ok := object(value)
	if !ok {
		return nil, fmt.Errorf("qzone public %s failed: retcode=invalid response", method)
	}
	retcode, valid := int64Value(response["retcode"])
	_, numeric := response["retcode"].(json.Number)
	data, dataOK := childObject(response, "data")
	if !numeric || !valid || retcode != 0 || !dataOK {
		return nil, fmt.Errorf("qzone public %s failed: retcode=%v %s", method, response["retcode"], responseMessage(response))
	}
	return data, nil
}

func publicFeedParams(feed JSONObject) (JSONObject, error) {
	common, ok := childObject(feed, "cell_common")
	if !ok {
		return nil, errors.New("空友动态缺少 cell_common.union_id，请使用推荐列表或详情返回的完整动态")
	}
	union, ok := childObject(common, "union_id")
	if !ok || len(union) == 0 {
		return nil, errors.New("空友动态缺少 cell_common.union_id，请使用推荐列表或详情返回的完整动态")
	}
	params := JSONObject{"union_id": union}
	if transfer, exists := feed["cell_feed_transfer"]; exists {
		params["cell_feed_transfer"] = transfer
	}
	return params, nil
}

var cursorAlphabet = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func encodePublicCursor(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	cursor := base64.RawURLEncoding.EncodeToString(data)
	if len(cursor) > 65536 {
		return "", errors.New("空友推荐分页游标过大")
	}
	return cursor, nil
}

func decodePublicCursor(cursor string) (JSONObject, error) {
	if cursor == "" || len(cursor) > 65536 || !cursorAlphabet.MatchString(cursor) {
		return nil, errors.New("无效的 Qzone cursor")
	}
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || base64.RawURLEncoding.EncodeToString(data) != cursor || !utf8.Valid(data) {
		return nil, errors.New("无效的 Qzone cursor")
	}
	value, err := decodeJSON(data)
	if err != nil {
		return nil, errors.New("无效的 Qzone cursor")
	}
	state, ok := object(value)
	if !ok {
		return nil, errors.New("无效的 Qzone cursor")
	}
	return state, nil
}

func cursorVersion(state JSONObject) bool {
	version, ok := int64Value(state["version"])
	return ok && version == 1
}

// GetQzonePublicCapabilities returns the current account's entrance flags.
func (c *Client) GetQzonePublicCapabilities(ctx context.Context, selfUIN string) (JSONObject, error) {
	data, err := c.publicRequest(ctx, "trpc.public_qzone.entrance_ctrl.EntranceCtrl", "BatchEntranceWhitelist", "0x9741_0", JSONObject{"uins": []string{selfUIN}, "entrance_types": []int{1, 15}})
	if err != nil {
		return nil, err
	}
	entries, ok := array(data["results"])
	if !ok {
		return nil, errors.New("qzone public BatchEntranceWhitelist 缺少当前账号的 entrances")
	}
	for _, entry := range entries {
		result, ok := object(entry)
		if !ok {
			continue
		}
		uin, _ := stringOrNumber(result["uin"])
		if uin == selfUIN {
			entrances, ok := childObject(result, "entrances")
			if !ok {
				break
			}
			return entrances, nil
		}
	}
	return nil, errors.New("qzone public BatchEntranceWhitelist 缺少当前账号的 entrances")
}

func publicPageResult(data JSONObject, feeds []JSONObject, hasMore bool, nextCursor *string) JSONObject {
	result := JSONObject{}
	for key, value := range data {
		result[key] = value
	}
	feedValues := make([]any, len(feeds))
	for i := range feeds {
		feedValues[i] = feeds[i]
	}
	result["feeds"] = feedValues
	result["has_more"] = hasMore
	if nextCursor == nil {
		result["next_cursor"] = nil
	} else {
		result["next_cursor"] = *nextCursor
	}
	return result
}

func unwrapPublicFeeds(data JSONObject) ([]JSONObject, bool, error) {
	entries, ok := array(data["feeds"])
	if !ok {
		return nil, false, errors.New("qzone public 分页响应异常")
	}
	hasMore, ok := data["has_more"].(bool)
	if !ok {
		return nil, false, errors.New("qzone public 分页响应异常")
	}
	feeds := make([]JSONObject, 0, len(entries))
	for _, entry := range entries {
		wrapper, ok := object(entry)
		if !ok {
			return nil, false, errors.New("qzone public 动态响应异常")
		}
		feed, ok := childObject(wrapper, "feed")
		if !ok {
			return nil, false, errors.New("qzone public 动态响应异常")
		}
		feeds = append(feeds, feed)
	}
	return feeds, hasMore, nil
}

// GetQzoneHomeFeeds reads a personal homepage through the public TRPC gateway.
func (c *Client) GetQzoneHomeFeeds(ctx context.Context, selfUIN, targetUIN string, cursor *string) (JSONObject, error) {
	if targetUIN == "" {
		targetUIN = selfUIN
	}
	attachInfo := ""
	if cursor != nil {
		state, err := decodePublicCursor(*cursor)
		if err != nil {
			return nil, errors.New("无效的空间主页 cursor")
		}
		uin, _ := state["uin"].(string)
		host, _ := state["host_uin"].(string)
		kind, _ := state["kind"].(string)
		attach, _ := state["attach_info"].(string)
		if !cursorVersion(state) || kind != "home" || uin != selfUIN || host != targetUIN || attach == "" {
			return nil, errors.New("空间主页 cursor 无效或不属于当前账号及主页")
		}
		attachInfo = attach
	}
	data, err := c.publicRequest(ctx, qzoneReaderService, "GetMainPageFeeds", "0x9794_2", JSONObject{
		"host_uid": "", "host_uin": targetUIN, "attach_info": attachInfo, "refresh_attach_info": "", "feed_action_domain_type": 1,
	})
	if err != nil {
		return nil, err
	}
	feeds, hasMore, err := unwrapPublicFeeds(data)
	if err != nil {
		return nil, errors.New("空间主页动态分页响应异常")
	}
	var next *string
	if hasMore {
		attach, ok := data["attach_info"].(string)
		if !ok || attach == "" || attach == attachInfo {
			return nil, errors.New("空间主页动态分页未推进")
		}
		encoded, err := encodePublicCursor(JSONObject{"version": 1, "kind": "home", "uin": selfUIN, "host_uin": targetUIN, "attach_info": attach})
		if err != nil {
			return nil, err
		}
		next = &encoded
	}
	return publicPageResult(data, feeds, hasMore, next), nil
}

// QzoneShareArk is a generated share card and any permission warning.
type QzoneShareArk struct {
	Ark                  string  `json:"ark"`
	RequiresConfirmation bool    `json:"requires_confirmation"`
	Notice               *string `json:"notice"`
}

// GetQzoneFeedDetail reads a personal-space post by its 24-hex-digit tid.
func (c *Client) GetQzoneFeedDetail(ctx context.Context, tid string) (JSONObject, error) {
	if len(tid) != 24 || !regexp.MustCompile(`^[0-9a-fA-F]{24}$`).MatchString(tid) {
		return nil, errors.New("空间说说 tid 必须是 24 位十六进制编号")
	}
	feedID := strings.ToLower(tid)
	identity, _ := hex.DecodeString(feedID)
	ugcID, err := wire.Marshal(schemas.QzoneQzoneEmotionUgcIdSchema, wire.Message{
		"appId": int64(311), "uin": int64(binary.LittleEndian.Uint32(identity[0:4])),
		"publishTime": int64(binary.LittleEndian.Uint32(identity[4:8])), "field4": "", "field5": "", "field6": "0", "tid": feedID,
	})
	if err != nil {
		return nil, err
	}
	data, err := c.publicRequest(ctx, qzoneReaderService, "GetFeedDetail", "0x97b1_1", JSONObject{
		"union_id":                JSONObject{"feed_id": feedID, "ugc_id": base64.StdEncoding.EncodeToString(ugcID), "adv_id": nil},
		"feed_action_domain_type": 1, "from_page": 1,
	})
	if err != nil {
		return nil, err
	}
	wrapper, ok := childObject(data, "feed")
	if !ok {
		return nil, errors.New("qzone GetFeedDetail 响应缺少完整动态 feed.feed")
	}
	feed, ok := childObject(wrapper, "feed")
	if !ok {
		return nil, errors.New("qzone GetFeedDetail 响应缺少完整动态 feed.feed")
	}
	common, _ := childObject(feed, "cell_common")
	union, _ := childObject(common, "union_id")
	returnedID, _ := union["feed_id"].(string)
	if !strings.EqualFold(returnedID, feedID) {
		return nil, errors.New("qzone GetFeedDetail 返回的动态编号与请求不符")
	}
	result := JSONObject{}
	for key, value := range data {
		result[key] = value
	}
	result["feed"] = feed
	if attach, exists := data["attach_info"]; exists && attach != nil {
		if _, ok := attach.(string); !ok {
			return nil, errors.New("qzone GetFeedDetail 评论游标格式异常")
		}
		result["attach_info"] = attach
	} else {
		result["attach_info"] = nil
	}
	return result, nil
}

// GetQzoneShareArk generates a card only from a complete feed with sharing data.
func (c *Client) GetQzoneShareArk(ctx context.Context, feed JSONObject) (*QzoneShareArk, error) {
	operation, _ := childObject(feed, "cell_operation")
	share, _ := childObject(operation, "share_outside")
	resource, _ := childObject(share, "share_access_resource")
	common, _ := childObject(feed, "cell_common")
	if mask, exists := common["operate_mask"]; exists {
		value, ok := nonNegativeSafeInteger(mask)
		if !ok {
			return nil, errors.New("空间动态分享权限数据异常")
		}
		if value&(1<<17) != 0 {
			reason := "该空间动态暂不支持分享"
			if text, ok := share["share_out_button_toast"].(string); ok && text != "" {
				reason = text
			}
			return nil, errors.New(reason)
		}
	}
	busiID, _ := resource["busi_id"].(string)
	resourceID, _ := resource["resource_id"].(string)
	transfer, _ := feed["cell_feed_transfer"].(string)
	if busiID == "" || resourceID == "" || transfer == "" {
		return nil, errors.New("空间动态缺少分享信息，请传入主页、详情或推荐列表返回的完整动态")
	}
	data, err := c.publicRequest(ctx, "trpc.qq.share.Service", "CreateShare", "0x9409_1", JSONObject{
		"info": JSONObject{"busi_id": busiID, "resource_id": resourceID, "template": "ark_busi_select", "busi_data": transfer, "plat": 1, "target": 3},
	})
	if err != nil {
		return nil, err
	}
	if businessError, exists := data["err"]; exists && businessError != nil {
		errorObject, ok := object(businessError)
		if !ok {
			return nil, errors.New("空间分享业务响应异常")
		}
		if codeValue, exists := errorObject["code"]; exists {
			code, ok := int64Value(codeValue)
			if _, stringCode := codeValue.(string); stringCode || !ok {
				return nil, errors.New("空间分享业务响应异常")
			}
			if code != 0 {
				message, _ := errorObject["msg"].(string)
				return nil, fmt.Errorf("空间分享失败: %d %s", code, message)
			}
		}
	}
	template, ok := data["template_data"].(string)
	if !ok || strings.TrimSpace(template) == "" {
		return nil, errors.New("空间分享未返回卡片")
	}
	arkValue, err := decodeJSON([]byte(template))
	if err != nil {
		return nil, fmt.Errorf("空间分享返回的卡片格式异常: %w", err)
	}
	if _, ok := object(arkValue); !ok {
		return nil, errors.New("空间分享返回的卡片格式异常")
	}
	result := &QzoneShareArk{Ark: template}
	if infoValue, exists := data["info"]; exists {
		info, ok := object(infoValue)
		if !ok {
			return nil, errors.New("空间分享提示格式异常")
		}
		encoded, exists := info["busi_data"]
		if exists && encoded != "" {
			text, ok := encoded.(string)
			if !ok || !regexp.MustCompile(`^[A-Za-z0-9+/]*={0,2}$`).MatchString(text) {
				return nil, errors.New("空间分享提示编码异常")
			}
			normalized := strings.TrimRight(text, "=")
			normalized += strings.Repeat("=", (4-len(normalized)%4)%4)
			decoded, err := base64.StdEncoding.DecodeString(normalized)
			if err != nil || strings.TrimRight(base64.StdEncoding.EncodeToString(decoded), "=") != strings.TrimRight(text, "=") || !utf8.Valid(decoded) {
				return nil, errors.New("空间分享提示编码异常")
			}
			permissionValue, err := decodeJSON(decoded)
			if err != nil {
				return nil, fmt.Errorf("空间分享提示格式异常: %w", err)
			}
			if permissionValue != nil {
				permission, ok := object(permissionValue)
				if !ok {
					return nil, errors.New("空间分享提示格式异常")
				}
				if need, exists := permission["need_break"]; exists {
					confirmed, ok := need.(bool)
					if !ok {
						return nil, errors.New("空间分享提示格式异常")
					}
					result.RequiresConfirmation = confirmed
				}
				if tips, ok := childObject(permission, "tips"); ok {
					if notice, ok := tips["content"].(string); ok && notice != "" {
						result.Notice = &notice
					}
				}
				if result.RequiresConfirmation && result.Notice == nil {
					notice := "你的空间有权限，分享出去的页面所有人都可以看。"
					result.Notice = &notice
				}
			}
		}
	}
	return result, nil
}

// GetQzonePublicFeeds reads recommended public Qzone feeds with an opaque,
// account-bound continuation that retains the last non-ad union id.
func (c *Client) GetQzonePublicFeeds(ctx context.Context, selfUIN string, cursor *string) (JSONObject, error) {
	refreshID := selfUIN + "_" + strconv.FormatInt(c.now().UnixMilli(), 10)
	attachInfo := ""
	var lastUnion JSONObject
	if cursor != nil {
		state, err := decodePublicCursor(*cursor)
		if err != nil {
			return nil, errors.New("无效的空友推荐 cursor")
		}
		uin, _ := state["uin"].(string)
		refreshID, _ = state["refresh_id"].(string)
		attachInfo, _ = state["attach_info"].(string)
		rawAttach, attachExists := state["attach_info"]
		rawLast, lastExists := state["last_client_feed_union_id"]
		if !cursorVersion(state) || uin != selfUIN || refreshID == "" || !attachExists || !lastExists {
			return nil, errors.New("空友推荐 cursor 无效或不属于当前账号")
		}
		if _, ok := rawAttach.(string); !ok {
			return nil, errors.New("空友推荐 cursor 无效或不属于当前账号")
		}
		if rawLast != nil {
			var ok bool
			lastUnion, ok = object(rawLast)
			if !ok {
				return nil, errors.New("空友推荐 cursor 无效或不属于当前账号")
			}
		}
	}
	params := JSONObject{"refresh_id": refreshID}
	if cursor != nil {
		params["attach_info"] = attachInfo
		if lastUnion != nil {
			params["last_client_feed_union_id"] = lastUnion
		}
	}
	data, err := c.publicRequest(ctx, qzoneReaderService, "GetPublicRecomFeeds", "0x9a38_0", params)
	if err != nil {
		return nil, err
	}
	feeds, hasMore, err := unwrapPublicFeeds(data)
	if err != nil {
		return nil, fmt.Errorf("qzone public GetPublicRecomFeeds: %w", err)
	}
	for _, feed := range feeds {
		common, ok := childObject(feed, "cell_common")
		if !ok {
			continue
		}
		feedType, valid := int64Value(common["feed_type"])
		_, numeric := common["feed_type"].(json.Number)
		if union, ok := childObject(common, "union_id"); ok && (!numeric || !valid || feedType != 3) {
			lastUnion = union
		}
	}
	var next *string
	if hasMore {
		attach, ok := data["attach_info"].(string)
		if !ok {
			return nil, errors.New("qzone public GetPublicRecomFeeds 缺少 attach_info")
		}
		state := JSONObject{"version": 1, "uin": selfUIN, "refresh_id": refreshID, "attach_info": attach, "last_client_feed_union_id": nil}
		if lastUnion != nil {
			state["last_client_feed_union_id"] = lastUnion
		}
		encoded, err := encodePublicCursor(state)
		if err != nil {
			return nil, err
		}
		next = &encoded
	}
	return publicPageResult(data, feeds, hasMore, next), nil
}

// GetQzonePublicFeedDetail gets detail for a complete public feed object.
func (c *Client) GetQzonePublicFeedDetail(ctx context.Context, feed JSONObject) (JSONObject, error) {
	params, err := publicFeedParams(feed)
	if err != nil {
		return nil, err
	}
	params["feed_action_domain_type"] = 3
	params["from_page"] = 1
	return c.publicRequest(ctx, qzoneReaderService, "GetFeedDetail", "0x97b1_1", params)
}

// GetQzonePublicComments gets comments using the feed's own continuation.
func (c *Client) GetQzonePublicComments(ctx context.Context, feed JSONObject, cursor string) (JSONObject, error) {
	params, err := publicFeedParams(feed)
	if err != nil {
		return nil, err
	}
	params["attach_info"] = cursor
	return c.publicRequest(ctx, qzoneReaderService, "GetComment", "0x9bfd_1", params)
}

// GetQzonePublicReplies gets replies using reply-specific continuation state.
func (c *Client) GetQzonePublicReplies(ctx context.Context, feed, comment JSONObject, cursor string, pageSize int) (JSONObject, error) {
	params, err := publicFeedParams(feed)
	if err != nil {
		return nil, err
	}
	if cursor == "" {
		cursor, _ = comment["reply_attach_info"].(string)
	}
	params["cur_comment"] = comment
	params["comment_attach_info"] = ""
	params["reply_attach_info"] = cursor
	params["page_size"] = pageSize
	return c.publicRequest(ctx, qzoneReaderService, "GetReplies", "0x9bfe_1", params)
}

func publicSuccessValue(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case json.Number:
		number, err := v.Float64()
		return err == nil && number != 0
	default:
		return true
	}
}

// SetQzonePublicUpvote upvotes/downvotes a public feed.
func (c *Client) SetQzonePublicUpvote(ctx context.Context, feed JSONObject, enable bool) (JSONObject, error) {
	params, err := publicFeedParams(feed)
	if err != nil {
		return nil, err
	}
	method, oidb := "Downvote", "0x9d19_1"
	if enable {
		method, oidb = "Upvote", "0x9d18_1"
	}
	data, err := c.publicRequest(ctx, qzoneUpvoteService, method, oidb, params)
	if err != nil {
		return nil, err
	}
	if !publicSuccessValue(data["upvote"]) {
		return nil, errors.New("qzone public upvote 响应缺少 upvote")
	}
	return data, nil
}

func (c *Client) setPublicLike(ctx context.Context, feed JSONObject, likeKey any, likeType int, enable bool) (JSONObject, error) {
	key, ok := likeKey.(string)
	if !ok || key == "" {
		return nil, errors.New("空友点赞目标缺少 like_key")
	}
	params, err := publicFeedParams(feed)
	if err != nil {
		return nil, err
	}
	params["like_key"] = key
	params["like_type"] = likeType
	method, oidb := "UnLike", "0x969c_1"
	if enable {
		method, oidb = "DoLike", "0x9699_1"
	}
	data, err := c.publicRequest(ctx, qzoneInteractionService, method, oidb, params)
	if err != nil {
		return nil, err
	}
	if !publicSuccessValue(data["like"]) {
		return nil, errors.New("qzone public like 响应缺少 like")
	}
	return data, nil
}

// SetQzonePublicLike likes/unlikes a feed using cell_common.cur_like_key.
func (c *Client) SetQzonePublicLike(ctx context.Context, feed JSONObject, enable bool) (JSONObject, error) {
	common, _ := childObject(feed, "cell_common")
	return c.setPublicLike(ctx, feed, common["cur_like_key"], 1, enable)
}

// SetQzonePublicCommentLike likes a comment or reply using its nested like.id.
func (c *Client) SetQzonePublicCommentLike(ctx context.Context, feed, comment JSONObject, enable bool, reply JSONObject) (JSONObject, error) {
	target := comment
	likeType := 2
	if reply != nil {
		target = reply
		likeType = 3
	}
	like, _ := childObject(target, "like")
	return c.setPublicLike(ctx, feed, like["id"], likeType, enable)
}

func publicRichContent(content any) ([]any, error) {
	if text, ok := content.(string); ok {
		return []any{JSONObject{"type": 0, "content": text}}, nil
	}
	switch values := content.(type) {
	case []JSONObject:
		result := make([]any, len(values))
		for i := range values {
			result[i] = values[i]
		}
		return result, nil
	case []any:
		for _, value := range values {
			if _, ok := object(value); !ok {
				return nil, errors.New("qzone public rich content must contain objects")
			}
		}
		return values, nil
	default:
		return nil, errors.New("qzone public content must be a string or rich object array")
	}
}

// CommentQzonePublicFeed adds a plain or rich comment.
func (c *Client) CommentQzonePublicFeed(ctx context.Context, feed, user JSONObject, content any) (JSONObject, error) {
	params, err := publicFeedParams(feed)
	if err != nil {
		return nil, err
	}
	rich, err := publicRichContent(content)
	if err != nil {
		return nil, err
	}
	params["comment"] = JSONObject{"user": user, "content": rich}
	data, err := c.publicRequest(ctx, qzoneInteractionService, "AddComment", "0x9676_1", params)
	if err != nil {
		return nil, err
	}
	if !publicSuccessValue(data["comment"]) {
		return nil, errors.New("qzone public AddComment 响应缺少 comment")
	}
	return data, nil
}

// ReplyQzonePublicFeed replies to a comment or nested reply.
func (c *Client) ReplyQzonePublicFeed(ctx context.Context, feed, user, comment JSONObject, content any, reply JSONObject) (JSONObject, error) {
	params, err := publicFeedParams(feed)
	if err != nil {
		return nil, err
	}
	target := comment["user"]
	if reply != nil {
		target = reply["user"]
	}
	if _, ok := object(target); !ok {
		return nil, errors.New("空友评论或回复缺少 user")
	}
	rich, err := publicRichContent(content)
	if err != nil {
		return nil, err
	}
	params["comment"] = comment
	params["reply"] = JSONObject{"content": rich, "target_user": target, "user": user}
	data, err := c.publicRequest(ctx, qzoneInteractionService, "AddReply", "0x9677_1", params)
	if err != nil {
		return nil, err
	}
	if !publicSuccessValue(data["reply"]) {
		return nil, errors.New("qzone public AddReply 响应缺少 reply")
	}
	return data, nil
}

// DeleteQzonePublicComment deletes a complete upstream comment object.
func (c *Client) DeleteQzonePublicComment(ctx context.Context, feed, comment JSONObject) (JSONObject, error) {
	params, err := publicFeedParams(feed)
	if err != nil {
		return nil, err
	}
	params["comment"] = comment
	return c.publicRequest(ctx, qzoneInteractionService, "DeleteComment", "0x9989_0", params)
}

// DeleteQzonePublicReply deletes a complete upstream reply object.
func (c *Client) DeleteQzonePublicReply(ctx context.Context, feed, comment, reply JSONObject) (JSONObject, error) {
	params, err := publicFeedParams(feed)
	if err != nil {
		return nil, err
	}
	params["comment"] = comment
	params["reply"] = reply
	return c.publicRequest(ctx, qzoneInteractionService, "DeleteReply", "0x998a_0", params)
}

// SetQzonePublicFollow follows by uid for domain 3 where available, otherwise uin.
func (c *Client) SetQzonePublicFollow(ctx context.Context, feed JSONObject, enable bool) (JSONObject, error) {
	params, err := publicFeedParams(feed)
	if err != nil {
		return nil, err
	}
	common, ok := childObject(feed, "cell_common")
	if !ok {
		return nil, errors.New("空友动态缺少作者 uid/uin")
	}
	info, _ := childObject(feed, "cell_user_info")
	user, _ := childObject(info, "user")
	uid, _ := user["uid"].(string)
	uin, _ := user["uin"].(string)
	uid = strings.TrimSpace(uid)
	uin = strings.TrimSpace(uin)
	domain, _ := int64Value(common["domain_type"])
	useUID := (domain == 3 && uid != "") || uin == ""
	if (useUID && uid == "") || (!useUID && uin == "") {
		return nil, errors.New("空友动态缺少作者 uid/uin")
	}
	request := JSONObject{"follow_from_type": 1}
	if useUID {
		request["target_uid"] = uid
	} else {
		request["target_uin"] = uin
	}
	union := params["union_id"].(JSONObject)
	if key, exists := union["uf_key"]; exists && key != "" {
		request["follow_feed_id"] = key
	}
	if transfer, exists := feed["cell_feed_transfer"]; exists {
		request["cell_feed_transfer"] = transfer
	}
	method, oidb := "Unfollow", "0x9d1b_1"
	if enable {
		method, oidb = "Follow", "0x9d1a_1"
	}
	data, err := c.publicRequest(ctx, qzoneRelationService, method, oidb, request)
	if err != nil {
		return nil, err
	}
	if code, exists := data["ret_code"]; exists && code != nil {
		validZero := code == "0"
		if number, ok := int64Value(code); ok && number == 0 {
			validZero = true
		}
		if !validZero {
			return nil, fmt.Errorf("qzone public follow failed: ret_code=%v %v", code, data["ret_msg"])
		}
	}
	return data, nil
}

// ForwardQzonePublicFeed forwards a feed without synthesizing another comment.
func (c *Client) ForwardQzonePublicFeed(ctx context.Context, feed JSONObject, reason string) (JSONObject, error) {
	params, err := publicFeedParams(feed)
	if err != nil {
		return nil, err
	}
	params["reason"] = reason
	return c.publicRequest(ctx, "trpc.qzone.feeds_writer.FeedsWriter", "ForwardFeed", "0x969a_1", params)
}
