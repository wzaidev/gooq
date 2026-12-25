package client

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"time"

	loginservice "github.com/wzaidev/gooq/client/login"
	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/protocol/system"
)

const (
	DefaultSessionMaintenanceInterval             = 2 * time.Hour
	DefaultSessionMaintenanceMinInterval          = time.Minute
	DefaultSessionMaintenanceJitter               = 10 * time.Minute
	DefaultSessionMaintenanceDrainTimeout         = 30 * time.Second
	DefaultSessionMaintenanceRenewalTimeout       = 90 * time.Second
	DefaultSessionMaintenanceVerificationInterval = 5 * time.Second
	DefaultSessionMaintenanceVerificationTimeout  = 3 * time.Minute
	sessionMaintenanceAllowedCredentialClockSkew  = 5 * time.Minute
)

const (
	SessionRenewingCode                  = "SESSION_RENEWING"
	SessionRenewalDrainTimeoutCode       = "SESSION_RENEWAL_DRAIN_TIMEOUT"
	SessionRenewalTimeoutCode            = "SESSION_RENEWAL_TIMEOUT"
	SessionRenewalNoFreshTicketCode      = "SESSION_RENEWAL_NO_FRESH_TICKET"
	SessionRenewalFailedCode             = "SESSION_RENEWAL_FAILED"
	SessionClockInvalidCode              = "SESSION_CLOCK_INVALID"
	SessionVerificationRequiredCode      = "VERIFICATION_REQUIRED"
	SessionVerificationUnansweredCode    = "SESSION_VERIFICATION_UNANSWERED"
	SessionVerificationCancelledCode     = "SESSION_VERIFICATION_CANCELLED"
	SessionVerificationFailedCode        = "SESSION_VERIFICATION_FAILED"
	SessionVerificationNoFreshTicketCode = "SESSION_VERIFICATION_NO_FRESH_TICKET"
	SessionMaintenanceStoppedCode        = "SESSION_MAINTENANCE_STOPPED"
	SessionLoginIdentityInvalidCode      = "LOGIN_IDENTITY_INVALID"
)

// SessionMaintenanceError is a machine-readable local maintenance failure.
// Code is stable across wrapped protocol and context errors.
type SessionMaintenanceError struct {
	Code    string
	Message string
	Err     error
}

func (e *SessionMaintenanceError) Error() string {
	if e == nil {
		return "session maintenance error"
	}
	message := e.Message
	if message == "" {
		message = "session maintenance failed"
	}
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, message, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Code, message)
}

func (e *SessionMaintenanceError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func (e *SessionMaintenanceError) Is(target error) bool {
	other, ok := target.(*SessionMaintenanceError)
	return ok && e != nil && other != nil && other.Code != "" && e.Code == other.Code
}

var (
	ErrSessionRenewing = &SessionMaintenanceError{
		Code: SessionRenewingCode, Message: "session renewal is in progress; request was not sent",
	}
	ErrSessionVerificationRequired = &SessionMaintenanceError{
		Code: SessionVerificationRequiredCode, Message: "an unusual-device QR confirmation is pending; request was not sent",
	}
	ErrSessionMaintenanceStopped = &SessionMaintenanceError{
		Code: SessionMaintenanceStoppedCode, Message: "session maintenance stopped before credentials were validated",
	}
	ErrSessionMaintenanceDisabled = errors.New("client: session maintenance is disabled")
)

// SessionMaintenanceOptions controls the opt-in credential renewal scheduler.
// Jitter is subtracted from Interval, never added, and is capped at half the
// interval. MinInterval is the final lower bound on that computed delay.
type SessionMaintenanceOptions struct {
	Enabled      bool
	Interval     time.Duration
	MinInterval  time.Duration
	Jitter       time.Duration
	DrainTimeout time.Duration
	// RenewalTimeout bounds the coordinator's RenewSession call. PCOptions' older
	// RenewalTimeout still independently bounds LoginClient's transport renewal.
	RenewalTimeout time.Duration

	VerificationQueryInterval time.Duration
	VerificationTimeout       time.Duration

	// Random returns a value in [0, 1), like math/rand.Float64. It is primarily
	// useful for deterministic schedules and tests; nil uses math/rand.Float64.
	Random func() float64
}

// SessionMaintenancePhase describes the scheduler, not the transport itself.
type SessionMaintenancePhase string

const (
	SessionMaintenanceDisabled             SessionMaintenancePhase = "disabled"
	SessionMaintenanceUnavailable          SessionMaintenancePhase = "unavailable"
	SessionMaintenanceScheduled            SessionMaintenancePhase = "scheduled"
	SessionMaintenanceDraining             SessionMaintenancePhase = "draining"
	SessionMaintenanceRenewing             SessionMaintenancePhase = "renewing"
	SessionMaintenanceAwaitingVerification SessionMaintenancePhase = "awaiting_user"
	SessionMaintenanceFailed               SessionMaintenancePhase = "failed"
	SessionMaintenanceStopped              SessionMaintenancePhase = "stopped"
)

// SessionMaintenanceStatus is a point-in-time copy. A failed coordinator stays
// failed and does not schedule another renewal or QR flow until explicitly
// restarted through a successful public login lifecycle call or Start.
type SessionMaintenanceStatus struct {
	Enabled              bool
	Phase                SessionMaintenancePhase
	Busy                 bool
	Successes            uint64
	NextAt               *time.Time
	LastAttemptAt        *time.Time
	LastSuccessAt        *time.Time
	VerificationDeadline *time.Time
	LastError            error
}

type sessionMaintenanceTimer interface {
	Stop() bool
}

type sessionMaintenanceClock interface {
	Now() time.Time
	AfterFunc(time.Duration, func()) sessionMaintenanceTimer
}

type realSessionMaintenanceClock struct{}

func (realSessionMaintenanceClock) Now() time.Time { return time.Now() }
func (realSessionMaintenanceClock) AfterFunc(delay time.Duration, fn func()) sessionMaintenanceTimer {
	return time.AfterFunc(delay, fn)
}

type sessionMaintenanceContextKey struct{}

func withSessionMaintenanceBypass(ctx context.Context) context.Context {
	if ctx == nil {
		return nil
	}
	return context.WithValue(ctx, sessionMaintenanceContextKey{}, true)
}

func sessionMaintenanceBypassed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	bypass, _ := ctx.Value(sessionMaintenanceContextKey{}).(bool)
	return bypass
}

type sessionOperationGateState uint8

const (
	sessionOperationGateOpen sessionOperationGateState = iota
	sessionOperationGateRenewing
	sessionOperationGateVerifying
	sessionOperationGateFailed
)

// sessionOperationGate closes admission before waiting for active sends. The
// idle channel is closed exactly when the last admitted operation returns.
type sessionOperationGate struct {
	mu      sync.Mutex
	state   sessionOperationGateState
	failure error
	active  int
	idle    chan struct{}
}

func newSessionOperationGate() sessionOperationGate {
	idle := make(chan struct{})
	close(idle)
	return sessionOperationGate{idle: idle}
}

func (g *sessionOperationGate) enter(ctx context.Context) (func(), error) {
	if sessionMaintenanceBypassed(ctx) {
		return func() {}, nil
	}
	g.mu.Lock()
	if err := g.blockedErrorLocked(); err != nil {
		g.mu.Unlock()
		return nil, err
	}
	if g.active == 0 {
		g.idle = make(chan struct{})
	}
	g.active++
	g.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			g.active--
			if g.active == 0 {
				close(g.idle)
			}
			g.mu.Unlock()
		})
	}, nil
}

func (g *sessionOperationGate) check(ctx context.Context) error {
	if sessionMaintenanceBypassed(ctx) {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.blockedErrorLocked()
}

func (g *sessionOperationGate) blockedErrorLocked() error {
	switch g.state {
	case sessionOperationGateRenewing:
		return ErrSessionRenewing
	case sessionOperationGateVerifying:
		return ErrSessionVerificationRequired
	case sessionOperationGateFailed:
		if g.failure != nil {
			return g.failure
		}
		return ErrSessionMaintenanceStopped
	default:
		return nil
	}
}

func (g *sessionOperationGate) pause(state sessionOperationGateState) <-chan struct{} {
	g.mu.Lock()
	g.state = state
	g.failure = nil
	idle := g.idle
	g.mu.Unlock()
	return idle
}

func (g *sessionOperationGate) resume() {
	g.mu.Lock()
	g.state = sessionOperationGateOpen
	g.failure = nil
	g.mu.Unlock()
}

func (g *sessionOperationGate) fail(err error) {
	g.mu.Lock()
	g.state = sessionOperationGateFailed
	g.failure = err
	g.mu.Unlock()
}

func (g *sessionOperationGate) needsValidation() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.state == sessionOperationGateFailed
}

func normalizeSessionMaintenanceOptions(options SessionMaintenanceOptions) (SessionMaintenanceOptions, error) {
	if options.Interval < 0 || options.MinInterval < 0 || options.Jitter < 0 ||
		options.DrainTimeout < 0 || options.RenewalTimeout < 0 ||
		options.VerificationQueryInterval < 0 || options.VerificationTimeout < 0 {
		return SessionMaintenanceOptions{}, errors.New("client: session maintenance durations must not be negative")
	}
	if options.Interval == 0 {
		options.Interval = DefaultSessionMaintenanceInterval
	}
	if options.MinInterval == 0 {
		options.MinInterval = DefaultSessionMaintenanceMinInterval
	}
	if options.Jitter == 0 {
		options.Jitter = DefaultSessionMaintenanceJitter
	}
	if options.DrainTimeout == 0 {
		options.DrainTimeout = DefaultSessionMaintenanceDrainTimeout
	}
	if options.RenewalTimeout == 0 {
		options.RenewalTimeout = DefaultSessionMaintenanceRenewalTimeout
	}
	if options.VerificationQueryInterval == 0 {
		options.VerificationQueryInterval = DefaultSessionMaintenanceVerificationInterval
	}
	if options.VerificationTimeout == 0 {
		options.VerificationTimeout = DefaultSessionMaintenanceVerificationTimeout
	}
	if options.MinInterval > options.Interval {
		return SessionMaintenanceOptions{}, errors.New("client: session maintenance MinInterval must not exceed Interval")
	}
	if options.VerificationQueryInterval < time.Second {
		return SessionMaintenanceOptions{}, fmt.Errorf("client: session maintenance verification query interval: %w", loginservice.ErrInvalidQueryInterval)
	}
	if options.Random == nil {
		options.Random = rand.Float64
	}
	return options, nil
}

type sessionMaintenance struct {
	client    *PCClient
	options   SessionMaintenanceOptions
	clock     sessionMaintenanceClock
	onFailure func(error)
	gate      sessionOperationGate

	// These two boundaries exist so coordinator tests can use a fake clock
	// without replacing any protocol code. Production always calls LoginClient.
	renew  func(context.Context) error
	verify func(context.Context, []byte, time.Duration) error

	mu                   sync.Mutex
	generation           uint64
	active               bool
	busy                 bool
	phase                SessionMaintenancePhase
	ctx                  context.Context
	cancel               context.CancelCauseFunc
	timer                sessionMaintenanceTimer
	nextAt               *time.Time
	lastAttemptAt        *time.Time
	lastSuccessAt        *time.Time
	verificationDeadline *time.Time
	successes            uint64
	lastError            error
}

func newSessionMaintenance(client *PCClient, options SessionMaintenanceOptions, onFailure func(error)) (*sessionMaintenance, error) {
	normalized, err := normalizeSessionMaintenanceOptions(options)
	if err != nil {
		return nil, err
	}
	m := &sessionMaintenance{
		client: client, options: normalized, clock: realSessionMaintenanceClock{},
		onFailure: onFailure, gate: newSessionOperationGate(), phase: SessionMaintenanceStopped,
	}
	m.renew = func(ctx context.Context) error {
		if client.LoginClient == nil {
			return errors.New("client: login client is not initialized")
		}
		return client.LoginClient.RenewSession(ctx)
	}
	m.verify = func(ctx context.Context, unusualSig []byte, queryInterval time.Duration) error {
		if client.LoginClient == nil {
			return errors.New("client: login client is not initialized")
		}
		return client.LoginClient.QRCodeLogin(ctx, loginservice.QRCodeOptions{
			QueryInterval: queryInterval, UnusualSig: unusualSig,
		})
	}
	return m, nil
}

func (c *PCClient) maintenanceBypass(ctx context.Context) context.Context {
	return withSessionMaintenanceBypass(ctx)
}

// StartSessionMaintenance explicitly starts or restarts the opt-in scheduler.
// Calls made while a renewal is already active are idempotent.
func (c *PCClient) StartSessionMaintenance() error {
	if c == nil || c.maintenance == nil {
		return ErrSessionMaintenanceDisabled
	}
	return c.maintenance.start()
}

// StopSessionMaintenance cancels timers and any in-flight login/QR context. If
// credentials were already being replaced, business admission remains failed
// closed; an explicit successful lifecycle operation or Start is required to
// resume rather than silently resuming on an unverified connection.
func (c *PCClient) StopSessionMaintenance() {
	if c == nil || c.maintenance == nil {
		return
	}
	c.maintenance.stop()
}

func (c *PCClient) SessionMaintenanceStatus() SessionMaintenanceStatus {
	if c == nil || c.maintenance == nil {
		return SessionMaintenanceStatus{Phase: SessionMaintenanceDisabled}
	}
	return c.maintenance.status()
}

func (c *PCClient) finishLoginLifecycle(err error) error {
	if err != nil || c.maintenance == nil {
		return err
	}
	return c.maintenance.start()
}

func (m *sessionMaintenance) start() error {
	if err := m.client.forcedOfflineError(); err != nil {
		return err
	}
	m.mu.Lock()
	if m.active && m.busy {
		m.mu.Unlock()
		return nil
	}
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	if m.cancel != nil {
		m.cancel(ErrSessionMaintenanceStopped)
	}
	m.generation++
	generation := m.generation
	m.ctx, m.cancel = context.WithCancelCause(withSessionMaintenanceBypass(context.Background()))
	m.active = true
	m.busy = false
	m.phase = SessionMaintenanceScheduled
	m.nextAt = nil
	m.verificationDeadline = nil
	m.lastError = nil
	requiresValidation := m.gate.needsValidation()
	if requiresValidation {
		// A restart is not proof that a previous challenge succeeded. Keep the
		// old failure boundary until this run has validated identity and tickets.
		m.gate.pause(sessionOperationGateRenewing)
	} else {
		m.gate.resume()
	}

	next, available, err := m.computeNext(m.client.Session.Clone(), m.clock.Now())
	if err != nil {
		m.failLocked(err)
		callback := m.onFailure
		m.mu.Unlock()
		notifySessionMaintenanceFailure(callback, err)
		return err
	}
	if !available {
		if requiresValidation {
			err := &SessionMaintenanceError{
				Code: SessionRenewalNoFreshTicketCode, Message: "restart has no credentials available for validation",
			}
			m.failLocked(err)
			callback := m.onFailure
			m.mu.Unlock()
			notifySessionMaintenanceFailure(callback, err)
			return err
		}
		m.active = false
		m.phase = SessionMaintenanceUnavailable
		m.cancel(ErrSessionMaintenanceStopped)
		m.mu.Unlock()
		return nil
	}
	if requiresValidation {
		next = m.clock.Now()
	}
	m.scheduleAtLocked(generation, next)
	m.mu.Unlock()
	return nil
}

func (m *sessionMaintenance) stop() {
	m.mu.Lock()
	wasBusy := m.busy
	failure := error(nil)
	if m.phase == SessionMaintenanceFailed {
		failure = m.lastError
	}
	m.generation++
	m.active = false
	m.busy = false
	m.phase = SessionMaintenanceStopped
	m.nextAt = nil
	m.verificationDeadline = nil
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	if m.cancel != nil {
		m.cancel(ErrSessionMaintenanceStopped)
	}
	switch {
	case failure != nil:
		m.gate.fail(failure)
	case wasBusy:
		m.gate.fail(ErrSessionMaintenanceStopped)
	default:
		m.gate.resume()
	}
	m.mu.Unlock()
}

func (m *sessionMaintenance) status() SessionMaintenanceStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return SessionMaintenanceStatus{
		Enabled: true, Phase: m.phase, Busy: m.busy, Successes: m.successes,
		NextAt: cloneMaintenanceTime(m.nextAt), LastAttemptAt: cloneMaintenanceTime(m.lastAttemptAt),
		LastSuccessAt:        cloneMaintenanceTime(m.lastSuccessAt),
		VerificationDeadline: cloneMaintenanceTime(m.verificationDeadline), LastError: m.lastError,
	}
}

func cloneMaintenanceTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

func (m *sessionMaintenance) nextDelay() time.Duration {
	base := m.options.Interval
	jitterBound := m.options.Jitter
	if half := base / 2; jitterBound > half {
		jitterBound = half
	}
	early := time.Duration(0)
	if jitterBound > 0 {
		random := m.options.Random()
		// A bad custom source must never move a renewal later or turn the delay
		// negative. Treat it as zero jitter rather than panicking in a timer.
		if random > 0 && random < 1 {
			early = time.Duration(random * float64(jitterBound))
		}
	}
	delay := base - early
	if delay < m.options.MinInterval {
		delay = m.options.MinInterval
	}
	return delay
}

func (m *sessionMaintenance) computeNext(session *common.SessionStore, now time.Time) (time.Time, bool, error) {
	if session == nil || len(session.EncryptedA1) == 0 {
		return time.Time{}, false, nil
	}
	if session.CredentialsUpdatedAtEpochSeconds == nil {
		// Legacy stores have no issue time. Renew once now, then use the fresh
		// timestamp rather than treating process startup as a new ticket.
		return now, true, nil
	}
	issued := *session.CredentialsUpdatedAtEpochSeconds
	if issued < 0 || issued > now.Unix()+int64(sessionMaintenanceAllowedCredentialClockSkew/time.Second) {
		return time.Time{}, false, &SessionMaintenanceError{
			Code: SessionClockInvalidCode, Message: "credential issue time is invalid",
		}
	}
	return time.Unix(issued, 0).Add(m.nextDelay()), true, nil
}

func (m *sessionMaintenance) scheduleAtLocked(generation uint64, next time.Time) {
	m.phase = SessionMaintenanceScheduled
	m.nextAt = cloneMaintenanceTime(&next)
	delay := next.Sub(m.clock.Now())
	if delay < 0 {
		delay = 0
	}
	m.timer = m.clock.AfterFunc(delay, func() {
		go m.run(generation)
	})
}

func (m *sessionMaintenance) current(generation uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active && m.generation == generation
}

func (m *sessionMaintenance) run(generation uint64) {
	m.mu.Lock()
	if !m.active || m.busy || m.generation != generation {
		m.mu.Unlock()
		return
	}
	m.busy = true
	m.phase = SessionMaintenanceDraining
	m.nextAt = nil
	now := m.clock.Now()
	m.lastAttemptAt = cloneMaintenanceTime(&now)
	ctx := m.ctx
	idle := m.gate.pause(sessionOperationGateRenewing)
	m.mu.Unlock()

	err := m.waitForDrain(ctx, idle)
	if err == nil && m.current(generation) {
		before := m.client.Session.Clone()
		if !m.changePhase(generation, SessionMaintenanceRenewing) {
			return
		}
		err = m.callWithDeadline(ctx, m.options.RenewalTimeout, SessionRenewalTimeoutCode, m.renew)
		verifying := false
		if err != nil {
			var renewalError *loginservice.SessionRenewalError
			if errors.As(err, &renewalError) && len(renewalError.UnusualSig) > 0 && m.current(generation) {
				verifying = true
				if !m.beginVerification(generation) {
					return
				}
				unusualSig := append([]byte(nil), renewalError.UnusualSig...)
				err = m.callWithDeadline(ctx, m.options.VerificationTimeout, SessionVerificationUnansweredCode,
					func(callCtx context.Context) error {
						return m.verify(callCtx, unusualSig, m.options.VerificationQueryInterval)
					})
			}
		}
		if err == nil {
			m.succeed(generation, before, verifying)
			return
		}
		if verifying {
			err = classifyVerificationError(err)
		} else {
			err = classifyRenewalError(err)
		}
	}
	if err == nil || !m.current(generation) {
		return
	}
	if errors.Is(err, system.ErrForcedOffline) || m.client.forcedOfflineError() != nil {
		m.stop()
		return
	}
	m.fail(generation, err)
}

func (m *sessionMaintenance) changePhase(generation uint64, phase SessionMaintenancePhase) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.active || !m.busy || m.generation != generation {
		return false
	}
	m.phase = phase
	return true
}

func (m *sessionMaintenance) beginVerification(generation uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.active || !m.busy || m.generation != generation {
		return false
	}
	m.phase = SessionMaintenanceAwaitingVerification
	deadline := m.clock.Now().Add(m.options.VerificationTimeout)
	m.verificationDeadline = cloneMaintenanceTime(&deadline)
	m.gate.pause(sessionOperationGateVerifying)
	return true
}

func (m *sessionMaintenance) waitForDrain(ctx context.Context, idle <-chan struct{}) error {
	fired := make(chan struct{})
	timer := m.clock.AfterFunc(m.options.DrainTimeout, func() { close(fired) })
	defer timer.Stop()
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-fired:
		// Prefer an operation that completed at the deadline boundary.
		select {
		case <-idle:
			return nil
		default:
		}
		return &SessionMaintenanceError{
			Code: SessionRenewalDrainTimeoutCode, Message: "active operations did not drain before the renewal deadline",
			Err: context.DeadlineExceeded,
		}
	}
}

func (m *sessionMaintenance) callWithDeadline(
	ctx context.Context,
	timeout time.Duration,
	code string,
	operation func(context.Context) error,
) error {
	callCtx, cancel := context.WithCancelCause(ctx)
	timer := m.clock.AfterFunc(timeout, func() {
		cancel(&SessionMaintenanceError{
			Code: code, Message: "session maintenance deadline exceeded", Err: context.DeadlineExceeded,
		})
	})
	done := make(chan error, 1)
	go func() {
		done <- operation(callCtx)
	}()
	select {
	case err := <-done:
		cause := context.Cause(callCtx)
		timer.Stop()
		cancel(nil)
		if cause != nil {
			return cause
		}
		return err
	case <-callCtx.Done():
		// Do not wait for a broken operation to observe cancellation. The gate
		// remains failed closed after a timeout, so a late return cannot resume
		// business traffic or schedule another attempt.
		timer.Stop()
		cause := context.Cause(callCtx)
		cancel(nil)
		return cause
	}
}

func classifyRenewalError(err error) error {
	var maintenanceError *SessionMaintenanceError
	if errors.As(err, &maintenanceError) {
		return err
	}
	return &SessionMaintenanceError{
		Code: SessionRenewalFailedCode, Message: "session renewal did not complete", Err: err,
	}
}

func classifyVerificationError(err error) error {
	var maintenanceError *SessionMaintenanceError
	if errors.As(err, &maintenanceError) {
		return err
	}
	if errors.Is(err, loginservice.ErrQRCodeCancelled) {
		return &SessionMaintenanceError{
			Code: SessionVerificationCancelledCode, Message: "the unusual-device QR confirmation was cancelled", Err: err,
		}
	}
	return &SessionMaintenanceError{
		Code: SessionVerificationFailedCode, Message: "unusual-device QR confirmation did not complete", Err: err,
	}
}

func (m *sessionMaintenance) succeed(generation uint64, before *common.SessionStore, verification bool) {
	after := m.client.Session.Clone()
	now := m.clock.Now()
	next, err := m.validateFreshCredentials(before, after, now, verification)
	if err != nil {
		m.fail(generation, err)
		return
	}
	m.mu.Lock()
	if !m.active || !m.busy || m.generation != generation {
		m.mu.Unlock()
		return
	}
	m.busy = false
	m.successes++
	m.lastSuccessAt = cloneMaintenanceTime(&now)
	m.lastError = nil
	m.verificationDeadline = nil
	m.gate.resume()
	m.scheduleAtLocked(generation, next)
	m.mu.Unlock()
}

func (m *sessionMaintenance) validateFreshCredentials(
	before *common.SessionStore,
	after *common.SessionStore,
	now time.Time,
	verification bool,
) (time.Time, error) {
	noFreshCode := SessionRenewalNoFreshTicketCode
	if verification {
		noFreshCode = SessionVerificationNoFreshTicketCode
	}
	noFresh := func(message string) (time.Time, error) {
		return time.Time{}, &SessionMaintenanceError{Code: noFreshCode, Message: message}
	}
	if after == nil || len(after.EncryptedA1) == 0 || len(after.A2) == 0 || len(after.D2) == 0 || len(after.D2Key) != 16 ||
		after.CredentialsUpdatedAtEpochSeconds == nil {
		return noFresh("renewal returned without complete fresh credentials")
	}
	afterIssued := *after.CredentialsUpdatedAtEpochSeconds
	if afterIssued < 0 || afterIssued > now.Unix()+int64(sessionMaintenanceAllowedCredentialClockSkew/time.Second) {
		return time.Time{}, &SessionMaintenanceError{Code: SessionClockInvalidCode, Message: "fresh credential issue time is invalid"}
	}
	if before != nil && before.CredentialsUpdatedAtEpochSeconds != nil && afterIssued <= *before.CredentialsUpdatedAtEpochSeconds {
		return noFresh("renewal did not advance the credential issue time")
	}
	if before != nil && before.UIN != 0 && after.UIN != before.UIN || before != nil && before.UID != "" && after.UID != before.UID {
		return time.Time{}, &SessionMaintenanceError{
			Code: SessionLoginIdentityInvalidCode, Message: "renewal returned a different account identity",
		}
	}
	if !m.client.IsLoggedIn() {
		return time.Time{}, &SessionMaintenanceError{
			Code: SessionLoginIdentityInvalidCode, Message: "renewal completed without a logged-in client",
		}
	}
	next, available, err := m.computeNext(after, now)
	if err != nil {
		return time.Time{}, err
	}
	if !available || !next.After(now) {
		return noFresh("fresh credentials are already due for another renewal")
	}
	return next, nil
}

func (m *sessionMaintenance) fail(generation uint64, err error) {
	m.mu.Lock()
	if !m.active || m.generation != generation {
		m.mu.Unlock()
		return
	}
	m.failLocked(err)
	callback := m.onFailure
	m.mu.Unlock()
	notifySessionMaintenanceFailure(callback, err)
}

func (m *sessionMaintenance) failLocked(err error) {
	m.generation++
	m.active = false
	m.busy = false
	m.phase = SessionMaintenanceFailed
	m.nextAt = nil
	m.verificationDeadline = nil
	m.lastError = err
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	if m.cancel != nil {
		m.cancel(err)
	}
	m.gate.fail(err)
}

func notifySessionMaintenanceFailure(callback func(error), err error) {
	if callback != nil {
		callback(err)
	}
}

func (c *PCClient) checkSessionMaintenanceAdmission(ctx context.Context) error {
	if c == nil || c.maintenance == nil {
		return nil
	}
	return c.maintenance.gate.check(ctx)
}

func (c *PCClient) acquireSessionOperation(ctx context.Context) (func(), error) {
	if c == nil || c.maintenance == nil {
		return func() {}, nil
	}
	return c.maintenance.gate.enter(ctx)
}
