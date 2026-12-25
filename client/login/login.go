package login

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/event"
)

// Client serializes Login, QRCodeLogin, and RenewSession exactly as Acidify's
// loginMutex does. Waiting for the mutex is context cancellable.
type Client struct {
	AppInfo common.AppInfo
	Session *common.SessionStore

	operations         Operations
	transport          ReconnectAuthenticator
	online             OnlineFunc
	preload            PreloadFunc
	emit               EventHandler
	httpClient         *http.Client
	sleep              SleepFunc
	renewalTimeout     time.Duration
	expectedUIN        int64
	boundAppInfo       *common.AppInfo
	persistSession     PersistSessionFunc
	onSessionCleared   func()
	onSessionCommitted func()
	loginMu            chan struct{}
}

// New assembles PC login from an existing client's public components. In
// particular, Config can reuse a PCClient's AppInfo, Session, Dispatcher,
// Transport, and Online method without modifying the client root package.
func New(config Config) (*Client, error) { return NewWithConfig(config) }

func NewWithConfig(config Config) (*Client, error) {
	session := config.Session
	if session == nil {
		var err error
		session, err = common.EmptySessionStore()
		if err != nil {
			return nil, err
		}
	}
	if err := session.ValidateExpectedUIN(config.ExpectedUIN); err != nil {
		return nil, err
	}
	if err := common.ValidateAppInfoBinding(config.BoundAppInfo, config.AppInfo); err != nil {
		return nil, err
	}
	var boundAppInfo *common.AppInfo
	if config.BoundAppInfo != nil {
		bound := *config.BoundAppInfo
		boundAppInfo = &bound
	}
	operations := config.Operations
	if operations == nil {
		var err error
		operations, err = NewServices(config.Dispatcher, config.AppInfo, session)
		if err != nil {
			return nil, err
		}
	}
	httpClient := config.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	sleep := config.Sleep
	if sleep == nil {
		sleep = sleepContext
	}
	renewalTimeout := config.RenewalTimeout
	if renewalTimeout <= 0 {
		renewalTimeout = DefaultRenewalTimeout
	}
	lock := make(chan struct{}, 1)
	lock <- struct{}{}
	return &Client{
		AppInfo: config.AppInfo, Session: session, operations: operations,
		transport: config.Transport, online: config.Online, preload: config.Preload,
		emit: config.Emit, httpClient: httpClient, sleep: sleep,
		renewalTimeout: renewalTimeout, expectedUIN: config.ExpectedUIN,
		boundAppInfo: boundAppInfo, persistSession: config.PersistSession,
		onSessionCleared: config.OnSessionCleared, onSessionCommitted: config.OnSessionCommitted, loginMu: lock,
	}, nil
}

// SetExpectedUIN configures the default account guard for clients assembled by
// PCClient. It must be called before starting login operations. Existing
// sessions are validated immediately; fresh UIN-zero sessions are allowed.
func (c *Client) SetExpectedUIN(expectedUIN int64) error {
	if c == nil || c.Session == nil {
		return errors.New("login: client has no session")
	}
	if err := c.Session.ValidateExpectedUIN(expectedUIN); err != nil {
		return err
	}
	c.expectedUIN = expectedUIN
	return nil
}

// ConfigureSessionPersistence installs the pre-QR persistence hook for clients
// assembled by PCClient and optionally validates a previously stored AppInfo
// binding. It must be called before starting login operations.
func (c *Client) ConfigureSessionPersistence(boundAppInfo *common.AppInfo, persist PersistSessionFunc) error {
	if c == nil {
		return errors.New("login: nil client")
	}
	if err := common.ValidateAppInfoBinding(boundAppInfo, c.AppInfo); err != nil {
		return err
	}
	c.boundAppInfo = nil
	if boundAppInfo != nil {
		bound := *boundAppInfo
		c.boundAppInfo = &bound
	}
	c.persistSession = persist
	return nil
}

// SignerIdentity returns a fresh signer-facing account/GUID snapshot using the
// client's expected-UIN default.
func (c *Client) SignerIdentity() (common.SignerIdentity, error) {
	if c == nil || c.Session == nil {
		return common.SignerIdentity{}, errors.New("login: client has no session")
	}
	return c.Session.SignerIdentity(c.expectedUIN)
}

func (c *Client) lock(ctx context.Context) error {
	if ctx == nil {
		return errors.New("login: nil context")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.loginMu:
		return nil
	}
}

func (c *Client) unlock() { c.loginMu <- struct{}{} }

// Acquire enters the same lifecycle mutex used by Login, QRCodeLogin and
// RenewSession. PCClient uses it for direct Online and Offline operations so
// every public login-state transition is serialized with the login state machine.
func (c *Client) Acquire(ctx context.Context) (release func(), err error) {
	if err := c.lock(ctx); err != nil {
		return nil, err
	}
	return c.unlock, nil
}

func (c *Client) publish(value event.Event) {
	if c.emit != nil {
		c.emit(value)
	}
}

func queryInterval(value time.Duration) (time.Duration, error) {
	if value == 0 {
		value = DefaultQueryInterval
	}
	if value < time.Second {
		return 0, ErrInvalidQueryInterval
	}
	return value, nil
}

func oneQRCodeOptions(options []QRCodeOptions) (QRCodeOptions, error) {
	if len(options) > 1 {
		return QRCodeOptions{}, errors.New("login: multiple QR-code option sets")
	}
	result := QRCodeOptions{}
	if len(options) == 1 {
		result = options[0]
	}
	interval, err := queryInterval(result.QueryInterval)
	if err != nil {
		return QRCodeOptions{}, err
	}
	result.QueryInterval = interval
	return result, nil
}

func oneLoginOptions(options []LoginOptions) (LoginOptions, error) {
	if len(options) > 1 {
		return LoginOptions{}, errors.New("login: multiple login option sets")
	}
	result := LoginOptions{}
	if len(options) == 1 {
		result = options[0]
	}
	interval, err := queryInterval(result.QueryInterval)
	if err != nil {
		return LoginOptions{}, err
	}
	result.QueryInterval = interval
	return result, nil
}

func oneRenewOptions(options []RenewOptions) (RenewOptions, error) {
	if len(options) > 1 {
		return RenewOptions{}, errors.New("login: multiple renewal option sets")
	}
	if len(options) == 0 {
		return RenewOptions{}, nil
	}
	return options[0], nil
}

func (c *Client) resolveExpectedUIN(requested int64) (int64, error) {
	if requested < 0 {
		return 0, common.ErrInvalidExpectedUIN
	}
	if requested != 0 && c.expectedUIN != 0 && requested != c.expectedUIN {
		return 0, fmt.Errorf("%w: client=%d, operation=%d", ErrConflictingExpectedUIN, c.expectedUIN, requested)
	}
	if requested != 0 {
		return requested, nil
	}
	return c.expectedUIN, nil
}

func (c *Client) validateSessionAccount(expectedUIN int64) error {
	if expectedUIN == 0 {
		return nil
	}
	return c.Session.ValidateExpectedUIN(expectedUIN)
}

func validateConfirmedAccount(expectedUIN, actualUIN int64) error {
	if expectedUIN != 0 && actualUIN != expectedUIN {
		return &common.AccountMismatchError{Expected: expectedUIN, Actual: actualUIN}
	}
	return nil
}

func (c *Client) persistBeforeQRCode() error {
	if err := common.ValidateAppInfoBinding(c.boundAppInfo, c.AppInfo); err != nil {
		return err
	}
	if c.persistSession == nil {
		return nil
	}
	if err := c.persistSession(SessionSnapshot{AppInfo: c.AppInfo, Session: c.Session.Clone()}); err != nil {
		return fmt.Errorf("login: persist session before QR request: %w", err)
	}
	if c.boundAppInfo == nil {
		bound := c.AppInfo
		c.boundAppInfo = &bound
	}
	return nil
}

func (c *Client) QRCodeLogin(ctx context.Context, options ...QRCodeOptions) error {
	if err := c.lock(ctx); err != nil {
		return err
	}
	defer c.unlock()
	config, err := oneQRCodeOptions(options)
	if err != nil {
		return err
	}
	config.ExpectedUIN, err = c.resolveExpectedUIN(config.ExpectedUIN)
	if err != nil {
		return err
	}
	return c.qrCodeLogin(ctx, config)
}

func (c *Client) qrCodeLogin(ctx context.Context, config QRCodeOptions) error {
	if err := c.validateSessionAccount(config.ExpectedUIN); err != nil {
		return err
	}
	if err := c.persistBeforeQRCode(); err != nil {
		return err
	}
	qrCode, err := c.operations.FetchQRCode(ctx, config.UnusualSig)
	if err != nil {
		return err
	}
	c.Session.QRSig = cloneBytes(qrCode.QRSig)
	c.publish(QRCodeGeneratedEvent{URL: qrCode.QRCodeURL, PNG: qrCode.QRCodePNG})

	for {
		result, err := c.operations.QueryQRCodeState(ctx)
		if err != nil {
			return err
		}
		state := result.State
		c.publish(QRCodeStateQueryEvent{State: state})
		switch state {
		case QRCodeConfirmed:
			// Reject the wrong account before mutating the confirmed identity and,
			// critically, before either PCLogin/UnusualEasyLogin or online.
			if err := validateConfirmedAccount(config.ExpectedUIN, result.UIN); err != nil {
				return err
			}
			c.Session.UIN = result.UIN
			c.Session.TGTGT = cloneBytes(result.TGTGT)
			c.Session.EncryptedA1 = cloneBytes(result.EncryptedA1)
			c.Session.NoPicSig = cloneBytes(result.NoPicSig)
			goto confirmed
		case QRCodeExpired:
			return &QRCodeStateError{State: state, Err: ErrQRCodeExpired}
		case QRCodeCancelled:
			return &QRCodeStateError{State: state, Err: ErrQRCodeCancelled}
		case QRCodeWaitingForConfirmation:
			if _, err := c.queryFace(ctx, qrCode.QRCodeString); err != nil {
				return err
			}
		case QRCodeWaitingForScan:
			// Continue polling.
		default:
			return &QRCodeStateError{State: state, Err: ErrUnknownQRCodeState}
		}
		if err := c.sleep(ctx, config.QueryInterval); err != nil {
			return err
		}
	}

confirmed:
	if config.UnusualSig == nil {
		result, err := c.operations.PCLogin(ctx)
		if err != nil {
			return err
		}
		// Acidify assigns UID before validating and committing the ticket set.
		c.Session.UID = result.UID
		if err := c.Session.UpdateCredentials(result.EncryptedA1, result.A2, result.D2, result.D2Key); err != nil {
			return err
		}
	} else {
		result, err := c.operations.UnusualEasyLogin(ctx)
		if err != nil {
			return err
		}
		switch result.Kind {
		case NTLoginSuccess:
			tickets := result.Tickets
			if err := c.Session.UpdateCredentials(tickets.A1, tickets.A2, tickets.D2, tickets.D2Key); err != nil {
				return err
			}
		case NTLoginFailure:
			return &WtLoginError{
				Code: int32(result.Error.ErrCode), Tag: result.Error.TipsTitle, Msg: result.Error.TipsContent,
			}
		default:
			return fmt.Errorf("%w: %d", ErrInvalidNTLoginResult, result.Kind)
		}
	}
	c.publishSessionUpdated()
	return c.onlineInternal(ctx, config.PreloadContacts)
}

func (c *Client) onlineInternal(ctx context.Context, preloadContacts bool) error {
	if c.online == nil {
		return ErrOnlineNotConfigured
	}
	if err := c.online(ctx); err != nil {
		return err
	}
	return c.completeOnline(ctx, preloadContacts)
}

func (c *Client) completeOnline(ctx context.Context, preloadContacts bool) error {
	if preloadContacts && c.preload != nil {
		return c.preload(ctx)
	}
	return nil
}

func (c *Client) RenewSession(ctx context.Context, options ...RenewOptions) error {
	if err := c.lock(ctx); err != nil {
		return err
	}
	defer c.unlock()
	config, err := oneRenewOptions(options)
	if err != nil {
		return err
	}
	config.ExpectedUIN, err = c.resolveExpectedUIN(config.ExpectedUIN)
	if err != nil {
		return err
	}
	return c.renewSession(ctx, config)
}

func (c *Client) renewSession(ctx context.Context, config RenewOptions) error {
	if err := c.validateSessionAccount(config.ExpectedUIN); err != nil {
		return err
	}
	if len(c.Session.EncryptedA1) == 0 {
		return &SessionRenewalError{Code: -1, Tag: "MissingA1", Msg: "没有可用于续约的 A1，请重新登录"}
	}
	if c.transport == nil {
		return ErrRenewalNotConfigured
	}
	ctxWithTimeout, cancel := context.WithTimeout(ctx, c.renewalTimeout)
	defer cancel()
	prepared := false
	committed := false
	err := c.transport.ReconnectAndAuthenticate(ctxWithTimeout, func(prepareCtx context.Context) error {
		prepared = true
		exchange, err := c.operations.KeyExchange(prepareCtx)
		if err != nil {
			return err
		}
		c.Session.KeySig = cloneBytes(exchange.SessionTicket)
		c.Session.ExchangeKey = cloneBytes(exchange.SessionKey)
		c.Session.UnusualCookies = nil
		result, err := c.operations.EasyLogin(prepareCtx)
		if err != nil {
			return err
		}
		switch result.Kind {
		case NTLoginSuccess:
			// UpdateCredentials and publish are deliberately non-contextual. The
			// transport registers only after this callback returns, preserving
			// Acidify's NonCancellable commit-before-online guarantee.
			tickets := result.Tickets
			if err := c.Session.UpdateCredentials(tickets.A1, tickets.A2, tickets.D2, tickets.D2Key); err != nil {
				return err
			}
			committed = true
			c.publishSessionUpdated()
			return nil
		case NTLoginUnusual:
			return &SessionRenewalError{
				Code: int(NTLoginUnusualDevice), Tag: "UnusualDevice",
				Msg: "续约需要异常设备确认，请重新登录", UnusualSig: cloneBytes(result.UnusualSig),
			}
		case NTLoginFailure:
			return &SessionRenewalError{
				Code: int(int32(result.Error.ErrCode)), Tag: result.Error.TipsTitle, Msg: result.Error.TipsContent,
			}
		default:
			return fmt.Errorf("%w: %d", ErrInvalidNTLoginResult, result.Kind)
		}
	})
	if err != nil {
		return err
	}
	if !prepared || !committed {
		return ErrAuthenticationNotPerformed
	}
	// ReconnectAndAuthenticate has already sent registration and run post-online
	// hooks. Only the remaining completion work belongs here.
	return c.completeOnline(ctx, config.PreloadContacts)
}

func (c *Client) Login(ctx context.Context, options ...LoginOptions) error {
	if err := c.lock(ctx); err != nil {
		return err
	}
	defer c.unlock()
	config, err := oneLoginOptions(options)
	if err != nil {
		return err
	}
	config.ExpectedUIN, err = c.resolveExpectedUIN(config.ExpectedUIN)
	if err != nil {
		return err
	}
	// An existing session must never go online or renew before its account has
	// been checked. This also protects the unusual-device QR fallback below.
	if err := c.validateSessionAccount(config.ExpectedUIN); err != nil {
		return err
	}

	if len(c.Session.A2) != 0 {
		if err := c.onlineInternal(ctx, config.PreloadContacts); err == nil {
			return nil
		} else if cancellation(err) {
			return err
		}
	}

	if len(c.Session.EncryptedA1) != 0 {
		previousA2 := c.Session.A2
		err := c.renewSession(ctx, RenewOptions{PreloadContacts: config.PreloadContacts, ExpectedUIN: config.ExpectedUIN})
		if err == nil {
			return nil
		}
		if cancellation(err) {
			return err
		}
		var renewalError *SessionRenewalError
		if errors.As(err, &renewalError) {
			if renewalError.UnusualSig != nil {
				return c.qrCodeLogin(ctx, QRCodeOptions{
					QueryInterval: config.QueryInterval, PreloadContacts: config.PreloadContacts,
					ExpectedUIN: config.ExpectedUIN, UnusualSig: renewalError.UnusualSig,
				})
			}
		} else if !sameByteSlice(previousA2, c.Session.A2) {
			// Fresh credentials were committed before a later registration or
			// post-online failure. Never discard them by falling back to QR login.
			return err
		}
	}

	c.clearSession()
	return c.qrCodeLogin(ctx, QRCodeOptions{
		QueryInterval: config.QueryInterval, PreloadContacts: config.PreloadContacts,
		ExpectedUIN: config.ExpectedUIN,
	})
}

// ClearKeyMaterial invalidates production login codecs without clearing the
// persistent SessionStore. It is intended for final client shutdown.
func (c *Client) ClearKeyMaterial() {
	if c == nil {
		return
	}
	if operations, ok := c.operations.(interface{ Clear() }); ok {
		operations.Clear()
	}
}

func (c *Client) publishSessionUpdated() {
	if c.onSessionCommitted != nil {
		c.onSessionCommitted()
	}
	c.publish(SessionStoreUpdatedEvent{SessionStore: c.Session})
}

func (c *Client) clearSession() {
	c.Session.Clear()
	if c.onSessionCleared != nil {
		c.onSessionCleared()
	}
}

func sameByteSlice(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	if len(left) == 0 {
		return (left == nil) == (right == nil)
	}
	return &left[0] == &right[0]
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type getFaceResponse struct {
	RetCode        *int32  `json:"retCode"`
	ErrMsg         *string `json:"errMsg"`
	QRSig          *string `json:"qrSig"`
	UIN            *int64  `json:"uin"`
	FaceURL        *string `json:"faceUrl"`
	FaceUpdateTime *int32  `json:"faceUpdateTime"`
}

// UnmarshalJSON mirrors NTLoginGetFaceResponse's required, non-null properties.
// Decoding through an exact-key map avoids encoding/json's case-insensitive
// struct-field fallback while continuing to ignore unknown response properties.
func (r *getFaceResponse) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields == nil {
		return errors.New("login: getFace response must be a JSON object")
	}
	retCode, err := requiredGetFaceField[int32](fields, "retCode")
	if err != nil {
		return err
	}
	errMsg, err := requiredGetFaceField[string](fields, "errMsg")
	if err != nil {
		return err
	}
	qrSig, err := requiredGetFaceField[string](fields, "qrSig")
	if err != nil {
		return err
	}
	uin, err := requiredGetFaceField[int64](fields, "uin")
	if err != nil {
		return err
	}
	faceURL, err := requiredGetFaceField[string](fields, "faceUrl")
	if err != nil {
		return err
	}
	faceUpdateTime, err := requiredGetFaceField[int32](fields, "faceUpdateTime")
	if err != nil {
		return err
	}
	*r = getFaceResponse{
		RetCode: &retCode, ErrMsg: &errMsg, QRSig: &qrSig, UIN: &uin,
		FaceURL: &faceURL, FaceUpdateTime: &faceUpdateTime,
	}
	return nil
}

func requiredGetFaceField[T any](fields map[string]json.RawMessage, name string) (T, error) {
	var zero T
	raw, ok := fields[name]
	if !ok {
		return zero, fmt.Errorf("login: getFace response is missing %q", name)
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return zero, fmt.Errorf("login: getFace response field %q must not be null", name)
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return zero, fmt.Errorf("login: decode getFace response field %q: %w", name, err)
	}
	return value, nil
}

func (c *Client) queryFace(ctx context.Context, qrCodeString string) (int64, error) {
	requestBody, err := json.Marshal(struct {
		AppID          int32  `json:"appid"`
		FaceUpdateTime int32  `json:"faceUpdateTime"`
		QRSig          string `json:"qrsig"`
	}{AppID: c.AppInfo.AppID, FaceUpdateTime: 0, QRSig: qrCodeString})
	if err != nil {
		return 0, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, GetFaceURL, bytes.NewReader(requestBody))
	if err != nil {
		return 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	var decoded getFaceResponse
	decoder := json.NewDecoder(response.Body)
	if err := decoder.Decode(&decoded); err != nil {
		return 0, err
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return 0, err
	}
	if decoded.RetCode == nil || decoded.ErrMsg == nil || decoded.QRSig == nil || decoded.UIN == nil ||
		decoded.FaceURL == nil || decoded.FaceUpdateTime == nil {
		return 0, errors.New("login: incomplete getFace response")
	}
	return *decoded.UIN, nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("login: multiple JSON values in getFace response")
		}
		return err
	}
	return nil
}
