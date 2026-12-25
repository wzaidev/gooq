package ticket

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type collectionOutcome struct {
	cookies map[string]string
	err     error
}

func TestCollectCookiesMultiHopRelative(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/start":
			w.Header().Add("Set-Cookie", "p_skey=first-secret; Path=/")
			w.Header().Set("Location", "middle")
			w.WriteHeader(http.StatusFound)
			_, _ = io.WriteString(w, "first body")
		case "/middle":
			w.Header().Add("Set-Cookie", "route=middle-secret; Path=/")
			w.Header().Set("Location", "./finish?via=relative")
			w.WriteHeader(http.StatusMovedPermanently)
			_, _ = io.WriteString(w, "middle body")
		case "/finish":
			if r.URL.Query().Get("via") != "relative" {
				t.Errorf("relative redirect query = %q", r.URL.RawQuery)
			}
			w.Header().Add("Set-Cookie", "p_skey=updated-secret; Path=/")
			w.Header().Add("Set-Cookie", "skey=last-secret; Path=/")
			_, _ = io.WriteString(w, "ok")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		t.Error("underlying HTTP client attempted to follow a redirect")
		return errors.New("unexpected automatic redirect")
	}

	result := collectCookieChain(context.Background(), client, server.URL+"/start", CookieCollectionOptions{
		HopTimeout: time.Second,
	})
	cookies, err := result.cookies, result.err
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(result.order, ","); got != "p_skey,route,skey" {
		t.Fatalf("cookie insertion order = %q", got)
	}
	expected := map[string]string{
		"p_skey": "updated-secret",
		"route":  "middle-secret",
		"skey":   "last-secret",
	}
	if !maps.Equal(cookies, expected) {
		t.Fatalf("cookies = %#v, want %#v", cookies, expected)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("requests = %d, want initial plus two hops", got)
	}
}

func TestCollectCookiesBodyAbortReturnsPartial(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			w.Header().Add("Set-Cookie", "early=collected-secret; Path=/")
			w.Header().Set("Location", "/abort")
			w.WriteHeader(http.StatusFound)
			_, _ = io.WriteString(w, "redirect body")
		case "/abort":
			conn, buffer, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			_, _ = fmt.Fprint(buffer, "HTTP/1.1 200 OK\r\nContent-Length: 100\r\nSet-Cookie: late=partial-secret; Path=/\r\n\r\npartial")
			_ = buffer.Flush()
			_ = conn.Close()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	cookies, err := CollectCookies(context.Background(), server.Client(), server.URL+"/start", CookieCollectionOptions{
		HopTimeout: time.Second,
	})
	if err == nil {
		t.Fatal("aborted response unexpectedly completed")
	}
	if cookies["early"] != "collected-secret" || cookies["late"] != "partial-secret" || len(cookies) != 2 {
		t.Fatalf("partial cookies = %#v, err = %v", cookies, err)
	}
}

func TestCollectCookiesTimeoutReturnsPartial(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			w.Header().Add("Set-Cookie", "early=before-timeout; Path=/")
			w.Header().Set("Location", "/slow")
			w.WriteHeader(http.StatusFound)
			_, _ = io.WriteString(w, "redirect body")
		case "/slow":
			w.Header().Set("Content-Length", "100")
			w.Header().Add("Set-Cookie", "late=headers-before-timeout; Path=/")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "partial")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer func() {
		server.CloseClientConnections()
		server.Close()
	}()

	done := make(chan collectionOutcome, 1)
	go func() {
		cookies, err := CollectCookies(context.Background(), server.Client(), server.URL+"/start", CookieCollectionOptions{
			HopTimeout: 40 * time.Millisecond,
		})
		done <- collectionOutcome{cookies: cookies, err: err}
	}()
	select {
	case outcome := <-done:
		if !errors.Is(outcome.err, context.DeadlineExceeded) {
			t.Fatalf("timeout error = %v", outcome.err)
		}
		if outcome.cookies["early"] != "before-timeout" || outcome.cookies["late"] != "headers-before-timeout" {
			t.Fatalf("partial cookies = %#v", outcome.cookies)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cookie collection did not honor its per-hop timeout")
	}
}

func TestCollectCookiesContextCancellationReturnsPartial(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			w.Header().Add("Set-Cookie", "early=before-cancel; Path=/")
			w.Header().Set("Location", "/wait")
			w.WriteHeader(http.StatusFound)
			_, _ = io.WriteString(w, "redirect body")
		case "/wait":
			close(started)
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer func() {
		server.CloseClientConnections()
		server.Close()
	}()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan collectionOutcome, 1)
	go func() {
		cookies, err := CollectCookies(ctx, server.Client(), server.URL+"/start", CookieCollectionOptions{
			HopTimeout: time.Second,
		})
		done <- collectionOutcome{cookies: cookies, err: err}
	}()
	select {
	case <-started:
		cancel()
	case <-time.After(time.Second):
		t.Fatal("second hop did not start")
	}
	select {
	case outcome := <-done:
		if !errors.Is(outcome.err, context.Canceled) {
			t.Fatalf("cancellation error = %v", outcome.err)
		}
		if outcome.cookies["early"] != "before-cancel" || len(outcome.cookies) != 1 {
			t.Fatalf("partial cookies = %#v", outcome.cookies)
		}
	case <-time.After(time.Second):
		t.Fatal("cookie collection did not honor context cancellation")
	}
}

func TestCollectCookiesRedirectLimitReturnsEveryHop(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		hop, err := strconv.Atoi(r.URL.Query().Get("hop"))
		if err != nil {
			t.Errorf("hop query: %v", err)
		}
		w.Header().Add("Set-Cookie", fmt.Sprintf("hop_%d=value_%d; Path=/", hop, hop))
		w.Header().Set("Location", "/hop?hop="+strconv.Itoa(hop+1))
		w.WriteHeader(http.StatusFound)
		_, _ = io.WriteString(w, "redirect body")
	}))
	defer server.Close()

	cookies, err := CollectCookies(context.Background(), server.Client(), server.URL+"/hop?hop=0", CookieCollectionOptions{
		HopTimeout: time.Second,
	})
	if !errors.Is(err, ErrCookieRedirectLimit) {
		t.Fatalf("redirect-limit error = %v", err)
	}
	if got := calls.Load(); got != 6 {
		t.Fatalf("requests = %d, want initial plus five redirects", got)
	}
	if len(cookies) != 6 || cookies["hop_0"] != "value_0" || cookies["hop_5"] != "value_5" {
		t.Fatalf("cookies at redirect limit = %#v", cookies)
	}
}

func TestSKeyUsesCookieFromRedirectHopAndDynamicKeyIndex(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/jump":
			if got := r.URL.Query().Get("keyindex"); got != "37" {
				t.Errorf("keyindex = %q, want 37", got)
			}
			w.Header().Add("Set-Cookie", "p_skey=first-hop-secret; Path=/")
			w.Header().Set("Location", "/finish")
			w.WriteHeader(http.StatusFound)
			_, _ = io.WriteString(w, "redirect body")
		case "/finish":
			w.Header().Add("Set-Cookie", "skey=second-hop-secret; Path=/")
			_, _ = io.WriteString(w, "ok")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	manager, err := NewManager(ManagerConfig{
		UIN: func() int64 { return 10001 },
		ClientKeyInfo: func(context.Context) (ClientKeyInfo, error) {
			return ClientKeyInfo{ClientKey: "dynamic-key", KeyIndex: "37", ExpireTime: "600"}, nil
		},
		PSKey:      func(context.Context, string) (string, error) { return "", errors.New("not needed") },
		HTTPClient: &http.Client{Transport: rewriteTransport{target: target}},
		Retry:      noDelayPolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	skey, err := manager.GetSKey(context.Background())
	if err != nil || skey != "second-hop-secret" {
		t.Fatalf("SKey = %q, %v", skey, err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("requests = %d, want 2", got)
	}
}

func TestSKeyUsesPartialCookieAtRedirectLimit(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/jump" {
			w.Header().Add("Set-Cookie", "skey=early-chain-secret; Path=/")
		}
		w.Header().Set("Location", "/next")
		w.WriteHeader(http.StatusFound)
		_, _ = io.WriteString(w, "redirect body")
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	manager, err := NewManager(ManagerConfig{
		UIN:        func() int64 { return 10001 },
		ClientKey:  func(context.Context) (string, error) { return "client-key", nil },
		PSKey:      func(context.Context, string) (string, error) { return "", errors.New("not needed") },
		HTTPClient: &http.Client{Transport: rewriteTransport{target: target}},
		Retry:      noDelayPolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	skey, err := manager.GetSKey(context.Background())
	if err != nil || skey != "early-chain-secret" {
		t.Fatalf("partial-chain SKey = %q, %v", skey, err)
	}
	if got := calls.Load(); got != 6 {
		t.Fatalf("requests = %d, want initial plus five redirects", got)
	}
}

func TestDomainCookiesPreferJumpAndForwardFullJar(t *testing.T) {
	var psKeyCalls atomic.Int32
	var legacyClientKeyCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jump" {
			http.NotFound(w, r)
			return
		}
		query := r.URL.Query()
		if query.Get("clientkey") != "dynamic-key" || query.Get("keyindex") != "41" {
			t.Errorf("client-key query = %s", r.URL.RawQuery)
		}
		if got := query.Get("u1"); got != "https://qun.qq.com/10001/infocenter" {
			t.Errorf("domain jump target = %q", got)
		}
		w.Header().Add("Set-Cookie", "p_skey=jump-pskey; Path=/")
		w.Header().Add("Set-Cookie", "skey=jump-skey; Path=/")
		w.Header().Add("Set-Cookie", "extra=kept; Path=/")
		w.Header().Add("Set-Cookie", "uin=o10001; Path=/")
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	manager, err := NewManager(ManagerConfig{
		UIN: func() int64 { return 10001 },
		ClientKey: func(context.Context) (string, error) {
			legacyClientKeyCalls.Add(1)
			return "legacy-key", nil
		},
		ClientKeyInfo: func(context.Context) (ClientKeyInfo, error) {
			return ClientKeyInfo{ClientKey: "dynamic-key", KeyIndex: "41"}, nil
		},
		PSKey: func(context.Context, string) (string, error) {
			psKeyCalls.Add(1)
			return "", errors.New("PSKey must not be called when jump supplies p_skey")
		},
		HTTPClient: &http.Client{Transport: rewriteTransport{target: target}},
		Retry:      noDelayPolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	cookies, err := manager.GetCookies(context.Background(), "qun.qq.com")
	if err != nil {
		t.Fatal(err)
	}
	if cookies["p_skey"] != "jump-pskey" || cookies["skey"] != "jump-skey" || cookies["extra"] != "kept" ||
		cookies["uin"] != "o10001" || cookies["p_uin"] != "o10001" {
		t.Fatalf("domain cookies = %#v", cookies)
	}
	if got := psKeyCalls.Load(); got != 0 {
		t.Fatalf("PSKey calls = %d, want 0", got)
	}
	if got := legacyClientKeyCalls.Load(); got != 0 {
		t.Fatalf("legacy ClientKey calls = %d, want metadata provider precedence", got)
	}
	header, err := manager.CookieHeader(context.Background(), "qun.qq.com")
	if err != nil {
		t.Fatal(err)
	}
	wantHeader := "p_skey=" + cookies["p_skey"] + "; skey=" + cookies["skey"] +
		"; extra=" + cookies["extra"] + "; uin=" + cookies["uin"] + "; p_uin=" + cookies["p_uin"]
	if header != wantHeader {
		t.Fatalf("Cookie header = %q, want insertion order %q", header, wantHeader)
	}
	ordered, err := manager.GetOrderedCookies(context.Background(), "qun.qq.com")
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(ordered))
	for _, cookie := range ordered {
		names = append(names, cookie.Name)
	}
	if got := strings.Join(names, ","); got != "p_skey,skey,extra,uin,p_uin" {
		t.Fatalf("ordered cookie names = %q", got)
	}
}

func TestDomainCookiesFailOpenAfterLaterTransportFailure(t *testing.T) {
	var psKeyCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jump":
			w.Header().Add("Set-Cookie", "p_skey=partial-pskey; Path=/")
			w.Header().Add("Set-Cookie", "skey=abc; Path=/")
			w.Header().Add("Set-Cookie", "extra=partial-extra; Path=/")
			w.Header().Set("Location", "/unreachable")
			w.WriteHeader(http.StatusFound)
			_, _ = io.WriteString(w, "redirect body")
		case "/unreachable":
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			_ = conn.Close()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	manager, err := NewManager(ManagerConfig{
		UIN:       func() int64 { return 10001 },
		ClientKey: func(context.Context) (string, error) { return "client-key", nil },
		PSKey: func(context.Context, string) (string, error) {
			psKeyCalls.Add(1)
			return "", errors.New("not needed")
		},
		HTTPClient: &http.Client{Transport: rewriteTransport{target: target}},
		Retry:      noDelayPolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	cookies, err := manager.GetCookies(context.Background(), "qun.qq.com")
	if err != nil {
		t.Fatal(err)
	}
	if cookies["p_skey"] != "partial-pskey" || cookies["skey"] != "abc" || cookies["extra"] != "partial-extra" {
		t.Fatalf("partial domain cookies = %#v", cookies)
	}
	if got := psKeyCalls.Load(); got != 0 {
		t.Fatalf("PSKey calls = %d, want 0", got)
	}
}

func TestDomainCookiesFallbackPSKeyOnlyWhenMissing(t *testing.T) {
	var psKeyCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("keyindex"); got != "19" {
			t.Errorf("legacy keyindex = %q, want 19", got)
		}
		w.Header().Add("Set-Cookie", "skey=jump-skey; Path=/")
		w.Header().Add("Set-Cookie", "extra=still-kept; Path=/")
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	manager, err := NewManager(ManagerConfig{
		UIN:       func() int64 { return 10001 },
		ClientKey: func(context.Context) (string, error) { return "legacy-key", nil },
		PSKey: func(_ context.Context, domain string) (string, error) {
			psKeyCalls.Add(1)
			if domain != "qzone.qq.com" {
				t.Errorf("PSKey domain = %q", domain)
			}
			return "oidb-pskey", nil
		},
		HTTPClient: &http.Client{Transport: rewriteTransport{target: target}},
		Retry:      noDelayPolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	cookies, err := manager.GetCookies(context.Background(), "qzone.qq.com")
	if err != nil {
		t.Fatal(err)
	}
	if cookies["p_skey"] != "oidb-pskey" || cookies["skey"] != "jump-skey" || cookies["extra"] != "still-kept" {
		t.Fatalf("fallback cookies = %#v", cookies)
	}
	if got := psKeyCalls.Load(); got != 1 {
		t.Fatalf("PSKey calls = %d, want 1", got)
	}
}
