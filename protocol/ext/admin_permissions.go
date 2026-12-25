package ext

import (
	"context"
	"fmt"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type SetAdminReceiveVerifyParams struct {
	GroupID uint64
	UserID  uint64
	Enable  bool
}

var SetAdminReceiveVerify = func() *RawExtensionService[*Context, SetAdminReceiveVerifyParams, wire.Message, NoOutput] {
	service := NewRawExtensionService[*Context, SetAdminReceiveVerifyParams, wire.Message, NoOutput](NewOidbCallSpec(0x904, 1,
		proton.OidbActionsGroupAdminPermissionsSetGroupAdminReceiveVerifyRequestSchema,
		proton.OidbActionsGroupAdminPermissionsSetGroupAdminReceiveVerifyResponseSchema,
		func(_ context.Context, _ *Context, p SetAdminReceiveVerifyParams) (wire.Message, error) {
			operate := uint32(0)
			if p.Enable {
				operate = 1
			}
			return wire.Message{
				"groupCode": p.GroupID,
				"operation": wire.Message{"adminUins": []uint64{p.UserID}, "authority": uint32(1), "operate": operate},
			}, nil
		}, RawBody[*Context]))
	service.Spec.UINForm = true
	service.InvokeFunc = func(ctx context.Context, deps *Context, p SetAdminReceiveVerifyParams, timeout ...time.Duration) (NoOutput, error) {
		body, err := InvokeOidb(ctx, deps, service.Spec, p, timeout...)
		if err != nil {
			return NoOutput{}, err
		}
		if Uint64(body, "groupCode") != p.GroupID {
			return NoOutput{}, fmt.Errorf("administrator receive-verify response has a missing or mismatched group")
		}
		confirmed := false
		for _, uin := range Uint64s(Message(body, "result"), "successfulUins") {
			if uin == p.UserID {
				confirmed = true
				break
			}
		}
		if !confirmed {
			return NoOutput{}, fmt.Errorf("administrator receive-verify response did not confirm the target member")
		}
		return NoOutput{}, nil
	}
	return service
}()

type GetAdminReceiveVerifyParams struct {
	GroupID uint64
	UserID  uint64
	// UserUID may be supplied by an already-resolved caller. Invoke resolves it
	// from UserID when empty, matching SnowLuma's public namespace surface.
	UserUID string
}

var GetAdminReceiveVerify = func() *RawExtensionService[*Context, GetAdminReceiveVerifyParams, wire.Message, *bool] {
	service := NewRawExtensionService[*Context, GetAdminReceiveVerifyParams, wire.Message, *bool](NewOidbCallSpec(0xfe7, 4,
		proton.OidbActionsGroupAdminPermissionsGetGroupAdminReceiveVerifyRequestSchema,
		proton.OidbActionsGroupAdminPermissionsGetGroupAdminReceiveVerifyResponseSchema,
		func(_ context.Context, _ *Context, p GetAdminReceiveVerifyParams) (wire.Message, error) {
			return wire.Message{
				"groupCode": p.GroupID, "field2": uint32(3), "field3": uint32(0),
				"filter":  wire.Message{"memberFlagExt": uint32(1)},
				"members": []wire.Message{{"uid": p.UserUID}},
			}, nil
		}, RawBody[*Context]))
	service.InvokeFunc = func(ctx context.Context, deps *Context, p GetAdminReceiveVerifyParams, timeout ...time.Duration) (*bool, error) {
		if p.UserUID == "" {
			uid, err := deps.ResolveUserUID(ctx, p.UserID, p.GroupID)
			if err != nil {
				return nil, err
			}
			p.UserUID = uid
		}
		body, err := InvokeOidb(ctx, deps, service.Spec, p, timeout...)
		if err != nil {
			return nil, err
		}
		if Uint64(body, "groupCode") != p.GroupID {
			return nil, fmt.Errorf("administrator receive-verify response has a missing or mismatched group")
		}
		var matches []wire.Message
		for _, member := range Messages(body, "members") {
			if String(Message(member, "identity"), "uid") == p.UserUID {
				matches = append(matches, member)
			}
		}
		if len(matches) != 1 {
			return nil, fmt.Errorf("administrator receive-verify response must contain exactly one matching member")
		}
		identity := Message(matches[0], "identity")
		if Has(identity, "uin") && Uint64(identity, "uin") != p.UserID {
			return nil, fmt.Errorf("administrator receive-verify response has a mismatched member UIN")
		}
		if !Has(matches[0], "memberFlagExt") {
			return nil, nil
		}
		enabled := Uint32(matches[0], "memberFlagExt")&64 == 0
		return &enabled, nil
	}
	return service
}()

type SetAdminPermissionsParams struct {
	GroupID             uint64
	UserID              uint64
	RecallMemberMessage *bool
	KickMember          *bool
	KickMemberPerDay    *uint32
}

func validKickLimit(limit uint32) bool {
	switch limit {
	case 0, 5, 10, 20, 50, 100, 200:
		return true
	default:
		return false
	}
}

var SetAdminPermissions = ackService(0x9c1c, 2,
	proton.OidbActionsGroupAdminPermissionsSetGroupAdminPermissionsRequestSchema,
	func(_ context.Context, _ *Context, p SetAdminPermissionsParams) (wire.Message, error) {
		if p.RecallMemberMessage == nil && p.KickMember == nil {
			return nil, fmt.Errorf("at least one administrator permission must be specified")
		}
		if p.KickMember != nil && *p.KickMember {
			if p.KickMemberPerDay == nil || !validKickLimit(*p.KickMemberPerDay) {
				return nil, fmt.Errorf("enabling kick_member requires kick_member_per_day: 0, 5, 10, 20, 50, 100 or 200")
			}
		} else if p.KickMemberPerDay != nil {
			return nil, fmt.Errorf("kick_member_per_day requires kick_member=true")
		}
		permissions := []wire.Message{}
		if p.KickMember != nil {
			value := uint32(2)
			if *p.KickMember {
				value = 1
			}
			permission := wire.Message{"item": uint32(1), "value": value}
			if *p.KickMember {
				extra, err := wire.Marshal(proton.OidbActionsGroupAdminPermissionsGroupAdminKickLimitSchema, wire.Message{"maxKickPerDay": *p.KickMemberPerDay})
				if err != nil {
					return nil, err
				}
				permission["extra"] = extra
			}
			permissions = append(permissions, permission)
		}
		if p.RecallMemberMessage != nil {
			value := uint32(2)
			if *p.RecallMemberMessage {
				value = 1
			}
			permissions = append(permissions, wire.Message{"item": uint32(2), "value": value})
		}
		return wire.Message{"groupCode": p.GroupID, "memberUin": p.UserID, "permissions": permissions}, nil
	})

type GetAdminPermissionsParams struct {
	GroupID uint64
	UserID  uint64
}

type AdminPermissionsSnapshot struct {
	RecallMemberMessage *bool
	KickMember          *bool
	KickMemberPerDay    *uint32
}

var GetAdminPermissions = func() *RawExtensionService[*Context, GetAdminPermissionsParams, wire.Message, AdminPermissionsSnapshot] {
	service := NewRawExtensionService[*Context, GetAdminPermissionsParams, wire.Message, AdminPermissionsSnapshot](NewOidbCallSpec(0x9164, 2,
		proton.OidbActionsGroupAdminPermissionsGetGroupAdminPermissionsRequestSchema,
		proton.OidbActionsGroupAdminPermissionsGetGroupAdminPermissionsResponseSchema,
		func(_ context.Context, _ *Context, p GetAdminPermissionsParams) (wire.Message, error) {
			return wire.Message{
				"groupCode": p.GroupID, "memberUins": []uint64{p.UserID},
				"filter": wire.Message{"permissions": []byte{1}},
			}, nil
		}, RawBody[*Context]))
	service.Spec.UINForm = true
	service.InvokeFunc = func(ctx context.Context, deps *Context, p GetAdminPermissionsParams, timeout ...time.Duration) (AdminPermissionsSnapshot, error) {
		body, err := InvokeOidb(ctx, deps, service.Spec, p, timeout...)
		if err != nil {
			return AdminPermissionsSnapshot{}, err
		}
		return decodeAdminPermissions(body, p.GroupID, p.UserID, true)
	}
	return service
}()

func decodeAdminPermissions(body wire.Message, groupID, userID uint64, validateTarget bool) (AdminPermissionsSnapshot, error) {
	var snapshot AdminPermissionsSnapshot
	if validateTarget && Uint64(body, "groupCode") != groupID {
		return snapshot, fmt.Errorf("administrator permissions response has a missing or mismatched group")
	}
	var matches []wire.Message
	for _, member := range Messages(body, "members") {
		if !validateTarget || Uint64(member, "memberUin") == userID {
			matches = append(matches, member)
		}
	}
	if len(matches) != 1 {
		return snapshot, fmt.Errorf("administrator permissions response must contain exactly one matching member")
	}
	permissions := Message(Message(matches[0], "ext"), "permissions")
	seen := map[uint32]bool{}
	for _, permission := range Messages(permissions, "items") {
		id := Uint32(permission, "item")
		if id != 1 && id != 2 {
			continue
		}
		if seen[id] {
			return snapshot, fmt.Errorf("administrator permissions response contains duplicate item %d", id)
		}
		seen[id] = true
		value := Uint32(permission, "value")
		if value > 2 {
			return snapshot, fmt.Errorf("administrator permission %d has unsupported value %d", id, value)
		}
		var enabled *bool
		if value != 0 {
			v := value == 1
			enabled = &v
		}
		if id == 2 {
			snapshot.RecallMemberMessage = enabled
			continue
		}
		snapshot.KickMember = enabled
		if enabled != nil && *enabled {
			limit, err := wire.Unmarshal(proton.OidbActionsGroupAdminPermissionsGroupAdminKickLimitSchema, Bytes(permission, "extra"))
			if err != nil {
				return snapshot, fmt.Errorf("invalid administrator kick limit: %w", err)
			}
			max := Uint32(limit, "maxKickPerDay")
			snapshot.KickMemberPerDay = &max
		}
	}
	return snapshot, nil
}

type GetGroupCategoryTagsParams struct{ GroupClass uint64 }
type GroupCategoryTag struct {
	ID   uint32
	Name string
	Type uint32
}
type GroupCategoryTagsResult struct{ Tags []GroupCategoryTag }

func validateGroupClass(class uint64) error {
	if class > 0xffffffff {
		return fmt.Errorf("group class %d is out of range", class)
	}
	return nil
}

var GetGroupCategoryTags = NewExtensionService(NewOidbCallSpec(0x967c, 0,
	proton.OidbActionsGroupCategoryTagOidbGetGroupCategoryTagsSchema,
	proton.OidbActionsGroupCategoryTagOidbGetGroupCategoryTagsRespSchema,
	func(_ context.Context, _ *Context, p GetGroupCategoryTagsParams) (wire.Message, error) {
		if err := validateGroupClass(p.GroupClass); err != nil {
			return nil, err
		}
		return wire.Message{"groupClass": uint32(p.GroupClass)}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (GroupCategoryTagsResult, error) {
		result := GroupCategoryTagsResult{Tags: []GroupCategoryTag{}}
		for _, tag := range Messages(body, "tags") {
			result.Tags = append(result.Tags, GroupCategoryTag{ID: Uint32(tag, "id"), Name: String(tag, "name"), Type: Uint32(tag, "type")})
		}
		return result, nil
	}))

type ChangeGroupCategoryTagParams struct {
	GroupClass uint64
	Name       string
}

func serializeCategoryTag(p ChangeGroupCategoryTagParams) (wire.Message, error) {
	if err := validateGroupClass(p.GroupClass); err != nil {
		return nil, err
	}
	if p.Name == "" {
		return nil, fmt.Errorf("tag name must not be empty")
	}
	return wire.Message{"groupClass": uint32(p.GroupClass), "name": p.Name}, nil
}

var AddGroupCategoryTag = ackService(0x967d, 0, proton.OidbActionsGroupCategoryTagOidbChangeGroupCategoryTagSchema,
	func(_ context.Context, _ *Context, p ChangeGroupCategoryTagParams) (wire.Message, error) {
		return serializeCategoryTag(p)
	})

var DeleteGroupCategoryTag = ackService(0x967e, 0, proton.OidbActionsGroupCategoryTagOidbChangeGroupCategoryTagSchema,
	func(_ context.Context, _ *Context, p ChangeGroupCategoryTagParams) (wire.Message, error) {
		return serializeCategoryTag(p)
	})
