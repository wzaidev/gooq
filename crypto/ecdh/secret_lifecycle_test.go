package ecdh

import (
	"bytes"
	"errors"
	"sync"
	"testing"
)

func TestProviderClearOverwritesScalarAndRejectsReuse(t *testing.T) {
	provider, err := FromSecret(Prime256V1, []byte{0, 0, 0, 4, 1, 2, 3, 4})
	if err != nil {
		t.Fatal(err)
	}
	peer, err := FromSecret(Prime256V1, []byte{0, 0, 0, 1, 2})
	if err != nil {
		t.Fatal(err)
	}
	peerPublic := peer.PackPublic(true)
	exported := provider.PackSecret()
	words := provider.secret.Bits()

	provider.Clear()
	provider.Clear()

	for i, word := range words {
		if word != 0 {
			t.Errorf("private scalar word %d was not overwritten", i)
		}
	}
	if provider.secret.Sign() != 0 {
		t.Fatal("private scalar was not reset")
	}
	if provider.PackSecret() != nil || provider.PackPublic(true) != nil {
		t.Fatal("cleared provider produced key material")
	}
	if _, err := provider.KeyExchange(peerPublic); !errors.Is(err, ErrProviderCleared) {
		t.Fatalf("KeyExchange after Clear = %v, want ErrProviderCleared", err)
	}
	if len(exported) == 0 || bytes.Equal(exported, make([]byte, len(exported))) {
		t.Fatal("test did not retain a caller-owned secret copy")
	}
	peer.Clear()
}

func TestProviderClearConcurrentWithKeyExchange(t *testing.T) {
	alice, err := GenerateKeyPair(Prime256V1)
	if err != nil {
		t.Fatal(err)
	}
	bob, err := GenerateKeyPair(Prime256V1)
	if err != nil {
		t.Fatal(err)
	}
	defer bob.Clear()
	public := bob.PackPublic(true)

	const iterations = 32
	var wait sync.WaitGroup
	wait.Add(2)
	go func() {
		defer wait.Done()
		for i := 0; i < iterations; i++ {
			shared, err := alice.KeyExchange(public)
			if err != nil && !errors.Is(err, ErrProviderCleared) {
				t.Errorf("KeyExchange: %v", err)
			}
			if err == nil && len(shared) != alice.def.byteSize {
				t.Errorf("shared key length = %d", len(shared))
			}
		}
	}()
	go func() {
		defer wait.Done()
		alice.Clear()
	}()
	wait.Wait()
	if _, err := alice.KeyExchange(public); !errors.Is(err, ErrProviderCleared) {
		t.Fatalf("final KeyExchange = %v", err)
	}
}
