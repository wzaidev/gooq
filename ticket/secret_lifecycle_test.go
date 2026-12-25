package ticket

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestManagerClearDropsCachedSecretsAndCookieJar(t *testing.T) {
	now := time.Unix(1000, 0)
	calls := 0
	manager, err := NewManager(ManagerConfig{
		ClientKey: func(context.Context) (string, error) { return "unused", nil },
		PSKey: func(context.Context, string) (string, error) {
			calls++
			return fmt.Sprintf("pskey-%d", calls), nil
		},
		Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	manager.skey = newKey("cached-skey", ticketLifetimeSeconds, now)
	if _, err := manager.GetPSKey(context.Background(), "qzone.qq.com"); err != nil {
		t.Fatal(err)
	}
	cookieURL, _ := url.Parse("https://qzone.qq.com/")
	manager.http.Jar.SetCookies(cookieURL, []*http.Cookie{{Name: "session", Value: "cookie-secret"}})

	manager.Clear()

	if manager.skey.IsValid(now) || len(manager.psKeys) != 0 {
		t.Fatal("Clear retained cached SKey or PSKey")
	}
	if cookies := manager.http.Jar.Cookies(cookieURL); len(cookies) != 0 {
		t.Fatalf("Clear retained manager cookie jar entries: %#v", cookies)
	}
	value, err := manager.GetPSKey(context.Background(), "qzone.qq.com")
	if err != nil || value != "pskey-2" || calls != 2 {
		t.Fatalf("PSKey after Clear = %q, calls=%d, err=%v", value, calls, err)
	}
}

func TestGetCookiesDoesNotRecacheStaleFallbacksAfterClear(t *testing.T) {
	jumpStarted := make(chan struct{})
	releaseJump := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("random") == "2599" {
			// Force the SKey fallback without any real QQ connection.
			w.WriteHeader(http.StatusForbidden)
			return
		}
		close(jumpStarted)
		<-releaseJump
		// The old jump intentionally supplies neither p_skey nor skey, forcing
		// both composed fallbacks after Clear has completed.
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	manager, err := NewManager(ManagerConfig{
		UIN:       func() int64 { return 10001 },
		ClientKey: func(context.Context) (string, error) { return "client-key", nil },
		PSKey: func(context.Context, string) (string, error) {
			return "stale-pskey", nil
		},
		SKeyFallback: func(context.Context) (string, error) { return "stale-skey", nil },
		HTTPClient:   &http.Client{Transport: rewriteTransport{target: target}},
		Retry:        noDelayPolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	type cookieResult struct {
		cookies map[string]string
		err     error
	}
	cookiesDone := make(chan cookieResult, 1)
	go func() {
		cookies, err := manager.GetCookies(context.Background(), "qzone.qq.com")
		cookiesDone <- cookieResult{cookies: cookies, err: err}
	}()
	<-jumpStarted
	clearDone := make(chan struct{})
	go func() {
		manager.Clear()
		close(clearDone)
	}()

	// Clear must finish even though the old jump remains blocked. Releasing the
	// jump afterwards places both fallbacks in the old outer operation after Clear.
	select {
	case <-clearDone:
	case <-time.After(5 * time.Second):
		t.Fatal("Clear waited for the old jump's network operation")
	}
	close(releaseJump)
	result := <-cookiesDone
	if result.err != nil {
		t.Fatal(result.err)
	}
	if result.cookies["p_skey"] != "stale-pskey" || result.cookies["skey"] != "stale-skey" {
		t.Fatalf("test did not exercise both stale fallbacks: %#v", result.cookies)
	}
	if cached := manager.psKeys["qzone.qq.com"].Value; cached == "stale-pskey" {
		t.Error("outer GetCookies recached its pre-Clear PSKey fallback")
	}
	if manager.skey.Value == "stale-skey" {
		t.Error("outer GetCookies recached its pre-Clear SKey fallback")
	}
}

func TestSKeyEpochFlightKeepsHTTPClientAndJarSnapshot(t *testing.T) {
	oldRequestStarted := make(chan struct{})
	releaseOldRequest := make(chan struct{})
	cookieHeaders := make(chan string, 3)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		cookieHeaders <- r.Header.Get("Cookie")
		switch call {
		case 1:
			close(oldRequestStarted)
			<-releaseOldRequest
			w.WriteHeader(http.StatusForbidden)
		case 2:
			w.Header().Add("Set-Cookie", "skey=new; Domain=.qq.com; Path=/")
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	retryPolicy := noDelayPolicy()
	retryPolicy.MaxAttempts = 2
	manager, err := NewManager(ManagerConfig{
		ClientKey: func(context.Context) (string, error) { return "client-key", nil },
		PSKey:     func(context.Context, string) (string, error) { return "pskey", nil },
		SKeyFallback: func(context.Context) (string, error) {
			return "old", nil
		},
		HTTPClient: &http.Client{Transport: rewriteTransport{target: target}},
		Retry:      retryPolicy,
	})
	if err != nil {
		t.Fatal(err)
	}
	jumpURL, _ := url.Parse("https://ssl.ptlogin2.qq.com/jump")
	manager.http.Jar.SetCookies(jumpURL, []*http.Cookie{{Name: "epoch", Value: "old"}})
	oldDone := make(chan string, 1)
	go func() {
		value, _ := manager.GetSKey(context.Background())
		oldDone <- value
	}()
	<-oldRequestStarted
	if got := <-cookieHeaders; got != "epoch=old" {
		t.Fatalf("first old-epoch Cookie = %q", got)
	}
	clearDone := make(chan struct{})
	go func() {
		manager.Clear()
		close(clearDone)
	}()
	select {
	case <-clearDone:
	case <-time.After(5 * time.Second):
		t.Fatal("Clear waited for old HTTP request")
	}
	newDone := make(chan string, 1)
	go func() {
		value, _ := manager.GetSKey(context.Background())
		newDone <- value
	}()
	select {
	case value := <-newDone:
		if value != "new" {
			t.Fatalf("new epoch SKey = %q", value)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("new epoch waited for old flight")
	}
	if got := <-cookieHeaders; got != "" {
		t.Fatalf("new epoch reused old jar Cookie: %q", got)
	}
	close(releaseOldRequest)
	if got := <-cookieHeaders; got != "epoch=old" {
		t.Fatalf("old retry lost old jar Cookie: %q", got)
	}
	select {
	case value := <-oldDone:
		if value != "old" {
			t.Fatalf("old request result = %q", value)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("old request did not finish")
	}
	cached, err := manager.GetSKey(context.Background())
	if err != nil || cached != "new" || calls.Load() != 3 {
		t.Fatalf("old flight polluted new cache: value=%q calls=%d err=%v", cached, calls.Load(), err)
	}
}

func TestManagerClearPreventsInFlightPSKeyRecache(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	manager, err := NewManager(ManagerConfig{
		ClientKey: func(context.Context) (string, error) { return "unused", nil },
		PSKey: func(context.Context, string) (string, error) {
			if calls.Add(1) == 1 {
				close(started)
				<-release
				return "stale", nil
			}
			return "fresh", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		value string
		err   error
	}
	first := make(chan result, 1)
	go func() {
		value, err := manager.GetPSKey(context.Background(), "qzone.qq.com")
		first <- result{value: value, err: err}
	}()
	<-started
	manager.Clear()
	close(release)
	if got := <-first; got.err != nil || got.value != "stale" {
		t.Fatalf("in-flight result = %#v", got)
	}

	value, err := manager.GetPSKey(context.Background(), "qzone.qq.com")
	if err != nil || value != "fresh" || calls.Load() != 2 {
		t.Fatalf("stale in-flight PSKey was recached: value=%q calls=%d err=%v", value, calls.Load(), err)
	}
}
