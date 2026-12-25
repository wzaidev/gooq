package system

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrDuplicateRequestSequence = errors.New("sso: duplicate request sequence")
	ErrSessionClosed            = errors.New("sso: session closed")
)

type responseResult struct {
	response SsoResponse
	err      error
}

type pendingCall struct {
	sequence           int32
	auditID            uint64
	result             chan responseResult
	outcome            responseResult
	settled            bool
	mayHaveBeenWritten bool
}

type pendingRequests struct {
	mu      sync.Mutex
	calls   map[int32]*pendingCall
	failure error
	journal *requestDispositionJournal
}

func newPendingRequests(journal *requestDispositionJournal) *pendingRequests {
	return &pendingRequests{calls: map[int32]*pendingCall{}, journal: journal}
}

func (p *pendingRequests) register(sequence int32, auditID, generation uint64) (*pendingCall, error) {
	p.journal.bind(auditID, generation)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failure != nil {
		return nil, p.failure
	}
	if _, exists := p.calls[sequence]; exists {
		return nil, fmt.Errorf("%w: %d", ErrDuplicateRequestSequence, sequence)
	}
	call := &pendingCall{sequence: sequence, auditID: auditID, result: make(chan responseResult, 1)}
	p.calls[sequence] = call
	return call, nil
}

// beginWrite retains the legacy conservative forced-offline boundary. Audit
// WRITE_STARTED is separate and is set only immediately before conn.Write.
func (p *pendingRequests) beginWrite(call *pendingCall) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failure != nil {
		return p.failure
	}
	call.mayHaveBeenWritten = true
	return nil
}

// startWrite linearizes the first actual socket call with failAll. If Close
// wins, no Write is entered and NOT_WRITTEN remains factual; if this wins, any
// later close can only produce UNKNOWN.
func (p *pendingRequests) startWrite(call *pendingCall) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failure != nil {
		return p.failure
	}
	p.journal.writeStarted(call.auditID)
	return nil
}

func (p *pendingRequests) writeComplete(call *pendingCall) {
	p.mu.Lock()
	p.journal.writeComplete(call.auditID)
	p.mu.Unlock()
}

func (p *pendingRequests) remove(sequence int32, call *pendingCall) {
	p.mu.Lock()
	if p.calls[sequence] == call {
		delete(p.calls, sequence)
	}
	p.mu.Unlock()
}

// complete is the decoded-response linearization point. The audit outcome is
// final before the result is published and before a concurrent Close can fail
// remaining calls, so a decoded response always wins a later close/cancel.
func (p *pendingRequests) complete(response SsoResponse, beforePublish ...func()) bool {
	p.mu.Lock()
	call := p.calls[response.Sequence]
	if call != nil {
		delete(p.calls, response.Sequence)
		call.settled = true
		call.outcome = responseResult{response: response}
		p.journal.responseReceived(call.auditID)
		p.journal.responseDecoded(call.auditID)
	}
	p.mu.Unlock()
	if call == nil {
		return false
	}
	if len(beforePublish) != 0 && beforePublish[0] != nil {
		beforePublish[0]()
	}
	call.result <- call.outcome
	return true
}

// cancel atomically chooses an already settled result or settles cancellation.
// It closes the old nonblocking-result race where a response could be decoded
// immediately after the caller had checked call.result but before removal.
func (p *pendingRequests) cancel(call *pendingCall, cause error, reason RequestDispositionReason) (SsoResponse, error) {
	p.mu.Lock()
	if call.settled {
		outcome := call.outcome
		p.mu.Unlock()
		return outcome.response, outcome.err
	}
	if p.calls[call.sequence] == call {
		delete(p.calls, call.sequence)
	}
	call.settled = true
	call.outcome = responseResult{err: cause}
	p.journal.finish(call.auditID, reason)
	outcome := call.outcome
	p.mu.Unlock()
	return outcome.response, outcome.err
}

func (p *pendingRequests) failAll(cause error, reason RequestDispositionReason) {
	p.mu.Lock()
	if p.failure == nil {
		p.failure = cause
	}
	calls := make([]*pendingCall, 0, len(p.calls))
	for sequence, call := range p.calls {
		calls = append(calls, call)
		delete(p.calls, sequence)
		call.settled = true
		callCause := cause
		if call.mayHaveBeenWritten && errors.Is(cause, ErrForcedOffline) {
			callCause = requestOutcomeUnknown(cause)
		}
		call.outcome = responseResult{err: callCause}
		p.journal.finish(call.auditID, reason)
	}
	p.mu.Unlock()
	for _, call := range calls {
		call.result <- call.outcome
	}
}
