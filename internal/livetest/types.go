package livetest

import (
	"context"
	"errors"
	"fmt"

	"github.com/wzaidev/gooq/protocol/system"
)

var (
	ErrNetworkDisabled  = errors.New("livetest: live network is not explicitly enabled")
	ErrMutationDisabled = errors.New("livetest: this message mutation is not explicitly enabled")
	ErrTargetNotAllowed = errors.New("livetest: operation target or payload is not allowlisted")
	ErrNoReplay         = errors.New("livetest: mutation was already attempted and will not be replayed")
	ErrMutationBarrier  = errors.New("livetest: mutation barrier is closed after reconnect or unknown outcome")
	ErrTargetNotListed  = errors.New("livetest: designated target was not present in the account list")
	// ErrTransportDispositionUnavailable prevents a mutation from being
	// classified or followed by another mutation without exact SSO evidence.
	ErrTransportDispositionUnavailable = errors.New("livetest: exact mutation transport disposition unavailable")
)

// IntegrationError identifies missing lifecycle/platform support precisely. Its
// symbolic Code is safe for reports; no underlying server error is needed.
type IntegrationError struct {
	Code       string
	Operation  string
	Dependency string
}

func (e *IntegrationError) Error() string {
	if e == nil {
		return "livetest: integration support is required"
	}
	return fmt.Sprintf("livetest: %s requires %s (%s)", e.Operation, e.Dependency, e.Code)
}

// Status values deliberately distinguish a failed response, an unknown
// post-write outcome, an operation that was not applicable, and no observation.
type Status string

const (
	StatusNotTested Status = "NOT_TESTED"
	StatusPassed    Status = "PASSED"
	StatusFailed    Status = "FAILED"
	StatusUnknown   Status = "UNKNOWN"
	StatusSkipped   Status = "SKIPPED"
)

type Outcome struct {
	Status   Status `json:"status"`
	Code     string `json:"code,omitempty"`
	Count    int    `json:"count,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

type AccountSummary struct {
	UIN int64
}

type ListSummary struct {
	Count          int
	ContainsTarget bool
}

type ProtocolResult struct {
	Sequence int64
	SendTime int64
	// ClientSequence and Random are present only when the sender returned the
	// exact values serialized in the request. Recipient observation fails closed
	// when either value is unavailable; zero itself is a valid wire value.
	ClientSequence *int64
	Random         *int32
	// TransportDisposition comes directly from the audited SSO call which
	// produced this result. Nil means no exact correlation is available; callers
	// must never reconstruct it from message metadata or journal recency.
	TransportDisposition *system.RequestDisposition
}

// EventKind contains no event payload. Message text, URLs, tickets, signatures,
// nicknames and file names are discarded at the adapter boundary.
type EventKind string

const (
	EventPrivateMessage EventKind = "private_message"
	EventGroupMessage   EventKind = "group_message"
	EventOffline        EventKind = "offline"
	EventOther          EventKind = "other"
	EventStreamError    EventKind = "event_stream_error"
)

type ObservedEvent struct {
	Kind      EventKind
	PeerUIN   int64
	SenderUIN int64
	Sequence  int64
}

type EventSubscription interface {
	Events() <-chan ObservedEvent
	Close()
}

// Client is the acceptance-specific lifecycle surface. Implementations must not
// retry SendPrivateText or a send_text GroupOperation. ShutdownResult keeps
// pre-offline, unregister and close failures separate.
type Client interface {
	Login(context.Context) error
	SubscribeEvents() (EventSubscription, error)
	ReadAccount(context.Context) (AccountSummary, error)
	ReadFriends(context.Context) (ListSummary, error)
	ReadGroups(context.Context) (ListSummary, error)
	SendPrivateText(context.Context, PrivateTarget) (ProtocolResult, error)
	OperateGroup(context.Context, GroupTarget) (ProtocolResult, error)
	ReadQZone(context.Context, QZoneTarget) (int, error)
	Shutdown(context.Context) ShutdownResult
}

type ShutdownResult struct {
	PreOfflineErr       error
	UnregisterAttempted bool
	UnregisterErr       error
	CloseErr            error
}

type Factory interface {
	New(context.Context, Plan) (Client, error)
}

// RecipientQuery identifies a protocol-accepted private message without
// exposing its body. ClientSequence and Random must be the exact values from the
// send request, not values inferred from a response or event. An observer must
// use recipient-side evidence; a sender echo or send response is insufficient.
type RecipientQuery struct {
	SenderUIN      int64
	RecipientUIN   int64
	Sequence       int64
	SendTime       int64
	ClientSequence *int64
	Random         *int32
}

type RecipientObserver interface {
	ObserveRecipient(context.Context, RecipientQuery) (observed bool, err error)
}
