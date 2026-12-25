package client

import (
	"context"

	groupservice "github.com/wzaidev/gooq/protocol/service/group"
)

type BotGroupNotification interface{ botGroupNotification() }

type BotGroupJoinRequest struct {
	GroupUin        int64
	NotificationSeq int64
	IsFiltered      bool
	InitiatorUin    int64
	InitiatorUid    string
	State           groupservice.RequestState
	OperatorUin     *int64
	OperatorUid     *string
	Comment         string
}

func (BotGroupJoinRequest) botGroupNotification() {}

type BotGroupAdminChange struct {
	GroupUin        int64
	NotificationSeq int64
	TargetUserUin   int64
	TargetUserUid   string
	IsSet           bool
	OperatorUin     int64
	OperatorUid     string
}

func (BotGroupAdminChange) botGroupNotification() {}

type BotGroupKick struct {
	GroupUin        int64
	NotificationSeq int64
	TargetUserUin   int64
	TargetUserUid   string
	OperatorUin     int64
	OperatorUid     string
}

func (BotGroupKick) botGroupNotification() {}

type BotGroupQuit struct {
	GroupUin        int64
	NotificationSeq int64
	TargetUserUin   int64
	TargetUserUid   string
}

func (BotGroupQuit) botGroupNotification() {}

type BotGroupInvitedJoinRequest struct {
	GroupUin        int64
	NotificationSeq int64
	InitiatorUin    int64
	InitiatorUid    string
	TargetUserUin   int64
	TargetUserUid   string
	State           groupservice.RequestState
	OperatorUin     *int64
	OperatorUid     *string
}

func (BotGroupInvitedJoinRequest) botGroupNotification() {}

type BotGroupNotificationList struct {
	Items             []BotGroupNotification
	NextStartSequence *int64
}

// GetGroupNotifications returns exactly one page and its continuation.
// FetchGroupNotifications is the raw single-page dependency used by MsgPush.
func (c *PCClient) GetGroupNotifications(ctx context.Context, startSequence int64, isFiltered bool, count int32) (BotGroupNotificationList, error) {
	if count == 0 {
		count = 20
	}
	page, err := groupservice.CallFetchGroupNotifications(ctx, c.Dispatcher, groupservice.FetchGroupNotificationsInput{
		StartSequence: startSequence, Count: count,
	}, isFiltered)
	if err != nil {
		return BotGroupNotificationList{}, err
	}
	result := BotGroupNotificationList{Items: make([]BotGroupNotification, 0, len(page.Notifications)), NextStartSequence: page.NextPageSequence()}
	for _, raw := range page.Notifications {
		if converted, err := c.parseNotification(ctx, raw, isFiltered); err == nil && converted != nil {
			result.Items = append(result.Items, converted)
		}
	}
	return result, nil
}

func (c *PCClient) parseNotification(ctx context.Context, raw groupservice.GroupNotification, isFiltered bool) (BotGroupNotification, error) {
	switch raw.NotifyType {
	case 1, 3, 6, 13, 16, 22:
	default:
		return nil, nil
	}
	user1Uin, err := c.GetUinByUid(ctx, raw.User1.Uid)
	if err != nil {
		return nil, err
	}
	state := groupservice.RequestStateFromValue(raw.RequestState)
	switch raw.NotifyType {
	case 1:
		var operatorUin *int64
		var operatorUid *string
		if raw.User2 != nil {
			operatorUid = &raw.User2.Uid
			value, err := c.GetUinByUid(ctx, raw.User2.Uid)
			if err != nil {
				return nil, err
			}
			operatorUin = &value
		}
		return BotGroupJoinRequest{
			GroupUin: raw.Group.GroupUin, NotificationSeq: raw.Sequence, IsFiltered: isFiltered,
			InitiatorUin: user1Uin, InitiatorUid: raw.User1.Uid, State: state,
			OperatorUin: operatorUin, OperatorUid: operatorUid, Comment: raw.Comment,
		}, nil
	case 3, 16:
		if raw.User2 == nil {
			return nil, nil
		}
		operatorUin, err := c.GetUinByUid(ctx, raw.User2.Uid)
		if err != nil {
			return nil, err
		}
		return BotGroupAdminChange{
			GroupUin: raw.Group.GroupUin, NotificationSeq: raw.Sequence,
			TargetUserUin: user1Uin, TargetUserUid: raw.User1.Uid, IsSet: raw.NotifyType == 3,
			OperatorUin: operatorUin, OperatorUid: raw.User2.Uid,
		}, nil
	case 6:
		operator := raw.User2
		if operator == nil {
			operator = raw.User3
		}
		if operator == nil {
			return nil, nil
		}
		operatorUin, err := c.GetUinByUid(ctx, operator.Uid)
		if err != nil {
			return nil, err
		}
		return BotGroupKick{
			GroupUin: raw.Group.GroupUin, NotificationSeq: raw.Sequence,
			TargetUserUin: user1Uin, TargetUserUid: raw.User1.Uid,
			OperatorUin: operatorUin, OperatorUid: operator.Uid,
		}, nil
	case 13:
		return BotGroupQuit{
			GroupUin: raw.Group.GroupUin, NotificationSeq: raw.Sequence,
			TargetUserUin: user1Uin, TargetUserUid: raw.User1.Uid,
		}, nil
	case 22:
		if raw.User2 == nil {
			return nil, nil
		}
		user2Uin, err := c.GetUinByUid(ctx, raw.User2.Uid)
		if err != nil {
			return nil, err
		}
		var operatorUin *int64
		var operatorUid *string
		if raw.User3 != nil {
			operatorUid = &raw.User3.Uid
			value, err := c.GetUinByUid(ctx, raw.User3.Uid)
			if err != nil {
				return nil, err
			}
			operatorUin = &value
		}
		return BotGroupInvitedJoinRequest{
			GroupUin: raw.Group.GroupUin, NotificationSeq: raw.Sequence,
			InitiatorUin: user2Uin, InitiatorUid: raw.User2.Uid,
			TargetUserUin: user1Uin, TargetUserUid: raw.User1.Uid,
			State: state, OperatorUin: operatorUin, OperatorUid: operatorUid,
		}, nil
	default:
		return nil, nil
	}
}
