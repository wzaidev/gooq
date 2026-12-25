package identity

import (
	"context"
	"errors"
	"fmt"
	"time"
)

func (s *Service) runPersistence() {
	var retryTimer *time.Timer
	var retryChannel <-chan time.Time

	stopRetry := func() {
		if retryTimer != nil {
			retryTimer.Stop()
		}
		retryTimer = nil
		retryChannel = nil
		s.mu.Lock()
		s.nextRetryAt = nil
		s.mu.Unlock()
	}
	armRetry := func() {
		s.mu.RLock()
		next := cloneTime(s.nextRetryAt)
		s.mu.RUnlock()
		if next == nil {
			return
		}
		delay := time.Until(*next)
		if delay < 0 {
			delay = 0
		}
		retryTimer = time.NewTimer(delay)
		retryChannel = retryTimer.C
	}

	for {
		select {
		case <-s.wake:
			// New writes do not bypass a backoff deadline. Flush and Close are
			// explicit requests that do force an immediate attempt.
			if retryChannel == nil {
				_ = s.drainPendingWrites(true)
				armRetry()
			}
		case <-retryChannel:
			retryTimer = nil
			retryChannel = nil
			s.mu.Lock()
			s.nextRetryAt = nil
			s.mu.Unlock()
			_ = s.drainPendingWrites(true)
			armRetry()
		case request := <-s.requests:
			stopRetry()
			if request.kind == requestClose {
				drainErr := s.drainPendingWrites(false)
				if errors.Is(drainErr, ErrPersistenceSuspended) {
					// Suspension already abandoned and reported its queue. There
					// is no additional close-drain failure to return.
					drainErr = nil
				}
				s.mu.Lock()
				pending := len(s.queue)
				if pending > 0 {
					s.abandonedWrites += uint64(pending)
					s.queue = nil
				}
				s.mu.Unlock()
				closeErr := s.store.Close()
				s.mu.Lock()
				s.closed = true
				s.closeErr = errors.Join(closeErr, drainErr)
				s.nextRetryAt = nil
				close(s.closeDone)
				s.mu.Unlock()
				return
			}

			err := s.drainPendingWrites(true)
			request.done <- err
			armRetry()
		}
	}
}

// drainPendingWrites preserves observation order. A failed head snapshot stays
// queued, blocking later snapshots from overtaking it.
func (s *Service) drainPendingWrites(scheduleRetry bool) error {
	for {
		s.mu.RLock()
		if s.suspended {
			s.mu.RUnlock()
			return ErrPersistenceSuspended
		}
		if len(s.queue) == 0 {
			s.mu.RUnlock()
			return nil
		}
		next := s.queue[0]
		s.mu.RUnlock()

		err := s.store.Save(context.Background(), next.data)
		s.mu.Lock()
		if err != nil {
			s.recordWriteFailureLocked(next.label, err)
			if scheduleRetry {
				s.scheduleRetryLocked()
			}
			s.mu.Unlock()
			return fmt.Errorf("identity: persist %s: %w", next.label, err)
		}
		// Only the persistence goroutine removes entries, so the head ID is
		// stable while Save is in flight. Keep the guard to make that invariant
		// explicit if the implementation changes later.
		if len(s.queue) > 0 && s.queue[0].id == next.id {
			s.queue[0].data = nil
			s.queue = s.queue[1:]
		}
		if len(s.queue) == 0 {
			s.retryAttempt = 0
			s.nextRetryAt = nil
			s.mu.Unlock()
			return nil
		}
		s.mu.Unlock()
	}
}

func (s *Service) recordFailureStatusLocked(label, message string) {
	now := time.Now()
	s.lastFailedLabel = label
	s.lastError = message
	s.lastFailureAt = &now
}

func (s *Service) recordWriteFailureLocked(label string, err error) {
	s.recordFailureStatusLocked(label, err.Error())
	s.retryAttempt++
}

func (s *Service) scheduleRetryLocked() {
	if s.store == nil || len(s.queue) == 0 || s.suspended || s.closing || s.closed {
		return
	}
	if s.retryAttempt > len(s.retryDelays) {
		s.suspended = true
		s.nextRetryAt = nil
		s.abandonedWrites += uint64(len(s.queue))
		s.queue = nil
		return
	}
	delay := s.retryDelays[s.retryAttempt-1]
	if delay < 0 {
		delay = 0
	}
	next := time.Now().Add(delay)
	s.nextRetryAt = &next
}
