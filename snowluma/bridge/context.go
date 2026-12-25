// Package bridge contains the protocol-layer, per-account SnowLuma bridge
// capabilities that do not depend on a concrete client or packet pipeline.
package bridge

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wzaidev/gooq/snowluma/eventbus"
	"github.com/wzaidev/gooq/snowluma/identity"
)

const DefaultUploadedFileCacheCapacity = 1024

type FileScope string

const (
	FileScopeGroup   FileScope = "group"
	FileScopePrivate FileScope = "private"
)

// UploadedFileMeta reconstructs a complete file element when a later send only
// echoes file_id. GroupID is set for group scope; UserID for private scope.
type UploadedFileMeta struct {
	FileID       string
	Scope        FileScope
	GroupID      uint64
	BusID        uint32
	UserID       uint64
	FileName     string
	FileSize     uint64
	FileMD5      []byte
	FileSHA1     []byte
	FileHash     string
	RememberedAt int64 // Unix milliseconds, supplied by the upload observation.
}

func cloneMetadata(meta UploadedFileMeta) UploadedFileMeta {
	meta.FileMD5 = append([]byte(nil), meta.FileMD5...)
	meta.FileSHA1 = append([]byte(nil), meta.FileSHA1...)
	return meta
}

// UploadedFileCache is an insertion-ordered bounded cache, not an LRU. Recall
// does not refresh recency, matching SnowLuma's Bridge Map behavior.
type UploadedFileCache struct {
	mu       sync.RWMutex
	capacity int
	entries  map[string]UploadedFileMeta
	order    []string
}

func NewUploadedFileCache(capacity int) *UploadedFileCache {
	if capacity <= 0 {
		capacity = DefaultUploadedFileCacheCapacity
	}
	return &UploadedFileCache{capacity: capacity, entries: make(map[string]UploadedFileMeta)}
}

func (c *UploadedFileCache) Remember(meta UploadedFileMeta) {
	if c == nil || meta.FileID == "" {
		return
	}
	meta = cloneMetadata(meta)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= c.capacity && len(c.order) > 0 {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.entries, oldest)
	}
	if _, exists := c.entries[meta.FileID]; !exists {
		c.order = append(c.order, meta.FileID)
	}
	c.entries[meta.FileID] = meta
}

func (c *UploadedFileCache) Recall(fileID string) (UploadedFileMeta, bool) {
	if c == nil || fileID == "" {
		return UploadedFileMeta{}, false
	}
	c.mu.RLock()
	meta, ok := c.entries[fileID]
	c.mu.RUnlock()
	if !ok {
		return UploadedFileMeta{}, false
	}
	return cloneMetadata(meta), true
}

func (c *UploadedFileCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries)
}

// Generators owns SnowLuma's monotonic client sequence and golden-ratio message
// random sequence. Atomics preserve behavior under concurrent API calls.
type Generators struct {
	clientSequence atomic.Uint64
	messageRandom  atomic.Uint32
}

func NewGenerators(now time.Time) *Generators {
	if now.IsZero() {
		now = time.Now()
	}
	return NewSeededGenerators(
		uint64(100000000+now.UnixMilli()%1000000000),
		uint32(now.UnixMilli()),
	)
}

func NewSeededGenerators(clientSequence uint64, messageRandom uint32) *Generators {
	generators := &Generators{}
	generators.clientSequence.Store(clientSequence)
	generators.messageRandom.Store(messageRandom)
	return generators
}

// NextClientSequence returns seed+1, seed+2, ... and wraps as uint64.
func (g *Generators) NextClientSequence() uint64 {
	return g.clientSequence.Add(1)
}

// NextMessageRandom advances modulo 2^32 by the golden-ratio increment and
// returns the positive signed-31-bit representation used on the wire.
func (g *Generators) NextMessageRandom() uint32 {
	return g.messageRandom.Add(0x9e3779b9) & 0x7fffffff
}

// Context groups the account-local identity, events, cache, and generators.
// Packet I/O and packet-pipeline registration intentionally remain outside this
// package until their SnowLuma-specific integration is implemented.
type Context struct {
	Identity *identity.Service
	Events   *eventbus.Bus

	files      *UploadedFileCache
	generators *Generators
}

func NewContext(identityService *identity.Service, events *eventbus.Bus, now time.Time) *Context {
	if events == nil {
		events = eventbus.New()
	}
	return &Context{
		Identity:   identityService,
		Events:     events,
		files:      NewUploadedFileCache(DefaultUploadedFileCacheCapacity),
		generators: NewGenerators(now),
	}
}

func (c *Context) RememberUploadedFile(meta UploadedFileMeta) {
	if c != nil {
		c.files.Remember(meta)
	}
}

func (c *Context) RecallUploadedFile(fileID string) (UploadedFileMeta, bool) {
	if c == nil {
		return UploadedFileMeta{}, false
	}
	return c.files.Recall(fileID)
}

func (c *Context) NextClientSequence() uint64 {
	return c.generators.NextClientSequence()
}

func (c *Context) NextMessageRandom() uint32 {
	return c.generators.NextMessageRandom()
}

func (c *Context) ResolveUserUID(ctx context.Context, uin uint64, groupHint ...uint64) (string, error) {
	return c.Identity.ResolveUID(ctx, uin, groupHint...)
}
