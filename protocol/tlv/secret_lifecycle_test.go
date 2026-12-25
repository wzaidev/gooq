package tlv

import (
	"errors"
	"testing"

	"github.com/wzaidev/gooq/crypto/ecdh"
)

func TestWtLoginClearOverwritesSharedKeyAndRejectsReuse(t *testing.T) {
	login, _ := fixedWtLogin(t)
	provider := login.keyPair
	shared := login.sharedKey
	exportedSecret := provider.PackSecret()
	login.Clear()
	login.Clear()

	for i, value := range shared {
		if value != 0 {
			t.Errorf("shared key byte %d = %x after Clear", i, value)
		}
	}
	if _, err := login.Build(WtLoginPacketParams{}); !errors.Is(err, ecdh.ErrProviderCleared) {
		t.Fatalf("Build after Clear = %v", err)
	}
	if _, err := login.Parse(nil); !errors.Is(err, ecdh.ErrProviderCleared) {
		t.Fatalf("Parse after Clear = %v", err)
	}
	if _, err := provider.KeyExchange(wtLoginServerPublicKey); !errors.Is(err, ecdh.ErrProviderCleared) {
		t.Fatalf("owned provider remained usable: %v", err)
	}
	if len(exportedSecret) == 0 {
		t.Fatal("missing caller-owned pre-Clear secret copy")
	}
}

func TestKeyExchangeClearRejectsBuildAndParse(t *testing.T) {
	exchange := fixedKeyExchange(t)
	response := makeKeyExchangeResponse(t, exchange, goldenBytes(t, `0a02 1122 1202 aabb 1863`), sequence(12))
	provider := exchange.keyPair

	exchange.Clear()
	exchange.Clear()

	if _, err := exchange.Build(testKeyExchangeParams()); !errors.Is(err, ecdh.ErrProviderCleared) {
		t.Fatalf("Build after Clear = %v", err)
	}
	if _, err := exchange.Parse(response); !errors.Is(err, ecdh.ErrProviderCleared) {
		t.Fatalf("Parse after Clear = %v", err)
	}
	if _, err := provider.KeyExchange(keyExchangeServerPublic); !errors.Is(err, ecdh.ErrProviderCleared) {
		t.Fatalf("owned provider remained usable: %v", err)
	}
}
