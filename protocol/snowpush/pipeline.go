package snowpush

import (
	"context"
	"fmt"
	"sync"
)

// GroupMemberCardUpdater self-heals an existing member cache from message
// traffic. Implementations should not invent a member when the lookup missed.
type GroupMemberCardUpdater interface {
	UpdateGroupMemberCard(ctx context.Context, groupId, uin int64, card string) error
}

// IdentityEffects is the integration point for request/member/friend identity
// observations and role/remark roster patches owned by the application.
type IdentityEffects interface {
	RememberEvent(ctx context.Context, event Event) error
}

// GroupInvitePipeline owns request-inbox enrichment, self-invite/card dedup and
// approval-flag handling. Returned nil suppresses the push; returned events are
// emitted in place of the original notice.
type GroupInvitePipeline interface {
	ProcessGroupInvite(ctx context.Context, event *GroupInvite) ([]Event, error)
}

// FriendInvitePipeline derives a group invitation from a friend message's card.
type FriendInvitePipeline interface {
	DeriveGroupInvites(ctx context.Context, event *FriendMessage) ([]Event, error)
}

// UinRefresher resolves unresolved join identities before dispatch. Failures
// are degraded through OnError and never erase the original event.
type UinRefresher interface {
	ResolveUin(ctx context.Context, uid string, groupId int64) (int64, error)
}

type UinRefresherFunc func(ctx context.Context, uid string, groupId int64) (int64, error)

func (f UinRefresherFunc) ResolveUin(ctx context.Context, uid string, groupId int64) (int64, error) {
	return f(ctx, uid, groupId)
}

// DispatchStage distinguishes request enrichment failures from failures while
// applying an event's ordinary side effects. Both remain observable to the
// account pipeline's terminal report.
type DispatchStage string

const (
	DispatchStageEnrichment DispatchStage = "enrichment"
	DispatchStageDispatch   DispatchStage = "dispatch"
)

// DispatchError preserves the failed stage without requiring callers to parse
// an error string. Partial event output remains meaningful to the caller.
type DispatchError struct {
	Stage DispatchStage
	Err   error
}

func (e *DispatchError) Error() string { return e.Err.Error() }
func (e *DispatchError) Unwrap() error { return e.Err }

// RosterRefresher performs the two roster side effects used by packet-pipeline.
type RosterRefresher interface {
	FetchGroupList(ctx context.Context) error
	FetchGroupMemberList(ctx context.Context, groupId int64) error
}

// RefreshCoalescer coalesces concurrent roster refreshes by group. A second
// trigger while work is active returns false and starts no duplicate request.
type RefreshCoalescer struct {
	refresher RosterRefresher
	groups    GroupFinder
	onError   func(error)

	mu      sync.Mutex
	active  map[int64]struct{}
	running int
	idle    chan struct{}
}

func NewRefreshCoalescer(refresher RosterRefresher, groups GroupFinder, onError func(error)) *RefreshCoalescer {
	return &RefreshCoalescer{refresher: refresher, groups: groups, onError: onError, active: make(map[int64]struct{})}
}

func (c *RefreshCoalescer) Trigger(ctx context.Context, groupId int64, refreshGroupList bool) bool {
	if c == nil || c.refresher == nil || groupId <= 0 {
		return false
	}
	c.mu.Lock()
	if _, exists := c.active[groupId]; exists {
		c.mu.Unlock()
		return false
	}
	if c.running == 0 {
		c.idle = make(chan struct{})
	}
	c.active[groupId] = struct{}{}
	c.running++
	c.mu.Unlock()

	// Roster maintenance outlives a short dispatch context, just as the source
	// pipeline's fire-and-forget task does. WithoutCancel retains values/tracing.
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx := context.WithoutCancel(ctx)
	go func() {
		defer func() {
			c.mu.Lock()
			delete(c.active, groupId)
			c.running--
			if c.running == 0 && c.idle != nil {
				close(c.idle)
			}
			c.mu.Unlock()
		}()
		if refreshGroupList {
			// Group-list failure is non-fatal; membership may still be usable.
			if err := c.refresher.FetchGroupList(runCtx); err != nil && c.onError != nil {
				c.onError(fmt.Errorf("snowpush: refresh group list for %d: %w", groupId, err))
			}
		}
		if c.groups != nil {
			if _, exists := c.groups.FindGroup(groupId); !exists {
				return
			}
		}
		if err := c.refresher.FetchGroupMemberList(runCtx, groupId); err != nil && c.onError != nil {
			c.onError(fmt.Errorf("snowpush: refresh members for %d: %w", groupId, err))
		}
	}()
	return true
}

func (c *RefreshCoalescer) Wait() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.running == 0 {
		c.mu.Unlock()
		return
	}
	idle := c.idle
	c.mu.Unlock()
	<-idle
}

func (c *RefreshCoalescer) Pending(groupId int64) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	_, ok := c.active[groupId]
	c.mu.Unlock()
	return ok
}

// Dispatcher implements event-derived behavior without owning an event bus.
// The returned slice contains original and derived events in dispatch order.
type Dispatcher struct {
	Deps Dependencies

	refreshMu       sync.Mutex
	Cards           GroupMemberCardUpdater
	IdentityEffects IdentityEffects
	GroupInvites    GroupInvitePipeline
	FriendInvites   FriendInvitePipeline
	UinResolver     UinRefresher
	Refresher       RosterRefresher
	Refresh         *RefreshCoalescer
}

func NewDispatcher(deps Dependencies) *Dispatcher {
	return &Dispatcher{Deps: deps}
}

func (d *Dispatcher) refreshCoalescer() *RefreshCoalescer {
	d.refreshMu.Lock()
	defer d.refreshMu.Unlock()
	if d.Refresh != nil {
		return d.Refresh
	}
	if d.Refresher == nil {
		return nil
	}
	d.Refresh = NewRefreshCoalescer(d.Refresher, d.Deps.Groups, d.Deps.OnError)
	return d.Refresh
}

func (d *Dispatcher) Dispatch(ctx context.Context, events []Event) ([]Event, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	out := make([]Event, 0, len(events))
	for _, event := range events {
		switch typed := event.(type) {
		case *GroupInvite:
			if d.GroupInvites != nil {
				replacements, err := d.GroupInvites.ProcessGroupInvite(ctx, typed)
				if err != nil {
					return out, &DispatchError{Stage: DispatchStageEnrichment, Err: fmt.Errorf("snowpush: group invite pipeline: %w", err)}
				}
				for _, replacement := range replacements {
					if err := d.dispatchOne(ctx, replacement, &out); err != nil {
						return out, err
					}
				}
				continue
			}
		case *GroupMemberJoin:
			d.resolveJoinCache(typed)
			d.resolveJoinIdentity(ctx, typed)
		case *GroupMemberLeave:
			d.resolveLeaveCache(typed)
		}
		if err := d.dispatchOne(ctx, event, &out); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (d *Dispatcher) cachedUIN(uid string, groupID int64) int64 {
	if uid == "" || d.Deps.Identity == nil {
		return 0
	}
	uin, ok := d.Deps.Identity.FindUinByUid(uid, groupID)
	if !ok || uin <= 0 {
		return 0
	}
	return uin
}

func (d *Dispatcher) resolveJoinCache(event *GroupMemberJoin) {
	if event.GroupId <= 0 {
		return
	}
	if event.UserUin <= 0 {
		event.UserUin = d.cachedUIN(event.UserUid, event.GroupId)
	}
	if event.OperatorUin <= 0 {
		event.OperatorUin = d.cachedUIN(event.OperatorUid, event.GroupId)
	}
	if event.InvitorUin <= 0 {
		event.InvitorUin = d.cachedUIN(event.InvitorUid, event.GroupId)
	}
}

func (d *Dispatcher) resolveLeaveCache(event *GroupMemberLeave) {
	if event.GroupId <= 0 {
		return
	}
	if event.UserUin <= 0 {
		event.UserUin = d.cachedUIN(event.UserUid, event.GroupId)
	}
	if event.OperatorUin <= 0 {
		event.OperatorUin = d.cachedUIN(event.OperatorUid, event.GroupId)
	}
}

func (d *Dispatcher) resolveJoinIdentity(ctx context.Context, event *GroupMemberJoin) {
	if d.UinResolver == nil || event.GroupId <= 0 {
		return
	}
	type lookup struct {
		uid string
		uin int64
		err error
	}
	lookups := make([]string, 0, 2)
	if event.UserUin <= 0 && event.UserUid != "" {
		lookups = append(lookups, event.UserUid)
	}
	if event.InvitorUin <= 0 && event.InvitorUid != "" {
		lookups = append(lookups, event.InvitorUid)
	}
	if len(lookups) == 0 {
		d.resolveJoinCache(event)
		return
	}
	results := make(chan lookup, len(lookups))
	var wait sync.WaitGroup
	wait.Add(len(lookups))
	for _, uid := range lookups {
		uid := uid
		go func() {
			defer wait.Done()
			uin, err := d.UinResolver.ResolveUin(ctx, uid, event.GroupId)
			results <- lookup{uid: uid, uin: uin, err: err}
		}()
	}
	wait.Wait()
	close(results)
	resolved := make(map[string]int64, len(lookups))
	for result := range results {
		if result.err != nil {
			if d.Deps.OnError != nil {
				d.Deps.OnError(fmt.Errorf("snowpush: resolve group join identity uid=%s: %w", result.uid, result.err))
			}
			continue
		}
		if result.uin > 0 {
			resolved[result.uid] = result.uin
		}
	}
	if event.UserUin <= 0 {
		event.UserUin = resolved[event.UserUid]
	}
	if event.InvitorUin <= 0 {
		event.InvitorUin = resolved[event.InvitorUid]
	}
	d.resolveJoinCache(event)
}

func (d *Dispatcher) dispatchOne(ctx context.Context, event Event, out *[]Event) error {
	var cardBefore string
	var knownMember bool
	if message, ok := event.(*GroupMessage); ok && d.Deps.Members != nil {
		if member, found := d.Deps.Members.FindGroupMember(message.GroupId, message.SenderUin); found {
			cardBefore = member.Card
			knownMember = true
		}
	}

	if d.IdentityEffects != nil {
		if err := d.IdentityEffects.RememberEvent(ctx, event); err != nil {
			return &DispatchError{Stage: DispatchStageDispatch, Err: fmt.Errorf("snowpush: identity side effect for %s: %w", event.CommonFields().Kind, err)}
		}
	}

	if message, ok := event.(*GroupMessage); ok {
		if knownMember && d.Cards != nil && message.SenderCard != cardBefore {
			if err := d.Cards.UpdateGroupMemberCard(ctx, message.GroupId, message.SenderUin, message.SenderCard); err != nil {
				return &DispatchError{Stage: DispatchStageDispatch, Err: fmt.Errorf("snowpush: update group card: %w", err)}
			}
		}
		*out = append(*out, event)
		if cardBefore != "" && message.SenderCard != "" && cardBefore != message.SenderCard {
			*out = append(*out, &GroupCardChange{
				Common:  common("group_card_change", message.Time, message.SelfUin),
				GroupId: message.GroupId,
				UserUin: message.SenderUin,
				CardNew: message.SenderCard,
				CardOld: cardBefore,
			})
		}
	} else {
		*out = append(*out, event)
	}

	if friend, ok := event.(*FriendMessage); ok && d.FriendInvites != nil && friend.SenderUin != friend.SelfUin {
		derived, err := d.FriendInvites.DeriveGroupInvites(ctx, friend)
		if err != nil {
			return &DispatchError{Stage: DispatchStageDispatch, Err: fmt.Errorf("snowpush: friend invite pipeline: %w", err)}
		}
		for _, invitation := range derived {
			if err := d.dispatchOne(ctx, invitation, out); err != nil {
				return err
			}
		}
	}
	d.triggerRefresh(ctx, event)
	return nil
}

func (d *Dispatcher) triggerRefresh(ctx context.Context, event Event) {
	coalescer := d.refreshCoalescer()
	if coalescer == nil {
		return
	}
	groupId := int64(0)
	refreshGroups := false
	switch typed := event.(type) {
	case *GroupMemberJoin:
		groupId = typed.GroupId
		refreshGroups = (typed.UserUin > 0 && typed.UserUin == typed.SelfUin) || (typed.UserUid != "" && typed.UserUid == d.Deps.SelfUid)
		if d.Deps.Groups != nil {
			if _, exists := d.Deps.Groups.FindGroup(groupId); !exists {
				refreshGroups = true
			}
		}
	case *GroupMemberLeave:
		groupId = typed.GroupId
	case *GroupAdmin:
		groupId = typed.GroupId
	default:
		return
	}
	coalescer.Trigger(ctx, groupId, refreshGroups)
}

// WaitRefresh waits for all coalesced roster work started by this dispatcher.
func (d *Dispatcher) WaitRefresh() {
	d.refreshMu.Lock()
	refresh := d.Refresh
	d.refreshMu.Unlock()
	if refresh != nil {
		refresh.Wait()
	}
}
