package androidlogin

import (
	"context"

	"github.com/wzaidev/gooq/event"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
)

// androidEventCache connects the existing MsgPush transformer to the same real
// entity instances exposed by AndroidBot's public cache methods.
type androidEventCache struct{ bot *AndroidBot }

func (c androidEventCache) CachedGroup(ctx context.Context, groupUIN int64) (event.MsgPushGroup, bool, error) {
	group, ok := c.bot.groupCache.GetCached(groupUIN)
	if !ok {
		if err := c.bot.groupCache.Update(ctx); err != nil {
			return event.MsgPushGroup{}, false, err
		}
		group, ok = c.bot.groupCache.GetCached(groupUIN)
	}
	if !ok {
		return event.MsgPushGroup{}, false, nil
	}
	result := event.MsgPushGroup{Data: group.Data()}
	if owner := group.OwnerMember(); owner != nil {
		data := owner.Data()
		result.Owner = &data
	}
	return result, true, nil
}

func (c androidEventCache) EnsureGroupMembers(ctx context.Context, groupUIN int64) error {
	group, ok := c.bot.groupCache.GetCached(groupUIN)
	if !ok {
		return nil
	}
	_, err := group.Members.GetAll(ctx, false)
	return err
}

func (c androidEventCache) UpdateCachedGroup(_ context.Context, groupUIN int64, patch event.MsgPushGroupPatch) error {
	c.bot.UpdateCachedGroup(groupUIN, func(data groupservice.GroupData) groupservice.GroupData {
		if patch.MemberCount != nil {
			data.MemberCount = *patch.MemberCount
		}
		if patch.MsgMask != nil {
			data.MsgMask = *patch.MsgMask
		}
		return data
	})
	return nil
}

func (c androidEventCache) RefreshGroupMembers(ctx context.Context, groupUIN int64) error {
	group, ok := c.bot.groupCache.GetCached(groupUIN)
	if !ok {
		return nil
	}
	return group.Members.Update(ctx)
}

func (c androidEventCache) RefreshGroups(ctx context.Context) error {
	return c.bot.groupCache.Update(ctx)
}

func (c androidEventCache) UpdateCachedGroupMember(_ context.Context, groupUIN, memberUIN int64, patch event.MsgPushGroupMemberPatch) error {
	c.bot.UpdateCachedGroupMember(groupUIN, memberUIN, func(data groupservice.GroupMemberData) groupservice.GroupMemberData {
		if patch.Nickname != nil {
			data.Nickname = *patch.Nickname
		}
		if patch.Card != nil {
			data.Card = *patch.Card
		}
		if patch.Role != nil {
			data.Role = *patch.Role
		}
		if patch.SpecialTitle != nil {
			data.SpecialTitle = *patch.SpecialTitle
		}
		if patch.Level != nil {
			data.Level = *patch.Level
		}
		if patch.LastSpokeAt != nil {
			data.LastSpokeAt = *patch.LastSpokeAt
		}
		if patch.MutedUntil != nil {
			data.MutedUntil = patch.MutedUntil
		}
		return data
	})
	return nil
}

func (c androidEventCache) UpdateCachedFriend(_ context.Context, userUIN int64, patch event.MsgPushFriendPatch) error {
	c.bot.UpdateCachedFriend(userUIN, func(data friendservice.BotFriendData) friendservice.BotFriendData {
		if patch.IsDoNotDisturb != nil {
			data.IsDoNotDisturb = *patch.IsDoNotDisturb
		}
		return data
	})
	return nil
}
