package event

import (
	"sync"
	"sync/atomic"
)

// DefaultFlowBuffer matches Acidify's MutableSharedFlow extraBufferCapacity.
const DefaultFlowBuffer = 100

// Flow is a multi-subscriber, no-replay event stream. Publish never waits for a
// slow subscriber: a full subscriber queue drops its oldest event and retains
// the newest one, matching BufferOverflow.DROP_OLDEST.
type Flow struct {
	mu          sync.RWMutex
	subscribers map[uint64]chan Event
	nextID      uint64
	closed      bool
	dropped     atomic.Uint64
}

func NewFlow() *Flow {
	return &Flow{subscribers: make(map[uint64]chan Event)}
}

// Subscription owns one independent queue. Close is idempotent and does not
// affect other subscribers or the Flow.
type Subscription struct {
	flow   *Flow
	id     uint64
	events <-chan Event
	once   sync.Once
}

func (s *Subscription) Events() <-chan Event {
	if s == nil {
		return nil
	}
	return s.events
}

func (s *Subscription) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() { s.flow.unsubscribe(s.id) })
}

// Subscribe creates a subscriber with Acidify's default capacity of 100.
func (f *Flow) Subscribe() *Subscription { return f.SubscribeWithCapacity(DefaultFlowBuffer) }

// SubscribeWithCapacity is useful for custom consumers and deterministic
// overflow tests. Non-positive capacities are clamped to one; Acidify's public
// event flow always uses Subscribe and therefore retains its exact capacity.
func (f *Flow) SubscribeWithCapacity(capacity int) *Subscription {
	if capacity < 1 {
		capacity = 1
	}
	if f == nil {
		closed := make(chan Event)
		close(closed)
		return &Subscription{events: closed}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	id := f.nextID
	events := make(chan Event, capacity)
	if !f.closed {
		f.subscribers[id] = events
	} else {
		close(events)
	}
	return &Subscription{flow: f, id: id, events: events}
}

// Publish synchronously offers the event to every current subscriber without
// blocking. With no subscribers the event is not replayed later.
func (f *Flow) Publish(value Event) {
	if f == nil || value == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	for _, events := range f.subscribers {
		select {
		case events <- value:
			continue
		default:
		}
		// The queue was full at the non-blocking send above. Remove exactly
		// one oldest value, then retain the new event. A concurrent receiver
		// may make room first, in which case no value needs to be discarded.
		select {
		case <-events:
			f.dropped.Add(1)
		default:
		}
		events <- value
	}
}

func (f *Flow) unsubscribe(id uint64) {
	if f == nil {
		return
	}
	f.mu.Lock()
	if events, ok := f.subscribers[id]; ok {
		delete(f.subscribers, id)
		close(events)
	}
	f.mu.Unlock()
}

// Dropped reports the number of oldest events discarded from full queues.
func (f *Flow) Dropped() uint64 {
	if f == nil {
		return 0
	}
	return f.dropped.Load()
}

// Close closes every current subscription. It is safe to call repeatedly.
func (f *Flow) Close() {
	if f == nil {
		return
	}
	f.mu.Lock()
	if !f.closed {
		f.closed = true
		for id, events := range f.subscribers {
			close(events)
			delete(f.subscribers, id)
		}
	}
	f.mu.Unlock()
}
