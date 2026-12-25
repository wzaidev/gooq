package highway

import (
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

var delayRetryCodes = map[int32]struct{}{102902: {}, 302902: {}}

type requestGate struct {
	mu      sync.Mutex
	active  int
	maximum int
	changed chan struct{}
}

func newRequestGate(maximum int) *requestGate {
	return &requestGate{maximum: maximum, changed: make(chan struct{})}
}

func (g *requestGate) limit() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.maximum
}

func (g *requestGate) reduceToOne() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.maximum == 1 {
		return
	}
	g.maximum = 1
	g.notifyLocked()
}

func (g *requestGate) acquire(ctx context.Context) error {
	for {
		g.mu.Lock()
		if g.active < g.maximum {
			g.active++
			g.mu.Unlock()
			return nil
		}
		changed := g.changed
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

func (g *requestGate) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active > 0 {
		g.active--
	}
	g.notifyLocked()
}

func (g *requestGate) notifyLocked() {
	close(g.changed)
	g.changed = make(chan struct{})
}

type attemptKind uint8

const (
	attemptSucceeded attemptKind = iota
	attemptTransportFailed
	attemptDelayRetry
	attemptFailed
)

func (u *Uploader) uploadChunk(
	ctx context.Context,
	request UploadRequest,
	config uploadConfig,
	gate *requestGate,
	sequence *atomic.Int32,
	offset int64,
	block []byte,
	serverIndex int,
) (int, error) {
	blockMD5 := md5.Sum(block)
	transportAttempts := 0
	delayRetries := 0

	for {
		if err := ctx.Err(); err != nil {
			return serverIndex, err
		}
		if err := gate.acquire(ctx); err != nil {
			return serverIndex, err
		}
		retryTimes := int32(transportAttempts + delayRetries)
		requestSequence := int32(0)
		if config.parallelSequences {
			requestSequence = sequence.Add(1)
		}
		kind, attemptErr := u.uploadAttempt(
			ctx,
			config,
			request,
			serverIndex,
			offset,
			block,
			blockMD5[:],
			requestSequence,
			retryTimes,
		)
		if kind == attemptDelayRetry {
			// Reduce before releasing this attempt's slot so no new request can
			// slip through at the old limit.
			gate.reduceToOne()
		}
		gate.release()

		if ctx.Err() != nil {
			return serverIndex, ctx.Err()
		}
		switch kind {
		case attemptSucceeded:
			config.history.Record(request.CommandID, config.servers[serverIndex], true)
			return serverIndex, nil
		case attemptDelayRetry:
			delayRetries++
			if delayRetries >= config.maxDelayRetries {
				return serverIndex, fmt.Errorf(
					"%w: backpressure code persisted for %d responses at offset %d: %w",
					ErrServerRejected, delayRetries, offset, attemptErr,
				)
			}
			serverIndex = (serverIndex + 1) % len(config.servers)
			if err := sleepContext(ctx, config.backpressureDelay); err != nil {
				return serverIndex, err
			}
			continue
		case attemptTransportFailed:
			config.history.Record(request.CommandID, config.servers[serverIndex], false)
			transportAttempts++
			if transportAttempts >= config.maxAttempts {
				return serverIndex, fmt.Errorf(
					"%w: offset %d remained unconfirmed after %d transport attempts: %w",
					ErrRetryExhausted, offset, transportAttempts, attemptErr,
				)
			}
			serverIndex = (serverIndex + 1) % len(config.servers)
			delay := scaledRetryDelay(config.retryBaseDelay, transportAttempts)
			if err := sleepContext(ctx, delay); err != nil {
				return serverIndex, err
			}
			continue
		default:
			return serverIndex, attemptErr
		}
	}
}

func scaledRetryDelay(base time.Duration, attempt int) time.Duration {
	const maximum = time.Duration(1<<63 - 1)
	if base == 0 || attempt <= 1 {
		return base
	}
	if int64(attempt) > int64(maximum/base) {
		return maximum
	}
	return base * time.Duration(attempt)
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (u *Uploader) uploadAttempt(
	ctx context.Context,
	config uploadConfig,
	request UploadRequest,
	serverIndex int,
	offset int64,
	block []byte,
	blockMD5 []byte,
	sequence, retryTimes int32,
) (attemptKind, error) {
	uin := strconv.FormatInt(u.currentUIN(), 10)
	head, err := u.buildRequestHeadAttempt(request, offset, blockMD5, len(block), sequence, retryTimes, uin)
	if err != nil {
		return attemptFailed, err
	}
	server := config.servers[serverIndex]
	responseBody, err := postFrame(ctx, config.client, server, uin, config.responseTimeout, PackFrame(head, block))
	if err != nil {
		return attemptTransportFailed, fmt.Errorf("highway: upload block at %d to %s:%d: %w", offset, server.Host, server.Port, err)
	}
	responseHead, _, err := UnpackFrame(responseBody)
	if err != nil {
		return attemptFailed, err
	}
	message, err := wire.Unmarshal(acidifyschemas.MessageMediaRespDataHighwayHeadSchema, responseHead)
	if err != nil {
		return attemptFailed, fmt.Errorf("highway: decode response head: %w", err)
	}
	errorCode, _ := message["errorCode"].(int32)
	segment, _ := message["msgSegHead"].(wire.Message)
	segmentRetCode, _ := segment["retCode"].(int32)
	if _, retry := delayRetryCodes[errorCode]; retry {
		return attemptDelayRetry, fmt.Errorf("highway: server delay code %d at offset %d", errorCode, offset)
	}
	if errorCode != 0 || segmentRetCode != 0 {
		return attemptFailed, fmt.Errorf(
			"%w: errorCode=%d retCode=%d command=%d offset=%d length=%d fileSize=%d",
			ErrServerRejected, errorCode, segmentRetCode, request.CommandID, offset, len(block), request.DataSize,
		)
	}

	base, _ := message["msgBaseHead"].(wire.Message)
	if value, present := base["seq"]; present {
		ackSequence, ok := value.(int32)
		if !ok || ackSequence != sequence {
			return attemptFailed, fmt.Errorf("%w: offset=%d sequence=%d ackSequence=%v", ErrAckMismatch, offset, sequence, value)
		}
	}
	if value, present := segment["filesize"]; present {
		ackSize, ok := value.(int64)
		if !ok || ackSize != request.DataSize {
			return attemptFailed, fmt.Errorf("%w: offset=%d fileSize=%d ackFileSize=%v", ErrAckMismatch, offset, request.DataSize, value)
		}
	}
	if value, present := segment["dataOffset"]; present {
		ackOffset, ok := value.(int64)
		if !ok || ackOffset != offset {
			return attemptFailed, fmt.Errorf("%w: offset=%d ackOffset=%v", ErrAckMismatch, offset, value)
		}
	}
	if value, present := segment["dataLength"]; present {
		ackLength, ok := value.(int32)
		if !ok || ackLength != int32(len(block)) {
			return attemptFailed, fmt.Errorf("%w: offset=%d length=%d ackLength=%v", ErrAckMismatch, offset, len(block), value)
		}
	}
	return attemptSucceeded, nil
}

// idleConn attaches the current attempt's idle timer to the actual socket. The
// binding is refreshed by httptrace.GotConn when a persistent connection is
// reused, so every inbound header or body byte resets the correct timer.
type idleConn struct {
	net.Conn
	controller atomic.Pointer[idleController]
}

func (c *idleConn) setIdleController(controller *idleController) {
	c.controller.Store(controller)
}

func (c *idleConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		if controller := c.controller.Load(); controller != nil {
			controller.reset()
		}
	}
	return n, err
}

type idleController struct {
	mu      sync.Mutex
	timer   *time.Timer
	timeout time.Duration
	stopped bool
}

func newIdleController(timeout time.Duration, cancel context.CancelCauseFunc) *idleController {
	controller := &idleController{timeout: timeout}
	controller.timer = time.AfterFunc(timeout, func() {
		controller.mu.Lock()
		if !controller.stopped {
			controller.stopped = true
			cancel(fmt.Errorf("%w after %s", ErrResponseIdle, timeout))
		}
		controller.mu.Unlock()
	})
	return controller
}

func (c *idleController) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.stopped {
		c.timer.Reset(c.timeout)
	}
}

func (c *idleController) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.stopped {
		c.stopped = true
		c.timer.Stop()
	}
}

type idleReadCloser struct {
	io.ReadCloser
	controller *idleController
}

func (r *idleReadCloser) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if n > 0 {
		r.controller.reset()
	}
	return n, err
}

func postFrame(ctx context.Context, client *http.Client, server Server, uin string, idleTimeout time.Duration, frame []byte) ([]byte, error) {
	attemptCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	controller := newIdleController(idleTimeout, cancel)
	defer controller.stop()

	trace := &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			controller.reset()
			if conn, ok := info.Conn.(interface{ setIdleController(*idleController) }); ok {
				conn.setIdleController(controller)
			}
		},
		GotFirstResponseByte: controller.reset,
	}
	attemptCtx = httptrace.WithClientTrace(attemptCtx, trace)
	url := "http://" + net.JoinHostPort(server.Host, strconv.Itoa(server.Port)) + "/cgi-bin/httpconn?htcmd=0x6FF0087&uin=" + uin
	request, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, url, bytes.NewReader(frame))
	if err != nil {
		return nil, err
	}
	request.ContentLength = int64(len(frame))
	request.Header.Set("Connection", "Keep-Alive")
	request.Header.Set("Accept-Encoding", "identity")
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; MSIE 10.0; Windows NT 6.2)")

	response, err := client.Do(request)
	if err != nil {
		if cause := context.Cause(attemptCtx); errors.Is(cause, ErrResponseIdle) {
			return nil, cause
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	controller.reset()
	body := &idleReadCloser{ReadCloser: response.Body, controller: controller}
	responseBody, readErr := io.ReadAll(body)
	controller.stop()
	_ = response.Body.Close()
	if readErr != nil {
		if cause := context.Cause(attemptCtx); errors.Is(cause, ErrResponseIdle) {
			return nil, cause
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("highway: read response: %w", readErr)
	}
	return responseBody, nil
}

func (u *Uploader) httpClient(connectTimeout time.Duration) (*http.Client, func()) {
	base := u.Client
	if base == nil {
		base = http.DefaultClient
	}
	clone := new(http.Client)
	*clone = *base
	transport := base.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	standard, ok := transport.(*http.Transport)
	if !ok {
		return clone, func() {}
	}
	transportClone := standard.Clone()
	dial := standard.DialContext
	if dial == nil {
		dialer := &net.Dialer{Timeout: connectTimeout, KeepAlive: 30 * time.Second}
		dial = dialer.DialContext
	}
	transportClone.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		dialCtx, cancel := context.WithTimeout(ctx, connectTimeout)
		defer cancel()
		conn, err := dial(dialCtx, network, address)
		if err != nil {
			return nil, err
		}
		return &idleConn{Conn: conn}, nil
	}
	clone.Transport = transportClone
	return clone, transportClone.CloseIdleConnections
}
