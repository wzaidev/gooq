package androidlogin

import (
	"context"
	"errors"

	groupservice "github.com/wzaidev/gooq/protocol/service/group"
)

// FetchGroupMessageReactionUsers preserves the explicitly supplied input.
// GetGroupMessageReactionUsers provides GroupOps' optional Type=1 default.
func (b *AndroidBot) FetchGroupMessageReactionUsers(ctx context.Context, input groupservice.FetchGroupMessageReactionUsersInput) ([]groupservice.GroupMessageReactionUser, error) {
	if input.Code == "" {
		return nil, groupservice.ErrEmptyReactionCode
	}
	return groupservice.CallFetchAllGroupMessageReactionUsers(ctx, b.Dispatcher, input)
}

func (b *AndroidBot) GetGroupMessageReactionUsers(ctx context.Context, groupUin, sequence int64, code string, reactionTypes ...int32) ([]groupservice.GroupMessageReactionUser, error) {
	if len(reactionTypes) > 1 {
		return nil, errors.New("androidlogin: GetGroupMessageReactionUsers accepts at most one reaction type")
	}
	reactionType := int32(1)
	if len(reactionTypes) == 1 {
		reactionType = reactionTypes[0]
	}
	return b.FetchGroupMessageReactionUsers(ctx, groupservice.FetchGroupMessageReactionUsersInput{
		GroupUin: groupUin, Sequence: sequence, Code: code, Type: reactionType,
	})
}

func (b *AndroidBot) SendGroupNudge(ctx context.Context, groupUin, targetUin int64) error {
	return groupservice.CallSendGroupNudge(ctx, b.Dispatcher, groupservice.SendGroupNudgeInput{GroupUin: groupUin, TargetUin: targetUin})
}

func (b *AndroidBot) SetGroupEssenceMessage(ctx context.Context, groupUin, sequence int64, random int32, isSet bool) error {
	return groupservice.CallSetGroupEssenceMessage(ctx, b.Dispatcher, groupservice.SetGroupEssenceMessageInput{
		GroupUin: groupUin, Sequence: sequence, Random: random,
	}, isSet)
}

// SetGroupEssenceMessageFromHistory implements AbstractBot's convenience flow
// that obtains random from the target history message before setting essence.
func (b *AndroidBot) SetGroupEssenceMessageFromHistory(ctx context.Context, groupUin, sequence int64, isSet bool) error {
	history, err := b.GetGroupHistoryMessages(ctx, groupUin, 1, &sequence)
	if err != nil {
		return err
	}
	if len(history.Messages) == 0 {
		return errors.New("消息不存在，无法获取 random 字段")
	}
	return b.SetGroupEssenceMessage(ctx, groupUin, sequence, history.Messages[0].Random, isSet)
}

// SetGroupMessageReaction preserves the explicitly supplied reactionType.
// SetGroupMessageReactionDefault provides GroupOps' omitted-Type default of 1.
func (b *AndroidBot) SetGroupMessageReaction(ctx context.Context, groupUin, sequence int64, code string, reactionType int32, isAdd bool) error {
	return groupservice.CallSetGroupMessageReaction(ctx, b.Dispatcher, groupservice.SetGroupMessageReactionInput{
		GroupUin: groupUin, Sequence: sequence, Code: code, Type: reactionType,
	}, isAdd)
}

func (b *AndroidBot) SetGroupMessageReactionDefault(ctx context.Context, groupUin, sequence int64, code string, isAdd bool) error {
	return b.SetGroupMessageReaction(ctx, groupUin, sequence, code, 1, isAdd)
}

func (b *AndroidBot) SetGroupName(ctx context.Context, groupUin int64, groupName string) error {
	return groupservice.CallSetGroupName(ctx, b.Dispatcher, groupservice.SetGroupNameInput{GroupUin: groupUin, GroupName: groupName})
}

func (b *AndroidBot) SetGroupRequestDecision(ctx context.Context, input groupservice.SetGroupRequestInput, accept, isFiltered bool) error {
	return groupservice.CallSetGroupRequestDecision(ctx, b.Dispatcher, input, accept, isFiltered)
}

func (b *AndroidBot) SetGroupWholeMute(ctx context.Context, groupUin int64, isMute bool) error {
	return groupservice.CallSetGroupWholeMute(ctx, b.Dispatcher, groupservice.SetGroupWholeMuteInput{GroupUin: groupUin, IsMute: isMute})
}

func (b *AndroidBot) memberUID(ctx context.Context, groupUin, memberUin int64) (string, error) {
	return b.GetUidByUin(ctx, memberUin, groupUin)
}

func (b *AndroidBot) SetMemberAdmin(ctx context.Context, groupUin, memberUin int64, isAdmin bool) error {
	uid, err := b.memberUID(ctx, groupUin, memberUin)
	if err != nil {
		return err
	}
	return groupservice.CallSetMemberAdmin(ctx, b.Dispatcher, groupservice.SetMemberAdminInput{GroupUin: groupUin, MemberUid: uid, IsAdmin: isAdmin})
}

func (b *AndroidBot) SetMemberCard(ctx context.Context, groupUin, memberUin int64, card string) error {
	uid, err := b.memberUID(ctx, groupUin, memberUin)
	if err != nil {
		return err
	}
	return groupservice.CallSetMemberCard(ctx, b.Dispatcher, groupservice.SetMemberCardInput{GroupUin: groupUin, MemberUid: uid, Card: card})
}

func (b *AndroidBot) SetMemberMute(ctx context.Context, groupUin, memberUin int64, duration int32) error {
	uid, err := b.memberUID(ctx, groupUin, memberUin)
	if err != nil {
		return err
	}
	return groupservice.CallSetMemberMute(ctx, b.Dispatcher, groupservice.SetMemberMuteInput{GroupUin: groupUin, MemberUid: uid, Duration: duration})
}

func (b *AndroidBot) SetMemberTitle(ctx context.Context, groupUin, memberUin int64, specialTitle string) error {
	if len([]byte(specialTitle)) > 18 {
		return groupservice.ErrMemberTitleTooLong
	}
	uid, err := b.memberUID(ctx, groupUin, memberUin)
	if err != nil {
		return err
	}
	return groupservice.CallSetMemberTitle(ctx, b.Dispatcher, groupservice.SetMemberTitleInput{GroupUin: groupUin, MemberUid: uid, SpecialTitle: specialTitle})
}

func (b *AndroidBot) SetGroupMemberAdmin(ctx context.Context, groupUin, memberUin int64, isAdmin bool) error {
	return b.SetMemberAdmin(ctx, groupUin, memberUin, isAdmin)
}

func (b *AndroidBot) SetGroupMemberCard(ctx context.Context, groupUin, memberUin int64, card string) error {
	return b.SetMemberCard(ctx, groupUin, memberUin, card)
}

func (b *AndroidBot) SetGroupMemberMute(ctx context.Context, groupUin, memberUin int64, duration int32) error {
	return b.SetMemberMute(ctx, groupUin, memberUin, duration)
}

func (b *AndroidBot) SetGroupMemberSpecialTitle(ctx context.Context, groupUin, memberUin int64, specialTitle string) error {
	return b.SetMemberTitle(ctx, groupUin, memberUin, specialTitle)
}

func (b *AndroidBot) QuitGroup(ctx context.Context, groupUin int64) error {
	return groupservice.CallQuitGroup(ctx, b.Dispatcher, groupservice.QuitGroupInput{GroupUin: groupUin})
}

func (b *AndroidBot) KickMember(ctx context.Context, groupUin, memberUin int64, rejectAddRequest bool, reason string) error {
	uid, err := b.memberUID(ctx, groupUin, memberUin)
	if err != nil {
		return err
	}
	return groupservice.CallKickMember(ctx, b.Dispatcher, groupservice.KickMemberInput{
		GroupUin: groupUin, MemberUid: uid, RejectAddRequest: rejectAddRequest, Reason: reason,
	})
}

func (b *AndroidBot) KickGroupMember(ctx context.Context, groupUin, memberUin int64, rejectAddRequest bool, reason string) error {
	return b.KickMember(ctx, groupUin, memberUin, rejectAddRequest, reason)
}

func (b *AndroidBot) SetGroupRequest(ctx context.Context, input groupservice.SetGroupRequestInput, isFiltered bool) error {
	if input.Accept != 1 && input.Accept != 2 {
		return errors.New("androidlogin: group request Accept must be 1 or 2")
	}
	return groupservice.CallSetGroupRequest(ctx, b.Dispatcher, input, isFiltered)
}

func (b *AndroidBot) SetGroupInvitation(ctx context.Context, groupUin, invitationSeq int64, accept bool) error {
	return b.SetGroupRequestDecision(ctx, groupservice.SetGroupRequestInput{
		GroupUin: groupUin, Sequence: invitationSeq, EventType: 2,
	}, accept, false)
}
