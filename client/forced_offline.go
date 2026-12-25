package client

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

// withPassiveUnregisterBypass allows exactly the internal KickNT cleanup
// UnRegister through the forced-offline guards after terminal state is visible.
func withPassiveUnregisterBypass(ctx context.Context) context.Context {
	return context.WithValue(ctx, passiveUnregisterBypassKey{}, true)
}

func passiveUnregisterBypassAllowed(ctx context.Context) bool {
	allowed, _ := ctx.Value(passiveUnregisterBypassKey{}).(bool)
	return allowed
}

// forcedOfflinePacketSender is a final no-network boundary for every service
// and raw dispatcher operation. The signer wrapper below normally rejects first;
// this wrapper also covers explicit unsigned-compatibility mode.
type forcedOfflinePacketSender struct {
	client *PCClient
	next   service.PacketSender
}

func (s forcedOfflinePacketSender) SendPacket(ctx context.Context, request system.PacketRequest, timeout ...time.Duration) (system.SsoResponse, error) {
	if err := s.client.forcedOfflineError(); err != nil &&
		(!passiveUnregisterBypassAllowed(ctx) || errors.Is(err, system.ErrTransportClosed)) {
		return system.SsoResponse{}, err
	}
	release, err := s.client.acquireSessionOperation(ctx)
	if err != nil {
		return system.SsoResponse{}, err
	}
	defer release()
	return s.next.SendPacket(ctx, request, timeout...)
}

func (s forcedOfflinePacketSender) SendPacketWithDisposition(ctx context.Context, request system.PacketRequest, timeout ...time.Duration) (system.SsoResponse, system.RequestDisposition, error) {
	if err := s.client.forcedOfflineError(); err != nil &&
		(!passiveUnregisterBypassAllowed(ctx) || errors.Is(err, system.ErrTransportClosed)) {
		return system.SsoResponse{}, system.RequestDisposition{}, err
	}
	next, ok := s.next.(service.DispositionPacketSender)
	if !ok {
		return system.SsoResponse{}, system.RequestDisposition{}, service.ErrDispositionUnavailable
	}
	release, err := s.client.acquireSessionOperation(ctx)
	if err != nil {
		return system.SsoResponse{}, system.RequestDisposition{}, err
	}
	defer release()
	return next.SendPacketWithDisposition(ctx, request, timeout...)
}

func (c *PCClient) guardForcedOfflineSigner(next service.SignFunc) service.SignFunc {
	return func(ctx context.Context, command string, sequence int32, body []byte) (wire.Message, error) {
		if err := c.forcedOfflineError(); err != nil &&
			(!passiveUnregisterBypassAllowed(ctx) || errors.Is(err, system.ErrTransportClosed)) {
			return nil, err
		}
		if passiveUnregisterBypassAllowed(ctx) {
			if next == nil {
				return nil, service.ErrSignProviderRequired
			}
			return next(ctx, command, sequence, body)
		}
		if err := c.checkSessionMaintenanceAdmission(ctx); err != nil {
			return nil, err
		}
		if next == nil {
			return nil, service.ErrSignProviderRequired
		}
		return next(ctx, command, sequence, body)
	}
}

func (c *PCClient) forcedOfflineError() error {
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

func (c *PCClient) commitLoggedIn() error {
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
		// Acidify uses the server's extra text when present and a machine-readable
		// heartbeat fallback otherwise. Keep that contract for downstream
		// classifiers rather than exposing ServiceException's formatted error.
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

// forceOffline is the single terminal transition shared by KickNT and
// heartbeat rejection. The first call wins; duplicates cannot publish another
// event, dial another socket or restart background work.
func (c *PCClient) forceOffline(offline event.BotOfflineEvent) {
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
	// Visible before event publication and before any cleanup can block.
	c.loggedIn.Store(false)
	c.lifecycleMu.Unlock()

	c.StopSessionMaintenance()
	if offline.KickInfo != nil {
		c.sendPassiveUnregister()
	}
	if c.Transport != nil {
		c.Transport.ForceOffline(cause)
	}
	c.publishEvent(offline)
	// Do not wait here: KickNT calls this from the event goroutine itself.
	// Registry.Run gives cancellation priority over queued pushes.
	c.cancelEvents()
	c.stopFaceRefresh()
}

// sendPassiveUnregister mirrors Acidify 2.0's best-effort passive UnRegister
// after KickNT: terminal state is already visible, the transport is still
// connected, the request uses triggerType=1, and failures/timeouts are ignored
// before the forced offline close proceeds.
func (c *PCClient) sendPassiveUnregister() {
	if c == nil || c.Transport == nil || c.Dispatcher == nil {
		return
	}
	state := c.Transport.State()
	if state != system.TransportConnected && state != system.TransportRestoring {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ctx = withSessionMaintenanceBypass(withPassiveUnregisterBypass(ctx))
	device := system.GeneratePCDeviceInfo(c.PCProfile())
	_, _ = service.Call(ctx, c.Dispatcher,
		systemservice.BotOfflineWithTrigger(device, false), service.NoInput{})
}
