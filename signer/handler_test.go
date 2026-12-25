package signer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testQUA  = "V1_LNX_NQ_3.2.19_39038_GW_B"
	testGUID = "00112233445566778899aabbccddeeff"
)

var testToken = strings.Repeat("0123456789abcdef", 4)

type signingCall struct {
	command  string
	sequence int32
	body     []byte
}

type stubBackend struct {
	mu      sync.Mutex
	calls   []signingCall
	result  Signature
	err     error
	version string
}

func (b *stubBackend) Sign(command string, sequence int32, body []byte) (Signature, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, signingCall{command: command, sequence: sequence, body: append([]byte(nil), body...)})
	return b.result, b.err
}

func (b *stubBackend) Version() string {
	if b.version != "" {
		return b.version
	}
	return DefaultVersion
}

func (b *stubBackend) ModuleSHA256() string { return strings.Repeat("a", 64) }

func (b *stubBackend) callCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.calls)
}

func (b *stubBackend) lastCall() signingCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls[len(b.calls)-1]
}

func newStubBackend() *stubBackend {
	return &stubBackend{result: Signature{Sign: []byte{0xaa, 0xff}, Extra: []byte{0x10}}}
}

func newTestHandler(t *testing.T) (http.Handler, *stubBackend) {
	t.Helper()
	backend := newStubBackend()
	handler, err := NewHandler(backend, testToken)
	if err != nil {
		t.Fatal(err)
	}
	return handler, backend
}

func authorizedRequest(method, target, body string) *http.Request {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+testToken)
	request.Header.Set("Content-Type", "application/json")
	return request
}

func serveRequest(handler http.Handler, request *http.Request) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestLegacyExactResponseAndBytes(t *testing.T) {
	handler, backend := newTestHandler(t)
	response := serveRequest(handler, authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{"cmd":"wtlogin.trans_emp","seq":-2147483648,"src":"0001fF"}`))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	const expected = `{"version":"3.2.19-39038","value":{"sign":"aaff","token":"","extra":"10"}}`
	if response.Body.String() != expected {
		t.Fatalf("body = %s, want %s", response.Body.String(), expected)
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("response headers = %#v", response.Header())
	}
	if response.Header().Get(BareLoaderOnlyHeader) != "" {
		t.Fatalf("native/stub response unexpectedly has bare-loader scope: %#v", response.Header())
	}
	call := backend.lastCall()
	if call.command != "wtlogin.trans_emp" || call.sequence != -2147483648 || !bytes.Equal(call.body, []byte{0, 1, 0xff}) {
		t.Fatalf("backend call = %+v", call)
	}
}

func TestV2ExactResponseAndBytes(t *testing.T) {
	handler, backend := newTestHandler(t)
	body := fmt.Sprintf(`{"command":"wtlogin.login","seq":2147483647,"body":"00ff10","uin":10001,"guid":%q,"qua":%q}`, testGUID, testQUA)
	response := serveRequest(handler, authorizedRequest(http.MethodPost, "http://127.0.0.1/api/sign/sec-sign", body))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	const expected = `{"code":0,"message":"ok","value":{"sec_sign":"aaff","sec_token":"","sec_extra":"10"},"version":"3.2.19-39038"}`
	if response.Body.String() != expected {
		t.Fatalf("body = %s, want %s", response.Body.String(), expected)
	}
	call := backend.lastCall()
	if call.command != "wtlogin.login" || call.sequence != 2147483647 || !bytes.Equal(call.body, []byte{0, 0xff, 0x10}) {
		t.Fatalf("backend call = %+v", call)
	}
}

func TestHealthRequiresAuthAndDoesNotClaimQQVerification(t *testing.T) {
	handler, backend := newTestHandler(t)
	unauthorized := serveRequest(handler, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/health", nil))
	assertErrorResponse(t, unauthorized, http.StatusUnauthorized, `{"error":"UNAUTHORIZED"}`)
	request := authorizedRequest(http.MethodGet, "http://127.0.0.1/health", "")
	response := serveRequest(handler, request)
	const expected = `{"ready":true,"version":"3.2.19-39038","module_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","signature_validity":"NOT_VERIFIED_WITH_QQ"}`
	if response.Code != http.StatusOK || response.Body.String() != expected {
		t.Fatalf("health = %d %s", response.Code, response.Body.String())
	}
	if backend.callCount() != 0 {
		t.Fatal("health called native backend")
	}
}

func TestPureHealthChecksBackendReadinessWithoutSigning(t *testing.T) {
	backend := newPureForTest(t, pureFreshEntropyHex)
	handler, err := NewHandler(backend, testToken)
	if err != nil {
		t.Fatal(err)
	}
	clockCalls := 0
	now := backend.now
	backend.now = func() time.Time {
		clockCalls++
		return now()
	}
	check := func(wantStatus int, wantReady bool) {
		t.Helper()
		response := serveRequest(handler, authorizedRequest(http.MethodGet, "http://127.0.0.1/health", ""))
		if response.Code != wantStatus {
			t.Fatalf("health status = %d, want %d: %s", response.Code, wantStatus, response.Body.String())
		}
		var value healthResponse
		if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
			t.Fatal(err)
		}
		if value.Ready != wantReady || value.SignatureValidity != "NOT_VERIFIED_WITH_QQ" {
			t.Fatalf("health = %+v, want ready=%v", value, wantReady)
		}
	}
	check(http.StatusOK, true)
	for index := 0; index < pureMaxInFlight; index++ {
		backend.inFlight <- struct{}{}
	}
	check(http.StatusServiceUnavailable, false)
	for index := 0; index < pureMaxInFlight; index++ {
		<-backend.inFlight
	}
	backend.now = nil
	check(http.StatusServiceUnavailable, false)
	backend.now = now
	backend.signState = nil
	check(http.StatusServiceUnavailable, false)
	backend.signState = pureSignState
	check(http.StatusOK, true)
	if clockCalls != 0 || backend.counter != 0 {
		t.Fatalf("health caused signing state: clocks=%d counter=%d", clockCalls, backend.counter)
	}
}

func TestStrictBearerAuthenticationPrecedesSigning(t *testing.T) {
	handler, backend := newTestHandler(t)
	values := []string{
		"",
		"Bearer",
		"Bearer " + strings.Repeat("a", 64),
		"bearer " + testToken,
		"Bearer  " + testToken,
		"Bearer " + testToken + " ",
		"Basic " + testToken,
		testToken,
	}
	for _, authorization := range values {
		request := authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{}`)
		request.Header.Del("Authorization")
		if authorization != "" {
			request.Header.Set("Authorization", authorization)
		}
		response := serveRequest(handler, request)
		assertErrorResponse(t, response, http.StatusUnauthorized, `{"error":"UNAUTHORIZED"}`)
	}
	request := authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{}`)
	request.Header.Add("Authorization", "Bearer "+testToken)
	assertErrorResponse(t, serveRequest(handler, request), http.StatusUnauthorized, `{"error":"UNAUTHORIZED"}`)
	if backend.callCount() != 0 {
		t.Fatal("unauthenticated request reached backend")
	}
}

func TestMalformedLegacyRequestsNeverReachBackend(t *testing.T) {
	handler, backend := newTestHandler(t)
	longCommand := strings.Repeat("a", 257)
	oversizeHex := strings.Repeat("00", MaxSourceBytes+1)
	inputs := []string{
		``,
		`null`,
		`[]`,
		`{}`,
		`{"cmd":"a","seq":1,"src":"","unknown":true}`,
		`{"Cmd":"a","seq":1,"src":""}`,
		`{"cmd":"a","cmd":"b","seq":1,"src":""}`,
		`{"cmd":"a","seq":1,"src":""} {}`,
		`{"cmd":"","seq":1,"src":""}`,
		`{"cmd":"a b","seq":1,"src":""}`,
		`{"cmd":"a\u0000b","seq":1,"src":""}`,
		`{"cmd":"é","seq":1,"src":""}`,
		fmt.Sprintf(`{"cmd":%q,"seq":1,"src":""}`, longCommand),
		`{"cmd":"a","seq":true,"src":""}`,
		`{"cmd":"a","seq":1.0,"src":""}`,
		`{"cmd":"a","seq":1e0,"src":""}`,
		`{"cmd":"a","seq":2147483648,"src":""}`,
		`{"cmd":"a","seq":-2147483649,"src":""}`,
		`{"cmd":"a","seq":null,"src":""}`,
		`{"cmd":"a","seq":1,"src":"0"}`,
		`{"cmd":"a","seq":1,"src":"gg"}`,
		`{"cmd":"a","seq":1,"src":null}`,
		`{"cmd":"a","seq":1,"src":` + fmt.Sprintf("%q", oversizeHex) + `}`,
	}
	for _, input := range inputs {
		response := serveRequest(handler, authorizedRequest(http.MethodPost, "http://127.0.0.1/", input))
		assertErrorResponse(t, response, http.StatusBadRequest, `{"error":"SIGNING_REQUEST_REJECTED"}`)
	}
	if backend.callCount() != 0 {
		t.Fatalf("malformed requests made %d backend calls", backend.callCount())
	}
}

func TestMalformedV2RequestsNeverReachBackend(t *testing.T) {
	handler, backend := newTestHandler(t)
	valid := func() map[string]any {
		return map[string]any{"command": "wtlogin.login", "seq": 1, "body": "00", "uin": 10001, "guid": testGUID, "qua": testQUA}
	}
	tests := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"unknown field", func(value map[string]any) { value["extra"] = true }},
		{"missing uin", func(value map[string]any) { delete(value, "uin") }},
		{"negative uin", func(value map[string]any) { value["uin"] = -1 }},
		{"fractional uin", func(value map[string]any) { value["uin"] = 1.5 }},
		{"short guid", func(value map[string]any) { value["guid"] = "00" }},
		{"invalid guid", func(value map[string]any) { value["guid"] = strings.Repeat("g", 32) }},
		{"QUA version mismatch", func(value map[string]any) { value["qua"] = "V1_LNX_NQ_3.2.35_54395_GW_B" }},
		{"Windows QUA", func(value map[string]any) { value["qua"] = "V1_WIN_NQ_3.2.19_39038_GW_B" }},
		{"unknown QUA", func(value map[string]any) { value["qua"] = "not-a-qua" }},
		{"legacy body name", func(value map[string]any) { delete(value, "body"); value["src"] = "00" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value := valid()
			test.mutate(value)
			payload, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			response := serveRequest(handler, authorizedRequest(http.MethodPost, "http://127.0.0.1/api/sign/sec-sign", string(payload)))
			assertErrorResponse(t, response, http.StatusBadRequest, `{"error":"SIGNING_REQUEST_REJECTED"}`)
		})
	}
	duplicate := `{"command":"a","command":"b","seq":1,"body":"","uin":1,"guid":"` + testGUID + `","qua":"` + testQUA + `"}`
	assertErrorResponse(t, serveRequest(handler, authorizedRequest(http.MethodPost, "http://127.0.0.1/api/sign/sec-sign", duplicate)), http.StatusBadRequest, `{"error":"SIGNING_REQUEST_REJECTED"}`)
	if backend.callCount() != 0 {
		t.Fatalf("malformed V2 requests made %d backend calls", backend.callCount())
	}
}

func TestTransportBoundsRejectBeforeReadingOrBackend(t *testing.T) {
	validBody := `{"cmd":"a","seq":1,"src":""}`
	tests := []struct {
		name    string
		prepare func(*http.Request)
	}{
		{"text content type", func(request *http.Request) { request.Header.Set("Content-Type", "text/plain") }},
		{"missing content type", func(request *http.Request) { request.Header.Del("Content-Type") }},
		{"content encoding", func(request *http.Request) { request.Header.Set("Content-Encoding", "gzip") }},
		{"transfer encoding field", func(request *http.Request) { request.TransferEncoding = []string{"chunked"} }},
		{"transfer encoding header", func(request *http.Request) { request.Header.Set("Transfer-Encoding", "chunked") }},
		{"zero content length", func(request *http.Request) { request.ContentLength = 0 }},
		{"unknown content length", func(request *http.Request) { request.ContentLength = -1 }},
		{"oversize content length", func(request *http.Request) { request.ContentLength = MaxRequestBody + 1 }},
		{"mismatched content length", func(request *http.Request) { request.ContentLength = int64(len(validBody) - 1) }},
		{"duplicate content length", func(request *http.Request) {
			request.Header.Set("Content-Length", fmt.Sprint(len(validBody)))
			request.Header.Add("Content-Length", fmt.Sprint(len(validBody)))
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, backend := newTestHandler(t)
			request := authorizedRequest(http.MethodPost, "http://127.0.0.1/", validBody)
			request.Body = io.NopCloser(errorReader{})
			test.prepare(request)
			response := serveRequest(handler, request)
			assertErrorResponse(t, response, http.StatusBadRequest, `{"error":"SIGNING_REQUEST_REJECTED"}`)
			if backend.callCount() != 0 {
				t.Fatal("transport rejection reached backend")
			}
		})
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("body must not be read") }

func TestBackendFailureIsGeneric(t *testing.T) {
	handler, backend := newTestHandler(t)
	backend.err = errors.New("private native failure and request bytes")
	response := serveRequest(handler, authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{"cmd":"a","seq":1,"src":"00"}`))
	assertErrorResponse(t, response, http.StatusBadRequest, `{"error":"SIGNING_REQUEST_REJECTED"}`)
	if strings.Contains(response.Body.String(), "private") || strings.Contains(response.Body.String(), "00") {
		t.Fatalf("backend details leaked: %s", response.Body.String())
	}
}

func TestMaximumSourceSizeAndCommandBoundary(t *testing.T) {
	handler, backend := newTestHandler(t)
	command := strings.Repeat("a", 256)
	payload := fmt.Sprintf(`{"cmd":%q,"seq":0,"src":%q}`, command, strings.Repeat("00", MaxSourceBytes))
	response := serveRequest(handler, authorizedRequest(http.MethodPost, "http://127.0.0.1/", payload))
	if response.Code != http.StatusOK {
		t.Fatalf("maximum input status = %d: %s", response.Code, response.Body.String())
	}
	call := backend.lastCall()
	if len(call.command) != 256 || len(call.body) != MaxSourceBytes {
		t.Fatalf("backend received command/body lengths %d/%d", len(call.command), len(call.body))
	}
}

func TestUnknownRoutesAndQueriesAreJSONNoStore(t *testing.T) {
	handler, backend := newTestHandler(t)
	for _, target := range []string{"/sign", "/?x=1", "/health?x=1", "/api/sign/sec-sign/"} {
		response := serveRequest(handler, authorizedRequest(http.MethodPost, "http://127.0.0.1"+target, `{}`))
		assertErrorResponse(t, response, http.StatusNotFound, `{"error":"NOT_FOUND"}`)
	}
	if backend.callCount() != 0 {
		t.Fatal("unknown route reached backend")
	}
}

func TestNewHandlerValidatesConfiguration(t *testing.T) {
	backend := newStubBackend()
	for _, token := range []string{"", strings.Repeat("A", 64), strings.Repeat("a", 63)} {
		if _, err := NewHandler(backend, token); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("token error = %v", err)
		}
	}
	if _, err := NewHandler(nil, testToken); err == nil {
		t.Fatal("nil backend was accepted")
	}
	badMetadata := newStubBackend()
	badMetadata.version = " "
	if _, err := NewHandler(badMetadata, testToken); err == nil {
		t.Fatal("invalid backend metadata was accepted")
	}
}

func TestCanceledRequestDoesNotCallBackend(t *testing.T) {
	handler, backend := newTestHandler(t)
	request := authorizedRequest(http.MethodPost, "http://127.0.0.1/", `{"cmd":"a","seq":1,"src":""}`)
	ctx, cancel := context.WithCancel(request.Context())
	cancel()
	request = request.WithContext(ctx)
	assertErrorResponse(t, serveRequest(handler, request), http.StatusBadRequest, `{"error":"SIGNING_REQUEST_REJECTED"}`)
	if backend.callCount() != 0 {
		t.Fatal("canceled request reached backend")
	}
}

func assertErrorResponse(t *testing.T, response *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if response.Code != status || response.Body.String() != body {
		t.Fatalf("response = %d %s, want %d %s", response.Code, response.Body.String(), status, body)
	}
	if response.Header().Get("Content-Type") != "application/json" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("error response headers = %#v", response.Header())
	}
}
