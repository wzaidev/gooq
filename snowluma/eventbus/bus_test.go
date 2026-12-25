package eventbus

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"
)

type friendMessage struct {
	Kind string
	Seq  int
}

var friendMessageKind = NewKind[friendMessage]("friend_message")
var groupMessageKind = NewKind[friendMessage]("group_message")

func TestDispatchUsesStableSnapshot(t *testing.T) {
	bus := New(WithErrorReporter(func(string, error) {}))
	var mu sync.Mutex
	calls := []string{}
	record := func(name string) {
		mu.Lock()
		calls = append(calls, name)
		mu.Unlock()
	}
	var offPeer Disposer
	var offTap Disposer
	late := NewHandler(func(context.Context, friendMessage) error {
		record("late")
		return nil
	})
	lateTap := NewHandler(func(context.Context, any) error {
		record("lateTap")
		return nil
	})
	On(bus, friendMessageKind, NewHandler(func(context.Context, friendMessage) error {
		record("mutator")
		offPeer()
		offTap()
		On(bus, friendMessageKind, late)
		bus.OnAny(lateTap)
		return nil
	}))
	offPeer = On(bus, friendMessageKind, NewHandler(func(context.Context, friendMessage) error {
		record("peer")
		return nil
	}))
	offTap = bus.OnAny(NewHandler(func(context.Context, any) error {
		record("tap")
		return nil
	}))

	Emit(context.Background(), bus, friendMessageKind, friendMessage{})
	got := append([]string(nil), calls...)
	sort.Strings(got)
	if want := []string{"mutator", "peer", "tap"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("first dispatch = %v, want %v", got, want)
	}
	calls = nil
	Emit(context.Background(), bus, friendMessageKind, friendMessage{})
	// The mutator remains registered and creates another late registration, but
	// removed peer/tap subscriptions do not run. Every late registration from the
	// stable snapshot is present exactly once per registration.
	mu.Lock()
	defer mu.Unlock()
	if contains(calls, "peer") || contains(calls, "tap") || !contains(calls, "late") || !contains(calls, "lateTap") {
		t.Fatalf("second dispatch did not apply mutations: %v", calls)
	}
}

func contains(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

func TestIndependentDisposersOffHasAndClear(t *testing.T) {
	bus := New(WithErrorReporter(func(string, error) {}))
	calls := 0
	handler := NewHandler(func(context.Context, friendMessage) error {
		calls++
		return nil
	})
	first := On(bus, friendMessageKind, handler)
	second := On(bus, friendMessageKind, handler)
	first()
	first()
	Emit(context.Background(), bus, friendMessageKind, friendMessage{})
	if calls != 1 {
		t.Fatalf("independent disposer removed the wrong registration: calls=%d", calls)
	}
	Off(bus, friendMessageKind, handler)
	second() // idempotent after Off removed the registration.
	if bus.Has(friendMessageKind.String()) {
		t.Fatal("Has remained true after Off")
	}
	Emit(context.Background(), bus, friendMessageKind, friendMessage{})
	if calls != 1 {
		t.Fatal("Off did not remove all handler registrations")
	}

	// A stale disposer cannot remove a new registration made after Clear.
	stale := On(bus, friendMessageKind, handler)
	bus.Clear()
	On(bus, friendMessageKind, handler)
	stale()
	Emit(context.Background(), bus, friendMessageKind, friendMessage{})
	if calls != 2 {
		t.Fatalf("stale disposer removed a new registration: calls=%d", calls)
	}
	wildcard := NewHandler(func(context.Context, any) error { return nil })
	offAny := bus.OnAny(wildcard)
	if !bus.Has("unrelated_kind") {
		t.Fatal("wildcard did not contribute to Has")
	}
	offAny()
	bus.OnAny(wildcard)
	bus.OffAny(wildcard)
	bus.Clear()
	if bus.Has(friendMessageKind.String()) {
		t.Fatal("Clear left subscribers")
	}
}

func TestKindRoutingAndParallelErrorIsolation(t *testing.T) {
	var mu sync.Mutex
	seen := []string{}
	errorsSeen := []string{}
	bus := New(WithErrorReporter(func(kind string, err error) {
		mu.Lock()
		errorsSeen = append(errorsSeen, kind+":"+err.Error())
		mu.Unlock()
	}))
	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	fastFinished := make(chan struct{})
	On(bus, friendMessageKind, NewHandler(func(context.Context, friendMessage) error {
		close(slowStarted)
		<-releaseSlow
		mu.Lock()
		seen = append(seen, "slow")
		mu.Unlock()
		return nil
	}))
	On(bus, friendMessageKind, NewHandler(func(context.Context, friendMessage) error {
		return errors.New("boom")
	}))
	On(bus, friendMessageKind, NewHandler(func(context.Context, friendMessage) error {
		panic("panic-boom")
	}))
	On(bus, friendMessageKind, NewHandler(func(context.Context, friendMessage) error {
		mu.Lock()
		seen = append(seen, "fast")
		mu.Unlock()
		close(fastFinished)
		return nil
	}))
	groupCalls := 0
	On(bus, groupMessageKind, NewHandler(func(context.Context, friendMessage) error {
		groupCalls++
		return nil
	}))
	bus.OnAny(NewHandler(func(context.Context, any) error {
		return errors.New("any-fail")
	}))

	done := make(chan struct{})
	go func() {
		Emit(context.Background(), bus, friendMessageKind, friendMessage{})
		close(done)
	}()
	<-slowStarted
	select {
	case <-fastFinished:
	case <-time.After(time.Second):
		t.Fatal("fast handler was serialized behind slow handler")
	}
	select {
	case <-done:
		t.Fatal("Emit returned before the slow handler settled")
	default:
	}
	close(releaseSlow)
	<-done
	if groupCalls != 0 {
		t.Fatal("event routed to a different kind")
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(seen, []string{"fast", "slow"}) {
		t.Fatalf("completion order = %v", seen)
	}
	if len(errorsSeen) != 3 {
		t.Fatalf("isolated reports = %v, want kind error, kind panic, wildcard error", errorsSeen)
	}
	kindErrors, wildcardErrors := 0, 0
	for _, report := range errorsSeen {
		if len(report) >= len(Wildcard)+1 && report[:2] == "*:" {
			wildcardErrors++
		} else if len(report) >= len("friend_message:") && report[:len("friend_message:")] == "friend_message:" {
			kindErrors++
		}
	}
	if kindErrors != 2 || wildcardErrors != 1 {
		t.Fatalf("error kinds = %v", errorsSeen)
	}
}
