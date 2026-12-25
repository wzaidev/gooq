package ticket

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wzaidev/gooq/retry"
)

type rewriteTransport struct{ target *url.URL }

func (t rewriteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.URL.Scheme = t.target.Scheme
	clone.URL.Host = t.target.Host
	clone.Host = t.target.Host
	return http.DefaultTransport.RoundTrip(clone)
}

func noDelayPolicy() retry.Policy {
	// Zero fields mean "use the Kotlin default" in ManagerConfig. Nanoseconds
	// keep these retry tests immediate while retaining an explicitly valid delay.
	return retry.Policy{MaxAttempts: 5, InitialDelay: time.Nanosecond, MaxDelay: time.Nanosecond, Multiplier: 2}
}

func TestRetryOneFieldOverrideRetainsKotlinDefaults(t *testing.T) {
	manager, err := NewManager(ManagerConfig{
		ClientKey: func(context.Context) (string, error) { return "key", nil },
		PSKey:     func(context.Context, string) (string, error) { return "pskey", nil },
		Retry:     retry.Policy{MaxAttempts: 5},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := retry.DefaultPolicy()
	want.MaxAttempts = 5
	if manager.retry != want {
		t.Fatalf("retry policy = %#v, want %#v", manager.retry, want)
	}
}

func TestSKeyRedirectRetryCacheAndCookies(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		if !strings.HasPrefix(r.RequestURI, "/jump?ptlang=1033&clientuin=10001&clientkey=client-key&u1=") {
			t.Errorf("unexpected URI: %s", r.RequestURI)
		}
		if keyIndex := r.URL.Query().Get("keyindex"); keyIndex != "19" {
			t.Errorf("legacy keyindex = %q, want 19", keyIndex)
		}
		if call == 5 {
			w.Header().Add("Set-Cookie", "skey=abc; Domain=.qq.com; Path=/")
		}
		w.WriteHeader(http.StatusFound)
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	now := time.Unix(1000, 0)
	manager, err := NewManager(ManagerConfig{
		UIN: func() int64 { return 10001 }, ClientKey: func(context.Context) (string, error) { return "client-key", nil },
		PSKey:      func(_ context.Context, domain string) (string, error) { return "ps-" + domain, nil },
		HTTPClient: &http.Client{Transport: rewriteTransport{target: target}}, Now: func() time.Time { return now }, Retry: noDelayPolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	skey, err := manager.GetSKey(context.Background())
	if err != nil || skey != "abc" {
		t.Fatalf("skey=%q err=%v", skey, err)
	}
	if got := calls.Load(); got != 5 {
		t.Fatalf("HTTP attempts = %d, want 5", got)
	}
	if _, err := manager.GetSKey(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 5 {
		t.Fatalf("cached SKey triggered HTTP call %d", got)
	}
	csrf, err := manager.GetCSRFToken(context.Background())
	if err != nil || csrf != 193485963 {
		t.Fatalf("CSRF = %d, %v", csrf, err)
	}
	cookies, err := manager.GetCookies(context.Background(), "qzone.qq.com")
	if err != nil {
		t.Fatal(err)
	}
	if cookies["p_uin"] != "o10001" || cookies["p_skey"] != "ps-qzone.qq.com" || cookies["skey"] != "abc" || cookies["uin"] != "10001" {
		t.Fatalf("cookies = %#v", cookies)
	}
	header, err := manager.CookieHeader(context.Background(), "qzone.qq.com")
	if err != nil {
		t.Fatal(err)
	}
	wantHeader := "p_skey=" + cookies["p_skey"] + "; skey=" + cookies["skey"] +
		"; p_uin=" + cookies["p_uin"] + "; uin=" + cookies["uin"]
	if header != wantHeader {
		t.Fatalf("Cookie header = %q, want insertion order %q", header, wantHeader)
	}
}

func TestPSKeyPerDomainCacheAndExpiry(t *testing.T) {
	now := time.Unix(1000, 0)
	calls := map[string]int{}
	manager, err := NewManager(ManagerConfig{
		ClientKey: func(context.Context) (string, error) { return "", errors.New("not needed") },
		PSKey: func(_ context.Context, domain string) (string, error) {
			calls[domain]++
			return domain + "-key", nil
		},
		Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, domain := range []string{"a.example", "a.example", "b.example"} {
		if _, err := manager.GetPSKey(context.Background(), domain); err != nil {
			t.Fatal(err)
		}
	}
	if calls["a.example"] != 1 || calls["b.example"] != 1 {
		t.Fatalf("PSKey calls = %#v", calls)
	}
	now = now.Add(86401 * time.Second)
	if _, err := manager.GetPSKey(context.Background(), "a.example"); err != nil {
		t.Fatal(err)
	}
	if calls["a.example"] != 2 {
		t.Fatalf("expired PSKey was not refreshed: %#v", calls)
	}
}

func TestSKeyFallbackAfterWebAPIFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	manager, err := NewManager(ManagerConfig{
		ClientKey:  func(context.Context) (string, error) { return "key", nil },
		PSKey:      func(context.Context, string) (string, error) { return "", nil },
		HTTPClient: &http.Client{Transport: rewriteTransport{target: target}}, Retry: noDelayPolicy(),
		SKeyFallback: func(context.Context) (string, error) { return "backup", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := manager.GetSKey(context.Background())
	if err != nil || value != "backup" {
		t.Fatalf("fallback SKey = %q, %v", value, err)
	}
}

func TestSKeyFailureAfterFiveAttempts(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	manager, err := NewManager(ManagerConfig{
		ClientKey:  func(context.Context) (string, error) { return "key", nil },
		PSKey:      func(context.Context, string) (string, error) { return "", nil },
		HTTPClient: &http.Client{Transport: rewriteTransport{target: target}}, Retry: noDelayPolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = manager.GetSKey(context.Background())
	var apiError *WebApiError
	if !errors.As(err, &apiError) || apiError.StatusCode != http.StatusForbidden {
		t.Fatalf("error = %T %v", err, err)
	}
	if got := calls.Load(); got != 5 {
		t.Fatalf("attempts = %d, want 5", got)
	}
}
