package ext

import (
	"context"
	"fmt"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type MuteAllParams struct {
	GroupID uint32
	Enable  bool
}

var MuteAll = ackService(0x89a, 0, proton.OidbActionsBaseOidbMuteAllSchema,
	func(_ context.Context, _ *Context, p MuteAllParams) (wire.Message, error) {
		state := uint32(0)
		if p.Enable {
			state = 0xffffffff
		}
		return wire.Message{"groupUin": p.GroupID, "muteState": wire.Message{"state": state}}, nil
	})

type MuteMemberParams struct {
	GroupID  uint64
	UserID   uint64
	Duration uint32
}

var MuteMember = ackService(0x1253, 1, proton.OidbActionsBaseOidbMuteMemberSchema,
	func(ctx context.Context, deps *Context, p MuteMemberParams) (wire.Message, error) {
		uid, err := deps.ResolveUserUID(ctx, p.UserID, p.GroupID)
		if err != nil {
			return nil, err
		}
		return wire.Message{
			"groupUin": uint32(p.GroupID), "type": uint32(1),
			"body": wire.Message{"targetUid": uid, "duration": p.Duration},
		}, nil
	})

type KickMemberParams struct {
	GroupID uint64
	UserID  uint64
	Reject  bool
	Reason  string
}

func checkKickResults(body wire.Message, operation string) (NoOutput, error) {
	for _, result := range Messages(body, "results") {
		if code := Uint32(result, "result"); code != 0 {
			return NoOutput{}, fmt.Errorf("%s failed: result=%d", operation, code)
		}
	}
	return NoOutput{}, nil
}

var KickMember = NewExtensionService(NewOidbCallSpec(0x8a0, 1,
	proton.OidbActionsBaseOidbKickMemberSchema, proton.OidbActionsBaseOidbKickMemberResponseSchema,
	func(ctx context.Context, deps *Context, p KickMemberParams) (wire.Message, error) {
		uid, err := deps.ResolveUserUID(ctx, p.UserID, p.GroupID)
		if err != nil {
			return nil, err
		}
		return wire.Message{
			"groupUin": uint32(p.GroupID), "targetUid": uid,
			"rejectAddRequest": p.Reject, "reason": p.Reason,
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
		return checkKickResults(body, "kick member")
	}))

type KickMembersParams struct {
	GroupID uint64
	UserIDs []uint64
	Reject  bool
}

var KickMembers = NewExtensionService(NewOidbCallSpec(0x8a0, 1,
	proton.OidbActionsBaseOidb0x8a0ReqSchema, proton.OidbActionsBaseOidbKickMemberResponseSchema,
	func(ctx context.Context, deps *Context, p KickMembersParams) (wire.Message, error) {
		uids := make([]string, 0, len(p.UserIDs))
		for _, uin := range p.UserIDs {
			uid, err := deps.ResolveUserUID(ctx, uin, p.GroupID)
			if err != nil {
				return nil, err
			}
			uids = append(uids, uid)
		}
		reject := uint32(0)
		if p.Reject {
			reject = 1
		}
		return wire.Message{
			"groupId": p.GroupID, "targetUids": uids, "rejectAddRequest": reject,
			"kickReason": []byte{}, "field12": uint32(0),
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
		return checkKickResults(body, "kick members")
	}))

type LeaveGroupParams struct{ GroupID uint32 }

var LeaveGroup = ackService(0x1097, 1, proton.OidbActionsBaseOidbLeaveGroupSchema,
	func(_ context.Context, _ *Context, p LeaveGroupParams) (wire.Message, error) {
		return wire.Message{"groupUin": p.GroupID}, nil
	})

type SetAdminParams struct {
	GroupID uint64
	UserID  uint64
	Enable  bool
}

var SetAdmin = ackService(0x1096, 1, proton.OidbActionsBaseOidbSetAdminSchema,
	func(ctx context.Context, deps *Context, p SetAdminParams) (wire.Message, error) {
		uid, err := deps.ResolveUserUID(ctx, p.UserID, p.GroupID)
		if err != nil {
			return nil, err
		}
		return wire.Message{"groupUin": uint32(p.GroupID), "uid": uid, "isAdmin": p.Enable}, nil
	})

type SetMemberCardParams struct {
	GroupID uint64
	UserID  uint64
	Card    string
}

var SetMemberCard = ackService(0x8fc, 3, proton.OidbActionsBaseOidbRenameMemberSchema,
	func(ctx context.Context, deps *Context, p SetMemberCardParams) (wire.Message, error) {
		uid, err := deps.ResolveUserUID(ctx, p.UserID, p.GroupID)
		if err != nil {
			return nil, err
		}
		return wire.Message{
			"groupUin": uint32(p.GroupID),
			"body":     wire.Message{"targetUid": uid, "targetName": p.Card},
		}, nil
	})

type SetGroupNameParams struct {
	GroupID uint32
	Name    string
}

var SetGroupName = ackService(0x89a, 15, proton.OidbActionsBaseOidbRenameGroupSchema,
	func(_ context.Context, _ *Context, p SetGroupNameParams) (wire.Message, error) {
		return wire.Message{"groupUin": p.GroupID, "body": wire.Message{"targetName": p.Name}}, nil
	})

type SetGroupRemarkParams struct {
	GroupID uint64
	Remark  string
}

var SetGroupRemark = func() *ExtensionService[*Context, SetGroupRemarkParams, NoOutput] {
	service := ackService(0xf16, 1, proton.OidbActionsBaseOidb0xf16ReqSchema,
		func(_ context.Context, _ *Context, p SetGroupRemarkParams) (wire.Message, error) {
			return wire.Message{"inner": wire.Message{"groupId": p.GroupID, "remark": p.Remark}, "field12": uint32(0)}, nil
		})
	service.InvokeFunc = func(ctx context.Context, deps *Context, p SetGroupRemarkParams, timeout ...time.Duration) (NoOutput, error) {
		result, err := InvokeOidb(ctx, deps, service.Spec, p, timeout...)
		if err != nil {
			return result, err
		}
		if identity, identityErr := requireIdentity(deps); identityErr == nil {
			updated, updateErr := identity.UpdateGroupRemark(p.GroupID, p.Remark)
			deps.localError("local identity synchronization failed after confirmed group remark update", updateErr)
			if updateErr == nil && !updated {
				deps.localWarning("local group roster did not contain server-confirmed remark target")
			}
		} else {
			deps.localError("local identity synchronization failed after confirmed group remark update", identityErr)
		}
		return result, nil
	}
	return service
}()

type SetSpecialTitleParams struct {
	GroupID uint64
	UserID  uint64
	Title   string
}

var SetSpecialTitle = ackService(0x8fc, 2, proton.OidbActionsBaseOidbSpecialTitleSchema,
	func(ctx context.Context, deps *Context, p SetSpecialTitleParams) (wire.Message, error) {
		uid, err := deps.ResolveUserUID(ctx, p.UserID, p.GroupID)
		if err != nil {
			return nil, err
		}
		return wire.Message{
			"groupUin": uint32(p.GroupID),
			"body": wire.Message{
				"targetUid": uid, "specialTitle": p.Title, "expireTime": int32(-1), "uinName": p.Title,
			},
		}, nil
	})
