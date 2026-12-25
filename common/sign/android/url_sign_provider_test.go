package android

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestUrlSignProviderExactRequests(t *testing.T) {
	type observedRequest struct {
		method      string
		uri         string
		contentType string
		body        string
	}
	requests := make(chan observedRequest, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		requests <- observedRequest{r.Method, r.URL.RequestURI(), r.Header.Get("Content-Type"), string(body)}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/root/sign":
			fmt.Fprint(w, `{"code":0,"msg":"","data":{"sign":"00ff","token":"01fe","extra":"02fd","future":{"nested":true}},"future":true}`)
		case "/root/energy":
			fmt.Fprint(w, `{"data":"aBff","future":"unknown keys are ignored"}`)
		case "/root/get_tlv553":
			fmt.Fprint(w, `{"code":0,"data":"00A1"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider, err := NewUrlSignProvider(server.URL+"/root/", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := provider.Sign(ctx, 1234567890, "wtlogin.login", []byte{0, 1, 0xab, 0xff}, "guid", 100, "9.2.20", "V1_AND_SQ_9.2.20_11650_YYB_D")
	if err != nil {
		t.Fatal(err)
	}
	assertRequest(t, <-requests, observedRequest{
		http.MethodPost, "/root/sign", "application/json",
		`{"uin":1234567890,"cmd":"wtlogin.login","buffer":"0001abff","guid":"guid","seq":100,"version":"9.2.20","qua":"V1_AND_SQ_9.2.20_11650_YYB_D"}`,
	})
	if fmt.Sprintf("%x/%x/%x", result.Sign, result.Token, result.Extra) != "00ff/01fe/02fd" {
		t.Fatalf("sign result = %x/%x/%x", result.Sign, result.Token, result.Extra)
	}

	energy, err := provider.Energy(ctx, 1234567890, "810_9<&", "guid", "6.0.0.2589", "9.2.20", "V1_AND_SQ_9.2.20_11650_YYB_D")
	if err != nil {
		t.Fatal(err)
	}
	assertRequest(t, <-requests, observedRequest{
		http.MethodPost, "/root/energy", "application/json",
		`{"uin":1234567890,"data":"810_9<&","guid":"guid","ver":"6.0.0.2589","version":"9.2.20","qua":"V1_AND_SQ_9.2.20_11650_YYB_D"}`,
	})
	if fmt.Sprintf("%x", energy) != "abff" {
		t.Fatalf("energy = %x", energy)
	}

	debug, err := provider.GetDebugXwid(ctx, 1234567890, "810_9", "guid", "9.2.20", "V1_AND_SQ_9.2.20_11650_YYB_D")
	if err != nil {
		t.Fatal(err)
	}
	assertRequest(t, <-requests, observedRequest{
		http.MethodPost, "/root/get_tlv553", "application/json",
		`{"uin":1234567890,"data":"810_9","guid":"guid","version":"9.2.20","qua":"V1_AND_SQ_9.2.20_11650_YYB_D"}`,
	})
	if fmt.Sprintf("%x", debug) != "00a1" {
		t.Fatalf("DebugXwid = %x", debug)
	}
}

func assertRequest[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("request mismatch\n got: %#v\nwant: %#v", got, want)
	}
}

func TestUrlSignProviderErrors(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		response     string
		wantCode     int
		wantMessage  string
		wantURLerror bool
	}{
		{name: "HTTP status", status: http.StatusTeapot, response: `not json`, wantCode: 418, wantMessage: "I'm a teapot", wantURLerror: true},
		{name: "service error", status: 200, response: `{"code":7,"msg":"failed"}`, wantCode: 7, wantMessage: "sign service rejected request", wantURLerror: true},
		{name: "default error message", status: 200, response: `{"code":7}`, wantCode: 7, wantMessage: "sign service rejected request", wantURLerror: true},
		{name: "wrong-case code uses default", status: 200, response: `{"Code":7,"msg":"failed"}`, wantCode: 0, wantMessage: "sign service rejected request", wantURLerror: true},
		{name: "wrong-case message uses default", status: 200, response: `{"code":7,"Msg":"failed"}`, wantCode: 7, wantMessage: "sign service rejected request", wantURLerror: true},
		{name: "null code", status: 200, response: `{"code":null,"data":"aa"}`},
		{name: "overflowing code", status: 200, response: `{"code":2147483648,"data":"aa"}`},
		{name: "null message", status: 200, response: `{"code":7,"msg":null}`},
		{name: "wrong-case data", status: 200, response: `{"code":0,"Data":"aa"}`, wantCode: 0, wantMessage: "sign service rejected request", wantURLerror: true},
		{name: "null data", status: 200, response: `{"code":0,"msg":"missing","data":null}`, wantCode: 0, wantMessage: "sign service rejected request", wantURLerror: true},
		{name: "success without data", status: 200, response: `{"code":0,"msg":"missing"}`, wantCode: 0, wantMessage: "sign service rejected request", wantURLerror: true},
		{name: "invalid hex", status: 200, response: `{"code":0,"data":"xyz"}`},
		{name: "malformed JSON", status: 200, response: `{"code":`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				fmt.Fprint(w, test.response)
			}))
			defer server.Close()
			provider, err := NewUrlSignProvider(server.URL, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			_, err = provider.Energy(context.Background(), 1, "", "", "", "", "")
			if err == nil {
				t.Fatal("expected error")
			}
			var urlError *UrlSignError
			if errors.As(err, &urlError) != test.wantURLerror {
				t.Fatalf("error type = %T (%v)", err, err)
			}
			if test.wantURLerror && (urlError.Code != test.wantCode || urlError.Message != test.wantMessage) {
				t.Fatalf("UrlSignError = %#v", urlError)
			}
		})
	}
}

func TestUrlSignProviderSignResponseValidation(t *testing.T) {
	for _, response := range []string{
		`{"code":0,"data":{"token":"","extra":""}}`,
		`{"code":0,"data":{"sign":"","extra":""}}`,
		`{"code":0,"data":{"sign":"","token":""}}`,
		`{"code":0,"data":{"sign":"00","token":"not hex","extra":""}}`,
		`{"code":1,"msg":"bad","data":{"sign":"","token":"","extra":""}}`,
		`{"code":0,"Data":{"sign":"00","token":"01","extra":"02"}}`,
		`{"code":0,"data":{"Sign":"00","token":"01","extra":"02"}}`,
		`{"code":0,"data":{"sign":"00","Token":"01","extra":"02"}}`,
		`{"code":0,"data":{"sign":"00","token":"01","Extra":"02"}}`,
		`{"code":null,"data":{"sign":"00","token":"01","extra":"02"}}`,
		`{"code":1,"msg":null,"data":{"sign":"00","token":"01","extra":"02"}}`,
		`{"code":0,"data":null}`,
		`{"code":0,"data":{"sign":null,"token":"01","extra":"02"}}`,
		`{"code":0,"data":{"sign":"00","token":null,"extra":"02"}}`,
		`{"code":0,"data":{"sign":"00","token":"01","extra":null}}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, response)
		}))
		provider, err := NewUrlSignProvider(server.URL, server.Client())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := provider.Sign(context.Background(), 1, "", nil, "", 0, "", ""); err == nil {
			t.Errorf("response %s did not fail", response)
		}
		server.Close()
	}
}

func TestUrlSignProviderRedirectIsNotFollowed(t *testing.T) {
	var destinationHits atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		destinationHits.Add(1)
	}))
	defer destination.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", destination.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	provider, err := NewUrlSignProvider(redirect.URL, redirect.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Sign(context.Background(), 1, "cmd", nil, strings.Repeat("01", 16), 1, "version", "qua")
	if !errors.Is(err, ErrRedirect) || destinationHits.Load() != 0 {
		t.Fatalf("Sign error = %v, destination requests = %d; want redirect error and zero", err, destinationHits.Load())
	}
}

func TestUrlSignProviderResponseLimitAndConstructorValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, strings.Repeat(" ", maxResponseBodySize+1))
	}))
	defer server.Close()
	provider, err := NewUrlSignProvider(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Energy(context.Background(), 1, "", "", "", "", "")
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("large response error = %v", err)
	}
	for _, rawURL := range []string{"", "/relative", "ftp://example.com", "://bad"} {
		if _, err := NewUrlSignProvider(rawURL); err == nil {
			t.Errorf("URL %q was accepted", rawURL)
		}
	}
	if _, err := NewUrlSignProvider(server.URL, server.Client(), server.Client()); err == nil {
		t.Fatal("multiple HTTP clients were accepted")
	}
}
