// Package client assembles protocol transport, service dispatch and public
// session profiles into usable Acidify clients.
package client

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	loginservice "github.com/wzaidev/gooq/client/login"
	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/sign"
	"github.com/wzaidev/gooq/entity"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/flash"
	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/logging"
	"github.com/wzaidev/gooq/message"
	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	"github.com/wzaidev/gooq/protocol/service"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/ticket"
	"github.com/wzaidev/gooq/web"
)

type PCOptions struct {
	Transport system.TransportConfig
	// AllowUnsignedCompatibility explicitly restores Acidify's legacy unsigned
	// fallback for non-critical signing failures. The zero value is fail-closed.
	AllowUnsignedCompatibility bool
	OnSignError                service.SignErrorHandler
	PostOnline                 func(context.Context) error
	PreOffline                 func(context.Context) error
	OnCacheError               func(error)
	OnEvent                    func(event.Event)
	OnEventError               func(error)
	// MessageMetaStore optionally records parsed incoming message metadata
	// (msgId <-> sequence mapping) for bridge/adapter layers. The caller owns
	// the store and should Flush or Close it on shutdown.
	MessageMetaStore *message.MetaStore
	MinLogLevel      logging.Level
	// MinLogLevelSet distinguishes an explicit Verbose value from an omitted
	// zero option. Nonzero MinLogLevel values remain backward compatible.
	MinLogLevelSet  bool
	LogHandler      logging.Handler
	TicketConfig    *ticket.ManagerConfig
	HighwayClient   *http.Client
	LoginHTTPClient *http.Client
	FlashHTTPClient *http.Client
	WebHTTPClient   *http.Client
	WebEndpoints    web.Endpoints
	WebNow          func() time.Time
	WebRandom       func() float64
	RenewalTimeout  time.Duration
	// SessionMaintenance is opt-in. OnSessionMaintenanceError observes a terminal
	// scheduler failure; the coordinator never retries a failed login or QR flow.
	SessionMaintenance        SessionMaintenanceOptions
	OnSessionMaintenanceError func(error)
}

type PCClient struct {
	AppInfo    common.AppInfo
	Session    *common.SessionStore
	Transport  *system.Transport
	Dispatcher *service.Dispatcher

	tickets            *ticket.Manager
	highway            *highway.Uploader
	highwayMu          sync.RWMutex
	postOnlineHook     func(context.Context) error
	idMu               sync.RWMutex
	uinToUID           map[int64]string
	uidToUIN           map[string]int64
	friendCache        *entity.Cache[int64, *entity.Friend, friendservice.BotFriendData]
	groupCache         *entity.Cache[int64, *entity.Group, groupservice.GroupData]
	faceMu             sync.RWMutex
	faceDetails        map[string]systemservice.BotFaceDetail
	mediaMu            sync.RWMutex
	media              message.MediaUploader
	events             *event.Registry
	eventFlow          *event.Flow
	rawPacketFlow      *system.RawPacketFlow
	datalineContext    *datalinemodel.DatalineContext
	eventEmitter       func(event.Event)
	eventErrorHandler  func(error)
	messageMetaStore   *message.MetaStore
	eventMu            sync.Mutex
	eventCancel        context.CancelFunc
	eventDone          chan struct{}
	eventCallbackDepth atomic.Int32
	LoginClient        *loginservice.Client
	Flash              *flash.Client
	Web                *web.Client
	loggedIn           atomic.Bool
	lifecycleMu        sync.Mutex
	closed             bool
	forcedOfflineErr   error
	faceJobMu          sync.Mutex
	faceCancel         context.CancelFunc
	faceDone           chan struct{}
	faceCallbackDepth  atomic.Int32
	maintenance        *sessionMaintenance
	cacheErrorHandler  func(error)
	minLogLevel        logging.Level
	logHandler         logging.Handler
}

// NewPC constructs a client without opening a socket. Start remains available
// for explicit startup; Login, Online, RenewSession, and SendPacket start the
// transport lazily as a Go adaptation of Kotlin's eager connection loop.
func NewPC(parent context.Context, appInfo common.AppInfo, session *common.SessionStore, signer sign.SignProvider, options PCOptions) (*PCClient, error) {
	if appInfo.CurrentVersion == "" {
		return nil, errors.New("client: AppInfo.currentVersion is required")
	}
	if session == nil {
		var err error
		session, err = common.EmptySessionStore()
		if err != nil {
			return nil, err
		}
	}
	minLogLevel := options.MinLogLevel
	if minLogLevel == logging.Verbose && !options.MinLogLevelSet {
		minLogLevel = logging.Info
	}
	client := &PCClient{
		AppInfo: appInfo, Session: session, postOnlineHook: options.PostOnline,
		uinToUID: map[int64]string{}, uidToUIN: map[string]int64{},
		faceDetails:       map[string]systemservice.BotFaceDetail{},
		eventFlow:         event.NewFlow(),
		rawPacketFlow:     system.NewRawPacketFlow(),
		datalineContext:   datalinemodel.NewDatalineContext(),
		cacheErrorHandler: options.OnCacheError,
		minLogLevel:       minLogLevel, logHandler: options.LogHandler,
		messageMetaStore: options.MessageMetaStore,
	}
	if options.SessionMaintenance.Enabled {
		maintenance, err := newSessionMaintenance(client, options.SessionMaintenance, options.OnSessionMaintenanceError)
		if err != nil {
			client.eventFlow.Close()
			return nil, err
		}
		client.maintenance = maintenance
	}
	provider := system.ParameterFunc(client.parameters)
	var dispatcher *service.Dispatcher
	hooks := system.LifecycleHooks{
		SendOnline: func(ctx context.Context) error {
			return systemservice.CallBotOnline(client.maintenanceBypass(ctx), dispatcher, client.PCProfile())
		},
		PostOnline: func(ctx context.Context) error {
			return client.postOnline(client.maintenanceBypass(ctx))
		},
		PreOffline: options.PreOffline,
	}
	config := options.Transport
	previousRawPacketHook := config.OnRawPacket
	config.OnRawPacket = func(packet system.RawSsoPacket) {
		if previousRawPacketHook != nil {
			previousRawPacketHook(packet)
		}
		client.publishRawPacket(packet)
	}
	config.Heartbeat.Alive = func(ctx context.Context) error {
		return service.CallNoOutput(client.maintenanceBypass(ctx), dispatcher, systemservice.Alive, service.NoInput{})
	}
	config.Heartbeat.Full = func(ctx context.Context) error {
		return service.CallNoOutput(client.maintenanceBypass(ctx), dispatcher, systemservice.Heartbeat, service.NoInput{})
	}
	previousOffline := config.Heartbeat.OnOffline
	config.Heartbeat.OnOffline = func(err error) {
		client.emitEvent(heartbeatOfflineEvent(err))
		if previousOffline != nil {
			previousOffline(err)
		}
	}
	transport := system.NewTransport(parent, config, provider, hooks)
	dispatcherOptions := []service.DispatcherOption{}
	if options.AllowUnsignedCompatibility {
		dispatcherOptions = append(dispatcherOptions, service.WithAllowUnsignedCompatibility())
	}
	if options.OnSignError != nil {
		dispatcherOptions = append(dispatcherOptions, service.WithSignErrorHandler(options.OnSignError))
	}
	sender := forcedOfflinePacketSender{client: client, next: transport}
	dispatcher = service.NewDispatcher(sender, client.guardForcedOfflineSigner(sign.DispatcherSigner(signer)), dispatcherOptions...)
	client.Transport = transport
	client.Dispatcher = dispatcher
	if err := client.initializeContexts(options); err != nil {
		return nil, err
	}
	client.initializeEntityCaches(options.OnCacheError)
	client.initializeEvents(options)
	client.media = &pcMediaUploader{client: client}
	client.Flash = flash.NewClient(dispatcher, flash.UploaderInfo{
		UIN: strconv.FormatInt(session.UIN, 10), UID: session.UID,
	})
	client.Flash.HTTPClient = options.FlashHTTPClient
	client.Web = web.New(web.Config{
		Cookies: client.tickets, HTTPClient: options.WebHTTPClient,
		Endpoints: options.WebEndpoints, Now: options.WebNow, Random: options.WebRandom,
		Profile: web.ProtocolAcidify,
	})
	loginRenewalTimeout := options.RenewalTimeout
	if loginRenewalTimeout <= 0 && client.maintenance != nil {
		loginRenewalTimeout = client.maintenance.options.RenewalTimeout
	}
	loginClient, err := loginservice.NewWithConfig(loginservice.Config{
		AppInfo: appInfo, Session: session, Dispatcher: dispatcher, Transport: transport,
		Online: func(ctx context.Context) error {
			if err := client.goOnline(ctx); err != nil {
				return err
			}
			return client.completeOnline(ctx, false)
		},
		Preload: client.preloadContacts, Emit: client.emitEvent,
		HTTPClient: options.LoginHTTPClient, RenewalTimeout: loginRenewalTimeout,
		OnSessionCleared: client.tickets.Clear, OnSessionCommitted: client.tickets.Clear,
	})
	if err != nil {
		client.eventFlow.Close()
		return nil, err
	}
	client.LoginClient = loginClient
	return client, nil
}

// SelfUIN returns the current session UIN for event parsing. A zero value is
// intentionally retained so event snapshots stay dynamic before login.
func (c *PCClient) SelfUIN() int64 {
	return c.Session.Clone().UIN
}

// UIN returns the current logged-in QQ number and rejects an uninitialized zero
// UIN, matching the checked public Bot.uin accessor.
func (c *PCClient) UIN() (int64, error) {
	uin := c.Session.Clone().UIN
	if uin == 0 {
		return 0, errors.New("client: user is not logged in")
	}
	return uin, nil
}

// UID returns the current logged-in UID and rejects an uninitialized empty UID.
func (c *PCClient) UID() (string, error) {
	uid := c.Session.Clone().UID
	if uid == "" {
		return "", errors.New("client: user is not logged in")
	}
	return uid, nil
}

func (c *PCClient) parameters(bool) system.PacketParameters {
	session := c.Session.Clone()
	return system.PacketParameters{
		Uin: session.UIN, Uid: session.UID, SubAppId: c.AppInfo.SubAppID,
		CurrentVersion: c.AppInfo.CurrentVersion, D2: session.D2, D2Key: session.D2Key,
		A2: session.A2, Guid: session.GUID,
	}
}

func (c *PCClient) PCProfile() system.PCProfile {
	session := c.Session.Clone()
	return system.PCProfile{
		DeviceName: session.DeviceName, Kernel: c.AppInfo.Kernel, OS: c.AppInfo.OS,
		VendorOS: c.AppInfo.VendorOS, CurrentVersion: c.AppInfo.CurrentVersion, Guid: session.GUID,
	}
}

// Start explicitly starts the transport. It is optional and idempotent.
func (c *PCClient) Start() error {
	if err := c.forcedOfflineError(); err != nil {
		return err
	}
	return c.Transport.Start()
}

func (c *PCClient) Online(ctx context.Context) error {
	ctx = c.maintenanceBypass(ctx)
	release, err := c.acquireLifecycle(ctx)
	if err != nil {
		return err
	}
	defer release()
	if err := c.goOnline(ctx); err != nil {
		return err
	}
	return c.finishLoginLifecycle(c.completeOnline(ctx, false))
}

// Offline stops online activities and always closes the transport. A planned
// offline attempts the real unregister service and preserves failures with
// errors.Join; an already forced-offline session only finishes cleanup.
func (c *PCClient) Offline(ctx context.Context) error {
	if ctx == nil {
		return errors.New("client: nil offline context")
	}
	c.StopSessionMaintenance()
	ctx = c.maintenanceBypass(ctx)
	release, err := c.acquireLifecycle(ctx)
	if err != nil {
		return err
	}
	defer release()
	if c.forcedOfflineError() != nil {
		// A server-forced terminal session has already closed without UnRegister.
		// Offline remains a safe cleanup operation, but must not turn into a
		// planned unregister after the fact.
		c.stopFaceRefresh()
		c.stopEvents()
		return c.Transport.Close(context.WithoutCancel(ctx))
	}
	c.loggedIn.Store(false)
	preErr := c.Transport.PreOffline(ctx)
	var offlineErr error
	if preErr == nil {
		_, offlineErr = service.CallNoInput(ctx, c.Dispatcher, systemservice.BotOffline(
			system.GeneratePCDeviceInfo(c.PCProfile()),
		))
	}
	c.stopFaceRefresh()
	c.stopEvents()
	closeCtx := context.WithoutCancel(ctx)
	closeErr := c.Transport.Close(closeCtx)
	return errors.Join(preErr, offlineErr, closeErr)
}

// Disconnect stops local background work and closes the transport without
// running PreOffline or the server-side UnRegister (Offline) service. It
// models an abrupt network interruption: the server receives no planned
// logout packet, and saved session credentials remain available for a later
// Login to resume. A server-forced offline session only finishes cleanup.
func (c *PCClient) Disconnect(ctx context.Context) error {
	if ctx == nil {
		return errors.New("client: nil disconnect context")
	}
	c.StopSessionMaintenance()
	ctx = c.maintenanceBypass(ctx)
	release, err := c.acquireLifecycle(ctx)
	if err != nil {
		return err
	}
	defer release()
	c.loggedIn.Store(false)
	c.stopFaceRefresh()
	c.stopEvents()
	return c.Transport.Close(context.WithoutCancel(ctx))
}

func (c *PCClient) publishClosed() {
	c.lifecycleMu.Lock()
	c.closed = true
	c.loggedIn.Store(false)
	c.lifecycleMu.Unlock()
}

func (c *PCClient) Close(ctx context.Context) error {
	c.publishClosed()
	c.StopSessionMaintenance()
	c.stopFaceRefresh()
	c.stopEvents()
	c.eventFlow.Close()
	if c.rawPacketFlow != nil {
		c.rawPacketFlow.Close()
	}
	if c.datalineContext != nil {
		c.datalineContext.Clear()
	}
	err := c.Transport.Close(ctx)
	// Close is terminal: neither the old Web cache nor long-lived ECDH services
	// should remain usable through a closed client. Persistent SessionStore
	// credentials are deliberately retained for the caller's restart policy.
	c.LoginClient.ClearKeyMaterial()
	c.tickets.Clear()
	return err
}

func (c *PCClient) SendPacket(ctx context.Context, command string, payload []byte, timeout ...time.Duration) (system.SsoResponse, error) {
	if err := c.forcedOfflineError(); err != nil {
		return system.SsoResponse{}, err
	}
	return c.Dispatcher.SendPacket(ctx, command, payload, timeout...)
}

// QUA constructs the NTLogin QUA for a supported PC operating system.
func QUA(appInfo common.AppInfo) (string, error) {
	var platform string
	switch strings.ToLower(appInfo.OS) {
	case "windows":
		platform = "WIN"
	case "mac", "macos":
		platform = "MAC"
	case "linux":
		platform = "LNX"
	default:
		return "", errors.New("client: unsupported NTLogin platform: " + appInfo.OS)
	}
	return "V1_" + platform + "_NQ_" + strings.ReplaceAll(appInfo.CurrentVersion, "-", "_") + "_GW_B", nil
}

// NTLoginPlatform maps a supported PC operating system to its protocol value.
func NTLoginPlatform(appInfo common.AppInfo) (int32, error) {
	switch strings.ToLower(appInfo.OS) {
	case "windows":
		return 4, nil
	case "mac", "macos":
		return 5, nil
	case "linux":
		return 7, nil
	default:
		return 0, errors.New("client: unsupported NTLogin platform: " + appInfo.OS)
	}
}
