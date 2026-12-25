package group

import (
	"reflect"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestFetchGroupsResponseConversion(t *testing.T) {
	inner, err := wire.Marshal(acidifyschemas.OidbFetchGroupsRespSchema, wire.Message{
		"groups": []wire.Message{
			{
				"groupUin": int64(123456),
				"info": wire.Message{
					"groupOwner":   wire.Message{"uid": "owner", "remark": "ignored"},
					"createdTime":  int64(1700000000),
					"memberMax":    int32(500),
					"memberCount":  int32(42),
					"groupName":    "group name",
					"question":     "question",
					"description":  "description",
					"announcement": "announcement",
				},
				"customInfo": wire.Message{"remark": "my remark", "msgMask": int32(2)},
			},
			{
				"groupUin":   int64(2),
				"info":       wire.Message{"groupName": "unknown mask"},
				"customInfo": wire.Message{"msgMask": int32(99)},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	response := successfulOIDBResponse(t, 0xfe5, 2, inner)
	got, err := FetchGroups.Parse(response.Response)
	if err != nil {
		t.Fatal(err)
	}
	want := []GroupData{
		{
			Uin: 123456, Name: "group name", MemberCount: 42, Capacity: 500,
			Remark: "my remark", CreatedAt: 1700000000, Description: "description",
			Question: "question", AnnouncementPreview: "announcement", MsgMask: GroupMsgMaskAssistant,
		},
		{Uin: 2, Name: "unknown mask", MsgMask: GroupMsgMaskNotify},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("groups = %#v, want %#v", got, want)
	}
}

func TestFetchGroupMembersResponseConversionAndOptionalFields(t *testing.T) {
	inner, err := wire.Marshal(acidifyschemas.OidbFetchGroupMembersRespSchema, wire.Message{
		"groupUin": int64(123456),
		"members": []wire.Message{
			{
				"id":               wire.Message{"uid": "u_1", "uin": int64(10001)},
				"memberName":       "nickname",
				"memberCard":       wire.Message{"memberCard": "card"},
				"specialTitle":     "title",
				"level":            wire.Message{"level": int32(66), "infos": []int32{1, 2}},
				"joinTimestamp":    int64(1600000000),
				"lastMsgTimestamp": int64(1700000000),
				"shutUpTimestamp":  int64(0),
				"permission":       int32(2),
			},
			{
				"id":         wire.Message{"uid": "u_2", "uin": int64(10002)},
				"permission": int32(99),
			},
		},
		"memberCount":         int32(2),
		"memberListChangeSeq": int32(8),
		"memberCardSeq":       int32(9),
		"cookie":              []byte{},
	})
	if err != nil {
		t.Fatal(err)
	}
	response := successfulOIDBResponse(t, 0xfe7, 3, inner)
	got, err := FetchGroupMembers.Parse(response.Response)
	if err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	wantMembers := []GroupMemberData{
		{
			Uin: 10001, Uid: "u_1", Nickname: "nickname", Card: "card", SpecialTitle: "title",
			Level: 66, JoinedAt: 1600000000, LastSpokeAt: 1700000000, MutedUntil: &zero, Role: GroupMemberRoleAdmin,
		},
		{Uin: 10002, Uid: "u_2", Role: GroupMemberRoleMember},
	}
	if !reflect.DeepEqual(got.MemberDataList, wantMembers) {
		t.Fatalf("members = %#v, want %#v", got.MemberDataList, wantMembers)
	}
	if got.Cookie == nil || len(got.Cookie) != 0 {
		t.Fatalf("present empty response cookie = %#v, want non-nil empty", got.Cookie)
	}

	response = successfulOIDBResponse(t, 0xfe7, 3, nil)
	got, err = FetchGroupMembers.Parse(response.Response)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cookie != nil || got.MemberDataList == nil || len(got.MemberDataList) != 0 {
		t.Fatalf("empty response = %#v, want nil cookie and non-nil empty members", got)
	}
}

func TestFetchGroupExtraInfoResponseConversion(t *testing.T) {
	inner, err := wire.Marshal(acidifyschemas.OidbFetchGroupExtraInfoRespSchema, wire.Message{
		"info": wire.Message{
			"groupUin": int64(123),
			"results":  wire.Message{"latestMessageSeq": int64(998877), "msgMask": int32(4)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	response := successfulOIDBResponse(t, 0x88d, 0, inner)
	got, err := FetchGroupExtraInfo.Parse(response.Response)
	if err != nil {
		t.Fatal(err)
	}
	want := FetchGroupExtraInfoResult{LatestMessageSeq: 998877, MsgMask: GroupMsgMaskReceive}
	if got != want {
		t.Fatalf("extra info = %#v, want %#v", got, want)
	}
}

func TestFetchGroupNotificationsResponsePreservesRawFields(t *testing.T) {
	inner, err := wire.Marshal(acidifyschemas.OidbFetchGroupNotificationsRespSchema, wire.Message{
		"notifications": []wire.Message{{
			"sequence":     int64(444),
			"notifyType":   int32(22),
			"requestState": int32(77),
			"group":        wire.Message{"groupUin": int64(123456), "groupName": "group"},
			"user1":        wire.Message{"uid": "u_target", "nickname": "target"},
			"user2":        wire.Message{"uid": "u_inviter", "nickname": "inviter"},
			"user3":        wire.Message{"uid": "u_operator", "nickname": "operator"},
			"time":         int32(1700000000),
			"comment":      "comment",
		}},
		"nextStartSeq": int64(445),
	})
	if err != nil {
		t.Fatal(err)
	}
	response := successfulOIDBResponse(t, 0x10c0, 1, inner)
	got, err := FetchGroupNotificationsNormal.Parse(response.Response)
	if err != nil {
		t.Fatal(err)
	}
	wantNotification := GroupNotification{
		Sequence: 444, NotifyType: 22, RequestState: 77,
		Group:   GroupNotificationGroup{GroupUin: 123456, GroupName: "group"},
		User1:   GroupNotificationUser{Uid: "u_target", Nickname: "target"},
		User2:   &GroupNotificationUser{Uid: "u_inviter", Nickname: "inviter"},
		User3:   &GroupNotificationUser{Uid: "u_operator", Nickname: "operator"},
		Time:    1700000000,
		Comment: "comment",
	}
	if got.NextSequence != 445 || len(got.Notifications) != 1 || !reflect.DeepEqual(got.Notifications[0], wantNotification) {
		t.Fatalf("notifications = %#v", got)
	}
	if got.NextPageSequence() == nil || *got.NextPageSequence() != 445 {
		t.Fatalf("next page token = %v", got.NextPageSequence())
	}

	response = successfulOIDBResponse(t, 0x10c0, 2, nil)
	got, err = FetchGroupNotificationsFiltered.Parse(response.Response)
	if err != nil {
		t.Fatal(err)
	}
	if got.NextPageSequence() != nil || got.Notifications == nil {
		t.Fatalf("zero next token or nil list: %#v", got)
	}
}

func TestFetchReactionUsersResponseFilteringCookieAndEndRules(t *testing.T) {
	users := []wire.Message{
		{"uin": int64(10001), "nick": "one", "headUrl": "https://avatar/1"},
		{"uin": int64(0), "nick": "zero", "headUrl": "ignored"},
		{"uin": int64(-1), "nick": "negative", "headUrl": "ignored"},
	}
	tests := []struct {
		name       string
		cookie     string
		isLast     any
		wantCookie *string
		wantEnd    bool
	}{
		{name: "missing isLast and empty cookie ends", wantEnd: true},
		{name: "missing isLast uses cookie", cookie: "next", wantCookie: stringPointer("next")},
		{name: "explicit isLast wins with cookie", cookie: "next", isLast: true, wantCookie: stringPointer("next"), wantEnd: true},
		{name: "explicit false wins without cookie", isLast: false, wantEnd: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			message := wire.Message{"users": users, "cookie": test.cookie}
			if test.isLast != nil {
				message["isLast"] = test.isLast
			}
			inner, err := wire.Marshal(acidifyschemas.OidbFetchGroupMessageReactionUsersRespSchema, message)
			if err != nil {
				t.Fatal(err)
			}
			got, err := parseFetchGroupMessageReactionUsers(inner)
			if err != nil {
				t.Fatal(err)
			}
			wantUsers := []GroupMessageReactionUser{{Uin: 10001, Nickname: "one", AvatarUrl: "https://avatar/1"}}
			if !reflect.DeepEqual(got.Users, wantUsers) || got.IsEnd != test.wantEnd || !reflect.DeepEqual(got.Cookie, test.wantCookie) {
				t.Fatalf("result = %#v, want users=%#v cookie=%v end=%v", got, wantUsers, test.wantCookie, test.wantEnd)
			}
		})
	}
}

func TestPublicEnumFallbacks(t *testing.T) {
	for value, want := range map[int32]GroupMsgMask{0: GroupMsgMaskNotify, 1: GroupMsgMaskNotify, 2: GroupMsgMaskAssistant, 3: GroupMsgMaskShield, 4: GroupMsgMaskReceive, 5: GroupMsgMaskNotify, -1: GroupMsgMaskNotify} {
		if got := GroupMsgMaskFromValue(value); got != want {
			t.Errorf("GroupMsgMaskFromValue(%d) = %d, want %d", value, got, want)
		}
	}
	for value, want := range map[int32]GroupMemberRole{0: GroupMemberRoleMember, 1: GroupMemberRoleOwner, 2: GroupMemberRoleAdmin, 3: GroupMemberRoleMember, -1: GroupMemberRoleMember} {
		if got := GroupMemberRoleFromValue(value); got != want {
			t.Errorf("GroupMemberRoleFromValue(%d) = %d, want %d", value, got, want)
		}
	}
	for value, want := range map[int32]RequestState{0: RequestStateDefault, 1: RequestStatePending, 2: RequestStateAccepted, 3: RequestStateRejected, 4: RequestStateDefault, -1: RequestStateDefault} {
		if got := RequestStateFromValue(value); got != want {
			t.Errorf("RequestStateFromValue(%d) = %d, want %d", value, got, want)
		}
	}
}

func stringPointer(value string) *string { return &value }
