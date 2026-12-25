package systemservice

import (
	"encoding/binary"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

// FetchPinsResult contains the raw pinned-chat identifiers returned by the
// service. Resolving friend UIDs to UINs is a higher-level bot operation.
type FetchPinsResult struct {
	FriendUids []string
	GroupUins  []int64
}

// FetchPins fetches the currently pinned friends and groups.
var FetchPins = service.NewOIDBService(0x12b3, 0, false, func(service.NoInput) ([]byte, error) {
	return []byte{}, nil
}, func(payload []byte) (FetchPinsResult, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbFetchPinsRespSchema, payload)
	if err != nil {
		return FetchPinsResult{}, err
	}
	friends := childMessages(response, "friends")
	groups := childMessages(response, "groups")
	result := FetchPinsResult{
		FriendUids: make([]string, 0, len(friends)),
		GroupUins:  make([]int64, 0, len(groups)),
	}
	for _, friend := range friends {
		uid, _ := friend["uid"].(string)
		result.FriendUids = append(result.FriendUids, uid)
	}
	for _, group := range groups {
		uin, _ := group["uin"].(int64)
		result.GroupUins = append(result.GroupUins, uin)
	}
	return result, nil
})

// SetFriendPinRequest changes one friend's pinned state.
type SetFriendPinRequest struct {
	FriendUid string
	IsPinned  bool
}

// SetGroupPinRequest changes one group's pinned state.
type SetGroupPinRequest struct {
	GroupUin int64
	IsPinned bool
}

// SetFriendPin sets or clears a friend pin. Pinning uses the current Unix time,
// truncated to the signed 32-bit value used by Acidify.
var SetFriendPin = newSetFriendPinService(time.Now)

// SetGroupPin sets or clears a group pin. Pinning uses the current Unix time,
// truncated to the signed 32-bit value used by Acidify.
var SetGroupPin = newSetGroupPinService(time.Now)

func newSetFriendPinService(now func() time.Time) *service.FuncService[SetFriendPinRequest, service.NoOutput] {
	if now == nil {
		now = time.Now
	}
	return service.NewNoOutputOIDBService(0x5d6, 18, false, func(request SetFriendPinRequest) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbSetFriendPinReqSchema, wire.Message{
			"field1": int32(0),
			"field3": int32(1),
			"info": wire.Message{
				"friendUid": request.FriendUid,
				"field400": wire.Message{
					"field1":    int32(13578),
					"timestamp": pinTimestamp(request.IsPinned, now),
				},
			},
		})
	})
}

func newSetGroupPinService(now func() time.Time) *service.FuncService[SetGroupPinRequest, service.NoOutput] {
	if now == nil {
		now = time.Now
	}
	return service.NewNoOutputOIDBService(0x5d6, 1, false, func(request SetGroupPinRequest) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbSetGroupPinReqSchema, wire.Message{
			"field1": int32(0),
			"field3": int32(11),
			"info": wire.Message{
				"groupUin": request.GroupUin,
				"field400": wire.Message{
					"field1":    int32(13569),
					"timestamp": pinTimestamp(request.IsPinned, now),
				},
			},
		})
	})
}

func pinTimestamp(pinned bool, now func() time.Time) []byte {
	if !pinned {
		return []byte{}
	}
	timestamp := make([]byte, 4)
	binary.BigEndian.PutUint32(timestamp, uint32(int32(now().Unix())))
	return timestamp
}
