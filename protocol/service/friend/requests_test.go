package friend

import (
	"context"
	"encoding/hex"
	"errors"
	"reflect"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

const (
	fetchNormalRequestsBodyHex   = "08011806220473656c66301440026001b00101"
	fetchFilteredRequestsBodyHex = "080112020814"
	normalRequestsResponseHex    = "1a2d100918013a270a067461726765741206736f7572636518032080e2cfaa062a0568656c6c6f3202515238074008"
	filteredRequestsResponseHex  = "12290a270a06736f7572636512046e69636b2a0568656c6c6f320251523a0664616e6765724080e2cfaa06"
)

func TestFetchFriendRequestsWireAndResponse(t *testing.T) {
	sender := &fakeSender{responses: []system.SsoResponse{
		successfulOIDBResponse(t, 0x5cf, 11, mustHex(t, normalRequestsResponseHex)),
	}}
	requests, err := CallFetchFriendRequests(context.Background(), testDispatcher(sender), FetchFriendRequestsRequest{SelfUID: "self", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	want := []FriendRequestItem{{
		TargetUID: "target", SourceUID: "source", State: 3, Timestamp: 1700000000,
		Comment: "hello", Source: "QR", SourceID: 7, SubSourceID: 8,
	}}
	if !reflect.DeepEqual(requests, want) {
		t.Fatalf("requests\n got %#v\nwant %#v", requests, want)
	}
	if len(sender.requests) != 1 || sender.requests[0].Command != "OidbSvcTrpcTcp.0x5cf_11" {
		t.Fatalf("requests = %#v", sender.requests)
	}
	envelope := requestInnerBody(t, sender.requests[0])
	if envelope.Command != 0x5cf || envelope.Service != 11 || envelope.Reserved || hex.EncodeToString(envelope.Body) != fetchNormalRequestsBodyHex {
		t.Fatalf("envelope = %#v, body = %x", envelope, envelope.Body)
	}
}

func TestFetchFilteredFriendRequestsWireAndResponse(t *testing.T) {
	sender := &fakeSender{responses: []system.SsoResponse{
		successfulOIDBResponse(t, 0xd69, 0, mustHex(t, filteredRequestsResponseHex)),
	}}
	requests, err := CallFetchFilteredFriendRequests(context.Background(), testDispatcher(sender), FetchFilteredFriendRequestsRequest{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	want := []FilteredFriendRequestItem{{
		SourceUID: "source", SourceNickname: "nick", Comment: "hello", Source: "QR",
		WarningInfo: "danger", Timestamp: 1700000000,
	}}
	if !reflect.DeepEqual(requests, want) {
		t.Fatalf("requests\n got %#v\nwant %#v", requests, want)
	}
	if len(sender.requests) != 1 || sender.requests[0].Command != "OidbSvcTrpcTcp.0xd69_0" {
		t.Fatalf("requests = %#v", sender.requests)
	}
	envelope := requestInnerBody(t, sender.requests[0])
	if envelope.Command != 0xd69 || envelope.Service != 0 || envelope.Reserved || hex.EncodeToString(envelope.Body) != fetchFilteredRequestsBodyHex {
		t.Fatalf("envelope = %#v, body = %x", envelope, envelope.Body)
	}
}

func TestFetchFriendRequestsEmptyAndMalformed(t *testing.T) {
	normal, err := parseFetchFriendRequests(nil)
	if err != nil || normal == nil || len(normal) != 0 {
		t.Fatalf("empty normal = %#v, %v", normal, err)
	}
	filtered, err := parseFetchFilteredFriendRequests(nil)
	if err != nil || filtered == nil || len(filtered) != 0 {
		t.Fatalf("empty filtered = %#v, %v", filtered, err)
	}
	if _, err := parseFetchFriendRequests([]byte{0x1a, 0x05, 0x08}); err == nil {
		t.Fatal("malformed normal response unexpectedly succeeded")
	}
	if _, err := parseFetchFilteredFriendRequests([]byte{0x12, 0x05, 0x0a}); err == nil {
		t.Fatal("malformed filtered response unexpectedly succeeded")
	}
}

func TestCallGetNormalFriendRequestsDefaultsAndSkipsConversionErrors(t *testing.T) {
	response := normalRequestResponse(
		FriendRequestItem{TargetUID: "target", SourceUID: "source", State: 3, Timestamp: 100, Comment: "one"},
		FriendRequestItem{TargetUID: "bad-target", SourceUID: "source2", State: 1, Timestamp: 200, Comment: "two"},
	)
	sender := &fakeSender{responses: []system.SsoResponse{successfulOIDBResponse(t, 0x5cf, 11, response)}}
	resolver := func(_ context.Context, uid string) (int64, error) {
		switch uid {
		case "source":
			return 1001, nil
		case "target":
			return 2001, nil
		case "source2":
			return 1002, nil
		default:
			return 0, errors.New("unknown UID")
		}
	}
	requests, err := CallGetFriendRequests(context.Background(), testDispatcher(sender), GetFriendRequestsRequest{
		SelfUID: "self", ResolveUIN: resolver,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []BotFriendRequest{{
		Time: 100, InitiatorUIN: 1001, InitiatorUID: "source", TargetUserUIN: 2001,
		TargetUserUID: "target", State: RequestStateAccepted, Comment: "one", IsFiltered: false,
	}}
	if !reflect.DeepEqual(requests, want) {
		t.Fatalf("public requests\n got %#v\nwant %#v", requests, want)
	}
	if got := hex.EncodeToString(requestInnerBody(t, sender.requests[0]).Body); got != fetchNormalRequestsBodyHex {
		t.Fatalf("default-limit body = %s", got)
	}
}

func TestCallGetFilteredFriendRequests(t *testing.T) {
	response := filteredRequestResponse(
		FilteredFriendRequestItem{SourceUID: "source", SourceNickname: "nick", Timestamp: 100, Comment: "one", Source: "QR", WarningInfo: "danger"},
		FilteredFriendRequestItem{SourceUID: "bad", Timestamp: 200, Comment: "two"},
	)
	sender := &fakeSender{responses: []system.SsoResponse{successfulOIDBResponse(t, 0xd69, 0, response)}}
	resolver := func(_ context.Context, uid string) (int64, error) {
		if uid == "source" {
			return 1001, nil
		}
		return 0, errors.New("unknown UID")
	}
	requests, err := CallGetFriendRequests(context.Background(), testDispatcher(sender), GetFriendRequestsRequest{
		SelfUID: "self", SelfUIN: 9999, IsFiltered: true, Limit: 7, ResolveUIN: resolver,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []BotFriendRequest{{
		Time: 100, InitiatorUIN: 1001, InitiatorUID: "source", TargetUserUIN: 9999,
		TargetUserUID: "self", State: RequestStatePending, Comment: "one", Via: "QR", IsFiltered: true,
	}}
	if !reflect.DeepEqual(requests, want) {
		t.Fatalf("public requests\n got %#v\nwant %#v", requests, want)
	}
	if got := hex.EncodeToString(requestInnerBody(t, sender.requests[0]).Body); got != "080112020807" {
		t.Fatalf("filtered limit body = %s", got)
	}
}

func TestConvertFriendRequestStateMapping(t *testing.T) {
	resolver := func(_ context.Context, uid string) (int64, error) {
		if uid == "source" {
			return 1, nil
		}
		return 2, nil
	}
	for _, test := range []struct {
		raw  int32
		want RequestState
	}{{1, RequestStatePending}, {3, RequestStateAccepted}, {7, RequestStateRejected}, {0, RequestStateDefault}, {2, RequestStateDefault}, {99, RequestStateDefault}} {
		converted, err := ConvertFriendRequest(context.Background(), FriendRequestItem{SourceUID: "source", TargetUID: "target", State: test.raw}, resolver)
		if err != nil {
			t.Fatal(err)
		}
		if converted.State != test.want {
			t.Errorf("raw state %d became %d, want %d", test.raw, converted.State, test.want)
		}
	}
	if _, err := ConvertFriendRequest(context.Background(), FriendRequestItem{}, nil); err == nil {
		t.Fatal("nil resolver unexpectedly succeeded")
	}
	resolutionError := errors.New("resolution failed")
	if _, err := ConvertFriendRequest(context.Background(), FriendRequestItem{SourceUID: "source", TargetUID: "target"}, func(context.Context, string) (int64, error) {
		return 0, resolutionError
	}); !errors.Is(err, resolutionError) {
		t.Fatalf("resolution error = %v", err)
	}
}

func normalRequestResponse(items ...FriendRequestItem) []byte {
	rawItems := make([]wire.Message, 0, len(items))
	for _, item := range items {
		rawItems = append(rawItems, wire.Message{
			"targetUid": item.TargetUID, "sourceUid": item.SourceUID, "state": item.State,
			"timestamp": item.Timestamp, "comment": item.Comment, "source": item.Source,
			"sourceId": item.SourceID, "subSourceId": item.SubSourceID,
		})
	}
	return wire.MustMarshal(acidifyschemas.OidbFetchFriendRequestsRespSchema, wire.Message{
		"info": wire.Message{"count": int32(len(items)), "requests": rawItems},
	})
}

func filteredRequestResponse(items ...FilteredFriendRequestItem) []byte {
	rawItems := make([]wire.Message, 0, len(items))
	for _, item := range items {
		rawItems = append(rawItems, wire.Message{
			"sourceUid": item.SourceUID, "sourceNickname": item.SourceNickname, "comment": item.Comment,
			"source": item.Source, "warningInfo": item.WarningInfo, "timestamp": item.Timestamp,
		})
	}
	return wire.MustMarshal(acidifyschemas.OidbFetchFilteredFriendRequestsRespSchema, wire.Message{
		"info": wire.Message{"requests": rawItems},
	})
}

func TestGetFriendRequestsPropagatesBusinessError(t *testing.T) {
	sender := &fakeSender{responses: []system.SsoResponse{{
		Response: oidbResponse(t, 0x5cf, 11, 91, "denied", normalRequestResponse()),
	}}}
	_, err := CallGetFriendRequests(context.Background(), testDispatcher(sender), GetFriendRequestsRequest{SelfUID: "self"})
	var oidbError *service.OidbException
	if !errors.As(err, &oidbError) || oidbError.OidbResult != 91 || oidbError.OidbErrorMsg != "denied" {
		t.Fatalf("business error = %v", err)
	}
}
