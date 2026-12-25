package system

import (
	"sort"
	"sync"
)

// RequestWriteState describes socket progress without inferring server receipt.
type RequestWriteState string

const (
	RequestPreWrite      RequestWriteState = "PRE_WRITE"
	RequestWriteStarted  RequestWriteState = "WRITE_STARTED"
	RequestWriteComplete RequestWriteState = "WRITE_COMPLETE"
)

// RequestResponseState distinguishes a matched response from its decoded form.
// RESPONSE_DECODED also implies that response reception linearized earlier.
type RequestResponseState string

const (
	RequestResponseNone     RequestResponseState = "NONE"
	RequestResponseReceived RequestResponseState = "RESPONSE_RECEIVED"
	RequestResponseDecoded  RequestResponseState = "RESPONSE_DECODED"
)

// RequestOutcome is the retry-relevant result. UNKNOWN never asserts either
// delivery or non-delivery and must not be used as an automatic replay signal.
type RequestOutcome string

const (
	RequestOutcomePending         RequestOutcome = "PENDING"
	RequestOutcomeNotWritten      RequestOutcome = "NOT_WRITTEN"
	RequestOutcomeResponseDecoded RequestOutcome = "RESPONSE_DECODED"
	RequestOutcomeUnknown         RequestOutcome = "UNKNOWN"
)

// RequestDispositionReason is deliberately symbolic: audit records never keep
// packet payloads, addresses, credentials or underlying error text.
type RequestDispositionReason string

const (
	RequestReasonNone           RequestDispositionReason = "NONE"
	RequestReasonEncode         RequestDispositionReason = "ENCODE_ERROR"
	RequestReasonDuplicate      RequestDispositionReason = "DUPLICATE_SEQUENCE"
	RequestReasonWrite          RequestDispositionReason = "WRITE_ERROR"
	RequestReasonResponseLoss   RequestDispositionReason = "RESPONSE_LOSS"
	RequestReasonClose          RequestDispositionReason = "CLOSE"
	RequestReasonReconnect      RequestDispositionReason = "RECONNECT"
	RequestReasonTransportClose RequestDispositionReason = "TRANSPORT_CLOSE"
	RequestReasonCanceled       RequestDispositionReason = "CANCELED"
	RequestReasonTimeout        RequestDispositionReason = "TIMEOUT"
)

// RequestDisposition is a point-in-time snapshot of one request state machine.
// RequestID disambiguates repeated sequences; Generation identifies the exact
// Transport connection. Generation zero means no Session was selected.
type RequestDisposition struct {
	RequestID  uint64                   `json:"request_id"`
	Sequence   int32                    `json:"sequence"`
	Generation uint64                   `json:"generation"`
	Write      RequestWriteState        `json:"write"`
	Response   RequestResponseState     `json:"response"`
	Outcome    RequestOutcome           `json:"outcome"`
	Reason     RequestDispositionReason `json:"reason"`
}

// Terminal reports whether no later socket/close event can change the request
// outcome. A decoded response is terminal before its caller consumes the result.
func (d RequestDisposition) Terminal() bool {
	return d.Outcome != RequestOutcomePending
}

const completedDispositionHistory = 256

// requestDispositionJournal is updated while pendingRequests.mu is held. Its
// own lock only makes independent snapshots safe; pendingRequests supplies the
// response/close/cancel linearization order.
type requestDispositionJournal struct {
	mu       sync.RWMutex
	nextID   uint64
	active   map[uint64]bool
	retained map[uint64]bool
	records  map[uint64]RequestDisposition
	finished []uint64
}

func newRequestDispositionJournal() *requestDispositionJournal {
	return &requestDispositionJournal{
		active: make(map[uint64]bool), retained: make(map[uint64]bool),
		records: make(map[uint64]RequestDisposition),
	}
}

func (j *requestDispositionJournal) register(sequence int32) uint64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.nextID++
	id := j.nextID
	j.active[id] = true
	// Keep the record until the audited caller has taken its return value.
	j.retained[id] = true
	j.records[id] = RequestDisposition{
		RequestID: id, Sequence: sequence, Write: RequestPreWrite,
		Response: RequestResponseNone, Outcome: RequestOutcomePending, Reason: RequestReasonNone,
	}
	return id
}

func (j *requestDispositionJournal) bind(id, generation uint64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	record, ok := j.records[id]
	if !ok || !j.active[id] || record.Generation != 0 {
		return
	}
	record.Generation = generation
	j.records[id] = record
}

func (j *requestDispositionJournal) writeStarted(id uint64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	record, ok := j.records[id]
	if !ok || !j.active[id] || record.Write != RequestPreWrite {
		return
	}
	record.Write = RequestWriteStarted
	j.records[id] = record
}

func (j *requestDispositionJournal) writeComplete(id uint64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	record, ok := j.records[id]
	if !ok || record.Write != RequestWriteStarted {
		return
	}
	// A peer can close/respond after reading the full frame before this
	// goroutine publishes completion. The completed write loop is independent
	// proof, so retain that milestone without changing a terminal outcome.
	record.Write = RequestWriteComplete
	j.records[id] = record
}

func (j *requestDispositionJournal) responseReceived(id uint64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	record, ok := j.records[id]
	if !ok || !j.active[id] || record.Response != RequestResponseNone {
		return
	}
	record.Response = RequestResponseReceived
	j.records[id] = record
}

func (j *requestDispositionJournal) responseDecoded(id uint64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	record, ok := j.records[id]
	if !ok || !j.active[id] {
		return
	}
	// Keep both milestones ordered in the same linearization critical section.
	if record.Response == RequestResponseNone {
		record.Response = RequestResponseReceived
	}
	record.Response = RequestResponseDecoded
	record.Outcome = RequestOutcomeResponseDecoded
	record.Reason = RequestReasonNone
	j.records[id] = record
	j.finishLocked(id)
}

// finish preserves a decoded response and otherwise derives NOT_WRITTEN only
// from a record still in PRE_WRITE. Every post-write non-decoded exit is UNKNOWN.
func (j *requestDispositionJournal) finish(id uint64, reason RequestDispositionReason) {
	j.mu.Lock()
	defer j.mu.Unlock()
	record, ok := j.records[id]
	if !ok || !j.active[id] {
		return
	}
	if reason == RequestReasonNone {
		reason = RequestReasonClose
	}
	record.Reason = reason
	if record.Write == RequestPreWrite {
		record.Outcome = RequestOutcomeNotWritten
	} else {
		record.Outcome = RequestOutcomeUnknown
	}
	j.records[id] = record
	j.finishLocked(id)
}

func (j *requestDispositionJournal) finishLocked(id uint64) {
	if !j.active[id] {
		return
	}
	j.active[id] = false
	j.finished = append(j.finished, id)
	j.evictLocked()
}

func (j *requestDispositionJournal) evictLocked() {
	for len(j.finished) > completedDispositionHistory {
		evicted := false
		for index, id := range j.finished {
			if j.retained[id] {
				continue
			}
			j.finished = append(j.finished[:index], j.finished[index+1:]...)
			delete(j.records, id)
			delete(j.active, id)
			delete(j.retained, id)
			evicted = true
			break
		}
		if !evicted {
			// Concurrent audited returns can temporarily exceed the bound. Each
			// take below releases one record and immediately restores it.
			return
		}
	}
}

func (j *requestDispositionJournal) get(id uint64) (RequestDisposition, bool) {
	j.mu.RLock()
	defer j.mu.RUnlock()
	record, ok := j.records[id]
	return record, ok
}

func (j *requestDispositionJournal) take(id uint64) (RequestDisposition, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	record, ok := j.records[id]
	if ok {
		delete(j.retained, id)
		j.evictLocked()
	}
	return record, ok
}

func (j *requestDispositionJournal) snapshot() []RequestDisposition {
	j.mu.RLock()
	records := make([]RequestDisposition, 0, len(j.records))
	for _, record := range j.records {
		records = append(records, record)
	}
	j.mu.RUnlock()
	sort.Slice(records, func(i, k int) bool { return records[i].RequestID < records[k].RequestID })
	return records
}
