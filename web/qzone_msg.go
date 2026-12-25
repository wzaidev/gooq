package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// QzoneEmotion is one normalized personal-space post.
type QzoneEmotion struct {
	TID        string   `json:"tid"`
	Content    string   `json:"content"`
	Time       int64    `json:"time"`
	CommentNum int64    `json:"comment_num"`
	IsPrivate  bool     `json:"is_private"`
	Images     []string `json:"images"`
}

// QzoneMsgListResult is a personal-space post list.
type QzoneMsgListResult struct {
	Total   int64          `json:"total"`
	MsgList []QzoneEmotion `json:"msglist"`
}

func mapQzoneMsgList(response JSONObject) (QzoneMsgListResult, error) {
	entries, ok := array(response["msglist"])
	if !ok {
		return QzoneMsgListResult{}, errors.New("无法获取空间说说列表（响应结构异常）")
	}
	total, err := optionalInt(response, "total", int64(len(entries)))
	if err != nil || total < 0 {
		return QzoneMsgListResult{}, errors.New("qzone msglist total is invalid")
	}
	result := QzoneMsgListResult{Total: total, MsgList: make([]QzoneEmotion, 0, len(entries))}
	for index, entry := range entries {
		emotion, ok := object(entry)
		if !ok {
			return QzoneMsgListResult{}, fmt.Errorf("qzone msglist[%d] must be an object", index)
		}
		tid, _ := stringOrNumber(emotion["tid"])
		content, _ := emotion["content"].(string)
		created, err := optionalInt(emotion, "created_time", 0)
		if err != nil {
			return QzoneMsgListResult{}, err
		}
		comments, err := optionalInt(emotion, "cmtnum", 0)
		if err != nil {
			return QzoneMsgListResult{}, err
		}
		secret, err := optionalInt(emotion, "secret", 0)
		if err != nil {
			return QzoneMsgListResult{}, err
		}
		images := []string{}
		if picValue, exists := emotion["pic"]; exists && picValue != nil {
			pictures, ok := array(picValue)
			if !ok {
				return QzoneMsgListResult{}, errors.New("qzone msglist pic must be an array")
			}
			for _, picEntry := range pictures {
				pic, ok := object(picEntry)
				if !ok {
					return QzoneMsgListResult{}, errors.New("qzone msglist pic entry must be an object")
				}
				for _, key := range []string{"url3", "url2", "url1", "smallurl"} {
					if image, _ := pic[key].(string); image != "" {
						images = append(images, image)
						break
					}
				}
			}
		}
		result.MsgList = append(result.MsgList, QzoneEmotion{TID: tid, Content: content, Time: created, CommentNum: comments, IsPrivate: secret != 0, Images: images})
	}
	return result, nil
}

// qzoneMsgCodeError implements the list/publish response contract from
// SnowLuma: only a nonzero primary code is a service failure. Their subcode is
// deliberately not inspected; sibling QZone operations still use qzoneCodeError.
func qzoneMsgCodeError(operation string, response JSONObject) error {
	value, exists := response["code"]
	if !exists {
		return nil
	}
	code, ok := int64Value(value)
	if !ok {
		return fmt.Errorf("%s failed: invalid code", operation)
	}
	if code != 0 {
		return fmt.Errorf("%s failed: code=%d %s", operation, code, responseMessage(response))
	}
	return nil
}

// qzoneSubcodeFirstCodeError preserves the blacklist/update response contract:
// a failing subcode is reported before the primary code, unlike sibling CGIs.
func qzoneSubcodeFirstCodeError(operation string, response JSONObject) error {
	if value, exists := response["subcode"]; exists {
		subcode, ok := int64Value(value)
		if !ok {
			return fmt.Errorf("%s failed: invalid subcode", operation)
		}
		if subcode != 0 {
			return fmt.Errorf("%s failed: subcode=%d %s", operation, subcode, responseMessage(response))
		}
	}
	return qzoneCodeError(operation, response)
}

// GetQzoneMsgList gets personal-space posts. num=0 selects 20. A route-specific
// -10000 response is retried once through user.qzone.qq.com.
func (c *Client) GetQzoneMsgList(ctx context.Context, targetUIN string, pos, num int) (*QzoneMsgListResult, error) {
	if num == 0 {
		num = 20
	}
	if pos < 0 || num < 1 {
		return nil, errors.New("qzone msglist pos/num is invalid")
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	query := url.Values{
		"uin": {targetUIN}, "ftype": {"0"}, "sort": {"0"}, "pos": {strconv.Itoa(pos)}, "num": {strconv.Itoa(num)},
		"replynum": {"100"}, "g_tk": {BKN(cookies)}, "callback": {"_preloadCallback"}, "code_version": {"1"},
		"format": {"jsonp"}, "need_private_comment": {"1"},
	}
	body, err := c.text(ctx, http.MethodGet, withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_msglist_v6"), query), nil, cookieHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	response, err := ParseQzoneJSON(body)
	if err != nil {
		return nil, err
	}
	if code, ok := int64Value(response["code"]); ok && code == -10000 {
		query = url.Values{
			"uin": {targetUIN}, "ftype": {"0"}, "sort": {"0"}, "pos": {strconv.Itoa(pos)}, "num": {strconv.Itoa(num)},
			"g_tk": {BKN(cookies)}, "code_version": {"1"}, "format": {"json"},
		}
		headers := cookieHeader(cookies)
		headers.Set("Referer", endpoint(c.endpoints.QzoneUser, targetUIN))
		body, err = c.text(ctx, http.MethodGet, withQuery(endpoint(c.endpoints.QzoneUser, "/proxy/domain/taotao.qq.com/cgi-bin/emotion_cgi_msglist_v6"), query), nil, headers, requestOptions{})
		if err != nil {
			return nil, err
		}
		response, err = ParseQzoneJSON(body)
		if err != nil {
			return nil, err
		}
	}
	if err := qzoneMsgCodeError("qzone msglist", response); err != nil {
		return nil, err
	}
	result, err := mapQzoneMsgList(response)
	if err != nil {
		return nil, fmt.Errorf("%w: %.200s", err, body)
	}
	return &result, nil
}

// QzoneRichOptions binds richType and richval for publish/comment operations.
type QzoneRichOptions struct {
	RichType *int
	RichVal  string
}

func validateRichOptions(options QzoneRichOptions) error {
	if (options.RichType == nil) != (strings.TrimSpace(options.RichVal) == "") {
		return errors.New("richType and richval must be provided together")
	}
	if options.RichType != nil && *options.RichType < 1 {
		return errors.New("richType must be a positive integer")
	}
	return nil
}

// QzonePublishOptions controls rich content and visibility.
type QzonePublishOptions struct {
	Rich       QzoneRichOptions
	UGCRight   int
	TargetUINs string
}

// QzonePublishResult contains the server-assigned post id and time.
type QzonePublishResult struct {
	TID  string `json:"tid"`
	Time int64  `json:"time"`
}

func normalizeUGCRight(right int) (int, error) {
	if right == 0 {
		right = 1
	}
	switch right {
	case 1, 4, 16, 64, 128:
		return right, nil
	default:
		return 0, errors.New("ugc_right must be one of 1, 4, 16, 64, 128")
	}
}

var decimalUIN = regexp.MustCompile(`^[0-9]+$`)

func normalizeTargetUINs(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	seen := map[string]bool{}
	ordered := []string{}
	for _, part := range strings.Split(raw, "|") {
		uin := strings.TrimSpace(part)
		if uin == "" {
			continue
		}
		if !decimalUIN.MatchString(uin) {
			return "", errors.New("target_uins must contain QQ numbers separated by |")
		}
		if !seen[uin] {
			seen[uin] = true
			ordered = append(ordered, uin)
		}
	}
	return strings.Join(ordered, "|"), nil
}

func visibilityTargets(right int, raw string) (string, error) {
	if right != 16 && right != 128 {
		return "", nil
	}
	targets, err := normalizeTargetUINs(raw)
	if err != nil {
		return "", err
	}
	if targets == "" {
		return "", errors.New("target_uins is required when ugc_right is 16 or 128")
	}
	return targets, nil
}

// PublishQzoneMsg publishes a text or rich (for example image) post.
func (c *Client) PublishQzoneMsg(ctx context.Context, hostUIN, content string, options QzonePublishOptions) (*QzonePublishResult, error) {
	if content == "" {
		return nil, errors.New("content is required")
	}
	if err := validateRichOptions(options.Rich); err != nil {
		return nil, err
	}
	right, err := normalizeUGCRight(options.UGCRight)
	if err != nil {
		return nil, err
	}
	targets, err := visibilityTargets(right, options.TargetUINs)
	if err != nil {
		return nil, err
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	richType := ""
	if options.Rich.RichType != nil {
		richType = strconv.Itoa(*options.Rich.RichType)
	}
	form := url.Values{
		"syn_tweet_verson": {"1"}, "paramstr": {"1"}, "pic_template": {""}, "richtype": {richType}, "richval": {options.Rich.RichVal},
		"special_url": {""}, "subrichtype": {""}, "con": {content}, "feedversion": {"1"}, "ver": {"1"},
		"ugc_right": {strconv.Itoa(right)}, "to_sign": {"0"}, "who": {"1"}, "hostuin": {hostUIN}, "code_version": {"1"},
		"format": {"json"}, "qzreferrer": {endpoint(c.endpoints.QzoneUser, hostUIN)},
	}
	if targets != "" {
		form.Set("allow_uins", targets)
	}
	api := withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_publish_v6"), url.Values{"g_tk": {BKN(cookies)}})
	body, err := c.text(ctx, http.MethodPost, api, []byte(form.Encode()), formHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	response, err := ParseQzoneJSON(body)
	if err != nil {
		return nil, err
	}
	if err := qzoneMsgCodeError("qzone publish", response); err != nil {
		return nil, err
	}
	tid, _ := stringOrNumber(response["t1_tid"])
	if tid == "" {
		tid, _ = stringOrNumber(response["tid"])
	}
	if tid == "" {
		return nil, errors.New("发表说说失败：响应缺少 tid")
	}
	publishTime := int64(0)
	if _, exists := response["t1_time"]; exists {
		publishTime, err = optionalInt(response, "t1_time", 0)
	} else {
		publishTime, err = optionalInt(response, "now", 0)
	}
	if err != nil {
		return nil, errors.New("qzone publish returned an invalid time")
	}
	return &QzonePublishResult{TID: tid, Time: publishTime}, nil
}

// DeleteQzoneMsg deletes one of the caller's own posts.
func (c *Client) DeleteQzoneMsg(ctx context.Context, hostUIN, tid string) error {
	if tid == "" {
		return errors.New("tid is required")
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return err
	}
	form := url.Values{
		"hostuin": {hostUIN}, "tid": {tid}, "t1_source": {"1"}, "code_version": {"1"}, "format": {"fs"},
		"qzreferrer": {endpoint(c.endpoints.QzoneUser, hostUIN)},
	}
	api := withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_delete_v6"), url.Values{"g_tk": {BKN(cookies)}})
	body, err := c.text(ctx, http.MethodPost, api, []byte(form.Encode()), formHeader(cookies), requestOptions{})
	if err != nil {
		return err
	}
	response, err := ParseQzoneJSON(body)
	if err != nil {
		return err
	}
	return qzoneCodeError("qzone delete", response)
}

// SetQzoneLike likes or unlikes a mood post (appid 311).
func (c *Client) SetQzoneLike(ctx context.Context, opUIN, targetUIN, tid string, like bool, abstime int64) error {
	if tid == "" {
		return errors.New("tid is required")
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return err
	}
	cgi := "internal_dolike_app"
	verb := "like"
	if !like {
		cgi = "internal_unlike_app"
		verb = "unlike"
	}
	unikey := "http://user.qzone.qq.com/" + targetUIN + "/mood/" + tid
	form := url.Values{
		"qzreferrer": {endpoint(c.endpoints.QzoneUser, opUIN)}, "opuin": {opUIN}, "unikey": {unikey}, "curkey": {unikey},
		"appid": {"311"}, "typeid": {"0"}, "abstime": {strconv.FormatInt(abstime, 10)}, "fid": {tid}, "from": {"1"},
		"active": {"0"}, "fupdate": {"1"}, "format": {"json"},
	}
	api := withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/w.qzone.qq.com/cgi-bin/likes/"+cgi), url.Values{"g_tk": {BKN(cookies)}})
	body, err := c.text(ctx, http.MethodPost, api, []byte(form.Encode()), formHeader(cookies), requestOptions{})
	if err != nil {
		return err
	}
	response, err := ParseQzoneJSON(body)
	if err != nil {
		return err
	}
	return qzoneCodeError("qzone "+verb, response)
}

// QzoneUploadImageResult contains both the direct URL and publish richval.
type QzoneUploadImageResult struct {
	RichVal string `json:"richval"`
	URL     string `json:"url"`
	AlbumID string `json:"albumid"`
	LLoc    string `json:"lloc"`
	Type    int64  `json:"type"`
	Width   int64  `json:"width"`
	Height  int64  `json:"height"`
}

var base64Chars = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)

func normalizeQzoneImageBase64(input string) (string, error) {
	text := strings.TrimSpace(input)
	if len(text) >= 9 && strings.EqualFold(text[:9], "base64://") {
		text = strings.TrimSpace(text[9:])
	}
	if len(text) >= 5 && strings.EqualFold(text[:5], "data:") {
		comma := strings.IndexByte(text, ',')
		if comma < 0 {
			return "", errors.New("imageBase64 data URI is missing base64 payload")
		}
		text = text[comma+1:]
	}
	compact := strings.NewReplacer(" ", "+", "\r", "", "\n", "", "\t", "").Replace(text)
	if compact == "" {
		return "", errors.New("imageBase64 is required")
	}
	if !base64Chars.MatchString(compact) {
		return "", errors.New("imageBase64 is not valid base64")
	}
	unpadded := strings.TrimRight(compact, "=")
	if len(unpadded)%4 == 1 {
		return "", errors.New("imageBase64 is not valid base64")
	}
	normalized := unpadded + strings.Repeat("=", (4-len(unpadded)%4)%4)
	decoded, err := base64.StdEncoding.DecodeString(normalized)
	if err != nil {
		return "", errors.New("imageBase64 is not valid base64")
	}
	if len(decoded) == 0 {
		return "", errors.New("imageBase64 is empty")
	}
	return normalized, nil
}

// UploadQzoneImage uploads base64 image bytes to Qzone hosting.
func (c *Client) UploadQzoneImage(ctx context.Context, hostUIN, imageBase64 string) (*QzoneUploadImageResult, error) {
	normalized, err := normalizeQzoneImageBase64(imageBase64)
	if err != nil {
		return nil, err
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	bkn := BKN(cookies)
	form := url.Values{
		"filename": {"filename"}, "uin": {hostUIN}, "skey": {cookies["skey"]}, "zzpaneluin": {hostUIN}, "p_uin": {hostUIN},
		"p_skey": {cookies["p_skey"]}, "uploadtype": {"1"}, "albumtype": {"7"}, "exttype": {"0"}, "refer": {"shuoshuo"},
		"output_type": {"jsonhtml"}, "charset": {"utf-8"}, "output_charset": {"utf-8"}, "upload_hd": {"1"},
		"hd_width": {"2048"}, "hd_height": {"10000"}, "hd_quality": {"96"},
		"backUrls": {"http://upbak.photo.qzone.qq.com/cgi-bin/upload/cgi_upload_image,http://119.147.64.75/cgi-bin/upload/cgi_upload_image&url=https://up.qzone.qq.com/cgi-bin/upload/cgi_upload_image?g_tk=" + bkn},
		"base64":   {"1"}, "jsonhtml_callback": {"callback"}, "picfile": {normalized},
		"qzreferrer": {endpoint(c.endpoints.QzoneUser, hostUIN+"/main")},
	}
	api := withQuery(endpoint(c.endpoints.QzoneUpload, "/cgi-bin/upload/cgi_upload_image"), url.Values{"g_tk": {bkn}})
	body, err := c.text(ctx, http.MethodPost, api, []byte(form.Encode()), formHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	if callback := strings.Index(body, "callback"); callback >= 0 {
		body = body[callback:]
	}
	response, err := ParseQzoneJSON(body)
	if err != nil {
		return nil, err
	}
	if err := qzoneCodeError("qzone upload image", response); err != nil {
		return nil, err
	}
	data, ok := childObject(response, "data")
	albumID, _ := data["albumid"].(string)
	lloc, _ := data["lloc"].(string)
	imageURL, _ := data["url"].(string)
	if !ok || albumID == "" || lloc == "" || imageURL == "" {
		return nil, errors.New("上传图片失败:响应缺少必要字段")
	}
	imageType, err := optionalInt(data, "type", 0)
	if err != nil {
		return nil, err
	}
	height, err := optionalInt(data, "height", 0)
	if err != nil {
		return nil, err
	}
	width, err := optionalInt(data, "width", 0)
	if err != nil {
		return nil, err
	}
	richVal := fmt.Sprintf(",%s,%s,%s,%d,%d,%d,,%d,%d", albumID, lloc, lloc, imageType, height, width, height, width)
	return &QzoneUploadImageResult{RichVal: richVal, URL: imageURL, AlbumID: albumID, LLoc: lloc, Type: imageType, Width: width, Height: height}, nil
}

// UploadQzoneImageFromSource loads base64://, file://, http:// or https://
// sources with a 32 MiB bound, then calls UploadQzoneImage.
func (c *Client) UploadQzoneImageFromSource(ctx context.Context, hostUIN, source string) (*QzoneUploadImageResult, error) {
	if len(source) >= 9 && strings.EqualFold(source[:9], "base64://") {
		return c.UploadQzoneImage(ctx, hostUIN, source)
	}
	parsed, err := url.Parse(source)
	if err != nil {
		return nil, err
	}
	var data []byte
	switch parsed.Scheme {
	case "file":
		path, err := url.PathUnescape(parsed.Path)
		if err != nil {
			return nil, err
		}
		if parsed.Host != "" && parsed.Host != "localhost" {
			path = "//" + parsed.Host + path
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if info.Size() > 32*1024*1024 {
			return nil, errors.New("qzone image source exceeds 32 MiB")
		}
		data, err = os.ReadFile(path)
		if err != nil {
			return nil, err
		}
	case "http", "https":
		data, err = c.do(ctx, http.MethodGet, source, nil, nil, requestOptions{timeout: 30 * time.Second, maxBytes: 32 * 1024 * 1024})
		if err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("unsupported qzone image source")
	}
	return c.UploadQzoneImage(ctx, hostUIN, base64.StdEncoding.EncodeToString(data))
}

// QzoneCommentResult contains a best-effort ordinary comment id.
type QzoneCommentResult struct {
	CommentID string `json:"comment_id"`
}

// CommentQzoneMsg comments on a mood post. Image comments use direct image
// URLs in RichVal (not the richval used when publishing).
func (c *Client) CommentQzoneMsg(ctx context.Context, selfUIN, hostUIN, tid, content string, rich QzoneRichOptions) (*QzoneCommentResult, error) {
	if tid == "" {
		return nil, errors.New("tid is required")
	}
	if content == "" {
		return nil, errors.New("content is required")
	}
	if err := validateRichOptions(rich); err != nil {
		return nil, err
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	richType := ""
	if rich.RichType != nil {
		richType = strconv.Itoa(*rich.RichType)
	}
	form := url.Values{
		"qzreferrer": {endpoint(c.endpoints.QzoneUser, selfUIN)}, "inCharset": {"utf-8"}, "outCharset": {"utf-8"},
		"hostUin": {hostUIN}, "format": {"json"}, "ref": {"feeds"}, "topicId": {hostUIN + "_" + tid + "__1"},
		"feedsType": {"100"}, "private": {"0"}, "paramstr": {"1"}, "richtype": {richType}, "richval": {rich.RichVal},
		"isSignIn": {""}, "uin": {selfUIN}, "content": {content}, "plat": {"qzone"}, "source": {"ic"}, "platformid": {"52"},
	}
	api := withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_re_feeds"), url.Values{"g_tk": {BKN(cookies)}})
	body, err := c.text(ctx, http.MethodPost, api, []byte(form.Encode()), formHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	response, err := ParseQzoneJSON(body)
	if err != nil {
		return nil, err
	}
	if err := qzoneCodeError("qzone comment", response); err != nil {
		return nil, err
	}
	commentID, _ := stringOrNumber(response["commentid"])
	if commentID == "" {
		commentID, _ = stringOrNumber(response["commentId"])
	}
	return &QzoneCommentResult{CommentID: commentID}, nil
}

// QzoneReplyAddress optionally addresses an author inside the parent thread.
type QzoneReplyAddress struct {
	UIN  string
	Name string
}

// QzoneReplyTarget identifies the top-level parent comment.
type QzoneReplyTarget struct {
	CommentID  string
	CommentUIN string
	ReplyTo    *QzoneReplyAddress
}

// QzoneReplyResult is an accepted reply with explicit parent identity.
type QzoneReplyResult struct {
	CommentID        string `json:"comment_id"`
	ParentCommentID  string `json:"parent_comment_id"`
	ParentCommentUIN int64  `json:"parent_comment_uin"`
}

func positiveSafeUIN(value string) (int64, bool) {
	if !regexp.MustCompile(`^[1-9][0-9]*$`).MatchString(value) {
		return 0, false
	}
	n, err := strconv.ParseInt(value, 10, 53)
	return n, err == nil && n > 0
}

// ReplyQzoneComment posts a threaded reply and requires a valid server reply
// id; an accepted response without one cannot be reported as successful.
func (c *Client) ReplyQzoneComment(ctx context.Context, selfUIN, hostUIN, tid, content string, target QzoneReplyTarget) (*QzoneReplyResult, error) {
	if _, ok := positiveSafeUIN(selfUIN); !ok {
		return nil, errors.New("selfUin must be a positive safe integer")
	}
	if _, ok := positiveSafeUIN(hostUIN); !ok {
		return nil, errors.New("hostUin must be a positive safe integer")
	}
	parentUIN, ok := positiveSafeUIN(target.CommentUIN)
	if !ok {
		return nil, errors.New("commentUin must be a positive safe integer")
	}
	if strings.TrimSpace(tid) == "" || strings.TrimSpace(content) == "" || strings.TrimSpace(target.CommentID) == "" {
		return nil, errors.New("tid, content and commentId must not be blank")
	}
	replyContent := content
	if target.ReplyTo != nil {
		if _, ok := positiveSafeUIN(target.ReplyTo.UIN); !ok || strings.TrimSpace(target.ReplyTo.Name) == "" {
			return nil, errors.New("replyTo requires a positive safe integer uin and a non-blank name")
		}
		name := strings.TrimSpace(target.ReplyTo.Name)
		name = strings.NewReplacer("%", "%25", ",", "%2C", "}", "%7D").Replace(name)
		replyContent = "@{uin:" + target.ReplyTo.UIN + ",nick:" + name + ",auto:1} " + content
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	form := url.Values{
		"uin": {selfUIN}, "hostUin": {hostUIN}, "hostuin": {selfUIN}, "topicId": {hostUIN + "_" + tid},
		"commentId": {target.CommentID}, "commentUin": {target.CommentUIN}, "content": {replyContent},
		"inCharset": {"utf-8"}, "outCharset": {"utf-8"}, "ref": {""}, "code_version": {"1"}, "format": {"fs"},
		"qzreferrer": {endpoint(c.endpoints.QzoneUser, hostUIN)},
	}
	api := withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_addreply_ugc"), url.Values{"g_tk": {BKN(cookies)}})
	body, err := c.text(ctx, http.MethodPost, api, []byte(form.Encode()), formHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	response, err := ParseQzoneJSON(body)
	if err != nil {
		return nil, err
	}
	codeValue, exists := response["code"]
	code, valid := safeInteger(codeValue)
	if !exists || !valid {
		return nil, errors.New("invalid qzone reply response: missing or invalid code; check delivery before retrying")
	}
	subcode := int64(0)
	if value, exists := response["subcode"]; exists {
		var valid bool
		subcode, valid = safeInteger(value)
		if !valid {
			return nil, errors.New("invalid qzone reply response: invalid subcode; check delivery before retrying")
		}
	}
	if code != 0 || subcode != 0 {
		return nil, fmt.Errorf("qzone reply failed: code=%d subcode=%d %s", code, subcode, responseMessage(response))
	}
	data, ok := childObject(response, "data")
	if !ok {
		return nil, errors.New("qzone reply accepted but returned an invalid reply ID; check delivery before retrying")
	}
	var id string
	switch value := data["id"].(type) {
	case string:
		if strings.TrimSpace(value) == "" {
			return nil, errors.New("qzone reply accepted but returned an invalid reply ID; check delivery before retrying")
		}
		id = value
	case json.Number:
		if _, ok := nonNegativeSafeInteger(value); !ok {
			return nil, errors.New("qzone reply accepted but returned an invalid reply ID; check delivery before retrying")
		}
		id = value.String()
	default:
		return nil, errors.New("qzone reply accepted but returned an invalid reply ID; check delivery before retrying")
	}
	return &QzoneReplyResult{CommentID: id, ParentCommentID: target.CommentID, ParentCommentUIN: parentUIN}, nil
}

var blackNamePattern = regexp.MustCompile(`\{\s*name\s*:`)

// SetQzoneBlack adds or removes a user from the caller's Qzone blacklist.
func (c *Client) SetQzoneBlack(ctx context.Context, selfUIN, targetUIN string, ban bool) error {
	if targetUIN == "" {
		return errors.New("targetUin is required")
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return err
	}
	action := "2"
	verb := "unban"
	if ban {
		action = "1"
		verb = "ban"
	}
	form := url.Values{
		"uin": {selfUIN}, "act_uin": {targetUIN}, "action": {action}, "fupdate": {"1"},
		"qzreferrer": {endpoint(c.endpoints.QzoneUser, selfUIN+"/main")},
	}
	api := withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/w.qzone.qq.com/cgi-bin/right/cgi_black_action_new"), url.Values{"g_tk": {BKN(cookies)}})
	body, err := c.text(ctx, http.MethodPost, api, []byte(form.Encode()), formHeader(cookies), requestOptions{})
	if err != nil {
		return err
	}
	response, err := ParseQzoneJSON(blackNamePattern.ReplaceAllString(body, `{"name":`))
	if err != nil {
		return fmt.Errorf("qzone %s failed: %.300s", verb, strings.TrimSpace(body))
	}
	return qzoneSubcodeFirstCodeError("qzone "+verb, response)
}
