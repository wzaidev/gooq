package flash

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOfficialShareURLValidation(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
	}{
		{"K0sEqhYria", "https://qfile.qq.com/q/K0sEqhYria"},
		{"HTTPS://QFILE.QQ.COM:443/q/K0sEqhYria?from=copy#copied", "https://qfile.qq.com/q/K0sEqhYria"},
		{"code with space", ""},
		{"https://qfile.qq.com/q/%2F%2F127.0.0.1%2Fprivate", ""},
		{"http://qfile.qq.com/q/code", ""},
		{"https://qfile.qq.com.evil.example/q/code", ""},
		{"https://user@qfile.qq.com/q/code", ""},
		{"https://qfile.qq.com:444/q/code", ""},
		{"https://qfile.qq.com/not-a-share/code", ""},
		{"https://qfile.qq.com./q/code", ""},
		{"//127.0.0.1/private", ""},
	} {
		got, err := OfficialShareURL(test.input)
		if test.want == "" {
			if err == nil {
				t.Errorf("OfficialShareURL(%q) = %q, expected rejection", test.input, got)
			}
		} else if err != nil || got != test.want {
			t.Errorf("OfficialShareURL(%q) = %q, %v; want %q", test.input, got, err, test.want)
		}
	}
}

func TestGetFilesetIDByCode(t *testing.T) {
	const filesetID = "8e40afa1-829d-498b-852f-092394ddb31f"
	var requests atomic.Int32
	client := &Client{HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests.Add(1)
		if request.URL.String() != "https://qfile.qq.com/q/K0sEqhYria" {
			t.Errorf("URL = %q", request.URL)
		}
		html := `<script>window.__DATA__={\"fileset_id\":\"` + filesetID + `\"}</script>`
		return &http.Response{
			StatusCode: 200, Status: "200 OK", Body: io.NopCloser(strings.NewReader(html)),
			Header: make(http.Header), Request: request, ContentLength: int64(len(html)),
		}, nil
	})}}
	id, err := client.GetFilesetIDByCode(context.Background(), "K0sEqhYria")
	if err != nil || id != filesetID || requests.Load() != 1 {
		t.Fatalf("id=%q err=%v requests=%d", id, err, requests.Load())
	}
}

func TestSharePageRejectsRedirectAndOversize(t *testing.T) {
	t.Run("redirect", func(t *testing.T) {
		client := &Client{HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: 302, Status: "302 Found", Body: io.NopCloser(strings.NewReader("")),
				Header: http.Header{"Location": []string{"http://127.0.0.1/private"}}, Request: request,
			}, nil
		})}}
		_, err := client.GetFilesetIDByCode(context.Background(), "code")
		if err == nil || !strings.Contains(err.Error(), "redirect") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("oversize stream", func(t *testing.T) {
		client := &Client{HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: 200, Status: "200 OK", Body: io.NopCloser(strings.NewReader(strings.Repeat("x", maxSharePageSize+1))),
				Header: make(http.Header), Request: request, ContentLength: -1,
			}, nil
		})}}
		_, err := client.GetFilesetIDByCode(context.Background(), "code")
		if err == nil || !strings.Contains(err.Error(), "too large") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestSharePageTimeout(t *testing.T) {
	client := &Client{ShareTimeout: 20 * time.Millisecond, HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	})}}
	_, err := client.GetFilesetIDByCode(context.Background(), "code")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}
}
