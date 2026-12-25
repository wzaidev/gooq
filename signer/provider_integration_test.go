package signer_test

import (
	"bytes"
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	clientsign "github.com/wzaidev/gooq/common/sign"
	"github.com/wzaidev/gooq/signer"
)

type providerStub struct {
	mu      sync.Mutex
	command string
	seq     int32
	body    []byte
}

func (b *providerStub) Sign(command string, sequence int32, body []byte) (signer.Signature, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.command, b.seq, b.body = command, sequence, append([]byte(nil), body...)
	return signer.Signature{Sign: []byte{0x00, 0xaa, 0xff}, Token: []byte{0x10}, Extra: []byte{0xfe, 0xed}}, nil
}

func (b *providerStub) Version() string      { return signer.DefaultVersion }
func (b *providerStub) ModuleSHA256() string { return strings.Repeat("a", 64) }

func TestAuthenticatedLegacyProviderAgainstRealHandler(t *testing.T) {
	backend := &providerStub{}
	handler, err := signer.NewHandler(backend, testProviderToken)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	provider, err := clientsign.NewAuthenticatedLegacySignProvider(
		server.URL+"/", testProviderToken, signer.DefaultVersion, "V1_LNX_NQ_3.2.19_39038_GW_B",
	)
	if err != nil {
		t.Fatal(err)
	}
	packet := []byte{0x00, 0x01, 0xf0, 0xff}
	result, err := provider.Sign(context.Background(), "wtlogin.login", -123, packet)
	if err != nil {
		t.Fatalf("legacy provider: %v", err)
	}
	assertProviderResult(t, result)
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if backend.command != "wtlogin.login" || backend.seq != -123 || !bytes.Equal(backend.body, packet) {
		t.Fatalf("backend received %q %d %x", backend.command, backend.seq, backend.body)
	}
}

func TestLagrangeV2ProviderAgainstRealHandler(t *testing.T) {
	backend := &providerStub{}
	handler, err := signer.NewHandler(backend, testProviderToken)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	provider, err := clientsign.NewLagrangeUrlSignProvider(
		server.URL, testProviderToken, 10001, "00112233445566778899aabbccddeeff", "V1_LNX_NQ_3.2.19_39038_GW_B",
	)
	if err != nil {
		t.Fatal(err)
	}
	packet := []byte{0xde, 0xad, 0xbe, 0xef}
	result, err := provider.Sign(context.Background(), "MessageSvc.PbSendMsg", 456, packet)
	if err != nil {
		t.Fatalf("Lagrange V2 provider: %v", err)
	}
	assertProviderResult(t, result)
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if backend.command != "MessageSvc.PbSendMsg" || backend.seq != 456 || !bytes.Equal(backend.body, packet) {
		t.Fatalf("backend received %q %d %x", backend.command, backend.seq, backend.body)
	}
}

var testProviderToken = strings.Repeat("0123456789abcdef", 4)

func assertProviderResult(t *testing.T, result *clientsign.SignResult) {
	t.Helper()
	if result == nil {
		t.Fatal("provider returned no result")
	}
	if !bytes.Equal(result.Sign, []byte{0x00, 0xaa, 0xff}) || !bytes.Equal(result.Token, []byte{0x10}) || !bytes.Equal(result.Extra, []byte{0xfe, 0xed}) {
		t.Fatalf("provider result = sign %x token %x extra %x", result.Sign, result.Token, result.Extra)
	}
}
