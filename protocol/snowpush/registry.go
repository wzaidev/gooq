package snowpush

import (
	"fmt"
	"sync"
)

// Decoder translates one normalized push context into independent events.
type Decoder func(ctx *Context) ([]Event, error)

// Registry supports registration of one decoder for multiple msgTypes. A
// duplicate route is always an error, including duplicates within one call.
type Registry struct {
	mu       sync.RWMutex
	decoders map[int64]Decoder
	onError  func(error)
}

func NewRegistry(onError ...func(error)) *Registry {
	r := &Registry{decoders: make(map[int64]Decoder)}
	if len(onError) != 0 {
		r.onError = onError[0]
	}
	return r
}

func (r *Registry) Register(msgType int64, decoder Decoder) error {
	return r.RegisterMany([]int64{msgType}, decoder)
}

func (r *Registry) RegisterMany(msgTypes []int64, decoder Decoder) error {
	if decoder == nil {
		return fmt.Errorf("snowpush: nil decoder")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := make(map[int64]struct{}, len(msgTypes))
	for _, msgType := range msgTypes {
		if _, ok := seen[msgType]; ok {
			return fmt.Errorf("snowpush: msgType %d already registered", msgType)
		}
		seen[msgType] = struct{}{}
		if _, exists := r.decoders[msgType]; exists {
			return fmt.Errorf("snowpush: msgType %d already registered", msgType)
		}
	}
	// Validate the complete list before changing the registry so a failed
	// multi-route registration cannot leave a partial parser installed.
	for _, msgType := range msgTypes {
		r.decoders[msgType] = decoder
	}
	return nil
}

// Decode is the graceful live-push path. Decoder failures are reported to the
// optional error hook and produce no events, matching SnowLuma decode().
func (r *Registry) Decode(ctx *Context) []Event {
	events, err := r.DecodeOrThrow(ctx)
	if err != nil {
		if r.onError != nil {
			r.onError(err)
		}
		return nil
	}
	return events
}

// DecodeOrThrow preserves decoder failures for diagnostics, tests and history.
func (r *Registry) DecodeOrThrow(ctx *Context) ([]Event, error) {
	if ctx == nil {
		return nil, nil
	}
	r.mu.RLock()
	decoder := r.decoders[ctx.Head.MsgType]
	r.mu.RUnlock()
	if decoder == nil {
		return nil, nil
	}
	events, err := decoder(ctx)
	if err != nil {
		return nil, fmt.Errorf("snowpush: decoder msgType=%d subType=%d sequence=%d: %w", ctx.Head.MsgType, ctx.Head.SubType, ctx.Head.Sequence, err)
	}
	return events, nil
}

// NewDefaultRegistry installs all SnowLuma msg-push routes owned by this
// package. Registration is deterministic; a failure indicates programmer error.
func NewDefaultRegistry() *Registry {
	r := NewRegistry()
	must := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	must(r.Register(PkgGroupMemberJoin, DecodeGroupMemberJoin))
	must(r.Register(PkgGroupMemberLeave, DecodeGroupMemberLeave))
	must(r.Register(PkgGroupSelfJoined, DecodeGroupSelfJoined))
	must(r.Register(PkgGroupAdmin, DecodeGroupAdmin))
	must(r.Register(PkgGroupJoinRequest, DecodeGroupJoinRequest))
	must(r.Register(PkgGroupRequestInvitation, DecodeGroupInvitation))
	must(r.Register(PkgGroupInvite, DecodeGroupInvite))
	must(r.Register(PkgEvent0x210, DecodeEvent0x210))
	must(r.Register(PkgEvent0x2dc, DecodeEvent0x2dc))
	must(r.Register(PkgGroupMessage, DecodeGroupMessage))
	must(r.Register(PkgTempMessage, DecodeTempMessage))
	must(r.RegisterMany([]int64{
		PkgForwardFakePrivateMessage,
		PkgPrivateMessage,
		PkgPrivateRecordMessage,
		PkgPrivateFileMessage,
	}, DecodeFriendMessage))
	return r
}

// Parser combines context construction, pre-dispatch dedup, registry decoding
// and post-decode message filtering.
type Parser struct {
	Registry *Registry
	Deps     Dependencies
}

func NewParser(deps Dependencies) *Parser {
	p := &Parser{Registry: NewDefaultRegistry(), Deps: deps}
	p.Registry.onError = deps.OnError
	return p
}

func (p *Parser) Parse(pkt Packet) []Event {
	events, err := p.ParseOrThrow(pkt)
	if err != nil {
		if p.Deps.OnError != nil {
			p.Deps.OnError(err)
		}
		return nil
	}
	return events
}

func (p *Parser) ParseOrThrow(pkt Packet) ([]Event, error) {
	ctx, err := BuildContext(pkt, p.Deps)
	if err != nil || ctx == nil {
		return nil, err
	}
	if p.Deps.Dedup != nil {
		duplicate, err := p.Deps.Dedup.Duplicate(ctx)
		if err != nil {
			return nil, fmt.Errorf("snowpush: dedup: %w", err)
		}
		if duplicate {
			return nil, nil
		}
	}
	events, err := p.Registry.DecodeOrThrow(ctx)
	if err != nil {
		return nil, err
	}
	return p.filterMessages(ctx, events), nil
}

func (p *Parser) filterMessages(ctx *Context, events []Event) []Event {
	out := make([]Event, 0, len(events))
	for _, event := range events {
		message, ok := event.(MessageEvent)
		if !ok {
			out = append(out, event)
			continue
		}
		decision := classify(ctx, message.messageElements())
		switch decision {
		case DropControl, DropReceipt, DropBlank:
			continue
		case KeepUndecoded:
			if p.Deps.OnUndecoded != nil {
				p.Deps.OnUndecoded(ctx, event)
			}
		}
		out = append(out, event)
	}
	return out
}

func classify(ctx *Context, elements []Element) MessageDecision {
	if ctx.Deps.Filter == nil {
		return Keep
	}
	return ctx.Deps.Filter.ClassifyMessage(ctx, elements)
}

func keepDecodedMessage(ctx *Context, elements []Element) bool {
	decision := classify(ctx, elements)
	if decision == DropControl || decision == DropReceipt || decision == DropBlank {
		return false
	}
	return true
}
