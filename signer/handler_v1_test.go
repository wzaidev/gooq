package signer

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testV1RequestID = "req-123"

func testV1Body() string {
	return `{"protocol":"gooq-signer/1.0","request_id":"req-123","profile":"3.2.19-39038","client":{"uin":10001,"guid":"00112233445566778899aabbccddeeff","qua":"V1_LNX_NQ_3.2.19_39038_GW_B"},"packet":{"command":"wtlogin.login","sequence":1,"body_hex":"00ff10"}}`
}

func authorizedV1Request(body string) *http.Request {
	return authorizedRequest(http.MethodPost, "http://127.0.0.1/gooq/v1/sign", body)
}

func TestV1HealthAndSuccessResponse(t *testing.T) {
	handler, backend := newTestHandler(t)
	health := serveRequest(handler, authorizedRequest(http.MethodGet, "http://127.0.0.1/gooq/v1/health", ""))
	const wantHealth = `{"protocol":"gooq-signer/1.0","interface":"gooq-signer-http/1","ready":true,"profile":{"version":"3.2.19-39038","module_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","signature_validity":"NOT_VERIFIED_WITH_QQ"},"limits":{"max_packet_bytes":1048576,"max_request_bytes":2101248},"capabilities":{"sign":true}}`
	if health.Code != http.StatusOK || health.Body.String() != wantHealth {
		t.Fatalf("health = %d %s\nwant %s", health.Code, health.Body.String(), wantHealth)
	}
	if backend.callCount() != 0 {
		t.Fatal("v1 health called backend")
	}

	response := serveRequest(handler, authorizedV1Request(testV1Body()))
	const wantSigned = `{"protocol":"gooq-signer/1.0","request_id":"req-123","status":"signed","profile":{"version":"3.2.19-39038","module_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","signature_validity":"NOT_VERIFIED_WITH_QQ"},"signature":{"sign_hex":"aaff","token_hex":"","extra_hex":"10"}}`
	if response.Code != http.StatusOK || response.Body.String() != wantSigned {
		t.Fatalf("signed = %d %s\nwant %s", response.Code, response.Body.String(), wantSigned)
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("response headers = %#v", response.Header())
	}
	if backend.callCount() != 1 {
		t.Fatalf("backend calls = %d", backend.callCount())
	}
	call := backend.lastCall()
	if call.command != "wtlogin.login" || call.sequence != 1 || string(call.body) != "\x00\xff\x10" {
		t.Fatalf("backend call = %+v", call)
	}
}

type readinessStubBackend struct {
	*stubBackend
	readyErr error
}

func (b readinessStubBackend) CheckReady(context.Context) error { return b.readyErr }

func TestV1HealthReadinessFailure(t *testing.T) {
	backend := readinessStubBackend{stubBackend: newStubBackend(), readyErr: errors.New("not ready")}
	handler, err := NewHandler(backend, testToken)
	if err != nil {
		t.Fatal(err)
	}
	response := serveRequest(handler, authorizedRequest(http.MethodGet, "http://127.0.0.1/gooq/v1/health", ""))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"ready":false`) {
		t.Fatalf("health = %d %s", response.Code, response.Body.String())
	}
}

func TestV1AuthenticationAndRoutingErrors(t *testing.T) {
	handler, _ := newTestHandler(t)
	unauthorized := serveRequest(handler, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/gooq/v1/health", nil))
	assertV1Error(t, unauthorized, http.StatusUnauthorized, "", "UNAUTHORIZED", "authentication", false, "not_sent")

	wrongAuth := authorizedRequest(http.MethodGet, "http://127.0.0.1/gooq/v1/health", "")
	wrongAuth.Header.Set("Authorization", "Bearer wrong")
	assertV1Error(t, serveRequest(handler, wrongAuth), http.StatusUnauthorized, "", "UNAUTHORIZED", "authentication", false, "not_sent")

	query := authorizedRequest(http.MethodGet, "http://127.0.0.1/gooq/v1/health?x=1", "")
	assertV1Error(t, serveRequest(handler, query), http.StatusNotFound, "", "NOT_FOUND", "routing", false, "not_sent")

	unknown := authorizedRequest(http.MethodGet, "http://127.0.0.1/gooq/v1/unknown", "")
	assertV1Error(t, serveRequest(handler, unknown), http.StatusNotFound, "", "NOT_FOUND", "routing", false, "not_sent")

	wrongMethod := authorizedRequest(http.MethodGet, "http://127.0.0.1/gooq/v1/sign", "")
	assertV1Error(t, serveRequest(handler, wrongMethod), http.StatusNotFound, "", "NOT_FOUND", "routing", false, "not_sent")
}

func TestV1ValidationRejectsBeforeBackend(t *testing.T) {
	tooLongBody := strings.Repeat("00", MaxSourceBytes+1)
	tests := []struct {
		name        string
		body        string
		requestID   string
		contentType string
		target      string
	}{
		{name: "missing protocol", body: `{"request_id":"req-123","profile":"3.2.19-39038","client":{"uin":1,"guid":"00112233445566778899aabbccddeeff","qua":"V1_LNX_NQ_3.2.19_39038_GW_B"},"packet":{"command":"wtlogin.login","sequence":1,"body_hex":""}}`},
		{name: "wrong protocol", body: strings.Replace(testV1Body(), GooqSignerProtocolVersion, "gooq-signer/2.0", 1)},
		{name: "invalid request id", body: strings.Replace(testV1Body(), `"req-123"`, `"bad id"`, 1), requestID: ""},
		{name: "missing request id", body: strings.Replace(testV1Body(), `"request_id":"req-123",`, "", 1), requestID: ""},
		{name: "unknown top field", body: strings.Replace(testV1Body(), `"protocol":"gooq-signer/1.0",`, `"protocol":"gooq-signer/1.0","extra":1,`, 1)},
		{name: "duplicate top field", body: strings.Replace(testV1Body(), `"request_id":"req-123",`, `"request_id":"req-123","request_id":"req-123",`, 1), requestID: ""},
		{name: "profile mismatch", body: strings.Replace(testV1Body(), `"profile":"3.2.19-39038"`, `"profile":"3.2.35-54395"`, 1)},
		{name: "wrong qua", body: strings.Replace(testV1Body(), testQUA, "V1_LNX_NQ_3.2.35_54395_GW_B", 1)},
		{name: "uppercase guid", body: strings.Replace(testV1Body(), testGUID, strings.ToUpper(testGUID), 1)},
		{name: "negative uin", body: strings.Replace(testV1Body(), `"uin":10001`, `"uin":-1`, 1)},
		{name: "null uin", body: strings.Replace(testV1Body(), `"uin":10001`, `"uin":null`, 1)},
		{name: "unknown client key", body: strings.Replace(testV1Body(), `"uin":10001`, `"uin":10001,"extra":true`, 1)},
		{name: "unknown packet key", body: strings.Replace(testV1Body(), `"command":"wtlogin.login"`, `"command":"wtlogin.login","extra":true`, 1)},
		{name: "invalid command", body: strings.Replace(testV1Body(), `"wtlogin.login"`, `"wtlogin login"`, 1)},
		{name: "sequence overflow", body: strings.Replace(testV1Body(), `"sequence":1`, `"sequence":2147483648`, 1)},
		{name: "uppercase body hex", body: strings.Replace(testV1Body(), `"00ff10"`, `"00FF10"`, 1)},
		{name: "odd body hex", body: strings.Replace(testV1Body(), `"00ff10"`, `"0"`, 1)},
		{name: "oversized decoded body", body: strings.Replace(testV1Body(), `"00ff10"`, `"`+tooLongBody+`"`, 1)},
		{name: "bad content type", body: testV1Body(), contentType: "text/plain", requestID: ""},
		{name: "query rejected", body: testV1Body(), target: "http://127.0.0.1/gooq/v1/sign?x=1"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, backend := newTestHandler(t)
			target := test.target
			if target == "" {
				target = "http://127.0.0.1/gooq/v1/sign"
			}
			request := authorizedRequest(http.MethodPost, target, test.body)
			if test.contentType != "" {
				request.Header.Set("Content-Type", test.contentType)
			}
			response := serveRequest(handler, request)
			if test.name == "query rejected" {
				assertV1Error(t, response, http.StatusNotFound, "", "NOT_FOUND", "routing", false, "not_sent")
			} else {
				requestID := test.requestID
				if test.requestID == "" && test.name != "invalid request id" && test.name != "missing request id" &&
					test.name != "duplicate top field" && test.name != "bad content type" {
					requestID = testV1RequestID
				}
				assertV1Error(t, response, http.StatusBadRequest, requestID, "INVALID_REQUEST", "client", false, "not_sent")
			}
			if backend.callCount() != 0 {
				t.Fatalf("invalid request called backend %d times", backend.callCount())
			}
		})
	}
}

func TestV1BackendErrorClassification(t *testing.T) {
	tests := []struct {
		name       string
		backendErr error
		result     Signature
		status     int
		code       string
		category   string
		retryable  bool
		delivery   string
	}{
		{name: "busy pre-send", backendErr: ErrWorkerBusy, status: http.StatusServiceUnavailable, code: "SIGNER_BUSY", category: "admission", retryable: true, delivery: "not_sent"},
		{name: "closed pre-send", backendErr: ErrWorkerClosed, status: http.StatusServiceUnavailable, code: "SIGNER_UNAVAILABLE", category: "lifecycle", retryable: true, delivery: "not_sent"},
		{name: "unavailable pre-send", backendErr: ErrWorkerUnavailable, status: http.StatusServiceUnavailable, code: "SIGNER_UNAVAILABLE", category: "lifecycle", retryable: true, delivery: "not_sent"},
		{name: "generic backend failure", backendErr: ErrSignatureUnavailable, status: http.StatusInternalServerError, code: "SIGNER_OUTCOME_UNKNOWN", category: "backend", delivery: "unknown"},
		{name: "malformed empty signature", result: Signature{Token: []byte{1}}, status: http.StatusInternalServerError, code: "SIGNER_OUTCOME_UNKNOWN", category: "backend", delivery: "unknown"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			backend := newStubBackend()
			backend.err = test.backendErr
			if test.result.Sign != nil || test.result.Token != nil || test.result.Extra != nil {
				backend.result = test.result
			}
			handler, err := NewHandler(backend, testToken)
			if err != nil {
				t.Fatal(err)
			}
			response := serveRequest(handler, authorizedV1Request(testV1Body()))
			assertV1Error(t, response, test.status, testV1RequestID, test.code, test.category, test.retryable, test.delivery)
		})
	}
}

type contextErrorBackend struct {
	*stubBackend
	contextErr error
}

func (b contextErrorBackend) SignContext(context.Context, string, int32, []byte) (Signature, error) {
	return Signature{}, b.contextErr
}

func TestV1RequestAbortedBeforeBackendAndBareLoaderScope(t *testing.T) {
	backend := contextErrorBackend{stubBackend: newStubBackend(), contextErr: context.Canceled}
	handler, err := NewHandler(backend, testToken)
	if err != nil {
		t.Fatal(err)
	}
	response := serveRequest(handler, authorizedV1Request(testV1Body()))
	assertV1Error(t, response, http.StatusRequestTimeout, testV1RequestID, "REQUEST_ABORTED", "transport", false, "not_sent")

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	request := authorizedV1Request(testV1Body()).WithContext(canceledCtx)
	response = serveRequest(handler, request)
	assertV1Error(t, response, http.StatusRequestTimeout, testV1RequestID, "REQUEST_ABORTED", "transport", false, "not_sent")
}

type bareLoaderV1Backend struct{ *stubBackend }

func (bareLoaderV1Backend) BareLoaderOnly() bool { return true }

func TestV1PropagatesBareLoaderScopeHeader(t *testing.T) {
	handler, err := NewHandler(bareLoaderV1Backend{newStubBackend()}, testToken)
	if err != nil {
		t.Fatal(err)
	}
	response := serveRequest(handler, authorizedV1Request(testV1Body()))
	if response.Code != http.StatusOK || response.Header().Get(BareLoaderOnlyHeader) != "true" {
		t.Fatalf("v1 bare-loader response = %d %#v", response.Code, response.Header())
	}
	health := serveRequest(handler, authorizedRequest(http.MethodGet, "http://127.0.0.1/gooq/v1/health", ""))
	if health.Code != http.StatusOK || health.Header().Get(BareLoaderOnlyHeader) != "true" {
		t.Fatalf("v1 bare-loader health = %d %#v", health.Code, health.Header())
	}
}

func assertV1Error(t *testing.T, response *httptest.ResponseRecorder, status int, requestID, code, category string, retryable bool, delivery string) {
	t.Helper()
	want := `{"protocol":"gooq-signer/1.0","request_id":` + `"` + requestID + `","status":"error","error":{"code":"` + code + `","category":"` + category + `","retryable":` + map[bool]string{true: "true", false: "false"}[retryable] + `,"delivery":"` + delivery + `"}}`
	if response.Code != status || response.Body.String() != want {
		t.Fatalf("error = %d %s\nwant %d %s", response.Code, response.Body.String(), status, want)
	}
}
