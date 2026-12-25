package ext

import (
	"context"
	"fmt"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func IsQuestionAddType(addType uint32) bool { return addType == 4 || addType == 5 || addType == 55 }
func WireAddType(addType uint32) uint32 {
	if addType == 55 {
		return 5
	}
	return addType
}

type SetAddOptionParams struct {
	GroupID       uint64
	AddType       uint32
	GroupQuestion *string
	GroupAnswer   *string
}

var SetAddOption = ackService(0x89a, 0, proton.OidbActionsBaseOidb0x89a0AddOptionSchema,
	func(_ context.Context, _ *Context, p SetAddOptionParams) (wire.Message, error) {
		addType := WireAddType(p.AddType)
		settings := wire.Message{"addType": addType}
		if IsQuestionAddType(p.AddType) {
			question, answer := "", ""
			if p.GroupQuestion != nil {
				question = *p.GroupQuestion
			}
			if addType == 4 && p.GroupAnswer != nil {
				answer = *p.GroupAnswer
			}
			settings["groupQuestion"] = question
			settings["groupAnswer"] = answer
		}
		return wire.Message{"groupUin": p.GroupID, "settings": settings, "field12": uint32(0)}, nil
	})

type SetAddRequestParams struct {
	GroupID          uint32
	Sequence         uint64
	EventType        uint32
	Approve          bool
	Reason           string
	Filtered         bool
	OperateTransInfo []byte
}

var SetAddRequest = func() *ExtensionService[*Context, SetAddRequestParams, NoOutput] {
	service := ackService(0x10c8, 0, proton.OidbActionsBaseOidbGroupRequestActionSchema,
		func(_ context.Context, _ *Context, p SetAddRequestParams) (wire.Message, error) {
			accept := uint32(2)
			if p.Approve {
				accept = 1
			}
			reason := p.Reason
			if reason == "" {
				reason = " "
			}
			body := wire.Message{
				"sequence": p.Sequence, "eventType": p.EventType,
				"groupUin": p.GroupID, "message": reason,
			}
			if len(p.OperateTransInfo) > 0 {
				body["operateTransInfo"] = p.OperateTransInfo
			}
			return wire.Message{"accept": accept, "body": body}, nil
		})
	service.Spec.UINForm = true
	service.Spec.ResolveSubCommand = func(p SetAddRequestParams, _ *Context) int32 {
		if p.Filtered {
			return 2
		}
		return 1
	}
	return service
}()

type SetSearchParams struct {
	GroupID          uint64
	NoFingerOpen     *uint32
	NoCodeFingerOpen *uint32
}

var SetSearch = ackService(0x89a, 0, proton.OidbActionsBaseOidb0x89a0SearchSchema,
	func(_ context.Context, _ *Context, p SetSearchParams) (wire.Message, error) {
		settings := wire.Message{}
		if p.NoFingerOpen != nil {
			settings["noFingerOpen"] = *p.NoFingerOpen
		}
		if p.NoCodeFingerOpen != nil {
			settings["noCodeFingerOpen"] = *p.NoCodeFingerOpen
		}
		return wire.Message{"groupUin": p.GroupID, "settings": settings, "field12": uint32(0)}, nil
	})

type GroupMemberInvitePolicy string

const (
	MemberInviteDisabled           GroupMemberInvitePolicy = "disabled"
	MemberInviteRequireApproval    GroupMemberInvitePolicy = "require_approval"
	MemberInviteNoApproval         GroupMemberInvitePolicy = "no_approval"
	MemberInviteNoApprovalUnder100 GroupMemberInvitePolicy = "no_approval_under_100"
	MemberInvitePrivilegeMask      uint32                  = 0x06100000
)

func MergeMemberInvitePrivilegeFlag(current uint32, policy GroupMemberInvitePolicy) (uint32, error) {
	var requested uint32
	switch policy {
	case MemberInviteDisabled:
		requested = 0x04000000
	case MemberInviteRequireApproval:
	case MemberInviteNoApproval:
		requested = 0x00100000
	case MemberInviteNoApprovalUnder100:
		requested = 0x02000000
	default:
		return 0, fmt.Errorf("unknown group member invite policy %q", policy)
	}
	return (current &^ MemberInvitePrivilegeMask) | (requested & MemberInvitePrivilegeMask), nil
}

func DecodeMemberInvitePolicy(flag uint32) GroupMemberInvitePolicy {
	bits := flag & MemberInvitePrivilegeMask
	if bits&0x04000000 != 0 {
		return MemberInviteDisabled
	}
	if bits&0x02000000 != 0 {
		return MemberInviteNoApprovalUnder100
	}
	if bits&0x00100000 != 0 {
		return MemberInviteNoApproval
	}
	return MemberInviteRequireApproval
}

type SetMemberInvitePolicyParams struct {
	GroupID              uint64
	CurrentPrivilegeFlag uint32
	Policy               GroupMemberInvitePolicy
}

var SetMemberInvitePolicy = ackService(0x89a, 0, proton.OidbActionsBaseOidb0x89a0InvitePolicySchema,
	func(_ context.Context, _ *Context, p SetMemberInvitePolicyParams) (wire.Message, error) {
		flag, err := MergeMemberInvitePrivilegeFlag(p.CurrentPrivilegeFlag, p.Policy)
		if err != nil {
			return nil, err
		}
		allow := uint32(1)
		if p.Policy == MemberInviteDisabled {
			allow = 0
		}
		return wire.Message{
			"groupUin": p.GroupID,
			"settings": wire.Message{
				"appPrivilegeFlag": flag, "appPrivilegeMask": MemberInvitePrivilegeMask, "allowMemberInvite": allow,
			},
		}, nil
	})

const GroupHistoryVisibilityMask uint32 = 0x4

func MergeGroupHistoryVisibility(current uint32, visible bool) uint32 {
	if visible {
		return current | GroupHistoryVisibilityMask
	}
	return current &^ GroupHistoryVisibilityMask
}

func DecodeGroupHistoryVisibility(flag uint32) bool {
	return flag == 1 || flag&GroupHistoryVisibilityMask != 0
}

type SetNewMemberHistoryVisibilityParams struct {
	GroupID uint64
	Visible bool
}

var SetNewMemberHistoryVisibility = ackService(0x89a, 0, proton.OidbActionsBaseOidb0x89a0HistoryVisibilitySchema,
	func(_ context.Context, _ *Context, p SetNewMemberHistoryVisibilityParams) (wire.Message, error) {
		value := uint32(0)
		if p.Visible {
			value = GroupHistoryVisibilityMask
		}
		return wire.Message{
			"groupUin": p.GroupID,
			"settings": wire.Message{"groupFlagExt4": value, "groupFlagExt4Mask": GroupHistoryVisibilityMask},
		}, nil
	})

type GroupMemberPermission string

const (
	MemberUploadAlbum      GroupMemberPermission = "upload_album"
	MemberTemporarySession GroupMemberPermission = "temporary_session"
	MemberCreateGroup      GroupMemberPermission = "create_group"
)

var GroupMemberPermissionMasks = map[GroupMemberPermission]uint32{
	MemberUploadAlbum: 0x1, MemberTemporarySession: 0x10000, MemberCreateGroup: 0x8000,
}

func MergeGroupMemberPermission(current uint32, permission GroupMemberPermission, allow bool) (uint32, error) {
	mask, ok := GroupMemberPermissionMasks[permission]
	if !ok {
		return 0, fmt.Errorf("unknown group member permission %q", permission)
	}
	if allow {
		return current &^ mask, nil
	}
	return current | mask, nil
}

type GroupMemberPermissions struct {
	AllowMemberUploadAlbum      bool
	AllowMemberTemporarySession bool
	AllowMemberCreateGroup      bool
}

func DecodeGroupMemberPermissions(flag uint32) GroupMemberPermissions {
	return GroupMemberPermissions{
		AllowMemberUploadAlbum:      flag&GroupMemberPermissionMasks[MemberUploadAlbum] == 0,
		AllowMemberTemporarySession: flag&GroupMemberPermissionMasks[MemberTemporarySession] == 0,
		AllowMemberCreateGroup:      flag&GroupMemberPermissionMasks[MemberCreateGroup] == 0,
	}
}

type SetMemberPermissionParams struct {
	GroupID              uint64
	CurrentPrivilegeFlag uint32
	Permission           GroupMemberPermission
	Allow                bool
}

var SetMemberPermission = ackService(0x89a, 0, proton.OidbActionsBaseOidb0x89a0MemberPermissionSchema,
	func(_ context.Context, _ *Context, p SetMemberPermissionParams) (wire.Message, error) {
		flag, err := MergeGroupMemberPermission(p.CurrentPrivilegeFlag, p.Permission, p.Allow)
		if err != nil {
			return nil, err
		}
		return wire.Message{
			"groupUin": p.GroupID,
			"settings": wire.Message{"appPrivilegeFlag": flag, "appPrivilegeMask": GroupMemberPermissionMasks[p.Permission]},
		}, nil
	})

type ModifyGroupExtInfoParams struct {
	GroupID            uint32
	RobotMemberSwitch  *uint32
	RobotMemberExamine *uint32
}

var ModifyGroupExtInfo = func() *ExtensionService[*Context, ModifyGroupExtInfoParams, NoOutput] {
	service := NewExtensionService(NewOidbCallSpec(0xf00, 3,
		proton.OidbActionsGroupExtOidbModifyGroupExtReqSchema, proton.OidbActionsGroupExtOidbModifyGroupExtRespSchema,
		func(_ context.Context, _ *Context, p ModifyGroupExtInfoParams) (wire.Message, error) {
			ext := wire.Message{}
			if p.RobotMemberSwitch != nil {
				ext["inviteRobotMemberSwitch"] = *p.RobotMemberSwitch
			}
			if p.RobotMemberExamine != nil {
				ext["inviteRobotMemberExamine"] = *p.RobotMemberExamine
			}
			return wire.Message{"groupCode": p.GroupID, "info": wire.Message{"groupCode": p.GroupID, "ext": ext}}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
			if result := Int64(body, "result"); result != 0 {
				return NoOutput{}, fmt.Errorf("modifyGroupExtInfo failed: result=%d", result)
			}
			return NoOutput{}, nil
		}))
	service.Spec.UINForm = true
	service.InvokeFunc = func(ctx context.Context, deps *Context, p ModifyGroupExtInfoParams, timeout ...time.Duration) (NoOutput, error) {
		if p.RobotMemberSwitch == nil && p.RobotMemberExamine == nil {
			return NoOutput{}, nil
		}
		return InvokeOidb(ctx, deps, service.Spec, p, timeout...)
	}
	return service
}()

type GetGroupExtInfoParams struct{ GroupID uint64 }
type GroupExtRobotOption struct {
	RobotMemberSwitch  uint32
	RobotMemberExamine uint32
}

var FetchGroupExtInfo = func() *ExtensionService[*Context, GetGroupExtInfoParams, GroupExtRobotOption] {
	service := NewExtensionService(NewOidbCallSpec(0xef0, 1,
		proton.OidbActionsGroupExtOidbGetGroupExtReqSchema, proton.OidbActionsGroupExtOidbGetGroupExtRespSchema,
		func(_ context.Context, _ *Context, p GetGroupExtInfoParams) (wire.Message, error) {
			return wire.Message{
				"groupCodes": []uint64{p.GroupID},
				"filter":     wire.Message{"inviteRobotMemberSwitch": uint32(1), "inviteRobotMemberExamine": uint32(1)},
			}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (GroupExtRobotOption, error) {
			items := Messages(body, "items")
			if len(items) == 0 {
				return GroupExtRobotOption{}, fmt.Errorf("unable to read group robot-add option")
			}
			if code := Uint32(items[0], "resultCode"); code != 0 {
				return GroupExtRobotOption{}, fmt.Errorf("unable to read group robot-add option: result=%d", code)
			}
			ext := Message(items[0], "ext")
			return GroupExtRobotOption{RobotMemberSwitch: Uint32(ext, "inviteRobotMemberSwitch"), RobotMemberExamine: Uint32(ext, "inviteRobotMemberExamine")}, nil
		}))
	service.Spec.UINForm = true
	return service
}()

type GetAtAllRemainParams struct{ GroupID uint64 }
type AtAllRemain struct {
	CanAtAll                 bool
	RemainAtAllCountForGroup uint32
	RemainAtAllCountForUIN   uint32
}

var GetAtAllRemain = NewExtensionService(NewOidbCallSpec(0x8a7, 0,
	proton.OidbActionsBaseOidb0x8a7ReqSchema, proton.OidbActionsBaseOidb0x8a7RespSchema,
	func(_ context.Context, deps *Context, p GetAtAllRemainParams) (wire.Message, error) {
		uin, err := deps.SelfUIN()
		if err != nil {
			return nil, err
		}
		return wire.Message{
			"basic1": uint32(1), "basic2": uint32(2), "basic3": uint32(1),
			"uin": uin, "groupId": p.GroupID, "type": uint32(0),
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (AtAllRemain, error) {
		return AtAllRemain{
			CanAtAll: Bool(body, "canAtAll"), RemainAtAllCountForGroup: Uint32(body, "groupRemain"),
			RemainAtAllCountForUIN: Uint32(body, "uinRemain"),
		}, nil
	}))
