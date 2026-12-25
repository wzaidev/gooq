package androidlogin

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/protocol/service"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/ticket"
)

func (c *Client) initializeContexts(options Options) error {
	config := ticket.ManagerConfig{}
	if options.TicketConfig != nil {
		config = *options.TicketConfig
	}
	if config.UIN == nil {
		config.UIN = func() int64 {
			c.sessionMu.RLock()
			defer c.sessionMu.RUnlock()
			return c.Session.UIN
		}
	}
	if config.ClientKey == nil {
		config.ClientKey = func(ctx context.Context) (string, error) {
			c.sessionMu.RLock()
			guid := cloneBytes(c.Session.GUID)
			c.sessionMu.RUnlock()
			// AndroidFetchClientKey needs only these IDs from the shared profile
			// shape; it is never used by the PC-specific FetchClientKey path.
			profile := common.AppInfo{AppID: c.AppInfo.AppID, SubAppID: c.AppInfo.SubAppID}
			return service.CallNoInput(ctx, c.Dispatcher, systemservice.AndroidFetchClientKey(profile, guid))
		}
	}
	if config.PSKey == nil {
		config.PSKey = func(ctx context.Context, domain string) (string, error) {
			keys, err := service.Call(ctx, c.Dispatcher, systemservice.FetchPSKey, []string{domain})
			if err != nil {
				return "", err
			}
			value, ok := keys[domain]
			if !ok {
				return "", errors.New("获取 PSKey 失败")
			}
			return value, nil
		}
	}
	if config.SKeyFallback == nil {
		config.SKeyFallback = func(context.Context) (string, error) {
			c.sessionMu.RLock()
			defer c.sessionMu.RUnlock()
			return hex.EncodeToString(c.Session.WLoginSigs.SKey), nil
		}
	}
	manager, err := ticket.NewManager(config)
	if err != nil {
		return err
	}
	c.Tickets = manager
	c.Highway = &highway.Uploader{
		UINFunc: func() int64 {
			c.sessionMu.RLock()
			defer c.sessionMu.RUnlock()
			return c.Session.UIN
		},
		Client: options.HighwayClient, History: highway.NewUploadNodeHistory(),
	}
	return nil
}

func (c *Client) postOnline(ctx context.Context) error {
	if _, err := c.Tickets.GetSKey(ctx); err != nil {
		return err
	}
	parameters := c.parameters(false)
	result, err := service.CallNoInput(ctx, c.Dispatcher, systemservice.FetchHighwayInfo(parameters.Uin, parameters.A2))
	if err != nil {
		return err
	}
	servers := result.Servers[1]
	if len(servers) == 0 {
		return errors.New("androidlogin: Highway response has no servers[1][0]")
	}
	server := servers[0]
	if server.IP == "" || server.Port < 1 || server.Port > 65535 {
		return fmt.Errorf("androidlogin: invalid Highway server %s:%d", server.IP, server.Port)
	}
	c.highwayMu.Lock()
	c.Highway.Host = server.IP
	c.Highway.Port = int(server.Port)
	c.Highway.SigSession = append([]byte(nil), result.SigSession...)
	c.highwayMu.Unlock()
	if c.postOnlineHook != nil {
		return c.postOnlineHook(ctx)
	}
	return nil
}

func (c *Client) HighwayUploader() (*highway.Uploader, error) {
	c.highwayMu.RLock()
	defer c.highwayMu.RUnlock()
	if c.Highway.Host == "" {
		return nil, errors.New("androidlogin: Highway is not configured; call Online first")
	}
	snapshot := *c.Highway
	snapshot.SigSession = append([]byte(nil), c.Highway.SigSession...)
	snapshot.Servers = append([]highway.Server(nil), c.Highway.Servers...)
	return &snapshot, nil
}
