package message

import (
	"container/list"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const (
	// DefaultMetaStoreMaxEntries bounds the persisted message metadata index.
	DefaultMetaStoreMaxEntries = 5000
	// DefaultMetaStoreFlushDebounce delays background disk writes after Record.
	DefaultMetaStoreFlushDebounce = time.Second
	metaStoreSchemaVersion        = 1
	timestampMillisThreshold      = int64(1_000_000_000_000)
)

const (
	MetaChatUnknown = 0
	MetaChatFriend  = 1
	MetaChatGroup   = 2
	MetaChatChannel = 3
	MetaChatTemp    = 100
)

// MessageMeta is the persisted metadata needed to resolve a synthetic msgId
// back to its conversation sequence after a restart. Timestamps retain the
// caller's unit: values >= 1e12 are treated as milliseconds, smaller positive
// values as Unix seconds.
type MessageMeta struct {
	MsgID     string `json:"msgId"`
	ChatType  int    `json:"chatType"`
	GroupUIN  int64  `json:"groupUin"`
	PeerUIN   int64  `json:"peerUin"`
	PeerUID   string `json:"peerUid"`
	MsgSeq    int64  `json:"msgSeq"`
	ClientSeq int64  `json:"clientSeq"`
	Random    int32  `json:"random"`
	Timestamp int64  `json:"timestamp"`
}

// MetaStoreOptions configures a MetaStore. FilePath empty keeps the store
// memory-only. FlushDebounce <= 0 uses DefaultMetaStoreFlushDebounce.
type MetaStoreOptions struct {
	FilePath      string
	MaxEntries    int
	Retain        time.Duration
	FlushDebounce time.Duration
	Now           func() time.Time
	OnFlushError  func(error)
}

type metaStoreEntry struct {
	meta MessageMeta
}

// MetaStore is a bounded, optionally persisted msgId <-> conversation sequence
// index for bridge/adapter layers built on gooq. It mirrors the durable
// metadata mapping from Micuks/waylay-qq-bridge with a Go-native API.
type MetaStore struct {
	mu sync.Mutex

	filePath      string
	maxEntries    int
	retain        time.Duration
	flushDebounce time.Duration
	now           func() time.Time
	onFlushError  func(error)

	entries    map[string]*list.Element
	order      *list.List
	seqToMsgID map[string]string
	dirty      bool
	flushTimer *time.Timer
}

type persistedMetaStore struct {
	Version int           `json:"version"`
	Entries []MessageMeta `json:"entries"`
}

// NewMetaStore constructs an empty in-memory store, or a store backed by
// options.FilePath without loading it. Use OpenMetaStore to load an existing
// file.
func NewMetaStore(options MetaStoreOptions) *MetaStore {
	store := &MetaStore{
		filePath:      options.FilePath,
		maxEntries:    options.MaxEntries,
		retain:        options.Retain,
		flushDebounce: options.FlushDebounce,
		now:           options.Now,
		onFlushError:  options.OnFlushError,
		entries:       make(map[string]*list.Element),
		order:         list.New(),
		seqToMsgID:    make(map[string]string),
	}
	if store.maxEntries <= 0 {
		store.maxEntries = DefaultMetaStoreMaxEntries
	}
	if store.retain < 0 {
		store.retain = 0
	}
	if store.flushDebounce <= 0 {
		store.flushDebounce = DefaultMetaStoreFlushDebounce
	}
	if store.now == nil {
		store.now = time.Now
	}
	return store
}

// OpenMetaStore creates a store and loads options.FilePath when non-empty. A
// missing file starts an empty store; unreadable or malformed files return an
// error so callers can decide whether to rebuild or discard the index.
func OpenMetaStore(options MetaStoreOptions) (*MetaStore, error) {
	store := NewMetaStore(options)
	if store.filePath == "" {
		return store, nil
	}
	data, err := os.ReadFile(store.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return store, nil
		}
		return nil, fmt.Errorf("message: read meta store: %w", err)
	}
	var persisted persistedMetaStore
	if err := json.Unmarshal(data, &persisted); err != nil {
		return nil, fmt.Errorf("message: decode meta store: %w", err)
	}
	if persisted.Version != metaStoreSchemaVersion || persisted.Entries == nil {
		return nil, errors.New("message: invalid meta store schema")
	}
	now := store.now()
	for _, item := range persisted.Entries {
		meta, ok := normalizeMessageMeta(item, now)
		if !ok {
			continue
		}
		store.putLocked(meta)
	}
	if store.retain > 0 {
		store.pruneLocked(now)
	}
	return store, nil
}

// SyntheticMessageID mirrors waylay-qq-bridge: use the server message UID when
// present, otherwise derive a stable id from chat type, peer key and sequence.
func SyntheticMessageID(chatType int, peerKey string, seq, messageUID int64) string {
	if messageUID != 0 {
		return strconv.FormatInt(messageUID, 10)
	}
	return fmt.Sprintf("%d_%s_%d", chatType, peerKey, seq)
}

// Len returns the number of stored metadata entries.
func (s *MetaStore) Len() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

func normalizeMessageMeta(meta MessageMeta, now time.Time) (MessageMeta, bool) {
	if meta.MsgID == "" {
		return MessageMeta{}, false
	}
	if meta.Timestamp <= 0 {
		meta.Timestamp = now.Unix()
	}
	return meta, true
}

func messageMetaSeqKey(meta MessageMeta) string {
	if meta.MsgSeq == 0 {
		return ""
	}
	peerKey := meta.PeerUID
	if meta.ChatType == MetaChatGroup {
		if meta.GroupUIN == 0 {
			return ""
		}
		peerKey = strconv.FormatInt(meta.GroupUIN, 10)
	}
	if peerKey == "" {
		return ""
	}
	return strconv.Itoa(meta.ChatType) + ":" + peerKey + ":" + strconv.FormatInt(meta.MsgSeq, 10)
}

func messageMetaTimestampMillis(ts int64) int64 {
	if ts <= 0 {
		return 0
	}
	if ts >= timestampMillisThreshold {
		return ts
	}
	return ts * 1000
}

func (s *MetaStore) isExpiredLocked(meta MessageMeta, now time.Time) bool {
	if s.retain <= 0 {
		return false
	}
	return messageMetaTimestampMillis(meta.Timestamp) < now.UnixMilli()-s.retain.Milliseconds()
}

func (s *MetaStore) putLocked(meta MessageMeta) {
	if existing, ok := s.entries[meta.MsgID]; ok {
		previous := existing.Value.(*metaStoreEntry).meta
		s.order.Remove(existing)
		delete(s.entries, meta.MsgID)
		oldKey := messageMetaSeqKey(previous)
		newKey := messageMetaSeqKey(meta)
		if oldKey != "" && oldKey != newKey && s.seqToMsgID[oldKey] == meta.MsgID {
			delete(s.seqToMsgID, oldKey)
		}
	}
	entry := &metaStoreEntry{meta: meta}
	s.entries[meta.MsgID] = s.order.PushBack(entry)
	if key := messageMetaSeqKey(meta); key != "" {
		s.seqToMsgID[key] = meta.MsgID
	}
	for s.order.Len() > s.maxEntries {
		s.removeByElementLocked(s.order.Front())
	}
}

func (s *MetaStore) removeByElementLocked(element *list.Element) bool {
	if element == nil {
		return false
	}
	meta := element.Value.(*metaStoreEntry).meta
	s.order.Remove(element)
	if current, ok := s.entries[meta.MsgID]; !ok || current != element {
		return false
	}
	delete(s.entries, meta.MsgID)
	if key := messageMetaSeqKey(meta); key != "" && s.seqToMsgID[key] == meta.MsgID {
		delete(s.seqToMsgID, key)
	}
	return true
}

func (s *MetaStore) removeByIDLocked(msgID string) bool {
	element, ok := s.entries[msgID]
	if !ok {
		return false
	}
	return s.removeByElementLocked(element)
}

// Record stores or updates one metadata entry. The returned metadata is the
// normalized copy that was stored; ok is false for an empty MsgID.
func (s *MetaStore) Record(meta MessageMeta) (MessageMeta, bool) {
	if s == nil {
		return MessageMeta{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	normalized, ok := normalizeMessageMeta(meta, s.now())
	if !ok {
		return MessageMeta{}, false
	}
	s.putLocked(normalized)
	s.dirty = true
	s.scheduleFlushLocked()
	return normalized, true
}

// RecordIncomingMessage derives metadata from a parsed incoming message and
// records it. The message UID is used as MsgID when non-zero; otherwise a
// stable synthetic ID is generated.
func (s *MetaStore) RecordIncomingMessage(incoming *BotIncomingMessage) (MessageMeta, bool) {
	if s == nil || incoming == nil {
		return MessageMeta{}, false
	}
	meta := MessageMeta{
		ChatType:  MetaChatUnknown,
		PeerUIN:   incoming.PeerUIN,
		PeerUID:   incoming.PeerUID,
		MsgSeq:    incoming.Sequence,
		ClientSeq: incoming.ClientSequence,
		Random:    incoming.Random,
		Timestamp: incoming.Timestamp,
	}
	peerKey := incoming.PeerUID
	switch incoming.Scene {
	case MessageSceneFriend:
		meta.ChatType = MetaChatFriend
	case MessageSceneGroup:
		meta.ChatType = MetaChatGroup
		meta.GroupUIN = incoming.PeerUIN
		meta.PeerUID = ""
		peerKey = strconv.FormatInt(incoming.PeerUIN, 10)
	case MessageSceneTemp:
		meta.ChatType = MetaChatTemp
	default:
		return MessageMeta{}, false
	}
	if peerKey == "" {
		peerKey = strconv.FormatInt(incoming.PeerUIN, 10)
	}
	meta.MsgID = SyntheticMessageID(meta.ChatType, peerKey, meta.MsgSeq, incoming.MessageUID)
	return s.Record(meta)
}

// Get returns metadata for msgId, pruning it first when Retain expired.
func (s *MetaStore) Get(msgID string) (MessageMeta, bool) {
	if s == nil || msgID == "" {
		return MessageMeta{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getLocked(msgID)
}

func (s *MetaStore) getLocked(msgID string) (MessageMeta, bool) {
	element, ok := s.entries[msgID]
	if !ok {
		return MessageMeta{}, false
	}
	meta := element.Value.(*metaStoreEntry).meta
	if s.isExpiredLocked(meta, s.now()) {
		s.removeByElementLocked(element)
		s.dirty = true
		s.scheduleFlushLocked()
		return MessageMeta{}, false
	}
	return meta, true
}

// ResolveMsgIDBySeq returns the msgId recorded for (chatType, peerKey, seq).
// For groups peerKey is the group UIN; for friend/temp/channel contexts it is
// the peer UID stored in PeerUID.
func (s *MetaStore) ResolveMsgIDBySeq(chatType int, peerKey string, seq int64) (string, bool) {
	if s == nil || peerKey == "" || seq == 0 {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strconv.Itoa(chatType) + ":" + peerKey + ":" + strconv.FormatInt(seq, 10)
	msgID, ok := s.seqToMsgID[key]
	if !ok {
		return "", false
	}
	if _, ok := s.getLocked(msgID); !ok {
		return "", false
	}
	return msgID, true
}

func (s *MetaStore) pruneLocked(now time.Time) int {
	if s.retain <= 0 {
		return 0
	}
	cutoffMillis := now.UnixMilli() - s.retain.Milliseconds()
	pruned := 0
	for element := s.order.Front(); element != nil; {
		next := element.Next()
		meta := element.Value.(*metaStoreEntry).meta
		if messageMetaTimestampMillis(meta.Timestamp) < cutoffMillis {
			if s.removeByElementLocked(element) {
				pruned++
			}
		}
		element = next
	}
	return pruned
}

// Prune removes entries older than Retain and schedules a flush when anything
// was removed.
func (s *MetaStore) Prune(now time.Time) int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.IsZero() {
		now = s.now()
	}
	pruned := s.pruneLocked(now)
	if pruned > 0 {
		s.dirty = true
		s.scheduleFlushLocked()
	}
	return pruned
}

func (s *MetaStore) scheduleFlushLocked() {
	if s.filePath == "" {
		return
	}
	if s.flushTimer != nil {
		s.flushTimer.Stop()
	}
	s.flushTimer = time.AfterFunc(s.flushDebounce, s.flushFromTimer)
}

func (s *MetaStore) flushFromTimer() {
	s.mu.Lock()
	s.flushTimer = nil
	err := s.flushLocked()
	onFlushError := s.onFlushError
	s.mu.Unlock()
	if err != nil && onFlushError != nil {
		onFlushError(err)
	}
}

// Flush atomically writes dirty state to FilePath and returns any write error.
func (s *MetaStore) Flush() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flushLocked()
}

func (s *MetaStore) flushLocked() error {
	if s.flushTimer != nil {
		s.flushTimer.Stop()
		s.flushTimer = nil
	}
	if s.filePath == "" || !s.dirty {
		return nil
	}
	dir := filepath.Dir(s.filePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("message: create meta store directory: %w", err)
	}
	entries := make([]MessageMeta, 0, s.order.Len())
	for element := s.order.Front(); element != nil; element = element.Next() {
		entries = append(entries, element.Value.(*metaStoreEntry).meta)
	}
	payload, err := json.Marshal(persistedMetaStore{Version: metaStoreSchemaVersion, Entries: entries})
	if err != nil {
		return fmt.Errorf("message: encode meta store: %w", err)
	}
	payload = append(payload, '\n')

	tmp, err := os.CreateTemp(dir, filepath.Base(s.filePath)+".tmp-*")
	if err != nil {
		return fmt.Errorf("message: create meta store temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("message: set meta store permissions: %w", err)
	}
	if _, err := tmp.Write(payload); err != nil {
		cleanup()
		return fmt.Errorf("message: write meta store: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("message: close meta store temp file: %w", err)
	}
	if err := os.Rename(tmpName, s.filePath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("message: replace meta store: %w", err)
	}
	s.dirty = false
	return nil
}

// Close cancels any debounce timer and flushes pending state.
func (s *MetaStore) Close() error {
	return s.Flush()
}
