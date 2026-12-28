package system

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
)

type pipeDialer struct {
	servers chan net.Conn
	calls   atomic.Int32
}

func newPipeDialer() *pipeDialer {
	return &pipeDialer{servers: make(chan net.Conn, 16)}
}

func (d *pipeDialer) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case d.servers <- server:
		d.calls.Add(1)
		return client, nil
	case <-ctx.Done():
		_ = client.Close()
		_ = server.Close()
		return nil, ctx.Err()
	}
}

func (d *pipeDialer) nextServer(t *testing.T) net.Conn {
	t.Helper()
	select {
	case server := <-d.servers:
		t.Cleanup(func() { _ = server.Close() })
		return server
	case <-time.After(3 * time.Second):
		t.Fatal("no replacement connection was dialed")
		return nil
	}
}

func newTestTransport(t *testing.T, config TransportConfig, provider ParameterProvider, hooks LifecycleHooks) (*Transport, *pipeDialer) {
	t.Helper()
	dialer := newPipeDialer()
	config.DialContext = dialer.DialContext
	config.RetryInitialDelay = 5 * time.Millisecond
	config.RetryMaxDelay = 20 * time.Millisecond
	transport := NewTransport(context.Background(), config, provider, hooks)
	if calls := dialer.calls.Load(); calls != 0 {
		t.Fatalf("constructor dialed %d connections", calls)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := transport.Close(ctx); err != nil {
			t.Errorf("close transport: %v", err)
		}
	})
	return transport, dialer
}

func startTestTransport(t *testing.T, config TransportConfig, provider ParameterProvider, hooks LifecycleHooks) (*Transport, *pipeDialer) {
	t.Helper()
	transport, dialer := newTestTransport(t, config, provider, hooks)
	if err := transport.Start(); err != nil {
		t.Fatal(err)
	}
	return transport, dialer
}

func waitTransportState(t *testing.T, transport *Transport, want TransportState) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for transport.State() != want {
		if time.Now().After(deadline) {
			t.Fatalf("state = %v, want %v (err=%v)", transport.State(), want, transport.Err())
		}
		time.Sleep(time.Millisecond)
	}
}

func receiveTransportPush(t *testing.T, transport *Transport) SsoResponse {
	t.Helper()
	select {
	case response := <-transport.Pushes():
		return response
	case <-time.After(time.Second):
		t.Fatal("missing transport push")
		return SsoResponse{}
	}
}

func TestTransportRestoresOnlineIntentAndPushQueue(t *testing.T) {
	var onlineCalls atomic.Int32
	hooks := LifecycleHooks{
		SendOnline: func(context.Context) error { onlineCalls.Add(1); return nil },
		PostOnline: func(context.Context) error { return nil },
	}
	transport, dialer := startTestTransport(t, TransportConfig{}, nil, hooks)
	first := dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := transport.GoOnline(ctx); err != nil {
		t.Fatal(err)
	}
	if got := onlineCalls.Load(); got != 1 {
		t.Fatalf("online calls = %d", got)
	}
	if err := writeResponseFrame(first, makeResponse(t, 13, EncryptNone, nil, 71, 0, "first", "", nil, false)); err != nil {
		t.Fatal(err)
	}
	if got := receiveTransportPush(t, transport); got.Command != "first" {
		t.Fatalf("first push = %#v", got)
	}
	_ = first.Close()
	second := dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	if got := onlineCalls.Load(); got != 2 {
		t.Fatalf("restored online calls = %d", got)
	}
	if err := writeResponseFrame(second, makeResponse(t, 13, EncryptNone, nil, 72, 0, "second", "", nil, false)); err != nil {
		t.Fatal(err)
	}
	if got := receiveTransportPush(t, transport); got.Command != "second" {
		t.Fatalf("second push = %#v", got)
	}
	if err := transport.PreOffline(ctx); err != nil {
		t.Fatal(err)
	}
	transport.Reconnect()
	_ = dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	if got := onlineCalls.Load(); got != 2 {
		t.Fatalf("offline intent triggered online hook: %d", got)
	}
}

func TestTransportDisconnectBeforeInitialRegistrationDoesNotRestore(t *testing.T) {
	registrationStarted := make(chan struct{})
	releaseRegistration := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseRegistration) }) }
	defer release()
	var onlineCalls atomic.Int32
	var postOnlineCalls atomic.Int32
	hooks := LifecycleHooks{
		SendOnline: func(context.Context) error {
			if onlineCalls.Add(1) == 1 {
				close(registrationStarted)
				<-releaseRegistration
			}
			// Simulate a caller resuming after its bound socket was replaced.
			return nil
		},
		PostOnline: func(context.Context) error {
			postOnlineCalls.Add(1)
			return nil
		},
	}
	transport, dialer := newTestTransport(t, TransportConfig{}, nil, hooks)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	onlineDone := make(chan error, 1)
	go func() { onlineDone <- transport.GoOnline(ctx) }()
	first := dialer.nextServer(t)
	select {
	case <-registrationStarted:
	case <-ctx.Done():
		t.Fatal("initial registration did not start")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	_ = dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	release()
	if err := <-onlineDone; !errors.Is(err, ErrSessionClosed) {
		t.Fatalf("displaced registration error = %v", err)
	}
	if got := onlineCalls.Load(); got != 1 {
		t.Fatalf("replacement session replayed registration: %d calls", got)
	}
	if got := postOnlineCalls.Load(); got != 0 {
		t.Fatalf("post-online ran for unsuccessful registration: %d calls", got)
	}
	if onlineCallsForTransport(transport) {
		t.Fatal("unsuccessful initial registration committed online intent")
	}
}

func TestTransportInitialRegistrationFailureDoesNotAutoRetry(t *testing.T) {
	registrationErr := errors.New("registration rejected")
	var onlineCalls atomic.Int32
	var postOnlineCalls atomic.Int32
	hooks := LifecycleHooks{
		SendOnline: func(context.Context) error {
			if onlineCalls.Add(1) == 1 {
				return registrationErr
			}
			return nil
		},
		PostOnline: func(context.Context) error {
			postOnlineCalls.Add(1)
			return nil
		},
	}
	transport, dialer := newTestTransport(t, TransportConfig{}, nil, hooks)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := transport.GoOnline(ctx); !errors.Is(err, registrationErr) {
		t.Fatalf("initial registration error = %v", err)
	}
	_ = dialer.nextServer(t) // The failed registration closes its socket.
	_ = dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	if got := onlineCalls.Load(); got != 1 {
		t.Fatalf("failed initial registration auto-retried: %d calls", got)
	}
	if got := postOnlineCalls.Load(); got != 0 {
		t.Fatalf("post-online calls = %d", got)
	}
	if onlineCallsForTransport(transport) {
		t.Fatal("failed initial registration committed online intent")
	}
}

func TestTransportSendPacketStartsLazily(t *testing.T) {
	transport, dialer := newTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	type packetResult struct {
		response SsoResponse
		err      error
	}
	result := make(chan packetResult, 1)
	go func() {
		response, err := transport.SendPacket(ctx, simpleRequest(88), time.Second)
		result <- packetResult{response: response, err: err}
	}()
	server := dialer.nextServer(t)
	frame, err := binaryio.ReadFrame(server, DefaultMaxFrame)
	if err != nil {
		t.Fatal(err)
	}
	if got := requestSequence(t, frame); got != 88 {
		t.Fatalf("request sequence = %d", got)
	}
	response := makeResponse(t, 13, EncryptNone, nil, 88, 0, "test.cmd", "", []byte("lazy"), false)
	if err := writeResponseFrame(server, response); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-result:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if string(got.response.Response) != "lazy" {
			t.Fatalf("response = %#v", got.response)
		}
	case <-ctx.Done():
		t.Fatal("lazy packet did not complete")
	}
	if err := transport.Start(); err != nil {
		t.Fatal(err)
	}
	if err := transport.Start(); err != nil {
		t.Fatal(err)
	}
	if got := dialer.calls.Load(); got != 1 {
		t.Fatalf("idempotent starts dialed %d connections", got)
	}
}

func TestTransportReconnectAndAuthenticateStartsLazily(t *testing.T) {
	transport, dialer := newTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	prepared := make(chan struct{})
	renewalDone := make(chan error, 1)
	go func() {
		renewalDone <- transport.ReconnectAndAuthenticate(ctx, func(prepareCtx context.Context) error {
			binding, ok := getSessionBinding(prepareCtx)
			if !ok || !binding.authenticating || binding.session == nil {
				return errors.New("lazy renewal has no authenticating session binding")
			}
			close(prepared)
			return nil
		})
	}()
	_ = dialer.nextServer(t)
	select {
	case err := <-renewalDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("lazy renewal did not complete")
	}
	select {
	case <-prepared:
	default:
		t.Fatal("lazy renewal skipped preparation")
	}
	waitTransportState(t, transport, TransportConnected)
	if got := dialer.calls.Load(); got != 1 {
		t.Fatalf("lazy renewal dialed %d connections", got)
	}
}

func TestTransportPushBurstDropOldestWithStoppedConsumer(t *testing.T) {
	transport, dialer := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
	server := dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	const barrierSequence = int32(1000)
	requestDone := make(chan error, 1)
	go func() {
		_, err := transport.SendPacket(context.Background(), simpleRequest(barrierSequence), time.Second)
		requestDone <- err
	}()
	frame, err := binaryio.ReadFrame(server, DefaultMaxFrame)
	if err != nil {
		t.Fatal(err)
	}
	if got := requestSequence(t, frame); got != barrierSequence {
		t.Fatalf("barrier sequence = %d", got)
	}
	const burstSize = 40
	for sequence := int32(1); sequence <= burstSize; sequence++ {
		response := makeResponse(t, 13, EncryptNone, nil, sequence, 0, "push", "", nil, false)
		if err := writeResponseFrame(server, response); err != nil {
			t.Fatal(err)
		}
	}
	// This matched response is a deterministic read-loop barrier: every earlier
	// push has been offered to the visible queue, while nobody has consumed it.
	barrier := makeResponse(t, 13, EncryptNone, nil, barrierSequence, 0, "test.cmd", "", nil, false)
	if err := writeResponseFrame(server, barrier); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-requestDone:
		if err != nil {
			t.Fatalf("pending request was broken by push burst: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("pending response did not pass the push burst")
	}
	if got := len(transport.Pushes()); got != 15 {
		t.Fatalf("visible queued pushes = %d, want 15", got)
	}
	for want := int32(burstSize - 14); want <= burstSize; want++ {
		if got := receiveTransportPush(t, transport); got.Sequence != want {
			t.Fatalf("push sequence = %d, want %d", got.Sequence, want)
		}
	}
	select {
	case extra := <-transport.Pushes():
		t.Fatalf("extra push after bounded queue drained: %#v", extra)
	default:
	}
}

type mutableParameters struct {
	mu sync.RWMutex
	p  PacketParameters
}

func (m *mutableParameters) Parameters(bool) PacketParameters {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.p
}

func (m *mutableParameters) set(p PacketParameters) {
	m.mu.Lock()
	m.p = p
	m.mu.Unlock()
}

func TestTransportReconnectAndAuthenticateJoinsOldSession(t *testing.T) {
	provider := &mutableParameters{p: testParameters()}
	transport, dialer := startTestTransport(t, TransportConfig{}, provider, LifecycleHooks{})
	first := dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	oldClosed := make(chan error, 1)
	go func() {
		_, err := first.Read(make([]byte, 1))
		oldClosed <- err
	}()
	newParameters := testParameters()
	newParameters.D2 = []byte{9, 9, 9}
	newParameters.D2Key = []byte{9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9}
	prepareCalled := false
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := transport.ReconnectAndAuthenticate(ctx, func(ctx context.Context) error {
		prepareCalled = true
		binding, ok := getSessionBinding(ctx)
		if !ok || !binding.authenticating || binding.session == nil {
			t.Fatal("renewal preparation has no authenticating session binding")
		}
		p := binding.session.parametersFor(true)
		if len(p.D2) != 0 || len(p.A2) != 0 || len(p.D2Key) != 16 {
			t.Fatalf("authenticating parameters were not cleared: %#v", p)
		}
		for _, b := range p.D2Key {
			if b != 0 {
				t.Fatal("authenticating D2 key is nonzero")
			}
		}
		select {
		case <-oldClosed:
		case <-time.After(time.Second):
			t.Fatal("preparation started before the old socket was closed")
		}
		provider.set(newParameters)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !prepareCalled {
		t.Fatal("prepare was not called")
	}
	_ = dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	if got := provider.Parameters(false).D2; len(got) != 3 || got[0] != 9 {
		t.Fatalf("new credentials were not retained: %x", got)
	}
	if got := onlineCallsForTransport(transport); !got {
		t.Fatal("transport did not retain online intent after renewal")
	}
}

func onlineCallsForTransport(transport *Transport) bool {
	transport.mu.Lock()
	defer transport.mu.Unlock()
	return transport.onlineRequested
}

func TestTransportTimeoutReconnectPolicy(t *testing.T) {
	transport, dialer := startTestTransport(t, TransportConfig{}, nil, LifecycleHooks{})
	first := dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
	readRequest := make(chan error, 1)
	go func() {
		_, err := binaryio.ReadFrame(first, DefaultMaxFrame)
		readRequest <- err
	}()
	_, err := transport.SendPacket(context.Background(), simpleRequest(1), 30*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("ordinary timeout = %v", err)
	}
	if err := <-readRequest; err != nil {
		t.Fatal(err)
	}
	if transport.State() != TransportConnected {
		t.Fatal("ordinary request timeout closed the connection")
	}

	parentCtx, cancelParent := context.WithCancel(context.Background())
	go func() {
		_, _ = binaryio.ReadFrame(first, DefaultMaxFrame)
		cancelParent()
	}()
	alive := simpleRequest(2)
	alive.Command = CommandAlive
	if _, err := transport.SendPacket(parentCtx, alive, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("parent cancellation = %v", err)
	}
	if transport.State() != TransportConnected {
		t.Fatal("parent cancellation forced reconnect")
	}

	go func() {
		_, _ = binaryio.ReadFrame(first, DefaultMaxFrame)
	}()
	alive.Sequence = 3
	_, err = transport.SendPacket(context.Background(), alive, 30*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("heartbeat timeout = %v", err)
	}
	_ = dialer.nextServer(t)
	waitTransportState(t, transport, TransportConnected)
}
