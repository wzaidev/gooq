package client

import (
	"context"
	"errors"

	groupservice "github.com/wzaidev/gooq/protocol/service/group"
)

func (c *PCClient) FetchGroupExtraInfo(ctx context.Context, groupUin int64) (groupservice.FetchGroupExtraInfoResult, error) {
	return groupservice.CallFetchGroupExtraInfo(ctx, c.Dispatcher, groupservice.FetchGroupExtraInfoInput{GroupUin: groupUin})
}

// FetchGroupNotifications is the MsgPush lookup dependency. Acidify reads only
// the requested recent page (30 normal or 10 filtered notifications), rather
// than walking older pages until exhaustion.
func (c *PCClient) FetchGroupNotifications(ctx context.Context, isFiltered bool, startSequence int64, count int32) ([]groupservice.GroupNotification, error) {
	page, err := groupservice.CallFetchGroupNotifications(ctx, c.Dispatcher, groupservice.FetchGroupNotificationsInput{
		StartSequence: startSequence, Count: count,
	}, isFiltered)
	if err != nil {
		return nil, err
	}
	return page.Notifications, nil
}

// FetchGroupMessageReactionUsers preserves the explicitly supplied input.
// GetGroupMessageReactionUsers provides GroupOps' optional Type=1 default.
func (c *PCClient) FetchGroupMessageReactionUsers(ctx context.Context, input groupservice.FetchGroupMessageReactionUsersInput) ([]groupservice.GroupMessageReactionUser, error) {
	if input.Code == "" {
		return nil, groupservice.ErrEmptyReactionCode
	}
	return groupservice.CallFetchAllGroupMessageReactionUsers(ctx, c.Dispatcher, input)
}

func (c *PCClient) GetGroupMessageReactionUsers(ctx context.Context, groupUin, sequence int64, code string, reactionTypes ...int32) ([]groupservice.GroupMessageReactionUser, error) {
	if len(reactionTypes) > 1 {
		return nil, errors.New("client: GetGroupMessageReactionUsers accepts at most one reaction type")
	}
	reactionType := int32(1)
	if len(reactionTypes) == 1 {
		reactionType = reactionTypes[0]
	}
	return c.FetchGroupMessageReactionUsers(ctx, groupservice.FetchGroupMessageReactionUsersInput{
		GroupUin: groupUin, Sequence: sequence, Code: code, Type: reactionType,
	})
}

func (c *PCClient) SendGroupNudge(ctx context.Context, groupUin, targetUin int64) error {
	return groupservice.CallSendGroupNudge(ctx, c.Dispatcher, groupservice.SendGroupNudgeInput{GroupUin: groupUin, TargetUin: targetUin})
}

func (c *PCClient) SetGroupEssenceMessage(ctx context.Context, groupUin, sequence int64, random int32, isSet bool) error {
	return groupservice.CallSetGroupEssenceMessage(ctx, c.Dispatcher, groupservice.SetGroupEssenceMessageInput{
		GroupUin: groupUin, Sequence: sequence, Random: random,
	}, isSet)
}

// SetGroupEssenceMessageFromHistory implements AbstractBot's public operation:
// it obtains random from the target history message before setting or unsetting
// the essence marker. SetGroupEssenceMessage remains the lower-level raw API.
func (c *PCClient) SetGroupEssenceMessageFromHistory(ctx context.Context, groupUin, sequence int64, isSet bool) error {
	history, err := c.GetGroupHistoryMessages(ctx, groupUin, 1, &sequence)
	if err != nil {
		return err
	}
	if len(history.Messages) == 0 {
		return errors.New("消息不存在，无法获取 random 字段")
	}
	return c.SetGroupEssenceMessage(ctx, groupUin, sequence, history.Messages[0].Random, isSet)
}

// SetGroupMessageReaction preserves the explicitly supplied reactionType.
// SetGroupMessageReactionDefault provides GroupOps' omitted-Type default of 1.
func (c *PCClient) SetGroupMessageReaction(ctx context.Context, groupUin, sequence int64, code string, reactionType int32, isAdd bool) error {
	return groupservice.CallSetGroupMessageReaction(ctx, c.Dispatcher, groupservice.SetGroupMessageReactionInput{
		GroupUin: groupUin, Sequence: sequence, Code: code, Type: reactionType,
	}, isAdd)
}

func (c *PCClient) SetGroupMessageReactionDefault(ctx context.Context, groupUin, sequence int64, code string, isAdd bool) error {
	return c.SetGroupMessageReaction(ctx, groupUin, sequence, code, 1, isAdd)
}

func (c *PCClient) SetGroupName(ctx context.Context, groupUin int64, groupName string) error {
	return groupservice.CallSetGroupName(ctx, c.Dispatcher, groupservice.SetGroupNameInput{GroupUin: groupUin, GroupName: groupName})
}

func (c *PCClient) SetGroupRequestDecision(ctx context.Context, input groupservice.SetGroupRequestInput, accept, isFiltered bool) error {
	return groupservice.CallSetGroupRequestDecision(ctx, c.Dispatcher, input, accept, isFiltered)
}

func (c *PCClient) SetGroupWholeMute(ctx context.Context, groupUin int64, isMute bool) error {
	return groupservice.CallSetGroupWholeMute(ctx, c.Dispatcher, groupservice.SetGroupWholeMuteInput{GroupUin: groupUin, IsMute: isMute})
}

func (c *PCClient) memberUID(ctx context.Context, groupUin, memberUin int64) (string, error) {
	return c.GetUidByUin(ctx, memberUin, groupUin)
}

func (c *PCClient) SetMemberAdmin(ctx context.Context, groupUin, memberUin int64, isAdmin bool) error {
	uid, err := c.memberUID(ctx, groupUin, memberUin)
	if err != nil {
		return err
	}
	return groupservice.CallSetMemberAdmin(ctx, c.Dispatcher, groupservice.SetMemberAdminInput{GroupUin: groupUin, MemberUid: uid, IsAdmin: isAdmin})
}

func (c *PCClient) SetMemberCard(ctx context.Context, groupUin, memberUin int64, card string) error {
	uid, err := c.memberUID(ctx, groupUin, memberUin)
	if err != nil {
		return err
	}
	return groupservice.CallSetMemberCard(ctx, c.Dispatcher, groupservice.SetMemberCardInput{GroupUin: groupUin, MemberUid: uid, Card: card})
}

func (c *PCClient) SetMemberMute(ctx context.Context, groupUin, memberUin int64, duration int32) error {
	uid, err := c.memberUID(ctx, groupUin, memberUin)
	if err != nil {
		return err
	}
	return groupservice.CallSetMemberMute(ctx, c.Dispatcher, groupservice.SetMemberMuteInput{GroupUin: groupUin, MemberUid: uid, Duration: duration})
}

func (c *PCClient) SetMemberTitle(ctx context.Context, groupUin, memberUin int64, specialTitle string) error {
	if len([]byte(specialTitle)) > 18 {
		return groupservice.ErrMemberTitleTooLong
	}
	uid, err := c.memberUID(ctx, groupUin, memberUin)
	if err != nil {
		return err
	}
	return groupservice.CallSetMemberTitle(ctx, c.Dispatcher, groupservice.SetMemberTitleInput{GroupUin: groupUin, MemberUid: uid, SpecialTitle: specialTitle})
}

func (c *PCClient) QuitGroup(ctx context.Context, groupUin int64) error {
	return groupservice.CallQuitGroup(ctx, c.Dispatcher, groupservice.QuitGroupInput{GroupUin: groupUin})
}

func (c *PCClient) KickMember(ctx context.Context, groupUin, memberUin int64, rejectAddRequest bool, reason string) error {
	uid, err := c.memberUID(ctx, groupUin, memberUin)
	if err != nil {
		return err
	}
	return groupservice.CallKickMember(ctx, c.Dispatcher, groupservice.KickMemberInput{
		GroupUin: groupUin, MemberUid: uid, RejectAddRequest: rejectAddRequest, Reason: reason,
	})
}

func (c *PCClient) SetGroupRequest(ctx context.Context, input groupservice.SetGroupRequestInput, isFiltered bool) error {
	if input.Accept != 1 && input.Accept != 2 {
		return errors.New("client: group request Accept must be 1 or 2")
	}
	return groupservice.CallSetGroupRequest(ctx, c.Dispatcher, input, isFiltered)
}

// SetGroupInvitation handles an invitation for the current user to join a
// group. It always uses the normal group-request service (subcommand 1), with
// eventType=2 and accept=1 to accept or accept=2 to reject.
func (c *PCClient) SetGroupInvitation(ctx context.Context, groupUin, invitationSeq int64, accept bool) error {
	return c.SetGroupRequestDecision(ctx, groupservice.SetGroupRequestInput{
		GroupUin: groupUin, Sequence: invitationSeq, EventType: 2,
	}, accept, false)
}
