package androidlogin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common/android"
	"github.com/wzaidev/gooq/crypto/ecdh"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/protocol/tlv"
	"github.com/wzaidev/gooq/retry"
	"github.com/wzaidev/gooq/ticket"
)

func TestAndroidLoginSnapshotsOwnSecretBytes(t *testing.T) {
	h := newLoginHarness(t)
	h.client.Session.WLoginSigs.A2 = []byte{0xa2}
	h.client.Session.WLoginSigs.D2 = []byte{0xd2}
	h.client.Session.WLoginSigs.D2Key = bytes.Repeat([]byte{0xd2}, 16)
	h.client.Session.WLoginSigs.A1 = []byte{0xa1}
	h.client.Session.WLoginSigs.A1Key = bytes.Repeat([]byte{0xa1}, 16)
	h.client.Session.WLoginSigs.NoPicSig = []byte{0x6a}
	h.client.Session.WLoginSigs.TGTGTKey = bytes.Repeat([]byte{0x75}, 16)
	h.client.Session.State.TLV104 = []byte{0x10, 0x04}
	h.client.Session.State.TLV547 = []byte{0x54, 0x47}
	h.client.Session.State.TLV174 = []byte{0x17, 0x04}

	parameters := h.client.parameters(false)
	tlvParams := h.client.tlvParams()
	op, err := h.client.operation(tlv.LoginCaptchaTicket)
	if err != nil {
		t.Fatal(err)
	}
	tlv104, tlv547, tlv174 := op.loginState()

	h.client.Session.WLoginSigs.A2[0] ^= 0xff
	h.client.Session.WLoginSigs.D2[0] ^= 0xff
	h.client.Session.WLoginSigs.D2Key[0] ^= 0xff
	h.client.Session.WLoginSigs.A1[0] ^= 0xff
	h.client.Session.WLoginSigs.A1Key[0] ^= 0xff
	h.client.Session.WLoginSigs.NoPicSig[0] ^= 0xff
	h.client.Session.WLoginSigs.TGTGTKey[0] ^= 0xff
	h.client.Session.GUID[0] ^= 0xff
	h.client.Session.State.TLV104[0] ^= 0xff
	h.client.Session.State.TLV547[0] ^= 0xff
	h.client.Session.State.TLV174[0] ^= 0xff

	for name, check := range map[string]struct {
		got  []byte
		want []byte
	}{
		"parameters A2":       {parameters.A2, []byte{0xa2}},
		"parameters D2":       {parameters.D2, []byte{0xd2}},
		"parameters D2Key":    {parameters.D2Key, bytes.Repeat([]byte{0xd2}, 16)},
		"parameters GUID":     {parameters.Guid, testSequence(16)},
		"TLV params A1":       {tlvParams.A1, []byte{0xa1}},
		"TLV params A1Key":    {tlvParams.A1Key, bytes.Repeat([]byte{0xa1}, 16)},
		"TLV params NoPicSig": {tlvParams.NoPicSig, []byte{0x6a}},
		"TLV params TGTGTKey": {tlvParams.TGTGTKey, bytes.Repeat([]byte{0x75}, 16)},
		"TLV params GUID":     {tlvParams.GUID, testSequence(16)},
		"login TLV104":        {tlv104, []byte{0x10, 0x04}},
		"login TLV547":        {tlv547, []byte{0x54, 0x47}},
		"login TLV174":        {tlv174, []byte{0x17, 0x04}},
	} {
		if !bytes.Equal(check.got, check.want) {
			t.Errorf("%s snapshot aliases session storage: got %x, want %x", name, check.got, check.want)
		}
	}
}

func TestSessionUpdateCallbackGetsPrivateSnapshot(t *testing.T) {
	h := newLoginHarness(t)
	h.client.Session.WLoginSigs.A2 = []byte{0xa2}
	h.client.Session.State.KeyExchangeSession = &android.KeyExchangeSession{
		SessionTicket: []byte{0x51}, SessionKey: []byte{0x52},
	}
	var snapshot *android.SessionStore
	h.client.onUpdate = func(updated *android.SessionStore) { snapshot = updated }
	h.client.sessionUpdated()
	if snapshot == nil || snapshot == h.client.Session {
		t.Fatal("update callback received the live session instead of a snapshot")
	}
	snapshot.WLoginSigs.A2[0] ^= 0xff
	snapshot.State.KeyExchangeSession.SessionKey[0] ^= 0xff
	if !bytes.Equal(h.client.Session.WLoginSigs.A2, []byte{0xa2}) ||
		!bytes.Equal(h.client.Session.State.KeyExchangeSession.SessionKey, []byte{0x52}) {
		t.Fatal("callback snapshot mutation changed the live session")
	}
}

func TestCloseClearsCodecsAndTicketCacheButRetainsPersistentSession(t *testing.T) {
	h := newLoginHarness(t)
	h.client.Session.WLoginSigs.A2 = []byte{0xa2}
	calls := 0
	manager, err := ticket.NewManager(ticket.ManagerConfig{
		ClientKey: func(context.Context) (string, error) { return "unused", nil },
		PSKey: func(context.Context, string) (string, error) {
			calls++
			return fmt.Sprintf("pskey-%d", calls), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.client.Tickets = manager
	if _, err := manager.GetPSKey(context.Background(), "qzone.qq.com"); err != nil {
		t.Fatal(err)
	}
	operation := h.client.operations[tlv.LoginAndroidTgtgt]
	exchange, err := tlv.NewKeyExchange()
	if err != nil {
		t.Fatal(err)
	}
	h.client.keyExchanger = exchange

	if err := h.client.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := operation.wt.Build(tlv.WtLoginPacketParams{}); !errors.Is(err, ecdh.ErrProviderCleared) {
		t.Fatalf("wtlogin remained usable after Close: %v", err)
	}
	if _, err := exchange.Build(tlv.KeyExchangeParams{}); !errors.Is(err, ecdh.ErrProviderCleared) {
		t.Fatalf("key exchange remained usable after Close: %v", err)
	}
	if _, err := manager.GetPSKey(context.Background(), "qzone.qq.com"); err != nil || calls != 2 {
		t.Fatalf("ticket cache survived Close: calls=%d err=%v", calls, err)
	}
	if !bytes.Equal(h.client.Session.WLoginSigs.A2, []byte{0xa2}) {
		t.Fatal("Close erased persistent session credentials")
	}
}

func TestSessionCommitInvalidatesWebKeysCachedDuringAuthentication(t *testing.T) {
	ticketHTTP := &http.Client{Transport: androidRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusForbidden, Status: "403 Forbidden", Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader("")), Request: request,
		}, nil
	})}
	h := newLoginHarness(t, Options{TicketConfig: &ticket.ManagerConfig{
		ClientKey:  func(context.Context) (string, error) { return "client-key", nil },
		PSKey:      func(context.Context, string) (string, error) { return "pskey", nil },
		HTTPClient: ticketHTTP,
		Retry:      retry.Policy{MaxAttempts: 1},
		// Leave SKeyFallback nil so initializeContexts installs the production
		// fallback that reads Android's selectively retained WLoginSigs.SKey.
	}})
	h.client.Session.WLoginSigs.SKey = []byte{0xaa, 0xbb}
	if err := h.client.clearSession(); err != nil {
		t.Fatal(err)
	}

	// This is a new request after Clear but before replacement credentials are
	// committed. The retained Android SKey is intentionally still observable.
	first, err := h.client.GetSKey(context.Background())
	if err != nil || first != "aabb" {
		t.Fatalf("pre-commit SKey = %q, %v", first, err)
	}
	h.client.Session.WLoginSigs.A2 = []byte{0xa2}
	h.client.Session.WLoginSigs.SKey = []byte{0xcc, 0xdd}
	h.client.sessionUpdated()

	second, err := h.client.GetSKey(context.Background())
	if err != nil || second != "ccdd" {
		t.Fatalf("SKey cached during authentication survived commit: first=%q second=%q err=%v", first, second, err)
	}
}

func TestBlockedOldTicketRequestDoesNotBlockCommitOrNewEpoch(t *testing.T) {
	oldRequestStarted := make(chan struct{})
	releaseOldRequest := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseOldRequest) }) }
	defer release()
	var httpCalls atomic.Int32
	ticketHTTP := &http.Client{Transport: androidRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		if httpCalls.Add(1) == 1 {
			close(oldRequestStarted)
			<-releaseOldRequest
		}
		return &http.Response{
			StatusCode: http.StatusForbidden, Status: "403 Forbidden", Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader("")), Request: request,
		}, nil
	})}
	var fallbackCalls atomic.Int32
	h := newLoginHarness(t, Options{TicketConfig: &ticket.ManagerConfig{
		ClientKey: func(context.Context) (string, error) { return "client-key", nil },
		PSKey:     func(context.Context, string) (string, error) { return "pskey", nil },
		SKeyFallback: func(context.Context) (string, error) {
			return fmt.Sprintf("skey-%d", fallbackCalls.Add(1)), nil
		},
		HTTPClient: ticketHTTP,
		Retry:      retry.Policy{MaxAttempts: 1},
	}})
	oldDone := make(chan string, 1)
	go func() {
		value, _ := h.client.GetSKey(context.Background())
		oldDone <- value
	}()
	<-oldRequestStarted
	events := []string{}
	h.transport.events = &events
	h.client.onUpdate = func(*android.SessionStore) { events = append(events, "update") }
	updateDone := make(chan error, 1)
	go func() {
		h.client.sessionUpdated()
		updateDone <- h.client.onlineInternal(context.Background(), false)
	}()
	select {
	case err := <-updateDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("session update/online waited for the permanently blocked old ticket request")
	}
	if strings.Join(events, ",") != "update,online" {
		t.Fatalf("update/online order = %v", events)
	}

	newDone := make(chan string, 1)
	go func() {
		value, _ := h.client.GetSKey(context.Background())
		newDone <- value
	}()
	select {
	case value := <-newDone:
		if value != "skey-1" {
			t.Fatalf("new epoch SKey = %q, want first completed fallback skey-1", value)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("new epoch SKey waited for the old epoch network")
	}
	select {
	case value := <-oldDone:
		t.Fatalf("old request unexpectedly completed while blocked: %q", value)
	default:
	}

	release()
	select {
	case value := <-oldDone:
		if value != "skey-2" {
			t.Fatalf("old request result = %q, want its own later skey-2", value)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("old request did not finish after release")
	}
	cached, err := h.client.GetSKey(context.Background())
	if err != nil || cached != "skey-1" || fallbackCalls.Load() != 2 {
		t.Fatalf("old result polluted the new cache: value=%q fallback calls=%d err=%v", cached, fallbackCalls.Load(), err)
	}
}

func TestOnSessionUpdatedCanCloseReentrantlyWithoutDeadlock(t *testing.T) {
	h := newLoginHarness(t)
	events := []string{}
	h.transport.events = &events
	closeDone := make(chan error, 2)
	h.client.onUpdate = func(*android.SessionStore) {
		events = append(events, "update")
		closeDone <- h.client.Close(context.Background())
		closeDone <- h.client.Close(context.Background())
	}
	h.queueLogin(fullPasswordSuccess(t, h.client, tlv.LoginAndroidTgtgt))
	loginDone := make(chan error, 1)
	go func() { loginDone <- h.client.PasswordLogin(context.Background(), nil, nil) }()

	for i := 0; i < 2; i++ {
		select {
		case err := <-closeDone:
			if err != nil {
				t.Fatalf("reentrant Close %d: %v", i+1, err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("OnSessionUpdated deadlocked in reentrant Close")
		}
	}
	select {
	case err := <-loginDone:
		if !errors.Is(err, system.ErrTransportClosed) {
			t.Fatalf("post-Close online completion = %v, want ErrTransportClosed", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("login did not continue after reentrant Close")
	}
	if strings.Join(events, ",") != "update" {
		t.Fatalf("Close did not take priority over subsequent online work: %v", events)
	}
}

func TestCloseDoesNotWaitForCaptchaAndPreservesLoginContext(t *testing.T) {
	h := newLoginHarness(t)
	h.queueLogin(loginInner(tlv.LoginAndroidTgtgt, 2,
		testRecord(0x104, []byte{0x10, 0x04}), testRecord(0x192, []byte("captcha"))))
	loginCtx, cancelLogin := context.WithCancel(context.Background())
	defer cancelLogin()
	captchaStarted := make(chan struct{})
	loginDone := make(chan error, 1)
	go func() {
		loginDone <- h.client.PasswordLogin(loginCtx, func(ctx context.Context, _ string) (string, error) {
			close(captchaStarted)
			<-ctx.Done()
			return "", ctx.Err()
		}, nil)
	}()
	<-captchaStarted
	closeDone := make(chan error, 1)
	go func() { closeDone <- h.client.Close(context.Background()) }()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close waited for the user captcha callback")
	}

	cancelLogin()
	select {
	case err := <-loginDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("login error = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("captcha callback did not observe login cancellation")
	}
}

func TestLoginCredentialClearInvalidatesCachedPSKey(t *testing.T) {
	h := newLoginHarness(t)
	calls := 0
	manager, err := ticket.NewManager(ticket.ManagerConfig{
		ClientKey: func(context.Context) (string, error) { return "unused", nil },
		PSKey: func(context.Context, string) (string, error) {
			calls++
			return fmt.Sprintf("pskey-%d", calls), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.client.Tickets = manager
	first, err := manager.GetPSKey(context.Background(), "qzone.qq.com")
	if err != nil || first != "pskey-1" {
		t.Fatalf("initial PSKey = %q, %v", first, err)
	}

	h.client.Session.WLoginSigs.A2 = []byte{0xa2}
	h.transport.onlineErr = errors.New("expired")
	h.client.onUpdate = func(*android.SessionStore) { h.transport.onlineErr = nil }
	h.transport.handler = func(system.PacketRequest) (system.SsoResponse, error) {
		h.transport.currentInner = fullPasswordSuccess(t, h.client, tlv.LoginAndroidTgtgt)
		return loginOuterResponse(h.transport.currentInner), nil
	}
	if err := h.client.Login(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}

	second, err := manager.GetPSKey(context.Background(), "qzone.qq.com")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || second != "pskey-2" {
		t.Fatalf("cached PSKey survived credential clear: calls=%d first=%q second=%q", calls, first, second)
	}
}
