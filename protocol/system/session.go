package system

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
)

// DefaultMaxFrame is Acidify's Int.MAX_VALUE transport bound. Callers can set a
// lower per-connection limit for untrusted or resource-constrained deployments.
const DefaultMaxFrame uint32 = 1<<31 - 1

// SessionConfig binds one TCP connection to its ticket material. Zero values
// select Acidify's queue and frame limits. Provider takes precedence over the
// static Parameters snapshot and is consulted for every packet.
type SessionConfig struct {
	Parameters   PacketParameters
	Provider     ParameterProvider
	MaxFrame     uint32
	PushCapacity int
	PushHistory  int
}

// Session owns one connection. It is not reused after Close; reauthentication
// and reconnection create a new Session with fresh credentials.
type Session struct {
	conn          net.Conn
	parameters    PacketParameters
	provider      ParameterProvider
	maxFrame      uint32
	generation    uint64
	dispositions  *requestDispositionJournal
	pending       *pendingRequests
	recent        *recentPushSequences
	writeGate     chan struct{}
	done          chan struct{}
	readDone      chan struct{}
	pushes        chan SsoResponse
	pushSink      func(SsoResponse)
	rawPacketSink func(RawSsoPacket)
	closeOnce     sync.Once
	errMu         sync.RWMutex
	err           error
	closeCause    RequestDispositionReason
}

func NewSession(conn net.Conn, config SessionConfig) (*Session, error) {
	return newSession(conn, config, nil)
}

var standaloneSessionGeneration atomic.Uint64

// newSession optionally sends unmatched responses directly to an owner-supplied
// sink. Standalone sessions use process-monotonic generations; Transport uses
// its own strictly increasing connection sequence and shared audit journal.
func newSession(conn net.Conn, config SessionConfig, pushSink func(SsoResponse)) (*Session, error) {
	return newSessionWithAudit(conn, config, pushSink, newRequestDispositionJournal(), standaloneSessionGeneration.Add(1))
}

func newSessionWithAudit(conn net.Conn, config SessionConfig, pushSink func(SsoResponse), journal *requestDispositionJournal, generation uint64) (*Session, error) {
	if conn == nil {
		return nil, errors.New("sso: nil connection")
	}
	if config.MaxFrame == 0 {
		config.MaxFrame = DefaultMaxFrame
	}
	if config.MaxFrame < 4 {
		return nil, fmt.Errorf("sso: maximum frame length %d is below 4", config.MaxFrame)
	}
	if config.PushCapacity == 0 {
		config.PushCapacity = 15
	}
	if config.PushCapacity < 0 {
		return nil, errors.New("sso: negative push capacity")
	}
	if config.PushHistory == 0 {
		config.PushHistory = 2048
	}
	if config.PushHistory < 0 {
		return nil, errors.New("sso: negative push history")
	}
	if journal == nil {
		journal = newRequestDispositionJournal()
	}
	if generation == 0 {
		generation = standaloneSessionGeneration.Add(1)
	}
	s := &Session{
		conn: conn, parameters: config.Parameters, provider: config.Provider, maxFrame: config.MaxFrame,
		generation: generation, dispositions: journal,
		pending: newPendingRequests(journal), recent: newRecentPushSequences(config.PushHistory),
		writeGate: make(chan struct{}, 1), done: make(chan struct{}), readDone: make(chan struct{}),
		pushSink: pushSink,
	}
	if pushSink == nil {
		s.pushes = make(chan SsoResponse, config.PushCapacity)
	}
	s.writeGate <- struct{}{}
	go s.readLoop()
	return s, nil
}

// Done is closed after the first terminal transport or decoding failure.
func (s *Session) Done() <-chan struct{} { return s.done }

// Pushes delivers unmatched, non-duplicate responses. When full, the oldest
// push is discarded, matching Acidify's DROP_OLDEST channel policy.
func (s *Session) Pushes() <-chan SsoResponse { return s.pushes }

func (s *Session) Err() error {
	s.errMu.RLock()
	defer s.errMu.RUnlock()
	return s.err
}

// Generation is the immutable identity of this connection within its owner.
func (s *Session) Generation() uint64 { return s.generation }

// Dispositions returns sanitized point-in-time request snapshots. It contains
// no packet payloads, credentials, addresses or underlying error strings.
func (s *Session) Dispositions() []RequestDisposition { return s.dispositions.snapshot() }

// Close aborts reads, writes and every pending request. The first cause wins.
func (s *Session) Close(cause error) bool {
	return s.closeWithReason(cause, RequestReasonClose)
}

func (s *Session) closeWithReason(cause error, reason RequestDispositionReason) bool {
	closed := false
	s.closeOnce.Do(func() {
		closed = true
		if cause == nil {
			cause = net.ErrClosed
		}
		if reason == RequestReasonNone {
			reason = RequestReasonClose
		}
		wrapped := fmt.Errorf("%w: %w", ErrSessionClosed, cause)
		s.errMu.Lock()
		s.err = wrapped
		s.closeCause = reason
		s.errMu.Unlock()
		s.pending.failAll(wrapped, reason)
		close(s.done)
		_ = s.conn.Close()
	})
	return closed
}

func (s *Session) dispositionCloseReason() RequestDispositionReason {
	s.errMu.RLock()
	defer s.errMu.RUnlock()
	if s.closeCause == RequestReasonNone {
		return RequestReasonClose
	}
	return s.closeCause
}

// Request preserves the legacy response API. Use RequestWithDisposition when
// retry/disposition evidence is required; neither API ever replays a request.
func (s *Session) Request(ctx context.Context, request PacketRequest) (SsoResponse, error) {
	response, _, err := s.RequestWithDisposition(ctx, request)
	return response, err
}

// RequestWithDisposition returns the final sanitized request snapshot alongside
// the legacy response and error. The snapshot is evidence, not a server-delivery
// claim; only RESPONSE_DECODED proves that this connection decoded a response.
func (s *Session) RequestWithDisposition(ctx context.Context, request PacketRequest) (SsoResponse, RequestDisposition, error) {
	if ctx == nil {
		return SsoResponse{}, RequestDisposition{}, errors.New("sso: nil request context")
	}
	auditID := s.dispositions.register(request.Sequence)
	response, err := s.request(ctx, request, auditID)
	disposition, _ := s.dispositions.take(auditID)
	return response, disposition, err
}

// request encodes and writes one packet, then waits for its sequence-matched
// response. Cancellation unregisters the call and a cancelled/partial write
// terminates the stream so the next connection cannot inherit framing damage.
func (s *Session) request(ctx context.Context, request PacketRequest, auditID uint64) (SsoResponse, error) {
	var zero SsoResponse
	s.dispositions.bind(auditID, s.generation)
	packet, err := Encode(s.parametersFor(authenticatingFromContext(ctx)), request)
	if err != nil {
		s.dispositions.finish(auditID, RequestReasonEncode)
		return zero, err
	}
	call, err := s.pending.register(request.Sequence, auditID, s.generation)
	if err != nil {
		reason := s.dispositionCloseReason()
		if errors.Is(err, ErrDuplicateRequestSequence) {
			reason = RequestReasonDuplicate
		}
		s.dispositions.finish(auditID, reason)
		return zero, err
	}
	defer s.pending.remove(request.Sequence, call)

	select {
	case <-s.writeGate:
	case <-ctx.Done():
		return s.pending.cancel(call, ctx.Err(), requestContextDispositionReason(ctx))
	case <-s.done:
		return s.pending.cancel(call, s.Err(), s.dispositionCloseReason())
	}
	if err := s.pending.beginWrite(call); err != nil {
		s.writeGate <- struct{}{}
		return s.pending.cancel(call, err, s.dispositionCloseReason())
	}
	writeErr := s.writePacket(ctx, packet, call)
	// The write lock covers only stream bytes, never the response wait.
	s.writeGate <- struct{}{}
	if writeErr == nil {
		s.emitRawOutgoing(request)
	}
	if writeErr != nil {
		reason := RequestReasonWrite
		if ctx.Err() != nil {
			reason = requestContextDispositionReason(ctx)
		}
		// cancel atomically observes a decoded settlement even when its result
		// publication has not reached the channel yet. Only that successful
		// decoded response overrides the later socket/forced-offline failure.
		response, responseErr := s.pending.cancel(call, writeErr, reason)
		if responseErr == nil {
			return response, nil
		}
		if errors.Is(s.Err(), ErrForcedOffline) {
			return zero, requestOutcomeUnknown(s.Err())
		}
		return zero, writeErr
	}
	select {
	case result := <-call.result:
		return result.response, result.err
	case <-ctx.Done():
		return s.pending.cancel(call, ctx.Err(), requestContextDispositionReason(ctx))
	case <-s.done:
		return s.pending.cancel(call, s.Err(), s.dispositionCloseReason())
	}
}

func requestContextDispositionReason(ctx context.Context) RequestDispositionReason {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return RequestReasonTimeout
	}
	return RequestReasonCanceled
}

func (s *Session) writePacket(ctx context.Context, packet []byte, call *pendingCall) error {
	if deadline, ok := ctx.Deadline(); ok {
		_ = s.conn.SetWriteDeadline(deadline)
	} else {
		_ = s.conn.SetWriteDeadline(time.Time{})
	}
	callbackDone := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = s.conn.SetWriteDeadline(time.Now())
		close(callbackDone)
	})
	written := 0
	var writeErr error
	for written < len(packet) {
		var n int
		// Once Write is entered, even a zero-count error is not positive proof
		// that no socket byte escaped. Keep the result conservatively UNKNOWN.
		if writeErr = s.pending.startWrite(call); writeErr != nil {
			break
		}
		n, writeErr = s.conn.Write(packet[written:])
		if n > 0 {
			written += n
		}
		if writeErr != nil {
			break
		}
		if n == 0 {
			writeErr = io.ErrShortWrite
			break
		}
	}
	if written == len(packet) && writeErr == nil {
		s.pending.writeComplete(call)
	}
	if !stop() {
		<-callbackDone
	}
	_ = s.conn.SetWriteDeadline(time.Time{})
	if writeErr != nil {
		reason := RequestReasonWrite
		if ctx.Err() != nil {
			reason = requestContextDispositionReason(ctx)
		}
		s.closeWithReason(writeErr, reason)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// The socket deadline and context deadline can fire in either order.
		// Preserve the public timeout even if the socket wins the race.
		if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
			return context.DeadlineExceeded
		}
		return fmt.Errorf("sso: write packet: %w", writeErr)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

func (s *Session) parametersFor(authenticating bool) PacketParameters {
	p := s.parameters
	if s.provider != nil {
		p = s.provider.Parameters(authenticating)
	}
	if authenticating {
		p.D2 = nil
		p.A2 = nil
		p.D2Key = make([]byte, 16)
	}
	return p
}

func (s *Session) readLoop() {
	defer close(s.readDone)
	if s.pushes != nil {
		defer close(s.pushes)
	}
	for {
		frame, err := binaryio.ReadFrame(s.conn, s.maxFrame)
		if err != nil {
			s.closeWithReason(err, RequestReasonResponseLoss)
			return
		}
		response, err := Decode(frame, s.parametersFor(false).D2Key)
		if err != nil {
			s.closeWithReason(err, RequestReasonResponseLoss)
			return
		}
		if s.pending.complete(response, func() { s.emitRawResponse(response) }) {
			continue
		}
		if s.recent.isDuplicate(response.Sequence) {
			continue
		}
		s.emitPush(response)
	}
}

func (s *Session) emitRawOutgoing(request PacketRequest) {
	if s.rawPacketSink == nil {
		return
	}
	s.rawPacketSink(RawSsoOutgoing{
		Command: request.Command, Sequence: request.Sequence,
		Payload: append([]byte(nil), request.Payload...),
	})
}

func (s *Session) emitRawResponse(response SsoResponse) {
	if s.rawPacketSink == nil {
		return
	}
	var extra *string
	if response.Extra != nil {
		value := *response.Extra
		extra = &value
	}
	s.rawPacketSink(RawSsoResponse{
		Command: response.Command, Sequence: response.Sequence,
		Payload: append([]byte(nil), response.Response...),
		RetCode: response.RetCode, Extra: extra,
	})
}

func (s *Session) emitPush(response SsoResponse) {
	if s.pushSink != nil {
		s.pushSink(response)
		return
	}
	select {
	case s.pushes <- response:
	default:
		select {
		case <-s.pushes:
		default:
		}
		select {
		case s.pushes <- response:
		default:
		}
	}
}
