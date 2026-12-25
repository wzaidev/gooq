//go:build purefixtures

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wzaidev/gooq/signer"
)

type synchronizedOutput struct {
	mu     sync.RWMutex
	buffer bytes.Buffer
}

func (o *synchronizedOutput) Write(payload []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buffer.Write(payload)
}

func (o *synchronizedOutput) String() string {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.buffer.String()
}

func (o *synchronizedOutput) Bytes() []byte {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return bytes.Clone(o.buffer.Bytes())
}

func TestPureHTTPServerHealthAndGracefulShutdown(t *testing.T) {
	// Reserve an ephemeral loopback port, then release it for run. No fixed or
	// production port is opened by this test.
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := probe.Addr().String()
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}

	directory := t.TempDir()
	tokenPath := filepath.Join(directory, "signer.token")
	entropyPath := filepath.Join(directory, "entropy.bin")
	if err := os.WriteFile(tokenPath, []byte(strings.Repeat("0123456789abcdef", 4)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entropyPath, make([]byte, 16), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var output synchronizedOutput
	finished := make(chan error, 1)
	go func() {
		finished <- run(ctx, options{
			backend:     backendPure,
			version:     signer.Version54395,
			tokenFile:   tokenPath,
			entropyFile: entropyPath,
			listen:      address,
		}, &output)
	}()

	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 250 * time.Millisecond}
	healthRequest := func() *http.Request {
		request, err := http.NewRequest(http.MethodGet, "http://"+address+"/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+strings.Repeat("0123456789abcdef", 4))
		return request
	}
	var health map[string]any
	deadline := time.Now().Add(3 * time.Second)
	for {
		response, err := client.Do(healthRequest())
		if err == nil {
			payload, readErr := io.ReadAll(response.Body)
			closeErr := response.Body.Close()
			if readErr != nil || closeErr != nil {
				t.Fatalf("health read/close = %v/%v", readErr, closeErr)
			}
			if response.StatusCode != http.StatusOK {
				t.Fatalf("health status = %d: %s", response.StatusCode, payload)
			}
			if err := json.Unmarshal(payload, &health); err != nil {
				t.Fatal(err)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not become healthy: %v; readiness output=%q", err, output.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if health["ready"] != true || health["signature_validity"] != "NOT_VERIFIED_WITH_QQ" || health["version"] != signer.Version54395 {
		t.Fatalf("health response = %#v", health)
	}
	var readiness map[string]any
	readinessDeadline := time.Now().Add(time.Second)
	for {
		err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &readiness)
		if err == nil {
			break
		}
		if time.Now().After(readinessDeadline) {
			t.Fatalf("readiness output = %q: %v", output.String(), err)
		}
		time.Sleep(time.Millisecond)
	}
	if readiness["event"] != "signer_ready" {
		t.Fatalf("readiness event = %#v", readiness)
	}

	cancel()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("graceful shutdown = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("graceful shutdown did not finish")
	}
	if response, err := client.Do(healthRequest()); err == nil {
		response.Body.Close()
		t.Fatalf("health remained reachable after shutdown with status %d", response.StatusCode)
	}
	if connection, err := net.DialTimeout("tcp", address, 250*time.Millisecond); err == nil {
		connection.Close()
		t.Fatal("listener accepted a new connection after shutdown")
	}
}
