package service

import (
	"context"
	"errors"
	"time"

	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

const DefaultTimeout = 10 * time.Second

// SigningFailurePolicy determines whether a signing failure may be downgraded
// to an unsigned request.
type SigningFailurePolicy uint8

const (
	// SigningFailClosed aborts the operation before SendPacket on every signing
	// failure. It is the default for newly constructed dispatchers.
	SigningFailClosed SigningFailurePolicy = iota
	// AllowUnsignedCompatibility preserves Acidify's legacy Call behavior:
	// non-critical signing failures are observed and the request is sent without
	// secure information. UrlSignException remains fatal for critical commands.
	AllowUnsignedCompatibility
)

var (
	// ErrSignProviderRequired reports that an operation has no signing provider.
	// A non-nil signer returning (nil, nil) is different: that is an explicit
	// unsigned-by-policy decision and is allowed in either mode.
	ErrSignProviderRequired = errors.New("service: signing provider is required")
	// ErrEmptySignature reports a provider result with no signature bytes.
	ErrEmptySignature = errors.New("service: signing provider returned an empty signature")
	// ErrMalformedSecureInfo reports secure information that does not contain
	// the byte fields required by the SSO secure-info schema.
	ErrMalformedSecureInfo = errors.New("service: signing provider returned malformed secure information")
)

// PacketSender is the only transport capability required by the dispatcher.
// system.Transport satisfies it directly, while tests can use an in-memory fake.
type PacketSender interface {
	SendPacket(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, error)
}

// SignFunc obtains optional SSO secure information for the exact command,
// sequence and serialized body that will be sent.
type SignFunc func(context.Context, string, int32, []byte) (wire.Message, error)

// SignErrorHandler observes signing errors that policy allows the dispatcher
// to ignore. It can be used for logging without coupling this package to one.
type SignErrorHandler func(command string, sequence int32, err error)

// Dispatcher owns sequence allocation, signing policy and packet transport.
type Dispatcher struct {
	sender        PacketSender
	signer        SignFunc
	sequences     *SequenceAllocator
	timeout       time.Duration
	signingPolicy SigningFailurePolicy
	onSignError   SignErrorHandler
}

// DispatcherOption customizes a Dispatcher without exposing transport details.
type DispatcherOption func(*Dispatcher)

// WithSequenceAllocator installs a specific allocator, normally for deterministic
// tests or to share sequence allocation with another client component.
func WithSequenceAllocator(allocator *SequenceAllocator) DispatcherOption {
	return func(dispatcher *Dispatcher) {
		if allocator != nil {
			dispatcher.sequences = allocator
		}
	}
}

// WithTimeout changes the default total request timeout. Call and CallService
// can override it for one invocation.
func WithTimeout(timeout time.Duration) DispatcherOption {
	return func(dispatcher *Dispatcher) {
		dispatcher.timeout = timeout
	}
}

// WithSigningFailurePolicy selects the signing failure policy. Unknown values
// fail closed when the dispatcher is used.
func WithSigningFailurePolicy(policy SigningFailurePolicy) DispatcherOption {
	return func(dispatcher *Dispatcher) {
		dispatcher.signingPolicy = policy
	}
}

// WithAllowUnsignedCompatibility explicitly restores Acidify's legacy unsigned
// fallback for Call and CallService. Raw SendPacket also accepts a missing
// provider in this mode, while actual raw signing failures remain fatal as they
// were upstream. Prefer SigningFailClosed for live clients.
func WithAllowUnsignedCompatibility() DispatcherOption {
	return WithSigningFailurePolicy(AllowUnsignedCompatibility)
}

// WithSignErrorHandler installs a callback for ignored signing failures.
func WithSignErrorHandler(handler SignErrorHandler) DispatcherOption {
	return func(dispatcher *Dispatcher) {
		dispatcher.onSignError = handler
	}
}

// NewDispatcher constructs a dispatcher with a random Acidify sequence start,
// a ten-second total request timeout and fail-closed signing. A nil signer is a
// missing provider and therefore an error; use a non-nil signer that returns
// (nil, nil) for an explicit unsigned-by-policy decision.
func NewDispatcher(sender PacketSender, signer SignFunc, options ...DispatcherOption) *Dispatcher {
	dispatcher := &Dispatcher{
		sender:    sender,
		signer:    signer,
		sequences: NewRandomSequenceAllocator(),
		timeout:   DefaultTimeout,
	}
	for _, option := range options {
		if option != nil {
			option(dispatcher)
		}
	}
	return dispatcher
}

var criticalCommands = map[string]struct{}{
	"wtlogin.trans_emp":    {},
	"wtlogin.login":        {},
	"MessageSvc.PbSendMsg": {},
}

// IsCriticalCommand reports whether an expected URL signing failure must abort
// even under AllowUnsignedCompatibility rather than falling back to an
// unsigned request. SigningFailClosed does not use this distinction.
func IsCriticalCommand(command string) bool {
	_, critical := criticalCommands[command]
	return critical
}

// Call builds, signs and sends svc, validates the SSO result and parses its
// response. It is package-level because Go methods cannot introduce type
// parameters. An optional timeout overrides the dispatcher default.
func Call[T, R any](ctx context.Context, dispatcher *Dispatcher, svc Service[T, R], payload T, timeout ...time.Duration) (R, error) {
	var zero R
	if dispatcher == nil {
		return zero, errors.New("service: nil dispatcher")
	}
	if dispatcher.sender == nil {
		return zero, errors.New("service: nil packet sender")
	}
	if dispatcher.sequences == nil {
		return zero, errors.New("service: nil sequence allocator")
	}
	if svc == nil {
		return zero, errors.New("service: nil service")
	}
	if ctx == nil {
		return zero, errors.New("service: nil context")
	}
	if len(timeout) > 1 {
		return zero, errors.New("service: multiple request timeouts")
	}

	sequence := dispatcher.sequences.Next()
	body, err := svc.Build(payload)
	if err != nil {
		return zero, err
	}
	responseBody, err := dispatcher.send(ctx, svc.Command(), svc.Metadata(), sequence, body, timeout...)
	if err != nil {
		return zero, err
	}
	return svc.Parse(responseBody)
}

// CallService is the Acidify-named equivalent of Call.
func CallService[T, R any](ctx context.Context, dispatcher *Dispatcher, svc Service[T, R], payload T, timeout ...time.Duration) (R, error) {
	return Call(ctx, dispatcher, svc, payload, timeout...)
}

// CallNoInput invokes a service with the NoInput marker.
func CallNoInput[R any](ctx context.Context, dispatcher *Dispatcher, svc Service[NoInput, R], timeout ...time.Duration) (R, error) {
	return Call(ctx, dispatcher, svc, NoInput{}, timeout...)
}

// CallNoOutput invokes an acknowledgement-only service and discards its marker.
func CallNoOutput[T any](ctx context.Context, dispatcher *Dispatcher, svc Service[T, NoOutput], payload T, timeout ...time.Duration) error {
	_, err := Call(ctx, dispatcher, svc, payload, timeout...)
	return err
}

func (d *Dispatcher) send(ctx context.Context, command string, metadata Metadata, sequence int32, body []byte, timeout ...time.Duration) ([]byte, error) {
	requestTimeout := d.timeout
	if len(timeout) == 1 {
		requestTimeout = timeout[0]
	}
	if requestTimeout <= 0 {
		return nil, errors.New("service: non-positive request timeout")
	}

	requestCtx, cancel := contextWithRequestTimeout(ctx, requestTimeout)
	defer cancel()
	secureInfo, err := d.secureInfoForCall(requestCtx, command, sequence, body)
	if err != nil {
		return nil, err
	}
	if err := requestCtx.Err(); err != nil {
		return nil, err
	}

	response, err := d.sender.SendPacket(requestCtx, system.PacketRequest{
		Command:            command,
		Sequence:           sequence,
		Payload:            body,
		SsoReservedMsgType: metadata.SsoReservedMsgType,
		RequestType:        metadata.RequestType,
		EncryptType:        metadata.EncryptType,
		SsoSecureInfo:      secureInfo,
	}, requestTimeout)
	if err != nil {
		return nil, err
	}
	if response.RetCode != 0 {
		extra := ""
		if response.Extra != nil {
			extra = *response.Extra
		}
		return nil, &ServiceException{Cmd: command, RetCode: response.RetCode, Extra: extra}
	}
	return response.Response, nil
}

func contextWithRequestTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= timeout {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}

func (d *Dispatcher) sign(ctx context.Context, command string, sequence int32, body []byte) (wire.Message, error) {
	if d.signer == nil {
		return nil, ErrSignProviderRequired
	}
	secureInfo, err := d.signer(ctx, command, sequence, body)
	if err != nil || secureInfo == nil {
		return secureInfo, err
	}
	if err := validateSecureInfo(secureInfo); err != nil {
		return nil, err
	}
	return secureInfo, nil
}

func (d *Dispatcher) secureInfoForCall(ctx context.Context, command string, sequence int32, body []byte) (wire.Message, error) {
	secureInfo, err := d.sign(ctx, command, sequence, body)
	if err == nil {
		return secureInfo, nil
	}
	var noUnsigned interface{ NoUnsignedFallback() bool }
	if errors.As(err, &noUnsigned) && noUnsigned.NoUnsignedFallback() {
		return nil, err
	}
	if d.signingPolicy != AllowUnsignedCompatibility {
		return nil, err
	}
	var urlSignError *UrlSignException
	if IsCriticalCommand(command) && errors.As(err, &urlSignError) {
		return nil, err
	}
	if d.onSignError != nil {
		d.onSignError(command, sequence, err)
	}
	return nil, nil
}

func validateSecureInfo(secureInfo wire.Message) error {
	signValue, ok := secureInfo["sign"]
	if !ok {
		return ErrMalformedSecureInfo
	}
	signature, ok := signValue.([]byte)
	if !ok {
		return ErrMalformedSecureInfo
	}
	if len(signature) == 0 {
		return ErrEmptySignature
	}
	for _, name := range []string{"token", "extra"} {
		value, ok := secureInfo[name]
		if !ok {
			return ErrMalformedSecureInfo
		}
		if _, ok := value.([]byte); !ok {
			return ErrMalformedSecureInfo
		}
	}
	return nil
}
