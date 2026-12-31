package client

import (
	"context"
	"errors"

	"github.com/wzaidev/gooq/event"
	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
)

type pcEventCache struct{ client *PCClient }

func (c pcEventCache) CachedGroup(ctx context.Context, groupUIN int64) (event.MsgPushGroup, bool, error) {
	group, ok := c.client.groupCache.GetCached(groupUIN)
	if !ok {
		if err := c.client.groupCache.Update(ctx); err != nil {
			return event.MsgPushGroup{}, false, err
		}
		group, ok = c.client.groupCache.GetCached(groupUIN)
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

func (c pcEventCache) EnsureGroupMembers(ctx context.Context, groupUIN int64) error {
	group, ok := c.client.groupCache.GetCached(groupUIN)
	if !ok {
		return nil
	}
	_, err := group.Members.GetAll(ctx, false)
	return err
}

func (c pcEventCache) UpdateCachedGroup(_ context.Context, groupUIN int64, patch event.MsgPushGroupPatch) error {
	c.client.UpdateCachedGroup(groupUIN, func(data groupservice.GroupData) groupservice.GroupData {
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

func (c pcEventCache) RefreshGroupMembers(ctx context.Context, groupUIN int64) error {
	group, ok := c.client.groupCache.GetCached(groupUIN)
	if !ok {
		return nil
	}
	return group.Members.Update(ctx)
}

func (c pcEventCache) RefreshGroups(ctx context.Context) error {
	return c.client.groupCache.Update(ctx)
}

func (c pcEventCache) UpdateCachedGroupMember(_ context.Context, groupUIN, memberUIN int64, patch event.MsgPushGroupMemberPatch) error {
	c.client.UpdateCachedGroupMember(groupUIN, memberUIN, func(data groupservice.GroupMemberData) groupservice.GroupMemberData {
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

func (c pcEventCache) UpdateCachedFriend(_ context.Context, userUIN int64, patch event.MsgPushFriendPatch) error {
	c.client.UpdateCachedFriend(userUIN, func(data friendservice.BotFriendData) friendservice.BotFriendData {
		if patch.IsDoNotDisturb != nil {
			data.IsDoNotDisturb = *patch.IsDoNotDisturb
		}
		return data
	})
	return nil
}

func (c *PCClient) initializeEvents(options PCOptions) {
	c.eventEmitter = options.OnEvent
	c.eventErrorHandler = options.OnEventError
	registry := event.NewRegistry(event.KickTransformer(), event.NewMsgPushTransformer(event.MsgPushOptions{
		IdentityResolver: c, Notifications: c, GroupExtraInfo: c, Cache: pcEventCache{client: c},
		DatalineContext: c.datalineContext, DatalineSelfDevice: datalinemodel.DatalineDeviceTypePC,
	}))
	c.events = registry
	if options.OnEvent != nil {
		subscription := c.eventFlow.Subscribe()
		go func() {
			for value := range subscription.Events() {
				options.OnEvent(value)
			}
		}()
	}
}

func (c *PCClient) Events() *event.Registry { return c.events }

// EventFlow returns the shared no-replay event stream. Each subscriber has an
// independent 100-event DROP_OLDEST queue, as in Acidify's SharedFlow.
func (c *PCClient) EventFlow() *event.Flow { return c.eventFlow }

func (c *PCClient) SubscribeEvents() *event.Subscription {
	return c.eventFlow.Subscribe()
}

func (c *PCClient) emitEvent(value event.Event) {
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

func (c *PCClient) publishEvent(value event.Event) {
	if c.eventFlow != nil {
		c.eventFlow.Publish(value)
	} else if c.eventEmitter != nil {
		// Lightweight manually assembled test clients predate EventFlow.
		c.eventEmitter(value)
	}
}

func (c *PCClient) startEvents() {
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

func (c *PCClient) trackEventCallback(callback func()) {
	c.eventCallbackDepth.Add(1)
	defer c.eventCallbackDepth.Add(-1)
	callback()
}

func (c *PCClient) reportEventError(err error) {
	if err == nil || c.eventErrorHandler == nil {
		return
	}
	c.eventCallbackDepth.Add(1)
	defer c.eventCallbackDepth.Add(-1)
	c.eventErrorHandler(err)
}

func (c *PCClient) cancelEvents() {
	c.eventMu.Lock()
	cancel := c.eventCancel
	c.eventMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (c *PCClient) stopEvents() {
	c.eventMu.Lock()
	cancel := c.eventCancel
	done := c.eventDone
	c.eventMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil && c.eventCallbackDepth.Load() == 0 {
		<-done
	}
}
