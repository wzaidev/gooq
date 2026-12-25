package ext

import (
	"context"
	"fmt"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

var requestedProfileKeys = []uint32{
	20002, 27394, 20009, 20031, 101, 103, 102, 20020, 20003, 20026, 105, 27372, 27406,
	20037, 41756, 41757, 42241, 40410, 42031,
}

func profileKeyMessages() []wire.Message {
	keys := uniqueKeys(append(append([]uint32(nil), requestedProfileKeys...), PublicProfileKeys...)...)
	messages := make([]wire.Message, 0, len(keys))
	for _, key := range keys {
		messages = append(messages, wire.Message{"key": key})
	}
	return messages
}

type FetchUserProfileParams struct{ UIN uint32 }

func decodeUserProfile(body wire.Message, requestedUIN uint32) (UserProfileInfo, error) {
	data := Message(body, "body")
	if data == nil {
		return UserProfileInfo{}, fmt.Errorf("user info response body missing")
	}
	if requestedUIN > 0 && Has(data, "uin") && Uint32(data, "uin") != requestedUIN {
		return UserProfileInfo{}, fmt.Errorf("profile response does not match the requested account")
	}
	uin := Uint32(data, "uin")
	if !Has(data, "uin") {
		uin = requestedUIN
	}
	info := UserProfileInfo{UIN: uin, UID: String(data, "uid"), Sex: "unknown"}
	properties := Message(data, "properties")
	if properties == nil {
		return info, nil
	}
	bytesMap := map[uint32][]byte{}
	numbers := map[uint32]uint32{}
	for _, property := range Messages(properties, "bytesProperties") {
		bytesMap[Uint32(property, "code")] = Bytes(property, "value")
	}
	for _, property := range Messages(properties, "numberProperties") {
		numbers[Uint32(property, "number1")] = Uint32(property, "number2")
	}
	info.Nickname = string(bytesMap[20002])
	info.Remark = string(bytesMap[103])
	info.QID = string(bytesMap[27394])
	info.Sign = string(bytesMap[102])
	if raw, ok := bytesMap[101]; ok {
		avatar, err := wire.Unmarshal(proton.OidbActionsBaseAvatarInfoSchema, raw)
		if err != nil {
			return UserProfileInfo{}, err
		}
		if url := String(avatar, "url"); url != "" {
			info.Avatar = url + "640"
		}
	}
	sex := numbers[20009]
	if sex == 1 {
		info.Sex = "male"
	} else if sex == 2 {
		info.Sex = "female"
	}
	info.Age = numbers[20037]
	info.Level = numbers[105]
	if err := applyOnlineStatus(&info, bytesMap, numbers); err != nil {
		return UserProfileInfo{}, err
	}
	applyProfileDetails(&info, numbers)
	applyBirthday(&info, bytesMap)
	profile, err := DecodePublicProfile(bytesMap, numbers)
	if err != nil {
		return UserProfileInfo{}, err
	}
	if !profile.Empty() {
		info.Profile = &profile
	}
	info.QidianMasterFlag = numbers[42031]
	info.QidianCrewFlag = numbers[40410]
	return info, nil
}

var FetchUserProfile = func() *ExtensionService[*Context, FetchUserProfileParams, UserProfileInfo] {
	service := NewExtensionService(NewOidbCallSpec(0xfe1, 2,
		proton.OidbActionsBaseOidbUserInfoRequestSchema, proton.OidbActionsBaseOidbUserInfoResponseSchema,
		func(_ context.Context, _ *Context, p FetchUserProfileParams) (wire.Message, error) {
			return wire.Message{"uin": p.UIN, "keys": profileKeyMessages()}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (UserProfileInfo, error) {
			return decodeUserProfile(body, 0)
		}))
	service.Spec.UINForm = true
	service.InvokeFunc = func(ctx context.Context, deps *Context, p FetchUserProfileParams, timeout ...time.Duration) (UserProfileInfo, error) {
		spec := *service.Spec
		spec.Deserialize = func(_ context.Context, _ *Context, body wire.Message) (UserProfileInfo, error) {
			return decodeUserProfile(body, p.UIN)
		}
		return InvokeOidb(ctx, deps, &spec, p, timeout...)
	}
	return service
}()

type FetchUserProfileByUIDParams struct{ UID string }

var FetchUserProfileByUid = NewExtensionService(NewOidbCallSpec(0xfe1, 2,
	proton.OidbActionsBaseOidbUserInfoByUidRequestSchema, proton.OidbActionsBaseOidbUserInfoResponseSchema,
	func(_ context.Context, _ *Context, p FetchUserProfileByUIDParams) (wire.Message, error) {
		return wire.Message{"uid": p.UID, "keys": profileKeyMessages()}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (UserProfileInfo, error) {
		return decodeUserProfile(body, 0)
	}))

// FetchUserProfileByUID is an initialism-cased alias of FetchUserProfileByUid.
var FetchUserProfileByUID = FetchUserProfileByUid
