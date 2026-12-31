package androidlogin

import (
	"context"
	"errors"
	"fmt"

	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/message"
	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	"github.com/wzaidev/gooq/protocol/service"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
)

func (c *Client) initializeEvents(options Options) {
	c.eventEmitter = options.OnEvent
	c.eventErrorHandler = options.OnEventError
	c.uinToUID = map[int64]string{}
	c.uidToUIN = map[string]int64{}
	c.events = event.NewRegistry(event.KickTransformer(), event.NewMsgPushTransformer(event.MsgPushOptions{
		SelfUIN: c.Session.UIN, ParseOptions: message.ParseOptions{
			SelfUIN: c.Session.UIN, FaceDetails: map[string]systemservice.BotFaceDetail{},
		},
		IdentityResolver: c, Notifications: c, GroupExtraInfo: c,
		DatalineContext: c.datalineContext, DatalineSelfDevice: datalinemodel.DatalineDeviceTypePhone,
	}))
	if options.OnEvent != nil {
		subscription := c.eventFlow.Subscribe()
		go func() {
			for value := range subscription.Events() {
				options.OnEvent(value)
			}
		}()
	}
}

func (c *Client) Events() *event.Registry { return c.events }

func (c *Client) EventFlow() *event.Flow { return c.eventFlow }

func (c *Client) SubscribeEvents() *event.Subscription {
	return c.eventFlow.Subscribe()
}

func (c *Client) emitEvent(value event.Event) {
	switch offline := value.(type) {
	case event.BotOfflineEvent:
		c.forceOffline(offline)
		return
	case *event.BotOfflineEvent:
		if offline != nil {
			c.forceOffline(*offline)
		}
		return
	}
	if c.forcedOfflineError() != nil {
		return
	}
	if c.messageMetaStore != nil {
		switch messageEvent := value.(type) {
		case event.MessageReceiveEvent:
			if messageEvent.Message != nil {
				c.messageMetaStore.RecordIncomingMessage(messageEvent.Message)
			}
		case *event.MessageReceiveEvent:
			if messageEvent != nil && messageEvent.Message != nil {
				c.messageMetaStore.RecordIncomingMessage(messageEvent.Message)
			}
		}
	}
	c.publishEvent(value)
}

func (c *Client) publishEvent(value event.Event) {
	if c.eventFlow != nil {
		c.eventFlow.Publish(value)
	} else if c.eventEmitter != nil {
		c.eventEmitter(value)
	}
}

func (c *Client) startEvents() {
	c.eventMu.Lock()
	defer c.eventMu.Unlock()
	if c.forcedOfflineError() != nil || c.eventCancel != nil || c.events == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.eventCancel = cancel
	c.eventDone = make(chan struct{})
	done := c.eventDone
	go func() {
		defer close(done)
		err := c.events.RunWithCallback(ctx, c.Transport.Pushes(), c.emitEvent, c.reportEventError, c.trackEventCallback)
		if err != nil && !errors.Is(err, context.Canceled) {
			c.reportEventError(err)
		}
	}()
}

func (c *Client) trackEventCallback(callback func()) {
	c.eventCallbackDepth.Add(1)
	defer c.eventCallbackDepth.Add(-1)
	callback()
}

func (c *Client) reportEventError(err error) {
	if err == nil || c.eventErrorHandler == nil {
		return
	}
	c.eventCallbackDepth.Add(1)
	defer c.eventCallbackDepth.Add(-1)
	c.eventErrorHandler(err)
}

func (c *Client) cancelEvents() {
	c.eventMu.Lock()
	cancel := c.eventCancel
	c.eventMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (c *Client) stopEvents() {
	c.eventMu.Lock()
	cancel := c.eventCancel
	done := c.eventDone
	c.eventMu.Unlock()
	if cancel != nil {
		cancel()
	}
	// Keep done for a subsequent Close. During OnEventError this goroutine can
	// finish only after the callback returns, so this invocation is cancel-only.
	if done != nil && c.eventCallbackDepth.Load() == 0 {
		<-done
	}
}

func (c *Client) cacheIdentity(uin int64, uid string) {
	c.idMu.Lock()
	c.uinToUID[uin] = uid
	c.uidToUIN[uid] = uin
	c.idMu.Unlock()
}

func (c *Client) FetchUserInfoByUid(ctx context.Context, uid string) (systemservice.BotUserInfo, error) {
	info, err := service.Call(ctx, c.Dispatcher, systemservice.FetchUserInfoByUid, uid)
	if err == nil {
		c.cacheIdentity(info.Uin, uid)
	}
	return info, err
}

func (c *Client) FetchFriends(ctx context.Context) ([]friendservice.BotFriendData, error) {
	friends, err := friendservice.CallFetchAllFriends(ctx, c.Dispatcher)
	if err == nil {
		for _, friend := range friends {
			c.cacheIdentity(friend.UIN, friend.UID)
		}
	}
	return friends, err
}

func (c *Client) FetchGroupMembers(ctx context.Context, groupUin int64) ([]groupservice.GroupMemberData, error) {
	members, err := groupservice.CallFetchAllGroupMembers(ctx, c.Dispatcher, groupUin)
	if err == nil {
		for _, member := range members {
			c.cacheIdentity(member.Uin, member.Uid)
		}
	}
	return members, err
}

func (c *Client) GetUinByUid(ctx context.Context, uid string) (int64, error) {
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
		return 0, fmt.Errorf("androidlogin: cannot resolve uid %q", uid)
	}
	return uin, nil
}

func (c *Client) GetUidByUin(ctx context.Context, uin int64, mayComeFromGroupUin ...int64) (string, error) {
	if len(mayComeFromGroupUin) > 1 {
		return "", errors.New("androidlogin: multiple group hints")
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

func (c *Client) FetchGroupExtraInfo(ctx context.Context, groupUin int64) (groupservice.FetchGroupExtraInfoResult, error) {
	return groupservice.CallFetchGroupExtraInfo(ctx, c.Dispatcher, groupservice.FetchGroupExtraInfoInput{GroupUin: groupUin})
}

// FetchGroupNotifications reads exactly one page for MsgPush's recent-window
// lookup; it must not scan older history beyond the requested count.
func (c *Client) FetchGroupNotifications(ctx context.Context, isFiltered bool, startSequence int64, count int32) ([]groupservice.GroupNotification, error) {
	page, err := groupservice.CallFetchGroupNotifications(ctx, c.Dispatcher, groupservice.FetchGroupNotificationsInput{
		StartSequence: startSequence, Count: count,
	}, isFiltered)
	if err != nil {
		return nil, err
	}
	return page.Notifications, nil
}

func (c *Client) IsLoggedIn() bool { return c.loggedIn.Load() }
