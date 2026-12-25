package snowpush

import (
	"fmt"
	"unicode/utf8"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
)

func DecodeGroupSelfJoined(ctx *Context) ([]Event, error) {
	joined, err := decode(schemas.NotifySelfJoinInGroupSchema, ctx.Content, "SelfJoinInGroup")
	if err != nil {
		return nil, err
	}
	groupId := int64Field(joined, "groupUin")
	if groupId > 0x7fffffff {
		groupId = 0
	}
	operatorUid := stringField(joined, "operatorUid")
	return []Event{&GroupMemberJoin{
		Common:      common("group_member_join", ctx.Head.Timestamp, ctx.SelfUin),
		GroupId:     groupId,
		UserUin:     ctx.SelfUin,
		UserUid:     ctx.Deps.SelfUid,
		OperatorUin: resolveUid(ctx.Deps, groupId, operatorUid),
		OperatorUid: operatorUid,
	}}, nil
}

func DecodeGroupInvite(ctx *Context) ([]Event, error) {
	invite, err := decode(schemas.NotifyGroupInviteSchema, ctx.Content, "GroupInvite")
	if err != nil {
		return nil, err
	}
	groupId := int64Field(invite, "groupUin")
	invitorUid := stringField(invite, "invitorUid")
	return []Event{&GroupInvite{
		Common:     common("group_invite", ctx.Head.Timestamp, ctx.SelfUin),
		GroupId:    groupId,
		FromUin:    resolveUid(ctx.Deps, groupId, invitorUid),
		FromUid:    invitorUid,
		InvitedUin: ctx.SelfUin,
		SubType:    "invite",
		Flag:       fmt.Sprintf("invite:%d:%s", groupId, invitorUid),
	}}, nil
}

func DecodeGroupJoinRequest(ctx *Context) ([]Event, error) {
	join, err := decode(schemas.NotifyGroupJoinSchema, ctx.Content, "GroupJoin")
	if err != nil {
		return nil, err
	}
	groupId := int64Field(join, "groupUin")
	uid := stringField(join, "targetUid")
	return []Event{&GroupInvite{
		Common:  common("group_invite", ctx.Head.Timestamp, ctx.SelfUin),
		GroupId: groupId,
		FromUin: resolveUid(ctx.Deps, groupId, uid),
		FromUid: uid,
		SubType: "add",
		Flag:    fmt.Sprintf("add:%d:%s", groupId, uid),
	}}, nil
}

func DecodeGroupInvitation(ctx *Context) ([]Event, error) {
	invitation, err := decode(schemas.NotifyGroupInvitationSchema, ctx.Content, "GroupInvitation")
	if err != nil {
		return nil, err
	}
	if int32Field(invitation, "cmd") != 87 {
		return nil, nil
	}
	info, ok := child(invitation, "info")
	if !ok {
		return nil, nil
	}
	inner, ok := child(info, "inner")
	if !ok {
		return nil, nil
	}
	groupId := int64Field(inner, "groupUin")
	invitorUid := stringField(inner, "invitorUid")
	targetUid := stringField(inner, "targetUid")
	return []Event{&GroupInvite{
		Common:     common("group_invite", ctx.Head.Timestamp, ctx.SelfUin),
		GroupId:    groupId,
		FromUin:    resolveUid(ctx.Deps, groupId, invitorUid),
		FromUid:    invitorUid,
		InvitedUin: resolveUid(ctx.Deps, groupId, targetUid),
		InvitedUid: targetUid,
		SubType:    "invite",
		Flag:       fmt.Sprintf("invite:%d:%s", groupId, invitorUid),
	}}, nil
}

func DecodeGroupAdmin(ctx *Context) ([]Event, error) {
	admin, err := decode(schemas.NotifyGroupAdminSchema, ctx.Content, "GroupAdmin")
	if err != nil {
		return nil, err
	}
	body, ok := child(admin, "body")
	if !ok {
		return nil, nil
	}
	enable, _ := child(body, "extraEnable")
	disable, _ := child(body, "extraDisable")
	enableUid := stringField(enable, "adminUid")
	disableUid := stringField(disable, "adminUid")
	uid := enableUid
	if uid == "" {
		uid = disableUid
	}
	if uid == "" {
		return nil, nil
	}
	groupId := int64Field(admin, "groupUin")
	return []Event{&GroupAdmin{
		Common:  common("group_admin", ctx.Head.Timestamp, ctx.SelfUin),
		GroupId: groupId,
		UserUin: resolveUid(ctx.Deps, groupId, uid),
		Set:     enableUid != "",
	}}, nil
}

func validOperatorUid(data []byte, what string) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("snowpush: %s operator UID is not valid UTF-8", what)
	}
	uid := string(data)
	for _, r := range uid {
		if r <= 0x1f || r == 0x7f {
			return "", fmt.Errorf("snowpush: %s operator UID contains control characters", what)
		}
	}
	return uid, nil
}

func nestedOperatorUid(data []byte, what string) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	info, err := decode(schemas.NotifyOperatorInfoSchema, data, what+" OperatorInfo")
	if err != nil {
		return "", err
	}
	field, _ := child(info, "operatorField")
	uid, err := validOperatorUid([]byte(stringField(field, "uid")), what)
	if err != nil {
		return "", err
	}
	if uid == "" {
		return "", fmt.Errorf("snowpush: %s operator info is missing UID", what)
	}
	return uid, nil
}

func groupChangeOperatorUid(data []byte, what string) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	if data[0] == 0x0a {
		return nestedOperatorUid(data, what)
	}
	return validOperatorUid(data, what)
}

func DecodeGroupMemberJoin(ctx *Context) ([]Event, error) {
	change, err := decode(schemas.NotifyGroupChangeSchema, ctx.Content, "GroupChange")
	if err != nil {
		return nil, err
	}
	groupId := int64Field(change, "groupUin")
	userUid := stringField(change, "memberUid")
	operatorUid, err := groupChangeOperatorUid(bytesField(change, "operatorBytes"), "group member increase")
	if err != nil {
		return nil, err
	}
	operation := int64Field(change, "decreaseType")
	normalized := operation - (operation & 0x80)
	invitorUid := ""
	if normalized == 2 {
		if group, ok := responseGroup(ctx); ok {
			if key, ok := child(group, "messageKey"); ok {
				if extra, ok := child(key, "joinExtra"); ok {
					if origin, ok := child(extra, "origin"); ok && int64Field(origin, "type") != 1 {
						invitorUid, err = validOperatorUid(bytesField(origin, "uid"), "group member invitation origin")
						if err != nil {
							return nil, err
						}
					}
				}
			}
		}
	}
	joinType := "approve"
	if normalized == 3 {
		joinType = "invite"
	}
	return []Event{&GroupMemberJoin{
		Common:      common("group_member_join", ctx.Head.Timestamp, ctx.SelfUin),
		GroupId:     groupId,
		UserUin:     resolveUid(ctx.Deps, groupId, userUid),
		UserUid:     userUid,
		OperatorUin: resolveUid(ctx.Deps, groupId, operatorUid),
		OperatorUid: operatorUid,
		InvitorUin:  resolveUid(ctx.Deps, groupId, invitorUid),
		InvitorUid:  invitorUid,
		JoinType:    joinType,
	}}, nil
}

func DecodeGroupMemberLeave(ctx *Context) ([]Event, error) {
	change, err := decode(schemas.NotifyGroupChangeSchema, ctx.Content, "GroupChange")
	if err != nil {
		return nil, err
	}
	groupId := int64Field(change, "groupUin")
	userUid := stringField(change, "memberUid")
	userUin := resolveUid(ctx.Deps, groupId, userUid)
	decreaseType := int64Field(change, "decreaseType")
	operatorUid := userUid
	operatorUin := userUin
	if decreaseType != 130 {
		data := bytesField(change, "operatorBytes")
		if decreaseType == 3 {
			operatorUid, err = nestedOperatorUid(data, "group member decrease type=3")
		} else {
			operatorUid, err = groupChangeOperatorUid(data, fmt.Sprintf("group member decrease type=%d", decreaseType))
		}
		if err != nil {
			return nil, err
		}
		operatorUin = resolveUid(ctx.Deps, groupId, operatorUid)
	}
	leaveType := "kick"
	switch decreaseType {
	case 129:
		leaveType = "disband"
	case 0, 130:
		leaveType = "leave"
	}
	return []Event{&GroupMemberLeave{
		Common:      common("group_member_leave", ctx.Head.Timestamp, ctx.SelfUin),
		GroupId:     groupId,
		UserUin:     userUin,
		UserUid:     userUid,
		OperatorUin: operatorUin,
		OperatorUid: operatorUid,
		LeaveType:   leaveType,
	}}, nil
}
