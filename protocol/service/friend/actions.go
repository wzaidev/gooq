package friend

import (
	"context"
	"fmt"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

// SendProfileLikeRequest identifies the target by UID. Count is encoded without
// validation or rewriting, matching the internal Acidify service.
type SendProfileLikeRequest struct {
	TargetUID string
	Count     int32
}

// SendProfileLike sends a profile-like operation.
var SendProfileLike = service.NewNoOutputOIDBService[SendProfileLikeRequest](
	0x7e5, 104, false, buildSendProfileLike,
)

func buildSendProfileLike(request SendProfileLikeRequest) ([]byte, error) {
	body, err := wire.Marshal(acidifyschemas.OidbProfileLikeReqSchema, wire.Message{
		"targetUid": request.TargetUID,
		"field2":    int32(71),
		"field3":    request.Count,
	})
	if err != nil {
		return nil, fmt.Errorf("friend: encode SendProfileLike: %w", err)
	}
	return body, nil
}

// DeleteFriendRequest identifies the friend by UID. Block also adds the target
// to the blacklist.
type DeleteFriendRequest struct {
	FriendUID string
	Block     bool
}

// DeleteFriend deletes a friend and optionally blocks them.
var DeleteFriend = service.NewNoOutputOIDBService[DeleteFriendRequest](
	0x126b, 0, false, buildDeleteFriend,
)

func buildDeleteFriend(request DeleteFriendRequest) ([]byte, error) {
	body, err := wire.Marshal(acidifyschemas.OidbDeleteFriendReqSchema, wire.Message{
		"body": wire.Message{
			"targetUid": request.FriendUID,
			"field2": wire.Message{
				"field1": int32(130),
				"field2": int32(109),
				"field3": wire.Message{
					"field1": int32(8),
					"field2": int32(8),
					"field3": int32(50),
				},
			},
			"block": request.Block,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("friend: encode DeleteFriend: %w", err)
	}
	return body, nil
}

// SetNormalFriendRequestRequest accepts or rejects a normal friend request.
type SetNormalFriendRequestRequest struct {
	TargetUID string
	Accept    bool
}

// SetNormalFriendRequest accepts (raw state 3) or rejects (raw state 5).
var SetNormalFriendRequest = service.NewNoOutputOIDBService[SetNormalFriendRequestRequest](
	0xb5d, 44, false, buildSetNormalFriendRequest,
)

func buildSetNormalFriendRequest(request SetNormalFriendRequestRequest) ([]byte, error) {
	accept := int32(5)
	if request.Accept {
		accept = 3
	}
	body, err := wire.Marshal(acidifyschemas.OidbSetFriendRequestReqSchema, wire.Message{
		"accept":    accept,
		"targetUid": request.TargetUID,
	})
	if err != nil {
		return nil, fmt.Errorf("friend: encode SetNormalFriendRequest: %w", err)
	}
	return body, nil
}

// SetFilteredFriendRequestRequest accepts a filtered request. The protocol has
// no corresponding reject operation.
type SetFilteredFriendRequestRequest struct {
	SelfUID    string
	RequestUID string
}

// SetFilteredFriendRequest accepts a friend request hidden by risk filtering.
var SetFilteredFriendRequest = service.NewNoOutputOIDBService[SetFilteredFriendRequestRequest](
	0xd72, 0, false, buildSetFilteredFriendRequest,
)

func buildSetFilteredFriendRequest(request SetFilteredFriendRequestRequest) ([]byte, error) {
	body, err := wire.Marshal(acidifyschemas.OidbSetFilteredFriendRequestReqSchema, wire.Message{
		"selfUid":    request.SelfUID,
		"requestUid": request.RequestUID,
	})
	if err != nil {
		return nil, fmt.Errorf("friend: encode SetFilteredFriendRequest: %w", err)
	}
	return body, nil
}

// CallSendProfileLike invokes SendProfileLike.
func CallSendProfileLike(ctx context.Context, dispatcher *service.Dispatcher, request SendProfileLikeRequest) error {
	return service.CallNoOutput(ctx, dispatcher, SendProfileLike, request)
}

// CallDeleteFriend invokes DeleteFriend.
func CallDeleteFriend(ctx context.Context, dispatcher *service.Dispatcher, request DeleteFriendRequest) error {
	return service.CallNoOutput(ctx, dispatcher, DeleteFriend, request)
}

// CallSetNormalFriendRequest invokes SetNormalFriendRequest.
func CallSetNormalFriendRequest(ctx context.Context, dispatcher *service.Dispatcher, request SetNormalFriendRequestRequest) error {
	return service.CallNoOutput(ctx, dispatcher, SetNormalFriendRequest, request)
}

// CallSetFilteredFriendRequest invokes SetFilteredFriendRequest.
func CallSetFilteredFriendRequest(ctx context.Context, dispatcher *service.Dispatcher, request SetFilteredFriendRequestRequest) error {
	return service.CallNoOutput(ctx, dispatcher, SetFilteredFriendRequest, request)
}

// SetFriendRequestRequest configures the FriendOps-style request handler.
type SetFriendRequestRequest struct {
	SelfUID      string
	InitiatorUID string
	Accept       bool
	IsFiltered   bool
}

// CallSetFriendRequest dispatches to the normal or filtered operation. Rejecting
// a filtered request is deliberately a successful no-op, exactly as in
// Acidify's public FriendOps API; no packet is sent in that case.
func CallSetFriendRequest(ctx context.Context, dispatcher *service.Dispatcher, request SetFriendRequestRequest) error {
	if request.IsFiltered {
		if !request.Accept {
			return nil
		}
		return CallSetFilteredFriendRequest(ctx, dispatcher, SetFilteredFriendRequestRequest{
			SelfUID:    request.SelfUID,
			RequestUID: request.InitiatorUID,
		})
	}
	return CallSetNormalFriendRequest(ctx, dispatcher, SetNormalFriendRequestRequest{
		TargetUID: request.InitiatorUID,
		Accept:    request.Accept,
	})
}
