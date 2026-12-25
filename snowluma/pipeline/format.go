package pipeline

import (
	"context"

	snowprotocol "github.com/wzaidev/gooq/protocol/snowluma"
	"github.com/wzaidev/gooq/protocol/snowpush"
	"github.com/wzaidev/gooq/snowluma/identity"
)

// FormattedEvent is delivered after identity side effects and immediately
// before eventbus emission. Message-class events normally have no line because
// their application message logger owns that rendering.
type FormattedEvent struct {
	Event   snowpush.Event
	Message string
	Warning bool
}

// EventFormatter returns a non-empty line to log and whether it is a warning.
// An empty line skips the formatting hook without suppressing the event.
type EventFormatter func(event snowpush.Event) (message string, warning bool)

type FormatHook func(context.Context, FormattedEvent)

var warningEventKinds = map[string]struct{}{
	"group_recall": {}, "friend_recall": {}, "group_member_leave": {},
	"group_mute": {}, "friend_request": {}, "group_invite": {},
}

func defaultEventFormatter(service *identity.Service) EventFormatter {
	identityForFormat := formatIdentity{service: service}
	return func(event snowpush.Event) (string, bool) {
		line, rendered := snowprotocol.FormatEvent(identityForFormat, noticeFromEvent(event))
		if !rendered || line == "" {
			return "", false
		}
		_, warning := warningEventKinds[event.CommonFields().Kind]
		return line, warning
	}
}

type formatIdentity struct {
	service *identity.Service
}

func (i formatIdentity) FindGroup(groupID int64) (*snowprotocol.IdentityGroup, error) {
	if i.service == nil || groupID <= 0 {
		return nil, nil
	}
	group, found := i.service.FindGroup(uint64(groupID))
	if !found {
		return nil, nil
	}
	return &snowprotocol.IdentityGroup{GroupName: group.GroupName}, nil
}

func (i formatIdentity) FindGroupMember(groupID, uin int64) (*snowprotocol.IdentityMember, error) {
	if i.service == nil || groupID <= 0 || uin <= 0 {
		return nil, nil
	}
	member, found := i.service.FindGroupMember(uint64(groupID), uint64(uin))
	if !found {
		return nil, nil
	}
	return &snowprotocol.IdentityMember{Card: member.Card, Nickname: member.Nickname}, nil
}

func (i formatIdentity) FindFriend(uin int64) (*snowprotocol.IdentityFriend, error) {
	if i.service == nil || uin <= 0 {
		return nil, nil
	}
	friend, found := i.service.FindFriend(uint64(uin))
	if !found {
		return nil, nil
	}
	return &snowprotocol.IdentityFriend{Remark: friend.Remark, Nickname: friend.Nickname}, nil
}

func noticeFromEvent(event snowpush.Event) snowprotocol.NoticeEvent {
	common := event.CommonFields()
	notice := snowprotocol.NoticeEvent{Kind: common.Kind}
	switch typed := event.(type) {
	case *snowpush.GroupRecall:
		notice.GroupID = typed.GroupId
		notice.AuthorUIN = typed.AuthorUin
		notice.OperatorUIN = typed.OperatorUin
		notice.OperatorUID = typed.OperatorUid
	case *snowpush.FriendRecall:
		notice.UserUIN = typed.UserUin
		notice.UserUID = typed.UserUid
	case *snowpush.GroupMemberJoin:
		notice.GroupID = typed.GroupId
		notice.UserUIN = typed.UserUin
		notice.UserUID = typed.UserUid
	case *snowpush.GroupMemberLeave:
		notice.GroupID = typed.GroupId
		notice.UserUIN = typed.UserUin
		notice.UserUID = typed.UserUid
		notice.LeaveType = typed.LeaveType
	case *snowpush.GroupMute:
		notice.GroupID = typed.GroupId
		notice.UserUIN = typed.UserUin
		notice.UserUID = typed.UserUid
		notice.Duration = typed.Duration
	case *snowpush.GroupAdmin:
		notice.GroupID = typed.GroupId
		notice.UserUIN = typed.UserUin
		notice.Set = typed.Set
	case *snowpush.FriendPoke:
		notice.PeerUIN = typed.PeerUin
		notice.SenderUIN = typed.SenderUin
		notice.TargetUIN = typed.TargetUin
	case *snowpush.GroupPoke:
		notice.GroupID = typed.GroupId
		notice.UserUIN = typed.UserUin
		notice.TargetUIN = typed.TargetUin
	case *snowpush.FriendRequest:
		notice.FromUIN = typed.FromUin
		notice.Message = typed.Message
	case *snowpush.GroupInvite:
		notice.GroupID = typed.GroupId
		notice.FromUIN = typed.FromUin
		notice.InvitedUIN = typed.InvitedUin
		notice.InvitedUID = typed.InvitedUid
	case *snowpush.GroupEssence:
		notice.GroupID = typed.GroupId
		notice.Set = typed.Set
	case *snowpush.GroupMsgEmojiLike:
		notice.GroupID = typed.GroupId
		notice.OperatorUIN = typed.OperatorUin
		notice.OperatorUID = typed.OperatorUid
		notice.EmojiID = typed.EmojiId
		notice.MsgSeq = typed.MsgSeq
		notice.IsAdd = typed.IsAdd
	}
	return notice
}
