package client

import (
	"context"

	"github.com/wzaidev/gooq/entity"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
)

func (c *PCClient) initializeEntityCaches(onError func(error)) {
	c.friendCache = entity.NewCache(func(ctx context.Context) ([]entity.Pair[int64, friendservice.BotFriendData], error) {
		friends, err := c.FetchFriends(ctx)
		if err != nil {
			return nil, err
		}
		pairs := make([]entity.Pair[int64, friendservice.BotFriendData], 0, len(friends))
		for _, friend := range friends {
			pairs = append(pairs, entity.Pair[int64, friendservice.BotFriendData]{Key: friend.UIN, Data: friend})
		}
		return pairs, nil
	}, func(data friendservice.BotFriendData) *entity.Friend {
		return entity.NewFriend(data, c)
	}, func(friend *entity.Friend, data friendservice.BotFriendData) {
		friend.UpdateBinding(data)
	}, onError)
	c.groupCache = entity.NewCache(func(ctx context.Context) ([]entity.Pair[int64, groupservice.GroupData], error) {
		groups, err := c.FetchGroups(ctx)
		if err != nil {
			return nil, err
		}
		pairs := make([]entity.Pair[int64, groupservice.GroupData], 0, len(groups))
		for _, group := range groups {
			pairs = append(pairs, entity.Pair[int64, groupservice.GroupData]{Key: group.Uin, Data: group})
		}
		return pairs, nil
	}, func(data groupservice.GroupData) *entity.Group {
		return entity.NewGroup(data, func(ctx context.Context) ([]entity.Pair[int64, groupservice.GroupMemberData], error) {
			members, err := c.FetchGroupMembers(ctx, data.Uin)
			if err != nil {
				return nil, err
			}
			pairs := make([]entity.Pair[int64, groupservice.GroupMemberData], 0, len(members))
			for _, member := range members {
				pairs = append(pairs, entity.Pair[int64, groupservice.GroupMemberData]{Key: member.Uin, Data: member})
			}
			return pairs, nil
		}, onError, c)
	}, func(group *entity.Group, data groupservice.GroupData) {
		group.UpdateBinding(data)
	}, onError)
}

func (c *PCClient) GetFriends(ctx context.Context, forceUpdate bool) ([]*entity.Friend, error) {
	return c.friendCache.GetAll(ctx, forceUpdate)
}

func (c *PCClient) GetFriend(ctx context.Context, uin int64, forceUpdate bool) (*entity.Friend, bool, error) {
	return c.friendCache.Get(ctx, uin, forceUpdate)
}

func (c *PCClient) GetGroups(ctx context.Context, forceUpdate bool) ([]*entity.Group, error) {
	return c.groupCache.GetAll(ctx, forceUpdate)
}

func (c *PCClient) GetGroup(ctx context.Context, uin int64, forceUpdate bool) (*entity.Group, bool, error) {
	return c.groupCache.Get(ctx, uin, forceUpdate)
}

func (c *PCClient) GetGroupMembers(ctx context.Context, groupUin int64, forceUpdate bool) ([]*entity.GroupMember, bool, error) {
	group, ok, err := c.GetGroup(ctx, groupUin, false)
	if err != nil || !ok {
		return nil, false, err
	}
	members, err := group.Members.GetAll(ctx, forceUpdate)
	return members, true, err
}

func (c *PCClient) GetGroupMember(ctx context.Context, groupUin, memberUin int64, forceUpdate bool) (*entity.GroupMember, bool, error) {
	group, ok, err := c.GetGroup(ctx, groupUin, false)
	if err != nil || !ok {
		return nil, false, err
	}
	member, found, err := group.Members.Get(ctx, memberUin, forceUpdate)
	return member, found, err
}

func (c *PCClient) CachedGroup(uin int64) (*entity.Group, bool) {
	return c.groupCache.GetCached(uin)
}

func (c *PCClient) CachedFriend(uin int64) (*entity.Friend, bool) {
	return c.friendCache.GetCached(uin)
}

// UpdateCachedGroupMember mutates only an already cached member and returns
// false when either the group or member has not been loaded.
func (c *PCClient) UpdateCachedGroupMember(groupUin, memberUin int64, update func(groupservice.GroupMemberData) groupservice.GroupMemberData) bool {
	group, ok := c.groupCache.GetCached(groupUin)
	if !ok || update == nil {
		return false
	}
	member, ok := group.Members.GetCached(memberUin)
	if !ok {
		return false
	}
	member.UpdateBinding(update(member.Data()))
	return true
}

func (c *PCClient) UpdateCachedGroup(groupUin int64, update func(groupservice.GroupData) groupservice.GroupData) bool {
	group, ok := c.groupCache.GetCached(groupUin)
	if !ok || update == nil {
		return false
	}
	group.UpdateBinding(update(group.Data()))
	return true
}

func (c *PCClient) UpdateCachedFriend(uin int64, update func(friendservice.BotFriendData) friendservice.BotFriendData) bool {
	friend, ok := c.friendCache.GetCached(uin)
	if !ok || update == nil {
		return false
	}
	friend.UpdateBinding(update(friend.Data()))
	return true
}
