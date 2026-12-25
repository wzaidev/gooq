package system

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	DefaultSSOAddress = "msfwifi.3g.qq.com:8080"
	CommandAlive      = "Heartbeat.Alive"
	CommandHeartbeat  = "trpc.qq_new_tech.status_svc.StatusService.SsoHeartBeat"
)

var (
	ErrTransportClosed     = errors.New("sso: transport closed")
	ErrTransportNotStarted = errors.New("sso: transport not started")
	ErrNilConnection       = errors.New("sso: dial returned a nil connection without an error")
)

type TransportState uint8

const (
	TransportConnecting TransportState = iota
	TransportRestarting
	TransportRestoring
	TransportConnected
	TransportClosed
)

type DialContextFunc func(ctx context.Context, network, address string) (net.Conn, error)

type TransportConfig struct {
	Address           string
	RequestTimeout    time.Duration
	RetryInitialDelay time.Duration
	RetryMaxDelay     time.Duration
	Session           SessionConfig
	DialContext       DialContextFunc
	Heartbeat         HeartbeatConfig
	OnError           func(error)
	// OnRawPacket observes outgoing, matched response and unmatched push packets
	// at the transport boundary. It runs synchronously without blocking session
	// readers unless the callback itself blocks; payloads are defensive copies.
	OnRawPacket func(RawSsoPacket)
}

type LifecycleHooks struct {
	SendOnline func(context.Context) error
	PostOnline func(context.Context) error
	PreOffline func(context.Context) error
}

// Transport owns the client-level online intent and push queue. Individual
// Session instances remain strictly bound to one socket and one pending map.
type Transport struct {
	config   TransportConfig
	provider ParameterProvider
	hooks    LifecycleHooks
	ctx      context.Context
	cancel   context.CancelFunc

	mu              sync.Mutex
	state           TransportState
	session         *Session
	err             error
	ready           chan struct{}
	onlineRequested bool
	started         bool

	startOnce   sync.Once
	closeOnce   sync.Once
	finishOnce  sync.Once
	loopDone    chan struct{}
	pushes      chan SsoResponse
	restartCh   chan *restartRequest
	restartGate chan struct{}
	heartbeat   *heartbeatJob

	generation   uint64 // last allocated connection generation, protected by mu
	dispositions *requestDispositionJournal

	// callbackDepth tracks external callbacks which may run on transport or
	// heartbeat goroutines. Close must not wait for loopDone while one is active:
	// the callback itself may be closing us and loop teardown may wait for it.
	callbackDepth atomic.Int32
}

type restartRequest struct {
	ctx     context.Context
	prepare func(context.Context) error
	done    chan error
	release func()

	mu       sync.Mutex
	started  bool
	finished bool
	result   error
}

func (r *restartRequest) publish(err error) {
	if r.release != nil {
		r.release()
	}
	r.done <- err
	close(r.done)
}

func (r *restartRequest) complete(err error) {
	r.mu.Lock()
	if r.finished {
		r.mu.Unlock()
		return
	}
	r.finished = true
	r.result = err
	r.mu.Unlock()
	r.publish(err)
}

// begin linearizes the transition from queued to running. A queued cancellation
// which completed first prevents prepare from ever being invoked.
func (r *restartRequest) begin() (bool, error) {
	r.mu.Lock()
	if r.finished {
		err := r.result
		r.mu.Unlock()
		return false, err
	}
	if err := r.ctx.Err(); err != nil {
		r.finished = true
		r.result = err
		r.mu.Unlock()
		r.publish(err)
		return false, err
	}
	r.started = true
	r.mu.Unlock()
	return true, nil
}

// cancelQueued completes only if prepare has not started. For a running request
// it reports unfinished so the caller can return outcome-unknown rather than
// falsely claiming that no credentials will be committed.
func (r *restartRequest) cancelQueued(err error) (finished, started bool, result error) {
	r.mu.Lock()
	if r.finished {
		started = r.started
		result = r.result
		r.mu.Unlock()
		return true, started, result
	}
	if r.started {
		r.mu.Unlock()
		return false, true, nil
	}
	r.finished = true
	r.result = err
	r.mu.Unlock()
	r.publish(err)
	return true, false, err
}

func (r *restartRequest) status() (finished, started bool, result error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.finished, r.started, r.result
}

// NewTransport constructs a transport without dialing. Unlike Kotlin's
// constructor-launched connection loop, this Go lifecycle adaptation starts on
// explicit Start or lazily at the first packet, online, or renewal operation.
func NewTransport(parent context.Context, config TransportConfig, provider ParameterProvider, hooks LifecycleHooks) *Transport {
	if parent == nil {
		parent = context.Background()
	}
	if config.Address == "" {
		config.Address = DefaultSSOAddress
	}
	if config.RequestTimeout <= 0 {
		config.RequestTimeout = 10 * time.Second
	}
	if config.RetryInitialDelay <= 0 {
		config.RetryInitialDelay = time.Second
	}
	if config.RetryMaxDelay <= 0 {
		config.RetryMaxDelay = 30 * time.Second
	}
	if config.Heartbeat.Interval < 0 {
		config.Heartbeat.Interval = 10 * time.Second
	}
	if config.Heartbeat.FullEvery < 0 {
		config.Heartbeat.FullEvery = 27
	}
	if config.DialContext == nil {
		dialer := &net.Dialer{KeepAlive: 30 * time.Second}
		config.DialContext = dialer.DialContext
	}
	pushCapacity := config.Session.PushCapacity
	if pushCapacity == 0 {
		pushCapacity = 15
	}
	ctx, cancel := context.WithCancel(parent)
	t := &Transport{
		config: config, provider: provider, hooks: hooks, ctx: ctx, cancel: cancel,
		state: TransportConnecting, ready: make(chan struct{}), loopDone: make(chan struct{}),
		pushes: make(chan SsoResponse, pushCapacity), restartCh: make(chan *restartRequest, 1),
		restartGate: make(chan struct{}, 1), dispositions: newRequestDispositionJournal(),
	}
	t.restartGate <- struct{}{}
	return t
}

// Start explicitly launches the connection loop. It is idempotent; public
// packet and lifecycle operations also call it lazily.
func (t *Transport) Start() error {
	t.mu.Lock()
	if t.state == TransportClosed {
		err := t.err
		t.mu.Unlock()
		if err == nil {
			err = ErrTransportClosed
		}
		return err
	}
	t.mu.Unlock()
	t.startOnce.Do(func() {
		t.mu.Lock()
		t.started = true
		t.mu.Unlock()
		go t.run()
	})
	return nil
}

func (t *Transport) State() TransportState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state
}

func (t *Transport) Err() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.err
}

// ConnectionGeneration returns the active Session generation, or zero while no
// connection is admitted. Values are never reused within this Transport.
func (t *Transport) ConnectionGeneration() uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.session == nil {
		return 0
	}
	return t.session.generation
}

// Dispositions returns sanitized request snapshots across current and retired
// connections. Completed history is bounded; active requests are never evicted.
func (t *Transport) Dispositions() []RequestDisposition { return t.dispositions.snapshot() }

// Disposition looks up one audited request by the ID returned from
// SendPacketWithDisposition. Very old completed requests may have been evicted.
func (t *Transport) Disposition(requestID uint64) (RequestDisposition, bool) {
	return t.dispositions.get(requestID)
}

func (t *Transport) nextConnectionGeneration() uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.generation++
	return t.generation
}

// Pushes is the single client-visible 15-item (by default) DROP_OLDEST queue.
// Session responses are delivered here directly, without an intermediate
// buffered forwarding queue.
func (t *Transport) Pushes() <-chan SsoResponse { return t.pushes }

func (t *Transport) setStateLocked(state TransportState, session *Session, err error) {
	t.state = state
	t.session = session
	if err != nil {
		t.err = err
	}
	old := t.ready
	t.ready = make(chan struct{})
	close(old)
}

func (t *Transport) trackCallback() func() {
	t.callbackDepth.Add(1)
	return func() { t.callbackDepth.Add(-1) }
}

func (t *Transport) report(err error) {
	if err != nil && t.config.OnError != nil {
		defer t.trackCallback()()
		t.config.OnError(err)
	}
}

func (t *Transport) dial(ctx context.Context) (net.Conn, error) {
	defer t.trackCallback()()
	return t.config.DialContext(ctx, "tcp", t.config.Address)
}

func (t *Transport) run() {
	defer t.finishOnce.Do(func() {
		close(t.pushes)
		close(t.loopDone)
	})
	retryDelay := t.config.RetryInitialDelay
	var restart *restartRequest
	defer func() {
		if restart != nil {
			restart.complete(ErrTransportClosed)
		}
		for {
			select {
			case pending := <-t.restartCh:
				pending.complete(ErrTransportClosed)
			default:
				return
			}
		}
	}()
	for t.ctx.Err() == nil {
		if restart == nil {
			select {
			case restart = <-t.restartCh:
			default:
			}
		}
		if restart != nil {
			if finished, _, _ := restart.status(); finished {
				restart = nil
			}
		}
		conn, err := t.dial(t.ctx)
		if err == nil && conn == nil {
			err = ErrNilConnection
		}
		if restart != nil {
			if finished, _, _ := restart.status(); finished {
				restart = nil
			}
		}
		if err == nil {
			retryDelay = t.config.RetryInitialDelay
			err = t.runSession(conn, restart)
			restart = nil
		}
		if t.ctx.Err() != nil {
			break
		}
		t.report(err)
		select {
		case restart = <-t.restartCh:
			continue
		default:
		}
		timer := time.NewTimer(retryDelay)
		select {
		case <-timer.C:
		case <-t.ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			break
		case pending := <-t.restartCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			restart = pending
			continue
		}
		if t.ctx.Err() != nil {
			break
		}
		retryDelay *= 2
		if retryDelay > t.config.RetryMaxDelay {
			retryDelay = t.config.RetryMaxDelay
		}
	}
	t.closeWithCause(ErrTransportClosed)
}

func (t *Transport) runAuthenticationPrepare(ctx context.Context, prepare func(context.Context) error) error {
	defer t.trackCallback()()
	return prepare(ctx)
}

func (t *Transport) onlineSessionErrorLocked(session *Session) error {
	if t.state == TransportClosed {
		err := t.err
		if err == nil {
			err = ErrTransportClosed
		}
		return err
	}
	if session == nil || t.session != session {
		if session != nil {
			if err := session.Err(); err != nil {
				return err
			}
		}
		return ErrSessionClosed
	}
	select {
	case <-session.Done():
		if err := session.Err(); err != nil {
			return err
		}
		return ErrSessionClosed
	default:
		return nil
	}
}

// admitOnlineCallback is the hook-start linearization point. Close and hook
// admission serialize on mu, but no lock is held while user code executes.
func (t *Transport) admitOnlineCallback(ctx context.Context) (func(), error) {
	return t.admitOnlineCallbackWithCancellation(ctx, false)
}

func (t *Transport) admitOnlineCallbackWithCancellation(ctx context.Context, checkCaller bool) (func(), error) {
	binding, ok := getSessionBinding(ctx)
	if !ok || binding.session == nil {
		return nil, ErrSessionClosed
	}
	t.mu.Lock()
	if err := t.onlineSessionErrorLocked(binding.session); err != nil {
		t.mu.Unlock()
		return nil, err
	}
	if checkCaller {
		if err := ctx.Err(); err != nil {
			t.mu.Unlock()
			return nil, errors.Join(err, ErrRequestOutcomeUnknown)
		}
	}
	t.callbackDepth.Add(1)
	t.mu.Unlock()
	return func() { t.callbackDepth.Add(-1) }, nil
}

// validateOnlineSession is GoOnline's success linearization point. A Close
// which linearized earlier forces an error even if an admitted hook completed.
func (t *Transport) validateOnlineSession(session *Session) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.onlineSessionErrorLocked(session)
}

func (t *Transport) callSendOnline(ctx context.Context) error {
	done, err := t.admitOnlineCallback(ctx)
	if err != nil {
		return err
	}
	defer done()
	return t.hooks.SendOnline(ctx)
}

func (t *Transport) callPostOnline(ctx context.Context) error {
	done, err := t.admitOnlineCallbackWithCancellation(ctx, true)
	if err != nil {
		return err
	}
	defer done()
	return t.hooks.PostOnline(ctx)
}

// callPostOnlineBackground serves automatic renewal. Its completion and
// outcome-unknown semantics belong to restartRequest, not GoOnline's caller ctx.
func (t *Transport) callPostOnlineBackground(ctx context.Context) error {
	done, err := t.admitOnlineCallback(ctx)
	if err != nil {
		return err
	}
	defer done()
	return t.hooks.PostOnline(ctx)
}

func (t *Transport) callPreOffline(ctx context.Context) error {
	defer t.trackCallback()()
	return t.hooks.PreOffline(ctx)
}

func (t *Transport) runSession(conn net.Conn, restart *restartRequest) (result error) {
	generation := t.nextConnectionGeneration()
	sessionConfig := t.config.Session
	sessionConfig.Provider = t.provider
	session, err := newSessionWithAudit(conn, sessionConfig, t.emitPush, t.dispositions, generation)
	if err != nil {
		if conn != nil {
			_ = conn.Close()
		}
		if restart != nil {
			restart.complete(err)
		}
		return err
	}
	session.rawPacketSink = t.emitRawPacket

	t.mu.Lock()
	if t.state == TransportClosed || (t.state != TransportConnecting && t.state != TransportRestarting) {
		t.mu.Unlock()
		session.Close(ErrTransportClosed)
		<-session.readDone
		if restart != nil {
			restart.complete(ErrTransportClosed)
		}
		return ErrTransportClosed
	}
	restoring := t.onlineRequested || restart != nil
	state := TransportConnected
	if restoring {
		state = TransportRestoring
	}
	t.setStateLocked(state, session, nil)
	t.mu.Unlock()

	defer func() {
		session.Close(result)
		t.stopHeartbeat(session)
		// Do not let a late read from this socket enter the next session's queue.
		<-session.readDone
		t.mu.Lock()
		current := t.session == session
		online := t.onlineRequested
		closed := t.state == TransportClosed
		if current && !closed {
			t.setStateLocked(TransportConnecting, nil, nil)
		}
		t.mu.Unlock()
		if current && online && !closed && t.hooks.PreOffline != nil {
			ctx := withSessionBinding(context.Background(), session, false)
			t.callPreOffline(ctx)
		}
		if restart != nil && result != nil {
			restart.complete(result)
		}
	}()

	ctx := t.ctx
	if restart != nil {
		if _, err = restart.begin(); err != nil {
			session.Close(err)
			return err
		}
		ctx = restart.ctx
		prepareCtx := withSessionBinding(ctx, session, true)
		if err = t.runAuthenticationPrepare(prepareCtx, restart.prepare); err != nil {
			session.Close(err)
			return err
		}
		// A reentrant Close has already initiated shutdown while preparation was
		// running. Do not emit online hooks after the update callback returns.
		if t.ctx.Err() != nil {
			return ErrTransportClosed
		}
		if err = t.commitOnlineIntent(session); err != nil {
			session.Close(err)
			return err
		}
	}
	bound := withSessionBinding(ctx, session, false)
	t.mu.Lock()
	online := t.onlineRequested
	t.mu.Unlock()
	if online {
		if t.hooks.SendOnline != nil {
			if err = t.callSendOnline(bound); err != nil {
				session.Close(err)
				return err
			}
		}
		if t.ctx.Err() != nil {
			return ErrTransportClosed
		}
		t.startHeartbeat(session)
		if t.hooks.PostOnline != nil {
			if err = t.callPostOnlineBackground(bound); err != nil {
				session.Close(err)
				return err
			}
		}
		if err = t.validateOnlineSession(session); err != nil {
			session.Close(err)
			return err
		}
	}
	if restoring {
		t.mu.Lock()
		if t.state != TransportRestoring || t.session != session {
			t.mu.Unlock()
			err = ErrTransportClosed
			session.Close(err)
			return err
		}
		t.setStateLocked(TransportConnected, session, nil)
		t.mu.Unlock()
	}
	if restart != nil {
		restart.complete(nil)
	}
	<-session.Done()
	return session.Err()
}

func (t *Transport) emitRawPacket(packet RawSsoPacket) {
	if t == nil || packet == nil || t.config.OnRawPacket == nil {
		return
	}
	t.config.OnRawPacket(cloneRawSsoPacket(packet))
}

func (t *Transport) emitPush(response SsoResponse) {
	t.emitRawPacket(RawSsoPush{
		Command: response.Command, Sequence: response.Sequence,
		Payload: response.Response, HandledInternally: response.Command == CommandKickNT,
	})
	select {
	case t.pushes <- response:
	default:
		select {
		case <-t.pushes:
		default:
		}
		select {
		case t.pushes <- response:
		default:
		}
	}
}

func (t *Transport) awaitSession(ctx context.Context) (*Session, error) {
	t.mu.Lock()
	if !t.started {
		t.mu.Unlock()
		return nil, ErrTransportNotStarted
	}
	t.mu.Unlock()
	for {
		t.mu.Lock()
		if t.state == TransportConnected && t.session != nil {
			session := t.session
			if err := t.onlineSessionErrorLocked(session); err != nil {
				t.mu.Unlock()
				return nil, err
			}
			t.mu.Unlock()
			return session, nil
		}
		if t.state == TransportClosed {
			err := t.err
			t.mu.Unlock()
			if err == nil {
				err = ErrTransportClosed
			}
			return nil, err
		}
		ready := t.ready
		t.mu.Unlock()
		select {
		case <-ready:
		case <-ctx.Done():
			// ready and cancellation may become ready together. Recheck the actual
			// terminal state before returning the caller error: Close/session errors
			// have priority, while an active pre-intent wait returns ctx.Err plainly.
			t.mu.Lock()
			if t.state == TransportClosed {
				err := t.err
				t.mu.Unlock()
				if err == nil {
					err = ErrTransportClosed
				}
				return nil, err
			}
			if session := t.session; session != nil {
				if err := t.onlineSessionErrorLocked(session); err != nil {
					t.mu.Unlock()
					return nil, err
				}
			}
			t.mu.Unlock()
			return nil, ctx.Err()
		}
	}
}

// SendPacket preserves the legacy response API. Audit-enabled callers and L4
// adapters can use SendPacketWithDisposition; dispatcher raw Call/SendPacket
// traffic uses this same path and is therefore present in Dispositions.
func (t *Transport) SendPacket(ctx context.Context, request PacketRequest, timeout ...time.Duration) (SsoResponse, error) {
	response, _, err := t.SendPacketWithDisposition(ctx, request, timeout...)
	return response, err
}

// SendPacketWithDisposition applies the default ten-second (or explicitly
// supplied) total request timeout and returns sanitized transport evidence.
// It never retries or replays the request on another connection generation.
func (t *Transport) SendPacketWithDisposition(ctx context.Context, request PacketRequest, timeout ...time.Duration) (response SsoResponse, disposition RequestDisposition, err error) {
	if ctx == nil {
		return SsoResponse{}, RequestDisposition{}, errors.New("sso: nil packet context")
	}
	if len(timeout) > 1 {
		return SsoResponse{}, RequestDisposition{}, errors.New("sso: multiple request timeouts")
	}
	duration := t.config.RequestTimeout
	if len(timeout) == 1 {
		duration = timeout[0]
	}
	if duration <= 0 {
		return SsoResponse{}, RequestDisposition{}, errors.New("sso: non-positive request timeout")
	}
	auditID := t.dispositions.register(request.Sequence)
	defer func() {
		// Early connection-wait errors have no Session and are definitely
		// NOT_WRITTEN. Session paths have already finalized their own record.
		reason := RequestReasonClose
		switch {
		case errors.Is(err, ErrTransportClosed):
			reason = RequestReasonTransportClose
		case errors.Is(err, context.DeadlineExceeded):
			reason = RequestReasonTimeout
		case errors.Is(err, context.Canceled):
			reason = RequestReasonCanceled
		}
		t.dispositions.finish(auditID, reason)
		disposition, _ = t.dispositions.take(auditID)
	}()
	if err = t.Start(); err != nil {
		return SsoResponse{}, RequestDisposition{}, err
	}
	requestCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	var session *Session
	if binding, ok := getSessionBinding(requestCtx); ok {
		session = binding.session
	} else {
		session, err = t.awaitSession(requestCtx)
	}
	if err != nil {
		return SsoResponse{}, RequestDisposition{}, err
	}
	response, err = session.request(requestCtx, request, auditID)
	if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		if request.Command == CommandAlive || request.Command == CommandHeartbeat {
			session.closeWithReason(err, RequestReasonTimeout)
		}
	}
	return response, RequestDisposition{}, err
}

func joinGoOnlineCauses(causes ...error) error {
	filtered := make([]error, 0, len(causes))
	for _, cause := range causes {
		if cause != nil {
			filtered = append(filtered, cause)
		}
	}
	return errors.Join(filtered...)
}

// goOnlinePreError combines pre-intent failures without outcome-unknown. The
// original state error is primary, followed by hook and caller errors. Only the
// SendOnline hook-error path requests session.Close, preserving old side effects.
func (t *Transport) goOnlinePreError(ctx context.Context, session *Session, causeErr error, closeSession bool) error {
	stateErr := t.validateOnlineSession(session)
	if closeSession && causeErr != nil {
		session.Close(causeErr)
	}
	return joinGoOnlineCauses(stateErr, causeErr, ctx.Err())
}

// goOnlinePostError is also the post-intent success validator: nil cause means
// success unless state/cancellation requires an error. If intent was submitted,
// cancellation always adds outcome-unknown, even after Close cleared onlineRequested.
func (t *Transport) goOnlinePostError(ctx context.Context, session *Session, intentSubmitted bool, causeErr error, closeSession bool) error {
	if !intentSubmitted {
		return t.goOnlinePreError(ctx, session, causeErr, closeSession)
	}
	stateErr := t.validateOnlineSession(session)
	if closeSession && causeErr != nil {
		session.Close(causeErr)
	}
	callerErr := ctx.Err()
	if stateErr != nil {
		if callerErr != nil {
			return joinGoOnlineCauses(stateErr, causeErr, callerErr, ErrRequestOutcomeUnknown)
		}
		return joinGoOnlineCauses(stateErr, causeErr)
	}
	if callerErr != nil {
		return joinGoOnlineCauses(causeErr, callerErr, ErrRequestOutcomeUnknown)
	}
	return causeErr
}

func (t *Transport) GoOnline(ctx context.Context) error {
	if ctx == nil {
		return errors.New("sso: nil online context")
	}
	if err := t.Start(); err != nil {
		return err
	}
	session, err := t.awaitSession(ctx)
	if err != nil {
		return err
	}
	bound := withSessionBinding(ctx, session, false)
	if t.hooks.SendOnline != nil {
		if err := t.callSendOnline(bound); err != nil {
			return t.goOnlinePreError(ctx, session, err, true)
		}
	}
	// This pre-intent combination validates Transport/session before cancellation.
	// Active pre-intent cancellation still returns plain context.Canceled.
	if err := t.goOnlinePreError(ctx, session, nil, false); err != nil {
		return err
	}
	// Match Kotlin's postOnline ordering: a successful registration commits
	// online intent. Until then a replacement session must not replay hooks.
	if err := t.commitOnlineIntent(session); err != nil {
		return t.goOnlinePreError(ctx, session, err, false)
	}
	intentSubmitted := true
	// The same helper covers direct Transport closure, caller cancellation and
	// their combination before heartbeat/PostOnline admission.
	if err := t.goOnlinePostError(ctx, session, intentSubmitted, nil, false); err != nil {
		return err
	}
	t.startHeartbeat(session)
	if t.hooks.PostOnline != nil {
		if err := t.callPostOnline(bound); err != nil {
			return t.goOnlinePostError(ctx, session, intentSubmitted, err, true)
		}
	}
	// A legally admitted hook may finish its side effects, but GoOnline can only
	// succeed while this session is still active at the completion linearization.
	return t.goOnlinePostError(ctx, session, intentSubmitted, nil, false)
}

func (t *Transport) commitOnlineIntent(session *Session) error {
	t.mu.Lock()
	if t.state == TransportClosed {
		err := t.err
		t.mu.Unlock()
		if err == nil {
			err = ErrTransportClosed
		}
		return err
	}
	select {
	case <-session.Done():
		t.mu.Unlock()
		if err := session.Err(); err != nil {
			return err
		}
		return ErrSessionClosed
	default:
	}
	if (t.state != TransportConnected && t.state != TransportRestoring) || t.session != session {
		t.mu.Unlock()
		if err := session.Err(); err != nil {
			return err
		}
		return ErrSessionClosed
	}
	t.onlineRequested = true
	t.mu.Unlock()
	return nil
}

func (t *Transport) PreOffline(ctx context.Context) error {
	t.mu.Lock()
	t.onlineRequested = false
	session := t.session
	t.mu.Unlock()
	t.stopHeartbeat(session)
	if session == nil || t.hooks.PreOffline == nil {
		return nil
	}
	return t.callPreOffline(withSessionBinding(ctx, session, false))
}

// Reconnect drops the current socket but preserves online intent and never
// replays abandoned pending requests.
func (t *Transport) Reconnect() {
	t.mu.Lock()
	session := t.session
	if session != nil && t.state != TransportClosed {
		t.setStateLocked(TransportConnecting, session, nil)
	}
	t.mu.Unlock()
	if session != nil {
		session.closeWithReason(errors.New("sso: reconnect requested"), RequestReasonReconnect)
	}
}

func (t *Transport) acquireRestartGate(ctx context.Context) error {
	select {
	case <-t.restartGate:
		if t.ctx.Err() != nil {
			t.restartGate <- struct{}{}
			return ErrTransportClosed
		}
		if err := ctx.Err(); err != nil {
			t.restartGate <- struct{}{}
			return err
		}
		return nil
	case <-ctx.Done():
		if t.ctx.Err() != nil {
			return ErrTransportClosed
		}
		return ctx.Err()
	case <-t.ctx.Done():
		return ErrTransportClosed
	}
}

func (t *Transport) releaseRestartGate() { t.restartGate <- struct{}{} }

// ReconnectAndAuthenticate serializes renewal preparation with a cancellable
// gate. Queued cancellation prevents prepare from starting. Running cancellation
// returns ErrRequestOutcomeUnknown and lets the request finish in the background;
// a result which completed concurrently with cancellation always wins.
func (t *Transport) ReconnectAndAuthenticate(ctx context.Context, prepare func(context.Context) error) error {
	if ctx == nil {
		return errors.New("sso: nil authentication context")
	}
	if prepare == nil {
		return errors.New("sso: nil authentication preparation")
	}
	// Terminal transport state has priority over caller cancellation, including
	// when both are visible before any request is queued.
	if t.ctx.Err() != nil {
		return ErrTransportClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := t.acquireRestartGate(ctx); err != nil {
		return err
	}
	t.mu.Lock()
	if t.state == TransportClosed {
		t.mu.Unlock()
		t.releaseRestartGate()
		return ErrTransportClosed
	}
	session := t.session
	previousState := t.state
	t.setStateLocked(TransportRestarting, session, nil)
	t.mu.Unlock()

	requestCtx, cancel := context.WithCancel(ctx)
	stopTransportCancel := context.AfterFunc(t.ctx, cancel)
	request := &restartRequest{
		ctx: requestCtx, prepare: prepare, done: make(chan error, 1), release: t.releaseRestartGate,
	}
	defer func() {
		stopTransportCancel()
		cancel()
	}()
	select {
	case t.restartCh <- request:
	case <-ctx.Done():
		// Enqueue and both cancellations may be ready together. Transport Close
		// wins before caller cancellation; an unstarted request never gains
		// outcome-unknown merely from this branch.
		if t.ctx.Err() != nil {
			request.complete(ErrTransportClosed)
			return ErrTransportClosed
		}
		t.mu.Lock()
		if t.state == TransportRestarting {
			t.setStateLocked(previousState, session, nil)
		}
		t.mu.Unlock()
		request.complete(ctx.Err())
		return ctx.Err()
	case <-t.ctx.Done():
		request.complete(ErrTransportClosed)
		return ErrTransportClosed
	}
	if session != nil {
		session.closeWithReason(errors.New("sso: credential renewal"), RequestReasonReconnect)
	}
	// Queue renewal before lazy startup so the first dial always carries its
	// authentication request rather than publishing an unauthenticated session.
	if err := t.Start(); err != nil {
		request.complete(err)
		return err
	}
	for {
		if finished, _, err := request.status(); finished {
			return err
		}
		select {
		case err := <-request.done:
			return err
		case <-ctx.Done():
			cancel()
			if finished, _, err := request.cancelQueued(ctx.Err()); finished {
				return err
			}
			return errors.Join(ctx.Err(), ErrRequestOutcomeUnknown)
		case <-t.ctx.Done():
			cancel()
			if finished, _, err := request.cancelQueued(ErrTransportClosed); finished {
				return err
			}
			return errors.Join(ErrTransportClosed, ErrRequestOutcomeUnknown)
		}
	}
}

func (t *Transport) closeWithCause(cause error) {
	t.closeOnce.Do(func() {
		t.cancel()
		t.mu.Lock()
		t.onlineRequested = false
		session := t.session
		t.setStateLocked(TransportClosed, nil, cause)
		t.mu.Unlock()
		if session != nil {
			session.closeWithReason(cause, RequestReasonTransportClose)
		}
	})
}

// Done is closed only after the connection loop and its transport resources
// have been reaped. A nil Close error during an external callback means shutdown
// was initiated, not that Done is already closed.
func (t *Transport) Done() <-chan struct{} { return t.loopDone }

// Close initiates terminal shutdown and normally waits for the connection loop.
// While any external transport/heartbeat callback is active, shutdown returns
// after initiation without waiting for loopDone, because teardown may depend on
// that callback returning. Call Close again after the callback to wait for reaping.
// A nil context means context.Background; each invocation honors its own context.
func (t *Transport) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	t.closeWithCause(ErrTransportClosed)
	if t.callbackDepth.Load() != 0 {
		return ctx.Err()
	}
	return t.waitForConnectionLoop(ctx)
}

func (t *Transport) waitForConnectionLoop(ctx context.Context) error {
	t.mu.Lock()
	started := t.started
	t.mu.Unlock()
	if !started {
		t.finishOnce.Do(func() {
			close(t.pushes)
			close(t.loopDone)
		})
	}
	select {
	case <-t.loopDone:
		return nil
	case <-ctx.Done():
		// Reaping and caller cancellation may become ready together. Give the
		// completed close priority without blocking or caching its context error.
		select {
		case <-t.loopDone:
			return nil
		default:
			return ctx.Err()
		}
	}
}

func (t *Transport) String() string {
	return fmt.Sprintf("SSO transport(%s)", t.config.Address)
}
