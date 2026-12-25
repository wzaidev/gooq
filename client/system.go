package client

import (
	"context"

	"github.com/wzaidev/gooq/logging"
	"github.com/wzaidev/gooq/message"
	"github.com/wzaidev/gooq/protocol/service"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
)

type BotPinnedChats struct {
	FriendUins []int64
	GroupUins  []int64
}

func (c *PCClient) GetPins(ctx context.Context) (BotPinnedChats, error) {
	response, err := service.CallNoInput(ctx, c.Dispatcher, systemservice.FetchPins)
	if err != nil {
		return BotPinnedChats{}, err
	}
	result := BotPinnedChats{FriendUins: make([]int64, 0, len(response.FriendUids)), GroupUins: response.GroupUins}
	for _, uid := range response.FriendUids {
		uin, err := c.GetUinByUid(ctx, uid)
		if err == nil {
			result.FriendUins = append(result.FriendUins, uin)
		}
	}
	return result, nil
}

func (c *PCClient) SetFriendPin(ctx context.Context, friendUin int64, isPinned bool) error {
	uid, err := c.GetUidByUin(ctx, friendUin)
	if err != nil {
		return err
	}
	return service.CallNoOutput(ctx, c.Dispatcher, systemservice.SetFriendPin, systemservice.SetFriendPinRequest{FriendUid: uid, IsPinned: isPinned})
}

func (c *PCClient) SetGroupPin(ctx context.Context, groupUin int64, isPinned bool) error {
	return service.CallNoOutput(ctx, c.Dispatcher, systemservice.SetGroupPin, systemservice.SetGroupPinRequest{GroupUin: groupUin, IsPinned: isPinned})
}

func (c *PCClient) GetCustomFaceURL(ctx context.Context) ([]string, error) {
	return service.CallNoInput(ctx, c.Dispatcher, systemservice.FetchCustomFace(c.Session.Clone().UIN))
}

func (c *PCClient) SetNickname(ctx context.Context, nickname string) error {
	return c.SetUserProfile(ctx, systemservice.SetUserProfileRequest{
		StringProps: map[systemservice.UserInfoKey]string{systemservice.UserInfoKeyNickname: nickname},
	})
}

func (c *PCClient) SetBio(ctx context.Context, bio string) error {
	return c.SetUserProfile(ctx, systemservice.SetUserProfileRequest{
		StringProps: map[systemservice.UserInfoKey]string{systemservice.UserInfoKeyBio: bio},
	})
}

func (c *PCClient) SetUserProfile(ctx context.Context, request systemservice.SetUserProfileRequest) error {
	return service.CallNoOutput(ctx, c.Dispatcher, systemservice.SetUserProfile(c.Session.Clone().UIN), request)
}

func (c *PCClient) SetAvatar(ctx context.Context, source message.MediaSource) error {
	return c.UploadAvatar(ctx, source)
}

func (c *PCClient) GetSKey(ctx context.Context) (string, error) {
	return c.tickets.GetSKey(ctx)
}

func (c *PCClient) GetPSKey(ctx context.Context, domain string) (string, error) {
	return c.tickets.GetPSKey(ctx, domain)
}

func (c *PCClient) GetCookies(ctx context.Context, domain string) (map[string]string, error) {
	return c.tickets.GetCookies(ctx, domain)
}

func (c *PCClient) GetCsrfToken(ctx context.Context) (int32, error) {
	return c.tickets.GetCSRFToken(ctx)
}

func (c *PCClient) CreateLogger(tag string) *logging.Logger {
	return logging.New(c.minLogLevel, c.logHandler, tag)
}
