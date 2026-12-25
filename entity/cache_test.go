package entity

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
)

type testView struct{ binding *Binding[int] }

func TestCacheRefreshIdentityOrderAndFailure(t *testing.T) {
	calls := 0
	cache := NewCache(func(context.Context) ([]Pair[int, int], error) {
		calls++
		return []Pair[int, int]{{Key: 2, Data: 20}, {Key: 1, Data: 10}}, nil
	}, func(data int) *testView { return &testView{binding: NewBinding(data)} }, func(view *testView, data int) {
		view.binding.Update(data)
	}, nil)
	values, err := cache.GetAll(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 2 || values[0].binding.Data() != 20 || values[1].binding.Data() != 10 {
		t.Fatalf("values = %#v", values)
	}
	first, _ := cache.GetCached(1)
	cache.AcceptData([]Pair[int, int]{{Key: 1, Data: 11}, {Key: 3, Data: 30}})
	second, _ := cache.GetCached(1)
	if first != second || second.binding.Data() != 11 {
		t.Fatalf("entity identity/data was not preserved: %p %p %#v", first, second, second.binding.Data())
	}
	if _, ok := cache.GetCached(2); ok {
		t.Fatal("removed key remains cached")
	}
	values, err = cache.GetAll(context.Background(), false)
	if err != nil || len(values) != 2 || values[0].binding.Data() != 11 || values[1].binding.Data() != 30 {
		t.Fatalf("ordered values = %#v, %v", values, err)
	}
}

func TestCacheCoalescesConcurrentUpdates(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	cache := NewCache(func(context.Context) ([]Pair[int, int], error) {
		calls.Add(1)
		close(started)
		<-release
		return []Pair[int, int]{{Key: 1, Data: 1}}, nil
	}, func(data int) *testView { return &testView{binding: NewBinding(data)} }, nil, nil)
	first := make(chan error, 1)
	second := make(chan error, 1)
	go func() { first <- cache.Update(context.Background()) }()
	<-started
	go func() { second <- cache.Update(context.Background()) }()
	time.Sleep(10 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("duplicate update issued %d loads", got)
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("loads = %d", got)
	}
}

func TestCachePaginationErrorSharedWithCoalescedWaiters(t *testing.T) {
	expected := &friendservice.PaginationError{Operation: "test friends", Reason: "repeated cursor"}
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	cache := NewCache(func(context.Context) ([]Pair[int, int], error) {
		calls.Add(1)
		close(started)
		<-release
		return nil, expected
	}, func(data int) *testView { return &testView{binding: NewBinding(data)} }, nil, nil)
	first := make(chan error, 1)
	second := make(chan error, 1)
	go func() { first <- cache.Update(context.Background()) }()
	<-started
	go func() { second <- cache.Update(context.Background()) }()
	time.Sleep(10 * time.Millisecond)
	close(release)
	if err := <-first; !errors.Is(err, expected) {
		t.Fatalf("active update error = %v", err)
	}
	if err := <-second; !errors.Is(err, expected) {
		t.Fatalf("coalesced update error = %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("loads = %d", got)
	}
}

func TestCacheFailureKeepsOldData(t *testing.T) {
	expected := errors.New("offline")
	cache := NewCache(func(context.Context) ([]Pair[int, int], error) {
		return nil, expected
	}, func(data int) *testView { return &testView{binding: NewBinding(data)} }, nil, nil)
	cache.AcceptData([]Pair[int, int]{{Key: 1, Data: 7}})
	var observed error
	cache.onError = func(err error) { observed = err }
	if err := cache.Update(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(observed, expected) {
		t.Fatalf("error = %v", observed)
	}
	value, ok := cache.GetCached(1)
	if !ok || value.binding.Data() != 7 {
		t.Fatal("old data was replaced after failure")
	}
}

func TestCacheCancellationIsNotSuppressedAsLoaderFailure(t *testing.T) {
	cache := NewCache(func(ctx context.Context) ([]Pair[int, int], error) {
		return nil, ctx.Err()
	}, func(data int) *testView { return &testView{binding: NewBinding(data)} }, nil, nil)
	cache.AcceptData([]Pair[int, int]{{Key: 1, Data: 7}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if value, ok, err := cache.Get(ctx, 1, false); err != nil || !ok || value.binding.Data() != 7 {
		t.Fatalf("cache hit without refresh = %#v, %v, %v", value, ok, err)
	}
	if _, _, err := cache.Get(ctx, 1, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("forced Get cancellation = %v", err)
	}
	if _, _, err := cache.Get(ctx, 2, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("cache-miss Get cancellation = %v", err)
	}
	if _, err := cache.GetAll(ctx, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("GetAll cancellation = %v", err)
	}
}

func TestGroupMemberMutedUntil(t *testing.T) {
	future := int64(2000)
	past := int64(1000)
	member := &GroupMember{binding: NewBinding(groupservice.GroupMemberData{MutedUntil: &future})}
	if got := member.MutedUntil(time.Unix(1500, 0)); got == nil || *got != future {
		t.Fatalf("future mute = %v", got)
	}
	member.UpdateBinding(groupservice.GroupMemberData{MutedUntil: &past})
	if got := member.MutedUntil(time.Unix(1500, 0)); got != nil {
		t.Fatalf("expired mute = %v", got)
	}
}
