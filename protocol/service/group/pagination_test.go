package group

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestFetchAllGroupMembersPreservesCookiePagination(t *testing.T) {
	firstPage, err := wire.Marshal(acidifyschemas.OidbFetchGroupMembersRespSchema, wire.Message{
		"members": []wire.Message{{"id": wire.Message{"uin": int64(1), "uid": "u_1"}}},
		"cookie":  []byte{},
	})
	if err != nil {
		t.Fatal(err)
	}
	lastPage, err := wire.Marshal(acidifyschemas.OidbFetchGroupMembersRespSchema, wire.Message{
		"members": []wire.Message{{"id": wire.Message{"uin": int64(2), "uid": "u_2"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{responses: []system.SsoResponse{
		successfulOIDBResponse(t, 0xfe7, 3, firstPage),
		successfulOIDBResponse(t, 0xfe7, 3, lastPage),
	}}
	got, err := CallFetchAllGroupMembers(context.Background(), newFakeDispatcher(sender), 123)
	if err != nil {
		t.Fatal(err)
	}
	want := []GroupMemberData{{Uin: 1, Uid: "u_1"}, {Uin: 2, Uid: "u_2"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("members = %#v, want %#v", got, want)
	}
	if len(sender.requests) != 2 {
		t.Fatalf("requests = %d, want 2 (present empty cookie must continue)", len(sender.requests))
	}
	firstEnvelope := requireRequest(t, sender.requests[0], "OidbSvcTrpcTcp.0xfe7_3", 0xfe7, 3)
	firstBody := decodeBody(t, acidifyschemas.OidbFetchGroupMembersReqSchema, firstEnvelope.Body)
	if _, present := firstBody["cookie"]; present {
		t.Fatal("first request contained a cookie")
	}
	secondEnvelope := requireRequest(t, sender.requests[1], "OidbSvcTrpcTcp.0xfe7_3", 0xfe7, 3)
	secondBody := decodeBody(t, acidifyschemas.OidbFetchGroupMembersReqSchema, secondEnvelope.Body)
	if cookie, present := secondBody["cookie"]; !present || len(cookie.([]byte)) != 0 {
		t.Fatalf("second request cookie = %#v, present=%v", cookie, present)
	}
}

func TestFetchAllReactionUsersPaginationDeduplicatesWhenCookieAdvances(t *testing.T) {
	firstPage, err := wire.Marshal(acidifyschemas.OidbFetchGroupMessageReactionUsersRespSchema, wire.Message{
		"users": []wire.Message{
			{"uin": int64(1), "nick": "one"},
			{"uin": int64(2), "nick": "two"},
			{"uin": int64(0), "nick": "filtered"},
		},
		"cookie": "next",
	})
	if err != nil {
		t.Fatal(err)
	}
	// A page containing only an already-seen user is valid when its cursor
	// advances; item de-duplication is not a cursor progress check.
	secondPage, err := wire.Marshal(acidifyschemas.OidbFetchGroupMessageReactionUsersRespSchema, wire.Message{
		"users":  []wire.Message{{"uin": int64(2), "nick": "duplicate"}},
		"cookie": "advanced",
	})
	if err != nil {
		t.Fatal(err)
	}
	lastPage, err := wire.Marshal(acidifyschemas.OidbFetchGroupMessageReactionUsersRespSchema, wire.Message{
		"users":  []wire.Message{{"uin": int64(3), "nick": "three"}},
		"isLast": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{responses: []system.SsoResponse{
		successfulOIDBResponse(t, 0x9083, 1, firstPage),
		successfulOIDBResponse(t, 0x9083, 1, secondPage),
		successfulOIDBResponse(t, 0x9083, 1, lastPage),
	}}
	ignoredInitialCookie := "ignored"
	got, err := CallFetchAllGroupMessageReactionUsers(context.Background(), newFakeDispatcher(sender), FetchGroupMessageReactionUsersInput{
		GroupUin: 123,
		Sequence: 456,
		Code:     "128077",
		Type:     1,
		Cookie:   &ignoredInitialCookie,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []GroupMessageReactionUser{{Uin: 1, Nickname: "one"}, {Uin: 2, Nickname: "two"}, {Uin: 3, Nickname: "three"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("users = %#v, want %#v", got, want)
	}
	if len(sender.requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(sender.requests))
	}
	firstEnvelope := requireRequest(t, sender.requests[0], "OidbSvcTrpcTcp.0x9083_1", 0x9083, 1)
	firstBody := decodeBody(t, acidifyschemas.OidbFetchGroupMessageReactionUsersReqSchema, firstEnvelope.Body)
	if _, present := firstBody["cookie"]; present || firstBody["count"] != int32(50) {
		t.Fatalf("first reaction page = %#v", firstBody)
	}
	for index, wantCookie := range []string{"next", "advanced"} {
		envelope := requireRequest(t, sender.requests[index+1], "OidbSvcTrpcTcp.0x9083_1", 0x9083, 1)
		body := decodeBody(t, acidifyschemas.OidbFetchGroupMessageReactionUsersReqSchema, envelope.Body)
		if body["cookie"] != wantCookie {
			t.Fatalf("request %d reaction cookie = %#v, want %q", index+1, body["cookie"], wantCookie)
		}
	}
}

func TestFetchAllReactionUsersHonorsExplicitEndAndEmptyCookie(t *testing.T) {
	for _, test := range []struct {
		name   string
		fields wire.Message
	}{
		{name: "explicit end with continuation cookie", fields: wire.Message{"cookie": "unused", "isLast": true}},
		{name: "empty cookie even when isLast false", fields: wire.Message{"isLast": false}},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.fields["users"] = []wire.Message{{"uin": int64(9), "nick": "nine"}}
			inner, err := wire.Marshal(acidifyschemas.OidbFetchGroupMessageReactionUsersRespSchema, test.fields)
			if err != nil {
				t.Fatal(err)
			}
			sender := &fakeSender{responses: []system.SsoResponse{successfulOIDBResponse(t, 0x9083, 1, inner)}}
			got, err := CallFetchAllGroupMessageReactionUsers(context.Background(), newFakeDispatcher(sender), FetchGroupMessageReactionUsersInput{
				GroupUin: 1, Sequence: 2, Code: "3", Type: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Uin != 9 || len(sender.requests) != 1 {
				t.Fatalf("users=%#v requests=%d", got, len(sender.requests))
			}
		})
	}
}

func TestFetchAllGroupMembersRejectsRepeatedEmptyCookie(t *testing.T) {
	page, err := wire.Marshal(acidifyschemas.OidbFetchGroupMembersRespSchema, wire.Message{
		"members": []wire.Message{{"id": wire.Message{"uin": int64(1)}}},
		"cookie":  []byte{},
	})
	if err != nil {
		t.Fatal(err)
	}
	response := successfulOIDBResponse(t, 0xfe7, 3, page)
	sender := &fakeSender{responses: []system.SsoResponse{response, response}}
	members, err := CallFetchAllGroupMembers(context.Background(), newFakeDispatcher(sender), 123)
	if members != nil {
		t.Fatalf("partial members returned with pagination error: %#v", members)
	}
	var paginationErr *PaginationError
	if !errors.As(err, &paginationErr) {
		t.Fatalf("error = %v, want *PaginationError", err)
	}
	if paginationErr.Reason != paginationRepeatedCursor || paginationErr.Pages != 2 {
		t.Fatalf("pagination error = %#v", paginationErr)
	}
	if len(sender.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(sender.requests))
	}
}

func TestFetchAllReactionUsersRejectsRepeatedCookie(t *testing.T) {
	page, err := wire.Marshal(acidifyschemas.OidbFetchGroupMessageReactionUsersRespSchema, wire.Message{
		"users":  []wire.Message{{"uin": int64(1)}},
		"cookie": "stuck",
	})
	if err != nil {
		t.Fatal(err)
	}
	response := successfulOIDBResponse(t, 0x9083, 1, page)
	sender := &fakeSender{responses: []system.SsoResponse{response, response}}
	users, err := CallFetchAllGroupMessageReactionUsers(context.Background(), newFakeDispatcher(sender), FetchGroupMessageReactionUsersInput{})
	if users != nil {
		t.Fatalf("partial users returned with pagination error: %#v", users)
	}
	var paginationErr *PaginationError
	if !errors.As(err, &paginationErr) || paginationErr.Reason != paginationRepeatedCursor {
		t.Fatalf("error = %#v, want repeated-cursor PaginationError", err)
	}
	if len(sender.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(sender.requests))
	}
}

type paginationContextSender struct {
	responses     []system.SsoResponse
	deadlines     []time.Time
	blockSecond   bool
	secondStarted chan struct{}
}

func (s *paginationContextSender) SendPacket(ctx context.Context, _ system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
	deadline, _ := ctx.Deadline()
	s.deadlines = append(s.deadlines, deadline)
	requestNumber := len(s.deadlines)
	if s.blockSecond && requestNumber == 2 {
		close(s.secondStarted)
		<-ctx.Done()
		return system.SsoResponse{}, ctx.Err()
	}
	return s.responses[requestNumber-1], nil
}

func groupMembersContextResponses(t *testing.T) []system.SsoResponse {
	t.Helper()
	firstPage := wire.MustMarshal(acidifyschemas.OidbFetchGroupMembersRespSchema, wire.Message{"cookie": []byte{1}})
	lastPage := wire.MustMarshal(acidifyschemas.OidbFetchGroupMembersRespSchema, wire.Message{})
	return []system.SsoResponse{
		successfulOIDBResponse(t, 0xfe7, 3, firstPage),
		successfulOIDBResponse(t, 0xfe7, 3, lastPage),
	}
}

func TestGroupPaginationSharesOneDeadlineAcrossPages(t *testing.T) {
	sender := &paginationContextSender{responses: groupMembersContextResponses(t)}
	_, err := CallFetchAllGroupMembers(context.Background(), newFakeDispatcher(sender), 123, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(sender.deadlines) != 2 {
		t.Fatalf("requests = %d, want 2", len(sender.deadlines))
	}
	if !sender.deadlines[0].Equal(sender.deadlines[1]) {
		t.Fatalf("page deadlines differ: %v != %v", sender.deadlines[0], sender.deadlines[1])
	}
}

func TestGroupPaginationTotalDeadline(t *testing.T) {
	sender := &paginationContextSender{
		responses: groupMembersContextResponses(t), blockSecond: true, secondStarted: make(chan struct{}),
	}
	_, err := CallFetchAllGroupMembers(context.Background(), newFakeDispatcher(sender), 123, 20*time.Millisecond)
	var paginationErr *PaginationError
	if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &paginationErr) {
		t.Fatalf("error = %v, want typed context deadline", err)
	}
	if paginationErr.Pages != 1 || len(sender.deadlines) != 2 {
		t.Fatalf("pagination error = %#v, requests = %d", paginationErr, len(sender.deadlines))
	}
}

func TestGroupPaginationCancellation(t *testing.T) {
	sender := &paginationContextSender{
		responses: groupMembersContextResponses(t), blockSecond: true, secondStarted: make(chan struct{}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := CallFetchAllGroupMembers(ctx, newFakeDispatcher(sender), 123, time.Minute)
		result <- err
	}()
	<-sender.secondStarted
	cancel()
	select {
	case err := <-result:
		var paginationErr *PaginationError
		if !errors.Is(err, context.Canceled) || !errors.As(err, &paginationErr) {
			t.Fatalf("error = %v, want typed cancellation", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pagination did not stop after cancellation")
	}
}
