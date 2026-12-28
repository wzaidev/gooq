package androidlogin

import (
	"context"
	"errors"

	"github.com/wzaidev/gooq/protocol/service"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
)

// Offline stops online work and always closes the transport. A planned offline
// attempts UnRegister with Kurome device metadata; a forced terminal session is
// only cleaned up. No Android QR or PC-specific device fields are substituted.
func (c *Client) Offline(ctx context.Context) error {
	if c == nil || c.Transport == nil {
		return ErrTransportUnavailable
	}
	if ctx == nil {
		return errors.New("androidlogin: nil offline context")
	}
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	if c.forcedOfflineError() != nil {
		c.stopEvents()
		return c.Transport.Close(context.WithoutCancel(ctx))
	}
	c.loggedIn.Store(false)
	preErr := c.Transport.PreOffline(ctx)
	var offlineErr error
	if preErr == nil {
		c.sessionMu.RLock()
		device := system.GenerateKuromeDeviceInfo(c.Session.DeviceName, c.AppInfo.Kernel, c.AppInfo.VendorOS)
		c.sessionMu.RUnlock()
		_, offlineErr = service.CallNoInput(ctx, c.Dispatcher, systemservice.BotOffline(device))
	}
	c.stopEvents()
	closeErr := c.Transport.Close(context.WithoutCancel(ctx))
	return errors.Join(preErr, offlineErr, closeErr)
}

// Disconnect stops local online work and closes the transport without running
// PreOffline or the server-side UnRegister service. It models an abrupt network
// interruption: no planned logout packet is sent and saved session credentials
// remain available for a later Login to resume.
func (c *Client) Disconnect(ctx context.Context) error {
	if c == nil || c.Transport == nil {
		return ErrTransportUnavailable
	}
	if ctx == nil {
		return errors.New("androidlogin: nil disconnect context")
	}
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	c.loggedIn.Store(false)
	c.stopEvents()
	return c.Transport.Close(context.WithoutCancel(ctx))
}
