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
)

const testGooqV1RequestID = "11111111-2222-4333-8444-555555555555"

func testGooqV1Provider(t *testing.T, server *httptest.Server) *GooqSignerProvider {
	t.Helper()
	provider, err := NewGooqSignerProvider(server.URL+"/root", "test-token", 123456789, testGUID, testLinuxQUA, server.Client())
	if err != nil {
		t.Fatalf("NewGooqSignerProvider: %v", err)
	}
	provider.newRequestID = func() (string, error) { return testGooqV1RequestID, nil }
	return provider
}

func TestGooqSignerProviderRequestAndSuccess(t *testing.T) {
	const wantBody = `{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","profile":"3.2.19-39038","client":{"uin":123456789,"guid":"0123456789abcdef0123456789abcdef","qua":"V1_LNX_NQ_3.2.19_39038_GW_B"},"packet":{"command":"MessageSvc.PbSendMsg","sequence":123,"body_hex":"00abff"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/root/gooq/v1/sign" {
			t.Errorf("request = %s %s", r.Method, r.URL.RequestURI())
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q", got)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		if string(body) != wantBody {
			t.Errorf("body = %s\nwant %s", body, wantBody)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"signed","profile":{"version":"3.2.19-39038","module_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","signature_validity":"NOT_VERIFIED_WITH_QQ"},"signature":{"sign_hex":"00aaff","token_hex":"10","extra_hex":"ffee"}}`)
	}))
	defer server.Close()
	provider := testGooqV1Provider(t, server)
	result, err := provider.Sign(context.Background(), "MessageSvc.PbSendMsg", 123, []byte{0x00, 0xab, 0xff})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	want := &SignResult{Sign: []byte{0x00, 0xaa, 0xff}, Token: []byte{0x10}, Extra: []byte{0xff, 0xee}}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %#v, want %#v", result, want)
	}
}

func TestGooqSignerProviderStructuredErrors(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		code      string
		category  string
		retryable bool
		delivery  string
		unknown   bool
		requestID string
	}{
		{name: "invalid request", status: 400, body: `{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"error","error":{"code":"INVALID_REQUEST","category":"client","retryable":false,"delivery":"not_sent"}}`, code: "INVALID_REQUEST", category: "client", delivery: "not_sent", requestID: testGooqV1RequestID},
		{name: "unauthorized", status: 401, body: `{"protocol":"gooq-signer/1.0","request_id":"","status":"error","error":{"code":"UNAUTHORIZED","category":"authentication","retryable":false,"delivery":"not_sent"}}`, code: "UNAUTHORIZED", category: "authentication", delivery: "not_sent"},
		{name: "busy", status: 503, body: `{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"error","error":{"code":"SIGNER_BUSY","category":"admission","retryable":true,"delivery":"not_sent"}}`, code: "SIGNER_BUSY", category: "admission", retryable: true, delivery: "not_sent", requestID: testGooqV1RequestID},
		{name: "unavailable", status: 503, body: `{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"error","error":{"code":"SIGNER_UNAVAILABLE","category":"lifecycle","retryable":true,"delivery":"not_sent"}}`, code: "SIGNER_UNAVAILABLE", category: "lifecycle", retryable: true, delivery: "not_sent", requestID: testGooqV1RequestID},
		{name: "unknown outcome", status: 500, body: `{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"error","error":{"code":"SIGNER_OUTCOME_UNKNOWN","category":"backend","retryable":false,"delivery":"unknown"}}`, code: "SIGNER_OUTCOME_UNKNOWN", category: "backend", delivery: "unknown", unknown: true, requestID: testGooqV1RequestID},
		{name: "aborted before backend", status: 408, body: `{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"error","error":{"code":"REQUEST_ABORTED","category":"transport","retryable":false,"delivery":"not_sent"}}`, code: "REQUEST_ABORTED", category: "transport", delivery: "not_sent", requestID: testGooqV1RequestID},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			provider := testGooqV1Provider(t, server)
			result, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil)
			if result != nil {
				t.Fatalf("result = %#v, want nil", result)
			}
			var signerErr *GooqSignerError
			if !errors.As(err, &signerErr) {
				t.Fatalf("error = %T %v, want *GooqSignerError", err, err)
			}
			if signerErr.HTTPStatus != test.status || signerErr.Code != test.code || signerErr.Category != test.category ||
				signerErr.Retryable != test.retryable || signerErr.Delivery != test.delivery || signerErr.RequestID != test.requestID {
				t.Fatalf("error = %#v", signerErr)
			}
			if signerErr.OutcomeUnknown() != test.unknown || signerErr.DefiniteNotSent() == test.unknown {
				t.Fatalf("classification = %#v", signerErr)
			}
			if got := errors.Is(err, ErrOutcomeUnknown); got != test.unknown {
				t.Fatalf("errors.Is(ErrOutcomeUnknown) = %t, want %t", got, test.unknown)
			}
		})
	}
}

func TestGooqSignerProviderRejectsMalformedSuccessAndErrors(t *testing.T) {
	successes := []string{
		`{}`,
		`{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"error","profile":{"version":"3.2.19-39038","module_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","signature_validity":"NOT_VERIFIED_WITH_QQ"},"signature":{"sign_hex":"aa","token_hex":"","extra_hex":""}}`,
		`{"protocol":"gooq-signer/2.0","request_id":"11111111-2222-4333-8444-555555555555","status":"signed","profile":{"version":"3.2.19-39038","module_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","signature_validity":"NOT_VERIFIED_WITH_QQ"},"signature":{"sign_hex":"aa","token_hex":"","extra_hex":""}}`,
		`{"protocol":"gooq-signer/1.0","request_id":"wrong","status":"signed","profile":{"version":"3.2.19-39038","module_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","signature_validity":"NOT_VERIFIED_WITH_QQ"},"signature":{"sign_hex":"aa","token_hex":"","extra_hex":""}}`,
		`{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"signed","profile":{"version":"3.2.35-54395","module_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","signature_validity":"NOT_VERIFIED_WITH_QQ"},"signature":{"sign_hex":"aa","token_hex":"","extra_hex":""}}`,
		`{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"signed","profile":{"version":"3.2.19-39038","module_sha256":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","signature_validity":"NOT_VERIFIED_WITH_QQ"},"signature":{"sign_hex":"aa","token_hex":"","extra_hex":""}}`,
		`{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"signed","profile":{"version":"3.2.19-39038","module_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","signature_validity":"NOT_VERIFIED_WITH_QQ"},"signature":{"sign_hex":"AA","token_hex":"","extra_hex":""}}`,
		`{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"signed","profile":{"version":"3.2.19-39038","module_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","signature_validity":"NOT_VERIFIED_WITH_QQ"},"signature":{"sign_hex":"","token_hex":"","extra_hex":""}}`,
		`{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"signed","profile":{"version":"3.2.19-39038","module_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","signature_validity":"NOT_VERIFIED_WITH_QQ"},"signature":{"sign_hex":"aa","token_hex":"","extra_hex":""},"extra":true}`,
	}
	for _, response := range successes {
		t.Run("success "+response[:min(20, len(response))], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, response)
			}))
			defer server.Close()
			provider := testGooqV1Provider(t, server)
			result, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil)
			var signerErr *GooqSignerError
			if result != nil || !errors.As(err, &signerErr) || signerErr.Code != "INVALID_RESPONSE" ||
				signerErr.Delivery != "unknown" || !errors.Is(err, ErrOutcomeUnknown) {
				t.Fatalf("result=%#v err=%#v", result, err)
			}
		})
	}
	errorBodies := []string{
		`{}`,
		`{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"signed","error":{"code":"SIGNER_BUSY","category":"admission","retryable":true,"delivery":"not_sent"}}`,
		`{"protocol":"gooq-signer/1.0","request_id":"other","status":"error","error":{"code":"SIGNER_BUSY","category":"admission","retryable":true,"delivery":"not_sent"}}`,
		`{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"error","error":{"code":"SIGNER_OUTCOME_UNKNOWN","category":"backend","retryable":true,"delivery":"unknown"}}`,
		`{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"error","error":{"code":"SIGNER_BUSY","category":"admission","retryable":true,"delivery":"unknown"}}`,
		`{"protocol":"gooq-signer/1.0","request_id":"11111111-2222-4333-8444-555555555555","status":"error","error":{"code":"SIGNER_BUSY","category":"admission","retryable":"yes","delivery":"not_sent"}}`,
	}
	for _, body := range errorBodies {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, body)
		}))
		provider := testGooqV1Provider(t, server)
		result, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil)
		var signerErr *GooqSignerError
		if result != nil || !errors.As(err, &signerErr) || signerErr.Code != "INVALID_RESPONSE" || !signerErr.OutcomeUnknown() {
			t.Fatalf("body=%s result=%#v err=%#v", body, result, err)
		}
		server.Close()
	}
}

func TestGooqSignerProviderTransportRedirectAndScopeErrors(t *testing.T) {
	// Transport failure is outcome unknown and preserves ErrNetwork.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := server.URL
	server.Close()
	provider, err := NewGooqSignerProvider(url, "test-token", 1, testGUID, testLinuxQUA)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil); result != nil ||
		!errors.Is(err, ErrOutcomeUnknown) || !errors.Is(err, ErrNetwork) {
		t.Fatalf("transport result=%#v err=%v", result, err)
	}

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "http://127.0.0.1/elsewhere")
		w.WriteHeader(http.StatusFound)
	}))
	defer redirect.Close()
	redirectProvider := testGooqV1Provider(t, redirect)
	if result, err := redirectProvider.Sign(context.Background(), "wtlogin.login", 1, nil); result != nil ||
		!errors.Is(err, ErrOutcomeUnknown) || !errors.Is(err, ErrRedirect) {
		t.Fatalf("redirect result=%#v err=%v", result, err)
	}

	// A pure-scope header is rejected by a default provider.
	marked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Gooq-Bare-Loader-Only", "true")
		_, _ = io.WriteString(w, `{}`)
	}))
	defer marked.Close()
	markedProvider := testGooqV1Provider(t, marked)
	if result, err := markedProvider.Sign(context.Background(), "wtlogin.login", 1, nil); result != nil || !errors.Is(err, ErrPureSessionUnsupported) {
		t.Fatalf("marked result=%#v err=%v", result, err)
	}
}

func TestGooqSignerProviderValidationAndWhitelist(t *testing.T) {
	invalidConstructors := []struct {
		name  string
		token string
		uin   int64
		guid  string
		qua   string
	}{
		{name: "empty token", token: "", uin: 1, guid: testGUID, qua: testLinuxQUA},
		{name: "uppercase guid", token: "t", uin: 1, guid: strings.ToUpper(testGUID), qua: testLinuxQUA},
		{name: "short guid", token: "t", uin: 1, guid: "00", qua: testLinuxQUA},
		{name: "negative uin", token: "t", uin: -1, guid: testGUID, qua: testLinuxQUA},
		{name: "empty qua", token: "t", uin: 1, guid: testGUID, qua: ""},
		{name: "qua without version", token: "t", uin: 1, guid: testGUID, qua: "V1_LNX_NQ_GW_B"},
	}
	for _, test := range invalidConstructors {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewGooqSignerProvider("http://127.0.0.1:8080", test.token, test.uin, test.guid, test.qua); err == nil {
				t.Fatal("invalid constructor accepted")
			}
		})
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(w, `{"protocol":"gooq-signer/1.0","request_id":"unused","status":"error","error":{"code":"INVALID_REQUEST","category":"client","retryable":false,"delivery":"not_sent"}}`)
	}))
	defer server.Close()
	linuxProvider, err := NewGooqSignerProvider(server.URL, "token", 1, testGUID, testLinuxQUA, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if result, err := linuxProvider.Sign(context.Background(), "AvatarInfoSvr.QQHeadUrlReq", 1, nil); err != nil || result != nil || requests.Load() != 0 {
		t.Fatalf("Linux non-whitelisted result=%#v err=%v requests=%d", result, err, requests.Load())
	}
	macProvider, err := NewGooqSignerProvider(server.URL, "token", 1, testGUID, testMacQUA, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if result, _ := macProvider.Sign(context.Background(), "AvatarInfoSvr.QQHeadUrlReq", 1, nil); result != nil || requests.Load() != 1 {
		t.Fatalf("Mac whitelisted request count = %d", requests.Load())
	}
	if _, err := linuxProvider.Sign(context.Background(), "wtlogin.login", 1, make([]byte, maxSignRequestBodySize+1)); err == nil {
		t.Fatal("oversized request accepted")
	}
}
