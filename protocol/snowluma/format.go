package snowluma

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"unicode"
)

const (
	maxTextPreview      = 50
	maxReplyBodyPreview = 30
	maxCardTitlePreview = 30
)

// IdentityGroup, IdentityMember and IdentityFriend are the minimal roster
// fields needed by the best-effort log formatters.
type IdentityGroup struct {
	GroupName string
}

type IdentityMember struct {
	Card     string
	Nickname string
}

type IdentityFriend struct {
	Remark   string
	Nickname string
}

// IdentityService is deliberately smaller than an account identity store. A
// nil result means a cache miss; an error or panic degrades to numeric IDs.
type IdentityService interface {
	FindGroup(groupID int64) (*IdentityGroup, error)
	FindGroupMember(groupID, uin int64) (*IdentityMember, error)
	FindFriend(uin int64) (*IdentityFriend, error)
}

// FormatGroup renders [name(id)] when a non-blank group name is cached.
func FormatGroup(identity IdentityService, groupID int64) (result string) {
	result = strconv.FormatInt(groupID, 10)
	if groupID <= 0 {
		return result
	}
	defer func() {
		if recover() != nil {
			result = strconv.FormatInt(groupID, 10)
		}
	}()
	group, err := identity.FindGroup(groupID)
	if err != nil || group == nil {
		return result
	}
	if name := strings.TrimSpace(group.GroupName); name != "" {
		return fmt.Sprintf("[%s(%d)]", name, groupID)
	}
	return result
}

// FormatUser prefers group card, member nickname, friend remark and friend
// nickname in that order. A non-positive UIN uses the first optional UID.
func FormatUser(identity IdentityService, groupID, uin int64, uid ...string) (result string) {
	if uin <= 0 {
		if len(uid) > 0 && uid[0] != "" {
			return uid[0]
		}
		return "0"
	}
	result = strconv.FormatInt(uin, 10)
	defer func() {
		if recover() != nil {
			result = strconv.FormatInt(uin, 10)
		}
	}()
	if groupID > 0 {
		member, err := identity.FindGroupMember(groupID, uin)
		if err != nil {
			return result
		}
		if member != nil {
			name := strings.TrimSpace(member.Card)
			if name == "" {
				name = strings.TrimSpace(member.Nickname)
			}
			if name != "" {
				return fmt.Sprintf("[%s(%d)]", name, uin)
			}
		}
	}
	friend, err := identity.FindFriend(uin)
	if err != nil || friend == nil {
		return result
	}
	name := strings.TrimSpace(friend.Remark)
	if name == "" {
		name = strings.TrimSpace(friend.Nickname)
	}
	if name != "" {
		return fmt.Sprintf("[%s(%d)]", name, uin)
	}
	return result
}

// MessageSegment is the OneBot-shape input used by FormatMessageSegments.
// []MessageSegment, []any containing maps, and raw strings are all accepted.
type MessageSegment struct {
	Type string         `json:"type"`
	Data map[string]any `json:"data"`
}

// FormatMessageSegments renders a compact one-line message preview. Invalid
// non-message roots are empty; a rendering panic yields [消息渲染异常].
func FormatMessageSegments(message any) (result string) {
	result = "[消息渲染异常]"
	defer func() {
		if recover() != nil {
			result = "[消息渲染异常]"
		}
	}()
	if text, ok := message.(string); ok {
		result = truncate(text, maxTextPreview)
		if result == "" {
			return "[空消息]"
		}
		return result
	}
	value := reflect.ValueOf(message)
	if !value.IsValid() || (value.Kind() != reflect.Slice && value.Kind() != reflect.Array) {
		return "[空消息]"
	}
	parts := make([]string, 0, value.Len())
	for i := 0; i < value.Len(); i++ {
		typeName, data, ok := readSegment(value.Index(i).Interface())
		if !ok {
			continue
		}
		parts = append(parts, renderSegment(typeName, data))
	}
	result = strings.TrimSpace(strings.Join(parts, " "))
	if result == "" {
		return "[空消息]"
	}
	return result
}

func readSegment(segment any) (string, map[string]any, bool) {
	switch value := segment.(type) {
	case MessageSegment:
		return value.Type, nonNilObject(value.Data), true
	case *MessageSegment:
		if value == nil {
			return "", nil, false
		}
		return value.Type, nonNilObject(value.Data), true
	}
	object, ok := objectFromAny(segment)
	if !ok {
		return "", nil, false
	}
	typeName := jsString(nullish(object["type"], ""))
	data, _ := objectFromAny(object["data"])
	return typeName, nonNilObject(data), true
}

func renderSegment(typeName string, data map[string]any) string {
	switch typeName {
	case "text":
		return truncate(jsString(nullish(data["text"], "")), maxTextPreview)
	case "image":
		if truthy(data["emoji_id"]) {
			if truthy(data["summary"]) {
				return "[" + jsString(data["summary"]) + "]"
			}
			return "[表情]"
		}
		return "[图片]"
	case "face":
		return "[表情]"
	case "mface":
		if truthy(data["text"]) {
			return "[" + jsString(data["text"]) + "]"
		}
		return "[表情]"
	case "at":
		if value, ok := data["qq"].(string); ok && value == "all" {
			return "@全体成员"
		}
		return "@" + jsString(nullish(data["qq"], ""))
	case "reply":
		return "[回复:" + jsString(nullish(data["id"], "")) + "]"
	case "record":
		return "[语音]"
	case "video":
		return "[视频]"
	case "file":
		fileName := nullish(data["name"], data["file"])
		if truthy(fileName) {
			return "[文件:" + truncate(jsString(fileName), 20) + "]"
		}
		return "[文件]"
	case "json":
		if title := extractCardTitle(data["data"]); title != "" {
			return "[卡片:" + truncate(title, maxCardTitlePreview) + "]"
		}
		return "[JSON]"
	case "xml":
		return "[XML]"
	case "markdown":
		return "[Markdown]"
	case "inline_keyboard":
		return "[交互按钮]"
	case "forward":
		return "[聊天记录]"
	case "poke":
		return "[窗口抖动]"
	case "flash_file":
		if truthy(data["title"]) {
			return "[闪传文件:" + truncate(jsString(data["title"]), 20) + "]"
		}
		return "[闪传文件]"
	default:
		return "[" + typeName + "]"
	}
}

func extractCardTitle(raw any) string {
	text, ok := raw.(string)
	if !ok || text == "" {
		return ""
	}
	var root any
	if err := json.Unmarshal([]byte(text), &root); err != nil {
		return ""
	}
	object, ok := objectFromAny(root)
	if !ok {
		return ""
	}
	if meta, ok := objectFromAny(object["meta"]); ok {
		for _, key := range []string{"detail_1", "detail", "news", "mannounce", "music", "video"} {
			if title := readTitle(meta[key]); title != "" {
				return title
			}
		}
		if len(meta) == 1 {
			for _, section := range meta {
				if title := readTitle(section); title != "" {
					return title
				}
			}
		}
	}
	if prompt, ok := object["prompt"].(string); ok && strings.TrimSpace(prompt) != "" {
		return strings.TrimSpace(prompt)
	}
	if description, ok := object["desc"].(string); ok && strings.TrimSpace(description) != "" {
		return strings.TrimSpace(description)
	}
	return ""
}

func readTitle(node any) string {
	object, ok := objectFromAny(node)
	if !ok {
		return ""
	}
	title, ok := object["title"].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(title)
}

func truncate(value string, maximum int) string {
	runes := []rune(value)
	if len(runes) <= maximum {
		return value
	}
	return string(runes[:maximum]) + "..."
}

// ReplyEventLookup is the minimal asynchronous message-store surface needed to
// preview a reply. A nil event with nil error is a retention/cache miss.
type ReplyEventLookup interface {
	FindEvent(context.Context, int64) (map[string]any, error)
}

// FormatReply resolves one level of reply history. Every lookup or rendering
// failure retains the original ID as [回复:<id>].
func FormatReply(ctx context.Context, messageStore ReplyEventLookup, identity IdentityService, replyID int64) (result string) {
	fallback := "[回复:" + strconv.FormatInt(replyID, 10) + "]"
	result = fallback
	if replyID == 0 {
		return "[回复:0]"
	}
	defer func() {
		if recover() != nil {
			result = fallback
		}
	}()
	if ctx == nil {
		ctx = context.Background()
	}
	event, err := messageStore.FindEvent(ctx, replyID)
	if err != nil || event == nil {
		return fallback
	}
	groupID := int64(0)
	if messageType, _ := event["message_type"].(string); messageType == "group" {
		groupID = toInt64OrZero(event["group_id"])
	}
	uin := toInt64OrZero(event["user_id"])
	userPart := FormatUser(identity, groupID, uin)
	if userPart == strconv.FormatInt(uin, 10) && uin > 0 {
		if sender, ok := objectFromAny(event["sender"]); ok {
			name := sender["card"]
			if !truthy(name) {
				name = sender["nickname"]
			}
			if fallbackName := strings.TrimSpace(jsString(nullish(name, ""))); fallbackName != "" {
				userPart = fmt.Sprintf("[%s(%d)]", fallbackName, uin)
			}
		}
	}
	body := truncate(FormatMessageSegments(event["message"]), maxReplyBodyPreview)
	return fmt.Sprintf("[回复 %s: %s]", userPart, body)
}

func toInt64OrZero(value any) int64 {
	switch number := value.(type) {
	case int:
		return int64(number)
	case int8:
		return int64(number)
	case int16:
		return int64(number)
	case int32:
		return int64(number)
	case int64:
		return number
	case uint:
		if uint64(number) <= math.MaxInt64 {
			return int64(number)
		}
	case uint8:
		return int64(number)
	case uint16:
		return int64(number)
	case uint32:
		return int64(number)
	case uint64:
		if number <= math.MaxInt64 {
			return int64(number)
		}
	case float32:
		return floatToInt64(float64(number))
	case float64:
		return floatToInt64(number)
	case json.Number:
		parsed, err := strconv.ParseFloat(number.String(), 64)
		if err == nil {
			return floatToInt64(parsed)
		}
	case string:
		return parseIntPrefix(number)
	}
	return 0
}

func floatToInt64(value float64) int64 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value >= math.MaxInt64 || value <= math.MinInt64 {
		return 0
	}
	return int64(value)
}

func parseIntPrefix(value string) int64 {
	value = strings.TrimLeftFunc(value, unicode.IsSpace)
	if value == "" {
		return 0
	}
	end := 0
	if value[0] == '+' || value[0] == '-' {
		end++
	}
	startDigits := end
	for end < len(value) && value[end] >= '0' && value[end] <= '9' {
		end++
	}
	if end == startDigits {
		return 0
	}
	parsed, err := strconv.ParseInt(value[:end], 10, 64)
	if err != nil {
		return 0
	}
	return parsed
}

// NoticeEvent is the standalone formatter's event shape. It does not replace
// or modify Acidify's event models; callers can populate it at an integration
// boundary when notice logging is desired.
type NoticeEvent struct {
	Kind        string
	GroupID     int64
	AuthorUIN   int64
	OperatorUIN int64
	OperatorUID string
	UserUIN     int64
	UserUID     string
	LeaveType   string
	Duration    int64
	Set         bool
	PeerUIN     int64
	SenderUIN   int64
	TargetUIN   int64
	FromUIN     int64
	Message     string
	InvitedUIN  int64
	InvitedUID  string
	EmojiID     string
	MsgSeq      int64
	IsAdd       bool
}

// FormatEvent renders a notice-class event. rendered=false means the kind has
// a dedicated message-log path or no notice renderer.
func FormatEvent(identity IdentityService, event NoticeEvent) (line string, rendered bool) {
	defer func() {
		if recover() != nil {
			line, rendered = "", false
		}
	}()
	switch event.Kind {
	case "group_message", "friend_message", "temp_message", "group_file_upload", "friend_add":
		return "", false
	case "group_recall":
		return fmt.Sprintf("群撤回 %s | %s 被 %s 撤回", FormatGroup(identity, event.GroupID), FormatUser(identity, event.GroupID, event.AuthorUIN), FormatUser(identity, event.GroupID, event.OperatorUIN)), true
	case "friend_recall":
		return fmt.Sprintf("私聊撤回 %s 撤回了消息", FormatUser(identity, 0, event.UserUIN)), true
	case "group_member_join":
		return fmt.Sprintf("入群 %s 加入 %s", FormatUser(identity, event.GroupID, event.UserUIN, event.UserUID), FormatGroup(identity, event.GroupID)), true
	case "group_member_leave":
		action := "退出"
		if event.LeaveType == "disband" {
			action = "随群解散"
		} else if event.LeaveType == "kick" {
			action = "被踢出"
		}
		return fmt.Sprintf("退群 %s %s %s", FormatUser(identity, event.GroupID, event.UserUIN, event.UserUID), action, FormatGroup(identity, event.GroupID)), true
	case "group_mute":
		return fmt.Sprintf("禁言 %s | %s %d秒", FormatGroup(identity, event.GroupID), FormatUser(identity, event.GroupID, event.UserUIN), event.Duration), true
	case "group_admin":
		sign := "-"
		if event.Set {
			sign = "+"
		}
		return fmt.Sprintf("管理 %s | %s %s管理员", FormatGroup(identity, event.GroupID), FormatUser(identity, event.GroupID, event.UserUIN), sign), true
	case "friend_poke":
		return fmt.Sprintf("私聊戳 %s | %s -> %s", FormatUser(identity, 0, event.PeerUIN), FormatUser(identity, 0, event.SenderUIN), FormatUser(identity, 0, event.TargetUIN)), true
	case "group_poke":
		return fmt.Sprintf("群戳 %s | %s -> %s", FormatGroup(identity, event.GroupID), FormatUser(identity, event.GroupID, event.UserUIN), FormatUser(identity, event.GroupID, event.TargetUIN)), true
	case "friend_request":
		return fmt.Sprintf("好友请求 %s: %s", FormatUser(identity, 0, event.FromUIN), event.Message), true
	case "group_invite":
		invitee := ""
		if event.InvitedUIN > 0 {
			invitee = " 邀 " + FormatUser(identity, event.GroupID, event.InvitedUIN, event.InvitedUID)
		}
		return fmt.Sprintf("群邀请 %s%s -> %s", FormatUser(identity, 0, event.FromUIN), invitee, FormatGroup(identity, event.GroupID)), true
	case "group_essence":
		sign := "-"
		if event.Set {
			sign = "+"
		}
		return fmt.Sprintf("精华 %s | %s精华", FormatGroup(identity, event.GroupID), sign), true
	case "group_msg_emoji_like":
		sign := "-"
		if event.IsAdd {
			sign = "+"
		}
		return fmt.Sprintf("表情回应 %s | %s %s[%s] msgSeq=%d", FormatGroup(identity, event.GroupID), FormatUser(identity, event.GroupID, event.OperatorUIN, event.OperatorUID), sign, event.EmojiID, event.MsgSeq), true
	default:
		return "", false
	}
}

func objectFromAny(value any) (map[string]any, bool) {
	if value == nil {
		return nil, false
	}
	if object, ok := value.(map[string]any); ok {
		return object, true
	}
	reflected := reflect.ValueOf(value)
	if reflected.Kind() != reflect.Map || reflected.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	object := make(map[string]any, reflected.Len())
	iterator := reflected.MapRange()
	for iterator.Next() {
		object[iterator.Key().String()] = iterator.Value().Interface()
	}
	return object, true
}

func nonNilObject(object map[string]any) map[string]any {
	if object == nil {
		return map[string]any{}
	}
	return object
}

func nullish(value, fallback any) any {
	if value == nil {
		return fallback
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if reflected.IsNil() {
			return fallback
		}
	}
	return value
}

func truthy(value any) bool {
	if value == nil {
		return false
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return typed != ""
	case float64:
		return typed != 0 && !math.IsNaN(typed)
	case float32:
		return typed != 0 && !float32IsNaN(typed)
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return reflected.Int() != 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return reflected.Uint() != 0
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return !reflected.IsNil()
	}
	return true
}

func float32IsNaN(value float32) bool { return value != value }

func jsString(value any) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'g', -1, 32)
	case json.Number:
		return typed.String()
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(reflected.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(reflected.Uint(), 10)
	case reflect.Map, reflect.Struct:
		return "[object Object]"
	}
	return fmt.Sprint(value)
}
