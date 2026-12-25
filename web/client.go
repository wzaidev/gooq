// Package web implements QQ's standalone, cookie-authenticated web APIs.
// It does not inject into, attach to, or depend on a QQ client process.
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf16"
)

const defaultMaxRedirects = 5

// CookieProvider is implemented directly by ticket.Manager. The domain is the
// cookie domain used to obtain p_skey (for example qzone.qq.com or qun.qq.com).
type CookieProvider interface {
	GetCookies(ctx context.Context, domain string) (map[string]string, error)
}

// OrderedCookieProvider is an optional extension to CookieProvider. The slice
// order is preserved in Cookie headers, matching JavaScript object insertion
// order. If a name occurs more than once, its last value wins without moving
// its original position. Existing map-only providers remain supported.
type OrderedCookieProvider interface {
	GetOrderedCookies(ctx context.Context, domain string) ([]http.Cookie, error)
}

// CookieProviderFunc adapts a function to CookieProvider.
type CookieProviderFunc func(context.Context, string) (map[string]string, error)

func (f CookieProviderFunc) GetCookies(ctx context.Context, domain string) (map[string]string, error) {
	return f(ctx, domain)
}

// OrderedCookieProviderFunc adapts a function to OrderedCookieProvider.
type OrderedCookieProviderFunc func(context.Context, string) ([]http.Cookie, error)

func (f OrderedCookieProviderFunc) GetOrderedCookies(ctx context.Context, domain string) ([]http.Cookie, error) {
	return f(ctx, domain)
}

// StaticCookies is a deterministic provider useful for tests and applications
// that already persist cookies. Maps returned by it are copied before use.
type StaticCookies map[string]map[string]string

func (s StaticCookies) GetCookies(_ context.Context, domain string) (map[string]string, error) {
	cookies, ok := s[domain]
	if !ok {
		return nil, fmt.Errorf("web: no cookies for domain %q", domain)
	}
	return cloneCookies(cookies), nil
}

// Endpoints contains origin overrides. Empty fields use the production QQ
// origins. Tests can point every field at one or more httptest servers.
type Endpoints struct {
	QzoneH5       string
	QzoneUser     string
	QzoneUpload   string
	QunWeb        string
	Qun           string
	VIP           string
	Collection    string
	CollectionURL string
}

func (e Endpoints) withDefaults() Endpoints {
	if e.QzoneH5 == "" {
		e.QzoneH5 = "https://h5.qzone.qq.com"
	}
	if e.QzoneUser == "" {
		e.QzoneUser = "https://user.qzone.qq.com"
	}
	if e.QzoneUpload == "" {
		e.QzoneUpload = "https://up.qzone.qq.com"
	}
	if e.QunWeb == "" {
		e.QunWeb = "https://web.qun.qq.com"
	}
	if e.Qun == "" {
		e.Qun = "https://qun.qq.com"
	}
	if e.VIP == "" {
		e.VIP = "https://zb.vip.qq.com"
	}
	if e.CollectionURL == "" {
		if e.Collection != "" {
			e.CollectionURL = strings.TrimRight(e.Collection, "/") + "/collector.fcg"
		} else {
			e.CollectionURL = "https://collector.weiyun.com/collector.fcg"
		}
	}
	return e
}

// ProtocolProfile selects request details where Acidify and SnowLuma expose
// different behavior for the same QQ endpoint. The zero value is SnowLuma.
type ProtocolProfile uint8

const (
	ProtocolSnowLuma ProtocolProfile = iota
	ProtocolAcidify
)

// Config configures a Client.
type Config struct {
	Cookies    CookieProvider
	HTTPClient *http.Client
	Endpoints  Endpoints
	Now        func() time.Time
	Random     func() float64
	Profile    ProtocolProfile
	// Trace is optional. It receives structured, credential-safe request
	// lifecycle events; no logger or headers/bodies are implicitly retained.
	Trace RequestTraceHook
}

// Client calls QQ web endpoints. It is safe for concurrent use provided its
// CookieProvider, HTTPClient, and RequestTraceHook are safe for concurrent use.
type Client struct {
	cookies   CookieProvider
	http      *http.Client
	endpoints Endpoints
	now       func() time.Time
	random    func() float64
	profile   ProtocolProfile
	trace     RequestTraceHook

	// collectionSeq mirrors Acidify 2.0 WeiyunCollectorTransport's monotonically
	// increasing request sequence counter (first request uses sequence 1).
	collectionSeq atomic.Uint32
}

// New constructs a standalone web API client.
func New(config Config) *Client {
	httpClient := config.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	now := config.Now
	if now == nil {
		now = time.Now
	}
	random := config.Random
	if random == nil {
		random = rand.Float64
	}
	return &Client{
		cookies: config.Cookies, http: httpClient, endpoints: config.Endpoints.withDefaults(),
		now: now, random: random, profile: config.Profile, trace: config.Trace,
	}
}

func cloneCookies(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// cookieMap keeps the map shape used by existing Web methods. The private
// metadata entry carries provider ordering through those methods without a
// package-global side table or any call-site changes. NUL cannot occur in a
// cookie name, and CookieString never serializes this entry.
type cookieMap map[string]string

const cookieOrderMetadataKey = "\x00acidify-web-cookie-order"

func orderedCookieMap(pairs []http.Cookie) (cookieMap, error) {
	cookies := make(cookieMap, len(pairs)+1)
	order := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		if pair.Name == cookieOrderMetadataKey {
			return nil, errors.New("web: ordered cookie provider returned a reserved cookie name")
		}
		if _, exists := cookies[pair.Name]; !exists {
			order = append(order, pair.Name)
		}
		cookies[pair.Name] = pair.Value
	}
	encodedOrder, err := json.Marshal(order)
	if err != nil {
		return nil, fmt.Errorf("web: encode cookie order: %w", err)
	}
	cookies[cookieOrderMetadataKey] = string(encodedOrder)
	return cookies, nil
}

func (c *Client) getCookies(ctx context.Context, domain string) (cookieMap, error) {
	if c == nil || c.cookies == nil {
		return nil, errors.New("web: cookie provider is required")
	}
	if ordered, ok := c.cookies.(OrderedCookieProvider); ok {
		pairs, err := ordered.GetOrderedCookies(ctx, domain)
		if err != nil {
			return nil, fmt.Errorf("web: get %s cookies: %w", domain, err)
		}
		if pairs == nil {
			return nil, fmt.Errorf("web: cookie provider returned nil cookies for %s", domain)
		}
		return orderedCookieMap(pairs)
	}
	cookies, err := c.cookies.GetCookies(ctx, domain)
	if err != nil {
		return nil, fmt.Errorf("web: get %s cookies: %w", domain, err)
	}
	if cookies == nil {
		return nil, fmt.Errorf("web: cookie provider returned nil cookies for %s", domain)
	}
	return cookieMap(cloneCookies(cookies)), nil
}

// CookieString serializes provider-ordered cookies in their supplied order.
// Legacy maps have no insertion-order metadata, so they use a deterministic
// lexicographic fallback. Any locally added entries follow ordered entries in
// lexicographic order.
func CookieString(cookies map[string]string) string {
	keys := make([]string, 0, len(cookies))
	seen := make(map[string]bool, len(cookies))
	if encodedOrder, ok := cookies[cookieOrderMetadataKey]; ok {
		var order []string
		if json.Unmarshal([]byte(encodedOrder), &order) == nil {
			for _, key := range order {
				if key == cookieOrderMetadataKey || seen[key] {
					continue
				}
				if _, exists := cookies[key]; exists {
					keys = append(keys, key)
					seen[key] = true
				}
			}
		}
	}
	extra := make([]string, 0, len(cookies)-len(keys))
	for key := range cookies {
		if key != cookieOrderMetadataKey && !seen[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	keys = append(keys, extra...)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+cookies[key])
	}
	return strings.Join(parts, "; ")
}

// CalculateBKN computes QQ's 31-bit djb2 CSRF token over UTF-16 code units.
func CalculateBKN(key string) string {
	hash := int32(5381)
	for _, unit := range utf16.Encode([]rune(key)) {
		hash += (hash << 5) + int32(unit)
	}
	return strconv.FormatInt(int64(hash&0x7fffffff), 10)
}

// BKN derives a token from p_skey, falling back to skey.
func BKN(cookies map[string]string) string {
	key := cookies["p_skey"]
	if key == "" {
		key = cookies["skey"]
	}
	return CalculateBKN(key)
}

func endpoint(origin, path string) string {
	return strings.TrimRight(origin, "/") + "/" + strings.TrimLeft(path, "/")
}

func withQuery(rawURL string, values url.Values) string {
	return rawURL + "?" + values.Encode()
}

// HTTPStatusError reports a non-2xx upstream response without consuming an
// unbounded or never-ending response body.
type HTTPStatusError struct {
	StatusCode int
	Status     string
	URL        string
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("web: unexpected status code %d from %s", e.StatusCode, e.URL)
}

type requestOptions struct {
	timeout      time.Duration
	maxBytes     int64
	maxRedirects int
}

func (o requestOptions) limits() (time.Duration, int64, int, error) {
	if o.timeout < 0 || o.maxBytes < 0 || o.maxRedirects < 0 {
		return 0, 0, 0, errors.New("web: request limits must not be negative")
	}
	// A zero maxBytes deliberately means unlimited, as in SnowLuma when
	// maxResponseBytes is omitted. Only callers that opt into a cap allocate a
	// bounded reader.
	if o.maxRedirects == 0 {
		o.maxRedirects = defaultMaxRedirects
	}
	return o.timeout, o.maxBytes, o.maxRedirects, nil
}

func sameOrigin(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

var sensitiveRedirectHeaders = map[string]bool{
	"Authorization": true, "Cookie": true, "Cookie2": true, "Host": true, "Proxy-Authorization": true,
}

func redirectHeaders(headers http.Header, source, target *url.URL) http.Header {
	out := headers.Clone()
	if sameOrigin(source, target) {
		return out
	}
	for name := range out {
		if sensitiveRedirectHeaders[http.CanonicalHeaderKey(name)] {
			out.Del(name)
		}
	}
	return out
}

func validRequestHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for index := 0; index < len(name); index++ {
		char := name[index]
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') {
			continue
		}
		switch char {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
			continue
		}
		return false
	}
	return true
}

func validRequestHeaderValue(value string) bool {
	for index := 0; index < len(value); index++ {
		char := value[index]
		if char == '\t' || (char >= 0x20 && char != 0x7f) {
			continue
		}
		return false
	}
	return true
}

func validateRequestHeaders(headers http.Header) error {
	for name, values := range headers {
		if !validRequestHeaderName(name) {
			return fmt.Errorf("web: invalid request header name %q", name)
		}
		for _, value := range values {
			if !validRequestHeaderValue(value) {
				return fmt.Errorf("web: invalid value for request header %q", name)
			}
		}
	}
	return nil
}

func classifyTransportError(ctx context.Context, err error) (RequestTraceOutcome, RequestTraceReason) {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return RequestOutcomeTimeout, RequestReasonDeadline
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return RequestOutcomeCancelled, RequestReasonTransportFailure
	}
	return RequestOutcomeFailed, RequestReasonTransportFailure
}

func classifyResponseError(ctx context.Context, err error) (RequestTraceOutcome, RequestTraceReason, string) {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return RequestOutcomeTimeout, RequestReasonDeadline, "deadline"
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, io.ErrUnexpectedEOF) {
		return RequestOutcomeCancelled, RequestReasonResponseAborted, "aborted"
	}
	return RequestOutcomeFailed, RequestReasonTransportFailure, "error"
}

func (c *Client) newTrace(method, rawURL string) *requestTrace {
	var hook RequestTraceHook
	if c != nil {
		hook = c.trace
	}
	return newRequestTrace(hook, method, rawURL)
}

func (c *Client) do(ctx context.Context, method, rawURL string, body []byte, headers http.Header, options requestOptions) ([]byte, error) {
	method = strings.ToUpper(method)
	trace := c.newTrace(method, rawURL)
	data, err := c.doRequest(ctx, trace, method, rawURL, body, headers, options)
	trace.finish(err)
	return data, err
}

func (c *Client) doRequest(ctx context.Context, trace *requestTrace, method, rawURL string, body []byte, headers http.Header, options requestOptions) ([]byte, error) {
	trace.start(options)
	timeout, maxBytes, maxRedirects, err := options.limits()
	if err != nil {
		return nil, trace.fail(RequestOutcomeFailed, RequestReasonInvalid, err)
	}
	if c == nil || c.http == nil {
		return nil, trace.fail(RequestOutcomeFailed, RequestReasonInvalid, errors.New("web: HTTP client is required"))
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	client := *c.http
	// Redirects are handled below so credentials and write bodies cannot leak.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Jar = nil

	current := rawURL
	currentHeaders := headers.Clone()
	if currentHeaders == nil {
		currentHeaders = make(http.Header)
	}
	for redirects := 0; ; redirects++ {
		parsed, err := url.Parse(current)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, trace.fail(RequestOutcomeFailed, RequestReasonInvalid, fmt.Errorf("web: invalid request URL %q", current))
		}
		if err := validateRequestHeaders(currentHeaders); err != nil {
			return nil, trace.fail(RequestOutcomeFailed, RequestReasonInvalid, err)
		}
		req, err := http.NewRequestWithContext(ctx, method, current, bytes.NewReader(body))
		if err != nil {
			return nil, trace.fail(RequestOutcomeFailed, RequestReasonInvalid, fmt.Errorf("web: create request: %w", err))
		}
		req.Header = currentHeaders.Clone()
		if host := req.Header.Get("Host"); host != "" {
			req.Host = host
			req.Header.Del("Host")
		}
		resp, err := client.Do(req)
		if err != nil {
			// net/http validates Location before its redirect callback, even when
			// automatic redirects are disabled. Preserve that failure as a redirect
			// error rather than misclassifying it as a transport problem.
			if strings.Contains(err.Error(), "failed to parse Location header") {
				return nil, trace.fail(RequestOutcomeFailed, RequestReasonRedirectFailure, fmt.Errorf("web: invalid redirect location: %w", err))
			}
			outcome, reason := classifyTransportError(ctx, err)
			return nil, trace.fail(outcome, reason, fmt.Errorf("web: %s %s: %w", method, current, err))
		}
		if (resp.StatusCode == http.StatusMovedPermanently || resp.StatusCode == http.StatusFound ||
			resp.StatusCode == http.StatusTemporaryRedirect || resp.StatusCode == http.StatusPermanentRedirect) &&
			resp.Header.Get("Location") != "" {
			trace.response(current, resp.StatusCode, "not_read", 0)
			_ = resp.Body.Close()
			if redirects >= maxRedirects {
				return nil, trace.fail(RequestOutcomeFailed, RequestReasonRedirectFailure, errors.New("web: too many redirects"))
			}
			target, err := parsed.Parse(resp.Header.Get("Location"))
			if err != nil {
				return nil, trace.fail(RequestOutcomeFailed, RequestReasonRedirectFailure, fmt.Errorf("web: invalid redirect location: %w", err))
			}
			if target.Scheme != "http" && target.Scheme != "https" {
				return nil, trace.fail(RequestOutcomeFailed, RequestReasonRedirectFailure, fmt.Errorf("web: unsupported redirect protocol: %s", target.Scheme))
			}
			if !sameOrigin(parsed, target) && method != http.MethodGet && method != http.MethodHead {
				return nil, trace.fail(RequestOutcomeFailed, RequestReasonRedirectFailure, fmt.Errorf("web: cross-origin redirect cannot forward method %s", method))
			}
			currentHeaders = redirectHeaders(currentHeaders, parsed, target)
			trace.redirect(current, target.String(), resp.StatusCode)
			current = target.String()
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			trace.response(current, resp.StatusCode, "not_read", 0)
			_ = resp.Body.Close()
			return nil, trace.fail(RequestOutcomeFailed, RequestReasonNon2xx, &HTTPStatusError{StatusCode: resp.StatusCode, Status: resp.Status, URL: current})
		}

		reader := io.Reader(resp.Body)
		if maxBytes > 0 && maxBytes < 1<<63-1 {
			reader = io.LimitReader(resp.Body, maxBytes+1)
		}
		data, readErr := io.ReadAll(reader)
		closeErr := resp.Body.Close()
		if maxBytes > 0 && int64(len(data)) > maxBytes {
			trace.response(current, resp.StatusCode, "too_large", len(data))
			return nil, trace.fail(RequestOutcomeFailed, RequestReasonResponseTooLarge, fmt.Errorf("web: response body exceeds %d bytes", maxBytes))
		}
		if readErr != nil {
			outcome, reason, state := classifyResponseError(ctx, readErr)
			trace.response(current, resp.StatusCode, state, len(data))
			return nil, trace.fail(outcome, reason, fmt.Errorf("web: read response: %w", readErr))
		}
		if closeErr != nil {
			outcome, reason, state := classifyResponseError(ctx, closeErr)
			trace.response(current, resp.StatusCode, state, len(data))
			return nil, trace.fail(outcome, reason, fmt.Errorf("web: close response: %w", closeErr))
		}
		trace.response(current, resp.StatusCode, "complete", len(data))
		return data, nil
	}
}

func (c *Client) text(ctx context.Context, method, rawURL string, body []byte, headers http.Header, options requestOptions) (string, error) {
	data, err := c.do(ctx, method, rawURL, body, headers, options)
	return string(data), err
}

func (c *Client) json(ctx context.Context, method, rawURL string, body []byte, headers http.Header, options requestOptions) (any, error) {
	method = strings.ToUpper(method)
	trace := c.newTrace(method, rawURL)
	data, err := c.doRequest(ctx, trace, method, rawURL, body, headers, options)
	if err != nil {
		trace.finish(err)
		return nil, err
	}
	value, err := decodeJSON(data)
	if err != nil {
		err = trace.fail(RequestOutcomeFailed, RequestReasonParseFailure, fmt.Errorf("web: decode JSON response: %w", err))
		trace.finish(err)
		return nil, err
	}
	trace.finish(nil)
	return value, nil
}

func cookieHeader(cookies map[string]string) http.Header {
	h := make(http.Header)
	h.Set("Cookie", CookieString(cookies))
	return h
}

func formHeader(cookies map[string]string) http.Header {
	h := cookieHeader(cookies)
	h.Set("Content-Type", "application/x-www-form-urlencoded")
	return h
}

func jsonHeader(cookies map[string]string) http.Header {
	h := cookieHeader(cookies)
	h.Set("Content-Type", "application/json")
	return h
}

func marshalJSON(value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("web: encode JSON request: %w", err)
	}
	return data, nil
}
