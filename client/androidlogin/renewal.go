package androidlogin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/wzaidev/gooq/common/android"
	"github.com/wzaidev/gooq/crypto/ecdh"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/protocol/tlv"
)

// KeyExchangeResult contains the session ticket/key established for NTLogin.
type KeyExchangeResult = tlv.KeyExchangeResult

// KeyExchange performs SsoKeyExchange without changing the session. RenewSession
// uses the same operation and commits the result before EasyLogin.
func (c *Client) KeyExchange(ctx context.Context) (KeyExchangeResult, error) {
	if c == nil {
		return KeyExchangeResult{}, errors.New("androidlogin: nil client")
	}
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	return c.keyExchange(ctx)
}

func (c *Client) ensureKeyExchange() error {
	c.codecMu.Lock()
	defer c.codecMu.Unlock()
	if c.codecsClosed {
		return ecdh.ErrProviderCleared
	}
	if c.keyExchanger != nil {
		return nil
	}
	exchange, err := tlv.NewKeyExchange()
	if err != nil {
		return err
	}
	c.keyExchanger = exchange
	return nil
}

func (c *Client) keyExchange(ctx context.Context) (KeyExchangeResult, error) {
	if ctx == nil {
		return KeyExchangeResult{}, errors.New("androidlogin: nil key-exchange context")
	}
	if err := c.ensureKeyExchange(); err != nil {
		return KeyExchangeResult{}, err
	}
	exchange := c.keyExchanger
	svc := service.NewNoInputService(commandKeyExchange, func() ([]byte, error) {
		c.sessionMu.RLock()
		uin := c.Session.UIN
		guid := cloneBytes(c.Session.GUID)
		c.sessionMu.RUnlock()
		return exchange.Build(tlv.KeyExchangeParams{UIN: uin, GUID: guid, Timestamp: uint32(c.now())})
	}, exchange.Parse)
	svc.Meta.EncryptType = system.EncryptWithEmptyKey
	return service.CallNoInput(ctx, c.Dispatcher, svc)
}

func (c *Client) easyLogin(ctx context.Context) (tlv.NTLoginResult, error) {
	c.sessionMu.RLock()
	uin := c.Session.UIN
	a1 := cloneBytes(c.Session.WLoginSigs.A1)
	params := tlv.NTLoginParams{
		UIN: uin, DeviceType: strings.ToUpper(c.AppInfo.OS), DeviceName: c.Session.DeviceName,
		Platform: ntLoginPlatform(c.AppInfo.OS), GUID: cloneBytes(c.Session.GUID), Version: c.AppInfo.PTVersion,
		AppID: c.AppInfo.AppID, AppName: c.AppInfo.PackageName, QUA: c.AppInfo.QUA,
	}
	if c.Session.State.Cookie != nil {
		params.Cookie = *c.Session.State.Cookie
	}
	if exchange := c.Session.State.KeyExchangeSession; exchange != nil {
		params.SessionTicket = cloneBytes(exchange.SessionTicket)
		params.SessionKey = cloneBytes(exchange.SessionKey)
	}
	c.sessionMu.RUnlock()

	svc := service.NewNoInputService(commandNTEasyLogin, func() ([]byte, error) {
		body, err := tlv.BuildNTEasyLoginBody(a1)
		if err != nil {
			return nil, err
		}
		return tlv.BuildNTLogin(params, body)
	}, func(payload []byte) (tlv.NTLoginResult, error) {
		parsed, err := tlv.ParseNTLogin(payload, params.SessionKey)
		if err != nil {
			return tlv.NTLoginResult{}, err
		}
		if parsed.Cookie != "" {
			c.sessionMu.Lock()
			cookie := parsed.Cookie
			c.Session.State.Cookie = &cookie
			c.sessionMu.Unlock()
		}
		return tlv.ParseNTEasyLogin(parsed.Common)
	})
	svc.Meta.EncryptType = system.EncryptWithEmptyKey
	return service.CallNoInput(ctx, c.Dispatcher, svc)
}

// RenewSession reconnects on a clean socket, performs KeyExchange and EasyLogin
// with Android's A1, commits fresh tickets before online registration, and lets
// Transport perform AndroidInfoSync/PostOnline on the new connection.
func (c *Client) RenewSession(ctx context.Context, options ...RenewOptions) error {
	if c == nil {
		return errors.New("androidlogin: nil client")
	}
	if ctx == nil {
		return errors.New("androidlogin: nil renewal context")
	}
	config, err := oneLoginOptions(options)
	if err != nil {
		return err
	}
	c.loginMu.Lock()
	defer c.loginMu.Unlock()

	c.sessionMu.RLock()
	hasA1 := len(c.Session.WLoginSigs.A1) != 0
	c.sessionMu.RUnlock()
	if !hasA1 {
		return &SessionRenewalError{Code: -1, Tag: "MissingA1", Msg: "没有可用于续约的 A1，请重新登录"}
	}
	if c.control == nil {
		return ErrTransportUnavailable
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, renewalTimeout)
	defer cancel()
	prepared := false
	committed := false
	err = c.control.ReconnectAndAuthenticate(timeoutCtx, func(authCtx context.Context) error {
		prepared = true
		exchange, err := c.keyExchange(authCtx)
		if err != nil {
			return err
		}
		c.sessionMu.Lock()
		if previous := c.Session.State.KeyExchangeSession; previous != nil {
			wipeBytes(previous.SessionTicket)
			wipeBytes(previous.SessionKey)
		}
		c.Session.State.KeyExchangeSession = &android.KeyExchangeSession{
			SessionTicket: cloneBytes(exchange.SessionTicket), SessionKey: cloneBytes(exchange.SessionKey),
		}
		c.Session.State.Cookie = nil
		c.sessionMu.Unlock()

		result, err := c.easyLogin(authCtx)
		if err != nil {
			return err
		}
		switch result.Kind {
		case tlv.NTLoginSuccess:
			tickets := result.Tickets
			if len(tickets.A1) == 0 || len(tickets.A2) == 0 || len(tickets.D2) == 0 || len(tickets.D2Key) != 16 {
				return ErrIncompleteCredentials
			}
			c.sessionMu.Lock()
			replaceSecretBytes(&c.Session.WLoginSigs.A1, tickets.A1)
			replaceSecretBytes(&c.Session.WLoginSigs.A2, tickets.A2)
			replaceSecretBytes(&c.Session.WLoginSigs.D2, tickets.D2)
			replaceSecretBytes(&c.Session.WLoginSigs.D2Key, tickets.D2Key)
			c.sessionMu.Unlock()
			committed = true
			c.sessionUpdated()
			return nil
		case tlv.NTLoginUnusual:
			return &SessionRenewalError{
				Code: 140022011, Tag: "UnusualDevice", Msg: "续约需要异常设备确认，请重新登录",
				UnusualSig: cloneBytes(result.UnusualSig),
			}
		case tlv.NTLoginFailure:
			return &SessionRenewalError{
				Code: int32(result.Error.ErrCode), Tag: result.Error.TipsTitle, Msg: result.Error.TipsContent,
			}
		default:
			return fmt.Errorf("androidlogin: unknown NTLogin result kind %d", result.Kind)
		}
	})
	if err != nil {
		return err
	}
	if !prepared || !committed {
		return ErrAuthenticationNotPerformed
	}
	return c.completeOnline(ctx, config.PreloadContacts)
}
