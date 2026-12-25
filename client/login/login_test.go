package login

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/event"
)

type fakeOperations struct {
	fetch    func(context.Context, []byte) (FetchQRCodeResult, error)
	query    func(context.Context) (QueryQRCodeStateResult, error)
	pc       func(context.Context) (PCLoginResult, error)
	easy     func(context.Context) (NTLoginResult, error)
	unusual  func(context.Context) (NTLoginResult, error)
	exchange func(context.Context) (KeyExchangeResult, error)
}

func unexpected(name string) error { return errors.New("unexpected " + name + " call") }

func (f *fakeOperations) FetchQRCode(ctx context.Context, sig []byte) (FetchQRCodeResult, error) {
	if f.fetch == nil {
		return FetchQRCodeResult{}, unexpected("FetchQRCode")
	}
	return f.fetch(ctx, sig)
}
func (f *fakeOperations) QueryQRCodeState(ctx context.Context) (QueryQRCodeStateResult, error) {
	if f.query == nil {
		return QueryQRCodeStateResult{}, unexpected("QueryQRCodeState")
	}
	return f.query(ctx)
}
func (f *fakeOperations) PCLogin(ctx context.Context) (PCLoginResult, error) {
	if f.pc == nil {
		return PCLoginResult{}, unexpected("PCLogin")
	}
	return f.pc(ctx)
}
func (f *fakeOperations) EasyLogin(ctx context.Context) (NTLoginResult, error) {
	if f.easy == nil {
		return NTLoginResult{}, unexpected("EasyLogin")
	}
	return f.easy(ctx)
}
func (f *fakeOperations) UnusualEasyLogin(ctx context.Context) (NTLoginResult, error) {
	if f.unusual == nil {
		return NTLoginResult{}, unexpected("UnusualEasyLogin")
	}
	return f.unusual(ctx)
}
func (f *fakeOperations) KeyExchange(ctx context.Context) (KeyExchangeResult, error) {
	if f.exchange == nil {
		return KeyExchangeResult{}, unexpected("KeyExchange")
	}
	return f.exchange(ctx)
}

func testTickets() NTLoginTickets {
	return NTLoginTickets{A1: []byte{1}, A2: []byte{2}, D2: []byte{3}, D2Key: bytes.Repeat([]byte{4}, 16)}
}

func successfulOperations(order *[]string) *fakeOperations {
	queries := 0
	return &fakeOperations{
		fetch: func(context.Context, []byte) (FetchQRCodeResult, error) {
			*order = append(*order, "fetch")
			return FetchQRCodeResult{QRSig: []byte{9}, QRCodeURL: "url", QRCodeString: "qr-string", QRCodePNG: []byte{8}}, nil
		},
		query: func(context.Context) (QueryQRCodeStateResult, error) {
			*order = append(*order, "query")
			queries++
			return QueryQRCodeStateResult{State: QRCodeConfirmed, UIN: 12345, TGTGT: []byte{5}, EncryptedA1: []byte{6}, NoPicSig: []byte{7}}, nil
		},
		pc: func(context.Context) (PCLoginResult, error) {
			*order = append(*order, "pc")
			tickets := testTickets()
			return PCLoginResult{UID: "uid", EncryptedA1: tickets.A1, A2: tickets.A2, D2: tickets.D2, D2Key: tickets.D2Key}, nil
		},
	}
}

func testSession(t *testing.T) *common.SessionStore {
	t.Helper()
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	return session
}

type fakeReconnect struct {
	order        *[]string
	onlineErr    error
	directErr    error
	skip         bool
	swallow      bool
	beforeOnline func() error
}

func (f *fakeReconnect) ReconnectAndAuthenticate(ctx context.Context, prepare func(context.Context) error) error {
	if f.directErr != nil {
		return f.directErr
	}
	if f.skip {
		return nil
	}
	if err := prepare(ctx); err != nil {
		if f.swallow {
			return nil
		}
		return err
	}
	if f.beforeOnline != nil {
		if err := f.beforeOnline(); err != nil {
			return err
		}
	}
	if f.order != nil {
		*f.order = append(*f.order, "online")
	}
	return f.onlineErr
}

func newFakeClient(t *testing.T, operations Operations, session *common.SessionStore, order *[]string) *Client {
	t.Helper()
	client, err := NewWithConfig(Config{
		AppInfo: common.AppInfoLinux46494, Session: session, Operations: operations,
		Transport: &fakeReconnect{order: order},
		Online: func(context.Context) error {
			*order = append(*order, "online")
			return nil
		},
		Preload: func(context.Context) error {
			*order = append(*order, "preload")
			return nil
		},
		Emit: func(value event.Event) {
			switch value.(type) {
			case QRCodeGeneratedEvent:
				*order = append(*order, "generated")
			case QRCodeStateQueryEvent:
				*order = append(*order, "state")
			case SessionStoreUpdatedEvent:
				*order = append(*order, "updated")
			}
		},
		Sleep: func(context.Context, time.Duration) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestQRCodeLoginAllPollingStatesAndCredentialCommit(t *testing.T) {
	order := []string{}
	operations := successfulOperations(&order)
	queries := 0
	operations.query = func(context.Context) (QueryQRCodeStateResult, error) {
		order = append(order, "query")
		queries++
		switch queries {
		case 1:
			return QueryQRCodeStateResult{State: QRCodeWaitingForScan}, nil
		case 2:
			return QueryQRCodeStateResult{State: QRCodeWaitingForConfirmation}, nil
		default:
			return QueryQRCodeStateResult{State: QRCodeConfirmed, UIN: 12345, TGTGT: []byte{5}, EncryptedA1: []byte{6}, NoPicSig: []byte{7}}, nil
		}
	}
	session := testSession(t)
	client := newFakeClient(t, operations, session, &order)
	faceCalls := 0
	client.httpClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		faceCalls++
		if request.Method != http.MethodPost || request.URL.String() != GetFaceURL || request.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("getFace request = %s %s, headers=%v", request.Method, request.URL, request.Header)
		}
		body, _ := io.ReadAll(request.Body)
		want := `{"appid":1600001615,"faceUpdateTime":0,"qrsig":"qr-string"}`
		if string(body) != want {
			t.Fatalf("getFace body = %s, want %s", body, want)
		}
		return jsonResponse(`{"retCode":0,"errMsg":"","qrSig":"qr-string","uin":12345,"faceUrl":"face","faceUpdateTime":0}`), nil
	})}
	sleeps := 0
	client.sleep = func(_ context.Context, duration time.Duration) error {
		sleeps++
		if duration != time.Second {
			t.Fatalf("sleep = %v", duration)
		}
		order = append(order, "sleep")
		return nil
	}
	if err := client.QRCodeLogin(context.Background(), QRCodeOptions{QueryInterval: time.Second, PreloadContacts: true}); err != nil {
		t.Fatal(err)
	}
	if faceCalls != 1 || sleeps != 2 {
		t.Fatalf("face calls=%d sleeps=%d", faceCalls, sleeps)
	}
	wantOrder := []string{"fetch", "generated", "query", "state", "sleep", "query", "state", "sleep", "query", "state", "pc", "updated", "online", "preload"}
	if !reflect.DeepEqual(order, wantOrder) {
		t.Fatalf("order = %v, want %v", order, wantOrder)
	}
	if session.UIN != 12345 || session.UID != "uid" || !bytes.Equal(session.QRSig, []byte{9}) || !bytes.Equal(session.TGTGT, []byte{5}) || !bytes.Equal(session.NoPicSig, []byte{7}) {
		t.Fatalf("session identity = %+v", session)
	}
	tickets := testTickets()
	if !bytes.Equal(session.EncryptedA1, tickets.A1) || !bytes.Equal(session.A2, tickets.A2) || !bytes.Equal(session.D2, tickets.D2) || !bytes.Equal(session.D2Key, tickets.D2Key) || session.CredentialsUpdatedAtEpochSeconds == nil {
		t.Fatalf("committed credentials = %+v", session)
	}
}

func TestGetFaceResponseExactRequiredNonNullJSON(t *testing.T) {
	valid := `{"retCode":0,"errMsg":"","qrSig":"qr-string","uin":12345,"faceUrl":"face","faceUpdateTime":0}`
	var decoded getFaceResponse
	if err := json.Unmarshal([]byte(valid), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.UIN == nil || *decoded.UIN != 12345 || decoded.RetCode == nil || decoded.FaceURL == nil {
		t.Fatalf("decoded response = %#v", decoded)
	}
	tests := []struct {
		name string
		json string
	}{
		{name: "wrong-case UIN", json: strings.Replace(valid, `"uin"`, `"UIN"`, 1)},
		{name: "wrong-case RetCode", json: strings.Replace(valid, `"retCode"`, `"RetCode"`, 1)},
		{name: "wrong-case FaceUrl", json: strings.Replace(valid, `"faceUrl"`, `"FaceUrl"`, 1)},
		{name: "null RetCode", json: strings.Replace(valid, `"retCode":0`, `"retCode":null`, 1)},
		{name: "null ErrMsg", json: strings.Replace(valid, `"errMsg":""`, `"errMsg":null`, 1)},
		{name: "null QRSig", json: strings.Replace(valid, `"qrSig":"qr-string"`, `"qrSig":null`, 1)},
		{name: "null UIN", json: strings.Replace(valid, `"uin":12345`, `"uin":null`, 1)},
		{name: "null FaceUrl", json: strings.Replace(valid, `"faceUrl":"face"`, `"faceUrl":null`, 1)},
		{name: "null FaceUpdateTime", json: strings.Replace(valid, `"faceUpdateTime":0`, `"faceUpdateTime":null`, 1)},
		{name: "missing ErrMsg", json: strings.Replace(valid, `"errMsg":"",`, ``, 1)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var decoded getFaceResponse
			if err := json.Unmarshal([]byte(test.json), &decoded); err == nil {
				t.Fatalf("invalid response was accepted: %#v", decoded)
			}
		})
	}
}

func TestQRCodeLoginTerminalStates(t *testing.T) {
	for _, test := range []struct {
		state  QRCodeState
		target error
	}{
		{QRCodeExpired, ErrQRCodeExpired}, {QRCodeCancelled, ErrQRCodeCancelled},
		{QRCodeUnknown, ErrUnknownQRCodeState}, {QRCodeState(99), ErrUnknownQRCodeState},
	} {
		t.Run(test.target.Error(), func(t *testing.T) {
			order := []string{}
			operations := successfulOperations(&order)
			operations.query = func(context.Context) (QueryQRCodeStateResult, error) {
				return QueryQRCodeStateResult{State: test.state}, nil
			}
			client := newFakeClient(t, operations, testSession(t), &order)
			err := client.QRCodeLogin(context.Background())
			if !errors.Is(err, test.target) {
				t.Fatalf("error = %v, want %v", err, test.target)
			}
			var stateError *QRCodeStateError
			if !errors.As(err, &stateError) || stateError.State != test.state {
				t.Fatalf("state error = %#v", err)
			}
			for _, call := range order {
				if call == "pc" || call == "online" || call == "updated" {
					t.Fatalf("terminal state continued: %v", order)
				}
			}
		})
	}
}

func TestQRCodeLoginCancellationAndPollingErrors(t *testing.T) {
	order := []string{}
	operations := successfulOperations(&order)
	operations.query = func(context.Context) (QueryQRCodeStateResult, error) {
		return QueryQRCodeStateResult{State: QRCodeWaitingForScan}, nil
	}
	client := newFakeClient(t, operations, testSession(t), &order)
	ctx, cancel := context.WithCancel(context.Background())
	client.sleep = func(context.Context, time.Duration) error { cancel(); return context.Canceled }
	if err := client.QRCodeLogin(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation = %v", err)
	}
	for _, call := range order {
		if call == "pc" || call == "online" {
			t.Fatalf("cancellation continued: %v", order)
		}
	}

	sentinel := errors.New("query failed")
	operations.query = func(context.Context) (QueryQRCodeStateResult, error) { return QueryQRCodeStateResult{}, sentinel }
	if err := client.QRCodeLogin(context.Background()); !errors.Is(err, sentinel) {
		t.Fatalf("query error = %v", err)
	}
}

func TestQRCodeLoginTicketValidationAndUnusualBranch(t *testing.T) {
	for _, mutate := range []func(*PCLoginResult){
		func(result *PCLoginResult) { result.EncryptedA1 = nil }, func(result *PCLoginResult) { result.A2 = nil },
		func(result *PCLoginResult) { result.D2 = nil }, func(result *PCLoginResult) { result.D2Key = make([]byte, 15) },
	} {
		order := []string{}
		operations := successfulOperations(&order)
		operations.pc = func(context.Context) (PCLoginResult, error) {
			tickets := testTickets()
			result := PCLoginResult{UID: "new-uid", EncryptedA1: tickets.A1, A2: tickets.A2, D2: tickets.D2, D2Key: tickets.D2Key}
			mutate(&result)
			return result, nil
		}
		session := testSession(t)
		client := newFakeClient(t, operations, session, &order)
		if err := client.QRCodeLogin(context.Background()); !errors.Is(err, common.ErrIncompleteCredentials) {
			t.Fatalf("ticket error = %v", err)
		}
		if session.UID != "new-uid" {
			t.Fatalf("UID assignment order not preserved: %q", session.UID)
		}
		for _, call := range order {
			if call == "updated" || call == "online" {
				t.Fatalf("invalid tickets committed: %v", order)
			}
		}
	}

	order := []string{}
	operations := successfulOperations(&order)
	operations.fetch = func(_ context.Context, sig []byte) (FetchQRCodeResult, error) {
		if sig == nil || (len(sig) != 0 && !bytes.Equal(sig, []byte{1})) {
			t.Fatalf("unusual signature was not preserved: %#v", sig)
		}
		order = append(order, "fetch")
		return FetchQRCodeResult{QRSig: []byte{9}, QRCodeURL: "url", QRCodeString: "s"}, nil
	}
	operations.pc = nil
	operations.unusual = func(context.Context) (NTLoginResult, error) {
		order = append(order, "unusual")
		return NTLoginResult{Kind: NTLoginSuccess, Tickets: testTickets()}, nil
	}
	client := newFakeClient(t, operations, testSession(t), &order)
	if err := client.QRCodeLogin(context.Background(), QRCodeOptions{UnusualSig: []byte{}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(order, []string{"fetch", "generated", "query", "state", "unusual", "updated", "online"}) {
		t.Fatalf("unusual order = %v", order)
	}

	operations.unusual = func(context.Context) (NTLoginResult, error) {
		return NTLoginResult{Kind: NTLoginFailure, Error: NTLoginErrorInfo{ErrCode: 77, TipsTitle: "title", TipsContent: "message"}}, nil
	}
	err := client.QRCodeLogin(context.Background(), QRCodeOptions{UnusualSig: []byte{1}})
	var loginError *WtLoginError
	if !errors.As(err, &loginError) || loginError.Code != 77 || loginError.Tag != "title" || loginError.Msg != "message" {
		t.Fatalf("unusual failure = %#v", err)
	}
}

func TestRenewSessionCommitBeforeOnline(t *testing.T) {
	order := []string{}
	session := testSession(t)
	session.EncryptedA1 = []byte{99}
	cookie := "old-cookie"
	session.UnusualCookies = &cookie
	operations := &fakeOperations{
		exchange: func(context.Context) (KeyExchangeResult, error) {
			order = append(order, "exchange")
			return KeyExchangeResult{SessionTicket: []byte{10}, SessionKey: bytes.Repeat([]byte{11}, 16)}, nil
		},
		easy: func(context.Context) (NTLoginResult, error) {
			order = append(order, "easy")
			if session.UnusualCookies != nil {
				t.Fatal("unusual cookie was not cleared")
			}
			return NTLoginResult{Kind: NTLoginSuccess, Tickets: testTickets()}, nil
		},
	}
	client := newFakeClient(t, operations, session, &order)
	transport := &fakeReconnect{order: &order}
	transport.beforeOnline = func() error {
		tickets := testTickets()
		if !bytes.Equal(session.A2, tickets.A2) || !bytes.Equal(session.KeySig, []byte{10}) || !bytes.Equal(session.ExchangeKey, bytes.Repeat([]byte{11}, 16)) {
			t.Fatal("transport reached online before credentials and exchange state committed")
		}
		if !reflect.DeepEqual(order, []string{"exchange", "easy", "updated"}) {
			t.Fatalf("commit order = %v", order)
		}
		return nil
	}
	client.transport = transport
	if err := client.RenewSession(context.Background(), RenewOptions{PreloadContacts: true}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(order, []string{"exchange", "easy", "updated", "online", "preload"}) {
		t.Fatalf("renewal order = %v", order)
	}
}

func TestRenewSessionFailuresAndIncompleteTickets(t *testing.T) {
	session := testSession(t)
	client := newFakeClient(t, &fakeOperations{}, session, &[]string{})
	err := client.RenewSession(context.Background())
	var renewalError *SessionRenewalError
	if !errors.As(err, &renewalError) || renewalError.Code != -1 || renewalError.Tag != "MissingA1" {
		t.Fatalf("missing A1 = %#v", err)
	}

	for _, test := range []struct {
		name   string
		result NTLoginResult
		check  func(error) bool
	}{
		{"unusual", NTLoginResult{Kind: NTLoginUnusual, UnusualSig: []byte{8}}, func(err error) bool {
			var target *SessionRenewalError
			return errors.As(err, &target) && target.Code == int(NTLoginUnusualDevice) && target.Tag == "UnusualDevice" && bytes.Equal(target.UnusualSig, []byte{8})
		}},
		{"failure", NTLoginResult{Kind: NTLoginFailure, Error: NTLoginErrorInfo{ErrCode: 55, TipsTitle: "t", TipsContent: "m"}}, func(err error) bool {
			var target *SessionRenewalError
			return errors.As(err, &target) && target.Code == 55 && target.Tag == "t" && target.Msg == "m" && target.UnusualSig == nil
		}},
		{"invalid tickets", NTLoginResult{Kind: NTLoginSuccess, Tickets: NTLoginTickets{A1: []byte{1}}}, func(err error) bool { return errors.Is(err, common.ErrIncompleteCredentials) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			order := []string{}
			session := testSession(t)
			session.EncryptedA1 = []byte{99}
			operations := &fakeOperations{
				exchange: func(context.Context) (KeyExchangeResult, error) {
					return KeyExchangeResult{SessionTicket: []byte{10}, SessionKey: []byte{11}}, nil
				},
				easy: func(context.Context) (NTLoginResult, error) { return test.result, nil },
			}
			client := newFakeClient(t, operations, session, &order)
			err := client.RenewSession(context.Background())
			if !test.check(err) {
				t.Fatalf("error = %#v", err)
			}
			for _, call := range order {
				if call == "online" || call == "updated" {
					t.Fatalf("failed renewal continued: %v", order)
				}
			}
		})
	}

	transportError := errors.New("dial failed")
	session.EncryptedA1 = []byte{99}
	client.transport = &fakeReconnect{directErr: transportError}
	if err := client.RenewSession(context.Background()); !errors.Is(err, transportError) {
		t.Fatalf("transport error = %v", err)
	}
	client.transport = &fakeReconnect{skip: true}
	if err := client.RenewSession(context.Background()); !errors.Is(err, ErrAuthenticationNotPerformed) {
		t.Fatalf("skipped authentication = %v", err)
	}
}

func TestLoginFallbackStateMachine(t *testing.T) {
	t.Run("no credentials uses QR", func(t *testing.T) {
		order := []string{}
		session := testSession(t)
		client := newFakeClient(t, successfulOperations(&order), session, &order)
		if err := client.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(order, []string{"fetch", "generated", "query", "state", "pc", "updated", "online"}) {
			t.Fatalf("order = %v", order)
		}
	})

	t.Run("existing session", func(t *testing.T) {
		order := []string{}
		session := testSession(t)
		session.A2 = []byte{2}
		client := newFakeClient(t, &fakeOperations{}, session, &order)
		if err := client.Login(context.Background(), LoginOptions{PreloadContacts: true}); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(order, []string{"online", "preload"}) {
			t.Fatalf("order = %v", order)
		}
	})

	t.Run("renewal success", func(t *testing.T) {
		order := []string{}
		session := testSession(t)
		session.A2 = []byte{2}
		session.EncryptedA1 = []byte{1}
		operations := &fakeOperations{
			exchange: func(context.Context) (KeyExchangeResult, error) {
				order = append(order, "exchange")
				return KeyExchangeResult{}, nil
			},
			easy: func(context.Context) (NTLoginResult, error) {
				order = append(order, "easy")
				return NTLoginResult{Kind: NTLoginSuccess, Tickets: testTickets()}, nil
			},
		}
		client := newFakeClient(t, operations, session, &order)
		client.online = func(context.Context) error { order = append(order, "old-online"); return errors.New("expired") }
		if err := client.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(order, []string{"old-online", "exchange", "easy", "updated", "online"}) {
			t.Fatalf("order = %v", order)
		}
	})

	t.Run("unusual QR", func(t *testing.T) {
		order := []string{}
		session := testSession(t)
		session.EncryptedA1 = []byte{1}
		operations := successfulOperations(&order)
		operations.exchange = func(context.Context) (KeyExchangeResult, error) {
			return KeyExchangeResult{SessionTicket: []byte{10}}, nil
		}
		operations.easy = func(context.Context) (NTLoginResult, error) {
			return NTLoginResult{Kind: NTLoginUnusual, UnusualSig: []byte{8}}, nil
		}
		var received []byte
		operations.fetch = func(_ context.Context, sig []byte) (FetchQRCodeResult, error) {
			received = sig
			order = append(order, "fetch")
			return FetchQRCodeResult{QRSig: []byte{9}, QRCodeURL: "url"}, nil
		}
		operations.pc = nil
		operations.unusual = func(context.Context) (NTLoginResult, error) {
			return NTLoginResult{Kind: NTLoginSuccess, Tickets: testTickets()}, nil
		}
		client := newFakeClient(t, operations, session, &order)
		if err := client.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(received, []byte{8}) {
			t.Fatalf("unusual sig = %x", received)
		}
		if !bytes.Equal(session.KeySig, []byte{10}) {
			t.Fatal("unusual QR path incorrectly cleared exchange state")
		}
	})

	t.Run("rejected renewal falls back and clears", func(t *testing.T) {
		order := []string{}
		session := testSession(t)
		session.EncryptedA1 = []byte{1}
		operations := successfulOperations(&order)
		operations.exchange = func(context.Context) (KeyExchangeResult, error) {
			return KeyExchangeResult{SessionTicket: []byte{10}}, nil
		}
		operations.easy = func(context.Context) (NTLoginResult, error) {
			return NTLoginResult{Kind: NTLoginFailure, Error: NTLoginErrorInfo{ErrCode: 1}}, nil
		}
		client := newFakeClient(t, operations, session, &order)
		if err := client.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(session.KeySig) != 0 {
			t.Fatal("ordinary QR fallback did not clear transient state")
		}
	})

	t.Run("initialization failure falls back to QR", func(t *testing.T) {
		order := []string{}
		session := testSession(t)
		session.EncryptedA1 = []byte{1}
		operations := successfulOperations(&order)
		operations.exchange = func(context.Context) (KeyExchangeResult, error) {
			return KeyExchangeResult{}, errors.New("key exchange failed")
		}
		client := newFakeClient(t, operations, session, &order)
		if err := client.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(order, []string{"fetch", "generated", "query", "state", "pc", "updated", "online"}) {
			t.Fatalf("order = %v", order)
		}
	})

	t.Run("post-commit online failure is preserved", func(t *testing.T) {
		order := []string{}
		session := testSession(t)
		session.A2 = []byte{2}
		session.EncryptedA1 = []byte{1}
		operations := &fakeOperations{
			exchange: func(context.Context) (KeyExchangeResult, error) { return KeyExchangeResult{}, nil },
			easy: func(context.Context) (NTLoginResult, error) {
				return NTLoginResult{Kind: NTLoginSuccess, Tickets: testTickets()}, nil
			},
		}
		client := newFakeClient(t, operations, session, &order)
		client.online = func(context.Context) error { return errors.New("old session failed") }
		onlineError := errors.New("registration failed")
		client.transport = &fakeReconnect{order: &order, onlineErr: onlineError}
		if err := client.Login(context.Background()); !errors.Is(err, onlineError) {
			t.Fatalf("error = %v", err)
		}
		if !bytes.Equal(session.A2, testTickets().A2) {
			t.Fatal("fresh A2 was not retained")
		}
		for _, call := range order {
			if call == "fetch" {
				t.Fatalf("post-commit failure fell back to QR: %v", order)
			}
		}
	})

	t.Run("cancellation never falls back", func(t *testing.T) {
		order := []string{}
		session := testSession(t)
		session.A2 = []byte{2}
		session.EncryptedA1 = []byte{1}
		client := newFakeClient(t, &fakeOperations{}, session, &order)
		client.online = func(context.Context) error { return context.Canceled }
		if err := client.Login(context.Background()); !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestLoginIntervalValidationAndMutexCancellation(t *testing.T) {
	order := []string{}
	client := newFakeClient(t, &fakeOperations{}, testSession(t), &order)
	if err := client.Login(context.Background(), LoginOptions{QueryInterval: 999 * time.Millisecond}); !errors.Is(err, ErrInvalidQueryInterval) {
		t.Fatalf("interval error = %v", err)
	}
	if err := client.QRCodeLogin(context.Background(), QRCodeOptions{QueryInterval: -1}); !errors.Is(err, ErrInvalidQueryInterval) {
		t.Fatalf("QR interval error = %v", err)
	}

	client.lock(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := client.Login(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("mutex cancellation = %v", err)
	}
	client.unlock()
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func jsonResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

// Compile-time guard against accidentally weakening the fake's operation
// coverage when Operations changes.
var _ Operations = (*fakeOperations)(nil)
