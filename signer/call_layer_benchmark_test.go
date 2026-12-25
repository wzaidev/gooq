package signer

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// benchmarkBackend removes native computation and allocation noise so these
// benchmarks measure only the authenticated HTTP/JSON/hex call layer. They are
// not native throughput, latency, security or QQ acceptance evidence.
type benchmarkBackend struct{}

var (
	benchmarkSignature = bytes.Repeat([]byte{0xa5}, 48)
	benchmarkExtra     = []byte{0x10, 0x20}
	benchmarkModule    = strings.Repeat("a", 64)
)

func (benchmarkBackend) Sign(_ string, _ int32, _ []byte) (Signature, error) {
	return Signature{Sign: benchmarkSignature, Token: nil, Extra: benchmarkExtra}, nil
}

func (benchmarkBackend) Version() string      { return DefaultVersion }
func (benchmarkBackend) ModuleSHA256() string { return benchmarkModule }

var benchmarkSink int

func benchmarkHandlerRequest(b *testing.B, handler http.Handler, target, body string) {
	b.Helper()
	payload := []byte(body)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		request := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(payload))
		request.Header.Set("Authorization", "Bearer "+testToken)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			b.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		benchmarkSink = response.Body.Len()
	}
}

func BenchmarkSignerCallLayerLegacy(b *testing.B) {
	handler, err := NewHandler(benchmarkBackend{}, testToken)
	if err != nil {
		b.Fatal(err)
	}
	body := fmt.Sprintf(`{"cmd":"wtlogin.trans_emp","seq":-123,"src":"%s"}`, strings.Repeat("ab", 256))
	benchmarkHandlerRequest(b, handler, "http://127.0.0.1/", body)
}

func BenchmarkSignerCallLayerLagrangeV2(b *testing.B) {
	handler, err := NewHandler(benchmarkBackend{}, testToken)
	if err != nil {
		b.Fatal(err)
	}
	body := fmt.Sprintf(`{"command":"wtlogin.login","seq":123,"body":"%s","uin":10001,"guid":%q,"qua":%q}`, strings.Repeat("ab", 256), testGUID, testQUA)
	benchmarkHandlerRequest(b, handler, "http://127.0.0.1/api/sign/sec-sign", body)
}

func BenchmarkSignerCallLayerLegacySmallBody(b *testing.B) {
	handler, err := NewHandler(benchmarkBackend{}, testToken)
	if err != nil {
		b.Fatal(err)
	}
	benchmarkHandlerRequest(b, handler, "http://127.0.0.1/", `{"cmd":"wtlogin.trans_emp","seq":1,"src":"01020304"}`)
}

// BenchmarkSignerCallLayerRejected request measures the fail-closed path and
// ensures malformed/unauthenticated calls do not reach the backend.
func BenchmarkSignerCallLayerRejected(b *testing.B) {
	backend := &benchmarkCountBackend{}
	handler, err := NewHandler(backend, testToken)
	if err != nil {
		b.Fatal(err)
	}
	payload := []byte(`{"cmd":"wtlogin.trans_emp","seq":1,"src":"zz"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/", bytes.NewReader(payload))
		request.Header.Set("Authorization", "Bearer "+testToken)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			b.Fatalf("status=%d", response.Code)
		}
	}
	b.StopTimer()
	if backend.calls != 0 {
		b.Fatalf("rejected request reached backend %d times", backend.calls)
	}
}

type benchmarkCountBackend struct{ calls int }

func (b *benchmarkCountBackend) Sign(_ string, _ int32, _ []byte) (Signature, error) {
	b.calls++
	return Signature{Sign: benchmarkSignature}, nil
}
func (*benchmarkCountBackend) Version() string      { return DefaultVersion }
func (*benchmarkCountBackend) ModuleSHA256() string { return benchmarkModule }
func (*benchmarkCountBackend) SignContext(context.Context, string, int32, []byte) (Signature, error) {
	panic("benchmark rejected path must not call SignContext")
}
