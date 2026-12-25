package event

import (
	"strconv"
	"sync"
	"testing"
	"time"
)

func flowEvent(id string) BotOfflineEvent { return BotOfflineEvent{Reason: id} }

func requireFlowEvent(t *testing.T, events <-chan Event, want string) {
	t.Helper()
	select {
	case value, ok := <-events:
		if !ok {
			t.Fatal("event stream closed unexpectedly")
		}
		offline, matches := value.(BotOfflineEvent)
		if !matches || offline.Reason != want {
			t.Fatalf("event = %#v, want %q", value, want)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for event %q", want)
	}
}

func TestFlowMultipleSubscribersAndNoReplay(t *testing.T) {
	flow := NewFlow()
	flow.Publish(flowEvent("before-subscribe"))
	first := flow.Subscribe()
	second := flow.Subscribe()
	defer first.Close()
	defer second.Close()
	flow.Publish(flowEvent("one"))
	requireFlowEvent(t, first.Events(), "one")
	requireFlowEvent(t, second.Events(), "one")
	select {
	case value := <-first.Events():
		t.Fatalf("pre-subscription event was replayed or duplicated: %#v", value)
	default:
	}
	first.Close()
	flow.Publish(flowEvent("two"))
	requireFlowEvent(t, second.Events(), "two")
	if _, ok := <-first.Events(); ok {
		t.Fatal("closed subscription still has a live channel")
	}
}

func TestFlowDropsOldestPerSlowSubscriber(t *testing.T) {
	flow := NewFlow()
	slow := flow.SubscribeWithCapacity(2)
	fast := flow.SubscribeWithCapacity(3)
	defer slow.Close()
	defer fast.Close()
	flow.Publish(flowEvent("one"))
	flow.Publish(flowEvent("two"))
	flow.Publish(flowEvent("three"))
	requireFlowEvent(t, slow.Events(), "two")
	requireFlowEvent(t, slow.Events(), "three")
	requireFlowEvent(t, fast.Events(), "one")
	requireFlowEvent(t, fast.Events(), "two")
	requireFlowEvent(t, fast.Events(), "three")
	if got := flow.Dropped(); got != 1 {
		t.Fatalf("dropped = %d, want 1", got)
	}
}

func TestFlowPublishDoesNotWaitForSlowSubscriber(t *testing.T) {
	flow := NewFlow()
	subscription := flow.SubscribeWithCapacity(1)
	defer subscription.Close()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			flow.Publish(flowEvent(strconv.Itoa(i)))
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("publisher blocked behind a subscriber that was not receiving")
	}
}

func TestFlowConcurrentPublishAndClose(t *testing.T) {
	flow := NewFlow()
	subscription := flow.SubscribeWithCapacity(4)
	var wait sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wait.Add(1)
		go func(worker int) {
			defer wait.Done()
			for i := 0; i < 100; i++ {
				flow.Publish(flowEvent(strconv.Itoa(worker)))
			}
		}(worker)
	}
	wait.Wait()
	flow.Close()
	flow.Close()
	for range subscription.Events() {
	}
	subscription.Close()
	late := flow.Subscribe()
	if _, ok := <-late.Events(); ok {
		t.Fatal("subscription created after Close is open")
	}
}
