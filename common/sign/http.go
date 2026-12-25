package sign

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxResponseBodySize                    = 1 << 20 // upstream providers: 1 MiB
	maxAuthenticatedLegacyResponseBodySize = 64 << 10
	// DefaultSignProviderTimeout bounds connection, headers and response body
	// when a caller does not supply an HTTP client timeout.
	DefaultSignProviderTimeout = 5 * time.Second
)

var (
	// ErrResponseTooLarge indicates that a sign endpoint exceeded its bound.
	ErrResponseTooLarge = errors.New("sign: response body exceeds the allowed limit")
	// ErrEmptySignature indicates that a provider returned no signature bytes.
	ErrEmptySignature = errors.New("sign: provider returned an empty signature")
	// ErrVersionMismatch indicates a response for a different protocol build.
	ErrVersionMismatch = errors.New("sign: provider protocol version does not match")
	// ErrRedirect indicates a redirect, which is never followed for signing.
	ErrRedirect = errors.New("sign: provider redirects are not allowed")
	// ErrNetwork indicates a transport failure without exposing URLs or secrets.
	ErrNetwork = errors.New("sign: provider request failed")
)

func httpClient(clients []*http.Client) (*http.Client, error) {
	if len(clients) > 1 {
		return nil, errors.New("sign: at most one HTTP client may be supplied")
	}
	base := http.DefaultClient
	if len(clients) == 1 && clients[0] != nil {
		base = clients[0]
	}
	client := *base
	if client.Timeout == 0 {
		client.Timeout = DefaultSignProviderTimeout
	}
	// ErrUseLastResponse returns the redirect response without another request,
	// allowing the provider to reject it without forwarding packets or tokens.
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	if client.Transport == nil {
		client.Transport = http.DefaultTransport
	}
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport = transport.Clone()
		transport.TLSClientConfig = cloneTLSConfig(transport.TLSClientConfig)
		transport.TLSClientConfig.MinVersion = tls.VersionTLS12
		client.Transport = transport
	}
	return &client, nil
}

func cloneTLSConfig(config *tls.Config) *tls.Config {
	if config == nil {
		return &tls.Config{}
	}
	return config.Clone()
}

func parseSignURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, errors.New("sign: invalid provider URL")
	}
	if u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("sign: URL must be an absolute HTTP or HTTPS URL without userinfo or a fragment")
	}
	if u.Scheme == "http" && !isLoopbackHostname(u.Hostname()) {
		return nil, errors.New("sign: plain HTTP is allowed only for a loopback provider")
	}
	return u, nil
}

func isLoopbackHostname(hostname string) bool {
	if strings.EqualFold(hostname, "localhost") {
		return true
	}
	ip := net.ParseIP(hostname)
	return ip != nil && ip.IsLoopback()
}

func appendPathSegments(base *url.URL, segments ...string) string {
	u := *base
	u.Path = strings.TrimRight(u.Path, "/") + "/" + strings.Join(segments, "/")

	escapedSegments := make([]string, len(segments))
	for i, segment := range segments {
		escapedSegments[i] = url.PathEscape(segment)
	}
	u.RawPath = strings.TrimRight(base.EscapedPath(), "/") + "/" + strings.Join(escapedSegments, "/")
	return u.String()
}

func marshalRequest(value any) ([]byte, error) {
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, fmt.Errorf("sign: encode request: %w", err)
	}
	return bytes.TrimSuffix(body.Bytes(), []byte{'\n'}), nil
}

func readResponseBody(body io.Reader) ([]byte, error) {
	return readResponseBodyLimit(body, maxResponseBodySize)
}

func readResponseBodyLimit(body io.Reader, limit int64) ([]byte, error) {
	limited := &io.LimitedReader{R: body, N: limit + 1}
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, errors.New("sign: could not read provider response")
	}
	if int64(len(data)) > limit {
		return nil, ErrResponseTooLarge
	}
	return data, nil
}

func decodeResponse(body io.Reader, value any) error {
	return decodeResponseLimit(body, maxResponseBodySize, value)
}

func decodeResponseLimit(body io.Reader, limit int64, value any) error {
	data, err := readResponseBodyLimit(body, limit)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("sign: decode response: %w", err)
	}
	return nil
}

func decodeHTTPResponseLimit(response *http.Response, limit int64, value any) error {
	if response.ContentLength > limit {
		return ErrResponseTooLarge
	}
	return decodeResponseLimit(response.Body, limit, value)
}

func signRequestError(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", ErrNetwork, context.DeadlineExceeded)
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return fmt.Errorf("%w: %w", ErrNetwork, context.Canceled)
	}
	return ErrNetwork
}

// decodeResponseObject starts exact, case-sensitive response decoding. The
// Kotlin providers ignore unknown keys, so fields not declared by a response
// type are deliberately retained here and ignored by its UnmarshalJSON method.
func decodeResponseObject(data []byte) (map[string]json.RawMessage, error) {
	if isJSONNull(data) {
		return nil, fmt.Errorf("expected JSON object, got null")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, fmt.Errorf("expected JSON object")
	}
	return fields, nil
}

func requiredResponseField[T any](fields map[string]json.RawMessage, name string) (T, error) {
	var zero T
	raw, ok := fields[name]
	if !ok {
		return zero, fmt.Errorf("response is missing %q", name)
	}
	if isJSONNull(raw) {
		return zero, fmt.Errorf("response field %q must not be null", name)
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return zero, fmt.Errorf("decode response field %q: %w", name, err)
	}
	return value, nil
}

// defaultResponseField reproduces a non-null kotlinx.serialization property
// with a default: absence uses the default, but an explicit JSON null fails.
func defaultResponseField[T any](fields map[string]json.RawMessage, name string, defaultValue T) (T, error) {
	raw, ok := fields[name]
	if !ok {
		return defaultValue, nil
	}
	if isJSONNull(raw) {
		var zero T
		return zero, fmt.Errorf("response field %q must not be null", name)
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return defaultValue, fmt.Errorf("decode response field %q: %w", name, err)
	}
	return value, nil
}

// nullableResponseField reproduces a nullable property whose default is null.
func nullableResponseField[T any](fields map[string]json.RawMessage, name string) (*T, error) {
	raw, ok := fields[name]
	if !ok || isJSONNull(raw) {
		return nil, nil
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decode response field %q: %w", name, err)
	}
	return &value, nil
}

func isJSONNull(data []byte) bool {
	return bytes.Equal(bytes.TrimSpace(data), []byte("null"))
}

func lowerHex(value []byte) string {
	return hex.EncodeToString(value)
}

func decodeHexValue(name string, value *string) ([]byte, error) {
	if value == nil {
		return nil, fmt.Errorf("sign: response is missing %q", name)
	}
	decoded, err := hex.DecodeString(*value)
	if err != nil {
		return nil, fmt.Errorf("sign: decode %s: %w", name, err)
	}
	return decoded, nil
}
