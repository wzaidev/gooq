package livetest

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/wzaidev/gooq/client"
	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/sign"
	"github.com/wzaidev/gooq/protocol/service"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
)

// PCFactory constructs the real client.PCClient adapter. SessionLoader is an
// integration point for a platform-specific protected-file implementation; a
// custom loader must provide protection equivalent to LoadProtectedSession.
type PCFactory struct {
	LookupEnv     func(string) string
	SessionLoader func(string) (*common.SessionStore, error)
	DialContext   system.DialContextFunc
	HTTPTransport http.RoundTripper
}

var _ Factory = (*PCFactory)(nil)

func NewPCFactory() *PCFactory { return &PCFactory{} }

func (f *PCFactory) New(ctx context.Context, plan Plan) (Client, error) {
	if err := plan.Validate(); err != nil {
		return nil, err
	}
	if !NetworkEnabled(f.LookupEnv) {
		return nil, ErrNetworkDisabled
	}
	loader := f.SessionLoader
	if loader == nil {
		loader = LoadProtectedSession
	}
	session, err := loader(plan.Session.Path)
	if err != nil {
		return nil, err
	}
	if err := validateResumedSession(session, plan.ExpectedUIN); err != nil {
		return nil, err
	}
	session = session.Clone()

	guard := networkGuard{lookupEnv: f.LookupEnv}
	httpClient := guard.httpClient(f.HTTPTransport)
	provider, err := f.signProvider(plan, session, httpClient)
	if err != nil {
		return nil, err
	}
	state := &adapterState{}
	options := client.PCOptions{
		Transport: system.TransportConfig{
			RequestTimeout: timeoutDuration(plan.Timeouts.OperationMS, 20*time.Second),
			DialContext:    guard.dialContext(f.DialContext),
			OnError:        func(error) { state.transportError() },
			Heartbeat: system.HeartbeatConfig{
				OnOffline: func(error) { state.transportError() },
			},
		},
		AllowUnsignedCompatibility: false,
		OnEventError:               func(error) { state.streamError() },
		LoginHTTPClient:            httpClient,
		WebHTTPClient:              httpClient,
		FlashHTTPClient:            httpClient,
		HighwayClient:              httpClient,
	}
	pc, err := client.NewPC(ctx, plan.AppInfo, session, provider, options)
	if err != nil {
		return nil, errors.New("livetest: construct PC client")
	}
	hooks := pcLifecycleHooks{
		preOffline: pc.Transport.PreOffline,
		unregister: func(ctx context.Context) error {
			_, err := service.CallNoInput(ctx, pc.Dispatcher, systemservice.BotOffline(
				system.GeneratePCDeviceInfo(pc.PCProfile()),
			))
			return err
		},
		close:                pc.Close,
		transportState:       pc.Transport.State,
		connectionGeneration: pc.Transport.ConnectionGeneration,
		dispositions:         pc.Transport.Dispositions,
	}
	return newPCAdapter(pc, hooks, pc.Web, plan, f.LookupEnv, state), nil
}

func validateResumedSession(session *common.SessionStore, expectedUIN int64) error {
	if session == nil {
		return errors.New("livetest: protected session is nil")
	}
	snapshot := session.Clone()
	if snapshot.UIN != expectedUIN {
		return errors.New("livetest: protected session UIN does not match expected_uin")
	}
	if snapshot.UID == "" || snapshot.DeviceName == "" || len(snapshot.A2) == 0 ||
		len(snapshot.D2) == 0 || len(snapshot.D2Key) != 16 || len(snapshot.GUID) != 16 {
		return errors.New("livetest: protected session is incomplete for resumed online login")
	}
	return nil
}

func (f *PCFactory) signProvider(plan Plan, session *common.SessionStore, httpClient *http.Client) (sign.SignProvider, error) {
	qua, err := client.QUA(plan.AppInfo)
	if err != nil {
		return nil, errors.New("livetest: cannot derive signer QUA")
	}
	if plan.Signer.Kind == SignerPure {
		provider, err := sign.NewPureSignProvider(plan.AppInfo.CurrentVersion, qua)
		if err != nil {
			return nil, err
		}
		return provider, nil
	}
	rawURL := envValue(f.LookupEnv, plan.Signer.URLEnv)
	if rawURL == "" {
		return nil, errors.New("livetest: signer URL environment variable is empty")
	}
	switch plan.Signer.Kind {
	case SignerLegacy:
		token := envValue(f.LookupEnv, plan.Signer.TokenEnv)
		if token == "" {
			return nil, errors.New("livetest: authenticated legacy signer token environment variable is empty")
		}
		provider, err := sign.NewAuthenticatedLegacySignProvider(rawURL, token, plan.AppInfo.CurrentVersion, qua, httpClient)
		if err != nil {
			return nil, errors.New("livetest: invalid authenticated legacy signer configuration")
		}
		return provider, nil
	case SignerLagrangeV2:
		token := ""
		if plan.Signer.TokenEnv != "" {
			token = envValue(f.LookupEnv, plan.Signer.TokenEnv)
			if token == "" {
				return nil, errors.New("livetest: named signer token environment variable is empty")
			}
		}
		provider, err := sign.NewLagrangeUrlSignProvider(
			rawURL, token, plan.ExpectedUIN, hex.EncodeToString(session.GUID), qua, httpClient,
		)
		if err != nil {
			return nil, errors.New("livetest: invalid Lagrange V2 signer configuration")
		}
		return provider, nil
	default:
		return nil, errors.New("livetest: unsupported signer")
	}
}

type networkGuard struct {
	lookupEnv func(string) string
}

func (g networkGuard) dialContext(dial system.DialContextFunc) system.DialContextFunc {
	if dial == nil {
		dialer := &net.Dialer{KeepAlive: 30 * time.Second}
		dial = dialer.DialContext
	}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if !NetworkEnabled(g.lookupEnv) {
			return nil, ErrNetworkDisabled
		}
		return dial(ctx, network, address)
	}
}

func (g networkGuard) httpClient(base http.RoundTripper) *http.Client {
	if base == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		if transport.TLSClientConfig == nil {
			transport.TLSClientConfig = &tls.Config{}
		} else {
			transport.TLSClientConfig = transport.TLSClientConfig.Clone()
		}
		transport.TLSClientConfig.MinVersion = tls.VersionTLS12
		base = transport
	}
	return &http.Client{Transport: guardedRoundTripper{guard: g, base: base}, Timeout: 20 * time.Second}
}

type guardedRoundTripper struct {
	guard networkGuard
	base  http.RoundTripper
}

func (t guardedRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	if !NetworkEnabled(t.guard.lookupEnv) {
		return nil, ErrNetworkDisabled
	}
	if t.base == nil {
		return nil, errors.New("livetest: guarded HTTP transport is nil")
	}
	return t.base.RoundTrip(request)
}
