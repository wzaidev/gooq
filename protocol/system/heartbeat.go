package system

import (
	"context"
	"errors"
	"time"
)

// HeartbeatConfig contains service-level callbacks so the transport does not
// depend on a concrete client. Alive is called immediately and then every
// Interval; Full is called after every FullEvery successful Alive calls.
type HeartbeatConfig struct {
	Alive     func(context.Context) error
	Full      func(context.Context) error
	Interval  time.Duration
	FullEvery int
	OnOffline func(error)
}

// ServiceCoder is implemented by service result errors (as opposed to network,
// timeout and cancellation errors). A heartbeat receiving one means that the
// server invalidated the online session and must emit OnOffline.
type ServiceCoder interface {
	ServiceCode() int32
}

type heartbeatJob struct {
	session *Session
	cancel  context.CancelFunc
	done    chan struct{}
}

func (t *Transport) callHeartbeat(ctx context.Context, callback func(context.Context) error) error {
	defer t.trackCallback()()
	return callback(ctx)
}

func (t *Transport) startHeartbeat(session *Session) {
	if t.config.Heartbeat.Alive == nil || session == nil {
		return
	}
	t.mu.Lock()
	if t.state == TransportClosed || t.session != session || !t.onlineRequested {
		t.mu.Unlock()
		return
	}
	if old := t.heartbeat; old != nil {
		if old.session == session {
			select {
			case <-old.done:
			default:
				t.mu.Unlock()
				return
			}
		}
		old.cancel()
	}
	bound := withSessionBinding(t.ctx, session, false)
	ctx, cancel := context.WithCancel(bound)
	job := &heartbeatJob{session: session, cancel: cancel, done: make(chan struct{})}
	t.heartbeat = job
	t.mu.Unlock()
	go t.runHeartbeat(ctx, job)
}

func (t *Transport) stopHeartbeat(session *Session) {
	t.mu.Lock()
	job := t.heartbeat
	if job != nil && (session == nil || job.session == session) {
		t.heartbeat = nil
	}
	t.mu.Unlock()
	if job == nil || (session != nil && job.session != session) {
		return
	}
	job.cancel()
	<-job.done
}

func (t *Transport) runHeartbeat(ctx context.Context, job *heartbeatJob) {
	defer close(job.done)
	config := t.config.Heartbeat
	interval := config.Interval
	if interval <= 0 {
		interval = 10 * time.Second
	}
	fullEvery := config.FullEvery
	if fullEvery <= 0 {
		fullEvery = 27
	}
	aliveCount := 0
	for {
		if ctx.Err() != nil {
			return
		}
		aliveCount++
		err := t.callHeartbeat(ctx, config.Alive)
		if ctx.Err() != nil {
			return
		}
		if err == nil && aliveCount == fullEvery {
			aliveCount = 0
			if config.Full != nil {
				err = t.callHeartbeat(ctx, config.Full)
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var serviceError ServiceCoder
			if errors.As(err, &serviceError) {
				// A service rejection is terminal, not a reconnectable socket
				// failure. Close first so no retry or business write can slip
				// between the rejection and the client notification.
				t.ForceOffline(err)
				if config.OnOffline != nil {
					func() {
						defer t.trackCallback()()
						config.OnOffline(err)
					}()
				}
				return
			}
			t.report(err)
			if job.session.Err() != nil {
				return
			}
		}
		timer := time.NewTimer(interval)
		select {
		case <-timer.C:
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		}
	}
}
