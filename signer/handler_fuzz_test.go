package signer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func FuzzSigningHTTPRequestBoundedFailClosed(f *testing.F) {
	f.Add([]byte(`{"cmd":"wtlogin.trans_emp","seq":1,"src":"0000ff"}`), false)
	f.Add([]byte(`{"cmd":"wtlogin.login\u0000ignored","seq":1,"src":""}`), false)
	f.Add([]byte(`{"cmd":"wtlogın.login","seq":1,"src":""}`), false)
	f.Add([]byte(`{"cmd":"a","seq":1,"src":""} {}`), false)
	f.Add([]byte(fmt.Sprintf(`{"command":"wtlogin.login","seq":1,"body":"00","uin":1,"guid":%q,"qua":%q}`, testGUID, testQUA)), true)
	f.Add([]byte(fmt.Sprintf(`{"command":"wtlogin.login","seq":1,"body":"00","uin":1,"guid":"00112233445566778899aabbccddeeffff","qua":%q}`, testQUA)), true)
	maximum := fmt.Sprintf(`{"cmd":%q,"seq":0,"src":%q}`, strings.Repeat("a", 256), strings.Repeat("00", MaxSourceBytes))
	f.Add([]byte(maximum), false)
	tooLarge := fmt.Sprintf(`{"cmd":"a","seq":0,"src":%q}`, strings.Repeat("00", MaxSourceBytes+1))
	f.Add([]byte(tooLarge), false)

	f.Fuzz(func(t *testing.T, payload []byte, v2 bool) {
		if len(payload) > MaxRequestBody+1 {
			payload = payload[:MaxRequestBody+1]
		}
		backend := newStubBackend()
		handler, err := NewHandler(backend, testToken)
		if err != nil {
			t.Fatal(err)
		}
		target := "http://127.0.0.1/"
		if v2 {
			target = "http://127.0.0.1/api/sign/sec-sign"
		}
		started := time.Now()
		response := serveRequest(handler, authorizedRequest(http.MethodPost, target, string(payload)))
		if elapsed := time.Since(started); elapsed > 2*time.Second {
			t.Fatalf("handler took %v for a bounded request", elapsed)
		}
		if response.Code != http.StatusOK && response.Code != http.StatusBadRequest {
			t.Fatalf("unexpected status %d for %q", response.Code, payload)
		}
		if !json.Valid(response.Body.Bytes()) || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("invalid response metadata/body: headers=%v body=%q", response.Header(), response.Body.Bytes())
		}
		calls := backend.callCount()
		if response.Code == http.StatusOK {
			if calls != 1 {
				t.Fatalf("successful request made %d backend calls", calls)
			}
			call := backend.lastCall()
			if !validCommand(call.command) || len(call.body) > MaxSourceBytes {
				t.Fatalf("backend received out-of-contract input: command=%q body=%d", call.command, len(call.body))
			}
		} else if calls != 0 {
			t.Fatalf("rejected request made %d backend calls", calls)
		}
	})
}
