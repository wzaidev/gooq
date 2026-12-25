package group

import (
	"fmt"
	mathrand "math/rand"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const DefaultReactionUserCount int32 = 50

var FetchGroups = NewFetchGroupsService()
var FetchGroupMembers = NewFetchGroupMembersService()
var FetchGroupExtraInfo = NewFetchGroupExtraInfoService()
var FetchGroupNotificationsNormal = NewFetchGroupNotificationsService(false)
var FetchGroupNotificationsFiltered = NewFetchGroupNotificationsService(true)
var FetchGroupMessageReactionUsers = NewFetchGroupMessageReactionUsersService()

func NewFetchGroupsService() *service.FuncService[service.NoInput, []GroupData] {
	return service.NewOIDBService(0xfe5, 2, false, func(service.NoInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbFetchGroupsReqSchema, wire.Message{
			"config": wire.Message{
				"config1": wire.Message{
					"groupOwner":  true,
					"field2":      true,
					"memberMax":   true,
					"memberCount": true,
					"groupName":   true,
					"field8":      true,
					"field9":      true,
					"field10":     true,
					"field11":     true,
					"field12":     true,
					"field13":     true,
					"field14":     true,
					"field15":     true,
					"field16":     true,
					"field17":     true,
					"field18":     true,
					"question":    true,
					"field20":     true,
					"field22":     true,
					"field23":     true,
					"field24":     true,
					"field25":     true,
					"field26":     true,
					"field27":     true,
					"field28":     true,
					"field29":     true,
					"field30":     true,
					"field31":     true,
					"field32":     true,
					"field5001":   true,
					"field5002":   true,
					"field5003":   true,
				},
				"config2": wire.Message{
					"field1": true,
					"field2": true,
					"field3": true,
					"field4": true,
					"field5": true,
					"field6": true,
					"field7": true,
					"field8": true,
				},
				"config3": wire.Message{
					"field5":  true,
					"field6":  true,
					"msgMask": true,
				},
			},
		})
	}, parseFetchGroups)
}

func parseFetchGroups(payload []byte) ([]GroupData, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbFetchGroupsRespSchema, payload)
	if err != nil {
		return nil, fmt.Errorf("group: decode FetchGroups response: %w", err)
	}
	rawGroups := childMessages(response, "groups")
	groups := make([]GroupData, 0, len(rawGroups))
	for _, rawGroup := range rawGroups {
		info := childMessage(rawGroup, "info")
		customInfo := childMessage(rawGroup, "customInfo")
		groups = append(groups, GroupData{
			Uin:                 int64Value(rawGroup, "groupUin"),
			Name:                stringValue(info, "groupName"),
			MemberCount:         int32Value(info, "memberCount"),
			Capacity:            int32Value(info, "memberMax"),
			Remark:              stringValue(customInfo, "remark"),
			CreatedAt:           int64Value(info, "createdTime"),
			Description:         stringValue(info, "description"),
			Question:            stringValue(info, "question"),
			AnnouncementPreview: stringValue(info, "announcement"),
			MsgMask:             GroupMsgMaskFromValue(int32Value(customInfo, "msgMask")),
		})
	}
	return groups, nil
}

func NewFetchGroupMembersService() *service.FuncService[FetchGroupMembersInput, FetchGroupMembersResult] {
	return service.NewOIDBService(0xfe7, 3, false, func(input FetchGroupMembersInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbFetchGroupMembersReqSchema, wire.Message{
			"groupUin": input.GroupUin,
			"field2":   int32(5),
			"field3":   int32(2),
			"body": wire.Message{
				"memberName":       true,
				"memberCard":       true,
				"level":            true,
				"specialTitle":     true,
				"joinTimestamp":    true,
				"lastMsgTimestamp": true,
				"shutUpTimestamp":  true,
				"permission":       true,
			},
			"cookie": input.Cookie,
		})
	}, parseFetchGroupMembers)
}

func parseFetchGroupMembers(payload []byte) (FetchGroupMembersResult, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbFetchGroupMembersRespSchema, payload)
	if err != nil {
		return FetchGroupMembersResult{}, fmt.Errorf("group: decode FetchGroupMembers response: %w", err)
	}
	rawMembers := childMessages(response, "members")
	members := make([]GroupMemberData, 0, len(rawMembers))
	for _, rawMember := range rawMembers {
		identity := childMessage(rawMember, "id")
		card := childMessage(rawMember, "memberCard")
		level := childMessage(rawMember, "level")
		member := GroupMemberData{
			Uin:          int64Value(identity, "uin"),
			Uid:          stringValue(identity, "uid"),
			Nickname:     stringValue(rawMember, "memberName"),
			Card:         stringValue(card, "memberCard"),
			SpecialTitle: stringValue(rawMember, "specialTitle"),
			Level:        int32Value(level, "level"),
			JoinedAt:     int64Value(rawMember, "joinTimestamp"),
			LastSpokeAt:  int64Value(rawMember, "lastMsgTimestamp"),
			Role:         GroupMemberRoleFromValue(int32Value(rawMember, "permission")),
		}
		if mutedUntil, present := rawMember["shutUpTimestamp"]; present {
			if value, ok := mutedUntil.(int64); ok {
				member.MutedUntil = &value
			}
		}
		members = append(members, member)
	}
	return FetchGroupMembersResult{
		Cookie:         optionalBytes(response, "cookie"),
		MemberDataList: members,
	}, nil
}

func NewFetchGroupExtraInfoService() *service.FuncService[FetchGroupExtraInfoInput, FetchGroupExtraInfoResult] {
	return newFetchGroupExtraInfoService(func() int32 { return int32(mathrand.Uint32()) })
}

func newFetchGroupExtraInfoService(random func() int32) *service.FuncService[FetchGroupExtraInfoInput, FetchGroupExtraInfoResult] {
	return service.NewOIDBService(0x88d, 0, false, func(input FetchGroupExtraInfoInput) ([]byte, error) {
		return buildFetchGroupExtraInfo(input, random())
	}, parseFetchGroupExtraInfo)
}

func buildFetchGroupExtraInfo(input FetchGroupExtraInfoInput, random int32) ([]byte, error) {
	return wire.Marshal(acidifyschemas.OidbFetchGroupExtraInfoReqSchema, wire.Message{
		"random": random,
		"config": wire.Message{
			"groupUin": input.GroupUin,
			"flags": wire.Message{
				"latestMessageSeq":   true,
				"shutUpAllTimestamp": true,
				"msgMask":            true,
			},
		},
	})
}

func parseFetchGroupExtraInfo(payload []byte) (FetchGroupExtraInfoResult, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbFetchGroupExtraInfoRespSchema, payload)
	if err != nil {
		return FetchGroupExtraInfoResult{}, fmt.Errorf("group: decode FetchGroupExtraInfo response: %w", err)
	}
	results := childMessage(childMessage(response, "info"), "results")
	return FetchGroupExtraInfoResult{
		LatestMessageSeq: int64Value(results, "latestMessageSeq"),
		MsgMask:          GroupMsgMaskFromValue(int32Value(results, "msgMask")),
		IsWholeMuted:     int64Value(results, "shutUpAllTimestamp") > time.Now().Unix(),
	}, nil
}

// FetchGroupNotifications selects the normal (subcommand 1) or filtered-risk
// (subcommand 2) notification service.
func FetchGroupNotifications(isFiltered bool) *service.FuncService[FetchGroupNotificationsInput, FetchGroupNotificationsResult] {
	return NewFetchGroupNotificationsService(isFiltered)
}

func NewFetchGroupNotificationsService(isFiltered bool) *service.FuncService[FetchGroupNotificationsInput, FetchGroupNotificationsResult] {
	subcommand := int32(1)
	if isFiltered {
		subcommand = 2
	}
	return service.NewOIDBService(0x10c0, subcommand, false, func(input FetchGroupNotificationsInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbFetchGroupNotificationsReqSchema, wire.Message{
			"startSeq": input.StartSequence,
			"count":    input.Count,
		})
	}, parseFetchGroupNotifications)
}

func parseFetchGroupNotifications(payload []byte) (FetchGroupNotificationsResult, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbFetchGroupNotificationsRespSchema, payload)
	if err != nil {
		return FetchGroupNotificationsResult{}, fmt.Errorf("group: decode FetchGroupNotifications response: %w", err)
	}
	rawNotifications := childMessages(response, "notifications")
	notifications := make([]GroupNotification, 0, len(rawNotifications))
	for _, rawNotification := range rawNotifications {
		notifications = append(notifications, parseGroupNotification(rawNotification))
	}
	return FetchGroupNotificationsResult{
		NextSequence:  int64Value(response, "nextStartSeq"),
		Notifications: notifications,
	}, nil
}

func parseGroupNotification(raw wire.Message) GroupNotification {
	group := childMessage(raw, "group")
	user1 := childMessage(raw, "user1")
	notification := GroupNotification{
		Sequence:     int64Value(raw, "sequence"),
		NotifyType:   int32Value(raw, "notifyType"),
		RequestState: int32Value(raw, "requestState"),
		Group: GroupNotificationGroup{
			GroupUin:  int64Value(group, "groupUin"),
			GroupName: stringValue(group, "groupName"),
		},
		User1: GroupNotificationUser{
			Uid:      stringValue(user1, "uid"),
			Nickname: stringValue(user1, "nickname"),
		},
		Time:    int32Value(raw, "time"),
		Comment: stringValue(raw, "comment"),
	}
	notification.User2 = optionalNotificationUser(raw, "user2")
	notification.User3 = optionalNotificationUser(raw, "user3")
	return notification
}

func optionalNotificationUser(raw wire.Message, name string) *GroupNotificationUser {
	value, present := raw[name]
	if !present {
		return nil
	}
	message, ok := value.(wire.Message)
	if !ok {
		return nil
	}
	return &GroupNotificationUser{Uid: stringValue(message, "uid"), Nickname: stringValue(message, "nickname")}
}

func NewFetchGroupMessageReactionUsersService() *service.FuncService[FetchGroupMessageReactionUsersInput, FetchGroupMessageReactionUsersResult] {
	return service.NewOIDBService(0x9083, 1, false, func(input FetchGroupMessageReactionUsersInput) ([]byte, error) {
		count := DefaultReactionUserCount
		if input.Count != nil {
			count = *input.Count
		}
		var cookie any
		if input.Cookie != nil && *input.Cookie != "" {
			cookie = *input.Cookie
		}
		return wire.Marshal(acidifyschemas.OidbFetchGroupMessageReactionUsersReqSchema, wire.Message{
			"groupCode": input.GroupUin,
			"sequence":  input.Sequence,
			"type":      input.Type,
			"code":      input.Code,
			"cookie":    cookie,
			"count":     count,
		})
	}, parseFetchGroupMessageReactionUsers)
}

func parseFetchGroupMessageReactionUsers(payload []byte) (FetchGroupMessageReactionUsersResult, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbFetchGroupMessageReactionUsersRespSchema, payload)
	if err != nil {
		return FetchGroupMessageReactionUsersResult{}, fmt.Errorf("group: decode FetchGroupMessageReactionUsers response: %w", err)
	}
	rawUsers := childMessages(response, "users")
	users := make([]GroupMessageReactionUser, 0, len(rawUsers))
	for _, rawUser := range rawUsers {
		uin := int64Value(rawUser, "uin")
		if uin <= 0 {
			continue
		}
		users = append(users, GroupMessageReactionUser{
			Uin:       uin,
			Nickname:  stringValue(rawUser, "nick"),
			AvatarUrl: stringValue(rawUser, "headUrl"),
		})
	}
	var cookie *string
	if value := stringValue(response, "cookie"); value != "" {
		cookie = &value
	}
	isEnd := cookie == nil
	if value, present := response["isLast"]; present {
		if last, ok := value.(bool); ok {
			isEnd = last
		}
	}
	return FetchGroupMessageReactionUsersResult{Users: users, Cookie: cookie, IsEnd: isEnd}, nil
}
