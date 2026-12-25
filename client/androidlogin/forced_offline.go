package androidlogin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/protocol/service"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

type passiveUnregisterBypassKey struct{}

func withPassiveUnregisterBypass(ctx context.Context) context.Context {
	return context.WithValue(ctx, passiveUnregisterBypassKey{}, true)
}

func passiveUnregisterBypassAllowed(ctx context.Context) bool {
	allowed, _ := ctx.Value(passiveUnregisterBypassKey{}).(bool)
	return allowed
}

type forcedOfflinePacketSender struct {
	client *Client
	next   service.PacketSender
}

func (s forcedOfflinePacketSender) SendPacket(ctx context.Context, request system.PacketRequest, timeout ...time.Duration) (system.SsoResponse, error) {
	if err := s.client.forcedOfflineError(); err != nil &&
		(!passiveUnregisterBypassAllowed(ctx) || errors.Is(err, system.ErrTransportClosed)) {
		return system.SsoResponse{}, err
	}
	return s.next.SendPacket(ctx, request, timeout...)
}

func (c *Client) guardForcedOfflineSigner(next service.SignFunc) service.SignFunc {
	return func(ctx context.Context, command string, sequence int32, body []byte) (wire.Message, error) {
		if err := c.forcedOfflineError(); err != nil &&
			(!passiveUnregisterBypassAllowed(ctx) || errors.Is(err, system.ErrTransportClosed)) {
			return nil, err
		}
		if next == nil {
			return nil, service.ErrSignProviderRequired
		}
		return next(ctx, command, sequence, body)
	}
}

func (c *Client) forcedOfflineError() error {
	c.lifecycleMu.Lock()
	defer c.lifecycleMu.Unlock()
	if c.forcedOfflineErr != nil {
		return c.forcedOfflineErr
	}
	if c.closed {
		return system.ErrTransportClosed
	}
	return nil
}

func (c *Client) commitLoggedIn() error {
	c.lifecycleMu.Lock()
	defer c.lifecycleMu.Unlock()
	if c.forcedOfflineErr != nil {
		return c.forcedOfflineErr
	}
	if c.closed {
		return system.ErrTransportClosed
	}
	c.loggedIn.Store(true)
	return nil
}

func heartbeatOfflineEvent(err error) event.BotOfflineEvent {
	reason := ""
	var exception *service.ServiceException
	if errors.As(err, &exception) {
		reason = exception.Extra
	}
	if reason == "" {
		var coded system.ServiceCoder
		if errors.As(err, &coded) {
			reason = fmt.Sprintf("心跳包返回错误码 %d", coded.ServiceCode())
		}
	}
	if reason == "" && err != nil {
		reason = err.Error()
	}
	if reason == "" {
		reason = "heartbeat rejected"
	}
	return event.NewBotOfflineEvent(reason)
}

// forceOffline is shared by KickNT and heartbeat rejection. Cleanup which
// belongs to AndroidBot is installed as a hook before the client can go online.
func (c *Client) forceOffline(offline event.BotOfflineEvent) {
	reason := offline.Reason
	if reason == "" {
		reason = offline.Message
	}
	if offline.KickInfo != nil {
		offline.Reason = event.SanitizeOfflineReason(reason)
		offline.Message = offline.Reason
	} else {
		offline = event.NewBotOfflineEvent(reason)
	}
	cause := &system.ForcedOfflineError{Reason: offline.Reason}

	c.lifecycleMu.Lock()
	if c.forcedOfflineErr != nil {
		c.lifecycleMu.Unlock()
		return
	}
	c.forcedOfflineErr = cause
	c.loggedIn.Store(false)
	botCleanup := c.forcedOfflineHook
	c.lifecycleMu.Unlock()

	if offline.KickInfo != nil {
		c.sendPassiveUnregister()
	}
	if c.Transport != nil {
		c.Transport.ForceOffline(cause)
	}
	c.publishEvent(offline)
	c.cancelEvents()
	if botCleanup != nil {
		botCleanup()
	}
}

func (c *Client) sendPassiveUnregister() {
	if c == nil || c.Transport == nil || c.Dispatcher == nil {
		return
	}
	state := c.Transport.State()
	if state != system.TransportConnected && state != system.TransportRestoring {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ctx = withPassiveUnregisterBypass(ctx)
	c.sessionMu.RLock()
	device := system.GenerateKuromeDeviceInfo(c.Session.DeviceName, c.AppInfo.Kernel, c.AppInfo.VendorOS)
	c.sessionMu.RUnlock()
	_, _ = service.Call(ctx, c.Dispatcher,
		systemservice.BotOfflineWithTrigger(device, false), service.NoInput{})
}
