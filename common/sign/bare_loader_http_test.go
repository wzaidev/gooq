package sign

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/signer"
)

func TestHTTPProvidersRejectBareLoaderScope(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprintf("legacy/status=%d", status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set(signer.BareLoaderOnlyHeader, "true")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"platform":"linux","version":"3.2.35-54395","value":{"sign":"01","token":"","extra":""}}`))
			}))
			defer server.Close()
			provider, err := NewUrlSignProvider(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			assertBareLoaderHTTPRejection(t, provider)
		})
		t.Run(fmt.Sprintf("authenticated-legacy/status=%d", status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set(signer.BareLoaderOnlyHeader, "true")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"code":0,"version":"3.2.35-54395","value":{"sign":"01","token":"","extra":""}}`))
			}))
			defer server.Close()
			provider, err := NewAuthenticatedLegacySignProvider(server.URL, pureProtocolToken, signer.Version54395, pureProtocolQUA)
			if err != nil {
				t.Fatal(err)
			}
			assertBareLoaderHTTPRejection(t, provider)
		})
		t.Run(fmt.Sprintf("lagrange/status=%d", status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set(signer.BareLoaderOnlyHeader, "true")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"code":0,"message":"ok","version":"3.2.35-54395","value":{"sec_sign":"01","sec_token":"","sec_extra":""}}`))
			}))
			defer server.Close()
			provider, err := NewLagrangeUrlSignProvider(server.URL, "", 1, "00112233445566778899aabbccddeeff", pureProtocolQUA)
			if err != nil {
				t.Fatal(err)
			}
			assertBareLoaderHTTPRejection(t, provider)
		})
	}
}

func TestBareLoaderResearchProvidersRequireScope(t *testing.T) {
	tests := []struct {
		name     string
		response string
		new      func(string) (SignProvider, error)
	}{
		{
			name:     "legacy",
			response: `{"platform":"linux","version":"3.2.35-54395","value":{"sign":"01","token":"","extra":""}}`,
			new: func(url string) (SignProvider, error) {
				return NewBareLoaderUrlSignProvider(url)
			},
		},
		{
			name:     "authenticated-legacy",
			response: `{"code":0,"version":"3.2.35-54395","value":{"sign":"01","token":"","extra":""}}`,
			new: func(url string) (SignProvider, error) {
				return NewBareLoaderAuthenticatedLegacySignProvider(url, pureProtocolToken, signer.Version54395, pureProtocolQUA)
			},
		},
		{
			name:     "lagrange",
			response: `{"code":0,"message":"ok","version":"3.2.35-54395","value":{"sec_sign":"01","sec_token":"","sec_extra":""}}`,
			new: func(url string) (SignProvider, error) {
				return NewBareLoaderLagrangeUrlSignProvider(url, "", 1, pureProtocolGUID, pureProtocolQUA)
			},
		},
	}
	for _, test := range tests {
		for _, marked := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/marked=%t", test.name, marked), func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					if marked {
						w.Header().Set(signer.BareLoaderOnlyHeader, "true")
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(test.response))
				}))
				defer server.Close()
				provider, err := test.new(server.URL)
				if err != nil {
					t.Fatal(err)
				}
				if restricted, ok := provider.(interface{ BareLoaderOnly() bool }); !ok || !restricted.BareLoaderOnly() {
					t.Fatalf("provider %T lost its real-Session restriction", provider)
				}
				result, err := provider.Sign(context.Background(), "wtlogin.trans_emp", 1, nil)
				if marked {
					if err != nil || result == nil || len(result.Sign) != 1 {
						t.Fatalf("result = %#v, error = %v; want explicit offline research success", result, err)
					}
					return
				}
				if result != nil || err == nil {
					t.Fatalf("result = %#v, error = %v; unscoped endpoint accepted", result, err)
				}
				var noUnsigned interface{ NoUnsignedFallback() bool }
				if !errors.As(err, &noUnsigned) || !noUnsigned.NoUnsignedFallback() {
					t.Fatalf("error = %T %v; missing scope must not permit unsigned fallback", err, err)
				}
			})
		}
	}
}

func TestBareLoaderResearchHTTPErrorCannotDowngradeThroughAdapter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(signer.BareLoaderOnlyHeader, "true")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	provider, err := NewBareLoaderAuthenticatedLegacySignProvider(server.URL, pureProtocolToken, signer.Version54395, pureProtocolQUA)
	if err != nil {
		t.Fatal(err)
	}
	message, err := DispatcherSigner(provider)(context.Background(), "wtlogin.trans_emp", 1, nil)
	if message != nil || err == nil {
		t.Fatalf("message = %#v, error = %v; want scoped HTTP failure", message, err)
	}
	var urlError *service.UrlSignException
	if !errors.As(err, &urlError) || urlError.Code != http.StatusServiceUnavailable || !urlError.DisableUnsignedFallback {
		t.Fatalf("error = %T %v; legacy HTTP error type or hard scope was lost", err, err)
	}
	var noUnsigned interface{ NoUnsignedFallback() bool }
	if !errors.As(err, &noUnsigned) || !noUnsigned.NoUnsignedFallback() {
		t.Fatalf("error = %T %v; adapter discarded the non-downgradable scope", err, err)
	}
}

func TestBareLoaderResearchNetworkErrorCannotDowngrade(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	provider, err := NewBareLoaderUrlSignProvider(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	server.Close()
	result, err := provider.Sign(context.Background(), "wtlogin.trans_emp", 1, nil)
	if result != nil || err == nil {
		t.Fatalf("result = %#v, error = %v; want transport failure", result, err)
	}
	var noUnsigned interface{ NoUnsignedFallback() bool }
	if !errors.As(err, &noUnsigned) || !noUnsigned.NoUnsignedFallback() {
		t.Fatalf("error = %T %v; transport failure must not permit unsigned fallback", err, err)
	}
}

func assertBareLoaderHTTPRejection(t *testing.T, provider SignProvider) {
	t.Helper()
	result, err := provider.Sign(context.Background(), "wtlogin.trans_emp", 1, nil)
	if result != nil || !errors.Is(err, ErrPureSessionUnsupported) {
		t.Fatalf("result = %#v, error = %v; want bare-loader session rejection", result, err)
	}
	var noUnsigned interface{ NoUnsignedFallback() bool }
	if !errors.As(err, &noUnsigned) || !noUnsigned.NoUnsignedFallback() {
		t.Fatalf("error = %T %v; scoped HTTP response must not permit unsigned fallback", err, err)
	}
}
