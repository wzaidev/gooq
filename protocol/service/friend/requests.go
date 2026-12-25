package friend

import (
	"context"
	"errors"
	"fmt"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

// DefaultFriendRequestLimit is the default used by Acidify's getFriendRequests
// public operation.
const DefaultFriendRequestLimit int32 = 20

// FriendRequestItem is the unconverted item returned by the normal friend
// request service.
type FriendRequestItem struct {
	TargetUID   string
	SourceUID   string
	State       int32
	Timestamp   int64
	Comment     string
	Source      string
	SourceID    int32
	SubSourceID int32
}

// FilteredFriendRequestItem is the unconverted item returned for requests from
// risk accounts.
type FilteredFriendRequestItem struct {
	SourceUID      string
	SourceNickname string
	Comment        string
	Source         string
	WarningInfo    string
	Timestamp      int64
}

// FetchFriendRequestsRequest is the normal request-list input. SelfUID is the
// logged-in user's UID and Limit is encoded as reqNum without modification.
type FetchFriendRequestsRequest struct {
	SelfUID string
	Limit   int32
}

// FetchFilteredFriendRequestsRequest is the filtered request-list input.
type FetchFilteredFriendRequestsRequest struct {
	Limit int32
}

// FetchFriendRequests fetches normal friend requests.
var FetchFriendRequests = service.NewOIDBService[FetchFriendRequestsRequest, []FriendRequestItem](
	0x5cf, 11, false, buildFetchFriendRequests, parseFetchFriendRequests,
)

// FetchFilteredFriendRequests fetches friend requests hidden by risk filtering.
var FetchFilteredFriendRequests = service.NewOIDBService[FetchFilteredFriendRequestsRequest, []FilteredFriendRequestItem](
	0xd69, 0, false, buildFetchFilteredFriendRequests, parseFetchFilteredFriendRequests,
)

func buildFetchFriendRequests(request FetchFriendRequestsRequest) ([]byte, error) {
	body, err := wire.Marshal(acidifyschemas.OidbFetchFriendRequestsReqSchema, wire.Message{
		"version":        int32(1),
		"type":           int32(6),
		"selfUid":        request.SelfUID,
		"startIndex":     int32(0),
		"reqNum":         request.Limit,
		"getFlag":        int32(2),
		"startTime":      int32(0),
		"needCommFriend": int32(1),
		"field22":        int32(1),
	})
	if err != nil {
		return nil, fmt.Errorf("friend: encode FetchFriendRequests: %w", err)
	}
	return body, nil
}

func parseFetchFriendRequests(payload []byte) ([]FriendRequestItem, error) {
	message, err := wire.Unmarshal(acidifyschemas.OidbFetchFriendRequestsRespSchema, payload)
	if err != nil {
		return nil, fmt.Errorf("friend: decode FetchFriendRequests response: %w", err)
	}
	info := childMessage(message, "info")
	rawRequests := messageList(info, "requests")
	requests := make([]FriendRequestItem, 0, len(rawRequests))
	for _, raw := range rawRequests {
		item := FriendRequestItem{}
		item.TargetUID, _ = raw["targetUid"].(string)
		item.SourceUID, _ = raw["sourceUid"].(string)
		item.State, _ = raw["state"].(int32)
		item.Timestamp, _ = raw["timestamp"].(int64)
		item.Comment, _ = raw["comment"].(string)
		item.Source, _ = raw["source"].(string)
		item.SourceID, _ = raw["sourceId"].(int32)
		item.SubSourceID, _ = raw["subSourceId"].(int32)
		requests = append(requests, item)
	}
	return requests, nil
}

func buildFetchFilteredFriendRequests(request FetchFilteredFriendRequestsRequest) ([]byte, error) {
	body, err := wire.Marshal(acidifyschemas.OidbFetchFilteredFriendRequestsReqSchema, wire.Message{
		"field1": int32(1),
		"field2": wire.Message{"count": request.Limit},
	})
	if err != nil {
		return nil, fmt.Errorf("friend: encode FetchFilteredFriendRequests: %w", err)
	}
	return body, nil
}

func parseFetchFilteredFriendRequests(payload []byte) ([]FilteredFriendRequestItem, error) {
	message, err := wire.Unmarshal(acidifyschemas.OidbFetchFilteredFriendRequestsRespSchema, payload)
	if err != nil {
		return nil, fmt.Errorf("friend: decode FetchFilteredFriendRequests response: %w", err)
	}
	info := childMessage(message, "info")
	rawRequests := messageList(info, "requests")
	requests := make([]FilteredFriendRequestItem, 0, len(rawRequests))
	for _, raw := range rawRequests {
		item := FilteredFriendRequestItem{}
		item.SourceUID, _ = raw["sourceUid"].(string)
		item.SourceNickname, _ = raw["sourceNickname"].(string)
		item.Comment, _ = raw["comment"].(string)
		item.Source, _ = raw["source"].(string)
		item.WarningInfo, _ = raw["warningInfo"].(string)
		item.Timestamp, _ = raw["timestamp"].(int64)
		requests = append(requests, item)
	}
	return requests, nil
}

// RequestState is Acidify's public request state. Its accepted and rejected
// values deliberately differ from the normal service's raw state values.
type RequestState int32

const (
	RequestStateDefault  RequestState = 0
	RequestStatePending  RequestState = 1
	RequestStateAccepted RequestState = 2
	RequestStateRejected RequestState = 3
)

func requestStateFromWire(state int32) RequestState {
	switch state {
	case 1:
		return RequestStatePending
	case 3:
		return RequestStateAccepted
	case 7:
		return RequestStateRejected
	default:
		return RequestStateDefault
	}
}

// BotFriendRequest is Acidify's public friend request model.
type BotFriendRequest struct {
	Time          int64
	InitiatorUIN  int64
	InitiatorUID  string
	TargetUserUIN int64
	TargetUserUID string
	State         RequestState
	Comment       string
	Via           string
	IsFiltered    bool
}

// UINResolver resolves a UID through the caller's ID cache or user-info
// service. Keeping it as a callback avoids coupling this service package to a
// particular client implementation.
type UINResolver func(context.Context, string) (int64, error)

// ConvertFriendRequest applies Acidify's normal raw-item to public-model
// conversion, including its raw-state mapping and both UID lookups.
func ConvertFriendRequest(ctx context.Context, raw FriendRequestItem, resolveUIN UINResolver) (BotFriendRequest, error) {
	if resolveUIN == nil {
		return BotFriendRequest{}, errors.New("friend: nil UIN resolver")
	}
	initiatorUIN, err := resolveUIN(ctx, raw.SourceUID)
	if err != nil {
		return BotFriendRequest{}, err
	}
	targetUIN, err := resolveUIN(ctx, raw.TargetUID)
	if err != nil {
		return BotFriendRequest{}, err
	}
	return BotFriendRequest{
		Time:          raw.Timestamp,
		InitiatorUIN:  initiatorUIN,
		InitiatorUID:  raw.SourceUID,
		TargetUserUIN: targetUIN,
		TargetUserUID: raw.TargetUID,
		State:         requestStateFromWire(raw.State),
		Comment:       raw.Comment,
		Via:           raw.Source,
		IsFiltered:    false,
	}, nil
}

// ConvertFilteredFriendRequest applies Acidify's filtered-item conversion. The
// target is the logged-in user and the state is always pending.
func ConvertFilteredFriendRequest(ctx context.Context, raw FilteredFriendRequestItem, selfUIN int64, selfUID string, resolveUIN UINResolver) (BotFriendRequest, error) {
	if resolveUIN == nil {
		return BotFriendRequest{}, errors.New("friend: nil UIN resolver")
	}
	initiatorUIN, err := resolveUIN(ctx, raw.SourceUID)
	if err != nil {
		return BotFriendRequest{}, err
	}
	return BotFriendRequest{
		Time:          raw.Timestamp,
		InitiatorUIN:  initiatorUIN,
		InitiatorUID:  raw.SourceUID,
		TargetUserUIN: selfUIN,
		TargetUserUID: selfUID,
		State:         RequestStatePending,
		Comment:       raw.Comment,
		Via:           raw.Source,
		IsFiltered:    true,
	}, nil
}

// GetFriendRequestsRequest configures the FriendOps-style convenience call.
// Limit zero selects Acidify's public default of 20; use the raw fetch services
// when an explicit zero reqNum is required.
type GetFriendRequestsRequest struct {
	SelfUID    string
	SelfUIN    int64
	IsFiltered bool
	Limit      int32
	ResolveUIN UINResolver
}

// CallFetchFriendRequests invokes the normal raw request service.
func CallFetchFriendRequests(ctx context.Context, dispatcher *service.Dispatcher, request FetchFriendRequestsRequest) ([]FriendRequestItem, error) {
	return service.Call(ctx, dispatcher, FetchFriendRequests, request)
}

// CallFetchFilteredFriendRequests invokes the filtered raw request service.
func CallFetchFilteredFriendRequests(ctx context.Context, dispatcher *service.Dispatcher, request FetchFilteredFriendRequestsRequest) ([]FilteredFriendRequestItem, error) {
	return service.Call(ctx, dispatcher, FetchFilteredFriendRequests, request)
}

// CallGetFriendRequests selects the normal or filtered service and converts the
// returned items. As in FriendOps, an item whose UID conversion fails is
// omitted while other items are retained; transport, OIDB and protobuf errors
// still fail the whole call. Result order matches response order.
func CallGetFriendRequests(ctx context.Context, dispatcher *service.Dispatcher, request GetFriendRequestsRequest) ([]BotFriendRequest, error) {
	limit := request.Limit
	if limit == 0 {
		limit = DefaultFriendRequestLimit
	}
	if request.IsFiltered {
		rawRequests, err := CallFetchFilteredFriendRequests(ctx, dispatcher, FetchFilteredFriendRequestsRequest{Limit: limit})
		if err != nil {
			return nil, err
		}
		requests := make([]BotFriendRequest, 0, len(rawRequests))
		for _, raw := range rawRequests {
			converted, conversionErr := ConvertFilteredFriendRequest(ctx, raw, request.SelfUIN, request.SelfUID, request.ResolveUIN)
			if conversionErr == nil {
				requests = append(requests, converted)
			}
		}
		return requests, nil
	}

	rawRequests, err := CallFetchFriendRequests(ctx, dispatcher, FetchFriendRequestsRequest{SelfUID: request.SelfUID, Limit: limit})
	if err != nil {
		return nil, err
	}
	requests := make([]BotFriendRequest, 0, len(rawRequests))
	for _, raw := range rawRequests {
		converted, conversionErr := ConvertFriendRequest(ctx, raw, request.ResolveUIN)
		if conversionErr == nil {
			requests = append(requests, converted)
		}
	}
	return requests, nil
}
