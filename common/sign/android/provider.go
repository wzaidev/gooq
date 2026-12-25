// Package android provides HTTP-backed implementations of Acidify's Android
// sign APIs.
package android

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

	commonsign "github.com/wzaidev/gooq/common/sign"
)

// SignProvider implements the operations required by Android login.
type SignProvider interface {
	Sign(ctx context.Context, uin int64, cmd string, buffer []byte, guid string, seq int32, version, qua string) (*SignResult, error)
	Energy(ctx context.Context, uin int64, data, guid, ver, version, qua string) ([]byte, error)
	GetDebugXwid(ctx context.Context, uin int64, data, guid, version, qua string) ([]byte, error)
}

// SignResult and UrlSignError are shared with the PC sign package so callers
// can handle both provider families through the same exported API.
type SignResult = commonsign.SignResult
type UrlSignError = commonsign.UrlSignError

var (
	// ErrResponseTooLarge is returned when a sign response exceeds its bound.
	ErrResponseTooLarge = commonsign.ErrResponseTooLarge
	// ErrEmptySignature is returned when a provider supplies no signature bytes.
	ErrEmptySignature = commonsign.ErrEmptySignature
	// ErrRedirect is returned without following a signing-service redirect.
	ErrRedirect = commonsign.ErrRedirect
	// ErrNetwork is a redacted signing transport failure.
	ErrNetwork = commonsign.ErrNetwork
)

const maxResponseBodySize = 1 << 20

func httpClient(clients []*http.Client) (*http.Client, error) {
	if len(clients) > 1 {
		return nil, errors.New("sign/android: at most one HTTP client may be supplied")
	}
	base := http.DefaultClient
	if len(clients) == 1 && clients[0] != nil {
		base = clients[0]
	}
	client := *base
	if client.Timeout == 0 {
		client.Timeout = commonsign.DefaultSignProviderTimeout
	}
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	if client.Transport == nil {
		client.Transport = http.DefaultTransport
	}
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport = transport.Clone()
		if transport.TLSClientConfig == nil {
			transport.TLSClientConfig = &tls.Config{}
		} else {
			transport.TLSClientConfig = transport.TLSClientConfig.Clone()
		}
		transport.TLSClientConfig.MinVersion = tls.VersionTLS12
		client.Transport = transport
	}
	return &client, nil
}

func parseSignURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, errors.New("sign/android: invalid provider URL")
	}
	if u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("sign/android: URL must be an absolute HTTP or HTTPS URL without userinfo or a fragment")
	}
	if u.Scheme == "http" {
		hostname := u.Hostname()
		ip := net.ParseIP(hostname)
		if !strings.EqualFold(hostname, "localhost") && (ip == nil || !ip.IsLoopback()) {
			return nil, errors.New("sign/android: plain HTTP is allowed only for a loopback provider")
		}
	}
	return u, nil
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
		return nil, fmt.Errorf("sign/android: encode request: %w", err)
	}
	return bytes.TrimSuffix(body.Bytes(), []byte{'\n'}), nil
}

func decodeResponse(body io.Reader, value any) error {
	limited := &io.LimitedReader{R: body, N: maxResponseBodySize + 1}
	data, err := io.ReadAll(limited)
	if err != nil {
		return fmt.Errorf("sign/android: read response: %w", err)
	}
	if len(data) > maxResponseBodySize {
		return ErrResponseTooLarge
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("sign/android: decode response: %w", err)
	}
	return nil
}

// decodeResponseObject starts exact, case-sensitive response decoding. Unknown
// keys are ignored, as they are by both Android providers' Kotlin Json modules.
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

func decodeHexValue(name string, value *string) ([]byte, error) {
	if value == nil {
		return nil, fmt.Errorf("sign/android: response is missing %q", name)
	}
	decoded, err := hex.DecodeString(*value)
	if err != nil {
		return nil, fmt.Errorf("sign/android: decode %s: %w", name, err)
	}
	return decoded, nil
}

func signRequestError(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", commonsign.ErrNetwork, context.DeadlineExceeded)
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return fmt.Errorf("%w: %w", commonsign.ErrNetwork, context.Canceled)
	}
	return commonsign.ErrNetwork
}

func statusError(statusCode int) error {
	description := http.StatusText(statusCode)
	if description == "" {
		description = "Unknown Status Code"
	}
	return &UrlSignError{Message: description, Code: statusCode}
}

type serviceResponse[T any] struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data *T     `json:"data"`
}

type urlSignValue struct {
	Sign  *string `json:"sign"`
	Token *string `json:"token"`
	Extra *string `json:"extra"`
}

func (r *serviceResponse[T]) UnmarshalJSON(data []byte) error {
	fields, err := decodeResponseObject(data)
	if err != nil {
		return err
	}
	code, err := defaultResponseField(fields, "code", int32(0))
	if err != nil {
		return err
	}
	msg, err := defaultResponseField(fields, "msg", "")
	if err != nil {
		return err
	}
	value, err := nullableResponseField[T](fields, "data")
	if err != nil {
		return err
	}
	*r = serviceResponse[T]{Code: int(code), Msg: msg, Data: value}
	return nil
}

func (v *urlSignValue) UnmarshalJSON(data []byte) error {
	fields, err := decodeResponseObject(data)
	if err != nil {
		return err
	}
	sign, err := requiredResponseField[string](fields, "sign")
	if err != nil {
		return err
	}
	token, err := requiredResponseField[string](fields, "token")
	if err != nil {
		return err
	}
	extra, err := requiredResponseField[string](fields, "extra")
	if err != nil {
		return err
	}
	*v = urlSignValue{Sign: &sign, Token: &token, Extra: &extra}
	return nil
}

func (v *urlSignValue) result() (*SignResult, error) {
	sign, err := decodeHexValue("sign", v.Sign)
	if err != nil {
		return nil, err
	}
	if len(sign) == 0 {
		return nil, commonsign.ErrEmptySignature
	}
	token, err := decodeHexValue("token", v.Token)
	if err != nil {
		return nil, err
	}
	extra, err := decodeHexValue("extra", v.Extra)
	if err != nil {
		return nil, err
	}
	return &SignResult{Sign: sign, Token: token, Extra: extra}, nil
}
