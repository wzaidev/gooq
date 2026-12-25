// Package entity provides live views and coordinated caches for bot contacts.
package entity

import (
	"context"
	"errors"
	"sync"
)

type Binding[T any] struct {
	mu   sync.RWMutex
	data T
}

func NewBinding[T any](data T) *Binding[T] { return &Binding[T]{data: data} }

func (b *Binding[T]) Data() T {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.data
}

func (b *Binding[T]) Update(data T) {
	b.mu.Lock()
	b.data = data
	b.mu.Unlock()
}

type Pair[K comparable, D any] struct {
	Key  K
	Data D
}

type Cache[K comparable, V any, D any] struct {
	loader  func(context.Context) ([]Pair[K, D], error)
	factory func(D) V
	update  func(V, D)
	onError func(error)

	dataMu sync.RWMutex
	data   map[K]V
	order  []K

	updateMu sync.Mutex
	running  bool
	done     chan struct{}
	result   error
}

func NewCache[K comparable, V any, D any](loader func(context.Context) ([]Pair[K, D], error), factory func(D) V, update func(V, D), onError func(error)) *Cache[K, V, D] {
	return &Cache[K, V, D]{loader: loader, factory: factory, update: update, onError: onError, data: map[K]V{}}
}

func (c *Cache[K, V, D]) GetCached(key K) (V, bool) {
	c.dataMu.RLock()
	value, ok := c.data[key]
	c.dataMu.RUnlock()
	return value, ok
}

func (c *Cache[K, V, D]) Get(ctx context.Context, key K, forceUpdate bool) (V, bool, error) {
	value, ok := c.GetCached(key)
	if !ok || forceUpdate {
		if err := c.Update(ctx); err != nil {
			var zero V
			return zero, false, err
		}
		value, ok = c.GetCached(key)
	}
	return value, ok, nil
}

func (c *Cache[K, V, D]) GetAll(ctx context.Context, forceUpdate bool) ([]V, error) {
	c.dataMu.RLock()
	empty := len(c.data) == 0
	c.dataMu.RUnlock()
	if empty || forceUpdate {
		if err := c.Update(ctx); err != nil {
			return nil, err
		}
	}
	c.dataMu.RLock()
	values := make([]V, 0, len(c.data))
	for _, key := range c.order {
		values = append(values, c.data[key])
	}
	c.dataMu.RUnlock()
	return values, nil
}

// Update serializes refreshes. Duplicate callers wait for the active load and
// do not issue another request. Ordinary loader failures are reported without
// replacing existing data. Cancellation and pagination errors are returned to
// every waiter so an incomplete list cannot masquerade as a complete cache.
func (c *Cache[K, V, D]) Update(ctx context.Context) error {
	c.updateMu.Lock()
	if c.running {
		done := c.done
		c.updateMu.Unlock()
		select {
		case <-done:
			c.updateMu.Lock()
			result := c.result
			c.updateMu.Unlock()
			return result
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.running = true
	c.result = nil
	c.done = make(chan struct{})
	done := c.done
	c.updateMu.Unlock()

	data, err := c.loader(ctx)
	if err == nil {
		c.AcceptData(data)
	} else {
		if c.onError != nil {
			c.onError(err)
		}
		var pagination interface{ Pagination() }
		if errors.As(err, &pagination) {
			c.updateMu.Lock()
			c.result = err
			c.updateMu.Unlock()
		}
	}

	c.updateMu.Lock()
	c.running = false
	close(done)
	result := c.result
	c.updateMu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return result
}

func (c *Cache[K, V, D]) AcceptData(input []Pair[K, D]) {
	c.dataMu.Lock()
	defer c.dataMu.Unlock()
	next := make(map[K]V, len(input))
	order := make([]K, 0, len(input))
	for _, pair := range input {
		key, data := pair.Key, pair.Data
		if existing, duplicate := next[key]; duplicate {
			if c.update != nil {
				c.update(existing, data)
			}
			continue
		}
		if existing, ok := c.data[key]; ok {
			if c.update != nil {
				c.update(existing, data)
			}
			next[key] = existing
		} else {
			next[key] = c.factory(data)
		}
		order = append(order, key)
	}
	c.data = next
	c.order = order
}
