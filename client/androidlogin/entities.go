package androidlogin

import (
	"context"

	"github.com/wzaidev/gooq/entity"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
)

func (b *AndroidBot) initializeEntityCaches() {
	b.friendCache = entity.NewCache(func(ctx context.Context) ([]entity.Pair[int64, friendservice.BotFriendData], error) {
		friends, err := b.FetchFriends(ctx)
		if err != nil {
			return nil, err
		}
		pairs := make([]entity.Pair[int64, friendservice.BotFriendData], 0, len(friends))
		for _, friend := range friends {
			pairs = append(pairs, entity.Pair[int64, friendservice.BotFriendData]{Key: friend.UIN, Data: friend})
		}
		return pairs, nil
	}, func(data friendservice.BotFriendData) *entity.Friend {
		return entity.NewFriend(data, b)
	}, func(friend *entity.Friend, data friendservice.BotFriendData) {
		friend.UpdateBinding(data)
	}, b.cacheErrorHandler)

	b.groupCache = entity.NewCache(func(ctx context.Context) ([]entity.Pair[int64, groupservice.GroupData], error) {
		groups, err := b.FetchGroups(ctx)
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
			members, err := b.FetchGroupMembers(ctx, data.Uin)
			if err != nil {
				return nil, err
			}
			pairs := make([]entity.Pair[int64, groupservice.GroupMemberData], 0, len(members))
			for _, member := range members {
				pairs = append(pairs, entity.Pair[int64, groupservice.GroupMemberData]{Key: member.Uin, Data: member})
			}
			return pairs, nil
		}, b.cacheErrorHandler, b)
	}, func(group *entity.Group, data groupservice.GroupData) {
		group.UpdateBinding(data)
	}, b.cacheErrorHandler)
}

func (b *AndroidBot) GetFriends(ctx context.Context, forceUpdate bool) ([]*entity.Friend, error) {
	return b.friendCache.GetAll(ctx, forceUpdate)
}

func (b *AndroidBot) GetFriend(ctx context.Context, uin int64, forceUpdate bool) (*entity.Friend, bool, error) {
	return b.friendCache.Get(ctx, uin, forceUpdate)
}

func (b *AndroidBot) GetGroups(ctx context.Context, forceUpdate bool) ([]*entity.Group, error) {
	return b.groupCache.GetAll(ctx, forceUpdate)
}

func (b *AndroidBot) GetGroup(ctx context.Context, uin int64, forceUpdate bool) (*entity.Group, bool, error) {
	return b.groupCache.Get(ctx, uin, forceUpdate)
}

func (b *AndroidBot) GetGroupMembers(ctx context.Context, groupUin int64, forceUpdate bool) ([]*entity.GroupMember, bool, error) {
	group, ok, err := b.GetGroup(ctx, groupUin, false)
	if err != nil || !ok {
		return nil, false, err
	}
	members, err := group.Members.GetAll(ctx, forceUpdate)
	return members, true, err
}

func (b *AndroidBot) GetGroupMember(ctx context.Context, groupUin, memberUin int64, forceUpdate bool) (*entity.GroupMember, bool, error) {
	group, ok, err := b.GetGroup(ctx, groupUin, false)
	if err != nil || !ok {
		return nil, false, err
	}
	member, found, err := group.Members.Get(ctx, memberUin, forceUpdate)
	return member, found, err
}

func (b *AndroidBot) CachedGroup(uin int64) (*entity.Group, bool) {
	return b.groupCache.GetCached(uin)
}

func (b *AndroidBot) CachedFriend(uin int64) (*entity.Friend, bool) {
	return b.friendCache.GetCached(uin)
}

// UpdateCachedGroupMember mutates only an existing cache entry. Missing groups
// and members are deliberately not fetched or synthesized.
func (b *AndroidBot) UpdateCachedGroupMember(groupUin, memberUin int64, update func(groupservice.GroupMemberData) groupservice.GroupMemberData) bool {
	group, ok := b.groupCache.GetCached(groupUin)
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

func (b *AndroidBot) UpdateCachedGroup(groupUin int64, update func(groupservice.GroupData) groupservice.GroupData) bool {
	group, ok := b.groupCache.GetCached(groupUin)
	if !ok || update == nil {
		return false
	}
	group.UpdateBinding(update(group.Data()))
	return true
}

func (b *AndroidBot) UpdateCachedFriend(uin int64, update func(friendservice.BotFriendData) friendservice.BotFriendData) bool {
	friend, ok := b.friendCache.GetCached(uin)
	if !ok || update == nil {
		return false
	}
	friend.UpdateBinding(update(friend.Data()))
	return true
}
