// Package login implements Acidify's PC QR-code login, NTLogin renewal, and
// credential-first login fallback state machine.
package login

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/tlv"
)

const (
	DefaultQueryInterval  = 3 * time.Second
	DefaultRenewalTimeout = 60 * time.Second
	GetFaceURL            = "https://ntlogin.qq.com/qr/getFace"
)

// Public wire results and states retain the protocol/tlv representations. The
// aliases make the login package sufficient for callers implementing Operations.
type (
	QRCodeState            = tlv.QRCodeState
	FetchQRCodeResult      = tlv.FetchQRCodeResult
	QueryQRCodeStateResult = tlv.QueryQRCodeStateResult
	PCLoginResult          = tlv.PCLoginResult
	NTLoginResult          = tlv.NTLoginResult
	NTLoginResultKind      = tlv.NTLoginResultKind
	NTLoginTickets         = tlv.NTLoginTickets
	NTLoginErrorInfo       = tlv.NTLoginErrorInfo
	KeyExchangeResult      = tlv.KeyExchangeResult
	WtLoginError           = tlv.WtLoginError

	QRCodeGeneratedEvent     = event.QRCodeGeneratedEvent
	QRCodeStateQueryEvent    = event.QRCodeStateQueryEvent
	SessionStoreUpdatedEvent = event.SessionStoreUpdatedEvent
	Event                    = event.Event
	AccountMismatchError     = common.AccountMismatchError
	SignerIdentity           = common.SignerIdentity
)

const (
	QRCodeUnknown                = tlv.QRCodeUnknown
	QRCodeConfirmed              = tlv.QRCodeConfirmed
	QRCodeExpired                = tlv.QRCodeExpired
	QRCodeWaitingForScan         = tlv.QRCodeWaitingForScan
	QRCodeWaitingForConfirmation = tlv.QRCodeWaitingForConfirmation
	QRCodeCancelled              = tlv.QRCodeCancelled

	NTLoginSuccess = tlv.NTLoginSuccess
	NTLoginUnusual = tlv.NTLoginUnusual
	NTLoginFailure = tlv.NTLoginFailure

	NTLoginUnusualDevice = tlv.NTLoginUnusualDevice
)

var (
	ErrInvalidQueryInterval       = errors.New("查询间隔不能小于 1000 毫秒")
	ErrQRCodeExpired              = errors.New("二维码已过期")
	ErrQRCodeCancelled            = errors.New("用户取消了登录")
	ErrUnknownQRCodeState         = errors.New("未知的二维码状态")
	ErrOnlineNotConfigured        = errors.New("login: online operation is not configured")
	ErrRenewalNotConfigured       = errors.New("login: renewal transport is not configured")
	ErrAuthenticationNotPerformed = errors.New("login: transport completed without performing NTLogin authentication")
	ErrInvalidNTLoginResult       = errors.New("login: invalid NTLogin result kind")
	ErrConflictingExpectedUIN     = errors.New("login: per-login expected UIN conflicts with the client default")

	ErrInvalidExpectedUIN = common.ErrInvalidExpectedUIN
	ErrAccountMismatch    = common.ErrAccountMismatch
	ErrProfileMismatch    = common.ErrAppInfoProfileMismatch
)

// QRCodeStateError is a terminal QR-code polling result. Waiting-for-scan and
// waiting-for-confirmation are events, not errors.
type QRCodeStateError struct {
	State QRCodeState
	Err   error
}

func (e *QRCodeStateError) Error() string {
	if e == nil || e.Err == nil {
		return ErrUnknownQRCodeState.Error()
	}
	return e.Err.Error()
}

func (e *QRCodeStateError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// SessionRenewalError distinguishes server-side A1 rejection from transport,
// encoding, and cryptography failures. UnusualSig is non-nil only when the
// server supplied an unusual-device signature usable by QRCodeLogin.
type SessionRenewalError struct {
	Code       int
	Tag        string
	Msg        string
	UnusualSig []byte
}

func (e *SessionRenewalError) Error() string {
	return fmt.Sprintf("Session renewal failed with code=%d (%s: %s)", e.Code, e.Tag, e.Msg)
}

// SessionRenewalException is the Acidify-named alias.
type SessionRenewalException = SessionRenewalError

// Operations is the service boundary used by the login state machine.
// Services is the production implementation; tests and embedders may supply a
// fake without replacing any production cryptography.
type Operations interface {
	FetchQRCode(context.Context, []byte) (FetchQRCodeResult, error)
	QueryQRCodeState(context.Context) (QueryQRCodeStateResult, error)
	PCLogin(context.Context) (PCLoginResult, error)
	EasyLogin(context.Context) (NTLoginResult, error)
	UnusualEasyLogin(context.Context) (NTLoginResult, error)
	KeyExchange(context.Context) (KeyExchangeResult, error)
}

// ReconnectAuthenticator is implemented by system.Transport. A successful
// return means prepare succeeded and the transport completed registration and
// its post-online hooks on the replacement connection.
type ReconnectAuthenticator interface {
	ReconnectAndAuthenticate(context.Context, func(context.Context) error) error
}

type (
	OnlineFunc   func(context.Context) error
	PreloadFunc  func(context.Context) error
	EventHandler func(event.Event)
	SleepFunc    func(context.Context, time.Duration) error
)

// SessionSnapshot is a consistent, private snapshot for session persistence.
// AppInfo is separate from Session so persisting the binding does not add fields
// to the Kotlin-compatible SessionStore JSON. Implementations normally write
// AppInfo to a sidecar or to their own account metadata.
type SessionSnapshot struct {
	AppInfo common.AppInfo
	Session *common.SessionStore
}

// PersistSessionFunc synchronously persists a session and its protocol identity.
// It is called before every QR-code request, including unusual-device QR flows,
// so a cancelled first login cannot regenerate its GUID/device on restart.
type PersistSessionFunc func(SessionSnapshot) error

// Config assembles a login Client. Operations may be supplied directly;
// otherwise Dispatcher is used to construct the real protocol services.
type Config struct {
	AppInfo    common.AppInfo
	Session    *common.SessionStore
	Dispatcher *service.Dispatcher
	Operations Operations
	Transport  ReconnectAuthenticator
	Online     OnlineFunc
	Preload    PreloadFunc
	Emit       EventHandler
	HTTPClient *http.Client
	// OnSessionCleared runs after Login clears rejected credentials and before
	// QR login starts. PCClient uses it to invalidate independent Web ticket
	// caches without coupling the login state machine to a ticket manager.
	OnSessionCleared func()
	// OnSessionCommitted runs after replacement credentials are committed and
	// before SessionStoreUpdatedEvent or online/postOnline. It closes the window
	// in which authentication-time Web requests could retain older cached keys.
	OnSessionCommitted func()

	// ExpectedUIN validates existing sessions and the account returned by QR
	// confirmation. Zero preserves the legacy unrestricted behavior.
	ExpectedUIN int64
	// BoundAppInfo is loaded from persistence outside SessionStore JSON. A
	// mismatch is rejected before any network operation.
	BoundAppInfo *common.AppInfo
	// PersistSession stores fresh device identity before QR requests. It should
	// persist both Session and AppInfo from the supplied snapshot.
	PersistSession PersistSessionFunc

	RenewalTimeout time.Duration
	// Sleep is primarily useful for deterministic polling tests. Query-interval
	// validation still applies when it is replaced.
	Sleep SleepFunc
}

type QRCodeOptions struct {
	QueryInterval   time.Duration
	PreloadContacts bool
	// ExpectedUIN overrides the unset client default for this operation. It must
	// not conflict with a nonzero default configured on Client.
	ExpectedUIN int64
	// UnusualSig preserves Acidify's nil-versus-non-nil branch: nil performs
	// WtLogin PCLogin; non-nil (including empty) performs UnusualEasyLogin.
	UnusualSig []byte
}

type LoginOptions struct {
	QueryInterval   time.Duration
	PreloadContacts bool
	ExpectedUIN     int64
}

type RenewOptions struct {
	PreloadContacts bool
	ExpectedUIN     int64
}

func cloneBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	cloned := make([]byte, len(value))
	copy(cloned, value)
	return cloned
}

func cancellation(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
