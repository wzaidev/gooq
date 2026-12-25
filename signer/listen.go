package signer

import (
	"context"
	"errors"
	"net"
)

const (
	// DefaultListenAddress never exposes the signer beyond the local host.
	DefaultListenAddress = "127.0.0.1:8080"
)

// ValidateListenAddress rejects hostnames, wildcard addresses, and
// non-loopback addresses rather than resolving or exposing them accidentally.
func ValidateListenAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port == "" {
		return errors.New("signer: listen address must be a literal loopback IP and port")
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("signer: listen address must be a literal loopback IP")
	}
	return nil
}

// Listen opens a TCP listener only on a literal loopback IP.
func Listen(ctx context.Context, address string) (net.Listener, error) {
	if err := ValidateListenAddress(address); err != nil {
		return nil, err
	}
	var config net.ListenConfig
	listener, err := config.Listen(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	return listener, nil
}
