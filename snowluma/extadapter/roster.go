package extadapter

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/wzaidev/gooq/protocol/ext"
	"github.com/wzaidev/gooq/snowluma/identity"
)

const DefaultMemberListTTL = time.Minute

// FetchGroupList retrieves and observes the account's joined-group roster.
// Group metadata is committed only after the complete response has decoded.
func (a *Adapter) FetchGroupList(ctx context.Context) ([]identity.Group, error) {
	if a == nil || a.runtime == nil {
		return nil, errors.New("snowluma ext roster: nil adapter")
	}
	response, err := ext.FetchGroupList.Invoke(ctx, a.runtime, ext.NoInput{})
	if err != nil {
		return nil, err
	}
	rawGroups := ext.Messages(response, "groups")
	groups := make([]identity.Group, 0, len(rawGroups))
	for _, raw := range rawGroups {
		info := ext.Message(raw, "info")
		custom := ext.Message(raw, "customInfo")
		groups = append(groups, identity.Group{
			GroupID:     uint64(ext.Uint32(raw, "groupUin")),
			GroupName:   ext.String(info, "groupName"),
			Remark:      ext.String(custom, "remark"),
			MemberCount: uint64(ext.Uint32(info, "memberCount")),
			MemberMax:   uint64(ext.Uint32(info, "memberMax")),
		})
	}
	if err := a.identity.RememberGroups(groups); err != nil {
		return nil, fmt.Errorf("snowluma ext roster: remember groups: %w", err)
	}
	return groups, nil
}

type memberRefresh struct {
	done chan struct{}
	err  error
}

// RosterRefresher binds the packet pipeline's side-effect-only roster ports to
// real extension calls. Member refreshes are single-flight per group and reuse
// a successful result for one minute; failures are never cached as success.
type RosterRefresher struct {
	adapter *Adapter
	ttl     time.Duration
	now     func() time.Time

	mu        sync.Mutex
	active    map[int64]*memberRefresh
	refreshed map[int64]time.Time
}

func NewRosterRefresher(adapter *Adapter) *RosterRefresher {
	return &RosterRefresher{
		adapter: adapter, ttl: DefaultMemberListTTL, now: time.Now,
		active: make(map[int64]*memberRefresh), refreshed: make(map[int64]time.Time),
	}
}

func (r *RosterRefresher) FetchGroupList(ctx context.Context) error {
	if r == nil || r.adapter == nil {
		return errors.New("snowluma ext roster: group-list refresher is unavailable")
	}
	_, err := r.adapter.FetchGroupList(ctx)
	return err
}

func (r *RosterRefresher) FetchGroupMemberList(ctx context.Context, groupID int64) error {
	if r == nil || r.adapter == nil {
		return errors.New("snowluma ext roster: member-list refresher is unavailable")
	}
	if groupID <= 0 {
		return fmt.Errorf("snowluma ext roster: invalid group %d", groupID)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		r.mu.Lock()
		if r.ttl > 0 {
			if refreshed, ok := r.refreshed[groupID]; ok && r.now().Sub(refreshed) < r.ttl {
				r.mu.Unlock()
				return nil
			}
		}
		if running := r.active[groupID]; running != nil {
			done := running.done
			r.mu.Unlock()
			select {
			case <-done:
				r.mu.Lock()
				err := running.err
				r.mu.Unlock()
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		running := &memberRefresh{done: make(chan struct{})}
		r.active[groupID] = running
		r.mu.Unlock()

		members, err := r.adapter.FetchGroupMemberList(ctx, uint64(groupID))
		if err == nil {
			if rememberErr := r.adapter.identity.RememberGroupMembers(uint64(groupID), members); rememberErr != nil {
				err = fmt.Errorf("snowluma ext roster: remember members for %d: %w", groupID, rememberErr)
			}
		}

		r.mu.Lock()
		running.err = err
		delete(r.active, groupID)
		if err == nil {
			r.refreshed[groupID] = r.now()
		}
		close(running.done)
		r.mu.Unlock()
		return err
	}
}
