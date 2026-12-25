package androidlogin

import (
	"context"
	"errors"

	"github.com/wzaidev/gooq/protocol/service"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	messageservice "github.com/wzaidev/gooq/protocol/service/message"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
)

// BotPinnedChats is the resolved public pinned-chat model.
type BotPinnedChats struct {
	FriendUINs []int64
	GroupUINs  []int64
}

func (b *AndroidBot) FetchUserInfoByUin(ctx context.Context, uin int64) (systemservice.BotUserInfo, error) {
	return service.Call(ctx, b.Dispatcher, systemservice.FetchUserInfoByUin, uin)
}

func (b *AndroidBot) FetchGroups(ctx context.Context) ([]groupservice.GroupData, error) {
	return groupservice.CallFetchGroups(ctx, b.Dispatcher)
}

// SendProfileLike uses FriendOps' default of one when count is omitted and
// preserves an explicitly supplied zero or other value.
func (b *AndroidBot) SendProfileLike(ctx context.Context, friendUin int64, counts ...int32) error {
	if len(counts) > 1 {
		return errors.New("androidlogin: SendProfileLike accepts at most one count")
	}
	count := int32(1)
	if len(counts) == 1 {
		count = counts[0]
	}
	uid, err := b.GetUidByUin(ctx, friendUin)
	if err != nil {
		return err
	}
	return friendservice.CallSendProfileLike(ctx, b.Dispatcher, friendservice.SendProfileLikeRequest{TargetUID: uid, Count: count})
}

func (b *AndroidBot) DeleteFriend(ctx context.Context, friendUin int64, block bool) error {
	uid, err := b.GetUidByUin(ctx, friendUin)
	if err != nil {
		return err
	}
	return friendservice.CallDeleteFriend(ctx, b.Dispatcher, friendservice.DeleteFriendRequest{FriendUID: uid, Block: block})
}

func (b *AndroidBot) GetFriendRequests(ctx context.Context, isFiltered bool, limit int32) ([]friendservice.BotFriendRequest, error) {
	selfUIN, selfUID := b.sessionIdentity()
	return friendservice.CallGetFriendRequests(ctx, b.Dispatcher, friendservice.GetFriendRequestsRequest{
		SelfUID: selfUID, SelfUIN: selfUIN, IsFiltered: isFiltered, Limit: limit, ResolveUIN: b.GetUinByUid,
	})
}

// SetFriendRequest preserves Acidify's filtered-request behavior: rejecting a
// filtered request is a successful local no-op because the protocol has no
// corresponding reject operation.
func (b *AndroidBot) SetFriendRequest(ctx context.Context, initiatorUID string, accept, isFiltered bool) error {
	_, selfUID := b.sessionIdentity()
	return friendservice.CallSetFriendRequest(ctx, b.Dispatcher, friendservice.SetFriendRequestRequest{
		SelfUID: selfUID, InitiatorUID: initiatorUID, Accept: accept, IsFiltered: isFiltered,
	})
}

func (b *AndroidBot) SendFriendNudge(ctx context.Context, friendUin int64, isSelf bool) error {
	selfUIN, _ := b.sessionIdentity()
	request := messageservice.SendFriendNudgeRequest{FriendUin: friendUin, SelfUin: selfUIN, IsSelf: isSelf}
	return service.CallNoOutput(ctx, b.Dispatcher, messageservice.SendFriendNudge(request), request)
}

// GetPins resolves friend UIDs independently. As in AbstractBot.getPins, an
// individual UID resolution failure omits that friend without discarding the
// remaining pinned chats.
func (b *AndroidBot) GetPins(ctx context.Context) (BotPinnedChats, error) {
	raw, err := service.CallNoInput(ctx, b.Dispatcher, systemservice.FetchPins)
	if err != nil {
		return BotPinnedChats{}, err
	}
	result := BotPinnedChats{FriendUINs: make([]int64, 0, len(raw.FriendUids)), GroupUINs: append([]int64(nil), raw.GroupUins...)}
	for _, uid := range raw.FriendUids {
		uin, resolveErr := b.GetUinByUid(ctx, uid)
		if resolveErr == nil {
			result.FriendUINs = append(result.FriendUINs, uin)
		}
		if ctx.Err() != nil {
			return BotPinnedChats{}, ctx.Err()
		}
	}
	return result, nil
}

func (b *AndroidBot) SetFriendPin(ctx context.Context, friendUin int64, isPinned bool) error {
	uid, err := b.GetUidByUin(ctx, friendUin)
	if err != nil {
		return err
	}
	return service.CallNoOutput(ctx, b.Dispatcher, systemservice.SetFriendPin, systemservice.SetFriendPinRequest{FriendUid: uid, IsPinned: isPinned})
}

func (b *AndroidBot) SetGroupPin(ctx context.Context, groupUin int64, isPinned bool) error {
	return service.CallNoOutput(ctx, b.Dispatcher, systemservice.SetGroupPin, systemservice.SetGroupPinRequest{GroupUin: groupUin, IsPinned: isPinned})
}

func (b *AndroidBot) GetCustomFaceURL(ctx context.Context) ([]string, error) {
	selfUIN, _ := b.sessionIdentity()
	return service.CallNoInput(ctx, b.Dispatcher, systemservice.FetchCustomFace(selfUIN))
}

func (b *AndroidBot) SetNickname(ctx context.Context, nickname string) error {
	selfUIN, _ := b.sessionIdentity()
	request := systemservice.SetUserProfileRequest{StringProps: map[systemservice.UserInfoKey]string{
		systemservice.UserInfoKeyNickname: nickname,
	}}
	return service.CallNoOutput(ctx, b.Dispatcher, systemservice.SetUserProfile(selfUIN), request)
}

func (b *AndroidBot) SetBio(ctx context.Context, bio string) error {
	selfUIN, _ := b.sessionIdentity()
	request := systemservice.SetUserProfileRequest{StringProps: map[systemservice.UserInfoKey]string{
		systemservice.UserInfoKeyBio: bio,
	}}
	return service.CallNoOutput(ctx, b.Dispatcher, systemservice.SetUserProfile(selfUIN), request)
}
