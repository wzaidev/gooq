package client

import (
	"context"
	"errors"
	"fmt"

	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/protocol/ext"
	"github.com/wzaidev/gooq/protocol/service"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/ticket"
)

func (c *PCClient) initializeContexts(options PCOptions) error {
	config := ticket.ManagerConfig{}
	if options.TicketConfig != nil {
		config = *options.TicketConfig
	}
	if config.UIN == nil {
		config.UIN = func() int64 { return c.Session.Clone().UIN }
	}
	if config.ClientKey == nil && config.ClientKeyInfo == nil {
		// This is the ensureLagrange boundary for FetchClientKey. The extension
		// response uses the same 0x102a_1 operation and additionally preserves
		// SnowLuma's dynamic keyIndex; absent fields retain the 19 fallback.
		config.ClientKeyInfo = func(ctx context.Context) (ticket.ClientKeyInfo, error) {
			info, err := ext.ForceFetchClientKey.Invoke(ctx, ext.NewContext(ext.DispatcherSender{Dispatcher: c.Dispatcher}), ext.NoInput{})
			return ticket.ClientKeyInfo{ClientKey: info.ClientKey, KeyIndex: info.KeyIndex, ExpireTime: info.ExpireTime}, err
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
	manager, err := ticket.NewManager(config)
	if err != nil {
		return err
	}
	c.tickets = manager
	c.highway = &highway.Uploader{
		UINFunc: func() int64 { return c.Session.Clone().UIN }, Client: options.HighwayClient,
		History: highway.NewUploadNodeHistory(),
	}
	return nil
}

func (c *PCClient) postOnline(ctx context.Context) error {
	if _, err := c.tickets.GetSKey(ctx); err != nil {
		return err
	}
	parameters := c.parameters(false)
	result, err := service.CallNoInput(ctx, c.Dispatcher, systemservice.FetchHighwayInfo(parameters.Uin, parameters.A2))
	if err != nil {
		return err
	}
	servers := result.Servers[1]
	if len(servers) == 0 {
		return errors.New("client: Highway response has no servers[1][0]")
	}
	server := servers[0]
	if server.IP == "" || server.Port < 1 || server.Port > 65535 {
		return fmt.Errorf("client: invalid Highway server %s:%d", server.IP, server.Port)
	}
	c.highwayMu.Lock()
	c.highway.Host = server.IP
	c.highway.Port = int(server.Port)
	c.highway.SigSession = append([]byte(nil), result.SigSession...)
	c.highwayMu.Unlock()
	if c.postOnlineHook != nil {
		return c.postOnlineHook(ctx)
	}
	return nil
}

func (c *PCClient) Tickets() *ticket.Manager { return c.tickets }

// HighwayUploader returns a configured snapshot. Callers can adjust block size,
// progress and timeouts without racing a subsequent online reconfiguration.
func (c *PCClient) HighwayUploader() (*highway.Uploader, error) {
	c.highwayMu.RLock()
	defer c.highwayMu.RUnlock()
	if c.highway.Host == "" {
		return nil, errors.New("client: Highway is not configured; call Online first")
	}
	snapshot := *c.highway
	snapshot.SigSession = append([]byte(nil), c.highway.SigSession...)
	snapshot.Servers = append([]highway.Server(nil), c.highway.Servers...)
	return &snapshot, nil
}
