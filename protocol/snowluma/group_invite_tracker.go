package snowluma

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	// GroupInvitePairWindowMilliseconds is the pairing window for notices and
	// cards. An entry expires when now >= expiresAt, so exactly 3000 ms is late.
	GroupInvitePairWindowMilliseconds int64 = 3_000
	// MaxTrackedGroupInvites independently bounds cards, notices and unpaired
	// pairing records using oldest-first eviction.
	MaxTrackedGroupInvites = 1_024
)

var (
	ErrAmbiguousSelfInvite         = errors.New("snowluma: multiple pending self invitations share this flag")
	ErrAmbiguousInviteCardSequence = errors.New("snowluma: multiple groups match this invitation card sequence")
)

// GroupInviteTrackerOptions supplies a millisecond clock for deterministic
// pairing. Nil uses time.Now().UnixMilli.
type GroupInviteTrackerOptions struct {
	Now func() int64
}

// SelfInviteNotice records the approval sequence learned from a later private
// invitation card. Ambiguous legacy flags fail closed instead of approving an
// arbitrary request.
type SelfInviteNotice struct {
	CardSequence *int64
	Ambiguous    bool
}

type groupInviteCard struct {
	groupID  int64
	sequence int64
}

type unpairedInvite struct {
	key       string
	notice    *SelfInviteNotice
	source    string
	expiresAt int64
}

// GroupInviteTracker is account-local state for pairing an MSF self-invite
// notice with its private qun.invite card. Its methods are safe for concurrent
// packet and approval callers.
type GroupInviteTracker struct {
	mu  sync.Mutex
	now func() int64

	cards       map[string]groupInviteCard
	cardOrder   []string
	notices     map[string]*SelfInviteNotice
	noticeOrder []string
	unpaired    []unpairedInvite
}

// NewGroupInviteTracker constructs an empty tracker. At most one options value
// is accepted.
func NewGroupInviteTracker(options ...GroupInviteTrackerOptions) *GroupInviteTracker {
	if len(options) > 1 {
		panic("snowluma: NewGroupInviteTracker accepts at most one options value")
	}
	var option GroupInviteTrackerOptions
	if len(options) == 1 {
		option = options[0]
	}
	now := option.Now
	if now == nil {
		now = func() int64 { return time.Now().UnixMilli() }
	}
	return &GroupInviteTracker{
		now: now, cards: make(map[string]groupInviteCard), notices: make(map[string]*SelfInviteNotice),
		cardOrder: make([]string, 0), noticeOrder: make([]string, 0), unpaired: make([]unpairedInvite, 0),
	}
}

// ReceiveNotice records a self invitation and reports whether its legacy event
// should be emitted. A notice paired to an earlier card is suppressed.
func (t *GroupInviteTracker) ReceiveNotice(groupID int64, uid string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := fmt.Sprintf("%d:%s", groupID, uid)
	notice := &SelfInviteNotice{}
	if _, paired := t.pairLocked(key, "notice", notice); paired {
		return false
	}
	// Repeated notices are not deduplicated: their identical legacy flag would
	// be ambiguous unless a card supplies an authoritative sequence.
	t.noticeOrder = rememberInvite(t.notices, t.noticeOrder, key, notice)
	return true
}

// ReceiveCard records an invitation card and reports whether its derived event
// should be emitted. A non-empty uid enables notice pairing. Duplicate cards
// (same group and sequence) and cards paired to an earlier notice are suppressed.
func (t *GroupInviteTracker) ReceiveCard(groupID, sequence int64, uid string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := fmt.Sprintf("%d:%d", groupID, sequence)
	if _, duplicate := t.cards[key]; duplicate {
		return false
	}
	var paired *unpairedInvite
	if uid != "" {
		paired, _ = t.pairLocked(fmt.Sprintf("%d:%s", groupID, uid), "card", nil)
	}
	if paired != nil && paired.notice != nil {
		sequenceCopy := sequence
		paired.notice.CardSequence = &sequenceCopy
	}
	t.cardOrder = rememberInvite(t.cards, t.cardOrder, key, groupInviteCard{groupID: groupID, sequence: sequence})
	return paired == nil
}

func (t *GroupInviteTracker) pairLocked(key, source string, notice *SelfInviteNotice) (*unpairedInvite, bool) {
	now := t.now()
	kept := t.unpaired[:0]
	for _, entry := range t.unpaired {
		if entry.expiresAt > now {
			kept = append(kept, entry)
		}
	}
	t.unpaired = kept
	match := -1
	for i := range t.unpaired {
		if t.unpaired[i].key == key && t.unpaired[i].source != source {
			match = i
			break
		}
	}
	if match >= 0 {
		entry := t.unpaired[match]
		copy(t.unpaired[match:], t.unpaired[match+1:])
		t.unpaired = t.unpaired[:len(t.unpaired)-1]
		return &entry, true
	}
	if len(t.unpaired) >= MaxTrackedGroupInvites {
		copy(t.unpaired, t.unpaired[1:])
		t.unpaired = t.unpaired[:len(t.unpaired)-1]
	}
	if notice != nil {
		for _, entry := range t.unpaired {
			if entry.key == key && entry.source == "notice" {
				notice.Ambiguous = true
				break
			}
		}
	}
	t.unpaired = append(t.unpaired, unpairedInvite{
		key: key, source: source, notice: notice, expiresAt: now + GroupInvitePairWindowMilliseconds,
	})
	return nil, false
}

// GetSelfInviteNotice returns a snapshot of the latest notice for a legacy flag.
func (t *GroupInviteTracker) GetSelfInviteNotice(groupID int64, uid string) (SelfInviteNotice, bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	notice := t.notices[fmt.Sprintf("%d:%s", groupID, uid)]
	if notice == nil {
		return SelfInviteNotice{}, false, nil
	}
	copy := *notice
	if notice.CardSequence != nil {
		sequence := *notice.CardSequence
		copy.CardSequence = &sequence
	}
	if copy.Ambiguous {
		return SelfInviteNotice{}, false, ErrAmbiguousSelfInvite
	}
	return copy, true, nil
}

// SelfInviteApprovalSequence resolves the card sequence required by OIDB
// 0x10c8 for a previously emitted legacy self-invite flag.
func (t *GroupInviteTracker) SelfInviteApprovalSequence(groupID int64, uid string) (int64, bool, error) {
	notice, found, err := t.GetSelfInviteNotice(groupID, uid)
	if err != nil || !found || notice.CardSequence == nil || *notice.CardSequence == 0 {
		return 0, false, err
	}
	return *notice.CardSequence, true, nil
}

// GetCardSequence returns the most recently remembered card for a group.
func (t *GroupInviteTracker) GetCardSequence(groupID int64) (int64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var sequence int64
	found := false
	for _, key := range t.cardOrder {
		card, exists := t.cards[key]
		if exists && card.groupID == groupID {
			sequence, found = card.sequence, true
		}
	}
	return sequence, found
}

// FindCardGroup resolves a card sequence, optionally constrained to one group.
// Without a group hint, matches in multiple groups are rejected as ambiguous.
func (t *GroupInviteTracker) FindCardGroup(sequence int64, groupID ...int64) (int64, bool, error) {
	if len(groupID) > 1 {
		return 0, false, errors.New("snowluma: multiple group hints for invitation card lookup")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(groupID) == 1 {
		card, found := t.cards[fmt.Sprintf("%d:%d", groupID[0], sequence)]
		return card.groupID, found, nil
	}
	var match int64
	found := false
	for _, key := range t.cardOrder {
		card, exists := t.cards[key]
		if !exists || card.sequence != sequence {
			continue
		}
		if found && match != card.groupID {
			return 0, false, ErrAmbiguousInviteCardSequence
		}
		match, found = card.groupID, true
	}
	return match, found, nil
}

func rememberInvite[T any](entries map[string]T, order []string, key string, value T) []string {
	if _, exists := entries[key]; exists {
		delete(entries, key)
		for i, existing := range order {
			if existing == key {
				copy(order[i:], order[i+1:])
				order = order[:len(order)-1]
				break
			}
		}
	}
	if len(entries) >= MaxTrackedGroupInvites && len(order) > 0 {
		oldest := order[0]
		delete(entries, oldest)
		copy(order, order[1:])
		order = order[:len(order)-1]
	}
	entries[key] = value
	return append(order, key)
}
