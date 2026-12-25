package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"mime/multipart"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

const (
	GroupNoticeTypeNormal     = 1
	GroupNoticeTypeNewMembers = 20
)

// IntOption returns a pointer for optional numeric API fields.
func IntOption(value int) *int { return &value }

// BoolOption returns a pointer for optional boolean API fields.
func BoolOption(value bool) *bool { return &value }

// GroupNoticeOptions controls announcement publishing. Nil binary options use
// SnowLuma's defaults: edit card, tip window and confirmation are all 1.
type GroupNoticeOptions struct {
	Pinned           *int
	Type             int
	SendToNewMembers *bool
	IsShowEditCard   *int
	TipWindowType    *int // QQ semantics: 0 shows the popup, 1 suppresses it.
	ConfirmRequired  *int
	PicID            string
	ImageWidth       float64
	ImageHeight      float64
}

// ResolvedGroupNoticeOptions is the validated request mode.
type ResolvedGroupNoticeOptions struct {
	Pinned           int
	Type             int
	SendToNewMembers bool
	IsShowEditCard   int
	TipWindowType    int
	ConfirmRequired  int
	PicID            string
	ImageWidth       float64
	ImageHeight      float64
}

func binaryOption(name string, value *int, fallback int) (int, error) {
	if value == nil {
		return fallback, nil
	}
	if *value != 0 && *value != 1 {
		return 0, fmt.Errorf("%s must be 0 or 1, received %d", name, *value)
	}
	return *value, nil
}

// ResolveGroupNoticeOptions validates option combinations before any I/O.
func ResolveGroupNoticeOptions(options GroupNoticeOptions) (ResolvedGroupNoticeOptions, error) {
	if options.Type != 0 && options.Type != GroupNoticeTypeNormal && options.Type != GroupNoticeTypeNewMembers {
		return ResolvedGroupNoticeOptions{}, fmt.Errorf("type must be %d (regular) or %d (new members), received %d", GroupNoticeTypeNormal, GroupNoticeTypeNewMembers, options.Type)
	}
	semanticType := 0
	if options.SendToNewMembers != nil {
		semanticType = GroupNoticeTypeNormal
		if *options.SendToNewMembers {
			semanticType = GroupNoticeTypeNewMembers
		}
	}
	if options.Type != 0 && semanticType != 0 && options.Type != semanticType {
		return ResolvedGroupNoticeOptions{}, fmt.Errorf("sendToNewMembers=%t conflicts with type=%d", *options.SendToNewMembers, options.Type)
	}
	typeValue := options.Type
	if typeValue == 0 {
		typeValue = semanticType
	}
	if typeValue == 0 {
		typeValue = GroupNoticeTypeNormal
	}
	pinned, err := binaryOption("pinned", options.Pinned, 0)
	if err != nil {
		return ResolvedGroupNoticeOptions{}, err
	}
	editCard, err := binaryOption("isShowEditCard", options.IsShowEditCard, 1)
	if err != nil {
		return ResolvedGroupNoticeOptions{}, err
	}
	tipWindow, err := binaryOption("tipWindowType", options.TipWindowType, 1)
	if err != nil {
		return ResolvedGroupNoticeOptions{}, err
	}
	confirm, err := binaryOption("confirmRequired", options.ConfirmRequired, 1)
	if err != nil {
		return ResolvedGroupNoticeOptions{}, err
	}
	width, height := options.ImageWidth, options.ImageHeight
	if width == 0 {
		width = 540
	}
	if height == 0 {
		height = 300
	}
	if !finitePositive(width) || !finitePositive(height) {
		return ResolvedGroupNoticeOptions{}, fmt.Errorf("group notice image dimensions must be positive finite numbers, received %vx%v", width, height)
	}
	return ResolvedGroupNoticeOptions{
		Pinned: pinned, Type: typeValue, SendToNewMembers: typeValue == GroupNoticeTypeNewMembers,
		IsShowEditCard: editCard, TipWindowType: tipWindow, ConfirmRequired: confirm,
		PicID: options.PicID, ImageWidth: width, ImageHeight: height,
	}, nil
}

// GroupNoticeImage is the server-assigned image metadata.
type GroupNoticeImage struct {
	ID     string `json:"id"`
	Width  int64  `json:"w"`
	Height int64  `json:"h"`
}

// GroupNoticeFeed is one announcement returned by list_announce.
type GroupNoticeFeed struct {
	FID      string
	UIN      int64
	Time     int64
	Type     int64
	Pinned   int64
	Text     string
	Pics     []GroupNoticeImage
	Settings JSONObject
	Raw      JSONObject
}

// GroupNoticeResult is one raw list page.
type GroupNoticeResult struct {
	EC        int64
	EM        string
	NextIndex int64
	Feeds     []GroupNoticeFeed
	NewMember []GroupNoticeFeed
	Raw       JSONObject
}

// GroupNoticeWriteResult preserves the write response and new announcement id.
type GroupNoticeWriteResult struct {
	EC     int64
	EM     string
	NewFID string
	Raw    JSONObject
}

// GroupAnnouncement is the normalized Acidify-compatible announcement shape.
type GroupAnnouncement struct {
	GroupUIN        int64
	AnnouncementID  string
	SenderID        int64
	Time            int64
	Content         string
	ImageURL        string
	ShowEditCard    bool
	ShowTipWindow   bool
	ConfirmRequired bool
	IsPinned        bool
	ShowToNewMember bool
}

// GroupNoticeImageURL builds the public CDN URL for a server picture id.
func GroupNoticeImageURL(id string) (string, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return "", errors.New("group notice image id is empty")
	}
	if strings.ContainsAny(trimmed, "/?# \t\r\n") {
		return "", errors.New("group notice image id is malformed")
	}
	return "https://gdynamic.qpic.cn/gdynamic/" + url.PathEscape(trimmed) + "/0", nil
}

func (c *Client) noticeTokens(cookies map[string]string) (bodyBKN, urlBKN string) {
	skey := cookies["skey"]
	if c.profile == ProtocolAcidify {
		// AbstractBot.withBkn always delegates to getCsrfToken(), which hashes
		// SKey rather than p_skey.
		return CalculateBKN(skey), CalculateBKN(skey)
	}
	pskey := cookies["p_skey"]
	if pskey == "" {
		pskey = skey
	}
	return CalculateBKN(skey), CalculateBKN(pskey)
}

func noticeSettings(options ResolvedGroupNoticeOptions) string {
	data, _ := json.Marshal(JSONObject{
		"is_show_edit_card": options.IsShowEditCard,
		"tip_window_type":   options.TipWindowType,
		"confirm_required":  options.ConfirmRequired,
	})
	return string(data)
}

// SetGroupNotice publishes a regular or new-member announcement. As in
// SnowLuma's HTTP helper, a parsed nonzero ec is returned to the caller rather
// than rejected here; higher-level announcement operations check EC themselves.
func (c *Client) SetGroupNotice(ctx context.Context, groupCode, content string, options GroupNoticeOptions) (*GroupNoticeWriteResult, error) {
	resolved, err := ResolveGroupNoticeOptions(options)
	if err != nil {
		return nil, err
	}
	cookies, err := c.getCookies(ctx, "qun.qq.com")
	if err != nil {
		return nil, err
	}
	bodyBKN, urlBKN := c.noticeTokens(cookies)
	form := url.Values{
		"qid": {groupCode}, "bkn": {bodyBKN}, "text": {content},
		"pinned": {strconv.Itoa(resolved.Pinned)}, "type": {strconv.Itoa(resolved.Type)},
		"settings": {noticeSettings(resolved)},
	}
	if resolved.PicID != "" {
		form.Set("pic", resolved.PicID)
		form.Set("imgWidth", strconv.FormatFloat(resolved.ImageWidth, 'f', -1, 64))
		form.Set("imgHeight", strconv.FormatFloat(resolved.ImageHeight, 'f', -1, 64))
	}
	path := "/cgi-bin/announce/add_qun_notice"
	if resolved.SendToNewMembers {
		path = "/cgi-bin/announce/add_qun_instruction"
	}
	value, err := c.json(ctx, http.MethodPost, withQuery(endpoint(c.endpoints.QunWeb, path), url.Values{"bkn": {urlBKN}}), []byte(form.Encode()), formHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	response, ok := object(value)
	if !ok {
		return nil, errors.New("group notice publish returned a non-object response")
	}
	var code int64
	ec, exists := response["ec"]
	if !exists {
		if c.profile != ProtocolAcidify {
			return nil, errors.New("group notice publish response is missing ec")
		}
	} else {
		var ok bool
		code, ok = int64Value(ec)
		if !ok {
			return nil, fmt.Errorf("group notice publish returned an invalid ec: %v", ec)
		}
	}
	newFID, _ := response["new_fid"].(string)
	return &GroupNoticeWriteResult{EC: code, EM: responseMessage(response), NewFID: newFID, Raw: response}, nil
}

func parseNoticeImages(value any) ([]GroupNoticeImage, error) {
	if value == nil {
		return []GroupNoticeImage{}, nil
	}
	items, ok := array(value)
	if !ok {
		return nil, errors.New("group notice pics must be an array")
	}
	images := make([]GroupNoticeImage, 0, len(items))
	for _, entry := range items {
		item, ok := object(entry)
		if !ok {
			return nil, errors.New("group notice pic must be an object")
		}
		id, err := requiredString(item, "id")
		if err != nil {
			return nil, err
		}
		width, err := optionalInt(item, "w", 0)
		if err != nil {
			return nil, err
		}
		height, err := optionalInt(item, "h", 0)
		if err != nil {
			return nil, err
		}
		images = append(images, GroupNoticeImage{ID: id, Width: width, Height: height})
	}
	return images, nil
}

func parseNoticeCollection(value any, profile ProtocolProfile) ([]GroupNoticeFeed, error) {
	if value == nil {
		return []GroupNoticeFeed{}, nil
	}
	var entries []any
	if list, ok := array(value); ok {
		entries = list
	} else if record, ok := object(value); ok {
		keys := make([]string, 0, len(record))
		for key := range record {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			entries = append(entries, record[key])
		}
	} else {
		return nil, errors.New("group notice feeds must be an array or object")
	}
	acidify := profile == ProtocolAcidify
	feeds := make([]GroupNoticeFeed, 0, len(entries))
	for _, entry := range entries {
		raw, ok := object(entry)
		if !ok {
			return nil, errors.New("group notice feed must be an object")
		}
		var fid string
		var err error
		if !acidify {
			fid, err = requiredString(raw, "fid")
			if err != nil || fid == "" {
				return nil, errors.New("group notice feed is missing fid")
			}
		} else if _, exists := raw["fid"]; exists {
			fid, err = requiredString(raw, "fid")
			if err != nil {
				return nil, err
			}
		}
		uin, err := optionalInt(raw, "u", 0)
		if err != nil {
			return nil, err
		}
		pubTime, err := optionalInt(raw, "pubt", 0)
		if err != nil {
			return nil, err
		}
		typeValue, err := optionalInt(raw, "type", 0)
		if err != nil {
			return nil, err
		}
		pinned, err := optionalInt(raw, "pinned", 0)
		if err != nil {
			return nil, err
		}
		message := JSONObject{}
		if rawMessage, exists := raw["msg"]; exists {
			message, ok = object(rawMessage)
			if !ok {
				return nil, fmt.Errorf("group notice feed %s is missing msg", fid)
			}
		} else if !acidify {
			return nil, fmt.Errorf("group notice feed %s is missing msg", fid)
		}
		var text string
		if _, exists := message["text"]; exists || !acidify {
			text, err = requiredString(message, "text")
			if err != nil {
				return nil, err
			}
		}
		images, err := parseNoticeImages(message["pics"])
		if err != nil {
			return nil, err
		}
		settingsValue, hasSettings := raw["settings"]
		if !hasSettings && !acidify {
			return nil, fmt.Errorf("group notice feed %s is missing settings", fid)
		}
		var settings JSONObject
		if acidify {
			settings = JSONObject{}
		}
		if rawSettings, ok := object(settingsValue); ok {
			settings = rawSettings
		}
		feeds = append(feeds, GroupNoticeFeed{
			FID: fid, UIN: uin, Time: pubTime, Type: typeValue, Pinned: pinned, Text: text,
			Pics: images, Settings: settings, Raw: raw,
		})
	}
	return feeds, nil
}

// GetGroupNotice reads one announcement page (start=-1 selects the first).
// A parsed nonzero ec is preserved in the result, matching SnowLuma's raw HTTP
// contract. GetGroupAnnouncements is the error-checking Acidify operation.
func (c *Client) GetGroupNotice(ctx context.Context, groupCode string, start, count int) (*GroupNoticeResult, error) {
	if count == 0 {
		count = 20
	}
	cookies, err := c.getCookies(ctx, "qun.qq.com")
	if err != nil {
		return nil, err
	}
	bodyBKN, urlBKN := c.noticeTokens(cookies)
	form := url.Values{
		"qid": {groupCode}, "bkn": {bodyBKN}, "ft": {"23"}, "s": {strconv.Itoa(start)},
		"n": {strconv.Itoa(count)}, "i": {"1"}, "ni": {"1"},
	}
	value, err := c.json(ctx, http.MethodPost, withQuery(endpoint(c.endpoints.QunWeb, "/cgi-bin/announce/list_announce"), url.Values{"bkn": {urlBKN}}), []byte(form.Encode()), func() http.Header {
		h := formHeader(cookies)
		h.Set("Referer", "https://web.qun.qq.com/mannounce/index.html?_wv=1031&_bid=148")
		return h
	}(), requestOptions{})
	if err != nil {
		return nil, err
	}
	response, ok := object(value)
	if !ok {
		return nil, errors.New("group notice list returned a non-object response")
	}
	var ec int64
	ecValue, exists := response["ec"]
	if !exists {
		if c.profile != ProtocolAcidify {
			return nil, errors.New("group notice list response is missing ec")
		}
	} else {
		var ok bool
		ec, ok = int64Value(ecValue)
		if !ok {
			return nil, fmt.Errorf("group notice list returned an invalid ec: %v", ecValue)
		}
	}
	if ec != 0 {
		return &GroupNoticeResult{EC: ec, EM: responseMessage(response), Feeds: []GroupNoticeFeed{}, NewMember: []GroupNoticeFeed{}, Raw: response}, nil
	}
	feeds, err := parseNoticeCollection(response["feeds"], c.profile)
	if err != nil {
		return nil, err
	}
	newMember, err := parseNoticeCollection(response["inst"], c.profile)
	if err != nil {
		return nil, err
	}
	next, err := optionalInt(response, "next_index", 0)
	if err != nil {
		return nil, err
	}
	return &GroupNoticeResult{EC: ec, EM: responseMessage(response), NextIndex: next, Feeds: feeds, NewMember: newMember, Raw: response}, nil
}

func announcementSetting(feed GroupNoticeFeed, key string) bool {
	value, ok := feed.Settings[key]
	if !ok {
		return false
	}
	n, ok := int64Value(value)
	return ok && n == 1
}

func unescapeHttp(value string) string {
	var decoded strings.Builder
	decoded.Grow(len(value))
	for i := 0; i < len(value); {
		if value[i] != '&' {
			decoded.WriteByte(value[i])
			i++
			continue
		}
		semicolonOffset := strings.IndexByte(value[i+1:], ';')
		if semicolonOffset < 0 {
			decoded.WriteByte(value[i])
			i++
			continue
		}
		semicolon := i + 1 + semicolonOffset
		entity := value[i+1 : semicolon]
		var replacement string
		var ok bool
		switch entity {
		case "nbsp":
			replacement, ok = "\u00a0", true
		case "lt":
			replacement, ok = "<", true
		case "gt":
			replacement, ok = ">", true
		case "amp":
			replacement, ok = "&", true
		case "quot":
			replacement, ok = "\"", true
		case "apos":
			replacement, ok = "'", true
		default:
			base := 10
			digits := ""
			if strings.HasPrefix(entity, "#x") || strings.HasPrefix(entity, "#X") {
				base, digits = 16, entity[2:]
			} else if strings.HasPrefix(entity, "#") {
				digits = entity[1:]
			}
			if digits != "" {
				if number, err := strconv.ParseInt(digits, base, 32); err == nil {
					// Kotlin's Int.toChar keeps the low 16 bits rather than decoding a
					// supplementary Unicode code point.
					replacement, ok = string(rune(uint16(number))), true
				}
			}
		}
		if !ok {
			decoded.WriteByte(value[i])
			i++
			continue
		}
		decoded.WriteString(replacement)
		i = semicolon + 1
	}
	return decoded.String()
}

func normalizeAnnouncement(groupCode string, feed GroupNoticeFeed, profile ProtocolProfile) (GroupAnnouncement, error) {
	groupUIN, err := strconv.ParseInt(groupCode, 10, 64)
	if err != nil {
		return GroupAnnouncement{}, fmt.Errorf("invalid group announcement group code %q: %w", groupCode, err)
	}
	content := html.UnescapeString(feed.Text)
	if profile == ProtocolAcidify {
		content = unescapeHttp(feed.Text)
	}
	result := GroupAnnouncement{
		GroupUIN: groupUIN, AnnouncementID: feed.FID, SenderID: feed.UIN, Time: feed.Time,
		Content: content, ShowEditCard: announcementSetting(feed, "is_show_edit_card"),
		ShowTipWindow: announcementSetting(feed, "tip_window_type"), ConfirmRequired: announcementSetting(feed, "confirm_required"),
		IsPinned: feed.Pinned != 0, ShowToNewMember: feed.Type == GroupNoticeTypeNewMembers,
	}
	if len(feed.Pics) != 0 {
		imageURL, err := GroupNoticeImageURL(feed.Pics[0].ID)
		if err != nil {
			return GroupAnnouncement{}, err
		}
		result.ImageURL = imageURL
	}
	return result, nil
}

// GetGroupAnnouncements follows Acidify's cursor policy, merges regular and
// new-member collections, deduplicates ids and sorts pinned/newest first.
func (c *Client) GetGroupAnnouncements(ctx context.Context, groupCode string) ([]GroupAnnouncement, error) {
	var all []GroupNoticeFeed
	var inst []GroupNoticeFeed
	visited := make(map[int]bool)
	start := -1
	for !visited[start] {
		visited[start] = true
		cookies, err := c.getCookies(ctx, "qun.qq.com")
		if err != nil {
			return nil, err
		}
		bodyBKN, urlBKN := c.noticeTokens(cookies)
		ni := "0"
		if inst == nil {
			ni = "1"
		}
		form := url.Values{"qid": {groupCode}, "ft": {"23"}, "s": {strconv.Itoa(start)}, "n": {"20"}, "ni": {ni}, "i": {"1"}}
		if c.profile != ProtocolAcidify {
			form.Set("bkn", bodyBKN)
		}
		value, err := c.json(ctx, http.MethodPost, withQuery(endpoint(c.endpoints.QunWeb, "/cgi-bin/announce/list_announce"), url.Values{"bkn": {urlBKN}}), []byte(form.Encode()), formHeader(cookies), requestOptions{})
		if err != nil {
			return nil, err
		}
		response, ok := object(value)
		if !ok {
			return nil, errors.New("group notice list returned a non-object response")
		}
		var ec int64
		ecValue, exists := response["ec"]
		if exists {
			var ok bool
			ec, ok = int64Value(ecValue)
			if !ok {
				return nil, fmt.Errorf("group notice list failed: ec=%v em=%s", response["ec"], responseMessage(response))
			}
		} else if c.profile != ProtocolAcidify {
			return nil, fmt.Errorf("group notice list failed: ec=%v em=%s", response["ec"], responseMessage(response))
		}
		if ec != 0 {
			return nil, fmt.Errorf("group notice list failed: ec=%v em=%s", response["ec"], responseMessage(response))
		}
		feeds, err := parseNoticeCollection(response["feeds"], c.profile)
		if err != nil {
			return nil, err
		}
		if inst == nil {
			inst, err = parseNoticeCollection(response["inst"], c.profile)
			if err != nil {
				return nil, err
			}
		}
		all = append(all, feeds...)
		next, err := optionalInt(response, "next_index", 0)
		if err != nil {
			return nil, err
		}
		if next <= 0 || len(feeds) == 0 {
			break
		}
		start = int(next)
	}
	all = append(all, inst...)
	seen := make(map[string]bool)
	unique := all[:0]
	for _, feed := range all {
		if !seen[feed.FID] {
			seen[feed.FID] = true
			unique = append(unique, feed)
		}
	}
	sort.SliceStable(unique, func(i, j int) bool {
		if (unique[i].Pinned != 0) != (unique[j].Pinned != 0) {
			return unique[i].Pinned != 0
		}
		return unique[i].Time > unique[j].Time
	})
	result := make([]GroupAnnouncement, 0, len(unique))
	for _, feed := range unique {
		announcement, err := normalizeAnnouncement(groupCode, feed, c.profile)
		if err != nil {
			return nil, err
		}
		result = append(result, announcement)
	}
	return result, nil
}

// ParseGroupNoticeImageUploadResponse parses SnowLuma's nested JSON contract,
// which replaces only &quot; in the nested image metadata.
func ParseGroupNoticeImageUploadResponse(data string) (GroupNoticeImage, error) {
	return parseGroupNoticeImageUploadResponse(data, ProtocolSnowLuma)
}

func parseGroupNoticeImageUploadResponse(data string, profile ProtocolProfile) (GroupNoticeImage, error) {
	value, err := decodeJSON([]byte(data))
	if err != nil {
		return GroupNoticeImage{}, fmt.Errorf("group notice image upload returned invalid JSON: %w", err)
	}
	response, ok := object(value)
	if !ok {
		return GroupNoticeImage{}, errors.New("group notice image upload returned invalid JSON object")
	}
	ec, ok := int64Value(response["ec"])
	idValue, _ := response["id"].(string)
	if !ok || ec != 0 || idValue == "" {
		return GroupNoticeImage{}, fmt.Errorf("group notice image upload failed: ec=%v em=%v", response["ec"], response["em"])
	}
	metadataJSON := strings.ReplaceAll(idValue, "&quot;", "\"")
	if profile == ProtocolAcidify {
		metadataJSON = unescapeHttp(idValue)
	}
	metadataValue, err := decodeJSON([]byte(metadataJSON))
	if err != nil {
		return GroupNoticeImage{}, fmt.Errorf("group notice image upload returned invalid image metadata JSON: %w", err)
	}
	metadata, ok := object(metadataValue)
	if !ok {
		return GroupNoticeImage{}, errors.New("group notice image upload returned malformed image metadata")
	}
	id, idOK := metadata["id"].(string)
	width, widthOK := int64Value(metadata["w"])
	height, heightOK := int64Value(metadata["h"])
	if !idOK || id == "" || !widthOK || width <= 0 || !heightOK || height <= 0 {
		return GroupNoticeImage{}, errors.New("group notice image upload returned malformed image metadata")
	}
	return GroupNoticeImage{ID: id, Width: width, Height: height}, nil
}

// UploadGroupNoticeImage uploads bytes as multipart/form-data. Empty filename
// and contentType default to image.jpg and image/jpeg respectively.
func (c *Client) UploadGroupNoticeImage(ctx context.Context, image []byte, filename, contentType string) (GroupNoticeImage, error) {
	if len(image) == 0 {
		return GroupNoticeImage{}, errors.New("group notice image is empty")
	}
	cookies, err := c.getCookies(ctx, "qun.qq.com")
	if err != nil {
		return GroupNoticeImage{}, err
	}
	if filename == "" {
		filename = "image.jpg"
	}
	if contentType == "" {
		contentType = "image/jpeg"
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("bkn", CalculateBKN(cookies["skey"]))
	_ = writer.WriteField("source", "troopNotice")
	_ = writer.WriteField("m", "0")
	header := make(map[string][]string)
	header["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name="pic_up"; filename=%q`, filename)}
	header["Content-Type"] = []string{contentType}
	part, err := writer.CreatePart(header)
	if err != nil {
		return GroupNoticeImage{}, err
	}
	if _, err = part.Write(image); err != nil {
		return GroupNoticeImage{}, err
	}
	if err = writer.Close(); err != nil {
		return GroupNoticeImage{}, err
	}
	headers := cookieHeader(cookies)
	headers.Set("Content-Type", writer.FormDataContentType())
	response, err := c.text(ctx, http.MethodPost, endpoint(c.endpoints.QunWeb, "/cgi-bin/announce/upload_img"), body.Bytes(), headers, requestOptions{})
	if err != nil {
		return GroupNoticeImage{}, fmt.Errorf("group notice image upload: %w", err)
	}
	return parseGroupNoticeImageUploadResponse(response, c.profile)
}

// DeleteGroupNotice deletes an announcement using SnowLuma's boolean contract:
// transport, malformed-response and nonzero-ec failures all return false. This
// catch-all also maps context cancellation to false, as the TypeScript helper
// has no separate cancellation channel. Use DeleteGroupNoticeWithError when
// cancellation or the failure cause must remain observable.
func (c *Client) DeleteGroupNotice(ctx context.Context, groupCode, fid string) bool {
	return c.DeleteGroupNoticeWithError(ctx, groupCode, fid) == nil
}

// DeleteGroupNoticeWithError is Acidify's error-returning delete path. Unlike
// DeleteGroupNotice, it preserves transport, parse, service and context errors.
func (c *Client) DeleteGroupNoticeWithError(ctx context.Context, groupCode, fid string) error {
	cookies, err := c.getCookies(ctx, "qun.qq.com")
	if err != nil {
		return err
	}
	bodyBKN, urlBKN := c.noticeTokens(cookies)
	if c.profile == ProtocolAcidify {
		query := url.Values{"bkn": {urlBKN}, "fid": {fid}, "qid": {groupCode}, "ft": {"23"}, "op": {"1"}}
		_, err := c.do(ctx, http.MethodGet, withQuery(endpoint(c.endpoints.QunWeb, "/cgi-bin/announce/del_feed"), query), nil, cookieHeader(cookies), requestOptions{})
		return err
	}
	form := url.Values{"bkn": {bodyBKN}, "fid": {fid}, "qid": {groupCode}}
	value, err := c.json(ctx, http.MethodPost, withQuery(endpoint(c.endpoints.QunWeb, "/cgi-bin/announce/del_feed"), url.Values{"bkn": {urlBKN}}), []byte(form.Encode()), formHeader(cookies), requestOptions{})
	if err != nil {
		return err
	}
	response, ok := object(value)
	if !ok {
		return errors.New("group notice delete returned a non-object response")
	}
	ec, ok := int64Value(response["ec"])
	if !ok || ec != 0 {
		return fmt.Errorf("group notice delete failed: ec=%v em=%s", response["ec"], responseMessage(response))
	}
	return nil
}
