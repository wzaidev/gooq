package identity

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type storeStub struct {
	mu         sync.Mutex
	data       []byte
	saveCalls  int
	closeCalls int
	saveHook   func(call int, data []byte) error
}

func (s *storeStub) Load(context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.data...), nil
}

func (s *storeStub) Save(_ context.Context, data []byte) error {
	s.mu.Lock()
	s.saveCalls++
	call := s.saveCalls
	hook := s.saveHook
	s.mu.Unlock()
	if hook != nil {
		if err := hook(call, data); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.data = append(s.data[:0], data...)
	s.mu.Unlock()
	return nil
}

func (s *storeStub) Close() error {
	s.mu.Lock()
	s.closeCalls++
	s.mu.Unlock()
	return nil
}

func (s *storeStub) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveCalls
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition did not become true before timeout")
}

func TestPersistenceRetryHealthAndRecovery(t *testing.T) {
	store := &storeStub{}
	started := make(chan struct{})
	release := make(chan struct{})
	store.saveHook = func(call int, _ []byte) error {
		if call == 1 {
			close(started)
			<-release
			return errors.New("snapshot locked")
		}
		return nil
	}
	service, err := New(context.Background(), "10001", store, WithRetryDelays(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := service.RememberRequestIdentity(Observation{UID: "u_retry", UIN: 22222}); err != nil {
		t.Fatal(err)
	}
	<-started
	if got, ok := service.FindUINByUID("u_retry"); !ok || got != 22222 {
		t.Fatalf("failed durable write rolled back memory: %d, %v", got, ok)
	}
	close(release)
	waitFor(t, func() bool {
		status := service.PersistenceStatus()
		return status.RetryAttempt == 1 && status.NextRetryAt != nil
	})
	status := service.PersistenceStatus()
	if status.State != PersistenceDegraded || status.PendingWrites != 1 || status.LastFailedLabel != "request identity" {
		t.Fatalf("unexpected degraded status: %#v", status)
	}
	if err := service.Flush(context.Background()); err != nil {
		t.Fatalf("forced retry: %v", err)
	}
	status = service.PersistenceStatus()
	if status.State != PersistenceHealthy || status.PendingWrites != 0 || status.RetryAttempt != 0 || status.NextRetryAt != nil {
		t.Fatalf("unexpected recovered status: %#v", status)
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPersistenceQueueBoundRejectsBeforeObservation(t *testing.T) {
	store := &storeStub{}
	started := make(chan struct{})
	release := make(chan struct{})
	store.saveHook = func(call int, _ []byte) error {
		if call == 1 {
			close(started)
			<-release
		}
		return nil
	}
	service, err := New(context.Background(), "10001", store, WithRetryDelays(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < PersistenceQueueCapacity; i++ {
		if err := service.RememberRequestIdentity(Observation{UID: "u_pending_" + strconv.Itoa(i), UIN: uint64(100000 + i)}); err != nil {
			t.Fatalf("observation %d: %v", i, err)
		}
	}
	<-started
	if got := service.PersistenceStatus().PendingWrites; got != PersistenceQueueCapacity {
		t.Fatalf("pending writes = %d, want %d", got, PersistenceQueueCapacity)
	}
	err = service.RememberRequestIdentity(Observation{UID: "u_overflow", UIN: 999999})
	if !errors.Is(err, ErrPersistenceQueueFull) {
		t.Fatalf("overflow error = %v", err)
	}
	if _, ok := service.FindUINByUID("u_overflow"); ok {
		t.Fatal("overflow observation was accepted into memory")
	}
	if got := service.PersistenceStatus().QueueCapacity; got != 256 {
		t.Fatalf("reported capacity = %d", got)
	}
	close(release)
	if err := service.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCloseInterruptsBackoffAndDrainsSnapshot(t *testing.T) {
	store := &storeStub{}
	store.saveHook = func(call int, _ []byte) error {
		if call == 1 {
			return errors.New("temporary lock")
		}
		return nil
	}
	service, err := New(context.Background(), "10001", store, WithRetryDelays(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := service.RememberRequestIdentity(Observation{UID: "u_close_drain", UIN: 33333}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return service.PersistenceStatus().RetryAttempt == 1 })
	started := time.Now()
	if err := service.Close(); err != nil {
		t.Fatalf("close drain: %v", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("close waited for retry backoff: %v", elapsed)
	}
	status := service.PersistenceStatus()
	if status.State != PersistenceClosed || status.PendingWrites != 0 || status.AbandonedWrites != 0 || status.NextRetryAt != nil {
		t.Fatalf("unexpected closed status: %#v", status)
	}
	if store.calls() != 2 {
		t.Fatalf("Save calls = %d, want failure plus close drain", store.calls())
	}

	reopened, err := New(context.Background(), "10001", store)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := reopened.FindUINByUID("u_close_drain"); !ok || got != 33333 {
		t.Fatalf("close-drained snapshot was not reloadable: %d, %v", got, ok)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCloseAbandonsUnwritableQueueAndIsTerminal(t *testing.T) {
	store := &storeStub{saveHook: func(int, []byte) error { return errors.New("permanent lock") }}
	service, err := New(context.Background(), "10001", store, WithRetryDelays(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := service.RememberRequestIdentity(Observation{UID: "u_abandoned", UIN: 44444}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return service.PersistenceStatus().RetryAttempt == 1 })
	if err := service.Close(); err == nil || !strings.Contains(err.Error(), "permanent lock") {
		t.Fatalf("close did not report abandoned durable write: %v", err)
	}
	status := service.PersistenceStatus()
	if status.State != PersistenceClosed || status.PendingWrites != 0 || status.AbandonedWrites != 1 || status.NextRetryAt != nil {
		t.Fatalf("unexpected abandoned close status: %#v", status)
	}
	if err := service.Remember("u_after_close", 55555, "test"); !errors.Is(err, ErrClosed) {
		t.Fatalf("post-close observation = %v", err)
	}
	if err := service.Close(); err == nil {
		t.Fatal("repeated Close did not retain the original close result")
	}
}

func TestRetryExhaustionSkipsDurabilityButKeepsMemory(t *testing.T) {
	store := &storeStub{saveHook: func(int, []byte) error { return errors.New("offline") }}
	service, err := New(context.Background(), "10001", store, WithRetryDelays())
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Remember("u_first", 10001, "test"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return service.PersistenceStatus().Suspended })
	status := service.PersistenceStatus()
	if status.PendingWrites != 0 || status.AbandonedWrites != 1 || status.RetryAttempt != 1 {
		t.Fatalf("unexpected suspended status: %#v", status)
	}
	if err := service.Remember("u_memory_only", 10002, "test"); err != nil {
		t.Fatal(err)
	}
	if got, ok := service.FindUINByUID("u_memory_only"); !ok || got != 10002 {
		t.Fatalf("suspended persistence lost memory observation: %d, %v", got, ok)
	}
	status = service.PersistenceStatus()
	if status.SkippedWrites != 1 || status.AbandonedWrites != 2 {
		t.Fatalf("skipped write was not visible: %#v", status)
	}
	_ = service.Close()
}

func TestJSONSnapshotRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity", "snapshot.json")
	store, err := NewJSONStore(path)
	if err != nil {
		t.Fatal(err)
	}
	service, err := New(context.Background(), "10001", store)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.RememberUserProfile(Profile{UID: " u_self ", UIN: 10001, Nickname: "self"}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberGroupMembers(99, []GroupMember{{UID: "u_member", UIN: 22222, Card: "card"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberRequestIdentity(Observation{UID: "u_old", UIN: 33333}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberRequestIdentity(Observation{UID: "u_new", UIN: 33333}); err != nil {
		t.Fatal(err)
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]any
	if err := json.Unmarshal(data, &snapshot); err != nil {
		t.Fatalf("snapshot is not JSON: %v", err)
	}
	if snapshot["version"] != float64(SnapshotVersion) {
		t.Fatalf("snapshot version = %v", snapshot["version"])
	}

	reopenedStore, _ := NewJSONStore(path)
	reopened, err := New(context.Background(), "10001", reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.SelfUID(); got != "u_self" {
		t.Fatalf("restored self UID = %q", got)
	}
	if got, ok := reopened.FindUIDByUIN(22222, 99); !ok || got != "u_member" {
		t.Fatalf("restored roster mapping = %q, %v", got, ok)
	}
	if _, ok := reopened.FindUINByUID("u_old"); ok {
		t.Fatal("stale mapping returned after JSON restart")
	}
	if got, ok := reopened.FindUINByUID("u_new"); !ok || got != 33333 {
		t.Fatalf("restored current mapping = %d, %v", got, ok)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}
