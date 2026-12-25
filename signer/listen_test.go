package signer

import (
	"context"
	"net"
	"testing"
)

func TestListenIsLoopbackOnly(t *testing.T) {
	if DefaultListenAddress != "127.0.0.1:8080" {
		t.Fatalf("default listen address = %q", DefaultListenAddress)
	}
	for _, address := range []string{"0.0.0.0:8080", "[::]:8080", ":8080", "localhost:8080", "192.0.2.1:8080", "127.0.0.1"} {
		if err := ValidateListenAddress(address); err == nil {
			t.Errorf("ValidateListenAddress(%q) unexpectedly succeeded", address)
		}
	}
	listener, err := Listen(context.Background(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	host, _, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		t.Fatalf("listener is not loopback: %s", listener.Addr())
	}
}
