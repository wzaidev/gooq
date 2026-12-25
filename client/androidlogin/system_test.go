package androidlogin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/wzaidev/gooq/ticket"
)

func TestAndroidTicketConvenienceWrappers(t *testing.T) {
	var httpCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpCalls.Add(1)
		w.Header().Add("Set-Cookie", "skey=abc; Path=/")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	httpClient := &http.Client{Transport: androidRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		clone := request.Clone(request.Context())
		clone.URL.Scheme = target.Scheme
		clone.URL.Host = target.Host
		clone.Host = target.Host
		return http.DefaultTransport.RoundTrip(clone)
	})}
	h := newLoginHarness(t)
	psKeyCalls := 0
	manager, err := ticket.NewManager(ticket.ManagerConfig{
		UIN:       func() int64 { return h.client.Session.UIN },
		ClientKey: func(context.Context) (string, error) { return "client-key", nil },
		PSKey: func(_ context.Context, domain string) (string, error) {
			psKeyCalls++
			return "ps-" + domain, nil
		},
		HTTPClient: httpClient,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.client.Tickets = manager
	bot := newAndroidOperationBot(h)

	skey, err := bot.GetSKey(context.Background())
	if err != nil || skey != "abc" {
		t.Fatalf("SKey = %q, %v", skey, err)
	}
	pskey, err := bot.GetPSKey(context.Background(), "qzone.qq.com")
	if err != nil || pskey != "ps-qzone.qq.com" {
		t.Fatalf("PSKey = %q, %v", pskey, err)
	}
	cookies, err := bot.GetCookies(context.Background(), "qzone.qq.com")
	if err != nil {
		t.Fatal(err)
	}
	if cookies["p_skey"] != "ps-qzone.qq.com" || cookies["skey"] != "abc" ||
		cookies["p_uin"] != "o16909060" || cookies["uin"] != "16909060" {
		t.Fatalf("cookies = %#v", cookies)
	}
	csrf, err := bot.GetCsrfToken(context.Background())
	if err != nil || csrf != 193485963 {
		t.Fatalf("CSRF = %d, %v", csrf, err)
	}
	if psKeyCalls != 1 || httpCalls.Load() != 2 {
		t.Fatalf("provider calls: PSKey=%d HTTP=%d", psKeyCalls, httpCalls.Load())
	}
}
