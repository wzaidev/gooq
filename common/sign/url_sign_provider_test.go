package sign

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wzaidev/gooq/common"
)

func TestUrlSignProviderRequestAndSuccess(t *testing.T) {
	const wantBody = `{"cmd":"wtlogin.login","seq":-42,"src":"00deadbeef"}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if got, want := r.URL.RequestURI(), "/legacy/sign?existing=1"; got != want {
			t.Errorf("request URI = %q, want %q", got, want)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("Authorization = %q, want no bearer header", got)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		if got := string(body); got != wantBody {
			t.Errorf("body = %q, want %q", got, wantBody)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"platform":"linux","version":"1.0","ignored":true,"value":{"sign":"00aAff","token":"10","extra":"ffee","ignored":{"nested":true}}}`)
	}))
	defer server.Close()

	provider, err := NewUrlSignProvider(server.URL+"/legacy/sign?existing=1", server.Client())
	if err != nil {
		t.Fatalf("NewUrlSignProvider: %v", err)
	}
	result, err := provider.Sign(context.Background(), "wtlogin.login", -42, []byte{0x00, 0xde, 0xad, 0xbe, 0xef})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	want := &SignResult{
		Sign:  []byte{0x00, 0xaa, 0xff},
		Token: []byte{0x10},
		Extra: []byte{0xff, 0xee},
	}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("Sign result = %#v, want %#v", result, want)
	}
}

func TestUrlSignProviderWhitelistSkipsRequest(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
	defer server.Close()

	provider, err := NewUrlSignProvider(server.URL, server.Client())
	if err != nil {
		t.Fatalf("NewUrlSignProvider: %v", err)
	}
	result, err := provider.Sign(context.Background(), "AvatarInfoSvr.QQHeadUrlReq", 1, []byte{1})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if result != nil {
		t.Errorf("Sign result = %#v, want nil", result)
	}
	if got := requests.Load(); got != 0 {
		t.Errorf("HTTP requests = %d, want 0", got)
	}
}

func TestUrlSignProviderHTTPStatusError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "not JSON")
	}))
	defer server.Close()

	provider, err := NewUrlSignProvider(server.URL, server.Client())
	if err != nil {
		t.Fatalf("NewUrlSignProvider: %v", err)
	}
	result, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil)
	if result != nil {
		t.Errorf("Sign result = %#v, want nil", result)
	}
	var signErr *UrlSignError
	if !errors.As(err, &signErr) {
		t.Fatalf("Sign error = %T %v, want *UrlSignError", err, err)
	}
	if signErr.Code != http.StatusServiceUnavailable {
		t.Errorf("error code = %d, want %d", signErr.Code, http.StatusServiceUnavailable)
	}
	if got, want := err.Error(), "Service Unavailable (503)"; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestUrlSignProviderMissingResponseValue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"platform":"linux","version":"1.0"}`)
	}))
	defer server.Close()

	provider, err := NewUrlSignProvider(server.URL, server.Client())
	if err != nil {
		t.Fatalf("NewUrlSignProvider: %v", err)
	}
	result, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil)
	if result != nil {
		t.Errorf("Sign result = %#v, want nil", result)
	}
	if err == nil || !strings.Contains(err.Error(), `missing "value"`) {
		t.Fatalf("Sign error = %v, want missing value error", err)
	}
}

func TestUrlSignProviderRejectsWrongCaseAndNullFields(t *testing.T) {
	tests := []struct {
		name     string
		response string
	}{
		{name: "missing platform", response: `{"version":"1.0","value":{"sign":"00","token":"01","extra":"02"}}`},
		{name: "missing version", response: `{"platform":"linux","value":{"sign":"00","token":"01","extra":"02"}}`},
		{name: "missing sign", response: `{"platform":"linux","version":"1.0","value":{"token":"01","extra":"02"}}`},
		{name: "missing token", response: `{"platform":"linux","version":"1.0","value":{"sign":"00","extra":"02"}}`},
		{name: "missing extra", response: `{"platform":"linux","version":"1.0","value":{"sign":"00","token":"01"}}`},
		{name: "wrong-case platform", response: `{"Platform":"linux","version":"1.0","value":{"sign":"00","token":"01","extra":"02"}}`},
		{name: "wrong-case version", response: `{"platform":"linux","Version":"1.0","value":{"sign":"00","token":"01","extra":"02"}}`},
		{name: "wrong-case value", response: `{"platform":"linux","version":"1.0","Value":{"sign":"00","token":"01","extra":"02"}}`},
		{name: "wrong-case sign", response: `{"platform":"linux","version":"1.0","value":{"Sign":"00","token":"01","extra":"02"}}`},
		{name: "wrong-case token", response: `{"platform":"linux","version":"1.0","value":{"sign":"00","Token":"01","extra":"02"}}`},
		{name: "wrong-case extra", response: `{"platform":"linux","version":"1.0","value":{"sign":"00","token":"01","Extra":"02"}}`},
		{name: "null platform", response: `{"platform":null,"version":"1.0","value":{"sign":"00","token":"01","extra":"02"}}`},
		{name: "null version", response: `{"platform":"linux","version":null,"value":{"sign":"00","token":"01","extra":"02"}}`},
		{name: "null value", response: `{"platform":"linux","version":"1.0","value":null}`},
		{name: "null sign", response: `{"platform":"linux","version":"1.0","value":{"sign":null,"token":"01","extra":"02"}}`},
		{name: "null token", response: `{"platform":"linux","version":"1.0","value":{"sign":"00","token":null,"extra":"02"}}`},
		{name: "null extra", response: `{"platform":"linux","version":"1.0","value":{"sign":"00","token":"01","extra":null}}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.response)
			}))
			defer server.Close()
			provider, err := NewUrlSignProvider(server.URL, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			result, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil)
			if err == nil || result != nil {
				t.Fatalf("Sign = %#v, %v; want nil result and decode error", result, err)
			}
		})
	}
}

func TestUrlSignProviderResponseSizeLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte{' '}, maxResponseBodySize+1))
	}))
	defer server.Close()

	provider, err := NewUrlSignProvider(server.URL, server.Client())
	if err != nil {
		t.Fatalf("NewUrlSignProvider: %v", err)
	}
	_, err = provider.Sign(context.Background(), "wtlogin.login", 1, nil)
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("Sign error = %v, want ErrResponseTooLarge", err)
	}
}

func TestUrlSignProviderGetAppInfo(t *testing.T) {
	const appInfoJSON = `{
		"Os":"Linux",
		"Kernel":"Linux",
		"VendorOs":"linux",
		"CurrentVersion":"3.2.19-39038",
		"MiscBitmap":32764,
		"PtVersion":"2.0.0",
		"SsoVersion":19,
		"PackageName":"com.tencent.qq",
		"WtLoginSdk":"nt.wtlogin.0.0.1",
		"AppId":1600001615,
		"SubAppId":537313942,
		"AppClientVersion":39038,
		"MainSigMap":169742560,
		"SubSigMap":0,
		"NTLoginType":1,
		"Ignored":"unknown key"
	}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		switch r.URL.Path {
		case "/legacy/appinfo":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, appInfoJSON)
		case "/unavailable/appinfo":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "not JSON")
		default:
			t.Errorf("path = %q, want a legacy appinfo path", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	provider, err := NewUrlSignProvider(server.URL+"/legacy", server.Client())
	if err != nil {
		t.Fatalf("NewUrlSignProvider: %v", err)
	}
	info, err := provider.GetAppInfo(context.Background())
	if err != nil {
		t.Fatalf("GetAppInfo: %v", err)
	}
	want := &common.AppInfo{
		OS:               "Linux",
		Kernel:           "Linux",
		VendorOS:         "linux",
		CurrentVersion:   "3.2.19-39038",
		MiscBitmap:       32764,
		PTVersion:        "2.0.0",
		SSOVersion:       19,
		PackageName:      "com.tencent.qq",
		WTLoginSDK:       "nt.wtlogin.0.0.1",
		AppID:            1600001615,
		SubAppID:         537313942,
		AppClientVersion: 39038,
		MainSigMap:       169742560,
		SubSigMap:        0,
		NTLoginType:      1,
	}
	if !reflect.DeepEqual(info, want) {
		t.Errorf("GetAppInfo = %#v, want %#v", info, want)
	}

	unavailable, err := NewUrlSignProvider(server.URL+"/unavailable", server.Client())
	if err != nil {
		t.Fatalf("NewUrlSignProvider: %v", err)
	}
	info, err = unavailable.GetAppInfo(context.Background())
	if err != nil {
		t.Fatalf("GetAppInfo(non-200): %v", err)
	}
	if info != nil {
		t.Errorf("GetAppInfo(non-200) = %#v, want nil", info)
	}
}
