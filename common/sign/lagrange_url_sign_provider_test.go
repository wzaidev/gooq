package sign

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

const testLinuxQUA = "V1_LNX_NQ_3.2.19_39038_GW_B"
const testMacQUA = "V1_MAC_NQ_7.0.1_52892_GW_B"
const testGUID = "0123456789abcdef0123456789abcdef"

func TestLagrangeUrlSignProviderRequestAndSuccess(t *testing.T) {
	const wantBody = `{"command":"MessageSvc.PbSendMsg","seq":123,"body":"00abff","uin":123456789,"guid":"0123456789abcdef0123456789abcdef","qua":"V1_LNX_NQ_3.2.19_39038_GW_B"}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if got, want := r.URL.RequestURI(), "/root/api/sign/sec-sign?existing=1"; got != want {
			t.Errorf("request URI = %q, want %q", got, want)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q, want %q", got, "Bearer test-token")
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		if got := string(body); got != wantBody {
			t.Errorf("body = %q, want %q", got, wantBody)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"code":0,"message":"ok","ignored":true,"value":{"sec_sign":"00aAff","sec_token":"10","sec_extra":"ffee"}}`)
	}))
	defer server.Close()

	provider, err := NewLagrangeUrlSignProvider(
		server.URL+"/root/?existing=1",
		"test-token",
		123456789,
		testGUID,
		testLinuxQUA,
		server.Client(),
	)
	if err != nil {
		t.Fatalf("NewLagrangeUrlSignProvider: %v", err)
	}
	result, err := provider.Sign(context.Background(), "MessageSvc.PbSendMsg", 123, []byte{0x00, 0xab, 0xff})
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

func TestLagrangeUrlSignProviderServiceErrors(t *testing.T) {
	tests := []struct {
		name      string
		response  string
		wantCode  int
		wantError string
	}{
		{
			name:      "nonzero code",
			response:  `{"code":123,"message":"private-response"}`,
			wantCode:  123,
			wantError: "sign service rejected request (123)",
		},
		{
			name:      "null nullable message",
			response:  `{"code":123,"message":null}`,
			wantCode:  123,
			wantError: "sign service rejected request (123)",
		},
		{
			name:      "wrong-case code uses default",
			response:  `{"Code":123,"message":"private-response"}`,
			wantCode:  0,
			wantError: "sign service returned no signature (0)",
		},
		{
			name:      "wrong-case message uses default",
			response:  `{"code":123,"Message":"private-response"}`,
			wantCode:  123,
			wantError: "sign service rejected request (123)",
		},
		{
			name:      "missing value",
			response:  `{"code":0,"message":"private-response"}`,
			wantCode:  0,
			wantError: "sign service returned no signature (0)",
		},
		{
			name:      "null value and missing code and message",
			response:  `{"value":null}`,
			wantCode:  0,
			wantError: "sign service returned no signature (0)",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.response)
			}))
			defer server.Close()

			provider, err := NewLagrangeUrlSignProvider(server.URL, "token", 1, testGUID, testLinuxQUA, server.Client())
			if err != nil {
				t.Fatalf("NewLagrangeUrlSignProvider: %v", err)
			}
			result, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil)
			if result != nil {
				t.Errorf("Sign result = %#v, want nil", result)
			}
			var signErr *UrlSignError
			if !errors.As(err, &signErr) {
				t.Fatalf("Sign error = %T %v, want *UrlSignError", err, err)
			}
			if signErr.Code != test.wantCode || signErr.Message == "private-response" {
				t.Errorf("UrlSignError = %#v, want code %d without response details", signErr, test.wantCode)
			}
			if err.Error() != test.wantError || strings.Contains(err.Error(), "private-response") {
				t.Errorf("error = %q, want %q without sensitive response data", err, test.wantError)
			}
		})
	}
}

func TestLagrangeUrlSignProviderMissingSecValue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"code":0,"value":{"sec_token":"10","sec_extra":"ff"}}`)
	}))
	defer server.Close()

	provider, err := NewLagrangeUrlSignProvider(server.URL, "token", 1, testGUID, testLinuxQUA, server.Client())
	if err != nil {
		t.Fatalf("NewLagrangeUrlSignProvider: %v", err)
	}
	result, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil)
	if result != nil {
		t.Errorf("Sign result = %#v, want nil", result)
	}
	if err == nil || !strings.Contains(err.Error(), `missing "sec_sign"`) {
		t.Fatalf("Sign error = %v, want missing sec_sign error", err)
	}
}

func TestLagrangeUrlSignProviderRejectsWrongCaseAndNullFields(t *testing.T) {
	tests := []struct {
		name     string
		response string
	}{
		{name: "missing token", response: `{"code":0,"value":{"sec_sign":"00","sec_extra":"02"}}`},
		{name: "missing extra", response: `{"code":0,"value":{"sec_sign":"00","sec_token":"01"}}`},
		{name: "wrong-case value", response: `{"code":0,"Value":{"sec_sign":"00","sec_token":"01","sec_extra":"02"}}`},
		{name: "wrong-case sign", response: `{"code":0,"value":{"SEC_SIGN":"00","sec_token":"01","sec_extra":"02"}}`},
		{name: "wrong-case token", response: `{"code":0,"value":{"sec_sign":"00","SEC_TOKEN":"01","sec_extra":"02"}}`},
		{name: "wrong-case extra", response: `{"code":0,"value":{"sec_sign":"00","sec_token":"01","SEC_EXTRA":"02"}}`},
		{name: "null code", response: `{"code":null,"value":{"sec_sign":"00","sec_token":"01","sec_extra":"02"}}`},
		{name: "overflowing code", response: `{"code":2147483648,"value":{"sec_sign":"00","sec_token":"01","sec_extra":"02"}}`},
		{name: "null sign", response: `{"code":0,"value":{"sec_sign":null,"sec_token":"01","sec_extra":"02"}}`},
		{name: "null token", response: `{"code":0,"value":{"sec_sign":"00","sec_token":null,"sec_extra":"02"}}`},
		{name: "null extra", response: `{"code":0,"value":{"sec_sign":"00","sec_token":"01","sec_extra":null}}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.response)
			}))
			defer server.Close()
			provider, err := NewLagrangeUrlSignProvider(server.URL, "token", 1, testGUID, testLinuxQUA, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			result, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil)
			if err == nil || result != nil {
				t.Fatalf("Sign = %#v, %v; want nil result and error", result, err)
			}
		})
	}
}

func TestLagrangeUrlSignProviderAcceptsDefaultsAndUnknownKeys(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ignored":{"future":true},"value":{"sec_sign":"00aAff","sec_token":"10","sec_extra":"ffee","ignored":[1,2,3]}}`)
	}))
	defer server.Close()
	provider, err := NewLagrangeUrlSignProvider(server.URL, "token", 1, testGUID, testLinuxQUA, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	result, err := provider.Sign(context.Background(), "wtlogin.login", 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := &SignResult{Sign: []byte{0x00, 0xaa, 0xff}, Token: []byte{0x10}, Extra: []byte{0xff, 0xee}}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("Sign result = %#v, want %#v", result, want)
	}
}

func TestLagrangeUrlSignProviderWhitelistBranches(t *testing.T) {
	tests := []struct {
		name        string
		qua         string
		cmd         string
		wantRequest bool
	}{
		{
			name:        "Linux rejects Mac-only command",
			qua:         testLinuxQUA,
			cmd:         "AvatarInfoSvr.QQHeadUrlReq",
			wantRequest: false,
		},
		{
			name:        "Mac accepts Mac-only command",
			qua:         testMacQUA,
			cmd:         "AvatarInfoSvr.QQHeadUrlReq",
			wantRequest: true,
		},
		{
			name:        "Mac rejects unlisted command",
			qua:         testMacQUA,
			cmd:         "not.whitelisted",
			wantRequest: false,
		},
		{
			name:        "non-PC QUA does not filter",
			qua:         "V1_OTHER_NQ_1.0.0_1_GW_B",
			cmd:         "not.whitelisted",
			wantRequest: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				_, _ = io.WriteString(w, `{"code":0,"value":{"sec_sign":"aa","sec_token":"","sec_extra":""}}`)
			}))
			defer server.Close()

			provider, err := NewLagrangeUrlSignProvider(server.URL, "token", 1, testGUID, test.qua, server.Client())
			if err != nil {
				t.Fatalf("NewLagrangeUrlSignProvider: %v", err)
			}
			result, err := provider.Sign(context.Background(), test.cmd, 1, nil)
			if err != nil {
				t.Fatalf("Sign: %v", err)
			}
			if got := requests.Load() == 1; got != test.wantRequest {
				t.Errorf("request made = %t, want %t (count %d)", got, test.wantRequest, requests.Load())
			}
			if got := result != nil; got != test.wantRequest {
				t.Errorf("result non-nil = %t, want %t", got, test.wantRequest)
			}
		})
	}
}
