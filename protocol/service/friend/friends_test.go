package friend

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

const (
	fetchFriendsBodyHex = "10ac022a0030018af10414080112100a0e6667a29c0182d601c59c01a99c018af10409080412050a0364656692f104028b6a"
	fetchFriendsNextHex = "10ac022a0308b96030018af10414080112100a0e6667a29c0182d601c59c01a99c018af10409080412050a0364656692f104028b6a"
	friendResponseHex   = "120308b960aa06710a027531100118914e8af10404080912008af104400801123c0a0608c59c01101e0a0608a99c01100212070866120362696f120a0867120672656d61726b120a08a29c0112046e69636b12090882d601120371696492f1040a088b6a120500000000ff92f1040a08e7071205ffffffffffaa062a0a027532100218924e8af10402080192f1040a088b6a1205ffffffffff92f10409088b6a120401020304b2060408011200b2060b08011207467269656e6473b2060408011200b2060408021200b2060408021200"
)

func TestFetchFriendsRequestWire(t *testing.T) {
	nextUIN := int64(12345)
	tests := []struct {
		name    string
		request FetchFriendsRequest
		wantHex string
	}{
		{name: "first page", request: FetchFriendsRequest{}, wantHex: fetchFriendsBodyHex},
		{name: "next page", request: FetchFriendsRequest{NextUIN: &nextUIN}, wantHex: fetchFriendsNextHex},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body, err := buildFetchFriends(test.request)
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(body); got != test.wantHex {
				t.Fatalf("body\n got %s\nwant %s", got, test.wantHex)
			}
			envelopeBytes, err := FetchFriends.Build(test.request)
			if err != nil {
				t.Fatal(err)
			}
			envelope, err := service.DecodeOIDBEnvelope(envelopeBytes)
			if err != nil {
				t.Fatal(err)
			}
			if envelope.Command != 0xfd4 || envelope.Service != 1 || envelope.Reserved || !bytes.Equal(envelope.Body, body) {
				t.Fatalf("envelope = %#v", envelope)
			}
		})
	}

	zero := int64(0)
	body, err := buildFetchFriends(FetchFriendsRequest{NextUIN: &zero})
	if err != nil {
		t.Fatal(err)
	}
	message, err := wire.Unmarshal(acidifyschemas.OidbIncPullSchema, body)
	if err != nil {
		t.Fatal(err)
	}
	cookie := childMessage(message, "cookie")
	if value, present := cookie["nextUin"]; !present || value != int64(0) {
		t.Fatalf("explicit zero nextUin was not preserved: %#v", cookie)
	}
}

func TestFetchFriendsResponseModel(t *testing.T) {
	response, err := FetchFriends.Parse(oidbResponse(t, 0xfd4, 1, 0, "", mustHex(t, friendResponseHex)))
	if err != nil {
		t.Fatal(err)
	}
	if response.NextUIN == nil || *response.NextUIN != 12345 {
		t.Fatalf("NextUIN = %v", response.NextUIN)
	}
	wantCategories := map[int32]string{1: "Friends", 2: ""}
	if !reflect.DeepEqual(response.Categories, wantCategories) {
		t.Fatalf("categories = %#v, want %#v", response.Categories, wantCategories)
	}
	wantFriends := []BotFriendData{
		{
			UIN: 10001, UID: "u1", Nickname: "nick", Remark: "remark", Bio: "bio", QID: "qid",
			Age: 30, Gender: UserInfoGenderFemale, CategoryID: 1, CategoryName: "Friends", IsDoNotDisturb: true,
		},
		{
			UIN: 10002, UID: "u2", Gender: UserInfoGenderUnknown, CategoryID: 2,
			CategoryName: "", IsDoNotDisturb: false,
		},
	}
	if !reflect.DeepEqual(response.FriendDataList, wantFriends) {
		t.Fatalf("friends\n got %#v\nwant %#v", response.FriendDataList, wantFriends)
	}
}

func TestFetchFriendsEmptyAndMalformedResponses(t *testing.T) {
	response, err := parseFetchFriends(nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.NextUIN != nil || response.FriendDataList == nil || len(response.FriendDataList) != 0 || response.Categories == nil || len(response.Categories) != 0 {
		t.Fatalf("empty response = %#v", response)
	}
	if _, err := parseFetchFriends([]byte{0x08}); err == nil {
		t.Fatal("truncated protobuf unexpectedly succeeded")
	}

	missingBusiness := wire.MustMarshal(acidifyschemas.OidbIncPullRespSchema, wire.Message{
		"friendList": []wire.Message{{"uid": "missing", "subBizMap": []wire.Message{{"key": int32(9), "value": wire.Message{}}}}},
	})
	if _, err := parseFetchFriends(missingBusiness); err == nil || !strings.Contains(err.Error(), "business 1") {
		t.Fatalf("missing business error = %v", err)
	}
}

func TestUserInfoGenderConversion(t *testing.T) {
	tests := []struct {
		value int32
		want  UserInfoGender
	}{
		{0, UserInfoGenderUnset}, {1, UserInfoGenderMale}, {2, UserInfoGenderFemale},
		{3, UserInfoGenderUnknown}, {255, UserInfoGenderUnknown}, {-1, UserInfoGenderUnknown},
	}
	for _, test := range tests {
		if got := UserInfoGenderFromValue(test.value); got != test.want {
			t.Errorf("gender(%d) = %d, want %d", test.value, got, test.want)
		}
	}
}

func testRawFriend(uin int64, categoryID int32) wire.Message {
	return wire.Message{
		"uin": uin, "uid": "u", "categoryId": categoryID,
		"subBizMap": []wire.Message{{"key": int32(1), "value": wire.Message{}}},
	}
}

func testFriendPage(nextUIN int64, categories, friends []wire.Message) []byte {
	message := wire.Message{"friendList": friends, "category": categories}
	if nextUIN != 0 {
		message["cookie"] = wire.Message{"nextUin": nextUIN}
	}
	return wire.MustMarshal(acidifyschemas.OidbIncPullRespSchema, message)
}

func TestCallFetchAllFriendsMergesPages(t *testing.T) {
	firstPage := testFriendPage(42, []wire.Message{{"categoryId": int32(1), "categoryName": ""}}, []wire.Message{testRawFriend(10001, 1)})
	secondPage := testFriendPage(0, []wire.Message{
		{"categoryId": int32(1), "categoryName": "Friends"},
		{"categoryId": int32(1), "categoryName": ""},
	}, []wire.Message{testRawFriend(10002, 1)})
	sender := &fakeSender{responses: []system.SsoResponse{
		successfulOIDBResponse(t, 0xfd4, 1, firstPage),
		successfulOIDBResponse(t, 0xfd4, 1, secondPage),
	}}
	friends, err := CallFetchAllFriends(context.Background(), testDispatcher(sender))
	if err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 2 {
		t.Fatalf("page requests = %d", len(sender.requests))
	}
	for index, request := range sender.requests {
		if request.Command != "OidbSvcTrpcTcp.0xfd4_1" {
			t.Fatalf("request %d command = %q", index, request.Command)
		}
		envelope := requestInnerBody(t, request)
		decoded, err := wire.Unmarshal(acidifyschemas.OidbIncPullSchema, envelope.Body)
		if err != nil {
			t.Fatal(err)
		}
		next, present := childMessage(decoded, "cookie")["nextUin"]
		if index == 0 && present {
			t.Fatalf("first page unexpectedly has cookie %v", next)
		}
		if index == 1 && (!present || next != int64(42)) {
			t.Fatalf("second page cookie = %v, present %v", next, present)
		}
	}
	if len(friends) != 2 || friends[0].UIN != 10001 || friends[1].UIN != 10002 || friends[0].CategoryName != "Friends" || friends[1].CategoryName != "Friends" {
		t.Fatalf("merged friends = %#v", friends)
	}
}

func TestCallFetchAllFriendsRejectsRepeatedNextUIN(t *testing.T) {
	sender := &fakeSender{responses: []system.SsoResponse{
		successfulOIDBResponse(t, 0xfd4, 1, testFriendPage(42, nil, nil)),
		successfulOIDBResponse(t, 0xfd4, 1, testFriendPage(43, nil, nil)),
		successfulOIDBResponse(t, 0xfd4, 1, testFriendPage(42, nil, nil)),
	}}
	friends, err := CallFetchAllFriends(context.Background(), testDispatcher(sender))
	if friends != nil {
		t.Fatalf("partial friends returned with pagination error: %#v", friends)
	}
	var paginationErr *PaginationError
	if !errors.As(err, &paginationErr) {
		t.Fatalf("error = %v, want *PaginationError", err)
	}
	if paginationErr.Reason != paginationRepeatedCursor || paginationErr.Pages != 3 {
		t.Fatalf("pagination error = %#v", paginationErr)
	}
	if len(sender.requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(sender.requests))
	}
}

func TestCallFetchAllFriendsBoundsUniquePages(t *testing.T) {
	sender := &fakeSender{}
	sender.respond = func(system.PacketRequest) (system.SsoResponse, error) {
		// SendPacket records the request before invoking respond, so every page
		// returns a new non-zero cursor and an empty (but valid) item list.
		nextUIN := int64(len(sender.requests))
		return successfulOIDBResponse(t, 0xfd4, 1, testFriendPage(nextUIN, nil, nil)), nil
	}
	friends, err := CallFetchAllFriends(context.Background(), testDispatcher(sender))
	if friends != nil {
		t.Fatalf("partial friends returned with pagination error: %d items", len(friends))
	}
	var paginationErr *PaginationError
	if !errors.As(err, &paginationErr) || paginationErr.Reason != paginationPageLimit {
		t.Fatalf("error = %#v, want page-limit PaginationError", err)
	}
	if paginationErr.Pages != maxPaginationPages || len(sender.requests) != maxPaginationPages {
		t.Fatalf("pages = %d, requests = %d, want %d", paginationErr.Pages, len(sender.requests), maxPaginationPages)
	}
}

func TestFriendPaginationSharesOneDeadlineAcrossPages(t *testing.T) {
	sender := &fakeSender{responses: []system.SsoResponse{
		successfulOIDBResponse(t, 0xfd4, 1, testFriendPage(42, nil, nil)),
		successfulOIDBResponse(t, 0xfd4, 1, testFriendPage(0, nil, nil)),
	}}
	var deadlines []time.Time
	sender.observeContext = func(ctx context.Context) {
		deadline, _ := ctx.Deadline()
		deadlines = append(deadlines, deadline)
	}
	if _, err := CallFetchAllFriends(context.Background(), testDispatcher(sender)); err != nil {
		t.Fatal(err)
	}
	if len(deadlines) != 2 || !deadlines[0].Equal(deadlines[1]) {
		t.Fatalf("page deadlines = %v, want two identical deadlines", deadlines)
	}
}
