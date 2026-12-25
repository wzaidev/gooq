package signer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const defaultWorkerStartupTimeout = 10 * time.Second

// WorkerBackendConfig describes the trusted parent-side invocation. Module and
// version are verified by the parent and again in the worker before dlopen.
type WorkerBackendConfig struct {
	Executable     string
	Directory      string
	Version        string
	StartupTimeout time.Duration
	// MaxPending bounds active plus queued callers admitted to this backend.
	// Zero selects the default of two (one active and one queued); values above
	// 64 are rejected. Excess callers fail immediately without sending.
	MaxPending int
}

// WorkerStats contains bounded operational counters; it never includes commands,
// packet bodies, signatures, tokens or raw backend errors.
type WorkerStats struct {
	Generation    uint64 `json:"generation"`
	Requests      uint64 `json:"requests"`
	Started       uint64 `json:"started"`
	Retired       uint64 `json:"retired"`
	LastRequestID uint64 `json:"last_request_id"`
	Active        bool   `json:"active"`
	LastOutcome   string `json:"last_outcome"`
	PID           int    `json:"pid"`
	LastPID       int    `json:"last_pid"`
	Capacity      int    `json:"capacity"`
	Admitted      int    `json:"admitted"`
	BusyRejected  uint64 `json:"busy_rejected"`
}

type workerProcess struct {
	cmd        *exec.Cmd
	generation uint64
	stdin      io.WriteCloser
	stdout     io.ReadCloser
	waitDone   chan struct{}
	waitErr    error
	stopping   atomic.Bool
	onExit     func()
	stopOnce   sync.Once
}

func (w *workerProcess) watchExit() {
	if w.cmd == nil {
		close(w.waitDone)
		return
	}
	w.waitErr = w.cmd.Wait()
	close(w.waitDone)
	if !w.stopping.Load() && w.onExit != nil {
		w.onExit()
	}
}

func (w *workerProcess) exited() bool {
	select {
	case <-w.waitDone:
		return true
	default:
		return false
	}
}

func (w *workerProcess) stop() {
	if w == nil {
		return
	}
	w.stopOnce.Do(func() {
		w.stopping.Store(true)
		if w.cmd != nil && w.cmd.Process != nil {
			_ = w.cmd.Process.Kill()
		}
		if w.stdin != nil {
			_ = w.stdin.Close()
		}
		if w.stdout != nil {
			_ = w.stdout.Close()
		}
		if w.waitDone != nil {
			<-w.waitDone
		}
	})
}

// WorkerBackend runs an official module in a persistent isolated subprocess.
// Calls are serialized because the pinned native module has process-global
// state. A request that may have reached the worker is never retried: failures
// retire that generation and only later calls may start a fresh worker.
type WorkerBackend struct {
	config          WorkerBackendConfig
	expectedVersion string
	expectedSHA     string
	newCommand      func() (*exec.Cmd, error)
	gate            chan struct{}
	admission       chan struct{}
	closedCh        chan struct{}
	closeOnce       sync.Once
	maxPending      int

	mu           sync.Mutex
	closed       bool
	active       *workerProcess
	generation   uint64
	nextID       uint64
	requests     uint64
	started      uint64
	retired      uint64
	lastID       uint64
	lastOutcome  string
	lastPID      int
	busyRejected uint64
	startupError error
}

var (
	_ Backend          = (*WorkerBackend)(nil)
	_ ContextBackend   = (*WorkerBackend)(nil)
	_ ReadinessBackend = (*WorkerBackend)(nil)
)

// OpenWorkerBackend verifies the module files in the parent (without dlopen),
// starts one worker and waits for an identity-matched READY frame. On failure
// the worker is stopped and no listener/signing availability is established.
func OpenWorkerBackend(ctx context.Context, config WorkerBackendConfig) (*WorkerBackend, error) {
	if ctx == nil {
		return nil, errors.New("signer: nil worker startup context")
	}
	if config.Executable == "" || config.Directory == "" {
		return nil, errors.New("signer: worker executable and module directory are required")
	}
	executable, err := filepath.Abs(config.Executable)
	if err != nil {
		return nil, fmt.Errorf("signer: resolve worker executable: %w", err)
	}
	module, err := VerifyModule(config.Directory, config.Version)
	if err != nil {
		return nil, err
	}
	version := module.profile.Version
	config.Version = version
	config.Executable = executable
	if config.StartupTimeout <= 0 {
		config.StartupTimeout = defaultWorkerStartupTimeout
	}
	factory := func() (*exec.Cmd, error) {
		command := exec.Command(executable,
			"--internal-worker",
			"--directory", config.Directory,
			"--version", version,
		)
		// Inherit the dedicated service environment to preserve the pinned
		// module's required runtime dependencies. The worker receives no auth
		// token argument and its stdout/stderr are isolated by prepareWorkerIPC.
		command.Env = os.Environ()
		return command, nil
	}
	backend, err := newWorkerBackend(config, version, module.profile.ModuleSHA256, factory)
	if err != nil {
		return nil, err
	}
	startupCtx, cancel := context.WithTimeout(ctx, config.StartupTimeout)
	defer cancel()
	if err := backend.warm(startupCtx); err != nil {
		_ = backend.Close()
		return nil, err
	}
	return backend, nil
}

func newWorkerBackend(config WorkerBackendConfig, expectedVersion, expectedSHA string, factory func() (*exec.Cmd, error)) (*WorkerBackend, error) {
	if factory == nil || expectedVersion == "" || len(expectedSHA) != 64 || !validToken(expectedSHA) {
		return nil, errors.New("signer: incomplete worker backend configuration")
	}
	if config.StartupTimeout <= 0 {
		config.StartupTimeout = defaultWorkerStartupTimeout
	}
	if config.MaxPending == 0 {
		config.MaxPending = 2
	}
	if config.MaxPending < 1 || config.MaxPending > 64 {
		return nil, errors.New("signer: worker MaxPending must be between 1 and 64")
	}
	backend := &WorkerBackend{
		config: config, expectedVersion: expectedVersion, expectedSHA: expectedSHA,
		newCommand: factory, gate: make(chan struct{}, 1),
		admission: make(chan struct{}, config.MaxPending), closedCh: make(chan struct{}),
		maxPending: config.MaxPending,
	}
	backend.gate <- struct{}{}
	for i := 0; i < config.MaxPending; i++ {
		backend.admission <- struct{}{}
	}
	return backend, nil
}

func (b *WorkerBackend) Version() string      { return b.expectedVersion }
func (b *WorkerBackend) ModuleSHA256() string { return b.expectedSHA }

func (b *WorkerBackend) warm(ctx context.Context) error {
	select {
	case <-b.gate:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { b.gate <- struct{}{} }()
	if err := ctx.Err(); err != nil {
		return err
	}
	return b.ensureWorker(ctx)
}

// Sign preserves the legacy Backend API by using a background context.
func (b *WorkerBackend) Sign(command string, sequence int32, body []byte) (Signature, error) {
	return b.SignContext(context.Background(), command, sequence, body)
}

// SignContext serializes calls with a gate that can be canceled before send.
// Once the request frame write begins, any error/cancel/timeout is ambiguous,
// kills the worker generation and is never retried.
func (b *WorkerBackend) SignContext(ctx context.Context, command string, sequence int32, body []byte) (Signature, error) {
	if ctx == nil {
		return Signature{}, errors.New("signer: nil worker signing context")
	}
	if !validCommand(command) || len(command) > workerCommandMax || len(body) > MaxSourceBytes {
		return Signature{}, errors.New("signer: invalid isolated worker signing input")
	}
	select {
	case <-b.admission:
	default:
		b.recordBusy()
		return Signature{}, ErrWorkerBusy
	}
	defer func() { b.admission <- struct{}{} }()
	select {
	case <-b.gate:
	case <-ctx.Done():
		b.recordPrestart()
		return Signature{}, ctx.Err()
	case <-b.closedCh:
		b.recordPrestart()
		return Signature{}, ErrWorkerClosed
	}
	defer func() { b.gate <- struct{}{} }()
	if err := ctx.Err(); err != nil {
		b.recordPrestart()
		return Signature{}, err
	}
	if err := b.ensureWorker(ctx); err != nil {
		b.recordPrestart()
		return Signature{}, err
	}
	if err := ctx.Err(); err != nil {
		b.recordPrestart()
		return Signature{}, err
	}
	b.mu.Lock()
	worker := b.active
	if b.closed || worker == nil {
		b.mu.Unlock()
		b.recordPrestart()
		return Signature{}, ErrWorkerClosed
	}
	b.nextID++
	requestID := b.nextID
	b.requests++
	b.lastID = requestID
	b.mu.Unlock()

	frame := newWorkerFrame(workerKindRequest, requestID, worker.generation, sequence)
	frame.command = command
	frame.body = body
	encoded, err := encodeWorkerFrame(frame)
	if err != nil {
		b.recordPrestart()
		return Signature{}, err
	}
	// From here onward bytes may leave the parent. Any interruption is treated
	// as ambiguous and retires the generation.
	signature, err := b.exchange(ctx, worker, requestID, encoded)
	if err != nil {
		b.retire(worker, outcomeForWorkerError(err))
		return Signature{}, &WorkerAmbiguousError{Generation: worker.generation, RequestID: requestID, Cause: err}
	}
	b.setOutcome("OK")
	return signature, nil
}

func (b *WorkerBackend) exchange(ctx context.Context, worker *workerProcess, requestID uint64, encoded []byte) (Signature, error) {
	writeDone := make(chan error, 1)
	go func() {
		writeDone <- writeWorkerBytes(worker.stdin, encoded)
	}()
	select {
	case err := <-writeDone:
		if err != nil {
			return Signature{}, err
		}
	case <-ctx.Done():
		_ = worker.stdin.Close()
		<-writeDone
		return Signature{}, ctx.Err()
	}
	type readResult struct {
		frame workerFrame
		err   error
	}
	readDone := make(chan readResult, 1)
	go func() {
		frame, err := decodeWorkerFrame(worker.stdout)
		readDone <- readResult{frame: frame, err: err}
	}()
	select {
	case result := <-readDone:
		if result.err != nil {
			return Signature{}, result.err
		}
		return validateWorkerResponse(result.frame, requestID, worker.generation)
	case <-ctx.Done():
		// Decoded responses already queued win a simultaneous cancellation.
		select {
		case result := <-readDone:
			if result.err == nil {
				if signature, err := validateWorkerResponse(result.frame, requestID, worker.generation); err == nil {
					return signature, nil
				}
			}
		default:
		}
		worker.stop()
		<-readDone
		return Signature{}, ctx.Err()
	}
}

func validateWorkerResponse(frame workerFrame, requestID, generation uint64) (Signature, error) {
	if frame.kind != workerKindResponse || frame.requestID != requestID || frame.generation != generation {
		return Signature{}, ErrWorkerProtocol
	}
	switch frame.status {
	case workerStatusSignFail:
		return Signature{}, ErrSignatureUnavailable
	case workerStatusOK:
		if len(frame.sign) == 0 || len(frame.sign) > 255 || len(frame.token) > 255 || len(frame.extra) > 255 {
			return Signature{}, ErrWorkerProtocol
		}
		return Signature{
			Sign: append([]byte(nil), frame.sign...), Token: append([]byte(nil), frame.token...),
			Extra: append([]byte(nil), frame.extra...),
		}, nil
	default:
		return Signature{}, ErrWorkerProtocol
	}
}

func outcomeForWorkerError(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "TIMEOUT"
	case errors.Is(err, context.Canceled):
		return "CANCELED"
	case errors.Is(err, ErrSignatureUnavailable):
		return "SIGN_FAILED"
	default:
		return "WORKER_LOST"
	}
}

func (b *WorkerBackend) ensureWorker(ctx context.Context) error {
	for {
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			return ErrWorkerClosed
		}
		if b.active != nil {
			worker := b.active
			if !worker.exited() {
				b.mu.Unlock()
				return nil
			}
			// Idle death is observed before any new request is sent, so starting
			// a fresh generation for this new request is pre-send and safe.
			b.active = nil
			b.retired++
			b.lastOutcome = "WORKER_LOST"
			b.mu.Unlock()
			worker.stop()
			continue
		}
		b.mu.Unlock()
		break
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	command, err := b.newCommand()
	if err != nil || command == nil {
		if err == nil {
			err = ErrWorkerUnavailable
		}
		return fmt.Errorf("%w: %v", ErrWorkerUnavailable, err)
	}
	stdin, stdout, childEnds, err := prepareWorkerIPC(command)
	if err != nil {
		return fmt.Errorf("%w: prepare IPC: %v", ErrWorkerUnavailable, err)
	}
	if err := command.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		for _, end := range childEnds {
			_ = end.Close()
		}
		return fmt.Errorf("%w: start: %v", ErrWorkerUnavailable, err)
	}
	for _, end := range childEnds {
		_ = end.Close()
	}

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		worker := &workerProcess{cmd: command, stdin: stdin, stdout: stdout, waitDone: make(chan struct{})}
		go worker.watchExit()
		worker.stop()
		return ErrWorkerClosed
	}
	b.generation++
	worker := &workerProcess{
		cmd: command, generation: b.generation, stdin: stdin, stdout: stdout,
		waitDone: make(chan struct{}),
	}
	worker.onExit = func() { b.workerExited(worker) }
	b.active = worker
	b.started++
	if command.Process != nil {
		b.lastPID = command.Process.Pid
	}
	go worker.watchExit()
	b.mu.Unlock()

	startCtx, cancel := context.WithTimeout(ctx, b.config.StartupTimeout)
	defer cancel()
	frame, err := readWorkerFrameContext(startCtx, worker)
	if err != nil {
		b.retire(worker, "STARTUP_FAILED")
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return fmt.Errorf("%w: worker startup: %w", ErrWorkerUnavailable, err)
		}
		return fmt.Errorf("%w: worker startup protocol", ErrWorkerUnavailable)
	}
	if err := decodeWorkerReady(frame, b.expectedVersion, b.expectedSHA); err != nil {
		b.retire(worker, "IDENTITY_MISMATCH")
		return err
	}
	return nil
}

func readWorkerFrameContext(ctx context.Context, worker *workerProcess) (workerFrame, error) {
	type result struct {
		frame workerFrame
		err   error
	}
	done := make(chan result, 1)
	go func() {
		frame, err := decodeWorkerFrame(worker.stdout)
		done <- result{frame: frame, err: err}
	}()
	select {
	case result := <-done:
		return result.frame, result.err
	case <-ctx.Done():
		worker.stop()
		<-done
		return workerFrame{}, ctx.Err()
	}
}

func (b *WorkerBackend) workerExited(worker *workerProcess) {
	if worker == nil {
		return
	}
	b.mu.Lock()
	if b.active == worker {
		b.active = nil
		b.retired++
		b.lastOutcome = "WORKER_LOST"
	}
	b.mu.Unlock()
	_ = worker.stdin.Close()
}

func (b *WorkerBackend) retire(worker *workerProcess, outcome string) {
	if worker == nil {
		return
	}
	b.mu.Lock()
	if b.active == worker {
		b.active = nil
		b.retired++
		b.lastOutcome = outcome
	}
	b.mu.Unlock()
	worker.stop()
}

func (b *WorkerBackend) recordPrestart() {
	b.mu.Lock()
	b.lastOutcome = "PRESTART"
	b.mu.Unlock()
}

func (b *WorkerBackend) recordBusy() {
	b.mu.Lock()
	b.busyRejected++
	b.lastOutcome = "BUSY"
	b.mu.Unlock()
}

func (b *WorkerBackend) setOutcome(outcome string) {
	b.mu.Lock()
	b.lastOutcome = outcome
	b.mu.Unlock()
}

// CheckReady acquires the same bounded call gate and starts a missing worker
// generation without signing. It never reports readiness while closed.
func (b *WorkerBackend) CheckReady(ctx context.Context) error {
	if ctx == nil {
		return errors.New("signer: nil readiness context")
	}
	select {
	case <-b.gate:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { b.gate <- struct{}{} }()
	if err := ctx.Err(); err != nil {
		return err
	}
	return b.ensureWorker(ctx)
}

// Close permanently stops this backend and its active worker generation.
func (b *WorkerBackend) Close() error {
	b.closeOnce.Do(func() { close(b.closedCh) })
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	worker := b.active
	b.active = nil
	if worker != nil {
		b.retired++
		b.lastOutcome = "CLOSED"
	}
	b.mu.Unlock()
	worker.stop()
	return nil
}

// Stats returns sanitized counters and never logs packet/secret material.
func (b *WorkerBackend) Stats() WorkerStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	pid := 0
	if b.active != nil && b.active.cmd != nil && b.active.cmd.Process != nil {
		pid = b.active.cmd.Process.Pid
	}
	return WorkerStats{
		Generation: b.generation, Requests: b.requests, Started: b.started, Retired: b.retired,
		LastRequestID: b.lastID, Active: b.active != nil && !b.closed, LastOutcome: b.lastOutcome,
		PID: pid, LastPID: b.lastPID,
		Capacity: b.maxPending, Admitted: b.maxPending - len(b.admission), BusyRejected: b.busyRejected,
	}
}

// Generation returns the last allocated worker generation (zero before start).
func (b *WorkerBackend) Generation() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.generation
}
