package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

var defaultRetryDelays = []time.Duration{
	100 * time.Millisecond,
	500 * time.Millisecond,
	2 * time.Second,
	10 * time.Second,
	30 * time.Second,
}

// Fetcher resolves profiles after all local UID/UIN layers miss. Optional
// capabilities are discovered through UIDProfileFetcher and GroupRosterFetcher.
type Fetcher interface {
	FetchProfile(context.Context, uint64) (Profile, error)
}

type UIDProfileFetcher interface {
	FetchProfileByUID(context.Context, string) (Profile, error)
}

type GroupRosterFetcher interface {
	FetchGroupMemberList(context.Context, uint64) ([]GroupMember, error)
}

type pendingWrite struct {
	id    uint64
	label string
	data  []byte
}

type requestKind uint8

const (
	requestFlush requestKind = iota + 1
	requestClose
)

type persistenceRequest struct {
	kind requestKind
	done chan error
}

// Service is the account-local authoritative in-memory identity store. Its
// optional JSON persistence is rebuildable and never rolls back observations.
type Service struct {
	selfUINText string
	selfUIN     uint64

	mu          sync.RWMutex
	uinByUID    map[string]uint64
	uidByUIN    map[uint64]string
	friends     map[uint64]Friend
	groups      map[uint64]Group
	members     map[uint64]map[uint64]GroupMember
	profiles    map[uint64]Profile
	selfProfile *Profile
	fetcher     Fetcher

	store           SnapshotStore
	retryDelays     []time.Duration
	queue           []pendingWrite
	nextWriteID     uint64
	wake            chan struct{}
	requests        chan persistenceRequest
	closeDone       chan struct{}
	closing         bool
	closed          bool
	closeErr        error
	suspended       bool
	retryAttempt    int
	nextRetryAt     *time.Time
	lastFailedLabel string
	lastError       string
	lastFailureAt   *time.Time
	abandonedWrites uint64
	skippedWrites   uint64
}

// Option customizes retry behavior. Production callers normally use the
// SnowLuma defaults; short delays are useful for deterministic tests.
type Option func(*Service)

func WithRetryDelays(delays ...time.Duration) Option {
	copied := append([]time.Duration(nil), delays...)
	return func(s *Service) {
		s.retryDelays = copied
	}
}

// NewMemory constructs an identity service without persistence.
func NewMemory(uin string) *Service {
	service, _ := New(context.Background(), uin, nil)
	return service
}

// OpenForUIN opens dataRoot/uin/snowluma_identity.json.
func OpenForUIN(ctx context.Context, uin, dataRoot string, options ...Option) (*Service, error) {
	normalized, ok := NormalizeUIN(uin)
	if !ok {
		return nil, fmt.Errorf("identity: %w %q", ErrInvalidUIN, uin)
	}
	if dataRoot == "" {
		dataRoot = "data"
	}
	name := strconv.FormatUint(normalized, 10)
	store, err := NewJSONStore(filepath.Join(dataRoot, name, "snowluma_identity.json"))
	if err != nil {
		return nil, err
	}
	return New(ctx, uin, store, options...)
}

// New loads an optional snapshot synchronously and starts the bounded writer.
func New(ctx context.Context, uin string, store SnapshotStore, options ...Option) (*Service, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	self, _ := NormalizeUIN(uin)
	s := &Service{
		selfUINText: NormalizeUID(uin),
		selfUIN:     self,
		uinByUID:    make(map[string]uint64),
		uidByUIN:    make(map[uint64]string),
		friends:     make(map[uint64]Friend),
		groups:      make(map[uint64]Group),
		members:     make(map[uint64]map[uint64]GroupMember),
		profiles:    make(map[uint64]Profile),
		store:       store,
		retryDelays: append([]time.Duration(nil), defaultRetryDelays...),
		wake:        make(chan struct{}, 1),
		requests:    make(chan persistenceRequest, 16),
		closeDone:   make(chan struct{}),
	}
	for _, option := range options {
		if option != nil {
			option(s)
		}
	}
	if store != nil {
		data, err := store.Load(ctx)
		if err != nil {
			return nil, fmt.Errorf("identity: initialize snapshot: %w", err)
		}
		if len(data) > 0 {
			if err := s.loadSnapshot(data); err != nil {
				return nil, err
			}
		}
		go s.runPersistence()
	}
	return s, nil
}

func (s *Service) UIN() uint64       { return s.selfUIN }
func (s *Service) UINString() string { return s.selfUINText }
func (s *Service) Persistent() bool  { return s.store != nil }

func (s *Service) SetFetcher(fetcher Fetcher) {
	s.mu.Lock()
	s.fetcher = fetcher
	s.mu.Unlock()
}

func (s *Service) currentFetcher() Fetcher {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.fetcher
}

func (s *Service) SelfProfile() (Profile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.selfProfile == nil {
		return Profile{}, false
	}
	return *s.selfProfile, true
}

func (s *Service) SelfUID() string {
	if profile, ok := s.SelfProfile(); ok && profile.UID != "" {
		return profile.UID
	}
	if s.selfUIN == 0 {
		return ""
	}
	uid, _ := s.FindUIDByUIN(s.selfUIN)
	return uid
}

// FindUINByUID checks numeric UID protocol identity first, then an optional
// group roster and the global bidirectional index.
func (s *Service) FindUINByUID(uid string, groupHint ...uint64) (uint64, bool) {
	normalized := NormalizeUID(uid)
	if normalized == "" {
		return 0, false
	}
	if numeric, ok := NumericUIDAsUIN(normalized); ok {
		return numeric, true
	}
	groupID, hasGroup := firstGroupHint(groupHint)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if hasGroup {
		if member, ok := s.memberByUIDLocked(groupID, normalized); ok && s.mappingCurrentLocked(member.UID, member.UIN) {
			return member.UIN, true
		}
	}
	uin, ok := s.uinByUID[normalized]
	return uin, ok && uin > 0
}

func (s *Service) FindUIDByUIN(uin uint64, groupHint ...uint64) (string, bool) {
	if uin == 0 {
		return "", false
	}
	groupID, hasGroup := firstGroupHint(groupHint)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if hasGroup {
		if member, ok := s.members[groupID][uin]; ok {
			uid := NormalizeUID(member.UID)
			if uid != "" && s.mappingCurrentLocked(uid, uin) {
				return uid, true
			}
		}
	}
	uid, ok := s.uidByUIN[uin]
	return uid, ok && uid != ""
}

func firstGroupHint(hint []uint64) (uint64, bool) {
	if len(hint) == 0 || hint[0] == 0 {
		return 0, false
	}
	return hint[0], true
}

func (s *Service) memberByUIDLocked(groupID uint64, uid string) (GroupMember, bool) {
	for _, member := range s.members[groupID] {
		if NormalizeUID(member.UID) == uid {
			return member, true
		}
	}
	return GroupMember{}, false
}

// ResolveUID performs roster-first outbound resolution, then profile fallback.
func (s *Service) ResolveUID(ctx context.Context, uin uint64, groupHint ...uint64) (string, error) {
	if uin == 0 {
		return "", fmt.Errorf("identity: %w: %d", ErrInvalidUIN, uin)
	}
	if len(groupHint) > 1 {
		return "", errors.New("identity: multiple group hints")
	}
	if uid, ok := s.FindUIDByUIN(uin, groupHint...); ok {
		return uid, nil
	}
	fetcher := s.currentFetcher()
	if len(groupHint) == 1 && fetcher != nil {
		if rosterFetcher, ok := fetcher.(GroupRosterFetcher); ok {
			// A roster failure is deliberately non-terminal: profile lookup can
			// still resolve the requested identity. Recheck even after an error
			// because a fetcher may have remembered a page before failing.
			members, err := rosterFetcher.FetchGroupMemberList(ctx, groupHint[0])
			if uid, found := s.FindUIDByUIN(uin, groupHint[0]); found {
				return uid, nil
			}
			if err == nil {
				_ = s.RememberGroupMembers(groupHint[0], members)
				if uid, found := s.FindUIDByUIN(uin, groupHint[0]); found {
					return uid, nil
				}
			}
		}
	}
	if fetcher == nil {
		return "", fmt.Errorf("%w for UIN %d: no fetcher", ErrUnresolvedUID, uin)
	}
	profile, err := fetcher.FetchProfile(ctx, uin)
	if err != nil {
		return "", fmt.Errorf("%w for UIN %d: %v", ErrUnresolvedUID, uin, err)
	}
	if profile.UIN == 0 {
		profile.UIN = uin
	}
	_ = s.RememberUserProfile(profile)
	if uid := NormalizeUID(profile.UID); uid != "" {
		return uid, nil
	}
	if uid, ok := s.FindUIDByUIN(uin, groupHint...); ok {
		return uid, nil
	}
	return "", fmt.Errorf("%w for UIN %d", ErrUnresolvedUID, uin)
}

// ResolveUIN is intentionally lossless-but-graceful for inbound events. A miss,
// absent fetcher, or transport failure returns (0, false), never a fabricated
// UIN. Numeric UIDs still resolve synchronously without a network request.
func (s *Service) ResolveUIN(ctx context.Context, uid string, groupHint ...uint64) (uint64, bool) {
	if len(groupHint) > 1 {
		return 0, false
	}
	if uin, ok := s.FindUINByUID(uid, groupHint...); ok {
		return uin, true
	}
	normalized := NormalizeUID(uid)
	if normalized == "" {
		return 0, false
	}
	fetcher := s.currentFetcher()
	byUID, ok := fetcher.(UIDProfileFetcher)
	if !ok {
		return 0, false
	}
	profile, err := byUID.FetchProfileByUID(ctx, normalized)
	if err == nil {
		_ = s.RememberUserProfile(profile)
		if profile.UIN > 0 {
			return profile.UIN, true
		}
	}
	// A fetcher may have observed a valid profile before a later transport or
	// persistence error. That observation is still authoritative in memory.
	return s.FindUINByUID(normalized, groupHint...)
}

// Remember observes a generic request/incoming identity.
func (s *Service) Remember(uid string, uin uint64, source string) error {
	return s.observe("identity", func() {
		s.rememberPairLocked(uid, uin)
	})
}

func (s *Service) RememberRequestIdentity(observation Observation) error {
	return s.observe("request identity", func() {
		s.rememberPairLocked(observation.UID, observation.UIN)
	})
}

func (s *Service) RememberIncomingIdentity(observation Observation) error {
	return s.observe("incoming identity", func() {
		s.rememberPairLocked(observation.UID, observation.UIN)
	})
}

func (s *Service) RememberGroupRequests(requests []GroupRequest) error {
	observed := append([]GroupRequest(nil), requests...)
	return s.observe("group requests", func() {
		for _, request := range observed {
			for _, actor := range []Observation{request.Target, request.Invitor, request.Operator} {
				s.rememberPairLocked(actor.UID, actor.UIN)
			}
		}
	})
}

func (s *Service) RememberFriends(friends []Friend) error {
	observed := append([]Friend(nil), friends...)
	return s.observe("friends", func() {
		s.friends = make(map[uint64]Friend, len(observed))
		for _, friend := range observed {
			friend.UID = NormalizeUID(friend.UID)
			if friend.UIN > 0 {
				s.friends[friend.UIN] = friend
			}
			s.rememberPairLocked(friend.UID, friend.UIN)
		}
	})
}

func (s *Service) RememberGroups(groups []Group) error {
	observed := append([]Group(nil), groups...)
	return s.observe("groups", func() {
		s.groups = make(map[uint64]Group, len(observed))
		for _, group := range observed {
			if group.GroupID > 0 {
				s.groups[group.GroupID] = group
			}
		}
	})
}

func (s *Service) RememberGroupMembers(groupID uint64, members []GroupMember) error {
	if groupID == 0 {
		return errors.New("identity: invalid group id")
	}
	observed := append([]GroupMember(nil), members...)
	return s.observe("group members", func() {
		roster := make(map[uint64]GroupMember, len(observed))
		for _, member := range observed {
			member = cloneGroupMember(member)
			member.UID = NormalizeUID(member.UID)
			if member.UIN > 0 {
				roster[member.UIN] = member
			}
			s.rememberPairLocked(member.UID, member.UIN)
		}
		s.members[groupID] = roster
	})
}

func (s *Service) RememberUserProfile(profile Profile) error {
	profile.UID = NormalizeUID(profile.UID)
	return s.observe("user profile", func() {
		if profile.UIN > 0 {
			s.profiles[profile.UIN] = profile
			if profile.UIN == s.selfUIN {
				copy := profile
				s.selfProfile = &copy
			}
		}
		s.rememberPairLocked(profile.UID, profile.UIN)
	})
}

func (s *Service) FindFriend(uin uint64) (Friend, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	friend, ok := s.friends[uin]
	return friend, ok
}

func (s *Service) FindGroup(groupID uint64) (Group, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	group, ok := s.groups[groupID]
	return group, ok
}

func (s *Service) FindGroupMember(groupID, uin uint64) (GroupMember, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	member, ok := s.members[groupID][uin]
	return cloneGroupMember(member), ok
}

func (s *Service) UpdateGroupRemark(groupID uint64, remark string) (bool, error) {
	if groupID == 0 {
		return false, errors.New("identity: invalid group id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.beginObservationLocked("group remark update"); err != nil {
		return false, err
	}
	group, ok := s.groups[groupID]
	if !ok {
		return false, nil
	}
	group.Remark = remark
	s.groups[groupID] = group
	return true, s.finishObservationLocked("group remark update")
}

func (s *Service) UpdateFriendRemark(uid string, uin uint64, remark string) error {
	uid = NormalizeUID(uid)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.beginObservationLocked("friend remark update"); err != nil {
		return err
	}
	var byUID, byUIN *Friend
	for _, friend := range s.friends {
		friend := friend
		if uid != "" && friend.UID == uid {
			byUID = &friend
		}
		if uin > 0 && friend.UIN == uin {
			byUIN = &friend
		}
	}
	if byUID != nil && byUIN != nil && byUID.UIN != byUIN.UIN {
		return fmt.Errorf("identity: friend remark identity mismatch: uid=%s uin=%d", uid, uin)
	}
	friend := byUID
	if friend == nil {
		friend = byUIN
	}
	if friend != nil {
		if uid != "" && friend.UID != "" && friend.UID != uid {
			return fmt.Errorf("identity: friend UID mismatch for uin=%d", friend.UIN)
		}
		if uin > 0 && friend.UIN != uin {
			return fmt.Errorf("identity: friend UIN mismatch for uid=%s", uid)
		}
		friend.Remark = remark
		s.friends[friend.UIN] = *friend
		if uin == 0 {
			uin = friend.UIN
		}
		if uid == "" {
			uid = friend.UID
		}
	}
	if profile, ok := s.profiles[uin]; ok {
		profile.Remark = remark
		s.profiles[uin] = profile
	}
	s.rememberPairLocked(uid, uin)
	return s.finishObservationLocked("friend remark update")
}

func (s *Service) observe(label string, mutation func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.beginObservationLocked(label); err != nil {
		return err
	}
	mutation()
	return s.finishObservationLocked(label)
}

func (s *Service) beginObservationLocked(label string) error {
	if s.closed || s.closing {
		return fmt.Errorf("%w; cannot observe %s", ErrClosed, label)
	}
	if s.store != nil && !s.suspended && len(s.queue) >= PersistenceQueueCapacity {
		message := fmt.Sprintf("%s: %d/%d", ErrPersistenceQueueFull, len(s.queue), PersistenceQueueCapacity)
		s.recordFailureStatusLocked(label, message)
		return fmt.Errorf("%w: %d/%d", ErrPersistenceQueueFull, len(s.queue), PersistenceQueueCapacity)
	}
	return nil
}

func (s *Service) finishObservationLocked(label string) error {
	if s.store == nil {
		return nil
	}
	if s.suspended {
		s.skippedWrites++
		s.abandonedWrites++
		return nil
	}
	data, err := json.Marshal(s.snapshotLocked())
	if err != nil {
		s.recordFailureStatusLocked(label, err.Error())
		return fmt.Errorf("identity: encode %s snapshot: %w", label, err)
	}
	s.nextWriteID++
	s.queue = append(s.queue, pendingWrite{id: s.nextWriteID, label: label, data: data})
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}

// rememberPairLocked removes both stale reverse edges before installing a new
// observation, so neither direction can disagree after a rebind.
func (s *Service) rememberPairLocked(uid string, uin uint64) {
	uid = NormalizeUID(uid)
	if uid == "" || uin == 0 {
		return
	}
	if oldUID := s.uidByUIN[uin]; oldUID != "" && oldUID != uid {
		delete(s.uinByUID, oldUID)
	}
	if oldUIN := s.uinByUID[uid]; oldUIN != 0 && oldUIN != uin {
		delete(s.uidByUIN, oldUIN)
	}
	s.uinByUID[uid] = uin
	s.uidByUIN[uin] = uid
}

func (s *Service) mappingCurrentLocked(uid string, uin uint64) bool {
	currentUIN, hasUIN := s.uinByUID[uid]
	currentUID, hasUID := s.uidByUIN[uin]
	return (!hasUIN || currentUIN == uin) && (!hasUID || currentUID == uid)
}

// Flush forces accepted observations to disk without waiting for a scheduled
// retry. Cancellation stops waiting; the accepted persistence work continues.
func (s *Service) Flush(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if s.store == nil {
		s.mu.RLock()
		closed := s.closed || s.closing
		s.mu.RUnlock()
		if closed {
			return ErrClosed
		}
		return nil
	}
	s.mu.RLock()
	closed := s.closed || s.closing
	s.mu.RUnlock()
	if closed {
		return ErrClosed
	}
	request := persistenceRequest{kind: requestFlush, done: make(chan error, 1)}
	select {
	case s.requests <- request:
	case <-s.closeDone:
		return ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-request.done:
		return err
	case <-s.closeDone:
		return ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops retry timers, immediately attempts one final ordered drain, then
// releases the store. Unwritable pending observations are counted as abandoned
// and Close returns their error while still reaching a terminal closed state.
func (s *Service) Close() error {
	s.mu.Lock()
	if s.closed || s.closing {
		done := s.closeDone
		s.mu.Unlock()
		<-done
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.closeErr
	}
	s.closing = true
	if s.store == nil {
		s.closed = true
		close(s.closeDone)
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	s.requests <- persistenceRequest{kind: requestClose}
	<-s.closeDone
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.closeErr
}

func (s *Service) PersistenceStatus() PersistenceStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	status := PersistenceStatus{
		Suspended:       s.suspended,
		PendingWrites:   len(s.queue),
		QueueCapacity:   PersistenceQueueCapacity,
		LastFailedLabel: s.lastFailedLabel,
		LastError:       s.lastError,
		LastFailureAt:   cloneTime(s.lastFailureAt),
		RetryAttempt:    s.retryAttempt,
		NextRetryAt:     cloneTime(s.nextRetryAt),
		AbandonedWrites: s.abandonedWrites,
		SkippedWrites:   s.skippedWrites,
	}
	switch {
	case s.closed:
		status.State = PersistenceClosed
	case s.store == nil:
		status.State = PersistenceMemoryOnly
	case s.suspended || len(s.queue) > 0:
		status.State = PersistenceDegraded
	default:
		status.State = PersistenceHealthy
	}
	return status
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
