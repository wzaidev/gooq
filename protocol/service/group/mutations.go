package group

import (
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

var SendGroupNudge = NewSendGroupNudgeService()
var SetGroupEssenceMessageSet = NewSetGroupEssenceMessageService(true)
var SetGroupEssenceMessageUnset = NewSetGroupEssenceMessageService(false)
var SetGroupMessageReactionAdd = NewSetGroupMessageReactionService(true)
var SetGroupMessageReactionRemove = NewSetGroupMessageReactionService(false)
var SetGroupName = NewSetGroupNameService()
var SetGroupRequestNormal = NewSetGroupRequestService(false)
var SetGroupRequestFiltered = NewSetGroupRequestService(true)
var SetGroupWholeMute = NewSetGroupWholeMuteService()
var SetMemberAdmin = NewSetMemberAdminService()
var SetMemberCard = NewSetMemberCardService()
var SetMemberMute = NewSetMemberMuteService()
var SetMemberTitle = NewSetMemberTitleService()
var QuitGroup = NewQuitGroupService()
var KickMember = NewKickMemberService()

func NewSendGroupNudgeService() *service.FuncService[SendGroupNudgeInput, service.NoOutput] {
	return service.NewNoOutputOIDBService(0xed3, 1, false, func(input SendGroupNudgeInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbPokeReqSchema, wire.Message{
			"targetUin": input.TargetUin,
			"groupUin":  input.GroupUin,
			"friendUin": int64(0),
			"ext":       int32(0),
		})
	})
}

// SetGroupEssenceMessage selects set (subcommand 1) or unset (subcommand 2).
func SetGroupEssenceMessage(isSet bool) *service.FuncService[SetGroupEssenceMessageInput, service.NoOutput] {
	return NewSetGroupEssenceMessageService(isSet)
}

func NewSetGroupEssenceMessageService(isSet bool) *service.FuncService[SetGroupEssenceMessageInput, service.NoOutput] {
	subcommand := int32(2)
	if isSet {
		subcommand = 1
	}
	return service.NewNoOutputOIDBService(0xeac, subcommand, false, func(input SetGroupEssenceMessageInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbSetGroupEssenceMessageReqSchema, wire.Message{
			"groupCode": input.GroupUin,
			"sequence":  input.Sequence,
			"random":    input.Random,
		})
	})
}

// SetGroupMessageReaction selects add (subcommand 1) or remove (subcommand 2).
func SetGroupMessageReaction(isAdd bool) *service.FuncService[SetGroupMessageReactionInput, service.NoOutput] {
	return NewSetGroupMessageReactionService(isAdd)
}

func NewSetGroupMessageReactionService(isAdd bool) *service.FuncService[SetGroupMessageReactionInput, service.NoOutput] {
	subcommand := int32(2)
	if isAdd {
		subcommand = 1
	}
	return service.NewNoOutputOIDBService(0x9082, subcommand, false, func(input SetGroupMessageReactionInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbSetGroupMessageReactionReqSchema, wire.Message{
			"groupCode": input.GroupUin,
			"sequence":  input.Sequence,
			"code":      input.Code,
			"type":      input.Type,
		})
	})
}

func NewSetGroupNameService() *service.FuncService[SetGroupNameInput, service.NoOutput] {
	return service.NewNoOutputOIDBService(0x89a, 15, false, func(input SetGroupNameInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbSetGroupNameReqSchema, wire.Message{
			"groupCode":  input.GroupUin,
			"targetName": input.GroupName,
		})
	})
}

// SetGroupRequest selects normal (subcommand 1) or filtered-risk (subcommand 2).
func SetGroupRequest(isFiltered bool) *service.FuncService[SetGroupRequestInput, service.NoOutput] {
	return NewSetGroupRequestService(isFiltered)
}

func NewSetGroupRequestService(isFiltered bool) *service.FuncService[SetGroupRequestInput, service.NoOutput] {
	subcommand := int32(1)
	if isFiltered {
		subcommand = 2
	}
	return service.NewNoOutputOIDBService(0x10c8, subcommand, false, func(input SetGroupRequestInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbSetGroupRequestReqSchema, wire.Message{
			"accept": input.Accept,
			"body": wire.Message{
				"sequence":  input.Sequence,
				"eventType": input.EventType,
				"groupUin":  input.GroupUin,
				"message":   input.Reason,
			},
		})
	})
}

var setGroupWholeMuteEncodeDefaultsSchema = func() *wire.Schema {
	state := encodeDefaultsSchema(acidifyschemas.OidbSetGroupWholeMuteReqStateSchema, nil)
	return encodeDefaultsSchema(acidifyschemas.OidbSetGroupWholeMuteReqSchema, map[string]*wire.Schema{
		"state": state,
	})
}()

func NewSetGroupWholeMuteService() *service.FuncService[SetGroupWholeMuteInput, service.NoOutput] {
	return service.NewNoOutputOIDBService(0x89a, 0, false, func(input SetGroupWholeMuteInput) ([]byte, error) {
		state := int32(0)
		if input.IsMute {
			state = -1
		}
		return wire.Marshal(setGroupWholeMuteEncodeDefaultsSchema, wire.Message{
			"groupCode": input.GroupUin,
			"state":     wire.Message{"isMute": state},
		})
	})
}

func NewSetMemberAdminService() *service.FuncService[SetMemberAdminInput, service.NoOutput] {
	return service.NewNoOutputOIDBService(0x1096, 1, false, func(input SetMemberAdminInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbSetMemberAdminReqSchema, wire.Message{
			"groupCode": input.GroupUin,
			"targetUid": input.MemberUid,
			"isAdmin":   input.IsAdmin,
		})
	})
}

func NewSetMemberCardService() *service.FuncService[SetMemberCardInput, service.NoOutput] {
	return service.NewNoOutputOIDBService(0x8fc, 3, false, func(input SetMemberCardInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x8FCReqSchema, wire.Message{
			"groupCode": input.GroupUin,
			"memLevelInfo": []wire.Message{{
				"uid":            input.MemberUid,
				"specialTitle":   []byte{},
				"uinName":        []byte{},
				"memberCardName": []byte(input.Card),
				"phone":          []byte{},
				"email":          []byte{},
				"remark":         []byte{},
			}},
			"client":  wire.Message{},
			"authKey": []byte{},
		})
	})
}

func NewSetMemberMuteService() *service.FuncService[SetMemberMuteInput, service.NoOutput] {
	return service.NewNoOutputOIDBService(0x1253, 1, false, func(input SetMemberMuteInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbSetMemberMuteReqSchema, wire.Message{
			"groupCode": input.GroupUin,
			"type":      int32(1),
			"body": wire.Message{
				"targetUid": input.MemberUid,
				"duration":  input.Duration,
			},
		})
	})
}

func NewSetMemberTitleService() *service.FuncService[SetMemberTitleInput, service.NoOutput] {
	return service.NewNoOutputOIDBService(0x8fc, 2, false, func(input SetMemberTitleInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbOidb0x8FCReqSchema, wire.Message{
			"groupCode": input.GroupUin,
			"memLevelInfo": []wire.Message{{
				"uid":                    input.MemberUid,
				"specialTitle":           []byte(input.SpecialTitle),
				"specialTitleExpireTime": int32(-1),
				"uinName":                []byte{},
				"memberCardName":         []byte{},
				"phone":                  []byte{},
				"email":                  []byte{},
				"remark":                 []byte{},
			}},
			"client":  wire.Message{},
			"authKey": []byte{},
		})
	})
}

func NewQuitGroupService() *service.FuncService[QuitGroupInput, service.NoOutput] {
	return service.NewNoOutputOIDBService(0x1097, 1, false, func(input QuitGroupInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbQuitGroupReqSchema, wire.Message{
			"groupCode": input.GroupUin,
		})
	})
}

func NewKickMemberService() *service.FuncService[KickMemberInput, service.NoOutput] {
	return service.NewNoOutputOIDBService(0x8a0, 1, false, func(input KickMemberInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.OidbKickMemberReqSchema, wire.Message{
			"groupCode":        input.GroupUin,
			"kickFlag":         int32(0),
			"targetUid":        input.MemberUid,
			"rejectAddRequest": input.RejectAddRequest,
			"reason":           input.Reason,
		})
	})
}
