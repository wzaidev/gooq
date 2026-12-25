package snowluma

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
)

type fakeIdentity struct {
	groups  map[int64]*IdentityGroup
	members map[string]*IdentityMember
	friends map[int64]*IdentityFriend
	err     error
	panic   bool
}

func (f *fakeIdentity) check() error {
	if f.panic {
		panic("identity unavailable")
	}
	return f.err
}

func (f *fakeIdentity) FindGroup(groupID int64) (*IdentityGroup, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	return f.groups[groupID], nil
}

func (f *fakeIdentity) FindGroupMember(groupID, uin int64) (*IdentityMember, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	return f.members[strconv.FormatInt(groupID, 10)+":"+strconv.FormatInt(uin, 10)], nil
}

func (f *fakeIdentity) FindFriend(uin int64) (*IdentityFriend, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	return f.friends[uin], nil
}

func populatedIdentity() *fakeIdentity {
	return &fakeIdentity{
		groups: map[int64]*IdentityGroup{778899: {GroupName: "  雪夜茶话  "}},
		members: map[string]*IdentityMember{
			"778899:20001": {Card: "冬至", Nickname: "小满"},
			"778899:20002": {Card: " ", Nickname: "小满"},
			"778899:20003": {Nickname: "谷雨"},
		},
		friends: map[int64]*IdentityFriend{
			30001: {Nickname: "惊蛰"},
			30002: {Remark: "白露"},
			20004: {Remark: " ", Nickname: "寒露"},
		},
	}
}

func TestFormatGroupAndUserFallbacks(t *testing.T) {
	identity := populatedIdentity()
	if got := FormatGroup(identity, 778899); got != "[雪夜茶话(778899)]" {
		t.Fatalf("FormatGroup = %q", got)
	}
	identity.groups[0] = &IdentityGroup{GroupName: "ghost"}
	if got := FormatGroup(identity, 0); got != "0" {
		t.Fatalf("zero group = %q", got)
	}
	if got := FormatUser(identity, 778899, 20001); got != "[冬至(20001)]" {
		t.Fatalf("member card = %q", got)
	}
	if got := FormatUser(identity, 778899, 20002); got != "[小满(20002)]" {
		t.Fatalf("member nickname = %q", got)
	}
	if got := FormatUser(identity, 0, 20004); got != "[寒露(20004)]" {
		t.Fatalf("friend nickname = %q", got)
	}
	if got := FormatUser(identity, 778899, 0, "u_only"); got != "u_only" {
		t.Fatalf("uid-only user = %q", got)
	}
	if got := FormatUser(identity, 0, -8); got != "0" {
		t.Fatalf("missing user = %q", got)
	}
	if got := FormatUser(identity, 778899, 99999); got != "99999" {
		t.Fatalf("cache miss = %q", got)
	}

	throwing := &fakeIdentity{panic: true}
	if got := FormatGroup(throwing, 778899); got != "778899" {
		t.Fatalf("panic group fallback = %q", got)
	}
	if got := FormatUser(throwing, 778899, 20001); got != "20001" {
		t.Fatalf("panic user fallback = %q", got)
	}
	failing := &fakeIdentity{err: errors.New("offline")}
	if got := FormatGroup(failing, 778899); got != "778899" {
		t.Fatalf("error group fallback = %q", got)
	}
}

func TestFormatMessageSegmentsKnownTypesAndBoundaries(t *testing.T) {
	if got := FormatMessageSegments(strings.Repeat("雨", 50)); got != strings.Repeat("雨", 50) {
		t.Fatalf("50-character preview changed: %q", got)
	}
	if got := FormatMessageSegments(strings.Repeat("雨", 51)); got != strings.Repeat("雨", 50)+"..." {
		t.Fatalf("51-character preview = %q", got)
	}
	for _, empty := range []any{"", nil, 42, map[string]any{"type": "text"}, []any{}} {
		if got := FormatMessageSegments(empty); got != "[空消息]" {
			t.Errorf("empty message %#v = %q", empty, got)
		}
	}

	segments := []any{
		nil, 7, "skip", []any{"nested"},
		map[string]any{"type": "text", "data": map[string]any{"text": "立夏"}},
		map[string]any{"type": "image", "data": map[string]any{}},
		map[string]any{"type": "image", "data": map[string]any{"emoji_id": "e1", "summary": "捂脸"}},
		map[string]any{"type": "image", "data": map[string]any{"emoji_id": "e2"}},
		map[string]any{"type": "face"}, map[string]any{"type": "mface", "data": map[string]any{"text": "旺柴"}},
		map[string]any{"type": "at", "data": map[string]any{"qq": "all"}},
		map[string]any{"type": "at", "data": map[string]any{"qq": 20001}},
		map[string]any{"type": "reply", "data": map[string]any{"id": 4100}},
		map[string]any{"type": "record"}, map[string]any{"type": "video"},
		map[string]any{"type": "file", "data": map[string]any{"name": "notes.txt"}},
		map[string]any{"type": "file", "data": map[string]any{"file": "old.bin"}},
		map[string]any{"type": "json", "data": map[string]any{"data": `{"prompt":"请升级客户端"}`}},
		map[string]any{"type": "xml"}, map[string]any{"type": "markdown"},
		map[string]any{"type": "inline_keyboard"}, map[string]any{"type": "forward"}, map[string]any{"type": "poke"},
		map[string]any{"type": "flash_file", "data": map[string]any{"title": "图纸.dwg"}},
		map[string]any{"type": "mystery"}, map[string]any{},
	}
	want := "立夏 [图片] [捂脸] [表情] [表情] [旺柴] @全体成员 @20001 [回复:4100] [语音] [视频] " +
		"[文件:notes.txt] [文件:old.bin] [卡片:请升级客户端] [XML] [Markdown] [交互按钮] [聊天记录] [窗口抖动] [闪传文件:图纸.dwg] [mystery] []"
	if got := FormatMessageSegments(segments); got != want {
		t.Fatalf("segments =\n%q\nwant\n%q", got, want)
	}

	longName := "abcdefghijABCDEFGHIJxyz"
	typed := []MessageSegment{{Type: "file", Data: map[string]any{"name": longName}}}
	if got := FormatMessageSegments(typed); got != "[文件:abcdefghijABCDEFGHIJ...]" {
		t.Fatalf("long file name = %q", got)
	}
	if got := FormatMessageSegments([]MessageSegment{{Type: "file", Data: map[string]any{"name": "", "file": "ignored"}}}); got != "[文件]" {
		t.Fatalf("empty explicit file name = %q", got)
	}
}

func TestFormatMessageSegmentsJSONTitlePriorityAndFailure(t *testing.T) {
	card := func(value any) string {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return FormatMessageSegments([]MessageSegment{{Type: "json", Data: map[string]any{"data": string(encoded)}}})
	}
	if got := card(map[string]any{"meta": map[string]any{
		"detail_1": map[string]any{"title": "小程序名"},
		"detail":   map[string]any{"title": "详情名"},
	}, "prompt": "提示"}); got != "[卡片:小程序名]" {
		t.Fatalf("ranked title = %q", got)
	}
	if got := card(map[string]any{"meta": map[string]any{"share_card": map[string]any{"title": "自定义卡片"}}}); got != "[卡片:自定义卡片]" {
		t.Fatalf("generic title = %q", got)
	}
	if got := card(map[string]any{"meta": map[string]any{"a": map[string]any{"title": ""}, "b": 1}, "desc": " 简介 "}); got != "[卡片:简介]" {
		t.Fatalf("description fallback = %q", got)
	}
	if got := card(map[string]any{"prompt": strings.Repeat("卡", 31)}); got != "[卡片:"+strings.Repeat("卡", 30)+"...]" {
		t.Fatalf("title boundary = %q", got)
	}
	for _, raw := range []any{nil, 1, "", "{broken", "null", "12", "[1]"} {
		if got := FormatMessageSegments([]MessageSegment{{Type: "json", Data: map[string]any{"data": raw}}}); got != "[JSON]" {
			t.Errorf("invalid JSON payload %#v = %q", raw, got)
		}
	}
}

type fakeReplyStore struct {
	events map[int64]map[string]any
	err    error
	panic  bool
}

func (f fakeReplyStore) FindEvent(context.Context, int64) (map[string]any, error) {
	if f.panic {
		panic("store unavailable")
	}
	return f.events[4100], f.err
}

func TestFormatReply(t *testing.T) {
	identity := populatedIdentity()
	if got := FormatReply(context.Background(), fakeReplyStore{}, identity, 0); got != "[回复:0]" {
		t.Fatalf("zero reply = %q", got)
	}
	if got := FormatReply(context.Background(), fakeReplyStore{}, identity, 4100); got != "[回复:4100]" {
		t.Fatalf("missing reply = %q", got)
	}
	store := fakeReplyStore{events: map[int64]map[string]any{4100: {
		"message_type": "group", "group_id": "778899", "user_id": "20001suffix",
		"message": []any{map[string]any{"type": "text", "data": map[string]any{"text": "霜降好"}}},
	}}}
	if got := FormatReply(context.Background(), store, identity, 4100); got != "[回复 [冬至(20001)]: 霜降好]" {
		t.Fatalf("group reply = %q", got)
	}

	store.events[4100] = map[string]any{
		"message_type": "private", "user_id": 20004, "sender": map[string]any{"card": " ", "nickname": "ignored"}, "message": "私聊",
	}
	if got := FormatReply(context.Background(), store, &fakeIdentity{}, 4100); got != "[回复 20004: 私聊]" {
		t.Fatalf("whitespace sender card = %q", got)
	}
	store.events[4100]["sender"] = map[string]any{"nickname": "寒露"}
	store.events[4100]["message"] = strings.Repeat("正", 80)
	if got := FormatReply(context.Background(), store, populatedIdentity(), 4100); got != "[回复 [寒露(20004)]: "+strings.Repeat("正", 30)+"...]" {
		t.Fatalf("reply body boundary = %q", got)
	}
	if got := FormatReply(context.Background(), fakeReplyStore{err: errors.New("offline")}, identity, 4100); got != "[回复:4100]" {
		t.Fatalf("failed lookup = %q", got)
	}
	if got := FormatReply(context.Background(), fakeReplyStore{panic: true}, identity, 4100); got != "[回复:4100]" {
		t.Fatalf("panic lookup = %q", got)
	}
}

func TestFormatEvent(t *testing.T) {
	identity := populatedIdentity()
	for _, kind := range []string{"group_message", "friend_message", "temp_message", "group_file_upload", "friend_add", "bot_offline"} {
		if line, rendered := FormatEvent(identity, NoticeEvent{Kind: kind}); rendered || line != "" {
			t.Errorf("kind %s rendered %q", kind, line)
		}
	}
	for _, test := range []struct {
		event NoticeEvent
		want  string
	}{
		{NoticeEvent{Kind: "group_recall", GroupID: 778899, AuthorUIN: 20001, OperatorUIN: 20002}, "群撤回 [雪夜茶话(778899)] | [冬至(20001)] 被 [小满(20002)] 撤回"},
		{NoticeEvent{Kind: "friend_recall", UserUIN: 30001}, "私聊撤回 [惊蛰(30001)] 撤回了消息"},
		{NoticeEvent{Kind: "group_member_join", GroupID: 778899, UserUIN: 0, UserUID: "u_only"}, "入群 u_only 加入 [雪夜茶话(778899)]"},
		{NoticeEvent{Kind: "group_member_leave", GroupID: 778899, UserUIN: 20001, LeaveType: "kick"}, "退群 [冬至(20001)] 被踢出 [雪夜茶话(778899)]"},
		{NoticeEvent{Kind: "group_member_leave", GroupID: 778899, UserUIN: 20001, LeaveType: "disband"}, "退群 [冬至(20001)] 随群解散 [雪夜茶话(778899)]"},
		{NoticeEvent{Kind: "group_mute", GroupID: 778899, UserUIN: 20001, Duration: 600}, "禁言 [雪夜茶话(778899)] | [冬至(20001)] 600秒"},
		{NoticeEvent{Kind: "group_admin", GroupID: 778899, UserUIN: 20002, Set: true}, "管理 [雪夜茶话(778899)] | [小满(20002)] +管理员"},
		{NoticeEvent{Kind: "friend_poke", PeerUIN: 30001, SenderUIN: 30002, TargetUIN: 30001}, "私聊戳 [惊蛰(30001)] | [白露(30002)] -> [惊蛰(30001)]"},
		{NoticeEvent{Kind: "group_poke", GroupID: 778899, UserUIN: 20001, TargetUIN: 20002}, "群戳 [雪夜茶话(778899)] | [冬至(20001)] -> [小满(20002)]"},
		{NoticeEvent{Kind: "friend_request", FromUIN: 30002, Message: "加个好友"}, "好友请求 [白露(30002)]: 加个好友"},
		{NoticeEvent{Kind: "group_invite", GroupID: 778899, FromUIN: 30001, InvitedUIN: 30002}, "群邀请 [惊蛰(30001)] 邀 [白露(30002)] -> [雪夜茶话(778899)]"},
		{NoticeEvent{Kind: "group_essence", GroupID: 778899, Set: false}, "精华 [雪夜茶话(778899)] | -精华"},
		{NoticeEvent{Kind: "group_msg_emoji_like", GroupID: 778899, OperatorUIN: 20001, EmojiID: "76", MsgSeq: 8801, IsAdd: true}, "表情回应 [雪夜茶话(778899)] | [冬至(20001)] +[76] msgSeq=8801"},
	} {
		if line, rendered := FormatEvent(identity, test.event); !rendered || line != test.want {
			t.Errorf("FormatEvent(%s) = %q, %v; want %q", test.event.Kind, line, rendered, test.want)
		}
	}
}
