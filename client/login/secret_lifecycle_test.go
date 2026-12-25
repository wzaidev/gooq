package login

import (
	"bytes"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/crypto/ecdh"
	"github.com/wzaidev/gooq/protocol/tlv"
)

func TestClearKeyMaterialRejectsEveryProductionLoginCodec(t *testing.T) {
	session := testSession(t)
	if err := session.UpdateCredentials([]byte{1}, []byte{2}, []byte{3}, bytes.Repeat([]byte{4}, 16)); err != nil {
		t.Fatal(err)
	}
	services, err := NewServices(nil, common.AppInfoLinux46494, session)
	if err != nil {
		t.Fatal(err)
	}
	client := &Client{Session: session, operations: services}
	client.ClearKeyMaterial()

	for name, codec := range map[string]*tlv.WtLogin{
		"fetch QR": services.fetchQRCode.Codec,
		"query QR": services.queryQRCode.Codec,
		"PC login": services.pcLogin.Codec,
	} {
		if _, err := codec.Build(tlv.WtLoginPacketParams{}); !errors.Is(err, ecdh.ErrProviderCleared) {
			t.Errorf("%s codec remained usable: %v", name, err)
		}
	}
	if _, err := services.keyExchange.Codec.Build(tlv.KeyExchangeParams{}); !errors.Is(err, ecdh.ErrProviderCleared) {
		t.Fatalf("key-exchange codec remained usable: %v", err)
	}
	if len(client.Session.A2) == 0 {
		t.Fatal("ClearKeyMaterial unexpectedly erased persistent credentials")
	}
}

func TestClearSessionCallbackRunsAfterOwnedArraysAreCleared(t *testing.T) {
	session := testSession(t)
	if err := session.UpdateCredentials([]byte{1}, []byte{2}, []byte{3}, bytes.Repeat([]byte{4}, 16)); err != nil {
		t.Fatal(err)
	}
	oldA2 := session.A2
	called := false
	client := &Client{
		Session: session,
		onSessionCleared: func() {
			called = true
			if len(session.A2) != 0 || !bytes.Equal(session.D2Key, make([]byte, 16)) {
				t.Error("callback ran before credentials were cleared")
			}
			for _, value := range oldA2 {
				if value != 0 {
					t.Error("callback observed retained bytes in the old A2 array")
				}
			}
		},
	}
	client.clearSession()
	if !called {
		t.Fatal("session-clear callback was not called")
	}
}
