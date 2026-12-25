package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func requireTerminal(t *testing.T, events []RequestTraceEvent, outcome RequestTraceOutcome, reason RequestTraceReason) RequestTraceEvent {
	t.Helper()
	var terminals []RequestTraceEvent
	for _, event := range events {
		if event.Type == RequestTraceEventTerminal {
			terminals = append(terminals, event)
		}
	}
	if len(terminals) != 1 {
		t.Fatalf("terminal events = %#v, all events = %#v", terminals, events)
	}
	if terminals[0].Outcome != outcome || terminals[0].Reason != reason {
		t.Fatalf("terminal = %#v, want outcome=%s reason=%s", terminals[0], outcome, reason)
	}
	return terminals[0]
}

func TestHTTPNoImplicitResponseSizeLimit(t *testing.T) {
	const responseSize = 16*1024*1024 + 257
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", responseSize))
	}))
	defer server.Close()
	client := testClient(server.URL)

	body, err := client.text(context.Background(), http.MethodGet, server.URL, nil, nil, requestOptions{})
	if err != nil {
		t.Fatalf("unlimited response failed: %v", err)
	}
	if len(body) != responseSize {
		t.Fatalf("response length = %d, want %d", len(body), responseSize)
	}
}

func TestHTTPExplicitLimitAndExactBoundary(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/exact" {
			_, _ = io.WriteString(w, strings.Repeat("界", 16))
			return
		}
		_, _ = io.WriteString(w, strings.Repeat("x", 65))
	}))
	defer server.Close()
	client := testClient(server.URL)

	body, err := client.text(context.Background(), http.MethodGet, server.URL+"/exact", nil, nil, requestOptions{maxBytes: 48})
	if err != nil || body != strings.Repeat("界", 16) {
		t.Fatalf("exact byte boundary: body=%q err=%v", body, err)
	}
	_, err = client.text(context.Background(), http.MethodGet, server.URL, nil, nil, requestOptions{maxBytes: 64})
	if err == nil || !strings.Contains(err.Error(), "response body exceeds 64 bytes") {
		t.Fatalf("explicit cap error = %v", err)
	}
}

func TestHTTPResponseLimitSurvivesRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", 65))
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/final", http.StatusFound)
	}))
	defer source.Close()
	client := testClient(source.URL)

	_, err := client.text(context.Background(), http.MethodGet, source.URL, nil, nil, requestOptions{maxBytes: 64})
	if err == nil || !strings.Contains(err.Error(), "response body exceeds 64 bytes") {
		t.Fatalf("redirected response cap error = %v", err)
	}
}

func TestHTTPRejectsMalformedRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://[")
		w.WriteHeader(http.StatusFound)
	}))
	defer server.Close()
	var events []RequestTraceEvent
	client := testClient(server.URL)
	client.trace = func(event RequestTraceEvent) { events = append(events, event) }

	_, err := client.do(context.Background(), http.MethodGet, server.URL, nil, nil, requestOptions{})
	if err == nil || !strings.Contains(err.Error(), "invalid redirect location") {
		t.Fatalf("malformed redirect error = %v", err)
	}
	requireTerminal(t, events, RequestOutcomeFailed, RequestReasonRedirectFailure)
}

func TestHTTPRedirectLimit(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Location", "/next")
		w.WriteHeader(http.StatusFound)
	}))
	defer server.Close()
	var events []RequestTraceEvent
	client := testClient(server.URL)
	client.trace = func(event RequestTraceEvent) { events = append(events, event) }

	_, err := client.do(context.Background(), http.MethodGet, server.URL, nil, nil, requestOptions{})
	if err == nil || !strings.Contains(err.Error(), "too many redirects") {
		t.Fatalf("redirect-limit error = %v", err)
	}
	if requests != 6 {
		t.Fatalf("redirect-limit requests = %d, want initial plus five redirects", requests)
	}
	requireTerminal(t, events, RequestOutcomeFailed, RequestReasonRedirectFailure)
}

func TestHTTPSameOriginRedirectPreservesCredentials(t *testing.T) {
	var cookie string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/finish", http.StatusFound)
			return
		}
		cookie = r.Header.Get("Cookie")
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()
	client := testClient(server.URL)

	body, err := client.do(context.Background(), http.MethodGet, server.URL+"/start", nil, http.Header{"Cookie": {"uin=same-origin"}}, requestOptions{})
	if err != nil || string(body) != "ok" {
		t.Fatalf("same-origin redirect: body=%q err=%v", body, err)
	}
	if cookie != "uin=same-origin" {
		t.Fatalf("redirected Cookie = %q", cookie)
	}
}

func TestRequestTraceRedirectLifecycle(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/final?redirect_token=redirect-secret", http.StatusFound)
	}))
	defer source.Close()
	var events []RequestTraceEvent
	client := testClient(source.URL)
	client.trace = func(event RequestTraceEvent) { events = append(events, event) }

	_, err := client.text(context.Background(), http.MethodGet, source.URL+"/start", nil, http.Header{"Cookie": {"redirect-secret"}}, requestOptions{})
	if err == nil {
		t.Fatal("redirected non-2xx response unexpectedly succeeded")
	}
	requireTerminal(t, events, RequestOutcomeFailed, RequestReasonNon2xx)
	var redirects int
	for _, event := range events {
		if event.Type == RequestTraceEventRedirect {
			redirects++
			if event.StatusCode != http.StatusFound || event.RedirectURL != target.URL+"/final" {
				t.Fatalf("redirect event = %#v", event)
			}
		}
	}
	if redirects != 1 {
		t.Fatalf("redirect events = %d, all events = %#v", redirects, events)
	}
	if diagnostics := fmt.Sprintf("%#v", events); strings.Contains(diagnostics, "redirect-secret") {
		t.Fatalf("redirect trace contains credentials: %s", diagnostics)
	}
}

func TestRequestTraceLifecycleRedactsCredentials(t *testing.T) {
	const responseBody = "response-secret-body"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "request-secret-body" {
			t.Errorf("request body = %q, err=%v", body, err)
		}
		w.Header().Set("X-Response-Token", "response-secret-header")
		_, _ = io.WriteString(w, responseBody)
	}))
	defer server.Close()

	var events []RequestTraceEvent
	client := testClient(server.URL)
	client.trace = func(event RequestTraceEvent) { events = append(events, event) }
	requestURL, _ := url.Parse(server.URL + "/write?access_token=url-query-secret#url-fragment-secret")
	requestURL.User = url.UserPassword("url-user-secret", "url-password-secret")
	body, err := client.text(context.Background(), "post", requestURL.String(), []byte("request-secret-body"), http.Header{
		"Authorization": {"Bearer request-secret-header"},
		"Cookie":        {"session=request-secret-cookie"},
	}, requestOptions{})
	if err != nil || body != responseBody {
		t.Fatalf("request: body=%q err=%v", body, err)
	}

	if len(events) != 3 || events[0].Type != RequestTraceEventStart || events[1].Type != RequestTraceEventResponse || events[2].Type != RequestTraceEventTerminal {
		t.Fatalf("trace lifecycle = %#v", events)
	}
	if events[0].OperationID == 0 {
		t.Fatal("trace operation ID is zero")
	}
	for _, event := range events {
		if event.OperationID != events[0].OperationID {
			t.Fatalf("trace operation IDs differ: %#v", events)
		}
	}
	if events[0].Method != http.MethodPost || events[0].MaxResponseBytes != 0 {
		t.Fatalf("start event = %#v", events[0])
	}
	if events[1].StatusCode != http.StatusOK || events[1].BodyState != "complete" || events[1].ResponseBytes != int64(len(responseBody)) {
		t.Fatalf("response event = %#v", events[1])
	}
	requireTerminal(t, events, RequestOutcomeCompleted, RequestReasonResponseComplete)

	diagnostics := fmt.Sprintf("%#v", events)
	for _, secret := range []string{
		"url-user-secret", "url-password-secret", "url-query-secret", "url-fragment-secret",
		"request-secret-header", "request-secret-cookie", "request-secret-body",
		"response-secret-header", responseBody,
	} {
		if strings.Contains(diagnostics, secret) {
			t.Fatalf("trace contains credential %q: %s", secret, diagnostics)
		}
	}
	if strings.Contains(events[0].URL, "?") || strings.Contains(events[0].URL, "@") || !strings.HasSuffix(events[0].URL, "/write") {
		t.Fatalf("redacted trace URL = %q", events[0].URL)
	}
}

func TestRequestTraceHTTPFailureClassification(t *testing.T) {
	tests := []struct {
		name       string
		handler    http.HandlerFunc
		options    requestOptions
		json       bool
		outcome    RequestTraceOutcome
		reason     RequestTraceReason
		bodyState  string
		bodyBytes  int64
		statusCode int
	}{
		{
			name: "non-2xx", outcome: RequestOutcomeFailed, reason: RequestReasonNon2xx,
			bodyState: "not_read", statusCode: http.StatusForbidden,
			handler: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
		},
		{
			name: "JSON parse", outcome: RequestOutcomeFailed, reason: RequestReasonParseFailure,
			json: true, bodyState: "complete", bodyBytes: 13, statusCode: http.StatusOK,
			handler: func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "{invalid-json") },
		},
		{
			name: "response too large", outcome: RequestOutcomeFailed, reason: RequestReasonResponseTooLarge,
			options: requestOptions{maxBytes: 64}, bodyState: "too_large", bodyBytes: 65, statusCode: http.StatusOK,
			handler: func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, strings.Repeat("x", 65)) },
		},
		{
			name: "redirect protocol", outcome: RequestOutcomeFailed, reason: RequestReasonRedirectFailure,
			bodyState: "not_read", statusCode: http.StatusFound,
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", "file:///tmp/not-a-web-response")
				w.WriteHeader(http.StatusFound)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(test.handler)
			defer server.Close()
			var events []RequestTraceEvent
			client := testClient(server.URL)
			client.trace = func(event RequestTraceEvent) { events = append(events, event) }

			var err error
			if test.json {
				_, err = client.json(context.Background(), http.MethodGet, server.URL, nil, nil, test.options)
			} else {
				_, err = client.text(context.Background(), http.MethodGet, server.URL, nil, nil, test.options)
			}
			if err == nil {
				t.Fatal("failing request unexpectedly succeeded")
			}
			requireTerminal(t, events, test.outcome, test.reason)
			if len(events) < 2 {
				t.Fatalf("missing response event: %#v", events)
			}
			response := events[len(events)-2]
			if response.Type != RequestTraceEventResponse || response.BodyState != test.bodyState ||
				response.ResponseBytes != test.bodyBytes || response.StatusCode != test.statusCode {
				t.Fatalf("response event = %#v", response)
			}
		})
	}
}

func TestRequestTraceRejectsInvalidRequest(t *testing.T) {
	for _, test := range []struct {
		name    string
		rawURL  string
		headers http.Header
		options requestOptions
	}{
		{name: "URL", rawURL: "http://[?access_token=invalid-url-secret"},
		{name: "method", rawURL: "http://127.0.0.1/", headers: nil, options: requestOptions{}},
		{name: "header", rawURL: "http://127.0.0.1/", headers: http.Header{"X-Invalid": {"line one\nline two"}}},
		{name: "limit", rawURL: "http://127.0.0.1/", options: requestOptions{maxBytes: -1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var events []RequestTraceEvent
			client := testClient("")
			client.trace = func(event RequestTraceEvent) { events = append(events, event) }
			method := http.MethodGet
			if test.name == "method" {
				method = "BAD METHOD"
			}
			_, err := client.do(context.Background(), method, test.rawURL, nil, test.headers, test.options)
			if err == nil {
				t.Fatal("invalid request unexpectedly succeeded")
			}
			requireTerminal(t, events, RequestOutcomeFailed, RequestReasonInvalid)
			if strings.Contains(fmt.Sprintf("%#v", events), "invalid-url-secret") {
				t.Fatalf("invalid URL leaked query credentials: %#v", events)
			}
		})
	}
}

type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("fixture transport failure")
}

func TestRequestTraceTransportFailure(t *testing.T) {
	var events []RequestTraceEvent
	client := testClient("http://transport.invalid")
	client.http.Transport = failingTransport{}
	client.trace = func(event RequestTraceEvent) { events = append(events, event) }

	_, err := client.do(context.Background(), http.MethodGet, "http://transport.invalid", nil, nil, requestOptions{timeout: time.Second})
	if err == nil {
		t.Fatal("transport failure unexpectedly succeeded")
	}
	requireTerminal(t, events, RequestOutcomeFailed, RequestReasonTransportFailure)
}

func TestRequestTraceResponseAborted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		connection, buffer, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		_, _ = fmt.Fprint(buffer, "HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\npartial")
		_ = buffer.Flush()
		_ = connection.Close()
	}))
	defer server.Close()
	var events []RequestTraceEvent
	client := testClient(server.URL)
	client.trace = func(event RequestTraceEvent) { events = append(events, event) }

	_, err := client.do(context.Background(), http.MethodGet, server.URL, nil, nil, requestOptions{timeout: time.Second})
	if err == nil || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("aborted response error = %v", err)
	}
	requireTerminal(t, events, RequestOutcomeCancelled, RequestReasonResponseAborted)
	response := events[len(events)-2]
	if response.BodyState != "aborted" || response.ResponseBytes != 7 {
		t.Fatalf("aborted response event = %#v", response)
	}
}

func TestRequestTraceDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "partial")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer func() {
		server.CloseClientConnections()
		server.Close()
	}()
	var events []RequestTraceEvent
	client := testClient(server.URL)
	client.trace = func(event RequestTraceEvent) { events = append(events, event) }

	_, err := client.do(context.Background(), http.MethodGet, server.URL, nil, nil, requestOptions{timeout: 40 * time.Millisecond})
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline error = %v", err)
	}
	requireTerminal(t, events, RequestOutcomeTimeout, RequestReasonDeadline)
	response := events[len(events)-2]
	if response.BodyState != "deadline" || response.ResponseBytes != 7 {
		t.Fatalf("deadline response event = %#v", response)
	}
}
