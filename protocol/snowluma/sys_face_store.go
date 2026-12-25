// Package snowluma contains standalone SnowLuma protocol helpers. These
// helpers do not attach to a QQ process and do not install packet-pipeline hooks.
package snowluma

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wzaidev/gooq/protocol/ext"
)

const maxSafeInteger = int64(1<<53 - 1)

// SysFaceEntry and SysFacePackEntry are the existing extension-service values.
// Aliasing them keeps the catalog directly compatible with FetchSysFaces and
// FetchSysFace without a second protocol model.
type SysFaceEntry = ext.SysFaceEntry
type SysFacePackEntry = ext.SysFacePackEntry

// OidbSender is the transport interface consumed by the default face services.
type OidbSender = ext.OidbSender

// FaceWireKind identifies the message representation for a numeric face ID.
type FaceWireKind string

const (
	FaceWireClassic FaceWireKind = "classic"
	FaceWireSmall   FaceWireKind = "small"
	FaceWireSuper   FaceWireKind = "super"
)

// FaceWire describes how a face ID should be encoded by a message builder.
// PackID, StickerID and StickerType are meaningful only for FaceWireSuper.
type FaceWire struct {
	Kind        FaceWireKind
	PackID      string
	StickerID   string
	StickerType int32
}

// SysFaceCatalogSnapshot is the durable schema-v1 catalog representation.
type SysFaceCatalogSnapshot struct {
	SchemaVersion int                `json:"schemaVersion"`
	FetchedAt     int64              `json:"fetchedAt"`
	Packs         []SysFacePackEntry `json:"packs"`
}

// SysFaceCatalogStorage persists a complete catalog snapshot.
type SysFaceCatalogStorage interface {
	Load(context.Context) (*SysFaceCatalogSnapshot, error)
	Save(context.Context, SysFaceCatalogSnapshot) error
}

// SysFaceStoreOptions supplies persistence, protocol calls and a deterministic
// millisecond clock. Nil fetchers use the existing ext sys-face services.
type SysFaceStoreOptions struct {
	Storage      SysFaceCatalogStorage
	FetchCatalog func(context.Context, OidbSender) ([]SysFacePackEntry, error)
	FetchFace    func(context.Context, OidbSender, int) (*SysFaceEntry, error)
	Now          func() int64
}

type faceLookup struct {
	done     chan struct{}
	complete bool
	entry    *SysFaceEntry
	err      error
}

type indexedCatalog struct {
	packs        []SysFacePackEntry
	byID         map[string]SysFaceEntry
	entryCount   int
	overlapCount int
	lookups      map[int]*faceLookup
}

type refreshTask struct {
	done  chan struct{}
	packs []SysFacePackEntry
	err   error
}

type cacheLoadTask struct {
	done chan struct{}
	err  error
}

type prewarmTask struct {
	done chan struct{}
	err  error
}

// SysFaceStore is a concurrency-safe, account-independent face catalog. The
// first sender used for a refresh or single-face lookup supplies the transport;
// concurrent callers share that operation rather than issuing duplicate OIDB
// requests from multiple accounts.
type SysFaceStore struct {
	mu sync.Mutex

	catalog *indexedCatalog
	storage SysFaceCatalogStorage

	fetchCatalog func(context.Context, OidbSender) ([]SysFacePackEntry, error)
	fetchFace    func(context.Context, OidbSender, int) (*SysFaceEntry, error)
	now          func() int64

	cacheLoad          *cacheLoadTask
	refreshInflight    *refreshTask
	refreshedInProcess bool
	prewarm            *prewarmTask
}

// NewSysFaceStore constructs a catalog. With no options it uses the real ext
// 0x9154_1 and 0x9155_1 services and the wall clock. At most one options value
// is accepted.
func NewSysFaceStore(options ...SysFaceStoreOptions) *SysFaceStore {
	if len(options) > 1 {
		panic("snowluma: NewSysFaceStore accepts at most one options value")
	}
	var option SysFaceStoreOptions
	if len(options) == 1 {
		option = options[0]
	}
	store := &SysFaceStore{
		storage:      option.Storage,
		now:          option.Now,
		fetchCatalog: option.FetchCatalog,
		fetchFace:    option.FetchFace,
	}
	if store.now == nil {
		store.now = func() int64 { return time.Now().UnixMilli() }
	}
	if store.fetchCatalog == nil {
		store.fetchCatalog = func(ctx context.Context, sender OidbSender) ([]SysFacePackEntry, error) {
			return ext.FetchSysFaces.Invoke(ctx, ext.NewContext(sender), ext.NoInput{})
		}
	}
	if store.fetchFace == nil {
		store.fetchFace = func(ctx context.Context, sender OidbSender, faceID int) (*SysFaceEntry, error) {
			return ext.FetchSysFace.Invoke(ctx, ext.NewContext(sender), ext.FetchSysFaceParams{FaceID: faceID})
		}
	}
	return store
}

// SharedSysFaceStore is the process-wide catalog; QQ's face set is not
// account-specific. Call ConfigureStorage before its first use if persistence
// is desired.
var SharedSysFaceStore = NewSysFaceStore()

// ConfigureStorage installs persistence before the first load or refresh.
func (s *SysFaceStore) ConfigureStorage(storage SysFaceCatalogStorage) error {
	if storage == nil {
		return errors.New("snowluma: nil system face catalog storage")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cacheLoad != nil || s.catalog != nil || s.refreshInflight != nil || s.prewarm != nil {
		return errors.New("snowluma: system face catalog storage must be configured before first use")
	}
	s.storage = storage
	return nil
}

// FaceWireFor classifies an entry. Animation metadata takes precedence over
// panel membership; an unknown numeric ID uses classic below 260 and small at
// or above 260. Incomplete super-face metadata is an error, never guessed.
func FaceWireFor(entry *SysFaceEntry, faceID int) (FaceWire, error) {
	if ext.IsSuperFaceEntry(entry) {
		if entry.AniStickerPackID == nil || entry.AniStickerID == nil || entry.AniStickerType == nil {
			return FaceWire{}, fmt.Errorf("snowluma: QQ system face id %d has incomplete super-face metadata", faceID)
		}
		return FaceWire{
			Kind:        FaceWireSuper,
			PackID:      strconv.FormatInt(int64(*entry.AniStickerPackID), 10),
			StickerID:   strconv.FormatInt(int64(*entry.AniStickerID), 10),
			StickerType: *entry.AniStickerType,
		}, nil
	}
	if faceID < 260 {
		return FaceWire{Kind: FaceWireClassic}, nil
	}
	return FaceWire{Kind: FaceWireSmall}, nil
}

// Load indexes a trusted, complete catalog without network I/O.
func (s *SysFaceStore) Load(packs []SysFacePackEntry) error {
	validated, err := cloneAndValidateCatalog(packs)
	if err != nil {
		return err
	}
	catalog := indexCatalog(validated)
	s.mu.Lock()
	s.catalog = catalog
	s.mu.Unlock()
	return nil
}

// Lookup returns a copy of catalog or completed single-face metadata. Pending
// and authoritative not-found lookups both return nil.
func (s *SysFaceStore) Lookup(faceID int) *SysFaceEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.catalog == nil {
		return nil
	}
	if entry, ok := s.catalog.byID[strconv.Itoa(faceID)]; ok {
		copy := cloneFace(&entry)
		return copy
	}
	if lookup := s.catalog.lookups[faceID]; lookup != nil && lookup.complete && lookup.err == nil {
		return cloneFace(lookup.entry)
	}
	return nil
}

// Search performs a stable case-insensitive query over ID, description, emCode,
// aliases and pack name. Duplicate appearances across packs are returned once,
// using the first catalog entry's send metadata.
func (s *SysFaceStore) Search(query string) []SysFaceEntry {
	needle := strings.ToLower(strings.TrimSpace(query))
	s.mu.Lock()
	defer s.mu.Unlock()
	if needle == "" || s.catalog == nil {
		return []SysFaceEntry{}
	}
	matches := make([]SysFaceEntry, 0)
	matched := make(map[string]struct{})
	for _, pack := range s.catalog.packs {
		for i := range pack.Emojis {
			face := &pack.Emojis[i]
			if _, seen := matched[face.QSid]; seen {
				continue
			}
			haystacks := make([]string, 0, 4+len(face.EmojiNameAlias))
			haystacks = append(haystacks, face.QSid, face.QDes, face.EmCode, pack.PackName)
			haystacks = append(haystacks, face.EmojiNameAlias...)
			found := false
			for _, value := range haystacks {
				if strings.Contains(strings.ToLower(value), needle) {
					found = true
					break
				}
			}
			if !found {
				continue
			}
			canonical := s.catalog.byID[face.QSid]
			matches = append(matches, *cloneFace(&canonical))
			matched[face.QSid] = struct{}{}
		}
	}
	return matches
}

// Classify synchronously classifies an ID using already available metadata.
func (s *SysFaceStore) Classify(faceID int) (FaceWire, error) {
	return FaceWireFor(s.Lookup(faceID), faceID)
}

// EnsureReady restores durable state once and fetches only when no usable
// catalog exists. A cache failure remains visible until an explicit Refresh or
// Prewarm repairs it; it is not silently converted into an empty catalog.
func (s *SysFaceStore) EnsureReady(ctx context.Context, sender OidbSender) error {
	if ctx == nil {
		return errors.New("snowluma: nil context")
	}
	s.mu.Lock()
	refresh := s.refreshInflight
	s.mu.Unlock()
	var err error
	if refresh != nil {
		_, err = s.waitRefresh(ctx, refresh)
	} else {
		err = s.loadCache(ctx)
	}
	if err != nil {
		return err
	}

	s.mu.Lock()
	refreshing := s.refreshInflight != nil
	missing := s.catalog == nil
	s.mu.Unlock()
	if refreshing || missing {
		_, err = s.Refresh(ctx, sender)
		return err
	}
	return nil
}

// Prewarm restores once, ignores a damaged cache in favor of the authoritative
// refresh, and shares one login-time refresh. A failed prewarm can be retried;
// a successful one is reused for the life of this store.
func (s *SysFaceStore) Prewarm(ctx context.Context, sender OidbSender) error {
	if ctx == nil {
		return errors.New("snowluma: nil context")
	}
	s.mu.Lock()
	if task := s.prewarm; task != nil {
		s.mu.Unlock()
		select {
		case <-task.done:
			return task.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	task := &prewarmTask{done: make(chan struct{})}
	s.prewarm = task
	s.mu.Unlock()

	// A failed restore is deliberately superseded by a server refresh.
	_ = s.loadCache(ctx)
	_, err := s.Refresh(ctx, sender)

	s.mu.Lock()
	task.err = err
	if err != nil {
		s.prewarm = nil
	}
	close(task.done)
	s.mu.Unlock()
	return err
}

// Refresh fetches and persists the authoritative catalog. Concurrent callers
// share one fetch and one Save. As in SnowLuma, validated faces become usable
// before Save; a persistence failure is returned without rolling back that
// validated in-memory catalog.
func (s *SysFaceStore) Refresh(ctx context.Context, sender OidbSender) ([]SysFacePackEntry, error) {
	if ctx == nil {
		return nil, errors.New("snowluma: nil context")
	}
	s.mu.Lock()
	if task := s.refreshInflight; task != nil {
		s.mu.Unlock()
		return s.waitRefresh(ctx, task)
	}
	task := &refreshTask{done: make(chan struct{})}
	s.refreshInflight = task
	storage := s.storage
	s.mu.Unlock()

	packs, err := s.fetchCatalog(ctx, sender)
	var validated []SysFacePackEntry
	if err == nil {
		validated, err = cloneAndValidateCatalog(packs)
	}
	if err == nil {
		snapshot := SysFaceCatalogSnapshot{SchemaVersion: 1, FetchedAt: s.now(), Packs: clonePacks(validated)}
		s.mu.Lock()
		s.catalog = indexCatalog(validated)
		s.refreshedInProcess = true
		s.mu.Unlock()
		if storage != nil {
			err = storage.Save(ctx, snapshot)
		}
	}

	s.mu.Lock()
	task.err = err
	if err == nil {
		task.packs = clonePacks(validated)
	}
	s.refreshInflight = nil
	close(task.done)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return clonePacks(validated), nil
}

func (s *SysFaceStore) waitRefresh(ctx context.Context, task *refreshTask) ([]SysFacePackEntry, error) {
	select {
	case <-task.done:
		if task.err != nil {
			return nil, task.err
		}
		return clonePacks(task.packs), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Resolve returns metadata for faceID, refreshing a restored catalog once on a
// miss and then using 0x9155_1 for faces outside visible panels. Successful
// not-found results are cached per catalog; failures are removed for retry.
func (s *SysFaceStore) Resolve(ctx context.Context, sender OidbSender, faceID int) (*SysFaceEntry, error) {
	if err := s.EnsureReady(ctx, sender); err != nil {
		return nil, err
	}
	if cached := s.Lookup(faceID); cached != nil {
		return cached, nil
	}

	s.mu.Lock()
	refreshed := s.refreshedInProcess
	s.mu.Unlock()
	if !refreshed {
		if _, err := s.Refresh(ctx, sender); err != nil {
			return nil, err
		}
		if cached := s.Lookup(faceID); cached != nil {
			return cached, nil
		}
	}

	s.mu.Lock()
	catalog := s.catalog
	if catalog == nil {
		s.mu.Unlock()
		return nil, errors.New("snowluma: system face catalog is unavailable after readiness completed")
	}
	if entry, ok := catalog.byID[strconv.Itoa(faceID)]; ok {
		copy := cloneFace(&entry)
		s.mu.Unlock()
		return copy, nil
	}
	if lookup := catalog.lookups[faceID]; lookup != nil {
		if lookup.complete {
			entry, err := cloneFace(lookup.entry), lookup.err
			s.mu.Unlock()
			return entry, err
		}
		done := lookup.done
		s.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		s.mu.Lock()
		current := s.catalog == catalog
		entry, err := cloneFace(lookup.entry), lookup.err
		s.mu.Unlock()
		if current {
			return entry, err
		}
		// The replacement catalog owns a separate lookup generation.
		return s.Resolve(ctx, sender, faceID)
	}
	lookup := &faceLookup{done: make(chan struct{})}
	catalog.lookups[faceID] = lookup
	s.mu.Unlock()

	entry, err := s.fetchSingleFace(ctx, sender, faceID)

	s.mu.Lock()
	lookup.complete = true
	lookup.entry = cloneFace(entry)
	lookup.err = err
	if err != nil && catalog.lookups[faceID] == lookup {
		delete(catalog.lookups, faceID)
	}
	close(lookup.done)
	current := s.catalog == catalog
	s.mu.Unlock()
	if current {
		return cloneFace(entry), err
	}
	// Ignore stale results and errors after a catalog replacement.
	return s.Resolve(ctx, sender, faceID)
}

func (s *SysFaceStore) fetchSingleFace(ctx context.Context, sender OidbSender, faceID int) (*SysFaceEntry, error) {
	entry, err := s.fetchFace(ctx, sender, faceID)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, nil
	}
	if entry.QSid != strconv.Itoa(faceID) {
		return nil, fmt.Errorf("snowluma: system face lookup id mismatch: requested=%d received=%s", faceID, entry.QSid)
	}
	if _, err := cloneAndValidateCatalog([]SysFacePackEntry{{PackName: "", Emojis: []SysFaceEntry{*entry}}}); err != nil {
		return nil, err
	}
	if _, err := FaceWireFor(entry, faceID); err != nil {
		return nil, err
	}
	return cloneFace(entry), nil
}

// ResolveWire resolves metadata and returns its send representation. An
// authoritative not-found result still has a valid classic/small fallback.
func (s *SysFaceStore) ResolveWire(ctx context.Context, sender OidbSender, faceID int) (FaceWire, error) {
	entry, err := s.Resolve(ctx, sender, faceID)
	if err != nil {
		return FaceWire{}, err
	}
	return FaceWireFor(entry, faceID)
}

// GetCatalog returns a defensive copy of the complete indexed packs.
func (s *SysFaceStore) GetCatalog(ctx context.Context, sender OidbSender, refresh bool) ([]SysFacePackEntry, error) {
	var err error
	if refresh {
		_, err = s.Refresh(ctx, sender)
	} else {
		err = s.EnsureReady(ctx, sender)
	}
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.catalog == nil {
		return nil, errors.New("snowluma: system face catalog is unavailable after readiness completed")
	}
	return clonePacks(s.catalog.packs), nil
}

func (s *SysFaceStore) loadCache(ctx context.Context) error {
	s.mu.Lock()
	if s.catalog != nil {
		s.mu.Unlock()
		return nil
	}
	if task := s.cacheLoad; task != nil {
		s.mu.Unlock()
		select {
		case <-task.done:
			return task.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	task := &cacheLoadTask{done: make(chan struct{})}
	s.cacheLoad = task
	storage := s.storage
	s.mu.Unlock()

	var err error
	if storage != nil {
		var snapshot *SysFaceCatalogSnapshot
		snapshot, err = storage.Load(ctx)
		if err == nil && snapshot != nil {
			var packs []SysFacePackEntry
			packs, err = validateSnapshot(snapshot)
			if err == nil {
				s.mu.Lock()
				if s.catalog == nil {
					s.catalog = indexCatalog(packs)
				}
				s.mu.Unlock()
			}
		}
	}

	s.mu.Lock()
	// A synchronous Load or completed Refresh supersedes this disk result and
	// also makes a late disk error irrelevant.
	if s.catalog != nil {
		err = nil
	}
	task.err = err
	close(task.done)
	s.mu.Unlock()
	return err
}

func validateSnapshot(snapshot *SysFaceCatalogSnapshot) ([]SysFacePackEntry, error) {
	if snapshot == nil {
		return nil, errors.New("snowluma: invalid system face catalog snapshot root")
	}
	if snapshot.SchemaVersion != 1 {
		return nil, fmt.Errorf("snowluma: unsupported system face catalog schema version: %d", snapshot.SchemaVersion)
	}
	if snapshot.FetchedAt < 0 || snapshot.FetchedAt > maxSafeInteger {
		return nil, fmt.Errorf("snowluma: invalid system face catalog fetchedAt: %d", snapshot.FetchedAt)
	}
	return cloneAndValidateCatalog(snapshot.Packs)
}

func cloneAndValidateCatalog(packs []SysFacePackEntry) ([]SysFacePackEntry, error) {
	if len(packs) == 0 {
		return nil, errors.New("snowluma: system face catalog is empty")
	}
	validated := clonePacks(packs)
	seen := make(map[string]struct {
		packIndex int
		faceIndex int
		byPack    map[int]int
		face      *SysFaceEntry
	})
	faceCount := 0
	for packIndex := range validated {
		pack := &validated[packIndex]
		for faceIndex := range pack.Emojis {
			face := &pack.Emojis[faceIndex]
			if face.QSid == "" {
				return nil, fmt.Errorf("snowluma: invalid system face id at pack %d, face %d", packIndex, faceIndex)
			}
			if face.EmojiNameAlias == nil {
				face.EmojiNameAlias = []string{}
			}
			previous, exists := seen[face.QSid]
			if exists {
				if firstIndex, duplicate := previous.byPack[packIndex]; duplicate {
					return nil, fmt.Errorf("snowluma: duplicate system face id %s within pack %d: faces %d and %d", face.QSid, packIndex, firstIndex, faceIndex)
				}
				if !hasCompatibleSendMetadata(previous.face, face) {
					return nil, fmt.Errorf("snowluma: conflicting system face send metadata for id %s: pack %d, face %d vs pack %d, face %d", face.QSid, previous.packIndex, previous.faceIndex, packIndex, faceIndex)
				}
				previous.byPack[packIndex] = faceIndex
				seen[face.QSid] = previous
			} else {
				seen[face.QSid] = struct {
					packIndex int
					faceIndex int
					byPack    map[int]int
					face      *SysFaceEntry
				}{packIndex: packIndex, faceIndex: faceIndex, byPack: map[int]int{packIndex: faceIndex}, face: face}
			}
			faceCount++
		}
	}
	if faceCount == 0 {
		return nil, errors.New("snowluma: system face catalog contains no faces")
	}
	return validated, nil
}

func hasCompatibleSendMetadata(left, right *SysFaceEntry) bool {
	if !isAddressableFaceID(left.QSid) {
		return true
	}
	leftSuper, rightSuper := ext.IsSuperFaceEntry(left), ext.IsSuperFaceEntry(right)
	if leftSuper != rightSuper {
		return false
	}
	if !leftSuper {
		return true
	}
	return equalInt32Pointer(left.AniStickerType, right.AniStickerType) &&
		equalInt32Pointer(left.AniStickerPackID, right.AniStickerPackID) &&
		equalInt32Pointer(left.AniStickerID, right.AniStickerID)
}

func equalInt32Pointer(left, right *int32) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func isAddressableFaceID(id string) bool {
	if id == "0" {
		return true
	}
	if id == "" || id[0] < '1' || id[0] > '9' {
		return false
	}
	for i := 1; i < len(id); i++ {
		if id[i] < '0' || id[i] > '9' {
			return false
		}
	}
	value, err := strconv.ParseUint(id, 10, 64)
	return err == nil && value <= uint64(maxSafeInteger)
}

func indexCatalog(packs []SysFacePackEntry) *indexedCatalog {
	catalog := &indexedCatalog{
		packs: packs, byID: make(map[string]SysFaceEntry), lookups: make(map[int]*faceLookup),
	}
	for i := range packs {
		for j := range packs[i].Emojis {
			face := packs[i].Emojis[j]
			catalog.entryCount++
			if _, exists := catalog.byID[face.QSid]; !exists {
				catalog.byID[face.QSid] = *cloneFace(&face)
			}
		}
	}
	catalog.overlapCount = catalog.entryCount - len(catalog.byID)
	return catalog
}

func clonePacks(packs []SysFacePackEntry) []SysFacePackEntry {
	if packs == nil {
		return nil
	}
	result := make([]SysFacePackEntry, len(packs))
	for i := range packs {
		result[i].PackName = packs[i].PackName
		result[i].Emojis = make([]SysFaceEntry, len(packs[i].Emojis))
		for j := range packs[i].Emojis {
			result[i].Emojis[j] = *cloneFace(&packs[i].Emojis[j])
		}
	}
	return result
}

func cloneFace(entry *SysFaceEntry) *SysFaceEntry {
	if entry == nil {
		return nil
	}
	copy := *entry
	if entry.EmojiNameAlias != nil {
		copy.EmojiNameAlias = append([]string{}, entry.EmojiNameAlias...)
	}
	copy.QCid = cloneInt32(entry.QCid)
	copy.AniStickerType = cloneInt32(entry.AniStickerType)
	copy.AniStickerPackID = cloneInt32(entry.AniStickerPackID)
	copy.AniStickerID = cloneInt32(entry.AniStickerID)
	copy.AniStickerWidth = cloneInt32(entry.AniStickerWidth)
	copy.AniStickerHeight = cloneInt32(entry.AniStickerHeight)
	if entry.URL != nil {
		value := *entry.URL
		copy.URL = &value
	}
	return &copy
}

func cloneInt32(value *int32) *int32 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string{}, values...)
}
