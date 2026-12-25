package systemservice

import (
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

// UserInfoKey is a numeric key in Acidify's user-property protocol.
type UserInfoKey int32

const (
	UserInfoKeyAvatar       UserInfoKey = 101
	UserInfoKeyBio          UserInfoKey = 102
	UserInfoKeyRemark       UserInfoKey = 103
	UserInfoKeyLevel        UserInfoKey = 105
	UserInfoKeyBusinessList UserInfoKey = 107
	UserInfoKeyNickname     UserInfoKey = 20002
	UserInfoKeyCountry      UserInfoKey = 20003
	UserInfoKeyGender       UserInfoKey = 20009
	UserInfoKeyCity         UserInfoKey = 20020
	UserInfoKeySchool       UserInfoKey = 20021
	UserInfoKeyRegisterTime UserInfoKey = 20026
	UserInfoKeyAge          UserInfoKey = 20037
	UserInfoKeyQid          UserInfoKey = 27394
)

// UserInfoGender matches Acidify's public UserInfoGender values.
type UserInfoGender int32

const (
	UserInfoGenderUnset   UserInfoGender = 0
	UserInfoGenderMale    UserInfoGender = 1
	UserInfoGenderFemale  UserInfoGender = 2
	UserInfoGenderUnknown UserInfoGender = 255
)

// BotUserInfo is the public user information returned by both lookup forms.
type BotUserInfo struct {
	Uin          int64
	Nickname     string
	Bio          string
	Gender       UserInfoGender
	Remark       string
	Level        int32
	Country      string
	City         string
	School       string
	RegisterTime int64
	Age          int32
	Qid          string
}

var fetchUserInfoKeys = []UserInfoKey{
	UserInfoKeyNickname,
	UserInfoKeyBio,
	UserInfoKeyGender,
	UserInfoKeyRemark,
	UserInfoKeyLevel,
	UserInfoKeyCountry,
	UserInfoKeyCity,
	UserInfoKeySchool,
	UserInfoKeyRegisterTime,
	UserInfoKeyAge,
	UserInfoKeyQid,
}

// FetchUserInfoByUin looks up a user by QQ number. Acidify assigns this one
// operation an SSO reserved message type of zero instead of the default 32.
var FetchUserInfoByUin = newFetchUserInfoByUinService()

// FetchUserInfoByUid looks up a user by UID.
var FetchUserInfoByUid = service.NewOIDBService(0xfe1, 2, false, func(uid string) ([]byte, error) {
	return wire.Marshal(acidifyschemas.OidbFetchUserInfoByUidReqSchema, wire.Message{
		"uid":  uid,
		"keys": fetchUserInfoKeyMessages(),
	})
}, parseFetchUserInfo)

func newFetchUserInfoByUinService() *service.FuncService[int64, BotUserInfo] {
	svc := service.NewOIDBService(0xfe1, 2, true, func(uin int64) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbFetchUserInfoByUinReqSchema, wire.Message{
			"uin":  uin,
			"keys": fetchUserInfoKeyMessages(),
		})
	}, parseFetchUserInfo)
	svc.Meta.SsoReservedMsgType = 0
	return svc
}

func fetchUserInfoKeyMessages() []wire.Message {
	keys := make([]wire.Message, len(fetchUserInfoKeys))
	for i, key := range fetchUserInfoKeys {
		keys[i] = wire.Message{"key": int32(key)}
	}
	return keys
}

func parseFetchUserInfo(payload []byte) (BotUserInfo, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbFetchUserInfoRespSchema, payload)
	if err != nil {
		return BotUserInfo{}, err
	}
	body := childMessage(response, "body")
	properties := childMessage(body, "properties")
	numbers := make(map[int32]int32)
	for _, entry := range childMessages(properties, "numberProps") {
		key, _ := entry["key"].(int32)
		value, _ := entry["value"].(int32)
		numbers[key] = value
	}
	stringsByKey := make(map[int32]string)
	for _, entry := range childMessages(properties, "stringProps") {
		key, _ := entry["key"].(int32)
		value, _ := entry["value"].(string)
		stringsByKey[key] = value
	}

	uin, _ := body["uin"].(int64)
	gender := UserInfoGenderUnknown
	if value, ok := numbers[int32(UserInfoKeyGender)]; ok {
		switch UserInfoGender(value) {
		case UserInfoGenderUnset, UserInfoGenderMale, UserInfoGenderFemale, UserInfoGenderUnknown:
			gender = UserInfoGender(value)
		}
	}
	return BotUserInfo{
		Uin:          uin,
		Nickname:     stringsByKey[int32(UserInfoKeyNickname)],
		Bio:          stringsByKey[int32(UserInfoKeyBio)],
		Gender:       gender,
		Remark:       stringsByKey[int32(UserInfoKeyRemark)],
		Level:        numbers[int32(UserInfoKeyLevel)],
		Country:      stringsByKey[int32(UserInfoKeyCountry)],
		City:         stringsByKey[int32(UserInfoKeyCity)],
		School:       stringsByKey[int32(UserInfoKeySchool)],
		RegisterTime: int64(numbers[int32(UserInfoKeyRegisterTime)]),
		Age:          numbers[int32(UserInfoKeyAge)],
		Qid:          stringsByKey[int32(UserInfoKeyQid)],
	}, nil
}
