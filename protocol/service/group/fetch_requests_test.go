package group

import (
	"reflect"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

func TestFetchGroupsRequestSelectsEveryAcidifyField(t *testing.T) {
	body := buildOIDBBody(t, FetchGroups, service.NoInput{}, 0xfe5, 2)
	got := decodeBody(t, acidifyschemas.OidbFetchGroupsReqSchema, body)
	want := wire.Message{
		"config": wire.Message{
			"config1": wire.Message{
				"groupOwner": true, "field2": true, "memberMax": true, "memberCount": true,
				"groupName": true, "field8": true, "field9": true, "field10": true,
				"field11": true, "field12": true, "field13": true, "field14": true,
				"field15": true, "field16": true, "field17": true, "field18": true,
				"question": true, "field20": true, "field22": true, "field23": true,
				"field24": true, "field25": true, "field26": true, "field27": true,
				"field28": true, "field29": true, "field30": true, "field31": true,
				"field32": true, "field5001": true, "field5002": true, "field5003": true,
			},
			"config2": wire.Message{
				"field1": true, "field2": true, "field3": true, "field4": true,
				"field5": true, "field6": true, "field7": true, "field8": true,
			},
			"config3": wire.Message{"field5": true, "field6": true, "msgMask": true},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FetchGroups body = %#v, want %#v", got, want)
	}
}

func TestFetchGroupMembersRequestFlagsAndCookiePresence(t *testing.T) {
	want := wire.Message{
		"groupUin": int64(123456),
		"field2":   int32(5),
		"field3":   int32(2),
		"body": wire.Message{
			"memberName": true, "memberCard": true, "level": true, "specialTitle": true,
			"joinTimestamp": true, "lastMsgTimestamp": true, "shutUpTimestamp": true, "permission": true,
		},
	}
	body := buildOIDBBody(t, FetchGroupMembers, FetchGroupMembersInput{GroupUin: 123456}, 0xfe7, 3)
	got := decodeBody(t, acidifyschemas.OidbFetchGroupMembersReqSchema, body)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("first-page body = %#v, want %#v", got, want)
	}
	if _, present := got["cookie"]; present {
		t.Fatal("nil cookie was encoded")
	}

	body = buildOIDBBody(t, FetchGroupMembers, FetchGroupMembersInput{GroupUin: 123456, Cookie: []byte{}}, 0xfe7, 3)
	got = decodeBody(t, acidifyschemas.OidbFetchGroupMembersReqSchema, body)
	if cookie, present := got["cookie"]; !present || len(cookie.([]byte)) != 0 {
		t.Fatalf("present empty cookie = %#v, present=%v", cookie, present)
	}

	body = buildOIDBBody(t, FetchGroupMembers, FetchGroupMembersInput{GroupUin: 123456, Cookie: []byte{7, 8}}, 0xfe7, 3)
	got = decodeBody(t, acidifyschemas.OidbFetchGroupMembersReqSchema, body)
	if cookie, _ := got["cookie"].([]byte); !reflect.DeepEqual(cookie, []byte{7, 8}) {
		t.Fatalf("cookie = %v, want [7 8]", cookie)
	}
}

func TestFetchGroupExtraInfoRequestRandomAndFlags(t *testing.T) {
	svc := newFetchGroupExtraInfoService(func() int32 { return -1234567 })
	body := buildOIDBBody(t, svc, FetchGroupExtraInfoInput{GroupUin: 98765}, 0x88d, 0)
	got := decodeBody(t, acidifyschemas.OidbFetchGroupExtraInfoReqSchema, body)
	want := wire.Message{
		"random": int32(-1234567),
		"config": wire.Message{
			"groupUin": int64(98765),
			"flags":    wire.Message{"latestMessageSeq": true, "shutUpAllTimestamp": true, "msgMask": true},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FetchGroupExtraInfo body = %#v, want %#v", got, want)
	}
	for _, test := range []struct {
		timestamp int64
		want      bool
	}{{0, false}, {1, false}, {4102444800, true}} {
		payload, err := wire.Marshal(acidifyschemas.OidbFetchGroupExtraInfoRespSchema, wire.Message{
			"info": wire.Message{"results": wire.Message{"latestMessageSeq": int64(22), "msgMask": int32(2), "shutUpAllTimestamp": test.timestamp}},
		})
		if err != nil {
			t.Fatal(err)
		}
		result, err := parseFetchGroupExtraInfo(payload)
		if err != nil || result.IsWholeMuted != test.want || result.LatestMessageSeq != 22 || result.MsgMask != GroupMsgMaskAssistant {
			t.Fatalf("timestamp=%d result=%+v err=%v", test.timestamp, result, err)
		}
	}
}

func TestFetchGroupNotificationsRequestsAndSubcommands(t *testing.T) {
	for _, test := range []struct {
		name       string
		filtered   bool
		subcommand int32
	}{
		{name: "normal", subcommand: 1},
		{name: "filtered", filtered: true, subcommand: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := buildOIDBBody(t, FetchGroupNotifications(test.filtered), FetchGroupNotificationsInput{
				StartSequence: 7788,
				Count:         20,
			}, 0x10c0, test.subcommand)
			got := decodeBody(t, acidifyschemas.OidbFetchGroupNotificationsReqSchema, body)
			want := wire.Message{"startSeq": int64(7788), "count": int32(20)}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("body = %#v, want %#v", got, want)
			}
		})
	}
}

func TestFetchReactionUsersRequestDefaultsCookieAndExplicitCount(t *testing.T) {
	empty := ""
	body := buildOIDBBody(t, FetchGroupMessageReactionUsers, FetchGroupMessageReactionUsersInput{
		GroupUin: 111,
		Sequence: 222,
		Code:     "128077",
		Type:     1,
		Cookie:   &empty,
	}, 0x9083, 1)
	got := decodeBody(t, acidifyschemas.OidbFetchGroupMessageReactionUsersReqSchema, body)
	want := wire.Message{
		"groupCode": int64(111), "sequence": int64(222), "type": int32(1),
		"code": "128077", "count": int32(50),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("default request = %#v, want %#v", got, want)
	}
	if _, present := got["cookie"]; present {
		t.Fatal("empty cookie was not omitted")
	}

	zero := int32(0)
	cookie := "next-page"
	body = buildOIDBBody(t, FetchGroupMessageReactionUsers, FetchGroupMessageReactionUsersInput{
		GroupUin: 111,
		Sequence: 222,
		Code:     "128077",
		Type:     2,
		Count:    &zero,
		Cookie:   &cookie,
	}, 0x9083, 1)
	got = decodeBody(t, acidifyschemas.OidbFetchGroupMessageReactionUsersReqSchema, body)
	if _, present := got["count"]; present {
		t.Fatal("explicit zero count should use normal protobuf default omission")
	}
	if got["cookie"] != cookie || got["type"] != int32(2) {
		t.Fatalf("explicit request = %#v", got)
	}
}
