package ext

import (
	"context"
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func friendListRequestBody(cookie []byte) wire.Message {
	keys := []uint32{103, 102, 20002, 27394, 105, 107, 20003, 20004, 20020, 20009, 20011, 20016, 20021, 20031, 20037, 41756, 41757, 42241}
	body := wire.Message{
		"friendCount": uint32(300), "field6": uint32(1), "field7": uint32(0x7fffffff),
		"body": []wire.Message{
			{"type": uint32(1), "number": wire.Message{"numbers": keys}},
			{"type": uint32(4), "number": wire.Message{"numbers": []uint32{100, 101, 102}}},
		},
		"field10002": []uint32{13578, 13579, 13573, 13572, 13568}, "field10003": uint32(4051),
	}
	if len(cookie) > 0 {
		body["cookie"] = cookie
	}
	return body
}

func TestFetchFriendListPageRealServicePagesAndConversion(t *testing.T) {
	for _, cookie := range [][]byte{nil, {0x08, 0x96, 0x01, 0xff}} {
		name := "first page"
		if cookie != nil {
			name = "follow-up cookie"
		}
		t.Run(name, func(t *testing.T) {
			sender := successfulSender()
			contractRespond(t, sender, proton.OidbOidbSvcTrpcTcp0xFD41ResponseSchema, wire.Message{
				"cookie": []byte{0xaa},
				"friends": []wire.Message{{
					"uin": uint32(10001), "uid": "u1", "customGroup": uint32(7),
					"additional": []wire.Message{{"type": uint32(1), "layer1": wire.Message{"properties": []wire.Message{
						{"code": uint32(20002), "value": []byte("Alice")}, {"code": uint32(103), "value": []byte("A")},
					}}}},
				}},
				"categories": []wire.Message{{"categoryId": uint32(7), "categoryName": "Work", "memberCount": uint32(1), "sortId": uint32(1)}},
			})
			got := invokeContract(t, FetchFriendListPage, NewContext(sender), FetchFriendListPageParams{Cookie: cookie})
			want := FriendListPage{
				Entries:    []FriendListPageEntry{{CategoryID: 7, Friend: FriendInfo{UIN: 10001, UID: "u1", Nickname: "Alice", Remark: "A", CategoryID: 7}}},
				Categories: []FriendListPageCategory{{CategoryID: 7, CategoryName: "Work", MemberCount: 1, SortID: 1}}, Cookie: []byte{0xaa},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("page = %#v, want %#v", got, want)
			}
			checkContractCall(t, sender, proton.OidbActionsBaseOidbFriendListRequestSchema, "OidbSvcTrpcTcp.0xfd4_1", 0xfd4, 1, false, friendListRequestBody(cookie))
		})
	}
}

func TestFetchFriendListPageRealServiceMissingFields(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbOidbSvcTrpcTcp0xFD41ResponseSchema, wire.Message{"friends": []wire.Message{{"additional": []wire.Message{}}}})
	got := invokeContract(t, FetchFriendListPage, NewContext(sender), FetchFriendListPageParams{})
	want := FriendListPage{Entries: []FriendListPageEntry{{Friend: FriendInfo{Nickname: "0"}}}, Categories: []FriendListPageCategory{}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("page = %#v, want %#v", got, want)
	}
}

func TestFetchGroupListRealServiceProjectionAndRawResponse(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbOidbSvcTrpcTcp0xFE52ResponseSchema, wire.Message{"groups": []wire.Message{{
		"groupUin": uint32(123456789),
		"info":     wire.Message{"groupName": "Muted Group", "shutUpAllTimestamp": uint32(0xffffffff)},
	}}})
	got := invokeContract(t, FetchGroupList, NewContext(sender), NoInput{})
	if len(Messages(got, "groups")) != 1 {
		t.Fatalf("groups = %#v", got)
	}
	info := Message(Messages(got, "groups")[0], "info")
	if String(info, "groupName") != "Muted Group" || Uint32(info, "shutUpAllTimestamp") != 0xffffffff {
		t.Errorf("raw group = %#v", got)
	}
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbGroupListRequestSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	if sender.calls[0].command != "OidbSvcTrpcTcp.0xfe5_2" || envelope.Reserved != 1 {
		t.Errorf("call = %q reserved=%d", sender.calls[0].command, envelope.Reserved)
	}
	config := Message(Message(envelope.Body, "config"), "config1")
	config2 := Message(Message(envelope.Body, "config"), "config2")
	for _, key := range []string{"groupOwner", "memberMax", "memberCount", "groupName", "field10", "field5001"} {
		if !Bool(config, key) {
			t.Errorf("config1.%s was not requested", key)
		}
	}
	if !Bool(config2, "remark") {
		t.Error("group remark was not requested")
	}
	for _, key := range []string{"field1", "field2", "field4", "field5", "field6", "field7", "field8"} {
		if Bool(config2, key) {
			t.Errorf("costly config2.%s was enabled", key)
		}
	}
	if Bool(config, "field5002") || Bool(config, "field5003") {
		t.Error("disabled config1 flags became true")
	}
}

func TestFetchGroupDetailRealServiceMaskAndRawResponse(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbOidbSvcTrpcTcp0x88D0ResponseSchema, wire.Message{"groupInfo": wire.Message{
		"uin": uint64(601692726),
		"results": wire.Message{
			"name": "测试群", "memberCount": uint64(42), "maxMemberCount": uint64(500),
			"shutUpAllTimestamp": uint32(0xffffffff), "privilegeFlag": uint32(0x82100001), "groupFlagExt4": uint32(0x80000005),
			"addType": uint32(2), "noFingerOpen": uint32(1), "noCodeFingerOpen": uint32(0),
		},
	}})
	got := invokeContract(t, FetchGroupDetail, NewContext(sender), FetchGroupDetailParams{GroupUIN: 601692726})
	results := Message(Message(got, "groupInfo"), "results")
	if Uint64(Message(got, "groupInfo"), "uin") != 601692726 || String(results, "name") != "测试群" || Uint64(results, "memberCount") != 42 || Uint64(results, "maxMemberCount") != 500 || Uint32(results, "shutUpAllTimestamp") != 0xffffffff || Uint32(results, "privilegeFlag") != 0x82100001 || Uint32(results, "groupFlagExt4") != 0x80000005 || Uint32(results, "addType") != 2 || Uint32(results, "noFingerOpen") != 1 || Uint32(results, "noCodeFingerOpen") != 0 {
		t.Errorf("group detail = %#v", got)
	}
	if sender.calls[0].command != "OidbSvcTrpcTcp.0x88d_0" {
		t.Errorf("command = %q", sender.calls[0].command)
	}
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbGroupDetailRequestSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Reserved != 0 || Uint32(envelope.Body, "field1") != 537099973 || Uint64(Message(envelope.Body, "config"), "uin") != 601692726 {
		t.Errorf("envelope = %#v", envelope)
	}
	flags := Message(Message(envelope.Body, "config"), "flags")
	for _, key := range []string{"memberCount", "maxMemberCount", "shutUpAllTimestamp", "privilegeFlag", "groupFlagExt4", "addType", "noFingerOpen", "noCodeFingerOpen"} {
		if !Bool(flags, key) {
			t.Errorf("detail mask %s was not requested", key)
		}
	}
	for _, key := range []string{"question", "answer"} {
		if !Has(flags, key) || String(flags, key) != "" {
			t.Errorf("optional empty string mask %s was not physically retained: %#v", key, flags)
		}
	}
	for _, key := range []string{"name", "noticePreview", "maxAdminCount"} {
		if String(flags, key) != "" {
			t.Errorf("string mask %s has a nonzero default: %#v", key, flags)
		}
	}
}

func groupMemberProjection() wire.Message {
	flags := wire.Message{}
	for _, key := range []string{
		"memberName", "memberCard", "level", "field13", "field16", "specialTitle", "field18", "field20", "field21",
		"joinTimestamp", "lastMsgTimestamp", "shutUpTimestamp", "field103", "field104", "field105", "field106",
		"permission", "field200", "field201",
	} {
		flags[key] = true
	}
	return flags
}

func TestFetchGroupMemberListPageRealServicePagesRolesAndCards(t *testing.T) {
	for _, token := range []string{"", "next-cursor"} {
		t.Run("token "+token, func(t *testing.T) {
			sender := successfulSender()
			contractRespond(t, sender, proton.OidbOidbSvcTrpcTcp0xFE73ResponseSchema, wire.Message{
				"token": "next",
				"members": []wire.Message{{
					"uin": wire.Message{"uid": "u_admin", "uin": uint32(22222)}, "memberName": "Ada", "specialTitle": "t",
					"memberCard": wire.Message{"memberCard": []byte("card")}, "level": wire.Message{"level": uint32(12)},
					"joinTimestamp": uint32(1), "lastMsgTimestamp": uint32(2), "shutUpTimestamp": uint32(3), "permission": uint32(2),
				}},
			})
			got := invokeContract(t, FetchGroupMemberListPage, NewContext(sender), FetchGroupMemberListPageParams{GroupID: 12345, Token: token})
			want := GroupMemberListPage{Token: "next", Members: []GroupMemberInfo{{
				UIN: 22222, UID: "u_admin", Nickname: "Ada", Card: "card", Role: "admin", Level: 12, Title: "t", JoinTime: 1, LastSentTime: 2, ShutUpTime: 3,
			}}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("page = %#v, want %#v", got, want)
			}
			body := wire.Message{"groupUin": uint32(12345), "field2": uint32(5), "field3": uint32(2), "body": groupMemberProjection()}
			if token != "" {
				body["token"] = token
			}
			checkContractCall(t, sender, proton.OidbActionsBaseOidbGroupMemberListRequestSchema, "OidbSvcTrpcTcp.0xfe7_3", 0xfe7, 3, false, body)
		})
	}
}

func TestFetchGroupMemberListPageRealServiceOwnerAndDefaults(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbOidbSvcTrpcTcp0xFE73ResponseSchema, wire.Message{"members": []wire.Message{{"permission": uint32(1)}, {}}})
	got := invokeContract(t, FetchGroupMemberListPage, NewContext(sender), FetchGroupMemberListPageParams{GroupID: 1})
	want := GroupMemberListPage{Members: []GroupMemberInfo{{Role: "owner"}, {Role: "member"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("page = %#v, want %#v", got, want)
	}
}

func TestFetchGroupMemberListPageRealServiceRichAndMalformedCards(t *testing.T) {
	rich := wire.MustMarshal(proton.MessageRichGroupCardSchema, wire.Message{"parts": []wire.Message{
		{"control": []byte{1}}, {"text": []byte("Ada")}, {"text": []byte(" Lovelace")},
	}})
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbOidbSvcTrpcTcp0xFE73ResponseSchema, wire.Message{"members": []wire.Message{{
		"memberCard": wire.Message{"memberCard": rich},
	}}})
	got := invokeContract(t, FetchGroupMemberListPage, NewContext(sender), FetchGroupMemberListPageParams{GroupID: 1})
	if len(got.Members) != 1 || got.Members[0].Card != "Ada Lovelace" {
		t.Errorf("members = %#v", got.Members)
	}

	malformed := successfulSender()
	contractRespond(t, malformed, proton.OidbOidbSvcTrpcTcp0xFE73ResponseSchema, wire.Message{"members": []wire.Message{{
		"memberCard": wire.Message{"memberCard": []byte{0xff}},
	}}})
	_, err := FetchGroupMemberListPage.Invoke(context.Background(), NewContext(malformed), FetchGroupMemberListPageParams{GroupID: 1})
	checkContractError(t, err, "invalid UTF-8")
}

func avatarFixture(t *testing.T) []byte {
	t.Helper()
	encoded, err := wire.Marshal(proton.OidbActionsBaseAvatarInfoSchema, wire.Message{"url": "https://q.qlogo.cn/abc/"})
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestFetchUserProfileRealServiceFullConversionAndVIPLevelRegression(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsBaseOidbUserInfoResponseSchema, wire.Message{"body": wire.Message{
		"uin": uint32(10001), "uid": "u_test",
		"properties": wire.Message{
			"bytesProperties": []wire.Message{
				{"code": uint32(20002), "value": []byte("Nick")}, {"code": uint32(103), "value": []byte("Bestie")},
				{"code": uint32(27394), "value": []byte("myqid")}, {"code": uint32(102), "value": []byte("Hello")},
				{"code": uint32(101), "value": avatarFixture(t)}, {"code": uint32(20031), "value": []byte{0x07, 0xd0, 3, 15}},
			},
			"numberProperties": []wire.Message{
				{"number1": uint32(20009), "number2": uint32(2)}, {"number1": uint32(20037), "number2": uint32(25)}, {"number1": uint32(105), "number2": uint32(7)},
				{"number1": uint32(20026), "number2": uint32(1200000000)}, {"number1": uint32(41756), "number2": uint32(0x103)},
				{"number1": uint32(41757), "number2": uint32(1 << 5)}, {"number1": uint32(42241), "number2": uint32(0)},
				{"number1": uint32(40410), "number2": uint32(1)}, {"number1": uint32(42031), "number2": uint32(1)},
			},
		},
	}})
	got := invokeContract(t, FetchUserProfile, NewContext(sender), FetchUserProfileParams{UIN: 10001})
	if got.UIN != 10001 || got.UID != "u_test" || got.Nickname != "Nick" || got.Remark != "Bestie" || got.QID != "myqid" || got.Sign != "Hello" || got.Sex != "female" || got.Age != 25 || got.Level != 7 || got.Avatar != "https://q.qlogo.cn/abc/640" || got.QidianMasterFlag != 1 || got.QidianCrewFlag != 1 || got.QidianCrewFlag2 != 0 {
		t.Errorf("profile = %#v", got)
	}
	if got.RegTime == nil || *got.RegTime != 1200000000 || got.BirthdayYear == nil || *got.BirthdayYear != 2000 || got.BirthdayMonth == nil || *got.BirthdayMonth != 3 || got.BirthdayDay == nil || *got.BirthdayDay != 15 || got.VIPFlag == nil || !*got.VIPFlag || got.YearVIPFlag == nil || !*got.YearVIPFlag || got.SVIPFlag == nil || !*got.SVIPFlag || got.VIPLevel == nil || *got.VIPLevel != 7 {
		t.Errorf("registration/birthday/membership = %#v", got)
	}
	if got.Profile == nil || got.Profile.VIPLevel == nil || *got.Profile.VIPLevel != 7 {
		t.Errorf("public profile membership = %#v", got.Profile)
	}
	if sender.calls[0].command != OidbWireName(0xfe1, 2) {
		t.Errorf("command = %q", sender.calls[0].command)
	}
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbUserInfoRequestSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Reserved != 1 || Uint32(envelope.Body, "uin") != 10001 {
		t.Errorf("request = %#v", envelope)
	}
	wantKeys := []uint32{20002, 27394, 20009, 20031, 101, 103, 102, 20020, 20003, 20026, 105, 27372, 27406, 20037, 41756, 41757, 42241, 40410, 42031, 107, 20004, 20011, 20016, 20021}
	var gotKeys []uint32
	for _, key := range Messages(envelope.Body, "keys") {
		gotKeys = append(gotKeys, Uint32(key, "key"))
	}
	if !reflect.DeepEqual(gotKeys, wantKeys) {
		t.Errorf("profile keys = %#v, want %#v", gotKeys, wantKeys)
	}
}

func TestFetchUserProfileByUIDRealServiceRequestAndResponse(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsBaseOidbUserInfoResponseSchema, wire.Message{"body": wire.Message{
		"uin": uint32(950929451), "uid": "u_abc",
		"properties": wire.Message{
			"bytesProperties":  []wire.Message{{"code": uint32(20002), "value": []byte("小明")}},
			"numberProperties": []wire.Message{{"number1": uint32(40410), "number2": uint32(1)}, {"number1": uint32(42031), "number2": uint32(1)}},
		},
	}})
	got := invokeContract(t, FetchUserProfileByUID, NewContext(sender), FetchUserProfileByUIDParams{UID: "u_abc"})
	if got.UIN != 950929451 || got.UID != "u_abc" || got.Nickname != "小明" || got.QidianMasterFlag != 1 || got.QidianCrewFlag != 1 {
		t.Errorf("profile = %#v", got)
	}
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbUserInfoByUidRequestSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	if sender.calls[0].command != OidbWireName(0xfe1, 2) || envelope.Reserved != 0 || String(envelope.Body, "uid") != "u_abc" {
		t.Errorf("call = %q envelope = %#v", sender.calls[0].command, envelope)
	}
	if len(Messages(envelope.Body, "keys")) != 24 {
		t.Errorf("UID request has %d profile keys", len(Messages(envelope.Body, "keys")))
	}
}

func TestUserProfileRealServiceMissingBodyAndRequestedUINBackfill(t *testing.T) {
	t.Run("missing body", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsBaseOidbUserInfoResponseSchema, wire.Message{})
		_, err := FetchUserProfileByUID.Invoke(context.Background(), NewContext(sender), FetchUserProfileByUIDParams{UID: "u_abc"})
		checkContractError(t, err, "user info response body missing")
	})

	t.Run("omitted response uin uses request", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsBaseOidbUserInfoResponseSchema, wire.Message{"body": wire.Message{"uid": "u"}})
		got := invokeContract(t, FetchUserProfile, NewContext(sender), FetchUserProfileParams{UIN: 99999})
		if got.UIN != 99999 {
			t.Errorf("uin = %d", got.UIN)
		}
	})
}
