package sign

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/signer"
	"github.com/wzaidev/gooq/wire"
)

func newPureProviderObserved(t *testing.T) *PureSignProvider {
	t.Helper()
	counter := pureProtocolHex(t, pureProtocolObservedCHex)
	backend, err := signer.OpenPureWithClock(
		signer.Version54395,
		bytes.NewReader(pureProtocolHex(t, pureProtocolEntropyHex)),
		func() (time.Time, error) {
			return time.Unix(1700000000, int64(binary.BigEndian.Uint32(counter))*1000), nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := newPureSignProviderWithBackend(backend, pureProtocolQUA)
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func TestPureProviderNativeObservedKATAndResultIsolation(t *testing.T) {
	provider := newPureProviderObserved(t)
	body := []byte{1, 2, 3, 4}
	original := bytes.Clone(body)
	result, err := provider.Sign(context.Background(), "wtlogin.trans_emp", -123, body)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.Sign, pureProtocolHex(t, pureProtocolNativeSignatureHex); !bytes.Equal(got, want) {
		t.Fatalf("signature = %x, want %x", got, want)
	}
	if len(result.Token) != 0 || len(result.Extra) != 0 || !bytes.Equal(body, original) {
		t.Fatalf("token/extra/body changed: token=%x extra=%x body=%x", result.Token, result.Extra, body)
	}
	result.Sign[0] ^= 0xff
	second, err := provider.Sign(context.Background(), "wtlogin.trans_emp", -123, body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(second.Sign, pureProtocolHex(t, pureProtocolNativeSignatureHex)) {
		t.Fatal("returned signature aliases prior result")
	}
	if provider.Version() != signer.Version54395 || provider.ModuleSHA256() != "dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328" {
		t.Fatalf("unexpected profile metadata: %q %q", provider.Version(), provider.ModuleSHA256())
	}
	if !provider.BareLoaderOnly() || provider.TokenExtraMode() != "bare-loader-empty" {
		t.Fatalf("unexpected pure session capabilities: %v %q", provider.BareLoaderOnly(), provider.TokenExtraMode())
	}
}

func TestPureProviderWhitelistInvalidInputAndCancellation(t *testing.T) {
	provider := newPureProviderObserved(t)
	result, err := provider.Sign(context.Background(), "local.synthetic", 1, nil)
	if err != nil || result != nil {
		t.Fatalf("whitelist miss = %+v, %v", result, err)
	}
	if _, err := provider.Sign(context.Background(), "bad\x00cmd", 1, nil); err == nil {
		t.Fatal("NUL command accepted")
	}
	if _, err := provider.Sign(context.Background(), "wtlogin.trans_emp", 1, make([]byte, maxSignRequestBodySize+1)); err == nil {
		t.Fatal("oversize body accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := provider.Sign(ctx, "wtlogin.login", 1, nil); !errors.Is(err, signer.ErrSignatureUnavailable) {
		t.Fatalf("canceled signing error = %v", err)
	}
}

func TestPureProviderRejectsMismatchedQUA(t *testing.T) {
	counter := pureProtocolHex(t, pureProtocolObservedCHex)
	backend, err := signer.OpenPureWithClock(signer.Version54395, bytes.NewReader(pureProtocolHex(t, pureProtocolEntropyHex)), func() (time.Time, error) {
		return time.Unix(1700000000, int64(binary.BigEndian.Uint32(counter))*1000), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, qua := range []string{"", "bad", " V1_LNX_NQ_3.2.35_54395_GW_B", "V1_MAC_NQ_3.2.35_54395_GW_B", "V1_LNX_NQ_3.2.19_39038_GW_B"} {
		if _, err := newPureSignProviderWithBackend(backend, qua); err == nil {
			t.Errorf("QUA %q accepted", qua)
		}
	}
}

func TestPureProviderDispatcherPreservesSecureInfo(t *testing.T) {
	provider := newPureProviderObserved(t)
	message, err := DispatcherSigner(provider)(context.Background(), "wtlogin.trans_emp", 1, []byte{1, 2, 3, 4})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := wire.Marshal(system.SecureInfo, message)
	if err != nil {
		t.Fatal(err)
	}
	expected := append([]byte{0x0a, 0x30}, pureProtocolHex(t, pureProtocolNativeSignatureHex)...)
	expected = append(expected, 0x12, 0x00, 0x1a, 0x00)
	if !bytes.Equal(encoded, expected) {
		t.Fatalf("secureInfo = %x, want %x", encoded, expected)
	}
}

type pureProviderBackendStub struct {
	signature signer.Signature
	err       error
}

func (s *pureProviderBackendStub) Sign(string, int32, []byte) (signer.Signature, error) {
	return s.signature, s.err
}

func (s *pureProviderBackendStub) Version() string      { return signer.Version54395 }
func (s *pureProviderBackendStub) ModuleSHA256() string { return "stub" }

func TestPureProviderEmptySignatureCannotDowngrade(t *testing.T) {
	provider, err := newPureSignProviderWithBackend(&pureProviderBackendStub{}, pureProtocolQUA)
	if err != nil {
		t.Fatal(err)
	}
	result, err := provider.Sign(context.Background(), "wtlogin.trans_emp", 1, nil)
	if result != nil || !errors.Is(err, ErrEmptySignature) {
		t.Fatalf("result = %#v, error = %v; want empty-signature rejection", result, err)
	}
	var noUnsigned interface{ NoUnsignedFallback() bool }
	if !errors.As(err, &noUnsigned) || !noUnsigned.NoUnsignedFallback() {
		t.Fatalf("error = %T %v; empty signature must not permit unsigned fallback", err, err)
	}
}

func TestNewPureSignProviderEnvironmentGate(t *testing.T) {
	provider, err := NewPureSignProvider(signer.Version54395, pureProtocolQUA)
	if runtime.GOOS != "linux" {
		if provider != nil || !errors.Is(err, signer.ErrUnsupportedPureEnvironment) {
			t.Fatalf("provider = %T, error = %v; want guarded platform rejection", provider, err)
		}
		return
	}
	if err != nil {
		if errors.Is(err, signer.ErrUnsupportedPureEnvironment) {
			t.Skipf("host has a known unsupported environment modifier: %v", err)
		}
		t.Fatal(err)
	}
	if provider.Version() != signer.Version54395 {
		t.Fatalf("provider version = %q", provider.Version())
	}
}
