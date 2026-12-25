// Package friend implements Acidify's friend-related OIDB services.
package friend

import (
	"context"
	"fmt"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const (
	userInfoBio      int32 = 102
	userInfoRemark   int32 = 103
	userInfoNickname int32 = 20002
	userInfoGender   int32 = 20009
	userInfoAge      int32 = 20037
	userInfoQID      int32 = 27394
)

// UserInfoGender is the public gender value returned with friend data.
type UserInfoGender int32

const (
	UserInfoGenderUnset   UserInfoGender = 0
	UserInfoGenderMale    UserInfoGender = 1
	UserInfoGenderFemale  UserInfoGender = 2
	UserInfoGenderUnknown UserInfoGender = 255
)

// UserInfoGenderFromValue applies Acidify's enum conversion. Values not in the
// enum, including a missing gender property, are unknown rather than unset.
func UserInfoGenderFromValue(value int32) UserInfoGender {
	switch value {
	case 0:
		return UserInfoGenderUnset
	case 1:
		return UserInfoGenderMale
	case 2:
		return UserInfoGenderFemale
	default:
		return UserInfoGenderUnknown
	}
}

// BotFriendData is Acidify's public friend model.
type BotFriendData struct {
	UIN            int64
	UID            string
	Nickname       string
	Remark         string
	Bio            string
	QID            string
	Age            int32
	Gender         UserInfoGender
	CategoryID     int32
	CategoryName   string
	IsDoNotDisturb bool
}

// FetchFriendsRequest identifies one incremental friend-list page. NextUIN is
// nil for the first page. A non-nil pointer to zero is encoded explicitly, just
// as it is by Acidify's nullable protobuf field.
type FetchFriendsRequest struct {
	NextUIN *int64
}

// FetchFriendsResponse is one friend-list page. NextUIN is nil when the server
// does not supply another pagination cookie.
type FetchFriendsResponse struct {
	NextUIN        *int64
	FriendDataList []BotFriendData
	Categories     map[int32]string
}

// FetchFriends fetches at most 300 friends and their category information.
var FetchFriends = service.NewOIDBService[FetchFriendsRequest, FetchFriendsResponse](
	0xfd4, 1, false, buildFetchFriends, parseFetchFriends,
)

func buildFetchFriends(request FetchFriendsRequest) ([]byte, error) {
	cookie := wire.Message{}
	if request.NextUIN != nil {
		cookie["nextUin"] = *request.NextUIN
	}
	body, err := wire.Marshal(acidifyschemas.OidbIncPullSchema, wire.Message{
		"reqCount": int32(300),
		"cookie":   cookie,
		"flag":     int32(1),
		"requestBiz": []wire.Message{
			{
				"bizType": int32(1),
				"bizData": wire.Message{"extBusi": []int32{
					userInfoBio, userInfoRemark, userInfoNickname,
					userInfoQID, userInfoAge, userInfoGender,
				}},
			},
			{
				"bizType": int32(4),
				"bizData": wire.Message{"extBusi": []int32{100, 101, 102}},
			},
		},
		"extSnsFlagKey": []int32{13579},
	})
	if err != nil {
		return nil, fmt.Errorf("friend: encode FetchFriends: %w", err)
	}
	return body, nil
}

func parseFetchFriends(payload []byte) (FetchFriendsResponse, error) {
	message, err := wire.Unmarshal(acidifyschemas.OidbIncPullRespSchema, payload)
	if err != nil {
		return FetchFriendsResponse{}, fmt.Errorf("friend: decode FetchFriends response: %w", err)
	}

	response := FetchFriendsResponse{
		FriendDataList: make([]BotFriendData, 0),
		Categories:     make(map[int32]string),
	}
	if cookie, ok := message["cookie"].(wire.Message); ok {
		if nextUIN, ok := cookie["nextUin"].(int64); ok {
			response.NextUIN = new(int64)
			*response.NextUIN = nextUIN
		}
	}

	for _, rawCategory := range messageList(message, "category") {
		id, _ := rawCategory["categoryId"].(int32)
		name, _ := rawCategory["categoryName"].(string)
		_, present := response.Categories[id]
		if name != "" || !present {
			response.Categories[id] = name
		}
	}

	rawFriends := messageList(message, "friendList")
	response.FriendDataList = make([]BotFriendData, 0, len(rawFriends))
	for index, rawFriend := range rawFriends {
		subBusiness, ok := firstSubBusiness(rawFriend, 1)
		if !ok {
			return FetchFriendsResponse{}, fmt.Errorf("friend: FetchFriends response friend %d has no business 1 data", index)
		}
		strings := friendStringProperties(subBusiness)
		numbers := friendNumberProperties(subBusiness)

		gender := UserInfoGenderUnknown
		if rawGender, present := numbers[userInfoGender]; present {
			gender = UserInfoGenderFromValue(rawGender)
		}
		categoryID, _ := rawFriend["categoryId"].(int32)
		friend := BotFriendData{
			Nickname:     strings[userInfoNickname],
			Remark:       strings[userInfoRemark],
			Bio:          strings[userInfoBio],
			QID:          strings[userInfoQID],
			Age:          numbers[userInfoAge],
			Gender:       gender,
			CategoryID:   categoryID,
			CategoryName: response.Categories[categoryID],
		}
		friend.UIN, _ = rawFriend["uin"].(int64)
		friend.UID, _ = rawFriend["uid"].(string)
		friend.IsDoNotDisturb = friendDoNotDisturb(rawFriend)
		response.FriendDataList = append(response.FriendDataList, friend)
	}
	return response, nil
}

func messageList(message wire.Message, name string) []wire.Message {
	messages, _ := message[name].([]wire.Message)
	return messages
}

func childMessage(message wire.Message, name string) wire.Message {
	child, _ := message[name].(wire.Message)
	if child == nil {
		return wire.Message{}
	}
	return child
}

func firstSubBusiness(friend wire.Message, key int32) (wire.Message, bool) {
	for _, entry := range messageList(friend, "subBizMap") {
		entryKey, _ := entry["key"].(int32)
		if entryKey == key {
			// The Kotlin protobuf model supplies an empty SubBiz when value is
			// absent, so only a missing map entry is malformed.
			return childMessage(entry, "value"), true
		}
	}
	return nil, false
}

func friendStringProperties(subBusiness wire.Message) map[int32]string {
	properties := make(map[int32]string)
	for _, entry := range messageList(subBusiness, "stringProps") {
		key, _ := entry["key"].(int32)
		value, _ := entry["value"].(string)
		properties[key] = value
	}
	return properties
}

func friendNumberProperties(subBusiness wire.Message) map[int32]int32 {
	properties := make(map[int32]int32)
	for _, entry := range messageList(subBusiness, "numberProps") {
		key, _ := entry["key"].(int32)
		value, _ := entry["value"].(int32)
		properties[key] = value
	}
	return properties
}

func friendDoNotDisturb(friend wire.Message) bool {
	var value []byte
	for _, entry := range messageList(friend, "extSnsFlagMap") {
		key, _ := entry["key"].(int32)
		if key == 13579 {
			value, _ = entry["value"].([]byte)
		}
	}
	if len(value) > 4 {
		for _, flag := range value[4:] {
			if flag == 0xff {
				return true
			}
		}
	}
	return false
}

// CallFetchFriends invokes one page of FetchFriends.
func CallFetchFriends(ctx context.Context, dispatcher *service.Dispatcher, request FetchFriendsRequest) (FetchFriendsResponse, error) {
	return service.Call(ctx, dispatcher, FetchFriends, request)
}

// CallFetchAllFriends follows NextUIN until the server omits it. Category names
// are merged across pages with Acidify's non-empty-name precedence, then applied
// to friends whose category was only named on a later page. The default request
// timeout is also the deadline for the complete operation. Repeated cursors and
// unbounded page sequences return a PaginationError instead of partial data.
func CallFetchAllFriends(ctx context.Context, dispatcher *service.Dispatcher) ([]BotFriendData, error) {
	operationCtx, cancel, err := beginPagination(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	const operation = "friend.FetchFriends"
	friends := make([]BotFriendData, 0)
	categories := make(map[int32]string)
	seenNextUINs := make(map[int64]struct{})
	var nextUIN *int64
	pages := 0
	for {
		if operationCtx.Err() != nil {
			return nil, paginationContextError(operationCtx, operation, pages)
		}
		if pages >= maxPaginationPages {
			return nil, &PaginationError{Operation: operation, Pages: pages, Reason: paginationPageLimit}
		}
		page, err := CallFetchFriends(operationCtx, dispatcher, FetchFriendsRequest{NextUIN: nextUIN})
		if err != nil {
			if operationCtx.Err() != nil {
				return nil, paginationContextError(operationCtx, operation, pages)
			}
			return nil, err
		}
		pages++
		friends = append(friends, page.FriendDataList...)
		for id, name := range page.Categories {
			_, present := categories[id]
			if name != "" || !present {
				categories[id] = name
			}
		}
		nextUIN = page.NextUIN
		if nextUIN == nil {
			break
		}
		if _, repeated := seenNextUINs[*nextUIN]; repeated {
			return nil, &PaginationError{Operation: operation, Pages: pages, Reason: paginationRepeatedCursor}
		}
		seenNextUINs[*nextUIN] = struct{}{}
	}
	for index := range friends {
		if name, present := categories[friends[index].CategoryID]; present && name != friends[index].CategoryName {
			friends[index].CategoryName = name
		}
	}
	return friends, nil
}
