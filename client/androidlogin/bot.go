package androidlogin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wzaidev/gooq/common/android"
	androidsign "github.com/wzaidev/gooq/common/sign/android"
	"github.com/wzaidev/gooq/entity"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/flash"
	"github.com/wzaidev/gooq/logging"
	"github.com/wzaidev/gooq/message"
	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	"github.com/wzaidev/gooq/protocol/service"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/web"
)

// AndroidBotOptions configures the public Android bot in addition to the
// underlying Android login client. OnCacheError receives entity-cache and
// public or background face-refresh failures.
type AndroidBotOptions struct {
	Options
	OnCacheError func(error)
	MinLogLevel  logging.Level
	// MinLogLevelSet distinguishes an explicit Verbose value from an omitted
	// zero option. Nonzero MinLogLevel values remain backward compatible.
	MinLogLevelSet  bool
	LogHandler      logging.Handler
	FlashHTTPClient *http.Client
	WebHTTPClient   *http.Client
	WebEndpoints    web.Endpoints
	WebNow          func() time.Time
	WebRandom       func() float64
}

// AndroidBot exposes Acidify's public contact, message, file and media
// operations. Client remains embedded so the existing Android login, renewal,
// transport, ticket, event and raw-packet APIs keep their original behavior.
type AndroidBot struct {
	*Client

	// Flash performs main-video FlashTransfer slice uploads. Web uses the
	// Android ticket manager for cookie-authenticated group web operations.
	Flash *flash.Client
	Web   *web.Client

	friendCache *entity.Cache[int64, *entity.Friend, friendservice.BotFriendData]
	groupCache  *entity.Cache[int64, *entity.Group, groupservice.GroupData]

	cacheErrorHandler func(error)
	minLogLevel       logging.Level
	logHandler        logging.Handler

	faceMu            sync.RWMutex
	faceDetails       map[string]systemservice.BotFaceDetail
	faceJobMu         sync.Mutex
	faceCancel        context.CancelFunc
	faceDone          chan struct{}
	faceCallbackDepth atomic.Int32

	mediaMu sync.RWMutex
	media   message.MediaUploader
}

// NewAndroidBot constructs the login client and attaches the public bot
// services, including real entity caches and the Highway MediaUploader. It
// accepts the existing Options directly so migrating from New does not require
// an options conversion.
func NewAndroidBot(parent context.Context, appInfo android.AppInfo, session *android.SessionStore, signer androidsign.SignProvider, options Options) (*AndroidBot, error) {
	return NewAndroidBotWithOptions(parent, appInfo, session, signer, AndroidBotOptions{Options: options})
}

// NewAndroidBotWithOptions additionally configures entity-cache and background
// refresh error reporting.
func NewAndroidBotWithOptions(parent context.Context, appInfo android.AppInfo, session *android.SessionStore, signer androidsign.SignProvider, options AndroidBotOptions) (*AndroidBot, error) {
	client, err := New(parent, appInfo, session, signer, options.Options)
	if err != nil {
		return nil, err
	}
	return newAndroidBot(client, options.OnCacheError, options), nil
}

// NewAndroidBotFromClient attaches public bot operations to an existing client.
// It must be called before Start or Online so event and preload integration is
// installed before either begins running.
func NewAndroidBotFromClient(client *Client, onCacheError ...func(error)) (*AndroidBot, error) {
	if client == nil || client.Session == nil || client.Dispatcher == nil {
		return nil, errors.New("androidlogin: an initialized client is required")
	}
	if len(onCacheError) > 1 {
		return nil, errors.New("androidlogin: multiple cache error handlers")
	}
	client.eventMu.Lock()
	running := client.eventCancel != nil
	client.eventMu.Unlock()
	if running {
		return nil, errors.New("androidlogin: cannot attach AndroidBot while events are running")
	}
	var handler func(error)
	if len(onCacheError) == 1 {
		handler = onCacheError[0]
	}
	return newAndroidBot(client, handler), nil
}

func newAndroidBot(client *Client, onCacheError func(error), optionSets ...AndroidBotOptions) *AndroidBot {
	options := AndroidBotOptions{}
	if len(optionSets) != 0 {
		options = optionSets[0]
	}
	uin, uid := client.Session.UIN, client.Session.UID
	minLogLevel := options.MinLogLevel
	if minLogLevel == logging.Verbose && !options.MinLogLevelSet {
		minLogLevel = logging.Info
	}
	bot := &AndroidBot{
		Client: client, cacheErrorHandler: onCacheError,
		minLogLevel: minLogLevel, logHandler: options.LogHandler,
		faceDetails: make(map[string]systemservice.BotFaceDetail),
		Flash: flash.NewClient(client.Dispatcher, flash.UploaderInfo{
			UIN: strconv.FormatInt(uin, 10), UID: uid,
		}),
	}
	client.lifecycleMu.Lock()
	client.forcedOfflineHook = bot.stopFaceRefresh
	client.lifecycleMu.Unlock()
	bot.Flash.HTTPClient = options.FlashHTTPClient
	bot.Web = web.New(web.Config{
		Cookies: client.Tickets, HTTPClient: options.WebHTTPClient,
		Endpoints: options.WebEndpoints, Now: options.WebNow, Random: options.WebRandom,
		Profile: web.ProtocolAcidify,
	})
	bot.media = &AndroidMediaUploader{Bot: bot}
	bot.initializeEntityCaches()
	previousPreload := client.preload
	client.preload = func(ctx context.Context) error {
		if err := bot.preloadContacts(ctx); err != nil {
			return err
		}
		if previousPreload != nil {
			return previousPreload(ctx)
		}
		return nil
	}
	client.events = event.NewRegistry(event.KickTransformer(), event.NewMsgPushTransformer(event.MsgPushOptions{
		IdentityResolver: bot, Notifications: client, GroupExtraInfo: client,
		Cache:           androidEventCache{bot: bot},
		DatalineContext: client.datalineContext, DatalineSelfDevice: datalinemodel.DatalineDeviceTypePhone,
	}))
	return bot
}

// Online completes the existing Android online flow and starts the same hourly
// face-detail refresh used by the public Kotlin bot.
func (b *AndroidBot) Online(ctx context.Context, options ...LoginOptions) error {
	if err := b.Client.Online(ctx, options...); err != nil {
		return err
	}
	b.refreshFlashIdentity()
	b.startFaceRefresh()
	return nil
}

// PasswordLogin preserves Client.PasswordLogin and starts face refresh only
// after a completely successful login, including optional contact preloading.
func (b *AndroidBot) PasswordLogin(ctx context.Context, onCaptcha CaptchaTicketFunc, onSMS SMSCodeFunc, options ...LoginOptions) error {
	if err := b.Client.PasswordLogin(ctx, onCaptcha, onSMS, options...); err != nil {
		return err
	}
	b.refreshFlashIdentity()
	b.startFaceRefresh()
	return nil
}

// Login preserves Client.Login and starts face refresh after success.
func (b *AndroidBot) Login(ctx context.Context, onCaptcha CaptchaTicketFunc, onSMS SMSCodeFunc, options ...LoginOptions) error {
	if err := b.Client.Login(ctx, onCaptcha, onSMS, options...); err != nil {
		return err
	}
	b.refreshFlashIdentity()
	b.startFaceRefresh()
	return nil
}

// RenewSession preserves Client.RenewSession and restarts face refresh when
// necessary after a successful renewal.
func (b *AndroidBot) RenewSession(ctx context.Context, options ...RenewOptions) error {
	if err := b.Client.RenewSession(ctx, options...); err != nil {
		return err
	}
	b.refreshFlashIdentity()
	b.startFaceRefresh()
	return nil
}

// Offline preserves Client.Offline and always stops the bot's face-refresh job.
func (b *AndroidBot) Offline(ctx context.Context) error {
	defer b.stopFaceRefresh()
	return b.Client.Offline(ctx)
}

// Disconnect closes the transport without sending the server-side UnRegister
// packet, preserving the saved session for a later Login to resume.
func (b *AndroidBot) Disconnect(ctx context.Context) error {
	defer b.stopFaceRefresh()
	return b.Client.Disconnect(ctx)
}

// Close stops bot background work before closing the underlying transport.
func (b *AndroidBot) Close(ctx context.Context) error {
	// Publish terminal state before stopping face work so no completion can
	// register events, face jobs, codecs or online state between the two steps.
	b.Client.publishClosed()
	b.stopFaceRefresh()
	return b.Client.Close(ctx)
}

func (b *AndroidBot) preloadContacts(ctx context.Context) error {
	if _, err := b.friendCache.GetAll(ctx, true); err != nil {
		return err
	}
	groups, err := b.groupCache.GetAll(ctx, true)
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

func (b *AndroidBot) startFaceRefresh() {
	b.faceJobMu.Lock()
	if b.forcedOfflineError() != nil || b.faceCancel != nil {
		b.faceJobMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.faceCancel = cancel
	b.faceDone = make(chan struct{})
	done := b.faceDone
	b.faceJobMu.Unlock()
	_ = b.RefreshFaceDetailsMap(ctx)
	// The first refresh is synchronous. OnCacheError may have called Close
	// before any goroutine existed to close done; finish that window explicitly.
	if ctx.Err() != nil || b.forcedOfflineError() != nil {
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
				_ = b.RefreshFaceDetailsMap(ctx)
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (b *AndroidBot) stopFaceRefresh() {
	b.faceJobMu.Lock()
	cancel := b.faceCancel
	done := b.faceDone
	b.faceJobMu.Unlock()
	if cancel != nil {
		cancel()
	}
	// Retain done for a later Close; OnCacheError itself must only be cancelled.
	if done != nil && b.faceCallbackDepth.Load() == 0 {
		<-done
	}
}

func (b *AndroidBot) reportCacheError(err error) {
	if err != nil && b.cacheErrorHandler != nil {
		b.faceCallbackDepth.Add(1)
		defer b.faceCallbackDepth.Add(-1)
		b.cacheErrorHandler(err)
	}
}

// RefreshFaceDetailsMap replaces the face metadata on success. Ordinary
// failures are reported through OnCacheError and swallowed so the previous map
// remains usable; context cancellation and deadline errors are returned.
func (b *AndroidBot) RefreshFaceDetailsMap(ctx context.Context) error {
	details, err := service.CallNoInput(ctx, b.Dispatcher, systemservice.FetchFaceDetails)
	if err != nil {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		b.reportCacheError(err)
		return nil
	}
	b.faceMu.Lock()
	b.faceDetails = make(map[string]systemservice.BotFaceDetail, len(details))
	for _, detail := range details {
		b.faceDetails[detail.QSid] = detail
	}
	b.faceMu.Unlock()
	return nil
}

// FaceDetails returns an independent snapshot of the current face metadata.
func (b *AndroidBot) FaceDetails() map[string]systemservice.BotFaceDetail {
	b.faceMu.RLock()
	defer b.faceMu.RUnlock()
	result := make(map[string]systemservice.BotFaceDetail, len(b.faceDetails))
	for key, value := range b.faceDetails {
		result[key] = value
	}
	return result
}

// SetMediaUploader replaces the media dependency used by subsequent message
// builds. The default is AndroidMediaUploader backed by Client.Highway.
func (b *AndroidBot) SetMediaUploader(uploader message.MediaUploader) {
	b.mediaMu.Lock()
	b.media = uploader
	b.mediaMu.Unlock()
}

// MediaUploader returns the currently configured message media dependency.
func (b *AndroidBot) MediaUploader() message.MediaUploader {
	b.mediaMu.RLock()
	defer b.mediaMu.RUnlock()
	return b.media
}

func (b *AndroidBot) CreateLogger(tag string) *logging.Logger {
	return logging.New(b.minLogLevel, b.logHandler, tag)
}

// SelfUIN returns the current session UIN for event parsing.
func (b *AndroidBot) SelfUIN() int64 {
	uin, _ := b.sessionIdentity()
	return uin
}

func (b *AndroidBot) sessionIdentity() (uin int64, uid string) {
	b.sessionMu.RLock()
	uin, uid = b.Session.UIN, b.Session.UID
	b.sessionMu.RUnlock()
	return uin, uid
}

func (b *AndroidBot) refreshFlashIdentity() {
	if b.Flash == nil {
		return
	}
	uin, uid := b.sessionIdentity()
	b.Flash.Dispatcher = b.Dispatcher
	b.Flash.Uploader.UIN = strconv.FormatInt(uin, 10)
	b.Flash.Uploader.UID = uid
}
