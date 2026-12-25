// Package pipeline assembles SnowLuma's account-scoped incoming packet path.
// It deliberately does not alter Acidify's client or event dispatch paths.
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"sync"
	"time"

	messagesnowluma "github.com/wzaidev/gooq/message/snowluma"
	"github.com/wzaidev/gooq/protocol/msgpush"
	snowprotocol "github.com/wzaidev/gooq/protocol/snowluma"
	"github.com/wzaidev/gooq/protocol/snowpush"
	"github.com/wzaidev/gooq/snowluma/bridge"
	"github.com/wzaidev/gooq/snowluma/eventbus"
	"github.com/wzaidev/gooq/snowluma/extadapter"
	"github.com/wzaidev/gooq/snowluma/identity"
)

// CmdParser is one registered command branch. A parser error is isolated from
// sibling branches and accounted in the packet's terminal report.
type CmdParser func(context.Context, snowpush.Packet) ([]snowpush.Event, error)

// Options supplies production extension ports and observability hooks. Nil
// extension ports disable only that network capability; they never simulate a
// successful request or roster response.
type Options struct {
	Extensions  *extadapter.Adapter
	Roster      snowpush.RosterRefresher
	Requests    GroupJoinRequestResolver
	UinResolver snowpush.UinRefresher

	Dedup        *msgpush.SysMsgDedup
	GroupInvites *snowprotocol.GroupInviteTracker

	Formatter    EventFormatter
	OnFormatted  FormatHook
	OnTerminal   TerminalHook
	OnError      func(error)
	OnWarning    func(string)
	OnDiagnostic func(messagesnowluma.Diagnostic)
	Now          func() time.Time
}

// Terminal is the single accounting record emitted for every processed packet.
type Terminal struct {
	ServiceCmd         string
	SeqID              int64
	Outcome            string
	Reason             string
	Events             int
	Dispatched         int
	ParserErrors       int
	DispatchErrors     int
	EnrichmentFailures int
	Elapsed            time.Duration
	Err                error
}

type TerminalHook func(context.Context, Terminal)

// Pipeline owns account-local parser, dedup, invitation and roster state.
type Pipeline struct {
	Identity     *identity.Service
	Events       *eventbus.Bus
	Parser       *snowpush.Parser
	Dispatcher   *snowpush.Dispatcher
	GroupInvites *snowprotocol.GroupInviteTracker

	mu       sync.RWMutex
	handlers map[string][]CmdParser

	formatter   EventFormatter
	onFormatted FormatHook
	onTerminal  TerminalHook
	onWarning   func(string)
	onError     func(error)
	errorMu     sync.Mutex
	now         func() time.Time
}

// New assembles the complete live MsgPush path for one account. Supplying the
// ext adapter enables real roster and request-inbox operations; identity's
// configured fetcher supplies remote UID resolution.
func New(account *bridge.Context, options Options) (*Pipeline, error) {
	if account == nil || account.Identity == nil {
		return nil, errors.New("snowluma pipeline: account identity is required")
	}
	if account.Events == nil {
		account.Events = eventbus.New()
	}
	if options.Extensions != nil && options.Extensions.IdentityService() != account.Identity {
		return nil, errors.New("snowluma pipeline: extension adapter belongs to a different account")
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	dedup := options.Dedup
	if dedup == nil {
		dedup = msgpush.NewSysMsgDedup()
	}
	invites := options.GroupInvites
	if invites == nil {
		invites = snowprotocol.NewGroupInviteTracker()
	}
	resolver := options.UinResolver
	if resolver == nil {
		resolver = remoteUINResolver{service: account.Identity}
	}
	roster := options.Roster
	if roster == nil && options.Extensions != nil {
		roster = extadapter.NewRosterRefresher(options.Extensions)
	}
	requests := options.Requests
	if requests == nil && options.Extensions != nil {
		requests = options.Extensions
	}
	view := identityView{service: account.Identity}
	onError := options.OnError
	if onError == nil {
		uin := account.Identity.UINString()
		onError = func(err error) {
			log.Printf("SnowLuma packet pipeline uin=%s: %v", uin, err)
		}
	}
	p := &Pipeline{
		Identity: account.Identity, Events: account.Events, GroupInvites: invites,
		handlers: make(map[string][]CmdParser), onFormatted: options.OnFormatted,
		onTerminal: options.OnTerminal, onWarning: options.OnWarning, onError: onError, now: now,
	}
	p.formatter = options.Formatter
	if p.formatter == nil {
		p.formatter = defaultEventFormatter(account.Identity)
	}
	inviteEffects := &InviteEffects{
		Tracker: invites, Resolver: requests, Identity: account.Identity,
		UinResolver: resolver, SelfUin: int64(account.Identity.UIN()), SelfUid: account.Identity.SelfUID(),
	}
	deps := snowpush.Dependencies{
		SelfUin: int64(account.Identity.UIN()), SelfUid: account.Identity.SelfUID(),
		Identity: view, Friends: view, Groups: view, Members: view,
		BodyDecoder: RichBodyDecoder{Diagnostics: options.OnDiagnostic},
		Dataline:    DatalineDecoder{}, Filter: NativeFilter{}, Dedup: NativeDedup{Tracker: dedup},
		InviteCards: InviteCardHook{}, OnError: p.reportError,
		OnUndecoded: func(ctx *snowpush.Context, event snowpush.Event) {
			warnUndecoded(ctx, event, options.OnWarning)
		},
	}
	p.Parser = snowpush.NewParser(deps)
	p.Dispatcher = snowpush.NewDispatcher(deps)
	p.Dispatcher.IdentityEffects = IdentityEventEffects{Service: account.Identity}
	p.Dispatcher.GroupInvites = inviteEffects
	p.Dispatcher.FriendInvites = inviteEffects
	p.Dispatcher.UinResolver = resolver
	p.Dispatcher.Refresher = roster
	p.RegisterCmd(snowpush.MsgPushCmd, func(_ context.Context, packet snowpush.Packet) ([]snowpush.Event, error) {
		events, err := p.Parser.ParseOrThrow(packet)
		if err == nil {
			p.warnMissingC2CSequence(events)
		}
		return events, err
	})
	p.RegisterCmd(snowpush.KickNTCmd, func(_ context.Context, packet snowpush.Packet) ([]snowpush.Event, error) {
		return snowpush.ParseKickNTAt(packet, deps, now())
	})
	return p, nil
}

// RegisterCmd appends a command parser without replacing existing branches.
func (p *Pipeline) RegisterCmd(command string, parser CmdParser) {
	if p == nil || command == "" || parser == nil {
		return
	}
	p.mu.Lock()
	p.handlers[command] = append(p.handlers[command], parser)
	p.mu.Unlock()
}

func (p *Pipeline) HandlesCmd(command string) bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	_, exists := p.handlers[command]
	p.mu.RUnlock()
	return exists
}

// Process consumes one raw transport packet. It returns partial progress and
// the actual parser/enrichment/dispatch error, if any; subscriber errors stay
// isolated in the event bus and do not fail the packet.
func (p *Pipeline) Process(ctx context.Context, packet snowpush.Packet) (Terminal, error) {
	started := time.Now()
	terminal := Terminal{ServiceCmd: packet.ServiceCmd, SeqID: packet.SeqId}
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		terminal.Outcome = "failed"
		terminal.Reason = "pipeline_unavailable"
		terminal.Err = errors.New("snowluma pipeline: nil pipeline")
		return terminal, terminal.Err
	}
	if packet.Uin != "" {
		if uin, valid := identity.NormalizeUIN(packet.Uin); valid && uin != p.Identity.UIN() {
			terminal.Outcome = "failed"
			terminal.Reason = "account_mismatch"
			terminal.Err = fmt.Errorf("snowluma pipeline: packet account %d does not match pipeline account %d", uin, p.Identity.UIN())
			p.reportError(terminal.Err)
			p.finishTerminal(ctx, &terminal, started)
			return terminal, terminal.Err
		}
	}
	p.mu.RLock()
	handlers, exists := p.handlers[packet.ServiceCmd]
	handlers = append([]CmdParser(nil), handlers...)
	p.mu.RUnlock()
	if !exists {
		terminal.Outcome = "dropped"
		terminal.Reason = "parser_unregistered"
		p.finishTerminal(ctx, &terminal, started)
		return terminal, nil
	}
	terminal = p.processWithHandlers(ctx, packet, handlers, started)
	return terminal, terminal.Err
}

// ProcessEvents dispatches already decoded live events through the same side
// effects and bus path. Callers fetching history must not use this method.
func (p *Pipeline) ProcessEvents(ctx context.Context, packet snowpush.Packet, events []snowpush.Event) (Terminal, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	copied := append([]snowpush.Event(nil), events...)
	terminal := p.processWithHandlers(ctx, packet, []CmdParser{
		func(context.Context, snowpush.Packet) ([]snowpush.Event, error) { return copied, nil },
	}, time.Now())
	return terminal, terminal.Err
}

// ProcessMsgPush is a convenience for a raw OlPush body on this account.
func (p *Pipeline) ProcessMsgPush(ctx context.Context, body []byte, sequenceID int64) (Terminal, error) {
	uin := ""
	if p != nil && p.Identity != nil {
		uin = p.Identity.UINString()
	}
	return p.Process(ctx, snowpush.Packet{
		ServiceCmd: snowpush.MsgPushCmd, Uin: uin, SeqId: sequenceID, Body: body,
	})
}

func (p *Pipeline) processWithHandlers(
	ctx context.Context,
	packet snowpush.Packet,
	handlers []CmdParser,
	started time.Time,
) Terminal {
	terminal := Terminal{ServiceCmd: packet.ServiceCmd, SeqID: packet.SeqId}
	failures := make([]error, 0)
	for _, handler := range handlers {
		events, err := handler(ctx, packet)
		if err != nil {
			terminal.ParserErrors++
			wrapped := fmt.Errorf("snowluma pipeline: parser %s: %w", packet.ServiceCmd, err)
			failures = append(failures, wrapped)
			p.reportError(wrapped)
			continue
		}
		terminal.Events += len(events)
		for _, event := range events {
			if event == nil {
				terminal.DispatchErrors++
				wrapped := errors.New("snowluma pipeline: parser returned a nil event")
				failures = append(failures, wrapped)
				p.reportError(wrapped)
				break
			}
			output, dispatchErr := p.Dispatcher.Dispatch(ctx, []snowpush.Event{event})
			for _, dispatched := range output {
				p.emit(ctx, dispatched)
				terminal.Dispatched++
			}
			if dispatchErr != nil {
				stage := snowpush.DispatchStageDispatch
				var staged *snowpush.DispatchError
				if errors.As(dispatchErr, &staged) {
					stage = staged.Stage
				}
				if stage == snowpush.DispatchStageEnrichment {
					terminal.EnrichmentFailures++
				} else {
					terminal.DispatchErrors++
				}
				failures = append(failures, dispatchErr)
				p.reportError(dispatchErr)
				break
			}
		}
	}
	terminal.Err = errors.Join(failures...)
	switch {
	case terminal.EnrichmentFailures > 0 || terminal.DispatchErrors > 0:
		terminal.Outcome = "failed"
		if terminal.EnrichmentFailures > 0 {
			terminal.Reason = "enrichment_failed"
		} else {
			terminal.Reason = "dispatch_exception"
		}
	case terminal.ParserErrors > 0:
		terminal.Outcome = "failed"
		terminal.Reason = "parser_exception"
	case terminal.Dispatched > 0:
		terminal.Outcome = "completed"
		terminal.Reason = "dispatch_complete"
	default:
		terminal.Outcome = "dropped"
		terminal.Reason = "no_events"
	}
	p.finishTerminal(ctx, &terminal, started)
	return terminal
}

func (p *Pipeline) emit(ctx context.Context, event snowpush.Event) {
	if p.formatter != nil {
		message, warning := p.formatter(event)
		if message != "" && p.onFormatted != nil {
			p.callFormatted(ctx, FormattedEvent{Event: event, Message: message, Warning: warning})
		}
	}
	// Bus.Emit isolates each subscriber error/panic and waits for every sibling
	// to settle. Such errors deliberately do not change terminal accounting.
	p.Events.Emit(ctx, event.CommonFields().Kind, event)
}

func (p *Pipeline) finishTerminal(ctx context.Context, terminal *Terminal, started time.Time) {
	terminal.Elapsed = time.Since(started)
	if p.onTerminal == nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			p.reportError(fmt.Errorf("snowluma pipeline: terminal hook panic: %v", recovered))
		}
	}()
	p.onTerminal(ctx, *terminal)
}

func (p *Pipeline) callFormatted(ctx context.Context, event FormattedEvent) {
	defer func() {
		if recovered := recover(); recovered != nil {
			p.reportError(fmt.Errorf("snowluma pipeline: formatting hook panic: %v", recovered))
		}
	}()
	p.onFormatted(ctx, event)
}

func (p *Pipeline) reportError(err error) {
	if p == nil || p.onError == nil || err == nil {
		return
	}
	p.errorMu.Lock()
	defer p.errorMu.Unlock()
	defer func() { _ = recover() }()
	p.onError(err)
}

func (p *Pipeline) warnMissingC2CSequence(events []snowpush.Event) {
	if p.onWarning == nil {
		return
	}
	for _, event := range events {
		var kind string
		var from, sequence, timestamp int64
		authoritative := true
		switch typed := event.(type) {
		case *snowpush.FriendMessage:
			kind = typed.Kind
			from = typed.SenderUin
			sequence = typed.ClientSeq
			if sequence == 0 {
				sequence = typed.MsgSeq
			}
			timestamp = typed.Time
			authoritative = typed.SequenceAuthoritative
		case *snowpush.TempMessage:
			kind = typed.Kind
			from = typed.SenderUin
			sequence = typed.ClientSeq
			if sequence == 0 {
				sequence = typed.MsgSeq
			}
			timestamp = typed.Time
			authoritative = typed.SequenceAuthoritative
		}
		if kind == "" || authoritative {
			continue
		}
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					p.reportError(fmt.Errorf("snowluma pipeline: warning hook panic: %v", recovered))
				}
			}()
			p.onWarning(fmt.Sprintf(
				"c2c message omitted NT sequence; keeping non-authoritative client sequence (kind=%s from=%s clientSeq=%s time=%s)",
				kind, strconv.FormatInt(from, 10), strconv.FormatInt(sequence, 10), strconv.FormatInt(timestamp, 10),
			))
		}()
	}
}

// WaitRefresh waits for roster work already triggered by this pipeline. Fresh
// work may be triggered by later packets after this method returns.
func (p *Pipeline) WaitRefresh() {
	if p != nil && p.Dispatcher != nil {
		p.Dispatcher.WaitRefresh()
	}
}
