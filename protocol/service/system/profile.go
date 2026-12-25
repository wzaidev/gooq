package systemservice

import (
	"sort"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

// SetUserProfileRequest contains property updates keyed by UserInfoKey.
type SetUserProfileRequest struct {
	StringProps map[UserInfoKey]string
	NumberProps map[UserInfoKey]int32
}

// SetUserProfile constructs a profile-update operation for the logged-in UIN.
// Go map entries are emitted in numeric key order for deterministic requests;
// protobuf repeated-field ordering does not change their meaning.
func SetUserProfile(uin int64) *service.FuncService[SetUserProfileRequest, service.NoOutput] {
	return service.NewNoOutputOIDBService(0x112a, 2, false, func(request SetUserProfileRequest) ([]byte, error) {
		stringKeys := make([]UserInfoKey, 0, len(request.StringProps))
		for key := range request.StringProps {
			stringKeys = append(stringKeys, key)
		}
		sort.Slice(stringKeys, func(i, j int) bool { return stringKeys[i] < stringKeys[j] })
		stringProps := make([]wire.Message, 0, len(stringKeys))
		for _, key := range stringKeys {
			stringProps = append(stringProps, wire.Message{
				"key": int32(key), "value": request.StringProps[key],
			})
		}

		numberKeys := make([]UserInfoKey, 0, len(request.NumberProps))
		for key := range request.NumberProps {
			numberKeys = append(numberKeys, key)
		}
		sort.Slice(numberKeys, func(i, j int) bool { return numberKeys[i] < numberKeys[j] })
		numberProps := make([]wire.Message, 0, len(numberKeys))
		for _, key := range numberKeys {
			numberProps = append(numberProps, wire.Message{
				"key": int32(key), "value": request.NumberProps[key],
			})
		}

		return wire.Marshal(acidifyschemas.OidbSetUserProfileReqSchema, wire.Message{
			"uin": uin, "stringProps": stringProps, "numberProps": numberProps,
		})
	})
}
