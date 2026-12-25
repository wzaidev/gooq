package sign

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
)

type signPacketSender struct {
	calls int
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func (s *signPacketSender) SendPacket(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, error) {
	s.calls++
	return system.SsoResponse{}, nil
}

func callSignedCommand(dispatcher *service.Dispatcher) error {
	svc := service.NewNoOutputService("wtlogin.login", func(struct{}) ([]byte, error) {
		return []byte{0xaa}, nil
	})
	return service.CallNoOutput(context.Background(), dispatcher, svc, struct{}{})
}

func TestAuthenticatedLegacyExactRequestAndSuccess(t *testing.T) {
	const wantBody = `{"cmd":"wtlogin.login","seq":5,"src":"00ff"}`
	var capturedBody string
	var capturedURI string
	var capturedAuthorization string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		capturedBody = string(body)
		capturedURI = r.URL.RequestURI()
		capturedAuthorization = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"version":"test-version","value":{"sign":"01ff","token":"","extra":"a0"}}`)
	}))
	defer server.Close()
	provider, err := NewAuthenticatedLegacySignProvider(
		server.URL+"/custom-sign?existing=1", "private-token", "test-version", testLinuxQUA, server.Client(),
	)
	if err != nil {
		t.Fatal(err)
	}
	result, err := provider.Sign(context.Background(), "wtlogin.login", 5, []byte{0x00, 0xff})
	if err != nil {
		t.Fatal(err)
	}
	if capturedBody != wantBody || capturedURI != "/custom-sign?existing=1" || capturedAuthorization != "Bearer private-token" {
		t.Fatalf("request = (%q, %q, %q)", capturedURI, capturedAuthorization, capturedBody)
	}
	want := &SignResult{Sign: []byte{0x01, 0xff}, Token: []byte{}, Extra: []byte{0xa0}}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %#v, want %#v", result, want)
	}
}

func TestAuthenticatedLegacyFailuresNeverSendPacket(t *testing.T) {
	tests := []struct {
		name      string
		handler   http.HandlerFunc
		wantError error
	}{
		{name: "provider HTTP error", handler: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "private-response")
		}},
		{name: "provider rejection", handler: func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"code":123,"message":"private-response","version":"test-version","value":{"sign":"aa","token":"","extra":""}}`)
		}},
		{name: "malformed response", handler: func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"private":"private-response" broken`)
		}},
		{name: "empty signature", handler: func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"version":"test-version","value":{"sign":"","token":"","extra":""}}`)
		}, wantError: ErrEmptySignature},
		{name: "malformed signature", handler: func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"version":"test-version","value":{"sign":"zz","token":"","extra":""}}`)
		}},
		{name: "version mismatch", handler: func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"version":"private-version","value":{"sign":"aa","token":"","extra":""}}`)
		}, wantError: ErrVersionMismatch},
		{name: "missing version", handler: func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"value":{"sign":"aa","token":"","extra":""}}`)
		}},
		{name: "response too large", handler: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "65537")
			_, _ = io.WriteString(w, strings.Repeat("x", maxAuthenticatedLegacyResponseBodySize+1))
		}, wantError: ErrResponseTooLarge},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(test.handler)
			defer server.Close()
			provider, err := NewAuthenticatedLegacySignProvider(
				server.URL+"?private-url-secret=1", "private-token", "test-version", testLinuxQUA, server.Client(),
			)
			if err != nil {
				t.Fatal(err)
			}
			sender := &signPacketSender{}
			dispatcher := service.NewDispatcher(sender, DispatcherSigner(provider))
			err = callSignedCommand(dispatcher)
			if err == nil || (test.wantError != nil && !errors.Is(err, test.wantError)) {
				t.Fatalf("error = %v, want %v", err, test.wantError)
			}
			for _, sensitive := range []string{"private-token", "private-response", "private-version", "private-url-secret", testGUID, testLinuxQUA} {
				if strings.Contains(err.Error(), sensitive) {
					t.Fatalf("error contains %q: %v", sensitive, err)
				}
			}
			if sender.calls != 0 {
				t.Fatalf("SendPacket calls = %d, want 0", sender.calls)
			}
		})
	}
}

func TestLegacyRedirectMakesZeroFollowUpAndPacketRequests(t *testing.T) {
	var destinationHits atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		destinationHits.Add(1)
		_, _ = io.WriteString(w, `{"version":"test-version","value":{"sign":"aa","token":"","extra":""}}`)
	}))
	defer destination.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private-token" {
			t.Error("initial request was not authenticated")
		}
		w.Header().Set("Location", destination.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	provider, err := NewAuthenticatedLegacySignProvider(redirect.URL, "private-token", "test-version", testLinuxQUA, redirect.Client())
	if err != nil {
		t.Fatal(err)
	}
	sender := &signPacketSender{}
	dispatcher := service.NewDispatcher(sender, DispatcherSigner(provider))
	err = callSignedCommand(dispatcher)
	if !errors.Is(err, ErrRedirect) {
		t.Fatalf("error = %v, want ErrRedirect", err)
	}
	if destinationHits.Load() != 0 || sender.calls != 0 {
		t.Fatalf("destination requests = %d, SendPacket calls = %d; want 0, 0", destinationHits.Load(), sender.calls)
	}
}

func TestLegacyTimeoutNeverSendsAndRedactsNetworkDetails(t *testing.T) {
	releaseHandler := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-releaseHandler:
		}
	}))
	defer func() {
		close(releaseHandler)
		server.CloseClientConnections()
		server.Close()
	}()
	client := server.Client()
	client.Timeout = 25 * time.Millisecond
	provider, err := NewAuthenticatedLegacySignProvider(
		server.URL+"?private-url-secret=1", "private-token", "test-version", testLinuxQUA, client,
	)
	if err != nil {
		t.Fatal(err)
	}
	sender := &signPacketSender{}
	dispatcher := service.NewDispatcher(sender, DispatcherSigner(provider))
	err = callSignedCommand(dispatcher)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want deadline exceeded", err)
	}
	if strings.Contains(err.Error(), "private-") {
		t.Fatalf("error leaked sensitive details: %v", err)
	}
	if sender.calls != 0 {
		t.Fatalf("SendPacket calls = %d, want 0", sender.calls)
	}
}

func TestSignProviderURLTimeoutAndIdentityValidation(t *testing.T) {
	for _, rawURL := range []string{
		"http://example.com/sign", "http://192.0.2.1/sign", "ftp://127.0.0.1/sign",
		"http://user:private-token@127.0.0.1/sign", "http://127.0.0.1/sign#fragment", "://private-url-secret",
	} {
		t.Run("reject "+rawURL, func(t *testing.T) {
			provider, err := NewAuthenticatedLegacySignProvider(rawURL, "private-token", "test-version", testLinuxQUA)
			if err == nil || provider != nil {
				t.Fatalf("provider = %#v, %v; want rejection", provider, err)
			}
			if strings.Contains(err.Error(), "private-token") || strings.Contains(err.Error(), "private-url-secret") {
				t.Fatalf("error leaked URL credentials: %v", err)
			}
		})
	}
	provider, err := NewAuthenticatedLegacySignProvider("https://example.com/sign", "private-token", "test-version", testLinuxQUA)
	if err != nil {
		t.Fatal(err)
	}
	if provider.client.Timeout != DefaultSignProviderTimeout {
		t.Fatalf("default timeout = %v, want %v", provider.client.Timeout, DefaultSignProviderTimeout)
	}
	for _, test := range []struct {
		name string
		guid string
		qua  string
	}{
		{name: "short GUID", guid: "abcd", qua: testLinuxQUA},
		{name: "non-hex GUID", guid: "zz23456789abcdef0123456789abcdef", qua: testLinuxQUA},
		{name: "empty QUA", guid: testGUID, qua: ""},
		{name: "whitespace QUA", guid: testGUID, qua: " " + testLinuxQUA},
		{name: "control QUA", guid: testGUID, qua: testLinuxQUA + "\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider, err := NewLagrangeUrlSignProvider("https://example.com", "private-token", 1, test.guid, test.qua)
			if err == nil || provider != nil {
				t.Fatalf("provider = %#v, %v; want rejection", provider, err)
			}
			if strings.Contains(err.Error(), "private-token") || strings.Contains(err.Error(), test.guid) && test.guid != testGUID {
				t.Fatalf("error leaked identity details: %v", err)
			}
		})
	}
}

func TestLagrangeVersionAndRedirectFailuresNeverSend(t *testing.T) {
	t.Run("matching version", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"code":0,"version":"3.2.19-39038","value":{"sec_sign":"aa","sec_token":"","sec_extra":""}}`)
		}))
		defer server.Close()
		provider, err := NewLagrangeUrlSignProvider(server.URL, "private-token", 1, testGUID, testLinuxQUA, server.Client())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil); err != nil {
			t.Fatal(err)
		}
	})
	for _, test := range []struct {
		name     string
		response string
		redirect bool
	}{
		{name: "version mismatch", response: `{"code":0,"version":"private-version","value":{"sec_sign":"aa","sec_token":"","sec_extra":""}}`},
		{name: "empty signature", response: `{"code":0,"value":{"sec_sign":"","sec_token":"","sec_extra":""}}`},
		{name: "redirect", redirect: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var destinationHits atomic.Int32
			destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				destinationHits.Add(1)
			}))
			defer destination.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if test.redirect {
					w.Header().Set("Location", destination.URL)
					w.WriteHeader(http.StatusTemporaryRedirect)
					return
				}
				_, _ = io.WriteString(w, test.response)
			}))
			defer server.Close()
			provider, err := NewLagrangeUrlSignProvider(server.URL, "private-token", 1, testGUID, testLinuxQUA, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			sender := &signPacketSender{}
			dispatcher := service.NewDispatcher(sender, DispatcherSigner(provider))
			err = callSignedCommand(dispatcher)
			if err == nil || strings.Contains(err.Error(), "private-") {
				t.Fatalf("error = %v, want redacted failure", err)
			}
			if destinationHits.Load() != 0 || sender.calls != 0 {
				t.Fatalf("destination requests = %d, SendPacket calls = %d; want 0, 0", destinationHits.Load(), sender.calls)
			}
		})
	}
}

func TestInvalidSignRequestsFailBeforeHTTP(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	provider, err := NewAuthenticatedLegacySignProvider(server.URL, "private-token", "test-version", testLinuxQUA, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		cmd  string
		src  []byte
	}{
		{name: "control in command", cmd: "wtlogin.login\n", src: nil},
		{name: "oversized body", cmd: "wtlogin.login", src: make([]byte, maxSignRequestBodySize+1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			if result, err := provider.Sign(context.Background(), test.cmd, 1, test.src); err == nil || result != nil {
				t.Fatalf("Sign = %#v, %v; want invalid-request failure", result, err)
			}
		})
	}
	if requests.Load() != 0 {
		t.Fatalf("HTTP requests = %d, want 0", requests.Load())
	}
}

func TestNetworkErrorsAreRedactedAndCallerClientIsNotMutated(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("private-token private-url-secret private-guid private-qua")
	})}
	legacy, err := NewAuthenticatedLegacySignProvider(
		"http://127.0.0.1:8080/?private-url-secret=1", "private-token", "test-version", testLinuxQUA, client,
	)
	if err != nil {
		t.Fatal(err)
	}
	if client.Timeout != 0 || client.CheckRedirect != nil {
		t.Fatal("constructor mutated the caller's HTTP client")
	}
	v2, err := NewLagrangeUrlSignProvider(
		"http://127.0.0.1:8080/?private-url-secret=1", "private-token", 1, testGUID, testLinuxQUA, client,
	)
	if err != nil {
		t.Fatal(err)
	}
	for name, sign := range map[string]func() error{
		"legacy": func() error {
			_, err := legacy.Sign(context.Background(), "wtlogin.login", 1, nil)
			return err
		},
		"Lagrange V2": func() error {
			_, err := v2.Sign(context.Background(), "wtlogin.login", 1, nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := sign()
			if !errors.Is(err, ErrNetwork) || strings.Contains(err.Error(), "private-") {
				t.Fatalf("error = %v, want redacted ErrNetwork", err)
			}
		})
	}
}

func TestMissingProviderAndUnsignedPolicyAreDistinct(t *testing.T) {
	missingSender := &signPacketSender{}
	missing := service.NewDispatcher(missingSender, DispatcherSigner(nil))
	if err := callSignedCommand(missing); !errors.Is(err, service.ErrSignProviderRequired) || missingSender.calls != 0 {
		t.Fatalf("missing provider: error = %v, sends = %d", err, missingSender.calls)
	}
	unsignedSender := &signPacketSender{}
	unsigned := service.NewDispatcher(unsignedSender, DispatcherSigner(signProviderFunc(func(context.Context, string, int32, []byte) (*SignResult, error) {
		return nil, nil
	})))
	if err := callSignedCommand(unsigned); err != nil || unsignedSender.calls != 1 {
		t.Fatalf("unsigned-by-policy: error = %v, sends = %d", err, unsignedSender.calls)
	}
}
