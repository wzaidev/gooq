package web

import (
	"net/url"
	"sync/atomic"
	"time"
)

// RequestTraceEventType identifies one stage of an HTTP request lifecycle.
type RequestTraceEventType string

const (
	RequestTraceEventStart    RequestTraceEventType = "start"
	RequestTraceEventResponse RequestTraceEventType = "response"
	RequestTraceEventRedirect RequestTraceEventType = "redirect"
	RequestTraceEventTerminal RequestTraceEventType = "terminal"
)

// RequestTraceOutcome is the terminal outcome of an HTTP operation.
type RequestTraceOutcome string

const (
	RequestOutcomeCompleted RequestTraceOutcome = "completed"
	RequestOutcomeFailed    RequestTraceOutcome = "failed"
	RequestOutcomeTimeout   RequestTraceOutcome = "timeout"
	RequestOutcomeCancelled RequestTraceOutcome = "cancelled"
)

// RequestTraceReason classifies the protocol-observable end of an HTTP
// operation without exposing response contents or credentials.
type RequestTraceReason string

const (
	RequestReasonResponseComplete RequestTraceReason = "response_complete"
	RequestReasonDeadline         RequestTraceReason = "deadline"
	RequestReasonNon2xx           RequestTraceReason = "non_2xx"
	RequestReasonParseFailure     RequestTraceReason = "parse_failure"
	RequestReasonRedirectFailure  RequestTraceReason = "redirect_failure"
	RequestReasonInvalid          RequestTraceReason = "request_invalid"
	RequestReasonResponseAborted  RequestTraceReason = "response_aborted"
	RequestReasonResponseTooLarge RequestTraceReason = "response_too_large"
	RequestReasonTransportFailure RequestTraceReason = "transport_failure"
)

// RequestTraceEvent contains credential-safe request diagnostics. URL and
// RedirectURL have userinfo, query strings, and fragments removed. Header and
// body values are deliberately never included. OperationID correlates every
// event in one redirect chain. ResponseBytes counts bytes observed before
// decoding; MaxResponseBytes == 0 means no size limit.
type RequestTraceEvent struct {
	Type             RequestTraceEventType
	OperationID      uint64
	Method           string
	URL              string
	RedirectURL      string
	StatusCode       int
	BodyState        string
	ResponseBytes    int64
	Timeout          time.Duration
	MaxResponseBytes int64
	Outcome          RequestTraceOutcome
	Reason           RequestTraceReason
	Elapsed          time.Duration
}

// RequestTraceHook receives synchronous request lifecycle events. A Client can
// invoke it concurrently for concurrent requests; implementations must be
// safe for that use and should not panic. Exactly one terminal event is
// emitted for every request, including JSON parse failures.
type RequestTraceHook func(RequestTraceEvent)

var nextRequestTraceOperationID atomic.Uint64

type requestTrace struct {
	hook        RequestTraceHook
	operationID uint64
	method      string
	url         string
	started     time.Time
	terminal    bool
	outcome     RequestTraceOutcome
	reason      RequestTraceReason
}

func newRequestTrace(hook RequestTraceHook, method, rawURL string) *requestTrace {
	return &requestTrace{
		hook: hook, operationID: nextRequestTraceOperationID.Add(1), method: method, url: rawURL, started: time.Now(),
	}
}

func sanitizeTraceURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Opaque != "" {
		// An invalid or opaque URL can contain arbitrary text. Do not reflect it
		// into diagnostics merely to make an invalid-request event more verbose.
		return ""
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	parsed.RawFragment = ""
	return parsed.String()
}

func (t *requestTrace) emit(event RequestTraceEvent) {
	if t == nil || t.hook == nil {
		return
	}
	event.OperationID = t.operationID
	if event.Method == "" {
		event.Method = t.method
	}
	if event.URL == "" {
		event.URL = sanitizeTraceURL(t.url)
	}
	t.hook(event)
}

func (t *requestTrace) start(options requestOptions) {
	t.emit(RequestTraceEvent{
		Type: RequestTraceEventStart, Timeout: options.timeout, MaxResponseBytes: options.maxBytes,
	})
}

func (t *requestTrace) response(rawURL string, statusCode int, bodyState string, responseBytes int) {
	t.emit(RequestTraceEvent{
		Type: RequestTraceEventResponse, URL: sanitizeTraceURL(rawURL), StatusCode: statusCode,
		BodyState: bodyState, ResponseBytes: int64(responseBytes),
	})
}

func (t *requestTrace) redirect(rawURL, target string, statusCode int) {
	t.emit(RequestTraceEvent{
		Type: RequestTraceEventRedirect, URL: sanitizeTraceURL(rawURL),
		RedirectURL: sanitizeTraceURL(target), StatusCode: statusCode,
	})
}

func (t *requestTrace) fail(outcome RequestTraceOutcome, reason RequestTraceReason, err error) error {
	if t != nil {
		t.outcome = outcome
		t.reason = reason
	}
	return err
}

func (t *requestTrace) finish(err error) {
	if t == nil || t.terminal {
		return
	}
	t.terminal = true
	event := RequestTraceEvent{
		Type: RequestTraceEventTerminal, Outcome: RequestOutcomeCompleted,
		Reason: RequestReasonResponseComplete, Elapsed: time.Since(t.started),
	}
	if err != nil {
		event.Outcome = RequestOutcomeFailed
		event.Reason = RequestReasonTransportFailure
		if t.outcome != "" {
			event.Outcome = t.outcome
		}
		if t.reason != "" {
			event.Reason = t.reason
		}
	}
	t.emit(event)
}
