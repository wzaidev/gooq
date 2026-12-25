package ext

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Entry is a type-erased, inspectable registry item. Build preserves offline
// wire-oracle testing; Invoke executes the same service-specific validation as
// the typed ExtensionService method.
type Entry struct {
	Family            string
	Name              string
	Command           int32
	SubCommand        int32
	UINForm           bool
	DynamicCommand    bool
	DynamicSubCommand bool
	Build             func(context.Context, any, any) (BuiltOidbRequest, error)
	Invoke            func(context.Context, any, any, ...time.Duration) (any, error)
}

func (e Entry) ID() string { return e.Family + "/" + e.Name }

// NewEntry type-erases a custom raw-protocol extension for Registry. Most
// callers can use Registry.Register with an ExtensionService instead.
func NewEntry[TCtx, TParams, TResult any](
	family, name string,
	build func(context.Context, TCtx, TParams) (BuiltOidbRequest, error),
	invoke func(context.Context, TCtx, TParams, ...time.Duration) (TResult, error),
) Entry {
	return Entry{
		Family: family, Name: name,
		Build: func(ctx context.Context, dependencies, params any) (BuiltOidbRequest, error) {
			runtimeCtx, ok := dependencies.(TCtx)
			if !ok {
				return BuiltOidbRequest{}, fmt.Errorf("ext: %s/%s received incompatible dependencies %T", family, name, dependencies)
			}
			typedParams, ok := params.(TParams)
			if !ok {
				return BuiltOidbRequest{}, fmt.Errorf("ext: %s/%s received parameters %T, want %T", family, name, params, *new(TParams))
			}
			return build(ctx, runtimeCtx, typedParams)
		},
		Invoke: func(ctx context.Context, dependencies, params any, timeout ...time.Duration) (any, error) {
			runtimeCtx, ok := dependencies.(TCtx)
			if !ok {
				return nil, fmt.Errorf("ext: %s/%s received incompatible dependencies %T", family, name, dependencies)
			}
			typedParams, ok := params.(TParams)
			if !ok {
				return nil, fmt.Errorf("ext: %s/%s received parameters %T, want %T", family, name, params, *new(TParams))
			}
			return invoke(ctx, runtimeCtx, typedParams, timeout...)
		},
	}
}

// Registrable is implemented by every ExtensionService instantiation.
type Registrable interface {
	registryEntry(family, name string) Entry
}

// Registry is safe for concurrent lookup and extension by other packages.
// Register services during process initialization when possible; lookups and
// registration are nevertheless synchronized for plugin-style users.
type Registry struct {
	mu      sync.RWMutex
	entries map[string]Entry
}

func NewRegistry() *Registry { return &Registry{entries: make(map[string]Entry)} }

func (r *Registry) Register(family, name string, service Registrable) error {
	if service == nil {
		return fmt.Errorf("ext: cannot register nil service")
	}
	return r.RegisterEntry(service.registryEntry(family, name))
}

func (r *Registry) RegisterEntry(entry Entry) error {
	if r == nil {
		return fmt.Errorf("ext: nil registry")
	}
	entry.Family = strings.TrimSpace(entry.Family)
	entry.Name = strings.TrimSpace(entry.Name)
	if entry.Family == "" || entry.Name == "" || strings.Contains(entry.Family, "/") || strings.Contains(entry.Name, "/") {
		return fmt.Errorf("ext: invalid service registry name %q", entry.ID())
	}
	if entry.Build == nil || entry.Invoke == nil {
		return fmt.Errorf("ext: service %s has no build/invoke implementation", entry.ID())
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries == nil {
		r.entries = make(map[string]Entry)
	}
	id := entry.ID()
	if _, exists := r.entries[id]; exists {
		return fmt.Errorf("ext: service %s is already registered", id)
	}
	r.entries[id] = entry
	return nil
}

func (r *Registry) MustRegister(family, name string, service Registrable) {
	if err := r.Register(family, name, service); err != nil {
		panic(err)
	}
}

func (r *Registry) Lookup(family, name string) (Entry, bool) {
	if r == nil {
		return Entry{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.entries[family+"/"+name]
	return entry, ok
}

func (r *Registry) Entries() []Entry {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	entries := make([]Entry, 0, len(r.entries))
	for _, entry := range r.entries {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID() < entries[j].ID() })
	return entries
}

// DefaultRegistry contains the bundled base/common services. Other packages
// can register later group-file, flash-transfer, web, or private extensions
// without modifying this package.
var DefaultRegistry = NewRegistry()
