package system

import (
	"fmt"
	"sync"
	"sync/atomic"
)

// CommandKickNT is the server push command for forced-offline notifications.
const CommandKickNT = "trpc.qq_new_tech.status_svc.StatusService.KickNT"

// DefaultRawPacketBuffer matches Acidify's MutableSharedFlow extra buffer capacity.
const DefaultRawPacketBuffer = 100

// RawSsoPacket is a raw SSO protocol packet observed at the transport boundary.
// Like Acidify's @UnsafeAcidifyApi RawSsoPacket, payloads are untrusted wire
// bytes and must not be confused with protocol service responses or events.
type RawSsoPacket interface {
	rawSsoPacket()
}

// RawSsoOutgoing is an outgoing request packet sent by the client.
type RawSsoOutgoing struct {
	Command  string
	Sequence int32
	Payload  []byte
}

func (RawSsoOutgoing) rawSsoPacket() {}

func (p RawSsoOutgoing) String() string {
	return fmt.Sprintf("RawSsoPacket.Outgoing(command=%s, sequence=%d, bytes=%d)", p.Command, p.Sequence, len(p.Payload))
}

// RawSsoResponse is a direct reply matched to an in-flight outgoing request.
type RawSsoResponse struct {
	Command  string
	Sequence int32
	Payload  []byte
	RetCode  int32
	Extra    *string
}

func (RawSsoResponse) rawSsoPacket() {}

func (p RawSsoResponse) String() string {
	return fmt.Sprintf("RawSsoPacket.Response(command=%s, sequence=%d, retCode=%d, bytes=%d)", p.Command, p.Sequence, p.RetCode, len(p.Payload))
}

// RawSsoPush is an unsolicited server push, including cross-command async
// callbacks such as RegisterProxy.*. HandledInternally is true when the client
// consumes the push internally (for example KickNT forced-offline handling)
// instead of (or before) forwarding it to user event decoding.
type RawSsoPush struct {
	Command           string
	Sequence          int32
	Payload           []byte
	HandledInternally bool
}

func (RawSsoPush) rawSsoPacket() {}

func (p RawSsoPush) String() string {
	return fmt.Sprintf("RawSsoPacket.Push(command=%s, sequence=%d, bytes=%d, handledInternally=%t)", p.Command, p.Sequence, len(p.Payload), p.HandledInternally)
}

// RawPacketCommand extracts the SSO command from any RawSsoPacket variant.
func RawPacketCommand(packet RawSsoPacket) string {
	switch value := packet.(type) {
	case RawSsoOutgoing:
		return value.Command
	case *RawSsoOutgoing:
		return value.Command
	case RawSsoResponse:
		return value.Command
	case *RawSsoResponse:
		return value.Command
	case RawSsoPush:
		return value.Command
	case *RawSsoPush:
		return value.Command
	default:
		return ""
	}
}

func cloneRawSsoPacket(packet RawSsoPacket) RawSsoPacket {
	switch value := packet.(type) {
	case RawSsoOutgoing:
		value.Payload = append([]byte(nil), value.Payload...)
		return value
	case *RawSsoOutgoing:
		cloned := *value
		cloned.Payload = append([]byte(nil), value.Payload...)
		return cloned
	case RawSsoResponse:
		value.Payload = append([]byte(nil), value.Payload...)
		if value.Extra != nil {
			extra := *value.Extra
			value.Extra = &extra
		}
		return value
	case *RawSsoResponse:
		cloned := *value
		cloned.Payload = append([]byte(nil), value.Payload...)
		if value.Extra != nil {
			extra := *value.Extra
			cloned.Extra = &extra
		}
		return cloned
	case RawSsoPush:
		value.Payload = append([]byte(nil), value.Payload...)
		return value
	case *RawSsoPush:
		cloned := *value
		cloned.Payload = append([]byte(nil), value.Payload...)
		return cloned
	default:
		return packet
	}
}

type rawPacketSubscriber struct {
	packets chan RawSsoPacket
	filter  func(RawSsoPacket) bool
}

// RawPacketFlow is a multi-subscriber, no-replay raw packet stream. Each
// subscriber has an independent bounded queue; overflow drops that queue's
// oldest packet and retains the newest one (DROP_OLDEST).
type RawPacketFlow struct {
	mu          sync.RWMutex
	subscribers map[uint64]rawPacketSubscriber
	nextID      uint64
	closed      bool
	dropped     atomic.Uint64
}

func NewRawPacketFlow() *RawPacketFlow {
	return &RawPacketFlow{subscribers: make(map[uint64]rawPacketSubscriber)}
}

// RawPacketSubscription owns one independent raw packet queue.
type RawPacketSubscription struct {
	flow    *RawPacketFlow
	id      uint64
	packets <-chan RawSsoPacket
	once    sync.Once
}

func (s *RawPacketSubscription) Packets() <-chan RawSsoPacket {
	if s == nil {
		return nil
	}
	return s.packets
}

func (s *RawPacketSubscription) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() { s.flow.unsubscribe(s.id) })
}

func (f *RawPacketFlow) Subscribe() *RawPacketSubscription {
	return f.SubscribeWithCapacity(DefaultRawPacketBuffer)
}

func (f *RawPacketFlow) SubscribeWithCapacity(capacity int) *RawPacketSubscription {
	return f.SubscribeFiltered(capacity, nil)
}

// SubscribeFiltered creates one independent queue and invokes filter only when
// a packet is published. The filter must be fast and must not call back into
// the flow. Passing a nil filter subscribes to every packet.
func (f *RawPacketFlow) SubscribeFiltered(capacity int, filter func(RawSsoPacket) bool) *RawPacketSubscription {
	if capacity < 1 {
		capacity = 1
	}
	if f == nil {
		closed := make(chan RawSsoPacket)
		close(closed)
		return &RawPacketSubscription{packets: closed}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	id := f.nextID
	packets := make(chan RawSsoPacket, capacity)
	if !f.closed {
		f.subscribers[id] = rawPacketSubscriber{packets: packets, filter: filter}
	} else {
		close(packets)
	}
	return &RawPacketSubscription{flow: f, id: id, packets: packets}
}

// Publish synchronously offers packet to every matching subscriber without
// blocking. Each subscriber receives an isolated deep copy of the slices.
func (f *RawPacketFlow) Publish(packet RawSsoPacket) {
	if f == nil || packet == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	for _, subscriber := range f.subscribers {
		if subscriber.filter != nil && !subscriber.filter(packet) {
			continue
		}
		value := cloneRawSsoPacket(packet)
		select {
		case subscriber.packets <- value:
			continue
		default:
		}
		select {
		case <-subscriber.packets:
			f.dropped.Add(1)
		default:
		}
		subscriber.packets <- value
	}
}

func (f *RawPacketFlow) unsubscribe(id uint64) {
	if f == nil {
		return
	}
	f.mu.Lock()
	if subscriber, ok := f.subscribers[id]; ok {
		delete(f.subscribers, id)
		close(subscriber.packets)
	}
	f.mu.Unlock()
}

// Dropped reports the number of oldest packets discarded from full queues.
func (f *RawPacketFlow) Dropped() uint64 {
	if f == nil {
		return 0
	}
	return f.dropped.Load()
}

// Close closes every current subscription. It is safe to call repeatedly.
func (f *RawPacketFlow) Close() {
	if f == nil {
		return
	}
	f.mu.Lock()
	if !f.closed {
		f.closed = true
		for id, subscriber := range f.subscribers {
			close(subscriber.packets)
			delete(f.subscribers, id)
		}
	}
	f.mu.Unlock()
}
