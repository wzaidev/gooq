// Package ticket implements SKey/PSKey caching, cookie composition and CSRF.
package ticket

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/wzaidev/gooq/retry"
)

const ticketLifetimeSeconds int64 = 86400

type KeyWithLifetime struct {
	Value      string
	ExpireTime int64
}

func (k KeyWithLifetime) IsValid(now time.Time) bool {
	return now.Unix() < k.ExpireTime
}

func newKey(value string, lifetimeSeconds int64, now time.Time) KeyWithLifetime {
	return KeyWithLifetime{Value: value, ExpireTime: now.Unix() + lifetimeSeconds}
}

type WebApiError struct {
	Message    string
	StatusCode int
}

func (e *WebApiError) Error() string { return fmt.Sprintf("%s (%d)", e.Message, e.StatusCode) }

// ClientKeyInfo contains the ptlogin metadata returned by ForceFetchClientKey.
// KeyIndex is preserved in jump URLs; an empty value retains the legacy 19
// default. ExpireTime is carried for integration adapters but ticket caching
// continues to use the manager's existing lifetime policy.
type ClientKeyInfo struct {
	ClientKey  string
	KeyIndex   string
	ExpireTime string
}

type ManagerConfig struct {
	UIN       func() int64
	ClientKey func(context.Context) (string, error)
	// ClientKeyInfo takes precedence over ClientKey when both are configured.
	// It allows integrations to preserve a dynamic ForceFetchClientKey keyIndex.
	ClientKeyInfo func(context.Context) (ClientKeyInfo, error)
	PSKey         func(context.Context, string) (string, error)
	HTTPClient    *http.Client
	Now           func() time.Time
	Retry         retry.Policy
	OnRetry       func(attempt int, cause error, nextDelay time.Duration)
	SKeyFallback  func(context.Context) (string, error)
	// CookieHopTimeout bounds each jump request and response-body drain.
	// Zero uses DefaultCookieHopTimeout.
	CookieHopTimeout time.Duration
}

type Manager struct {
	uin              func() int64
	clientKey        func(context.Context) (ClientKeyInfo, error)
	psKey            func(context.Context, string) (string, error)
	http             *http.Client
	now              func() time.Time
	retry            retry.Policy
	onRetry          func(int, error, time.Duration)
	fallback         func(context.Context) (string, error)
	cookieHopTimeout time.Duration

	skeyMu    sync.Mutex
	skey      KeyWithLifetime
	skeyEpoch uint64
	psMu      sync.Mutex
	psKeys    map[string]KeyWithLifetime
	// Epochs prevent an in-flight response, including a fallback invoked by an
	// older composed GetCookies call, from repopulating a post-Clear cache.
	// Already-returned caller copies cannot be revoked.
	psEpoch uint64
	httpMu  sync.RWMutex

	// SKey flights are isolated by epoch. Cache locks never cover network I/O,
	// so a new epoch neither joins nor waits for an older epoch's flight.
	skeyFlightMu sync.Mutex
	skeyFlights  map[uint64]*skeyFlight
}

type skeyFlight struct {
	done   chan struct{}
	client *http.Client
	value  string
	err    error
}

type cacheEpoch struct {
	skey uint64
	ps   uint64
}

func NewManager(config ManagerConfig) (*Manager, error) {
	if (config.ClientKey == nil && config.ClientKeyInfo == nil) || config.PSKey == nil {
		return nil, errors.New("ticket: ClientKey (or ClientKeyInfo) and PSKey providers are required")
	}
	if config.CookieHopTimeout < 0 {
		return nil, errors.New("ticket: CookieHopTimeout must not be negative")
	}
	clientKey := config.ClientKeyInfo
	if clientKey == nil {
		legacyClientKey := config.ClientKey
		clientKey = func(ctx context.Context) (ClientKeyInfo, error) {
			value, err := legacyClientKey(ctx)
			return ClientKeyInfo{ClientKey: value}, err
		}
	}
	if config.UIN == nil {
		config.UIN = func() int64 { return 0 }
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	// Manager uses Kotlin's RetryPolicy(maxAttempts = 5). Treat zero Go struct
	// fields as omitted so a one-field override retains every other default.
	retryPolicy := retry.DefaultPolicy()
	retryPolicy.MaxAttempts = 5
	if config.Retry.MaxAttempts != 0 {
		retryPolicy.MaxAttempts = config.Retry.MaxAttempts
	}
	if config.Retry.InitialDelay != 0 {
		retryPolicy.InitialDelay = config.Retry.InitialDelay
	}
	if config.Retry.MaxDelay != 0 {
		retryPolicy.MaxDelay = config.Retry.MaxDelay
	}
	if config.Retry.Multiplier != 0 {
		retryPolicy.Multiplier = config.Retry.Multiplier
	}
	if config.Retry.JitterRatio != 0 {
		retryPolicy.JitterRatio = config.Retry.JitterRatio
	}
	config.Retry = retryPolicy
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	clone := *client
	if clone.Jar == nil {
		jar, err := cookiejar.New(nil)
		if err != nil {
			return nil, err
		}
		clone.Jar = jar
	}
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Manager{
		uin: config.UIN, clientKey: clientKey, psKey: config.PSKey,
		http: &clone, now: config.Now, retry: config.Retry, onRetry: config.OnRetry,
		fallback: config.SKeyFallback, psKeys: map[string]KeyWithLifetime{},
		skeyFlights: make(map[uint64]*skeyFlight), cookieHopTimeout: config.CookieHopTimeout,
	}, nil
}

const (
	defaultClientKeyIndex = "19"
	skeyJumpTarget        = "https%3A%2F%2Fh5.qzone.qq.com%2Fqqnt%2Fqzoneinpcqq%2Ffriend%3Frefresh%3D0%26clientuin%3D0%26darkMode%3D0"
)

func clientKeyIndex(info ClientKeyInfo) string {
	if info.KeyIndex == "" {
		return defaultClientKeyIndex
	}
	return url.QueryEscape(info.KeyIndex)
}

func (m *Manager) jumpURL(target string, info ClientKeyInfo, random bool) string {
	urlString := "https://ssl.ptlogin2.qq.com/jump?ptlang=1033&clientuin=" + strconv.FormatInt(m.uin(), 10) +
		"&clientkey=" + info.ClientKey + "&u1=" + target + "&keyindex=" + clientKeyIndex(info)
	if random {
		urlString += "&random=2599"
	}
	return urlString
}

func (m *Manager) snapshotHTTPClient() *http.Client {
	m.httpMu.RLock()
	client := m.http
	m.httpMu.RUnlock()
	return client
}

func (m *Manager) collectCookies(ctx context.Context, client *http.Client, urlString string) cookieCollectionResult {
	// The client pointer is an immutable snapshot held for the whole operation.
	// No lock remains held during network I/O.
	return collectCookieChain(ctx, client, urlString, CookieCollectionOptions{HopTimeout: m.cookieHopTimeout})
}

// Clear drops manager-owned cached Web credentials and atomically publishes a
// cloned HTTP client with a fresh jar. It never waits for in-flight network I/O.
// Old requests keep their client/jar snapshots and may return to their callers,
// but epoch checks prevent them from polluting the new cache. Immutable strings,
// returned maps/headers, and external aliases of a caller-supplied jar cannot be
// overwritten or revoked.
func (m *Manager) Clear() {
	m.skeyMu.Lock()
	m.skeyEpoch++
	m.skey = KeyWithLifetime{}
	m.psMu.Lock()
	m.psEpoch++
	m.psKeys = make(map[string]KeyWithLifetime)
	m.httpMu.Lock()
	jar, _ := cookiejar.New(nil)
	client := *m.http
	client.Jar = jar
	m.http = &client
	m.httpMu.Unlock()
	m.psMu.Unlock()
	m.skeyMu.Unlock()
}

func (m *Manager) captureEpochAndHTTPClient() (cacheEpoch, *http.Client) {
	// Match Clear's lock order so the epoch pair and HTTP client/jar come from
	// one generation. These locks cover only pointer/value snapshots, never I/O.
	m.skeyMu.Lock()
	m.psMu.Lock()
	m.httpMu.RLock()
	epoch := cacheEpoch{skey: m.skeyEpoch, ps: m.psEpoch}
	client := m.http
	m.httpMu.RUnlock()
	m.psMu.Unlock()
	m.skeyMu.Unlock()
	return epoch, client
}

func (m *Manager) currentSKeyEpochAndHTTPClient() (uint64, *http.Client) {
	m.skeyMu.Lock()
	m.httpMu.RLock()
	epoch := m.skeyEpoch
	client := m.http
	m.httpMu.RUnlock()
	m.skeyMu.Unlock()
	return epoch, client
}

func (m *Manager) currentPSKeyEpoch() uint64 {
	m.psMu.Lock()
	epoch := m.psEpoch
	m.psMu.Unlock()
	return epoch
}

// GetSKey returns a cached SKey or acquires one from the complete ptlogin
// redirect chain. An SKey collected before a terminal chain error remains valid.
func (m *Manager) GetSKey(ctx context.Context) (string, error) {
	epoch, client := m.currentSKeyEpochAndHTTPClient()
	return m.getSKey(ctx, epoch, client)
}

// getSKey uses a non-nil client for an outer composed operation's snapshot.
// Standalone calls pass nil and snapshot when their epoch flight is created.
func (m *Manager) getSKey(ctx context.Context, epoch uint64, client *http.Client) (string, error) {
	for {
		m.skeyMu.Lock()
		if epoch == m.skeyEpoch && m.skey.IsValid(m.now()) {
			value := m.skey.Value
			m.skeyMu.Unlock()
			return value, nil
		}
		m.skeyMu.Unlock()

		flight, leader := m.acquireSKeyFlight(epoch, client)
		client = flight.client
		if !leader {
			select {
			case <-flight.done:
				if flight.err == nil {
					return flight.value, nil
				}
				// Match the former serialized behavior: another caller may try its
				// own request after a leader failure instead of inheriting that error.
			case <-ctx.Done():
				return "", ctx.Err()
			}
			continue
		}

		value, err := m.fetchSKey(ctx, epoch, flight.client)
		m.completeSKeyFlight(epoch, flight, value, err)
		return value, err
	}
}

func (m *Manager) acquireSKeyFlight(epoch uint64, client *http.Client) (*skeyFlight, bool) {
	m.skeyFlightMu.Lock()
	defer m.skeyFlightMu.Unlock()
	if flight := m.skeyFlights[epoch]; flight != nil {
		return flight, false
	}
	if client == nil {
		client = m.snapshotHTTPClient()
	}
	flight := &skeyFlight{done: make(chan struct{}), client: client}
	m.skeyFlights[epoch] = flight
	return flight, true
}

func (m *Manager) completeSKeyFlight(epoch uint64, flight *skeyFlight, value string, err error) {
	flight.value = value
	flight.err = err
	m.skeyFlightMu.Lock()
	if m.skeyFlights[epoch] == flight {
		delete(m.skeyFlights, epoch)
	}
	close(flight.done)
	m.skeyFlightMu.Unlock()
}

func (m *Manager) cacheSKey(epoch uint64, value string) {
	m.skeyMu.Lock()
	if epoch == m.skeyEpoch {
		m.skey = newKey(value, ticketLifetimeSeconds, m.now())
	}
	m.skeyMu.Unlock()
}

func (m *Manager) fetchSKey(ctx context.Context, epoch uint64, client *http.Client) (string, error) {
	clientKey, err := m.clientKey(ctx)
	if err != nil {
		return "", err
	}
	urlString := m.jumpURL(skeyJumpTarget, clientKey, true)
	value, err := retry.Do(ctx, m.retry, nil, m.onRetry, func(int) (string, error) {
		result := m.collectCookies(ctx, client, urlString)
		if value := result.cookies["skey"]; value != "" {
			m.cacheSKey(epoch, value)
			return value, nil
		}
		if result.err != nil {
			return "", result.err
		}
		return "", &WebApiError{Message: "获取 SKey 失败", StatusCode: result.statusCode}
	})
	if err != nil && m.fallback != nil {
		var apiError *WebApiError
		if errors.As(err, &apiError) {
			fallback, fallbackErr := m.fallback(ctx)
			if fallbackErr == nil {
				m.cacheSKey(epoch, fallback)
				return fallback, nil
			}
			return "", errors.Join(err, fallbackErr)
		}
	}
	return value, err
}

func (m *Manager) GetCSRFToken(ctx context.Context) (int32, error) {
	skey, err := m.GetSKey(ctx)
	if err != nil {
		return 0, err
	}
	hash := int32(5381)
	for _, codeUnit := range utf16.Encode([]rune(skey)) {
		hash += (hash << 5) + int32(codeUnit)
	}
	return hash & 0x7fffffff, nil
}

func (m *Manager) GetPSKey(ctx context.Context, domain string) (string, error) {
	return m.getPSKey(ctx, domain, m.currentPSKeyEpoch())
}

func (m *Manager) getPSKey(ctx context.Context, domain string, epoch uint64) (string, error) {
	m.psMu.Lock()
	if key, ok := m.psKeys[domain]; ok && epoch == m.psEpoch && key.IsValid(m.now()) {
		m.psMu.Unlock()
		return key.Value, nil
	}
	m.psMu.Unlock()
	value, err := m.psKey(ctx, domain)
	if err != nil {
		return "", err
	}
	m.psMu.Lock()
	if epoch == m.psEpoch {
		m.psKeys[domain] = newKey(value, ticketLifetimeSeconds, m.now())
	}
	m.psMu.Unlock()
	return value, nil
}

// getCookies composes domain cookies and tracks JavaScript-compatible
// insertion order alongside the legacy map representation.
func (m *Manager) getCookies(ctx context.Context, domain string) (map[string]string, []string, error) {
	// Every fallback belongs to this outer operation, even when a redirect or
	// provider causes the fallback itself to start only after Manager.Clear.
	epoch, client := m.captureEpochAndHTTPClient()
	clientKey, err := m.clientKey(ctx)
	if err != nil {
		return nil, nil, err
	}
	uin := strconv.FormatInt(m.uin(), 10)
	target := "https%3A%2F%2F" + domain + "%2F" + uin + "%2Finfocenter"
	result := m.collectCookies(ctx, client, m.jumpURL(target, clientKey, false))
	cookies := result.cookies
	order := append([]string(nil), result.order...)
	setCookie := func(name, value string) {
		if _, exists := cookies[name]; !exists {
			order = append(order, name)
		}
		cookies[name] = value
	}

	// ptlogin can omit p_skey. Retain the existing OIDB fallback, but only when
	// the jump did not provide it, and keep every other acquired cookie.
	if cookies["p_skey"] == "" {
		psKey, err := m.getPSKey(ctx, domain, epoch.ps)
		if err != nil {
			if result.err != nil {
				return nil, nil, errors.Join(result.err, err)
			}
			return nil, nil, err
		}
		setCookie("p_skey", psKey)
	}
	// Existing Acidify web callers also expect the composed skey and identity
	// fields. Fill only missing values; cookies acquired from the chain win.
	if cookies["skey"] == "" {
		skey, err := m.getSKey(ctx, epoch.skey, client)
		if err != nil {
			if result.err != nil {
				return nil, nil, errors.Join(result.err, err)
			}
			return nil, nil, err
		}
		setCookie("skey", skey)
	}
	if cookies["p_uin"] == "" {
		setCookie("p_uin", "o"+uin)
	}
	if cookies["uin"] == "" {
		setCookie("uin", uin)
	}
	// A terminal chain error is deliberately ignored once the required cookies
	// are available: later unreachable hops must not discard valid credentials.
	return cookies, order, nil
}

// GetCookies tries a domain-specific ptlogin jump before using the OIDB PSKey
// fallback. The returned map retains every acquired cookie and fills only the
// legacy composed fields that are missing.
func (m *Manager) GetCookies(ctx context.Context, domain string) (map[string]string, error) {
	cookies, _, err := m.getCookies(ctx, domain)
	return cookies, err
}

// GetOrderedCookies is the ordered counterpart of GetCookies. It preserves
// Set-Cookie insertion order across the jump chain, then appends composed
// fields in fallback order. A replacement keeps its original position.
func (m *Manager) GetOrderedCookies(ctx context.Context, domain string) ([]http.Cookie, error) {
	cookies, order, err := m.getCookies(ctx, domain)
	if err != nil {
		return nil, err
	}
	ordered := make([]http.Cookie, 0, len(cookies))
	seen := make(map[string]bool, len(cookies))
	for _, name := range order {
		if value, exists := cookies[name]; exists && !seen[name] {
			ordered = append(ordered, http.Cookie{Name: name, Value: value})
			seen[name] = true
		}
	}
	// The collector and composer maintain order for every entry. Keep a
	// deterministic fallback if a future internal path adds only to the map.
	extra := make([]string, 0, len(cookies)-len(ordered))
	for name := range cookies {
		if !seen[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	for _, name := range extra {
		ordered = append(ordered, http.Cookie{Name: name, Value: cookies[name]})
	}
	return ordered, nil
}

// CookieHeader serializes cookies in the same insertion order exposed by
// GetOrderedCookies rather than imposing a preferred-name or lexical order.
func (m *Manager) CookieHeader(ctx context.Context, domain string) (string, error) {
	cookies, err := m.GetOrderedCookies(ctx, domain)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(cookies))
	for _, cookie := range cookies {
		parts = append(parts, cookie.Name+"="+cookie.Value)
	}
	return strings.Join(parts, "; "), nil
}
