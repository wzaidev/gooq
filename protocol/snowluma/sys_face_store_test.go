package snowluma

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/ext"
	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type storageFuncs struct {
	load func(context.Context) (*SysFaceCatalogSnapshot, error)
	save func(context.Context, SysFaceCatalogSnapshot) error
}

func (s storageFuncs) Load(ctx context.Context) (*SysFaceCatalogSnapshot, error) {
	if s.load == nil {
		return nil, nil
	}
	return s.load(ctx)
}

func (s storageFuncs) Save(ctx context.Context, snapshot SysFaceCatalogSnapshot) error {
	if s.save == nil {
		return nil
	}
	return s.save(ctx, snapshot)
}

func int32Pointer(value int32) *int32 { return &value }

func catalogFace(id string, stickerType, packID, stickerID *int32, description string, aliases ...string) SysFaceEntry {
	return SysFaceEntry{
		QSid: id, QDes: description, AniStickerType: stickerType, AniStickerPackID: packID,
		AniStickerID: stickerID, EmojiNameAlias: append([]string(nil), aliases...),
	}
}

func faceCatalog() []SysFacePackEntry {
	return []SysFacePackEntry{
		{PackName: "经典", Emojis: []SysFaceEntry{catalogFace("14", nil, nil, nil, "/微笑", "smile")}},
		{PackName: "超级表情", Emojis: []SysFaceEntry{
			catalogFace("392", int32Pointer(3), int32Pointer(2), int32Pointer(38), "/龙年快乐"),
			catalogFace("424", int32Pointer(1), int32Pointer(1), int32Pointer(52), "/比心"),
		}},
	}
}

func TestFaceWireForClassificationAndBoundary(t *testing.T) {
	super, err := FaceWireFor(&SysFaceEntry{
		QSid: "392", AniStickerType: int32Pointer(3), AniStickerPackID: int32Pointer(2), AniStickerID: int32Pointer(38),
	}, 392)
	if err != nil || !reflect.DeepEqual(super, FaceWire{Kind: FaceWireSuper, PackID: "2", StickerID: "38", StickerType: 3}) {
		t.Fatalf("super wire = %#v, %v", super, err)
	}
	if wire259, _ := FaceWireFor(nil, 259); wire259.Kind != FaceWireClassic {
		t.Fatalf("face 259 = %#v", wire259)
	}
	if wire260, _ := FaceWireFor(nil, 260); wire260.Kind != FaceWireSmall {
		t.Fatalf("face 260 = %#v", wire260)
	}
	if _, err := FaceWireFor(&SysFaceEntry{AniStickerType: int32Pointer(1), AniStickerPackID: int32Pointer(1)}, 392); err == nil {
		t.Fatal("incomplete super face was accepted")
	}
}

func TestSysFaceStoreSearchIndexesAllFieldsAndDeduplicates(t *testing.T) {
	common := catalogFace("474", int32Pointer(1), int32Pointer(4), int32Pointer(76), "/给你一拳")
	common.EmCode = "10474"
	special := common
	special.QDes = "/给你一拳（黄脸）"
	special.EmojiNameAlias = []string{"punch"}
	unicodeFace := catalogFace("😊", nil, nil, nil, "/嘿嘿")
	unicodeFace.QCid = int32Pointer(128522)
	catalog := []SysFacePackEntry{
		{PackName: "超级表情", Emojis: []SysFaceEntry{common}},
		{PackName: "QQ黄脸", Emojis: []SysFaceEntry{special}},
		{PackName: "emoji", Emojis: []SysFaceEntry{unicodeFace}},
	}
	store := NewSysFaceStore()
	if err := store.Load(catalog); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"超级表情", "QQ黄脸", "PUNCH", "10474", "黄脸"} {
		matches := store.Search(query)
		if len(matches) != 1 || matches[0].QSid != "474" || matches[0].QDes != common.QDes {
			t.Errorf("Search(%q) = %#v", query, matches)
		}
	}
	if matches := store.Search(" 嘿嘿 "); len(matches) != 1 || matches[0].QSid != "😊" {
		t.Fatalf("Unicode search = %#v", matches)
	}
	if got := store.Lookup(128522); got != nil {
		t.Fatalf("Unicode face exposed through qCid: %#v", got)
	}
	if matches := store.Search(" "); len(matches) != 0 {
		t.Fatalf("blank search = %#v", matches)
	}
}

func TestSysFaceStoreValidationDoesNotReplaceUsableCatalog(t *testing.T) {
	store := NewSysFaceStore()
	if err := store.Load(faceCatalog()); err != nil {
		t.Fatal(err)
	}
	invalid := [][]SysFacePackEntry{
		{},
		{{PackName: "empty", Emojis: []SysFaceEntry{}}},
		{{PackName: "bad", Emojis: []SysFaceEntry{catalogFace("", nil, nil, nil, "")}}},
		{{PackName: "bad", Emojis: []SysFaceEntry{catalogFace("1", nil, nil, nil, ""), catalogFace("1", nil, nil, nil, "")}}},
		{
			{PackName: "one", Emojis: []SysFaceEntry{catalogFace("474", int32Pointer(1), int32Pointer(4), int32Pointer(76), "")}},
			{PackName: "two", Emojis: []SysFaceEntry{catalogFace("474", int32Pointer(3), int32Pointer(2), int32Pointer(38), "")}},
		},
	}
	for _, packs := range invalid {
		if err := store.Load(packs); err == nil {
			t.Errorf("invalid catalog accepted: %#v", packs)
		}
		if got := store.Lookup(392); got == nil || got.QSid != "392" {
			t.Fatalf("invalid Load replaced old catalog: %#v", got)
		}
	}
	// Non-addressable Unicode entries may have panel-specific animation data.
	unicodeCatalog := []SysFacePackEntry{
		{PackName: "one", Emojis: []SysFaceEntry{catalogFace("😊", nil, nil, nil, "")}},
		{PackName: "two", Emojis: []SysFaceEntry{catalogFace("😊", int32Pointer(3), int32Pointer(2), int32Pointer(38), "")}},
	}
	if err := store.Load(unicodeCatalog); err != nil {
		t.Fatalf("Unicode panel-specific metadata rejected: %v", err)
	}
}

func TestSysFaceStoreRestoresSnapshotAndAcceptsFaceZero(t *testing.T) {
	zero := catalogFace("0", nil, nil, nil, "/惊讶")
	var fetches atomic.Int32
	storage := storageFuncs{load: func(context.Context) (*SysFaceCatalogSnapshot, error) {
		return &SysFaceCatalogSnapshot{SchemaVersion: 1, FetchedAt: 123, Packs: []SysFacePackEntry{{PackName: "经典", Emojis: []SysFaceEntry{zero}}}}, nil
	}}
	store := NewSysFaceStore(SysFaceStoreOptions{
		Storage: storage,
		FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) {
			fetches.Add(1)
			return nil, errors.New("network must not be used")
		},
	})
	if err := store.EnsureReady(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if got := store.Lookup(0); got == nil || got.QDes != "/惊讶" {
		t.Fatalf("face zero = %#v", got)
	}
	if classification, err := store.Classify(0); err != nil || classification.Kind != FaceWireClassic || fetches.Load() != 0 {
		t.Fatalf("classification = %#v, %v, fetches=%d", classification, err, fetches.Load())
	}
}

func TestSysFaceStoreRefreshPersistsOnceWithFrozenClock(t *testing.T) {
	var saves []SysFaceCatalogSnapshot
	store := NewSysFaceStore(SysFaceStoreOptions{
		Storage: storageFuncs{save: func(_ context.Context, snapshot SysFaceCatalogSnapshot) error {
			saves = append(saves, snapshot)
			return nil
		}},
		Now: func() int64 { return 456 },
		FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) {
			return faceCatalog(), nil
		},
	})
	packs, err := store.Refresh(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(saves) != 1 || saves[0].SchemaVersion != 1 || saves[0].FetchedAt != 456 || !reflect.DeepEqual(saves[0].Packs, packs) {
		t.Fatalf("saved snapshots = %#v", saves)
	}
	if saves[0].Packs[1].Emojis[0].EmojiNameAlias == nil {
		t.Fatal("validated empty aliases were persisted as null")
	}
	// Returned packs and persisted packs are defensive copies.
	packs[0].Emojis[0].QDes = "mutated"
	if store.Lookup(14).QDes != "/微笑" || saves[0].Packs[0].Emojis[0].QDes != "/微笑" {
		t.Fatal("caller mutation leaked into indexed or saved catalog")
	}
}

func TestSysFaceStoreRefreshCoalescingUsesOneFetchAndSave(t *testing.T) {
	var fetches, saves atomic.Int32
	saveStarted := make(chan struct{})
	releaseSave := make(chan struct{})
	store := NewSysFaceStore(SysFaceStoreOptions{
		FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) {
			fetches.Add(1)
			return faceCatalog(), nil
		},
		Storage: storageFuncs{save: func(ctx context.Context, _ SysFaceCatalogSnapshot) error {
			saves.Add(1)
			close(saveStarted)
			select {
			case <-releaseSave:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}},
	})
	firstResult := make(chan error, 1)
	go func() {
		_, err := store.Refresh(context.Background(), nil)
		firstResult <- err
	}()
	<-saveStarted

	// A second caller selects the in-flight operation. Cancellation of that
	// waiter must not start another fetch or cancel the owner's persistence.
	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	cancelWaiter()
	if _, err := store.Refresh(waiterCtx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiter error = %v", err)
	}
	close(releaseSave)
	if err := <-firstResult; err != nil {
		t.Fatal(err)
	}
	if fetches.Load() != 1 || saves.Load() != 1 {
		t.Fatalf("fetches=%d saves=%d", fetches.Load(), saves.Load())
	}
}

func TestSysFaceStoreLateCacheCannotReplaceRefresh(t *testing.T) {
	for _, outcome := range []string{"snapshot", "error"} {
		t.Run(outcome, func(t *testing.T) {
			loadStarted := make(chan struct{})
			releaseLoad := make(chan struct{})
			cacheErr := errors.New("obsolete cache read failed")
			storage := storageFuncs{load: func(ctx context.Context) (*SysFaceCatalogSnapshot, error) {
				close(loadStarted)
				select {
				case <-releaseLoad:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				if outcome == "error" {
					return nil, cacheErr
				}
				return &SysFaceCatalogSnapshot{SchemaVersion: 1, FetchedAt: 1, Packs: faceCatalog()[:1]}, nil
			}}
			store := NewSysFaceStore(SysFaceStoreOptions{
				Storage: storage,
				FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) {
					return faceCatalog(), nil
				},
			})
			ready := make(chan error, 1)
			go func() { ready <- store.EnsureReady(context.Background(), nil) }()
			<-loadStarted
			if _, err := store.Refresh(context.Background(), nil); err != nil {
				t.Fatal(err)
			}
			close(releaseLoad)
			if err := <-ready; err != nil {
				t.Fatalf("late cache %s superseded refresh: %v", outcome, err)
			}
			if got := store.Lookup(392); got == nil || got.QSid != "392" {
				t.Fatalf("refreshed face missing: %#v", got)
			}
		})
	}
}

func TestSysFaceStoreFailedCacheRetainedUntilRefresh(t *testing.T) {
	cacheErr := errors.New("corrupt cache")
	var loads, fetches atomic.Int32
	store := NewSysFaceStore(SysFaceStoreOptions{
		Storage: storageFuncs{load: func(context.Context) (*SysFaceCatalogSnapshot, error) {
			loads.Add(1)
			return nil, cacheErr
		}},
		FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) {
			fetches.Add(1)
			return faceCatalog(), nil
		},
	})
	for i := 0; i < 2; i++ {
		if err := store.EnsureReady(context.Background(), nil); !errors.Is(err, cacheErr) {
			t.Fatalf("EnsureReady error = %v", err)
		}
	}
	if loads.Load() != 1 || fetches.Load() != 0 {
		t.Fatalf("loads=%d fetches=%d", loads.Load(), fetches.Load())
	}
	if _, err := store.Refresh(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureReady(context.Background(), nil); err != nil {
		t.Fatalf("repaired EnsureReady: %v", err)
	}
}

func TestSysFaceStorePrewarmFailureRetryAndCompletionSharing(t *testing.T) {
	var loads, fetches atomic.Int32
	store := NewSysFaceStore(SysFaceStoreOptions{
		Storage: storageFuncs{load: func(context.Context) (*SysFaceCatalogSnapshot, error) {
			loads.Add(1)
			return nil, errors.New("bad cache is repaired by refresh")
		}},
		FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) {
			if fetches.Add(1) == 1 {
				return nil, errors.New("network failed")
			}
			return faceCatalog(), nil
		},
	})
	if err := store.Prewarm(context.Background(), nil); err == nil {
		t.Fatal("first prewarm unexpectedly succeeded")
	}
	for i := 0; i < 2; i++ {
		if err := store.Prewarm(context.Background(), nil); err != nil {
			t.Fatalf("prewarm retry/completed call: %v", err)
		}
	}
	if loads.Load() != 1 || fetches.Load() != 2 {
		t.Fatalf("loads=%d fetches=%d", loads.Load(), fetches.Load())
	}
}

func TestSysFaceStoreSingleFaceNotFoundFailureAndRetry(t *testing.T) {
	t.Run("authoritative not found is cached", func(t *testing.T) {
		var lookups atomic.Int32
		store := NewSysFaceStore(SysFaceStoreOptions{
			FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) { return faceCatalog(), nil },
			FetchFace: func(context.Context, OidbSender, int) (*SysFaceEntry, error) {
				lookups.Add(1)
				return nil, nil
			},
		})
		for i := 0; i < 2; i++ {
			entry, err := store.Resolve(context.Background(), nil, 99999)
			if err != nil || entry != nil {
				t.Fatalf("Resolve = %#v, %v", entry, err)
			}
		}
		if classification, err := store.ResolveWire(context.Background(), nil, 99999); err != nil || classification.Kind != FaceWireSmall {
			t.Fatalf("ResolveWire = %#v, %v", classification, err)
		}
		if lookups.Load() != 1 {
			t.Fatalf("single lookups = %d", lookups.Load())
		}
	})

	t.Run("failure cleans pending lookup for retry", func(t *testing.T) {
		lookupErr := errors.New("lookup failed")
		var lookups atomic.Int32
		store := NewSysFaceStore(SysFaceStoreOptions{
			FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) { return faceCatalog(), nil },
			FetchFace: func(context.Context, OidbSender, int) (*SysFaceEntry, error) {
				if lookups.Add(1) == 1 {
					return nil, lookupErr
				}
				entry := catalogFace("507", int32Pointer(1), int32Pointer(4), int32Pointer(107), "")
				return &entry, nil
			},
		})
		if _, err := store.ResolveWire(context.Background(), nil, 507); !errors.Is(err, lookupErr) {
			t.Fatalf("first lookup error = %v", err)
		}
		if got := store.Lookup(507); got != nil {
			t.Fatalf("failed lookup cached: %#v", got)
		}
		classification, err := store.ResolveWire(context.Background(), nil, 507)
		if err != nil || classification.Kind != FaceWireSuper || classification.StickerID != "107" || lookups.Load() != 2 {
			t.Fatalf("retry = %#v, %v, lookups=%d", classification, err, lookups.Load())
		}
	})
}

func TestSysFaceStoreConcurrentSingleFaceLookupSharesRequest(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var lookups atomic.Int32
	store := NewSysFaceStore(SysFaceStoreOptions{
		FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) { return faceCatalog(), nil },
		FetchFace: func(ctx context.Context, _ OidbSender, _ int) (*SysFaceEntry, error) {
			lookups.Add(1)
			close(started)
			select {
			case <-release:
				entry := catalogFace("507", int32Pointer(1), int32Pointer(4), int32Pointer(107), "")
				return &entry, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	})
	first := make(chan error, 1)
	go func() {
		_, err := store.ResolveWire(context.Background(), nil, 507)
		first <- err
	}()
	<-started
	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	cancelWaiter()
	if _, err := store.ResolveWire(waiterCtx, nil, 507); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting lookup error = %v", err)
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if lookups.Load() != 1 {
		t.Fatalf("single-face requests = %d", lookups.Load())
	}
}

func TestSysFaceStoreResolveWaitsForPrewarmRefresh(t *testing.T) {
	stale := catalogFace("392", int32Pointer(1), int32Pointer(1), int32Pointer(52), "")
	fresh := catalogFace("392", int32Pointer(3), int32Pointer(2), int32Pointer(38), "")
	fetchStarted := make(chan struct{})
	releaseFetch := make(chan struct{})
	store := NewSysFaceStore(SysFaceStoreOptions{
		Storage: storageFuncs{load: func(context.Context) (*SysFaceCatalogSnapshot, error) {
			return &SysFaceCatalogSnapshot{SchemaVersion: 1, FetchedAt: 1, Packs: []SysFacePackEntry{{PackName: "旧目录", Emojis: []SysFaceEntry{stale}}}}, nil
		}},
		FetchCatalog: func(ctx context.Context, _ OidbSender) ([]SysFacePackEntry, error) {
			close(fetchStarted)
			select {
			case <-releaseFetch:
				return []SysFacePackEntry{{PackName: "新目录", Emojis: []SysFaceEntry{fresh}}}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	})
	prewarm := make(chan error, 1)
	go func() { prewarm <- store.Prewarm(context.Background(), nil) }()
	<-fetchStarted
	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	cancelWaiter()
	if _, err := store.ResolveWire(waiterCtx, nil, 392); !errors.Is(err, context.Canceled) {
		t.Fatalf("resolve did not wait for prewarm refresh: %v", err)
	}
	close(releaseFetch)
	if err := <-prewarm; err != nil {
		t.Fatal(err)
	}
	classification, err := store.ResolveWire(context.Background(), nil, 392)
	if err != nil || classification.StickerID != "38" {
		t.Fatalf("refreshed classification = %#v, %v", classification, err)
	}
}

func TestSysFaceStoreRejectsMismatchedSingleFace(t *testing.T) {
	for _, entry := range []SysFaceEntry{
		catalogFace("506", int32Pointer(1), int32Pointer(4), int32Pointer(107), ""),
		catalogFace("507", int32Pointer(1), int32Pointer(4), nil, ""),
	} {
		store := NewSysFaceStore(SysFaceStoreOptions{
			FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) { return faceCatalog(), nil },
			FetchFace: func(context.Context, OidbSender, int) (*SysFaceEntry, error) {
				copy := entry
				return &copy, nil
			},
		})
		if _, err := store.ResolveWire(context.Background(), nil, 507); err == nil {
			t.Fatalf("invalid single face accepted: %#v", entry)
		}
		if got := store.Lookup(507); got != nil {
			t.Fatalf("invalid single face cached: %#v", got)
		}
	}
}

func TestSysFaceStoreRefreshSupersedesStaleSingleLookup(t *testing.T) {
	for _, outcome := range []string{"result", "error"} {
		t.Run(outcome, func(t *testing.T) {
			started := make(chan struct{})
			release := make(chan struct{})
			var calls atomic.Int32
			latest := catalogFace("507", int32Pointer(1), int32Pointer(4), int32Pointer(108), "")
			store := NewSysFaceStore(SysFaceStoreOptions{
				FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) { return faceCatalog(), nil },
				FetchFace: func(ctx context.Context, _ OidbSender, _ int) (*SysFaceEntry, error) {
					if calls.Add(1) == 1 {
						close(started)
						select {
						case <-release:
						case <-ctx.Done():
							return nil, ctx.Err()
						}
						if outcome == "error" {
							return nil, errors.New("outdated lookup failed")
						}
						stale := catalogFace("507", int32Pointer(1), int32Pointer(4), int32Pointer(107), "")
						return &stale, nil
					}
					copy := latest
					return &copy, nil
				},
			})
			first := make(chan struct {
				wire FaceWire
				err  error
			}, 1)
			go func() {
				classification, err := store.ResolveWire(context.Background(), nil, 507)
				first <- struct {
					wire FaceWire
					err  error
				}{classification, err}
			}()
			<-started
			if _, err := store.Refresh(context.Background(), nil); err != nil {
				t.Fatal(err)
			}
			second, err := store.ResolveWire(context.Background(), nil, 507)
			if err != nil || second.StickerID != "108" {
				t.Fatalf("new lookup = %#v, %v", second, err)
			}
			close(release)
			oldResult := <-first
			if oldResult.err != nil || oldResult.wire.StickerID != "108" {
				t.Fatalf("stale caller = %#v, %v", oldResult.wire, oldResult.err)
			}
			if got := store.Lookup(507); got == nil || *got.AniStickerID != 108 || calls.Load() != 2 {
				t.Fatalf("latest cached entry = %#v, calls=%d", got, calls.Load())
			}
		})
	}
}

func TestSysFaceStoreSaveFailureKeepsValidatedCatalogAndReturnsError(t *testing.T) {
	saveErr := errors.New("disk full")
	var fetches atomic.Int32
	store := NewSysFaceStore(SysFaceStoreOptions{
		FetchCatalog: func(context.Context, OidbSender) ([]SysFacePackEntry, error) {
			fetches.Add(1)
			return faceCatalog(), nil
		},
		Storage: storageFuncs{save: func(context.Context, SysFaceCatalogSnapshot) error { return saveErr }},
	})
	if _, err := store.Refresh(context.Background(), nil); !errors.Is(err, saveErr) {
		t.Fatalf("Refresh error = %v", err)
	}
	entry, err := store.Resolve(context.Background(), nil, 392)
	if err != nil || entry == nil || entry.QSid != "392" || fetches.Load() != 1 {
		t.Fatalf("Resolve after save failure = %#v, %v, fetches=%d", entry, err, fetches.Load())
	}
}

type oidbSenderFunc func(context.Context, string, []byte, ...time.Duration) (ext.SendPacketResult, error)

func (f oidbSenderFunc) SendRawPacket(ctx context.Context, command string, body []byte, timeout ...time.Duration) (ext.SendPacketResult, error) {
	return f(ctx, command, body, timeout...)
}

func TestSysFaceStoreDefaultsUseExistingExtServices(t *testing.T) {
	var mu sync.Mutex
	var commands []string
	sender := oidbSenderFunc(func(_ context.Context, command string, _ []byte, _ ...time.Duration) (ext.SendPacketResult, error) {
		mu.Lock()
		commands = append(commands, command)
		mu.Unlock()
		var schema *wire.Schema
		var body wire.Message
		switch command {
		case "OidbSvcTrpcTcp.0x9154_1":
			schema = proton.OidbActionsSysFacesOidbFetchSysFacesRespSchema
			body = wire.Message{"commonFace": wire.Message{"emojiList": []wire.Message{{
				"emojiPackName": "经典", "emojiDetail": []wire.Message{{"qSid": "14", "qDes": "/微笑"}},
			}}}}
		case "OidbSvcTrpcTcp.0x9155_1":
			schema = proton.OidbActionsSysFacesOidbFetchSysFaceRespSchema
			body = wire.Message{"emoji": wire.Message{
				"qSid": "507", "aniStickerType": int32(1), "aniStickerPackId": int32(4), "aniStickerId": int32(107),
			}}
		default:
			return ext.SendPacketResult{}, errors.New("unexpected command " + command)
		}
		payload, err := ext.EncodeOidbEnvelope(schema, ext.OidbEnvelope{Body: body})
		if err != nil {
			return ext.SendPacketResult{}, err
		}
		return ext.SendPacketResult{Success: true, GotResponse: true, ResponseData: payload}, nil
	})
	store := NewSysFaceStore()
	if _, err := store.Refresh(context.Background(), sender); err != nil {
		t.Fatal(err)
	}
	classification, err := store.ResolveWire(context.Background(), sender, 507)
	if err != nil || !reflect.DeepEqual(classification, FaceWire{Kind: FaceWireSuper, PackID: "4", StickerID: "107", StickerType: 1}) {
		t.Fatalf("default single service = %#v, %v", classification, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(commands, []string{"OidbSvcTrpcTcp.0x9154_1", "OidbSvcTrpcTcp.0x9155_1"}) {
		t.Fatalf("commands = %v", commands)
	}
}
