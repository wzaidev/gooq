package ext

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type FriendListPageEntry struct {
	Friend     FriendInfo
	CategoryID uint32
}
type FriendListPageCategory struct {
	CategoryID   uint32
	CategoryName string
	MemberCount  uint32
	SortID       uint32
}
type FriendListPage struct {
	Entries    []FriendListPageEntry
	Categories []FriendListPageCategory
	Cookie     []byte
}
type FetchFriendListPageParams struct{ Cookie []byte }

func uniqueKeys(keys ...uint32) []uint32 {
	seen := map[uint32]bool{}
	result := make([]uint32, 0, len(keys))
	for _, key := range keys {
		if !seen[key] {
			seen[key] = true
			result = append(result, key)
		}
	}
	return result
}

var PublicProfileKeys = []uint32{102, 105, 107, 20003, 20004, 20020, 20009, 20011, 20016, 20021, 20031, 20037, 41756, 41757, 42241}

func profileProperties(raw wire.Message) (map[uint32][]byte, map[uint32]uint32) {
	bytesMap := map[uint32][]byte{}
	numbers := map[uint32]uint32{}
	for _, additional := range Messages(raw, "additional") {
		if Uint32(additional, "type") != 1 {
			continue
		}
		layer := Message(additional, "layer1")
		if layer == nil {
			continue
		}
		for _, property := range Messages(layer, "properties") {
			bytesMap[Uint32(property, "code")] = Bytes(property, "value")
		}
		for _, property := range Messages(layer, "numberProperties") {
			numbers[Uint32(property, "key")] = uint32(Int64(property, "value"))
		}
	}
	return bytesMap, numbers
}

func mapFriend(raw wire.Message) (FriendListPageEntry, error) {
	bytesMap, numbers := profileProperties(raw)
	profile, err := DecodePublicProfile(bytesMap, numbers)
	if err != nil {
		return FriendListPageEntry{}, err
	}
	uin := Uint32(raw, "uin")
	nickname := strconv.FormatUint(uint64(uin), 10)
	if value, ok := bytesMap[20002]; ok {
		nickname = string(value)
	}
	friend := FriendInfo{
		UIN: uin, UID: String(raw, "uid"), Nickname: nickname,
		Remark: string(bytesMap[103]), CategoryID: Uint32(raw, "customGroup"),
	}
	for _, flag := range Messages(raw, "extSnsFlagMap") {
		key := int32Value(flag, "key")
		value := Bytes(flag, "value")
		switch key {
		case 13572:
			friend.IsSpecialCareZone = len(value) > 0
		case 13573:
			friend.IsSpecialCare = len(value) > 0
		case 13579:
			for _, b := range value[min(4, len(value)):] {
				if b == 0xff {
					friend.IsDoNotDisturb = true
					break
				}
			}
		case 13580:
			if len(value) == 0 {
				friend.SpecialCareRingID = ""
			} else if len(value) < 4 {
				friend.SpecialCareRingID = "0"
			} else {
				friend.SpecialCareRingID = strconv.FormatUint(uint64(binary.BigEndian.Uint32(value[:4])), 10)
			}
		}
	}
	if friend.IsSpecialCareZone {
		friend.IsSpecialCare = true
	}
	if !profile.Empty() {
		friend.Profile = &profile
	}
	return FriendListPageEntry{Friend: friend, CategoryID: Uint32(raw, "customGroup")}, nil
}

var FetchFriendListPage = NewExtensionService(NewOidbCallSpec(0xfd4, 1,
	proton.OidbActionsBaseOidbFriendListRequestSchema, proton.OidbOidbSvcTrpcTcp0xFD41ResponseSchema,
	func(_ context.Context, _ *Context, p FetchFriendListPageParams) (wire.Message, error) {
		keys := uniqueKeys(append([]uint32{103, 102, 20002, 27394}, PublicProfileKeys...)...)
		body := wire.Message{
			"friendCount": uint32(300), "field4": uint32(0), "field6": uint32(1), "field7": uint32(0x7fffffff),
			"body": []wire.Message{
				{"type": uint32(1), "number": wire.Message{"numbers": keys}},
				{"type": uint32(4), "number": wire.Message{"numbers": []uint32{100, 101, 102}}},
			},
			"field10002": []uint32{13578, 13579, 13573, 13572, 13568}, "field10003": uint32(4051),
		}
		if len(p.Cookie) > 0 {
			body["cookie"] = p.Cookie
		}
		return body, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (FriendListPage, error) {
		page := FriendListPage{Entries: []FriendListPageEntry{}, Categories: []FriendListPageCategory{}}
		for _, raw := range Messages(body, "friends") {
			entry, err := mapFriend(raw)
			if err != nil {
				return FriendListPage{}, err
			}
			page.Entries = append(page.Entries, entry)
		}
		for _, raw := range Messages(body, "categories") {
			page.Categories = append(page.Categories, FriendListPageCategory{
				CategoryID: Uint32(raw, "categoryId"), CategoryName: String(raw, "categoryName"),
				MemberCount: Uint32(raw, "memberCount"), SortID: Uint32(raw, "sortId"),
			})
		}
		if cookie := Bytes(body, "cookie"); len(cookie) > 0 {
			page.Cookie = append([]byte(nil), cookie...)
		}
		return page, nil
	}))

var FetchGroupList = func() *ExtensionService[*Context, NoInput, wire.Message] {
	service := rawBodyService(0xfe5, 2,
		proton.OidbActionsBaseOidbGroupListRequestSchema, proton.OidbOidbSvcTrpcTcp0xFE52ResponseSchema,
		func(_ context.Context, _ *Context, _ NoInput) (wire.Message, error) {
			config1 := wire.Message{}
			for _, key := range []string{
				"groupOwner", "field2", "memberMax", "memberCount", "groupName", "field8", "field9", "field10",
				"field11", "field12", "field13", "field14", "field15", "field16", "field17", "field18", "question",
				"field20", "field22", "field23", "field24", "field25", "field26", "field27", "field28", "field29",
				"field30", "field31", "field32", "field5001",
			} {
				config1[key] = true
			}
			config1["field5002"] = false
			config1["field5003"] = false
			config2 := wire.Message{"remark": true}
			for _, key := range []string{"field1", "field2", "field4", "field5", "field6", "field7", "field8"} {
				config2[key] = false
			}
			return wire.Message{"config": wire.Message{
				"config1": config1, "config2": config2,
				"config3": wire.Message{"field5": true, "field6": true},
			}}, nil
		})
	service.Spec.UINForm = true
	return service
}()

type FetchGroupDetailParams struct{ GroupUIN uint64 }

var FetchGroupDetail = rawBodyService(0x88d, 0,
	proton.OidbActionsBaseOidbGroupDetailRequestSchema, proton.OidbOidbSvcTrpcTcp0x88D0ResponseSchema,
	func(_ context.Context, _ *Context, p FetchGroupDetailParams) (wire.Message, error) {
		flags := wire.Message{
			"name": "", "noticePreview": "", "question": "", "answer": "", "maxAdminCount": "",
		}
		for _, key := range []string{
			"ownerUid", "createTime", "maxMemberCount", "memberCount", "level", "uin", "lastSequence",
			"lastMessageTime", "shutUpAllTimestamp", "addType", "privilegeFlag", "groupFlagExt4", "noFingerOpen", "noCodeFingerOpen",
		} {
			flags[key] = true
		}
		return wire.Message{
			"field1": uint32(537099973),
			"config": wire.Message{"uin": p.GroupUIN, "flags": flags},
		}, nil
	})

type FetchGroupMemberListPageParams struct {
	GroupID uint32
	Token   string
}
type GroupMemberListPage struct {
	Members []GroupMemberInfo
	Token   string
}

func permissionToRole(permission uint32) string {
	switch permission {
	case 1:
		return "owner"
	case 2:
		return "admin"
	default:
		return "member"
	}
}

func IsBinaryCardText(text string) bool {
	for _, r := range text {
		if (r >= 0 && r <= 8) || r == 11 || r == 12 || (r >= 14 && r <= 31) || r == 127 {
			return true
		}
	}
	return false
}

func displayCardText(raw []byte) (string, error) {
	if !utf8.Valid(raw) {
		return "", fmt.Errorf("group card contains invalid UTF-8")
	}
	text := string(raw)
	if IsBinaryCardText(text) {
		return "", fmt.Errorf("group card text contains binary control characters")
	}
	return text, nil
}

func DecodeGroupMemberCard(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	if !bytes.Contains(raw, []byte{0x0a}) {
		return displayCardText(raw)
	}
	decoded, err := wire.Unmarshal(proton.MessageRichGroupCardSchema, raw)
	if err != nil {
		return displayCardText(raw)
	}
	parts := Messages(decoded, "parts")
	if len(parts) == 0 {
		return displayCardText(raw)
	}
	var text []byte
	for _, part := range parts {
		if !Has(part, "control") && Has(part, "text") {
			text = append(text, Bytes(part, "text")...)
		}
	}
	return displayCardText(text)
}

var FetchGroupMemberListPage = NewExtensionService(NewOidbCallSpec(0xfe7, 3,
	proton.OidbActionsBaseOidbGroupMemberListRequestSchema, proton.OidbOidbSvcTrpcTcp0xFE73ResponseSchema,
	func(_ context.Context, _ *Context, p FetchGroupMemberListPageParams) (wire.Message, error) {
		flags := wire.Message{}
		for _, key := range []string{
			"memberName", "memberCard", "level", "field13", "field16", "specialTitle", "field18", "field20", "field21",
			"joinTimestamp", "lastMsgTimestamp", "shutUpTimestamp", "field103", "field104", "field105", "field106",
			"permission", "field200", "field201",
		} {
			flags[key] = true
		}
		body := wire.Message{"groupUin": p.GroupID, "field2": uint32(5), "field3": uint32(2), "body": flags}
		if p.Token != "" {
			body["token"] = p.Token
		}
		return body, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (GroupMemberListPage, error) {
		page := GroupMemberListPage{Members: []GroupMemberInfo{}, Token: String(body, "token")}
		for _, raw := range Messages(body, "members") {
			card, err := DecodeGroupMemberCard(Bytes(Message(raw, "memberCard"), "memberCard"))
			if err != nil {
				return GroupMemberListPage{}, err
			}
			identity := Message(raw, "uin")
			page.Members = append(page.Members, GroupMemberInfo{
				UIN: Uint32(identity, "uin"), UID: String(identity, "uid"), Nickname: String(raw, "memberName"), Card: card,
				Role: permissionToRole(Uint32(raw, "permission")), Level: Uint32(Message(raw, "level"), "level"),
				Title: String(raw, "specialTitle"), JoinTime: Uint32(raw, "joinTimestamp"),
				LastSentTime: Uint32(raw, "lastMsgTimestamp"), ShutUpTime: Uint32(raw, "shutUpTimestamp"),
				IsSpecialConcerned: Uint32(raw, "specialConcerned") == 2,
			})
		}
		return page, nil
	}))

type RobotUinRange struct {
	MinUIN uint32
	MaxUIN uint32
}
type RobotUinRangeSnapshot struct {
	Version uint32
	Ranges  []RobotUinRange
}

var FetchRobotUinRanges = NewExtensionService(NewOidbCallSpec(0x496, 0,
	proton.OidbActionsBaseOidbRobotUinRangeRequestSchema, proton.OidbOidbRobotUinRangeResponseSchema,
	func(_ context.Context, _ *Context, _ NoInput) (wire.Message, error) {
		return wire.Message{"justFetchMsgConfig": uint32(1), "type": uint32(1), "version": uint32(0), "aioKeywordVersion": uint32(0)}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (RobotUinRangeSnapshot, error) {
		config := Message(body, "robotConfig")
		if config == nil {
			return RobotUinRangeSnapshot{}, fmt.Errorf("0x496_0 response missing robot range config")
		}
		if !Has(config, "version") {
			return RobotUinRangeSnapshot{}, fmt.Errorf("0x496_0 response missing robot range config version")
		}
		ranges := Messages(config, "ranges")
		if len(ranges) == 0 {
			return RobotUinRangeSnapshot{}, fmt.Errorf("0x496_0 response has no robot UIN ranges")
		}
		result := RobotUinRangeSnapshot{Version: Uint32(config, "version"), Ranges: []RobotUinRange{}}
		for i, raw := range ranges {
			min64, max64 := Uint64(raw, "minUin"), Uint64(raw, "maxUin")
			if min64 == 0 || min64 > 0xffffffff {
				return RobotUinRangeSnapshot{}, fmt.Errorf("0x496_0 response has invalid range[%d].minUin: %d", i, min64)
			}
			if max64 == 0 || max64 > 0xffffffff {
				return RobotUinRangeSnapshot{}, fmt.Errorf("0x496_0 response has invalid range[%d].maxUin: %d", i, max64)
			}
			if min64 > max64 {
				return RobotUinRangeSnapshot{}, fmt.Errorf("0x496_0 response has inverted range[%d]: %d-%d", i, min64, max64)
			}
			result.Ranges = append(result.Ranges, RobotUinRange{MinUIN: uint32(min64), MaxUIN: uint32(max64)})
		}
		return result, nil
	}))

var FetchDownloadRkeys = func() *ExtensionService[*Context, NoInput, wire.Message] {
	service := NewExtensionService(NewOidbCallSpec(0x9067, 202,
		proton.OidbActionsMediaNTV2RichMediaReqSchema, proton.OidbActionsMediaNTV2RichMediaRespSchema,
		func(_ context.Context, _ *Context, _ NoInput) (wire.Message, error) {
			return wire.Message{
				"reqHead": wire.Message{
					"common": wire.Message{"requestId": uint32(1), "command": uint32(202)},
					"scene":  wire.Message{"requestType": uint32(2), "businessType": uint32(1), "sceneType": uint32(0)},
					"client": wire.Message{"agentType": uint32(2)},
				},
				"downloadRkey": wire.Message{"types": []uint32{10, 20, 2}},
			}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (wire.Message, error) {
			head := Message(body, "respHead")
			if Uint32(head, "retCode") != 0 {
				message := "fetch download rkey failed"
				if Has(head, "message") {
					message = String(head, "message")
				}
				return nil, fmt.Errorf("%s", message)
			}
			return body, nil
		}))
	service.Spec.UINForm = true
	return service
}()

type GetGroupShareLinkParams struct {
	GroupID         uint64
	NeedShortURL    bool
	SrcID           uint32
	AdditionalParam string
}

var GetGroupShareLink = func() *ExtensionService[*Context, GetGroupShareLinkParams, string] {
	service := NewExtensionService(NewOidbCallSpec(0x9060, 3,
		proton.OidbActionsGroupShareLinkOidbGroupShareLinkRequestSchema, proton.OidbActionsGroupShareLinkOidbGroupShareLinkResponseSchema,
		func(_ context.Context, _ *Context, p GetGroupShareLinkParams) (wire.Message, error) {
			return wire.Message{"type": uint64(2), "group": wire.Message{
				"groupCode": p.GroupID, "additionalParam": p.AdditionalParam, "needShortUrl": p.NeedShortURL,
			}}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (string, error) {
			url := String(Message(body, "group"), "url")
			if strings.TrimSpace(url) == "" {
				return "", fmt.Errorf("group share link response did not include a URL")
			}
			return url, nil
		}))
	service.Spec.UINForm = true
	return service
}()

type GetGroupRecommendArkParams struct{ GroupID uint32 }

var GetGroupRecommendArk = func() *ExtensionService[*Context, GetGroupRecommendArkParams, string] {
	service := NewExtensionService(NewOidbCallSpec(0x8b7, 5,
		proton.OidbActionsContactArkOidbGroupRecommendArkReqSchema, proton.OidbActionsContactArkOidbGroupRecommendArkRespSchema,
		func(_ context.Context, _ *Context, p GetGroupRecommendArkParams) (wire.Message, error) {
			return wire.Message{"reqType": uint32(1), "groupCode": p.GroupID, "flag": uint32(1)}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (string, error) {
			return String(body, "arkJson"), nil
		}))
	service.Spec.UINForm = true
	return service
}()

type GetBuddyRecommendArkParams struct {
	UserID      uint32
	PhoneNumber string
}

var GetBuddyRecommendArk = NewExtensionService(NewOidbCallSpec(0x12b6, 0,
	proton.OidbActionsContactArkOidbBuddyRecommendArkReqSchema, proton.OidbActionsContactArkOidbBuddyRecommendArkRespSchema,
	func(_ context.Context, _ *Context, p GetBuddyRecommendArkParams) (wire.Message, error) {
		phone := p.PhoneNumber
		if phone == "" {
			phone = "-"
		}
		return wire.Message{
			"uin": p.UserID, "phoneNumber": phone,
			"jumpUrl": fmt.Sprintf("mqqapi://card/show_pslcard?src_type=internal&source=sharecard&version=1&uin=%d", p.UserID),
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (string, error) {
		return String(body, "ark"), nil
	}))

type SendTuwenArkParams struct {
	TargetID   uint32
	PeerType   uint32
	Title      string
	Desc       string
	Summary    string
	JumpURL    string
	PreviewURL string
}

var SendTuwenArk = NewExtensionService(NewOidbCallSpec(0xdc2, 34,
	proton.OidbActionsContactArkOidb0xdc234ReqSchema, proton.OidbActionsContactArkOidb0xdc234RespSchema,
	func(_ context.Context, _ *Context, p SendTuwenArkParams) (wire.Message, error) {
		if p.PeerType > 1 {
			return nil, fmt.Errorf("peer type must be 0 or 1")
		}
		return wire.Message{
			"appInfo": wire.Message{
				"appId": uint32(100446242), "field2": uint32(1), "field3": uint32(0),
				"field5": wire.Message{"field1": uint32(1)}, "targetId": p.TargetID,
				"content": wire.Message{
					"flag": uint32(1), "title": p.Title, "desc": p.Desc, "summary": p.Summary,
					"jumpUrl": p.JumpURL, "previewUrl": p.PreviewURL,
				},
			},
			"meta": wire.Message{"peerType": p.PeerType, "targetId": p.TargetID},
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
		results := Messages(body, "results")
		if len(results) == 0 {
			return NoOutput{}, fmt.Errorf("send_tuwen_ark response has no delivery result")
		}
		for _, result := range results {
			if code := int64(Uint32(result, "errorCode")); code != 0 {
				return NoOutput{}, &OidbError{Code: code, ServerMsg: String(result, "errorMessage"), Command: 0xdc2, SubCommand: 34}
			}
		}
		return NoOutput{}, nil
	}))
