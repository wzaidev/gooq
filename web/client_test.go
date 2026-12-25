package web

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/wzaidev/gooq/ticket"
)

var _ CookieProvider = (*ticket.Manager)(nil)
var _ OrderedCookieProvider = (*ticket.Manager)(nil)

func testCookies() map[string]string {
	return map[string]string{"skey": "SK", "p_skey": "PSK", "uin": "o10000", "p_uin": "o10000"}
}

func testClient(origin string) *Client {
	cookies := testCookies()
	provider := StaticCookies{
		"qzone.qq.com": cookies, "qun.qq.com": cookies, "vip.qq.com": cookies, "weiyun.com": cookies,
	}
	return New(Config{
		Cookies: provider,
		Endpoints: Endpoints{
			QzoneH5: origin, QzoneUser: origin, QzoneUpload: origin, QunWeb: origin, Qun: origin, VIP: origin,
			CollectionURL: origin + "/collector.fcg",
		},
		Now:    func() time.Time { return time.Unix(1700000000, 123456789) },
		Random: func() float64 { return 0.25 },
	})
}

func TestBKNAndCookieString(t *testing.T) {
	if got, want := CalculateBKN("PSK"), "193466931"; got != want {
		t.Fatalf("CalculateBKN(PSK) = %s, want %s", got, want)
	}
	if got := BKN(map[string]string{"skey": "SK"}); got != CalculateBKN("SK") {
		t.Fatalf("BKN fallback = %s", got)
	}
	if got := BKN(map[string]string{"skey": "SK", "p_skey": "PSK"}); got != CalculateBKN("PSK") {
		t.Fatalf("BKN p_skey = %s", got)
	}
	if got := CalculateBKN("A😀"); got == CalculateBKN("A") {
		t.Fatal("UTF-16 suffix did not affect token")
	}
	if got := CookieString(map[string]string{"skey": "S", "p_skey": "P"}); got != "p_skey=P; skey=S" {
		t.Fatalf("CookieString = %q", got)
	}
}

func TestOrderedCookieProviderPreservesInsertionOrder(t *testing.T) {
	legacyCalls := 0
	provider := struct {
		CookieProvider
		OrderedCookieProvider
	}{
		CookieProvider: CookieProviderFunc(func(context.Context, string) (map[string]string, error) {
			legacyCalls++
			return map[string]string{"legacy": "must-not-be-used"}, nil
		}),
		OrderedCookieProvider: OrderedCookieProviderFunc(func(context.Context, string) ([]http.Cookie, error) {
			return []http.Cookie{
				{Name: "z", Value: "first"},
				{Name: "p_skey", Value: "old"},
				{Name: "a", Value: "last"},
				{Name: "p_skey", Value: "new"},
			}, nil
		}),
	}
	client := New(Config{Cookies: provider})
	cookies, err := client.getCookies(context.Background(), "qzone.qq.com")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cookieHeader(cookies).Get("Cookie"), "z=first; p_skey=new; a=last"; got != want {
		t.Fatalf("ordered Cookie header = %q, want %q", got, want)
	}
	if cookies["p_skey"] != "new" || BKN(cookies) != CalculateBKN("new") {
		t.Fatalf("ordered cookie map values = %#v", cookies)
	}
	if legacyCalls != 0 {
		t.Fatalf("legacy provider called %d times despite ordered support", legacyCalls)
	}
}

func TestHTTPRedirectPolicy(t *testing.T) {
	var targetCookie string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetCookie = r.Header.Get("Cookie")
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer source.Close()
	client := testClient(source.URL)
	body, err := client.do(context.Background(), http.MethodGet, source.URL, nil, http.Header{"Cookie": {"secret"}, "X-Test": {"kept"}}, requestOptions{})
	if err != nil || string(body) != "ok" {
		t.Fatalf("redirect: body=%q err=%v", body, err)
	}
	if targetCookie != "" {
		t.Fatalf("cross-origin cookie leaked: %q", targetCookie)
	}
}

func TestHTTPRejectsCrossOriginWriteRedirect(t *testing.T) {
	reached := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	client := testClient(source.URL)
	_, err := client.do(context.Background(), http.MethodPost, source.URL, []byte("secret"), nil, requestOptions{})
	if err == nil || !strings.Contains(err.Error(), "cross-origin") || reached {
		t.Fatalf("write redirect err=%v reached=%v", err, reached)
	}
}

func TestHTTPStatusAndResponseLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/status" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, strings.Repeat("界", 17))
	}))
	defer server.Close()
	client := testClient(server.URL)
	_, err := client.do(context.Background(), http.MethodGet, server.URL+"/status", nil, nil, requestOptions{})
	var status *HTTPStatusError
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("status err=%v", err)
	}
	if !errors.As(err, &status) || status.StatusCode != 403 {
		t.Fatalf("status type=%T %v", err, err)
	}
	if _, ok := err.(*HTTPStatusError); !ok {
		t.Fatalf("concrete status error type changed to %T", err)
	}
	_, err = client.do(context.Background(), http.MethodGet, server.URL, nil, nil, requestOptions{maxBytes: 48})
	if err == nil || !strings.Contains(err.Error(), "exceeds 48 bytes") {
		t.Fatalf("limit err=%v", err)
	}
}

func TestFormEncodingRoundTrip(t *testing.T) {
	form := url.Values{"text": {"中文 & +\n第二行"}}
	parsed, err := url.ParseQuery(form.Encode())
	if err != nil || parsed.Get("text") != form.Get("text") {
		t.Fatalf("form round trip: %v %q", err, parsed.Get("text"))
	}
}
