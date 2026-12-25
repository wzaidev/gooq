package client

import (
	"context"
	"strconv"
	"time"

	loginservice "github.com/wzaidev/gooq/client/login"
)

type LoginOptions = loginservice.LoginOptions
type QRCodeOptions = loginservice.QRCodeOptions
type RenewOptions = loginservice.RenewOptions

func (c *PCClient) goOnline(ctx context.Context) error {
	if err := c.forcedOfflineError(); err != nil {
		return err
	}
	return c.Transport.GoOnline(ctx)
}

func (c *PCClient) acquireLifecycle(ctx context.Context) (func(), error) {
	if c.LoginClient == nil {
		return func() {}, nil
	}
	return c.LoginClient.Acquire(ctx)
}

// completeOnline performs the public post-registration work. Login's state
// machine calls this after every successful initial login or renewal.
func (c *PCClient) completeOnline(ctx context.Context, preloadContacts bool) error {
	if err := c.forcedOfflineError(); err != nil {
		return err
	}
	c.startEvents()
	c.startFaceRefresh()
	if c.Flash != nil {
		session := c.Session.Clone()
		uin := strconv.FormatInt(session.UIN, 10)
		if c.Flash.Uploader.UIN != uin || c.Flash.Uploader.UID != session.UID {
			c.Flash.Uploader.UIN = uin
			c.Flash.Uploader.UID = session.UID
		}
	}
	if err := c.commitLoggedIn(); err != nil {
		return err
	}
	if preloadContacts {
		return c.preloadContacts(ctx)
	}
	return nil
}

func (c *PCClient) preloadContacts(ctx context.Context) error {
	if _, err := c.friendCache.GetAll(ctx, true); err != nil {
		return err
	}
	groups, err := c.groupCache.GetAll(ctx, true)
	if err != nil {
		return err
	}
	for _, group := range groups {
		if _, err := group.Members.GetAll(ctx, true); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (c *PCClient) IsLoggedIn() bool { return c.loggedIn.Load() }

func (c *PCClient) Login(ctx context.Context, options ...LoginOptions) error {
	ctx = c.maintenanceBypass(ctx)
	return c.finishLoginLifecycle(c.LoginClient.Login(ctx, options...))
}

func (c *PCClient) QRCodeLogin(ctx context.Context, options ...QRCodeOptions) error {
	ctx = c.maintenanceBypass(ctx)
	return c.finishLoginLifecycle(c.LoginClient.QRCodeLogin(ctx, options...))
}

func (c *PCClient) RenewSession(ctx context.Context, options ...RenewOptions) error {
	ctx = c.maintenanceBypass(ctx)
	return c.finishLoginLifecycle(c.LoginClient.RenewSession(ctx, options...))
}

func (c *PCClient) startFaceRefresh() {
	c.faceJobMu.Lock()
	if c.forcedOfflineError() != nil || c.faceCancel != nil {
		c.faceJobMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.faceCancel = cancel
	c.faceDone = make(chan struct{})
	c.faceJobMu.Unlock()
	done := c.faceDone
	_ = c.RefreshFaceDetailsMap(ctx)
	if ctx.Err() != nil || c.forcedOfflineError() != nil {
		close(done)
		return
	}
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				_ = c.RefreshFaceDetailsMap(ctx)
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (c *PCClient) reportFaceError(err error) {
	if err != nil && c.cacheErrorHandler != nil {
		c.faceCallbackDepth.Add(1)
		defer c.faceCallbackDepth.Add(-1)
		c.cacheErrorHandler(err)
	}
}

func (c *PCClient) stopFaceRefresh() {
	c.faceJobMu.Lock()
	cancel := c.faceCancel
	done := c.faceDone
	c.faceJobMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil && c.faceCallbackDepth.Load() == 0 {
		<-done
	}
}
