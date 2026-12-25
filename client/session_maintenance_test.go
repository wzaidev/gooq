package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	loginservice "github.com/wzaidev/gooq/client/login"
	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/protocol/system"
)

type fakeSessionMaintenanceTimer struct {
	clock *fakeSessionMaintenanceClock
	id    int
}

func (t *fakeSessionMaintenanceTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	_, active := t.clock.timers[t.id]
	delete(t.clock.timers, t.id)
	return active
}

type fakeSessionMaintenanceClockEntry struct {
	at time.Time
	id int
	fn func()
}

type fakeSessionMaintenanceClock struct {
	mu     sync.Mutex
	now    time.Time
	nextID int
	timers map[int]fakeSessionMaintenanceClockEntry
}

func newFakeSessionMaintenanceClock(now time.Time) *fakeSessionMaintenanceClock {
	return &fakeSessionMaintenanceClock{now: now, timers: map[int]fakeSessionMaintenanceClockEntry{}}
}

func (c *fakeSessionMaintenanceClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeSessionMaintenanceClock) AfterFunc(delay time.Duration, fn func()) sessionMaintenanceTimer {
	if delay < 0 {
		delay = 0
	}
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	at := c.now.Add(delay)
	c.timers[id] = fakeSessionMaintenanceClockEntry{at: at, id: id, fn: fn}
	immediate := delay == 0
	c.mu.Unlock()
	if immediate {
		go c.fire(id)
	}
	return &fakeSessionMaintenanceTimer{clock: c, id: id}
}

func (c *fakeSessionMaintenanceClock) fire(id int) {
	c.mu.Lock()
	entry, ok := c.timers[id]
	if ok && entry.at.After(c.now) {
		ok = false
	}
	if ok {
		delete(c.timers, id)
	}
	c.mu.Unlock()
	if ok {
		entry.fn()
	}
}

func (c *fakeSessionMaintenanceClock) Advance(duration time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(duration)
	c.mu.Unlock()
	for {
		c.mu.Lock()
		due := make([]fakeSessionMaintenanceClockEntry, 0)
		for _, entry := range c.timers {
			if !entry.at.After(c.now) {
				due = append(due, entry)
			}
		}
		sort.Slice(due, func(i, j int) bool {
			if due[i].at.Equal(due[j].at) {
				return due[i].id < due[j].id
			}
			return due[i].at.Before(due[j].at)
		})
		if len(due) == 0 {
			c.mu.Unlock()
			return
		}
		entry := due[0]
		delete(c.timers, entry.id)
		c.mu.Unlock()
		entry.fn()
	}
}

func maintenanceTestOptions() SessionMaintenanceOptions {
	return SessionMaintenanceOptions{
		Enabled: true, Interval: 2 * time.Hour, MinInterval: time.Minute, Jitter: 10 * time.Minute,
		DrainTimeout: 30 * time.Second, RenewalTimeout: 20 * time.Second,
		VerificationQueryInterval: 2 * time.Second, VerificationTimeout: time.Minute,
		Random: func() float64 { return 0 },
	}
}

func newSessionMaintenanceTestClient(t *testing.T) (*PCClient, *sessionMaintenance, *fakeSessionMaintenanceClock) {
	t.Helper()
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	issued := now.Add(-3 * time.Hour).Unix()
	session.UIN = 12345
	session.UID = "uid"
	session.EncryptedA1 = []byte{1}
	session.A2 = []byte{2}
	session.D2 = []byte{3}
	session.D2Key = bytes.Repeat([]byte{4}, 16)
	session.CredentialsUpdatedAtEpochSeconds = &issued
	client := &PCClient{Session: session}
	client.loggedIn.Store(true)
	maintenance, err := newSessionMaintenance(client, maintenanceTestOptions(), nil)
	if err != nil {
		t.Fatal(err)
	}
	clock := newFakeSessionMaintenanceClock(now)
	maintenance.clock = clock
	client.maintenance = maintenance
	t.Cleanup(maintenance.stop)
	return client, maintenance, clock
}

func installMaintenanceCredentials(session *common.SessionStore, issued time.Time, mutate ...func(*common.SessionStore)) error {
	clone := session.Clone()
	clone.EncryptedA1 = []byte{1, 1}
	clone.A2 = []byte{2, 2}
	clone.D2 = []byte{3, 3}
	clone.D2Key = bytes.Repeat([]byte{4}, 16)
	updatedAt := issued.Unix()
	clone.CredentialsUpdatedAtEpochSeconds = &updatedAt
	for _, change := range mutate {
		change(clone)
	}
	encoded, err := json.Marshal(clone)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, session)
}

func waitForSessionMaintenance(t *testing.T, maintenance *sessionMaintenance, predicate func(SessionMaintenanceStatus) bool) SessionMaintenanceStatus {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status := maintenance.status()
		if predicate(status) {
			return status
		}
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
	status := maintenance.status()
	t.Fatalf("session maintenance condition was not reached; last status = %+v, error = %v", status, status.LastError)
	return status
}

func waitForMaintenanceSignal(t *testing.T, signal <-chan struct{}, description string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", description)
	}
}

func maintenanceErrorCode(err error) string {
	var maintenanceError *SessionMaintenanceError
	if errors.As(err, &maintenanceError) {
		return maintenanceError.Code
	}
	return ""
}

func TestSessionMaintenanceOldTicketRunsImmediatelyAndUsesEarlyBoundedJitter(t *testing.T) {
	client, maintenance, clock := newSessionMaintenanceTestClient(t)
	var calls atomic.Int32
	maintenance.renew = func(context.Context) error {
		calls.Add(1)
		return installMaintenanceCredentials(client.Session, clock.Now())
	}
	if err := maintenance.start(); err != nil {
		t.Fatal(err)
	}
	status := waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
		return status.Successes == 1
	})
	if got := calls.Load(); got != 1 {
		t.Fatalf("renewal calls = %d", got)
	}
	wantNext := time.Unix(clock.Now().Unix(), 0).Add(2 * time.Hour)
	if status.NextAt == nil || !status.NextAt.Equal(wantNext) {
		t.Fatalf("next renewal = %v, want %v", status.NextAt, wantNext)
	}

	// A large jitter window is capped at half the base and can only make the
	// schedule earlier. The configured minimum remains the final floor.
	maintenance.options.Interval = time.Hour
	maintenance.options.MinInterval = 45 * time.Minute
	maintenance.options.Jitter = 2 * time.Hour
	maintenance.options.Random = func() float64 { return 0.999999 }
	if got := maintenance.nextDelay(); got != 45*time.Minute {
		t.Fatalf("minimum-bounded early jitter delay = %v", got)
	}
	maintenance.options.MinInterval = time.Minute
	maintenance.options.Random = func() float64 { return 0.5 }
	if got := maintenance.nextDelay(); got != 45*time.Minute {
		t.Fatalf("half-interval jitter cap delay = %v", got)
	}
	maintenance.options.Random = func() float64 { return 0 }
	if got := maintenance.nextDelay(); got != time.Hour {
		t.Fatalf("zero random source delayed renewal: %v", got)
	}
}

func TestSessionMaintenanceRejectsMissingFreshCredentialsAndStops(t *testing.T) {
	_, maintenance, clock := newSessionMaintenanceTestClient(t)
	var calls atomic.Int32
	var failures atomic.Int32
	maintenance.onFailure = func(error) { failures.Add(1) }
	maintenance.renew = func(context.Context) error {
		calls.Add(1)
		return nil
	}
	if err := maintenance.start(); err != nil {
		t.Fatal(err)
	}
	status := waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
		return status.Phase == SessionMaintenanceFailed
	})
	if code := maintenanceErrorCode(status.LastError); code != SessionRenewalNoFreshTicketCode {
		t.Fatalf("failure code = %q, error = %v", code, status.LastError)
	}
	if status.Busy || status.NextAt != nil {
		t.Fatalf("failed scheduler remains active: %+v", status)
	}
	clock.Advance(24 * time.Hour)
	runtime.Gosched()
	if got := calls.Load(); got != 1 || failures.Load() != 1 {
		t.Fatalf("failure retried: renewals=%d callbacks=%d", got, failures.Load())
	}
	if _, err := maintenance.gate.enter(context.Background()); maintenanceErrorCode(err) != SessionRenewalNoFreshTicketCode {
		t.Fatalf("business admission after stale renewal = %v", err)
	}
	maintenance.stop()
	if _, err := maintenance.gate.enter(context.Background()); maintenanceErrorCode(err) != SessionRenewalNoFreshTicketCode {
		t.Fatalf("stop reopened admission after stale renewal = %v", err)
	}
}

func TestSessionMaintenanceDrainRejectsNewSendsAndPreservesActiveSend(t *testing.T) {
	client, maintenance, clock := newSessionMaintenanceTestClient(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	renewStarted := make(chan struct{})
	var senderCalls atomic.Int32
	var activeReturned atomic.Bool
	sender := packetSenderFunc(func(ctx context.Context, request system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
		if senderCalls.Add(1) == 1 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return system.SsoResponse{}, ctx.Err()
			}
			activeReturned.Store(true)
		}
		return system.SsoResponse{Response: []byte("receipt")}, nil
	})
	gated := forcedOfflinePacketSender{client: client, next: sender}
	activeResult := make(chan error, 1)
	go func() {
		response, err := gated.SendPacket(context.Background(), system.PacketRequest{Command: "active"})
		if err == nil && !bytes.Equal(response.Response, []byte("receipt")) {
			err = errors.New("active send lost its receipt")
		}
		activeResult <- err
	}()
	waitForMaintenanceSignal(t, entered, "active send")
	maintenance.renew = func(context.Context) error {
		if !activeReturned.Load() {
			return errors.New("renewal began before the active send returned")
		}
		close(renewStarted)
		return installMaintenanceCredentials(client.Session, clock.Now())
	}
	if err := maintenance.start(); err != nil {
		t.Fatal(err)
	}
	waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
		return status.Phase == SessionMaintenanceDraining
	})
	select {
	case <-renewStarted:
		t.Fatal("renewal did not wait for active send")
	default:
	}
	if _, err := gated.SendPacket(context.Background(), system.PacketRequest{Command: "new"}); !errors.Is(err, ErrSessionRenewing) ||
		maintenanceErrorCode(err) != SessionRenewingCode {
		t.Fatalf("new send during drain = %v", err)
	}
	close(release)
	waitForMaintenanceSignal(t, renewStarted, "renewal after drain")
	if err := <-activeResult; err != nil {
		t.Fatal(err)
	}
	waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
		return status.Successes == 1
	})
	if _, err := gated.SendPacket(context.Background(), system.PacketRequest{Command: "after"}); err != nil {
		t.Fatalf("send did not resume after fresh credentials: %v", err)
	}
}

func TestSessionMaintenanceDrainAndRenewalDeadlines(t *testing.T) {
	t.Run("drain", func(t *testing.T) {
		client, maintenance, clock := newSessionMaintenanceTestClient(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		defer close(release)
		releaseOperation, err := maintenance.gate.enter(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer releaseOperation()
		close(entered)
		var renewals atomic.Int32
		maintenance.renew = func(context.Context) error {
			renewals.Add(1)
			return installMaintenanceCredentials(client.Session, clock.Now())
		}
		if err := maintenance.start(); err != nil {
			t.Fatal(err)
		}
		waitForMaintenanceSignal(t, entered, "admitted operation")
		waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
			return status.Phase == SessionMaintenanceDraining
		})
		clock.Advance(maintenance.options.DrainTimeout)
		status := waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
			return status.Phase == SessionMaintenanceFailed
		})
		if maintenanceErrorCode(status.LastError) != SessionRenewalDrainTimeoutCode || renewals.Load() != 0 {
			t.Fatalf("drain deadline status = %+v, renewals = %d", status, renewals.Load())
		}
	})

	t.Run("renewal", func(t *testing.T) {
		_, maintenance, clock := newSessionMaintenanceTestClient(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		returned := make(chan struct{})
		maintenance.renew = func(context.Context) error {
			close(entered)
			<-release // Deliberately ignore cancellation to prove a hard deadline.
			close(returned)
			return nil
		}
		if err := maintenance.start(); err != nil {
			t.Fatal(err)
		}
		waitForMaintenanceSignal(t, entered, "renewal")
		clock.Advance(maintenance.options.RenewalTimeout)
		status := waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
			return status.Phase == SessionMaintenanceFailed
		})
		if maintenanceErrorCode(status.LastError) != SessionRenewalTimeoutCode || !errors.Is(status.LastError, context.DeadlineExceeded) {
			t.Fatalf("renewal deadline error = %v", status.LastError)
		}
		close(release)
		waitForMaintenanceSignal(t, returned, "late renewal return")
	})
}

func TestSessionMaintenanceOverlappingTriggersRunOnlyOneRenewal(t *testing.T) {
	client, maintenance, clock := newSessionMaintenanceTestClient(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	maintenance.renew = func(context.Context) error {
		if calls.Add(1) == 1 {
			close(entered)
		}
		<-release
		return installMaintenanceCredentials(client.Session, clock.Now())
	}
	if err := maintenance.start(); err != nil {
		t.Fatal(err)
	}
	waitForMaintenanceSignal(t, entered, "first renewal")
	maintenance.mu.Lock()
	generation := maintenance.generation
	maintenance.mu.Unlock()
	var workers sync.WaitGroup
	for range 16 {
		workers.Add(2)
		go func() {
			defer workers.Done()
			maintenance.run(generation)
		}()
		go func() {
			defer workers.Done()
			if err := maintenance.start(); err != nil {
				t.Errorf("idempotent start during renewal: %v", err)
			}
		}()
	}
	workers.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("overlapping renewal calls = %d", got)
	}
	close(release)
	waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
		return status.Successes == 1
	})
	if got := calls.Load(); got != 1 {
		t.Fatalf("renewal calls after release = %d", got)
	}
}

func TestSessionMaintenanceVerificationTimeoutAndCancellation(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		_, maintenance, clock := newSessionMaintenanceTestClient(t)
		var renewals atomic.Int32
		var verifications atomic.Int32
		entered := make(chan struct{})
		release := make(chan struct{})
		returned := make(chan struct{})
		maintenance.renew = func(context.Context) error {
			renewals.Add(1)
			return &loginservice.SessionRenewalError{Code: 140022011, UnusualSig: []byte{7, 8}}
		}
		maintenance.verify = func(_ context.Context, unusualSig []byte, interval time.Duration) error {
			if !bytes.Equal(unusualSig, []byte{7, 8}) || interval != 2*time.Second {
				return errors.New("verification did not preserve challenge policy")
			}
			verifications.Add(1)
			close(entered)
			<-release // The deadline must win even when QR support is stuck.
			close(returned)
			return nil
		}
		if err := maintenance.start(); err != nil {
			t.Fatal(err)
		}
		waitForMaintenanceSignal(t, entered, "verification challenge")
		status := maintenance.status()
		if status.Phase != SessionMaintenanceAwaitingVerification || status.VerificationDeadline == nil {
			t.Fatalf("verification status = %+v", status)
		}
		if _, err := maintenance.gate.enter(context.Background()); !errors.Is(err, ErrSessionVerificationRequired) {
			t.Fatalf("business call during verification = %v", err)
		}
		clock.Advance(maintenance.options.VerificationTimeout)
		status = waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
			return status.Phase == SessionMaintenanceFailed
		})
		if maintenanceErrorCode(status.LastError) != SessionVerificationUnansweredCode {
			t.Fatalf("verification timeout error = %v", status.LastError)
		}
		clock.Advance(24 * time.Hour)
		runtime.Gosched()
		if renewals.Load() != 1 || verifications.Load() != 1 {
			t.Fatalf("unanswered challenge looped: renewals=%d verifications=%d", renewals.Load(), verifications.Load())
		}
		close(release)
		waitForMaintenanceSignal(t, returned, "late verification return")
	})

	t.Run("cancelled QR", func(t *testing.T) {
		_, maintenance, _ := newSessionMaintenanceTestClient(t)
		maintenance.renew = func(context.Context) error {
			return &loginservice.SessionRenewalError{UnusualSig: []byte{1}}
		}
		maintenance.verify = func(context.Context, []byte, time.Duration) error {
			return &loginservice.QRCodeStateError{State: loginservice.QRCodeCancelled, Err: loginservice.ErrQRCodeCancelled}
		}
		if err := maintenance.start(); err != nil {
			t.Fatal(err)
		}
		status := waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
			return status.Phase == SessionMaintenanceFailed
		})
		if maintenanceErrorCode(status.LastError) != SessionVerificationCancelledCode ||
			!errors.Is(status.LastError, loginservice.ErrQRCodeCancelled) {
			t.Fatalf("cancelled challenge error = %v", status.LastError)
		}
	})
}

func TestSessionMaintenanceVerificationResumeRequiresIdentityAndFreshTicket(t *testing.T) {
	t.Run("wrong identity", func(t *testing.T) {
		client, maintenance, clock := newSessionMaintenanceTestClient(t)
		maintenance.renew = func(context.Context) error {
			return &loginservice.SessionRenewalError{UnusualSig: []byte{1}}
		}
		maintenance.verify = func(context.Context, []byte, time.Duration) error {
			return installMaintenanceCredentials(client.Session, clock.Now(), func(session *common.SessionStore) {
				session.UIN++
			})
		}
		if err := maintenance.start(); err != nil {
			t.Fatal(err)
		}
		status := waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
			return status.Phase == SessionMaintenanceFailed
		})
		if maintenanceErrorCode(status.LastError) != SessionLoginIdentityInvalidCode {
			t.Fatalf("wrong identity error = %v", status.LastError)
		}
		if _, err := maintenance.gate.enter(context.Background()); err == nil {
			t.Fatal("business calls resumed after identity mismatch")
		}
	})

	t.Run("no fresh ticket", func(t *testing.T) {
		_, maintenance, _ := newSessionMaintenanceTestClient(t)
		maintenance.renew = func(context.Context) error {
			return &loginservice.SessionRenewalError{UnusualSig: []byte{1}}
		}
		maintenance.verify = func(context.Context, []byte, time.Duration) error { return nil }
		if err := maintenance.start(); err != nil {
			t.Fatal(err)
		}
		status := waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
			return status.Phase == SessionMaintenanceFailed
		})
		if maintenanceErrorCode(status.LastError) != SessionVerificationNoFreshTicketCode {
			t.Fatalf("stale verification error = %v", status.LastError)
		}
	})

	t.Run("valid confirmation resumes", func(t *testing.T) {
		client, maintenance, clock := newSessionMaintenanceTestClient(t)
		maintenance.renew = func(context.Context) error {
			return &loginservice.SessionRenewalError{UnusualSig: []byte{1}}
		}
		maintenance.verify = func(context.Context, []byte, time.Duration) error {
			return installMaintenanceCredentials(client.Session, clock.Now())
		}
		if err := maintenance.start(); err != nil {
			t.Fatal(err)
		}
		waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
			return status.Successes == 1 && status.Phase == SessionMaintenanceScheduled
		})
		release, err := maintenance.gate.enter(context.Background())
		if err != nil {
			t.Fatalf("valid confirmation did not resume business calls: %v", err)
		}
		release()
	})
}

func TestSessionMaintenanceStopAndExplicitRestart(t *testing.T) {
	client, maintenance, clock := newSessionMaintenanceTestClient(t)
	if err := installMaintenanceCredentials(client.Session, clock.Now()); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	maintenance.renew = func(context.Context) error {
		calls.Add(1)
		return installMaintenanceCredentials(client.Session, clock.Now())
	}
	if err := maintenance.start(); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	if calls.Load() != 0 {
		t.Fatal("renewal ran before its scheduled time")
	}
	maintenance.stop()
	clock.Advance(24 * time.Hour)
	runtime.Gosched()
	if calls.Load() != 0 {
		t.Fatal("stopped scheduler renewed")
	}
	// Restarting does not buy a fresh interval: an already old ticket is still
	// due immediately, independent of when this coordinator was constructed.
	if err := installMaintenanceCredentials(client.Session, clock.Now().Add(-3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := maintenance.start(); err != nil {
		t.Fatal(err)
	}
	waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
		return status.Successes == 1
	})
	if calls.Load() != 1 {
		t.Fatalf("restart renewals = %d", calls.Load())
	}
}

func TestSessionMaintenanceFailureCanOnlyRestartExplicitly(t *testing.T) {
	client, maintenance, clock := newSessionMaintenanceTestClient(t)
	var calls atomic.Int32
	restartEntered := make(chan struct{})
	releaseRestart := make(chan struct{})
	maintenance.renew = func(context.Context) error {
		if calls.Add(1) == 1 {
			return nil
		}
		close(restartEntered)
		<-releaseRestart
		return installMaintenanceCredentials(client.Session, clock.Now())
	}
	if err := maintenance.start(); err != nil {
		t.Fatal(err)
	}
	waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
		return status.Phase == SessionMaintenanceFailed
	})
	clock.Advance(24 * time.Hour)
	if calls.Load() != 1 {
		t.Fatal("failed scheduler restarted itself")
	}
	if err := maintenance.start(); err != nil {
		t.Fatal(err)
	}
	waitForMaintenanceSignal(t, restartEntered, "explicit validation renewal")
	if _, err := maintenance.gate.enter(context.Background()); err == nil {
		t.Fatal("restart reopened business traffic before fresh-ticket validation")
	}
	close(releaseRestart)
	waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
		return status.Successes == 1
	})
	if calls.Load() != 2 {
		t.Fatalf("explicit restart calls = %d", calls.Load())
	}
}

func TestSessionMaintenanceEmptyUnusualSignatureDoesNotOpenQR(t *testing.T) {
	_, maintenance, _ := newSessionMaintenanceTestClient(t)
	var verifications atomic.Int32
	maintenance.renew = func(context.Context) error {
		return &loginservice.SessionRenewalError{UnusualSig: []byte{}}
	}
	maintenance.verify = func(context.Context, []byte, time.Duration) error {
		verifications.Add(1)
		return nil
	}
	if err := maintenance.start(); err != nil {
		t.Fatal(err)
	}
	status := waitForSessionMaintenance(t, maintenance, func(status SessionMaintenanceStatus) bool {
		return status.Phase == SessionMaintenanceFailed
	})
	if maintenanceErrorCode(status.LastError) != SessionRenewalFailedCode || verifications.Load() != 0 {
		t.Fatalf("empty signature opened verification: status=%+v verifications=%d", status, verifications.Load())
	}
}

func TestSessionMaintenanceForcedOfflineIsTerminal(t *testing.T) {
	client, maintenance, clock := newSessionMaintenanceTestClient(t)
	if err := installMaintenanceCredentials(client.Session, clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := maintenance.start(); err != nil {
		t.Fatal(err)
	}
	client.forceOffline(event.BotOfflineEvent{Reason: "kicked"})
	if status := maintenance.status(); status.Phase != SessionMaintenanceStopped {
		t.Fatalf("forced offline did not stop scheduler: %+v", status)
	}
	if err := maintenance.start(); !errors.Is(err, system.ErrForcedOffline) {
		t.Fatalf("restart after forced offline = %v", err)
	}
	var sends atomic.Int32
	sender := forcedOfflinePacketSender{client: client, next: packetSenderFunc(func(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, error) {
		sends.Add(1)
		return system.SsoResponse{}, nil
	})}
	if _, err := sender.SendPacket(context.Background(), system.PacketRequest{}); !errors.Is(err, system.ErrForcedOffline) || sends.Load() != 0 {
		t.Fatalf("forced offline admission = %v, sends=%d", err, sends.Load())
	}
}

func TestSessionMaintenanceConcurrentLifecycleAndAdmission(t *testing.T) {
	client, maintenance, clock := newSessionMaintenanceTestClient(t)
	maintenance.renew = func(context.Context) error {
		return installMaintenanceCredentials(client.Session, clock.Now())
	}
	var workers sync.WaitGroup
	for worker := range 8 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for iteration := range 40 {
				switch (worker + iteration) % 5 {
				case 0:
					_ = maintenance.start()
				case 1:
					maintenance.stop()
				case 2:
					clock.Advance(time.Hour)
				case 3:
					release, err := maintenance.gate.enter(context.Background())
					if err == nil {
						release()
					}
				case 4:
					_ = maintenance.status()
				}
				runtime.Gosched()
			}
		}()
	}
	workers.Wait()
	maintenance.stop()
}

type packetSenderFunc func(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, error)

func (f packetSenderFunc) SendPacket(ctx context.Context, request system.PacketRequest, timeout ...time.Duration) (system.SsoResponse, error) {
	return f(ctx, request, timeout...)
}
