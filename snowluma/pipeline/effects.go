package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"

	snowprotocol "github.com/wzaidev/gooq/protocol/snowluma"
	"github.com/wzaidev/gooq/protocol/snowpush"
	"github.com/wzaidev/gooq/snowluma/identity"
)

// IdentityEventEffects applies SnowLuma's live receive-side observations to the
// account-local identity service. Historical decoding does not call this type.
type IdentityEventEffects struct {
	Service *identity.Service
}

func (e IdentityEventEffects) RememberEvent(_ context.Context, event snowpush.Event) error {
	if e.Service == nil {
		return errors.New("snowluma pipeline: identity effects are unavailable")
	}
	var err error
	switch typed := event.(type) {
	case *snowpush.FriendMessage:
		err = e.Service.RememberRequestIdentity(identity.Observation{
			UID: typed.SenderUid, UIN: positiveUint64(typed.SenderUin), Source: "friend_message",
		})
	case *snowpush.GroupMessage:
		member, found := e.Service.FindGroupMember(positiveUint64(typed.GroupId), positiveUint64(typed.SenderUin))
		if found && member.Card != typed.SenderCard {
			member.Card = typed.SenderCard
			err = e.Service.UpdateGroupMember(positiveUint64(typed.GroupId), member)
		}
	case *snowpush.GroupMemberJoin:
		groupID := positiveUint64(typed.GroupId)
		if typed.InvitorUid != "" {
			if err = e.Service.RememberRequestIdentity(identity.Observation{
				GroupID: groupID, UID: typed.InvitorUid, UIN: positiveUint64(typed.InvitorUin), Source: "group_request",
			}); err != nil {
				break
			}
		}
		if err = e.Service.RememberGroupMemberIdentity(groupID, identity.Observation{
			UID: typed.UserUid, UIN: positiveUint64(typed.UserUin),
		}); err != nil {
			break
		}
		if err = e.Service.RememberGroupMemberIdentity(groupID, identity.Observation{
			UID: typed.OperatorUid, UIN: positiveUint64(typed.OperatorUin),
		}); err != nil {
			break
		}
		err = e.Service.RememberGroupMemberJoined(groupID, identity.Observation{
			UID: typed.UserUid, UIN: positiveUint64(typed.UserUin),
		})
	case *snowpush.GroupMemberLeave:
		groupID := positiveUint64(typed.GroupId)
		if err = e.Service.MarkGroupMemberInactive(groupID, identity.Observation{
			UID: typed.UserUid, UIN: positiveUint64(typed.UserUin),
		}); err != nil {
			break
		}
		err = e.Service.RememberGroupMemberIdentity(groupID, identity.Observation{
			UID: typed.OperatorUid, UIN: positiveUint64(typed.OperatorUin),
		})
	case *snowpush.GroupAdmin:
		groupID := positiveUint64(typed.GroupId)
		uin := positiveUint64(typed.UserUin)
		if err = e.Service.RememberGroupMemberIdentity(groupID, identity.Observation{UIN: uin}); err != nil {
			break
		}
		if member, found := e.Service.FindGroupMember(groupID, uin); found && member.Role != "owner" {
			member.Role = "member"
			if typed.Set {
				member.Role = "admin"
			}
			err = e.Service.UpdateGroupMember(groupID, member)
		}
	case *snowpush.FriendRequest:
		err = e.Service.RememberRequestIdentity(identity.Observation{
			UID: typed.FromUid, UIN: positiveUint64(typed.FromUin), Source: "friend_request",
		})
	case *snowpush.FriendRemarkChanged:
		if typed.UserUid == "" && typed.UserUin <= 0 {
			return errors.New("snowluma pipeline: friend remark update is missing both UID and UIN")
		}
		err = e.Service.UpdateFriendRemark(typed.UserUid, positiveUint64(typed.UserUin), typed.Remark)
	case *snowpush.GroupInvite:
		groupID := positiveUint64(typed.GroupId)
		if err = e.Service.RememberRequestIdentity(identity.Observation{
			GroupID: groupID, UID: typed.FromUid, UIN: positiveUint64(typed.FromUin), Source: "group_request",
		}); err != nil {
			break
		}
		if typed.InvitedUid != "" {
			err = e.Service.RememberRequestIdentity(identity.Observation{
				GroupID: groupID, UID: typed.InvitedUid, UIN: positiveUint64(typed.InvitedUin), Source: "group_request",
			})
		}
	}
	if err != nil {
		return fmt.Errorf("snowluma pipeline: %s identity observation: %w", event.CommonFields().Kind, err)
	}
	return nil
}

func positiveUint64(value int64) uint64 {
	if value <= 0 {
		return 0
	}
	return uint64(value)
}

// GroupJoinRequestResolver is implemented by extadapter.Adapter using the real
// normal and filtered request-inbox services.
type GroupJoinRequestResolver interface {
	ResolveGroupJoinRequest(
		ctx context.Context,
		groupID uint64,
		uid string,
		subType snowprotocol.GroupRequestSubtype,
		invitedUID string,
	) (*snowprotocol.GroupRequestInfo, error)
}

type GroupJoinRequestResolverFunc func(
	context.Context, uint64, string, snowprotocol.GroupRequestSubtype, string,
) (*snowprotocol.GroupRequestInfo, error)

func (f GroupJoinRequestResolverFunc) ResolveGroupJoinRequest(
	ctx context.Context,
	groupID uint64,
	uid string,
	subType snowprotocol.GroupRequestSubtype,
	invitedUID string,
) (*snowprotocol.GroupRequestInfo, error) {
	return f(ctx, groupID, uid, subType, invitedUID)
}

// InviteEffects implements inbox enrichment and the paired private-card/MSF
// self-invite dedup state machine.
type InviteEffects struct {
	Tracker     *snowprotocol.GroupInviteTracker
	Resolver    GroupJoinRequestResolver
	Identity    *identity.Service
	UinResolver snowpush.UinRefresher
	SelfUin     int64
	SelfUid     string
}

func (e *InviteEffects) isSelfInvite(event *snowpush.GroupInvite) bool {
	return event.SubType == string(snowprotocol.GroupRequestInvite) &&
		((event.InvitedUin > 0 && event.InvitedUin == e.SelfUin) ||
			(event.InvitedUid != "" && event.InvitedUid == e.SelfUid))
}

func (e *InviteEffects) resolveUIN(ctx context.Context, uid string, groupID int64) (int64, error) {
	if uid == "" || e.UinResolver == nil {
		return 0, nil
	}
	return e.UinResolver.ResolveUin(ctx, uid, groupID)
}

func (e *InviteEffects) ProcessGroupInvite(ctx context.Context, event *snowpush.GroupInvite) ([]snowpush.Event, error) {
	if event == nil {
		return nil, nil
	}
	if e.isSelfInvite(event) {
		if event.GroupId <= 0 || strings.TrimSpace(event.FromUid) == "" || event.Flag == "" {
			return nil, nil
		}
		if e.Tracker != nil && !e.Tracker.ReceiveNotice(event.GroupId, event.FromUid) {
			return nil, nil
		}
		if event.FromUin <= 0 {
			uin, err := e.resolveUIN(ctx, event.FromUid, event.GroupId)
			if err != nil {
				return nil, fmt.Errorf("snowluma pipeline: resolve self-invitation sender: %w", err)
			}
			event.FromUin = uin
		}
		return []snowpush.Event{event}, nil
	}

	if event.FromUid == "" {
		return nil, errors.New("snowluma pipeline: group request omitted requester UID")
	}
	if e.Identity != nil {
		if err := e.Identity.RememberRequestIdentity(identity.Observation{
			GroupID: positiveUint64(event.GroupId), UID: event.FromUid,
			UIN: positiveUint64(event.FromUin), Source: "group_request",
		}); err != nil {
			return nil, fmt.Errorf("snowluma pipeline: remember group request identity: %w", err)
		}
	}
	if e.Resolver == nil {
		return nil, errors.New("snowluma pipeline: group request inbox is unavailable")
	}
	subType := snowprotocol.GroupRequestSubtype(event.SubType)
	request, err := e.Resolver.ResolveGroupJoinRequest(
		ctx, positiveUint64(event.GroupId), event.FromUid, subType, event.InvitedUid,
	)
	if err != nil {
		return nil, err
	}
	if request == nil || snowprotocol.IsSelfGroupInvitation(request.EventType) {
		return nil, nil
	}
	if request.Sequence == 0 || request.GroupID == 0 || request.EventType == 0 {
		return nil, fmt.Errorf("snowluma pipeline: matched group request has an incomplete approval tuple")
	}
	event.Message = request.Comment
	event.Flag = snowprotocol.FormatGroupRequestFlag(request.ApprovalHandle())
	requesterUIN := request.TargetUIN
	if event.SubType == string(snowprotocol.GroupRequestInvite) {
		requesterUIN = request.InvitorUIN
	}
	if event.FromUin <= 0 {
		event.FromUin, _ = signedUIN(requesterUIN, requesterUIN > 0)
		if event.FromUin <= 0 {
			event.FromUin, err = e.resolveUIN(ctx, event.FromUid, event.GroupId)
			if err != nil {
				return nil, fmt.Errorf("snowluma pipeline: resolve group request sender: %w", err)
			}
		}
	}
	if event.SubType == string(snowprotocol.GroupRequestInvite) {
		event.InvitedUid = request.TargetUID
		event.InvitedUin, _ = signedUIN(request.TargetUIN, request.TargetUIN > 0)
		if event.InvitedUin <= 0 && request.TargetUID != "" {
			event.InvitedUin, err = e.resolveUIN(ctx, request.TargetUID, event.GroupId)
			if err != nil {
				return nil, fmt.Errorf("snowluma pipeline: resolve invited member: %w", err)
			}
		}
	}
	return []snowpush.Event{event}, nil
}

func (e *InviteEffects) DeriveGroupInvites(_ context.Context, message *snowpush.FriendMessage) ([]snowpush.Event, error) {
	if message == nil || message.SenderUin == message.SelfUin || message.InviteCardGroupUin <= 0 || message.InviteCardSequence <= 0 {
		return nil, nil
	}
	if e.Tracker != nil && !e.Tracker.ReceiveCard(message.InviteCardGroupUin, message.InviteCardSequence, message.SenderUid) {
		return nil, nil
	}
	invitation := &snowpush.GroupInvite{
		Common:  snowpush.Common{Kind: "group_invite", Time: message.Time, SelfUin: message.SelfUin},
		GroupId: message.InviteCardGroupUin, FromUin: message.SenderUin, FromUid: message.SenderUid,
		InvitedUin: message.SelfUin,
		SubType:    string(snowprotocol.GroupRequestInvite), Message: "",
		Flag: snowprotocol.FormatGroupRequestFlag(snowprotocol.GroupRequestHandle{
			Sequence: uint64(message.InviteCardSequence), GroupID: uint64(message.InviteCardGroupUin), EventType: 2,
		}),
	}
	return []snowpush.Event{invitation}, nil
}
