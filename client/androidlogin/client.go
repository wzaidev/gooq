// Package androidlogin assembles Acidify's Android wtlogin, online transport,
// and A1 session-renewal flows. PasswordLogin and Login follow AndroidBot's
// branches; RenewSession applies the shared KeyExchange/NTLogin flow to the
// Android session model.
package androidlogin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wzaidev/gooq/common/android"
	androidsign "github.com/wzaidev/gooq/common/sign/android"
	"github.com/wzaidev/gooq/crypto/pow"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/highway"
	"github.com/wzaidev/gooq/message"
	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	"github.com/wzaidev/gooq/protocol/service"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/protocol/tlv"
	"github.com/wzaidev/gooq/ticket"
	"github.com/wzaidev/gooq/wire"
)

const (
	commandWtLogin           = "wtlogin.login"
	commandKeyExchange       = "trpc.login.ecdh.EcdhService.SsoKeyExchange"
	commandNTEasyLogin       = "trpc.login.ecdh.EcdhService.SsoNTLoginEasyLogin"
	renewalTimeout           = 60 * time.Second
	wtLoginCommand     int16 = 2064
)

// Options configures the Android transport and lifecycle callbacks.
// OnSessionUpdated runs after newly acquired tickets are committed and before
// the subsequent online operation, matching AndroidSessionStoreUpdatedEvent.
type Options struct {
	Transport system.TransportConfig
	// AllowUnsignedCompatibility explicitly restores Acidify's legacy unsigned
	// fallback for non-critical signing failures. The zero value is fail-closed.
	AllowUnsignedCompatibility bool
	OnSignError                service.SignErrorHandler
	PostOnline                 func(context.Context) error
	PreOffline                 func(context.Context) error
	Preload                    func(context.Context) error
	OnSessionUpdated           func(*android.SessionStore)
	TicketConfig               *ticket.ManagerConfig
	HighwayClient              *http.Client
	OnEvent                    func(event.Event)
	OnEventError               func(error)
	// MessageMetaStore optionally records parsed incoming message metadata
	// (msgId <-> sequence mapping) for bridge/adapter layers. The caller owns
	// the store and should Flush or Close it on shutdown.
	MessageMetaStore *message.MetaStore
}

// LoginOptions mirrors Acidify's optional preloadContacts argument.
type LoginOptions struct {
	PreloadContacts bool
}

// RenewOptions is the renewal-specific name for the same completion option.
type RenewOptions = LoginOptions

type transportControl interface {
	GoOnline(context.Context) error
	ReconnectAndAuthenticate(context.Context, func(context.Context) error) error
}

// Client owns the long-lived login key pairs, dispatcher, and Android session.
// Construction does not dial. Start is optional; login, online, renewal, and
// raw packet operations lazily start the transport.
type Client struct {
	AppInfo    android.AppInfo
	Session    *android.SessionStore
	Transport  *system.Transport
	Dispatcher *service.Dispatcher

	signer  androidsign.SignProvider
	control transportControl

	loginMu   sync.Mutex
	sessionMu sync.RWMutex

	// codecMu protects codec registration and terminal state independently of
	// loginMu, which may be held while waiting for user captcha/SMS callbacks.
	codecMu      sync.Mutex
	closeOnce    sync.Once
	codecsClosed bool
	operations   map[int16]*androidLoginOperation
	keyExchanger *tlv.KeyExchange

	random   io.Reader
	now      func() int64
	pow548   func() ([]byte, error)
	preload  func(context.Context) error
	onUpdate func(*android.SessionStore)

	Tickets            *ticket.Manager
	Highway            *highway.Uploader
	highwayMu          sync.RWMutex
	postOnlineHook     func(context.Context) error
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
	idMu               sync.RWMutex
	uinToUID           map[int64]string
	uidToUIN           map[string]int64
	loggedIn           atomic.Bool
	lifecycleMu        sync.Mutex
	closed             bool
	forcedOfflineErr   error
	forcedOfflineHook  func()
}

// New constructs an Android client backed by system.Transport. A session is
// required because Android login needs both its UIN and password. signer may be
// nil for online-only use, but password login and signed renewal operations
// then fail at the point where the corresponding provider operation is needed.
func New(parent context.Context, appInfo android.AppInfo, session *android.SessionStore, signer androidsign.SignProvider, options Options) (*Client, error) {
	if appInfo.CurrentVersion == "" {
		return nil, errors.New("androidlogin: AppInfo.currentVersion is required")
	}
	if session == nil {
		return nil, errors.New("androidlogin: nil session store")
	}
	if parent == nil {
		parent = context.Background()
	}
	client := &Client{
		AppInfo: appInfo, Session: session, signer: signer, onUpdate: options.OnSessionUpdated,
		operations: make(map[int16]*androidLoginOperation), random: rand.Reader,
		now: func() int64 { return time.Now().Unix() }, pow548: pow.GenerateTlv548, preload: options.Preload,
		postOnlineHook: options.PostOnline, eventFlow: event.NewFlow(),
		rawPacketFlow: system.NewRawPacketFlow(), datalineContext: datalinemodel.NewDatalineContext(),
		messageMetaStore: options.MessageMetaStore,
	}
	provider := system.ParameterFunc(client.parameters)
	hooks := system.LifecycleHooks{
		SendOnline: func(ctx context.Context) error {
			return systemservice.CallAndroidInfoSync(ctx, client.Dispatcher, client.androidProfile())
		},
		PostOnline: client.postOnline,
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
	// Resolve the dispatcher when a heartbeat fires, after construction below.
	config.Heartbeat.Alive = func(ctx context.Context) error {
		return service.CallNoOutput(ctx, client.Dispatcher, systemservice.Alive, service.NoInput{})
	}
	config.Heartbeat.Full = func(ctx context.Context) error {
		return service.CallNoOutput(ctx, client.Dispatcher, systemservice.Heartbeat, service.NoInput{})
	}
	previousOffline := config.Heartbeat.OnOffline
	config.Heartbeat.OnOffline = func(err error) {
		client.emitEvent(heartbeatOfflineEvent(err))
		if previousOffline != nil {
			previousOffline(err)
		}
	}
	client.Transport = system.NewTransport(parent, config, provider, hooks)
	client.control = client.Transport
	dispatcherOptions := make([]service.DispatcherOption, 0, 2)
	if options.AllowUnsignedCompatibility {
		dispatcherOptions = append(dispatcherOptions, service.WithAllowUnsignedCompatibility())
	}
	if options.OnSignError != nil {
		dispatcherOptions = append(dispatcherOptions, service.WithSignErrorHandler(options.OnSignError))
	}
	sender := forcedOfflinePacketSender{client: client, next: client.Transport}
	client.Dispatcher = service.NewDispatcher(sender, client.guardForcedOfflineSigner(client.sign), dispatcherOptions...)
	if err := client.initializeContexts(options); err != nil {
		return nil, err
	}
	client.initializeEvents(options)
	return client, nil
}

// UIN returns the current logged-in QQ number. Unlike SelfUIN on AndroidBot,
// this public identity accessor rejects an uninitialized zero UIN.
func (c *Client) UIN() (int64, error) {
	c.sessionMu.RLock()
	uin := c.Session.UIN
	c.sessionMu.RUnlock()
	if uin == 0 {
		return 0, errors.New("androidlogin: user is not logged in")
	}
	return uin, nil
}

// UID returns the current logged-in UID and rejects an uninitialized empty UID.
func (c *Client) UID() (string, error) {
	c.sessionMu.RLock()
	uid := c.Session.UID
	c.sessionMu.RUnlock()
	if uid == "" {
		return "", errors.New("androidlogin: user is not logged in")
	}
	return uid, nil
}

// Start explicitly begins the transport connection loop. It is idempotent and
// need not be called before other public operations.
func (c *Client) Start() error {
	if c == nil || c.Transport == nil {
		return ErrTransportUnavailable
	}
	if err := c.forcedOfflineError(); err != nil {
		return err
	}
	return c.Transport.Start()
}

func (c *Client) publishClosed() {
	c.lifecycleMu.Lock()
	c.closed = true
	c.loggedIn.Store(false)
	c.lifecycleMu.Unlock()
	c.codecMu.Lock()
	c.codecsClosed = true
	c.codecMu.Unlock()
}

// Close closes the underlying transport. It does not send an offline packet.
// During an event/face/transport callback it may return after initiation while
// that callback is still unwinding; a subsequent Close waits for retained done
// handles without caching an earlier caller's context result.
func (c *Client) Close(ctx context.Context) error {
	if c == nil || c.Transport == nil {
		return ErrTransportUnavailable
	}
	if ctx == nil {
		return errors.New("androidlogin: nil close context")
	}
	// Publish terminal state before any event/Transport wait. New lazy codec,
	// event, face or online-intent registration must fail from this point on.
	c.publishClosed()
	c.stopEvents()
	c.eventFlow.Close()
	if c.rawPacketFlow != nil {
		c.rawPacketFlow.Close()
	}
	if c.datalineContext != nil {
		c.datalineContext.Clear()
	}
	err := c.Transport.Close(ctx)
	// Do not cache the first caller's context error in closeOnce: Transport.Close
	// retains its own per-call context semantics. Only secret cleanup is once-only.
	c.closeOnce.Do(func() {
		c.clearKeyMaterial()
		if c.Tickets != nil {
			c.Tickets.Clear()
		}
	})
	return err
}

// clearKeyMaterial is terminal and therefore leaves cleared codecs installed
// so accidental reuse fails instead of silently generating replacement keys.
// Codec locks wait for in-flight Build/Parse, never for loginMu or user input.
// The persistent SessionStore remains available for the caller's restart policy.
func (c *Client) clearKeyMaterial() {
	c.codecMu.Lock()
	defer c.codecMu.Unlock()
	c.codecsClosed = true
	for _, operation := range c.operations {
		if operation.wt != nil {
			operation.wt.Clear()
		}
	}
	if c.keyExchanger != nil {
		c.keyExchanger.Clear()
	}
}

// SendPacket exposes the shared dispatcher's raw packet entry point.
func (c *Client) SendPacket(ctx context.Context, command string, payload []byte, timeout ...time.Duration) (system.SsoResponse, error) {
	if c == nil || c.Dispatcher == nil {
		return system.SsoResponse{}, errors.New("androidlogin: dispatcher is not initialized")
	}
	if err := c.forcedOfflineError(); err != nil {
		return system.SsoResponse{}, err
	}
	return c.Dispatcher.SendPacket(ctx, command, payload, timeout...)
}

func (c *Client) parameters(bool) system.PacketParameters {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	ntCoreVersion := int32(100)
	return system.PacketParameters{
		Uin: c.Session.UIN, Uid: c.Session.UID, SubAppId: c.AppInfo.SubAppID,
		CurrentVersion: c.AppInfo.CurrentVersion, D2: cloneBytes(c.Session.WLoginSigs.D2),
		D2Key: cloneBytes(c.Session.WLoginSigs.D2Key), A2: cloneBytes(c.Session.WLoginSigs.A2), Guid: cloneBytes(c.Session.GUID),
		NtCoreVersion: &ntCoreVersion,
	}
}

func (c *Client) androidProfile() system.AndroidProfile {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	return system.AndroidProfile{
		DeviceName: c.Session.DeviceName, CurrentVersion: c.AppInfo.CurrentVersion, Guid: cloneBytes(c.Session.GUID),
	}
}

// Online attempts to use the existing D2/A2 session without clearing it.
func (c *Client) Online(ctx context.Context, options ...LoginOptions) error {
	if c == nil {
		return ErrTransportUnavailable
	}
	config, err := oneLoginOptions(options)
	if err != nil {
		return err
	}
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	return c.onlineInternal(ctx, config.PreloadContacts)
}

func (c *Client) online(ctx context.Context) error {
	if ctx == nil {
		return errors.New("androidlogin: nil online context")
	}
	if c.control == nil {
		return ErrTransportUnavailable
	}
	if err := c.forcedOfflineError(); err != nil {
		return err
	}
	return c.control.GoOnline(ctx)
}

func (c *Client) onlineInternal(ctx context.Context, preloadContacts bool) error {
	if err := c.online(ctx); err != nil {
		return err
	}
	return c.completeOnline(ctx, preloadContacts)
}

func (c *Client) completeOnline(ctx context.Context, preloadContacts bool) error {
	if err := c.forcedOfflineError(); err != nil {
		return err
	}
	c.startEvents()
	if err := c.commitLoggedIn(); err != nil {
		return err
	}
	if preloadContacts && c.preload != nil {
		return c.preload(ctx)
	}
	return nil
}

func oneLoginOptions(options []LoginOptions) (LoginOptions, error) {
	if len(options) > 1 {
		return LoginOptions{}, errors.New("androidlogin: multiple login option sets")
	}
	if len(options) == 1 {
		return options[0], nil
	}
	return LoginOptions{}, nil
}

// Android sign calls are filtered exactly at the client boundary using the
// complete KuromeClient.signRequiredCommand set generated from the Kotlin source.
var androidLoginSignCommands = androidSignRequiredCommands

func (c *Client) sign(ctx context.Context, command string, sequence int32, body []byte) (wire.Message, error) {
	if _, required := androidLoginSignCommands[command]; !required {
		return nil, nil
	}
	if c.signer == nil {
		return nil, service.ErrSignProviderRequired
	}
	c.sessionMu.RLock()
	uin := c.Session.UIN
	guid := hex.EncodeToString(c.Session.GUID)
	c.sessionMu.RUnlock()
	result, err := c.signer.Sign(ctx, uin, command, body, guid, sequence, c.AppInfo.PTVersion, c.AppInfo.QUA)
	if err != nil {
		var signError *androidsign.UrlSignError
		if errors.As(err, &signError) {
			return nil, &service.UrlSignException{Message: signError.Message, Code: signError.Code}
		}
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	return system.Secure(result.Sign, result.Token, result.Extra), nil
}

func (c *Client) energy(ctx context.Context, data string) ([]byte, error) {
	if c.signer == nil {
		return nil, errors.New("androidlogin: energy requires an Android sign provider")
	}
	c.sessionMu.RLock()
	uin := c.Session.UIN
	guid := hex.EncodeToString(c.Session.GUID)
	c.sessionMu.RUnlock()
	return c.signer.Energy(ctx, uin, data, guid, c.AppInfo.SDKInfo.SDKVersion, c.AppInfo.PTVersion, c.AppInfo.QUA)
}

func (c *Client) debugXwid(ctx context.Context, data string) ([]byte, error) {
	if c.signer == nil {
		return nil, errors.New("androidlogin: DebugXwid requires an Android sign provider")
	}
	c.sessionMu.RLock()
	uin := c.Session.UIN
	guid := hex.EncodeToString(c.Session.GUID)
	c.sessionMu.RUnlock()
	return c.signer.GetDebugXwid(ctx, uin, data, guid, c.AppInfo.PTVersion, c.AppInfo.QUA)
}

func (c *Client) randomBytes(size int) ([]byte, error) {
	random := c.random
	if random == nil {
		random = rand.Reader
	}
	result := make([]byte, size)
	if _, err := io.ReadFull(random, result); err != nil {
		return nil, err
	}
	return result, nil
}

func (c *Client) tlvParams() tlv.AndroidTlvParams {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	return tlv.AndroidTlvParams{
		UIN: c.Session.UIN, Password: c.Session.Password,
		AppID: c.AppInfo.AppID, SubAppID: c.AppInfo.SubAppID, AppClientVersion: c.AppInfo.AppClientVersion,
		SSOVersion: c.AppInfo.SSOVersion, MainSigMap: uint32(c.AppInfo.SDKInfo.MainSigMap),
		MiscBitMap: uint32(c.AppInfo.SDKInfo.MiscBitmap), SubSigMap: uint32(c.AppInfo.SDKInfo.SubSigMap),
		SDKVersion: c.AppInfo.SDKInfo.SDKVersion, OS: c.AppInfo.OS, PackageName: c.AppInfo.PackageName,
		PTVersion: c.AppInfo.PTVersion, APKSignatureMD5: c.AppInfo.APKSignatureMD5,
		GUID: cloneBytes(c.Session.GUID), DeviceName: c.Session.DeviceName, AndroidID: c.Session.AndroidID,
		QIMEI: c.Session.QIMEI, A1: cloneBytes(c.Session.WLoginSigs.A1), A1Key: cloneBytes(c.Session.WLoginSigs.A1Key),
		NoPicSig: cloneBytes(c.Session.WLoginSigs.NoPicSig), TGTGTKey: cloneBytes(c.Session.WLoginSigs.TGTGTKey),
		Rand: c.random, Now: c.now,
	}
}

func ntLoginPlatform(osName string) int32 {
	switch strings.ToLower(osName) {
	case "android":
		return 2
	case "harmony":
		return 8
	default:
		return 0
	}
}
