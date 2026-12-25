// Package eventbus provides SnowLuma's typed-kind and wildcard event dispatch.
package eventbus

import (
	"context"
	"fmt"
	"log"
	"runtime/debug"
	"sync"
	"sync/atomic"
)

const Wildcard = "*"

// Kind is a compile-time event type token. Use one token value for On, Off,
// Has, and Emit; the string is also available for dynamic packet pipelines.
type Kind[T any] struct {
	name string
}

func NewKind[T any](name string) Kind[T] { return Kind[T]{name: name} }
func (k Kind[T]) String() string         { return k.name }

// Handler carries a stable identity token around an event function. Go function
// values are not comparable; explicit handler IDs make Off remove exactly all
// registrations of this handler without confusing closures sharing code.
type Handler[T any] struct {
	id uint64
	fn func(context.Context, T) error
}

var nextHandlerID atomic.Uint64

func NewHandler[T any](fn func(context.Context, T) error) Handler[T] {
	if fn == nil {
		return Handler[T]{}
	}
	return Handler[T]{id: nextHandlerID.Add(1), fn: fn}
}

// Handle is a convenience for ordinary error-returning functions.
func Handle[T any](fn func(context.Context, T) error) Handler[T] { return NewHandler(fn) }

// Disposer removes only the registration that returned it. It is idempotent
// and remains harmless after Clear or after the same handler is re-registered.
type Disposer func()

type subscription struct {
	id      uint64
	handler uint64
	invoke  func(context.Context, any) error
}

// Bus dispatches a stable registration snapshot in parallel and waits for all
// handlers to settle. Handler errors and panics are isolated and reported.
type Bus struct {
	mu       sync.RWMutex
	nextID   uint64
	handlers map[string][]subscription
	any      []subscription
	reportMu sync.Mutex
	onError  func(kind string, err error)
}

type Option func(*Bus)

func WithErrorReporter(reporter func(kind string, err error)) Option {
	return func(bus *Bus) {
		if reporter != nil {
			bus.onError = reporter
		}
	}
}

func New(options ...Option) *Bus {
	bus := &Bus{
		handlers: make(map[string][]subscription),
		onError: func(kind string, err error) {
			log.Printf("SnowLuma event handler error [%s]: %v", kind, err)
		},
	}
	for _, option := range options {
		if option != nil {
			option(bus)
		}
	}
	return bus
}

// On registers a typed event handler. Subscription changes during Emit affect
// only subsequent events.
func On[T any](bus *Bus, kind Kind[T], handler Handler[T]) Disposer {
	if bus == nil || kind.name == "" || handler.id == 0 || handler.fn == nil {
		return func() {}
	}
	id := bus.add(kind.name, subscription{
		handler: handler.id,
		invoke: func(ctx context.Context, event any) error {
			typed, ok := event.(T)
			if !ok {
				return fmt.Errorf("event type %T does not match kind %q", event, kind.name)
			}
			return handler.fn(ctx, typed)
		},
	})
	return func() { bus.remove(kind.name, id, false) }
}

// OnAny subscribes a low-volume wildcard consumer such as a logger.
func (b *Bus) OnAny(handler Handler[any]) Disposer {
	if b == nil || handler.id == 0 || handler.fn == nil {
		return func() {}
	}
	id := b.add(Wildcard, subscription{handler: handler.id, invoke: handler.fn})
	return func() { b.remove(Wildcard, id, true) }
}

func (b *Bus) add(kind string, subscription subscription) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	subscription.id = b.nextID
	if kind == Wildcard {
		b.any = append(b.any, subscription)
	} else {
		b.handlers[kind] = append(b.handlers[kind], subscription)
	}
	return subscription.id
}

func (b *Bus) remove(kind string, id uint64, wildcard bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if wildcard {
		b.any = removeSubscription(b.any, id, 0)
		return
	}
	remaining, changed := removeOne(b.handlers[kind], id)
	if changed {
		if len(remaining) == 0 {
			delete(b.handlers, kind)
		} else {
			b.handlers[kind] = remaining
		}
	}
}

func removeOne(items []subscription, id uint64) ([]subscription, bool) {
	for i := range items {
		if items[i].id == id {
			copy(items[i:], items[i+1:])
			items[len(items)-1] = subscription{}
			return items[:len(items)-1], true
		}
	}
	return items, false
}

func removeSubscription(items []subscription, id, handler uint64) []subscription {
	kept := items[:0]
	for _, item := range items {
		if (id != 0 && item.id == id) || (handler != 0 && item.handler == handler) {
			continue
		}
		kept = append(kept, item)
	}
	for i := len(kept); i < len(items); i++ {
		items[i] = subscription{}
	}
	return kept
}

// Off removes every registration of this exact handler token for the kind.
func Off[T any](bus *Bus, kind Kind[T], handler Handler[T]) {
	if bus == nil || handler.id == 0 {
		return
	}
	bus.mu.Lock()
	defer bus.mu.Unlock()
	remaining := removeSubscription(bus.handlers[kind.name], 0, handler.id)
	if len(remaining) == 0 {
		delete(bus.handlers, kind.name)
	} else {
		bus.handlers[kind.name] = remaining
	}
}

// OffAny removes every wildcard registration of the handler token.
func (b *Bus) OffAny(handler Handler[any]) {
	if b == nil || handler.id == 0 {
		return
	}
	b.mu.Lock()
	b.any = removeSubscription(b.any, 0, handler.id)
	b.mu.Unlock()
}

// Has includes wildcard registrations, matching SnowLuma's has(kind).
func (b *Bus) Has(kind string) bool {
	if b == nil {
		return false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.handlers[kind])+len(b.any) > 0
}

func HasKind[T any](bus *Bus, kind Kind[T]) bool {
	return bus != nil && bus.Has(kind.name)
}

func (b *Bus) Clear() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.handlers = make(map[string][]subscription)
	b.any = nil
	b.mu.Unlock()
}

// Emit is the statically typed form of Bus.Emit.
func Emit[T any](ctx context.Context, bus *Bus, kind Kind[T], event T) {
	if bus != nil {
		bus.Emit(ctx, kind.name, event)
	}
}

// Emit dynamically dispatches an event. It always waits for every subscriber;
// context is passed to handlers but does not abandon in-flight work.
func (b *Bus) Emit(ctx context.Context, kind string, event any) {
	if b == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	b.mu.RLock()
	typed := append([]subscription(nil), b.handlers[kind]...)
	anyHandlers := append([]subscription(nil), b.any...)
	b.mu.RUnlock()

	var wait sync.WaitGroup
	wait.Add(len(typed) + len(anyHandlers))
	for _, subscription := range typed {
		subscription := subscription
		go func() {
			defer wait.Done()
			b.invoke(ctx, kind, subscription, event)
		}()
	}
	for _, subscription := range anyHandlers {
		subscription := subscription
		go func() {
			defer wait.Done()
			b.invoke(ctx, Wildcard, subscription, event)
		}()
	}
	wait.Wait()
}

func (b *Bus) invoke(ctx context.Context, reportKind string, subscription subscription, event any) {
	defer func() {
		if recovered := recover(); recovered != nil {
			b.report(reportKind, &PanicError{Value: recovered, Stack: debug.Stack()})
		}
	}()
	if err := subscription.invoke(ctx, event); err != nil {
		b.report(reportKind, err)
	}
}

func (b *Bus) report(kind string, err error) {
	defer func() {
		// Diagnostics are not allowed to take down the dispatch path either.
		_ = recover()
	}()
	// Handlers run in parallel, but reporters need not be concurrency-safe.
	b.reportMu.Lock()
	defer b.reportMu.Unlock()
	b.onError(kind, err)
}

// PanicError preserves a subscriber panic as an isolated handler failure.
type PanicError struct {
	Value any
	Stack []byte
}

func (e *PanicError) Error() string { return fmt.Sprintf("event handler panic: %v", e.Value) }
