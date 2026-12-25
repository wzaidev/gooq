package client

import (
	"context"
	"errors"
	"fmt"

	"github.com/wzaidev/gooq/protocol/service"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	messageservice "github.com/wzaidev/gooq/protocol/service/message"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
)

func (c *PCClient) cacheIdentity(uin int64, uid string) {
	c.idMu.Lock()
	c.uinToUID[uin] = uid
	c.uidToUIN[uid] = uin
	c.idMu.Unlock()
}

func (c *PCClient) FetchUserInfoByUin(ctx context.Context, uin int64) (systemservice.BotUserInfo, error) {
	return service.Call(ctx, c.Dispatcher, systemservice.FetchUserInfoByUin, uin)
}

func (c *PCClient) FetchUserInfoByUid(ctx context.Context, uid string) (systemservice.BotUserInfo, error) {
	info, err := service.Call(ctx, c.Dispatcher, systemservice.FetchUserInfoByUid, uid)
	if err == nil {
		c.cacheIdentity(info.Uin, uid)
	}
	return info, err
}

func (c *PCClient) FetchFriends(ctx context.Context) ([]friendservice.BotFriendData, error) {
	friends, err := friendservice.CallFetchAllFriends(ctx, c.Dispatcher)
	if err == nil {
		for _, friend := range friends {
			c.cacheIdentity(friend.UIN, friend.UID)
		}
	}
	return friends, err
}

func (c *PCClient) FetchGroups(ctx context.Context) ([]groupservice.GroupData, error) {
	return groupservice.CallFetchGroups(ctx, c.Dispatcher)
}

func (c *PCClient) FetchGroupMembers(ctx context.Context, groupUin int64) ([]groupservice.GroupMemberData, error) {
	members, err := groupservice.CallFetchAllGroupMembers(ctx, c.Dispatcher, groupUin)
	if err == nil {
		for _, member := range members {
			c.cacheIdentity(member.Uin, member.Uid)
		}
	}
	return members, err
}

func (c *PCClient) GetUinByUid(ctx context.Context, uid string) (int64, error) {
	c.idMu.RLock()
	uin, ok := c.uidToUIN[uid]
	c.idMu.RUnlock()
	if ok {
		return uin, nil
	}
	if _, err := c.FetchUserInfoByUid(ctx, uid); err != nil {
		return 0, err
	}
	c.idMu.RLock()
	uin, ok = c.uidToUIN[uid]
	c.idMu.RUnlock()
	if !ok {
		return 0, fmt.Errorf("client: cannot resolve uid %q", uid)
	}
	return uin, nil
}

// GetUidByUin resolves through the cache, then fetches the requested group or
// the complete friend list, matching Acidify's public lookup behavior.
func (c *PCClient) GetUidByUin(ctx context.Context, uin int64, mayComeFromGroupUin ...int64) (string, error) {
	if len(mayComeFromGroupUin) > 1 {
		return "", errors.New("client: multiple group hints")
	}
	c.idMu.RLock()
	uid, ok := c.uinToUID[uin]
	c.idMu.RUnlock()
	if ok {
		return uid, nil
	}
	if len(mayComeFromGroupUin) == 1 {
		if _, err := c.FetchGroupMembers(ctx, mayComeFromGroupUin[0]); err != nil {
			return "", err
		}
	} else {
		if _, err := c.FetchFriends(ctx); err != nil {
			return "", err
		}
	}
	c.idMu.RLock()
	uid, ok = c.uinToUID[uin]
	c.idMu.RUnlock()
	if !ok {
		return "", fmt.Errorf("无法解析 uin %d 对应的 uid", uin)
	}
	return uid, nil
}

// SendProfileLike uses FriendOps' default of one when count is omitted. An
// explicitly supplied zero (or any other value) is preserved like Kotlin.
func (c *PCClient) SendProfileLike(ctx context.Context, friendUin int64, counts ...int32) error {
	if len(counts) > 1 {
		return fmt.Errorf("client: SendProfileLike accepts at most one count")
	}
	count := int32(1)
	if len(counts) == 1 {
		count = counts[0]
	}
	uid, err := c.GetUidByUin(ctx, friendUin)
	if err != nil {
		return err
	}
	return friendservice.CallSendProfileLike(ctx, c.Dispatcher, friendservice.SendProfileLikeRequest{TargetUID: uid, Count: count})
}

func (c *PCClient) DeleteFriend(ctx context.Context, friendUin int64, block bool) error {
	uid, err := c.GetUidByUin(ctx, friendUin)
	if err != nil {
		return err
	}
	return friendservice.CallDeleteFriend(ctx, c.Dispatcher, friendservice.DeleteFriendRequest{FriendUID: uid, Block: block})
}

func (c *PCClient) GetFriendRequests(ctx context.Context, isFiltered bool, limit int32) ([]friendservice.BotFriendRequest, error) {
	session := c.Session.Clone()
	return friendservice.CallGetFriendRequests(ctx, c.Dispatcher, friendservice.GetFriendRequestsRequest{
		SelfUID: session.UID, SelfUIN: session.UIN, IsFiltered: isFiltered, Limit: limit, ResolveUIN: c.GetUinByUid,
	})
}

func (c *PCClient) SetFriendRequest(ctx context.Context, initiatorUID string, accept, isFiltered bool) error {
	return friendservice.CallSetFriendRequest(ctx, c.Dispatcher, friendservice.SetFriendRequestRequest{
		SelfUID: c.Session.Clone().UID, InitiatorUID: initiatorUID, Accept: accept, IsFiltered: isFiltered,
	})
}

func (c *PCClient) SendFriendNudge(ctx context.Context, friendUin int64, isSelf bool) error {
	request := messageservice.SendFriendNudgeRequest{FriendUin: friendUin, SelfUin: c.Session.Clone().UIN, IsSelf: isSelf}
	return service.CallNoOutput(ctx, c.Dispatcher, messageservice.SendFriendNudge(request), request)
}
