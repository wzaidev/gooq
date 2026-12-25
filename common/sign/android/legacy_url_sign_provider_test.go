package android

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
)

const (
	testFullVersion = "9.2.80.35125"
	testFEKit       = "8.509.1016"
	testAndroidID   = "d4573bde6663bb55"
	testQIMEI36     = "0123456789abcdef0123456789abcdef"
)

type legacyObservedRequest struct {
	method      string
	uri         string
	contentType string
	auth        string
	body        string
}

func TestLegacyUrlSignProviderExactRequests(t *testing.T) {
	requests := make(chan legacyObservedRequest, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- legacyObservedRequest{r.Method, r.URL.RequestURI(), r.Header.Get("Content-Type"), r.Header.Get("Authorization"), string(body)}
		switch r.URL.Path {
		case "/root/sign":
			fmt.Fprint(w, `{"code":0,"data":{"sign":"00ff","token":"01fe","extra":"02fd","future":null},"future":{"ignored":true}}`)
		case "/root/energy":
			fmt.Fprint(w, `{"code":0,"data":"aBff"}`)
		case "/root/register":
			fmt.Fprint(w, `{"code":0,"data":{"device":"ok"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider := newLegacyProvider(t, server.URL+"/root/?existing=x", server.Client())

	result, err := provider.Sign(context.Background(), 1234567890, "wtlogin.login", []byte{0, 0xab, 0xff}, "guid", 100, "ignored-version", "V1_AND_SQ_9.2.80_13690_YYB_D")
	if err != nil {
		t.Fatal(err)
	}
	assertRequest(t, <-requests, legacyObservedRequest{
		method: http.MethodPost, uri: "/root/sign?existing=x", contentType: "application/x-www-form-urlencoded",
		body: "ver=9.2.80.35125&fekit_ver=8.509.1016&qua=V1_AND_SQ_9.2.80_13690_YYB_D&uin=1234567890&cmd=wtlogin.login&seq=100&android_id=d4573bde6663bb55&qimei36=0123456789abcdef0123456789abcdef&buffer=00abff&guid=guid",
	})
	if fmt.Sprintf("%x/%x/%x", result.Sign, result.Token, result.Extra) != "00ff/01fe/02fd" {
		t.Fatalf("sign result = %x/%x/%x", result.Sign, result.Token, result.Extra)
	}

	energy, err := provider.Energy(context.Background(), 1234567890, "810_9", "guid", "6.0.0.2591", "9.2.80", "ignored-qua")
	if err != nil {
		t.Fatal(err)
	}
	assertRequest(t, <-requests, legacyObservedRequest{
		method: http.MethodGet,
		uri:    "/root/energy?existing=x&ver=9.2.80&fekit_ver=8.509.1016&uin=1234567890&data=810_9&android_id=d4573bde6663bb55&qimei36=0123456789abcdef0123456789abcdef&guid=guid&version=6.0.0.2591",
	})
	if fmt.Sprintf("%x", energy) != "abff" {
		t.Fatalf("energy = %x", energy)
	}

	registered, err := provider.RegisterDevice(context.Background(), 1234567890, "guid")
	if err != nil || !registered {
		t.Fatalf("RegisterDevice = %v, %v", registered, err)
	}
	assertRequest(t, <-requests, legacyObservedRequest{
		method: http.MethodGet,
		uri:    "/root/register?existing=x&ver=9.2.80.35125&fekit_ver=8.509.1016&uin=1234567890&android_id=d4573bde6663bb55&qimei36=0123456789abcdef0123456789abcdef&guid=guid",
	})
}

func TestLegacySignRetriesOnceAfterRegistration(t *testing.T) {
	var requests []legacyObservedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests = append(requests, legacyObservedRequest{method: r.Method, uri: r.URL.RequestURI(), body: string(body)})
		switch len(requests) {
		case 1:
			fmt.Fprint(w, `{"code":1,"msg":"prefix Uin is not registered. suffix"}`)
		case 2:
			fmt.Fprint(w, `{"code":0,"data":null}`)
		case 3:
			fmt.Fprint(w, `{"code":0,"data":{"sign":"01","token":"02","extra":"03"}}`)
		default:
			t.Errorf("unexpected request %d", len(requests))
		}
	}))
	defer server.Close()
	provider := newLegacyProvider(t, server.URL, server.Client())
	result, err := provider.Sign(context.Background(), 123, "cmd", []byte{0xab}, "guid", 9, "ignored", "qua")
	if err != nil || fmt.Sprintf("%x/%x/%x", result.Sign, result.Token, result.Extra) != "01/02/03" {
		t.Fatalf("Sign = %#v, %v", result, err)
	}
	if len(requests) != 3 || requests[0].uri != "/sign" || requests[1].uri != "/register?ver=9.2.80.35125&fekit_ver=8.509.1016&uin=123&android_id=d4573bde6663bb55&qimei36=0123456789abcdef0123456789abcdef&guid=guid" || requests[2].uri != "/sign" {
		t.Fatalf("retry sequence = %#v", requests)
	}
	if requests[0].body == "" || requests[0].body != requests[2].body {
		t.Fatalf("sign body changed across retry: %q vs %q", requests[0].body, requests[2].body)
	}
}

func TestLegacySignUnregisteredRetryFailures(t *testing.T) {
	t.Run("registration rejected", func(t *testing.T) {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.URL.Path == "/register" {
				fmt.Fprint(w, `{"code":2,"msg":"cannot register"}`)
				return
			}
			fmt.Fprint(w, `{"code":1,"msg":"Uin is not registered."}`)
		}))
		defer server.Close()
		provider := newLegacyProvider(t, server.URL, server.Client())
		_, err := provider.Sign(context.Background(), 1, "", nil, "", 0, "", "")
		assertURLSignError(t, err, 1, "sign service rejected request")
		if calls != 2 {
			t.Fatalf("calls = %d, want sign and register only", calls)
		}
	})

	t.Run("second sign remains unregistered", func(t *testing.T) {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.URL.Path == "/register" {
				fmt.Fprint(w, `{"code":0}`)
				return
			}
			fmt.Fprint(w, `{"code":1,"msg":"Uin is not registered."}`)
		}))
		defer server.Close()
		provider := newLegacyProvider(t, server.URL, server.Client())
		_, err := provider.Sign(context.Background(), 1, "", nil, "", 0, "", "")
		assertURLSignError(t, err, 1, "sign service rejected request")
		if calls != 3 {
			t.Fatalf("calls = %d, want exactly one registration and two signs", calls)
		}
	})

	t.Run("different service error does not register", func(t *testing.T) {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			fmt.Fprint(w, `{"code":1,"msg":"other error"}`)
		}))
		defer server.Close()
		provider := newLegacyProvider(t, server.URL, server.Client())
		_, err := provider.Sign(context.Background(), 1, "", nil, "", 0, "", "")
		assertURLSignError(t, err, 1, "sign service rejected request")
		if calls != 1 {
			t.Fatalf("calls = %d, want no register", calls)
		}
	})
}

func TestLegacyEnergyRetriesAfterRegistration(t *testing.T) {
	var uris []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uris = append(uris, r.URL.RequestURI())
		switch len(uris) {
		case 1:
			fmt.Fprint(w, `{"code":1,"msg":"Uin is not registered."}`)
		case 2:
			fmt.Fprint(w, `{"code":0}`)
		case 3:
			fmt.Fprint(w, `{"code":0,"data":"abff"}`)
		}
	}))
	defer server.Close()
	provider := newLegacyProvider(t, server.URL, server.Client())
	energy, err := provider.Energy(context.Background(), 123, "810_9", "guid", "6.0.0.2591", "9.2.80", "qua")
	if err != nil || fmt.Sprintf("%x", energy) != "abff" {
		t.Fatalf("Energy = %x, %v", energy, err)
	}
	if len(uris) != 3 || uris[0] != uris[2] || !stringsHasPrefix(uris[0], "/energy?") || !stringsHasPrefix(uris[1], "/register?") {
		t.Fatalf("energy retry sequence = %#v", uris)
	}
}

func TestLegacyBasicAuthenticationChallenge(t *testing.T) {
	var requests []legacyObservedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, legacyObservedRequest{method: r.Method, uri: r.URL.RequestURI(), auth: r.Header.Get("Authorization")})
		if r.Header.Get("Authorization") == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="sign"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":"aa"}`)
	}))
	defer server.Close()
	base, _ := url.Parse(server.URL)
	base.User = url.UserPassword("user", "p@ss")
	provider := newLegacyProvider(t, base.String(), server.Client())
	if _, err := provider.Energy(context.Background(), 1, "data", "guid", "ver", "version", "qua"); err != nil {
		t.Fatal(err)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("user:p@ss"))
	if len(requests) != 2 || requests[0].auth != "" || requests[1].auth != wantAuth || requests[0].uri != requests[1].uri {
		t.Fatalf("auth challenge requests = %#v, want second auth %q", requests, wantAuth)
	}
}

func TestLegacyBasicAuthenticationRequiresBasicChallenge(t *testing.T) {
	for _, test := range []struct {
		name      string
		challenge string
	}{
		{name: "missing challenge"},
		{name: "Bearer challenge", challenge: `Bearer realm="sign"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if auth := r.Header.Get("Authorization"); auth != "" {
					t.Errorf("Authorization = %q, want no preemptive credentials", auth)
				}
				if test.challenge != "" {
					w.Header().Set("WWW-Authenticate", test.challenge)
				}
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer server.Close()
			base, _ := url.Parse(server.URL)
			base.User = url.UserPassword("user", "password")
			provider := newLegacyProvider(t, base.String(), server.Client())
			if _, err := provider.Energy(context.Background(), 1, "data", "guid", "ver", "version", "qua"); err == nil {
				t.Fatal("Energy unexpectedly succeeded")
			}
			if requests != 1 {
				t.Fatalf("requests = %d, want no authentication retry", requests)
			}
		})
	}
}

func TestLegacyRejectsWrongCaseAndNullFields(t *testing.T) {
	tests := []struct {
		name      string
		operation string
		response  string
	}{
		{name: "sign wrong-case data", operation: "sign", response: `{"code":0,"Data":{"sign":"00","token":"01","extra":"02"}}`},
		{name: "sign wrong-case sign", operation: "sign", response: `{"code":0,"data":{"Sign":"00","token":"01","extra":"02"}}`},
		{name: "sign wrong-case token", operation: "sign", response: `{"code":0,"data":{"sign":"00","Token":"01","extra":"02"}}`},
		{name: "sign wrong-case extra", operation: "sign", response: `{"code":0,"data":{"sign":"00","token":"01","Extra":"02"}}`},
		{name: "sign null code", operation: "sign", response: `{"code":null,"data":{"sign":"00","token":"01","extra":"02"}}`},
		{name: "sign null message", operation: "sign", response: `{"code":1,"msg":null,"data":{"sign":"00","token":"01","extra":"02"}}`},
		{name: "sign null data", operation: "sign", response: `{"code":0,"data":null}`},
		{name: "sign null sign", operation: "sign", response: `{"code":0,"data":{"sign":null,"token":"01","extra":"02"}}`},
		{name: "sign null token", operation: "sign", response: `{"code":0,"data":{"sign":"00","token":null,"extra":"02"}}`},
		{name: "sign null extra", operation: "sign", response: `{"code":0,"data":{"sign":"00","token":"01","extra":null}}`},
		{name: "energy wrong-case data", operation: "energy", response: `{"code":0,"Data":"aa"}`},
		{name: "energy null code", operation: "energy", response: `{"code":null,"data":"aa"}`},
		{name: "energy null data", operation: "energy", response: `{"code":0,"data":null}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				fmt.Fprint(w, test.response)
			}))
			defer server.Close()
			provider := newLegacyProvider(t, server.URL, server.Client())
			var err error
			switch test.operation {
			case "sign":
				var result *SignResult
				result, err = provider.Sign(context.Background(), 1, "", nil, "", 0, "", "")
				if result != nil {
					t.Fatalf("Sign result = %#v, want nil", result)
				}
			case "energy":
				var result []byte
				result, err = provider.Energy(context.Background(), 1, "", "", "", "", "")
				if result != nil {
					t.Fatalf("Energy result = %x, want nil", result)
				}
			default:
				t.Fatalf("unknown operation %q", test.operation)
			}
			if err == nil {
				t.Fatal("expected response decoding or service error")
			}
			if calls != 1 {
				t.Fatalf("requests = %d, want no registration retry", calls)
			}
		})
	}
}

func TestLegacyDebugXwidIsFixedAndIndependent(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer server.Close()
	provider := newLegacyProvider(t, server.URL, server.Client())
	first, err := provider.GetDebugXwid(context.Background(), 1, "ignored", "ignored", "ignored", "ignored")
	if err != nil {
		t.Fatal(err)
	}
	const want = "0A93010A9001413441393532384243323537343030303644314445303543333538313245363041454239333935424444364433323731454644454542394634304536383734313141444439393835353341364436414132413433363637373839463746424236333442443444443031443436353735323238373339393032373836443445384333313241443631444346424537413246"
	if fmt.Sprintf("%X", first) != want || calls != 0 {
		t.Fatalf("DebugXwid = %X, calls = %d", first, calls)
	}
	second, _ := provider.GetDebugXwid(context.Background(), 0, "", "", "", "")
	first[0] ^= 0xff
	if reflect.DeepEqual(first, second) || fmt.Sprintf("%X", second) != want {
		t.Fatal("DebugXwid results share mutable storage")
	}
}

func TestLegacyErrorsAndRegisterResult(t *testing.T) {
	t.Run("HTTP", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}))
		defer server.Close()
		provider := newLegacyProvider(t, server.URL, server.Client())
		_, err := provider.Energy(context.Background(), 1, "", "", "", "", "")
		assertURLSignError(t, err, 502, "Bad Gateway")
	})
	t.Run("register false", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"code":1,"msg":"no"}`)
		}))
		defer server.Close()
		provider := newLegacyProvider(t, server.URL, server.Client())
		registered, err := provider.RegisterDevice(context.Background(), 1, "")
		if err != nil || registered {
			t.Fatalf("RegisterDevice = %v, %v", registered, err)
		}
	})
	t.Run("register rejects null code instead of succeeding", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"code":null}`)
		}))
		defer server.Close()
		provider := newLegacyProvider(t, server.URL, server.Client())
		registered, err := provider.RegisterDevice(context.Background(), 1, "")
		if err == nil || registered {
			t.Fatalf("RegisterDevice = %v, %v; want false and decode error", registered, err)
		}
	})
	for _, data := range []string{`{"device":"ok"}`, `["device","ok"]`, `"ok"`, `0`, `true`} {
		t.Run("register accepts JsonElement data "+data, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"code":0,"data":%s,"future":"ignored"}`, data)
			}))
			defer server.Close()
			provider := newLegacyProvider(t, server.URL, server.Client())
			registered, err := provider.RegisterDevice(context.Background(), 1, "")
			if err != nil || !registered {
				t.Fatalf("RegisterDevice = %v, %v; want true", registered, err)
			}
		})
	}
}

func TestLegacyParameterEscaping(t *testing.T) {
	got := encodeParameters([]parameter{{name: "a key", value: "x y/&+?"}, {name: "b", value: "~"}})
	if got != "a+key=x+y%2F"+"%26"+"%2B%3F&b=~" {
		t.Fatalf("encoded parameters = %q", got)
	}
}

func newLegacyProvider(t *testing.T, rawURL string, client *http.Client) *LegacyUrlSignProvider {
	t.Helper()
	provider, err := NewLegacyUrlSignProvider(rawURL, testFullVersion, testFEKit, testAndroidID, testQIMEI36, client)
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func assertURLSignError(t *testing.T, err error, code int, message string) {
	t.Helper()
	var signError *UrlSignError
	if !errors.As(err, &signError) || signError.Code != code || signError.Message != message {
		t.Fatalf("error = %#v (%v), want UrlSignError{%q, %d}", signError, err, message, code)
	}
}

func stringsHasPrefix(value, prefix string) bool {
	return len(value) >= len(prefix) && value[:len(prefix)] == prefix
}
