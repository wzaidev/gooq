package snowpush

import "fmt"

func decodeElements(ctx *Context, group bool) ([]Element, error) {
	if ctx.Deps.BodyDecoder == nil {
		return nil, nil
	}
	elements, err := ctx.Deps.BodyDecoder.DecodeBody(ctx.Body, group)
	if err != nil {
		return nil, fmt.Errorf("snowpush: rich body: %w", err)
	}
	return elements, nil
}

// DecodeFriendMessage handles msgType 9, 166, 208 and 529. Dataline and invite
// cards are delegated so their implementations remain owned by their packages.
func DecodeFriendMessage(ctx *Context) ([]Event, error) {
	if ctx.Deps.Dataline != nil {
		event, handled, err := ctx.Deps.Dataline.DecodeDatalineFriend(ctx)
		if err != nil {
			return nil, fmt.Errorf("snowpush: dataline friend message: %w", err)
		}
		if handled {
			if event == nil {
				return nil, nil
			}
			return []Event{event}, nil
		}
	}
	elements, err := decodeElements(ctx, false)
	if err != nil {
		return nil, err
	}
	sentBySelf := ctx.FromUin > 0 && ctx.FromUin == ctx.SelfUin
	peerUin := ctx.FromUin
	if sentBySelf {
		peerUin = int64Field(ctx.ResponseHead, "toUin")
	}
	if peerUin < 0 {
		peerUin = 0
	}
	event := &FriendMessage{
		Common:                common("friend_message", ctx.Head.Timestamp, ctx.SelfUin),
		AutoReply:             ctx.Head.AutoReply,
		AutoReplyPresent:      ctx.Head.AutoReplyPresent,
		SenderUin:             ctx.FromUin,
		SenderUid:             ctx.FromUid,
		PeerUin:               peerUin,
		MsgSeq:                ctx.Head.Sequence,
		NtMsgSeq:              ctx.Head.NtMsgSeq,
		ClientSeq:             ctx.Head.Sequence,
		SequenceAuthoritative: ctx.Head.NtMsgSeq > 0,
		MsgId:                 ctx.Head.MsgId & 0x7fffffff,
		Elements:              elements,
	}
	if forward, ok := responseForward(ctx); ok {
		event.SenderNick = stringField(forward, "friendName")
	}
	if event.SenderNick == "" && ctx.Deps.Friends != nil {
		if friend, ok := ctx.Deps.Friends.FindFriend(ctx.FromUin); ok {
			event.SenderNick = friend.Nickname
		}
	}
	if ctx.Deps.InviteCards != nil {
		if err := ctx.Deps.InviteCards.DecorateInviteCard(ctx, event); err != nil {
			return nil, fmt.Errorf("snowpush: invite card: %w", err)
		}
	}
	return []Event{event}, nil
}

// DecodeGroupMessage applies memberCardType=2 nickname fallback separately
// from group-card decoding. A fresh non-type-2 card supersedes a cached card;
// an unknown member gets the display name as a nickname but no fabricated card.
func DecodeGroupMessage(ctx *Context) ([]Event, error) {
	elements, err := decodeElements(ctx, true)
	if err != nil {
		return nil, err
	}
	event := &GroupMessage{
		Common:    common("group_message", ctx.Head.Timestamp, ctx.SelfUin),
		SenderUin: ctx.FromUin,
		SenderUid: ctx.FromUid,
		MsgSeq:    ctx.Head.Sequence,
		MsgId:     ctx.Head.MsgId & 0x7fffffff,
		Elements:  elements,
	}
	group, _ := responseGroup(ctx)
	event.GroupId = int64Field(group, "groupUin")
	displayName, hasDisplayName := DecodeGroupDisplayName(group)
	isNickname := int64Field(group, "memberCardType") == 2
	memberName := stringField(group, "memberName")

	var member GroupMemberInfo
	hasMember := false
	if ctx.Deps.Members != nil {
		member, hasMember = ctx.Deps.Members.FindGroupMember(event.GroupId, ctx.FromUin)
	}

	switch {
	case memberName != "":
		event.SenderNick = memberName
	case isNickname && hasDisplayName:
		event.SenderNick = displayName
	case hasMember && member.Nickname != "":
		event.SenderNick = member.Nickname
	case hasDisplayName:
		event.SenderNick = displayName
	}
	if hasMember {
		event.SenderCard = member.Card
		event.SenderRole = member.Role
		if !isNickname && hasDisplayName {
			event.SenderCard = displayName
		}
	}
	event.GroupName = stringField(group, "groupName")
	if event.GroupName == "" && ctx.Deps.Groups != nil {
		if cached, ok := ctx.Deps.Groups.FindGroup(event.GroupId); ok {
			event.GroupName = cached.GroupName
		}
	}
	return []Event{event}, nil
}

func DecodeTempMessage(ctx *Context) ([]Event, error) {
	elements, err := decodeElements(ctx, false)
	if err != nil {
		return nil, err
	}
	event := &TempMessage{
		Common:                common("temp_message", ctx.Head.Timestamp, ctx.SelfUin),
		AutoReply:             ctx.Head.AutoReply,
		AutoReplyPresent:      ctx.Head.AutoReplyPresent,
		SenderUin:             ctx.FromUin,
		SenderUid:             ctx.FromUid,
		MsgSeq:                ctx.Head.Sequence,
		NtMsgSeq:              ctx.Head.NtMsgSeq,
		ClientSeq:             ctx.Head.Sequence,
		SequenceAuthoritative: ctx.Head.NtMsgSeq > 0,
		Elements:              elements,
	}
	if group, ok := responseGroup(ctx); ok {
		event.GroupId = int64Field(group, "groupUin")
		event.SenderNick = stringField(group, "memberName")
	}
	if forward, ok := responseForward(ctx); ok {
		if groupId := int64Field(forward, "tempGroupUin"); groupId > 0 {
			event.GroupId = groupId
		}
	}
	if event.SenderNick == "" && ctx.Deps.Friends != nil {
		if friend, ok := ctx.Deps.Friends.FindFriend(ctx.FromUin); ok {
			event.SenderNick = friend.Nickname
		}
	}
	return []Event{event}, nil
}
