package ticket

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	// DefaultCookieHopTimeout bounds each request, including draining its body.
	DefaultCookieHopTimeout = 8 * time.Second
	maxCookieRedirects      = 5
)

// ErrCookieRedirectLimit reports that the initial response and five redirect
// hops were consumed without reaching a non-redirect response.
var ErrCookieRedirectLimit = errors.New("ticket: cookie redirect limit exceeded")

// CookieCollectionOptions controls ptlogin cookie collection.
type CookieCollectionOptions struct {
	// HopTimeout applies independently to every request and its response body.
	// Zero uses DefaultCookieHopTimeout.
	HopTimeout time.Duration
}

type cookieCollectionResult struct {
	cookies    map[string]string
	order      []string
	statusCode int
	err        error
}

func (r *cookieCollectionResult) setCookie(name, value string) {
	if _, exists := r.cookies[name]; !exists {
		r.order = append(r.order, name)
	}
	// Like a JavaScript object, replacing a property does not change its
	// original insertion position.
	r.cookies[name] = value
}

// CollectCookies collects Set-Cookie headers from the initial URL and at most
// five manually followed redirect hops. Relative locations are resolved against
// the URL that produced them, and every response body is drained before the
// next hop. The supplied client is shallow-cloned and never follows redirects
// itself.
//
// The returned map is always non-nil. On timeout, cancellation, redirect-limit,
// malformed-redirect, body, or transport errors it contains all cookies acquired
// before the failure, together with the terminal error. Callers can therefore
// fail open with partial credentials without treating the chain as complete.
// Later Set-Cookie headers replace earlier cookies with the same name while
// retaining their initial insertion position internally for ordered consumers.
func CollectCookies(ctx context.Context, client *http.Client, rawURL string, options CookieCollectionOptions) (map[string]string, error) {
	result := collectCookieChain(ctx, client, rawURL, options)
	return result.cookies, result.err
}

func collectCookieChain(ctx context.Context, client *http.Client, rawURL string, options CookieCollectionOptions) (result cookieCollectionResult) {
	result.cookies = make(map[string]string)
	if options.HopTimeout < 0 {
		result.err = errors.New("ticket: cookie hop timeout must not be negative")
		return result
	}
	hopTimeout := options.HopTimeout
	if hopTimeout == 0 {
		hopTimeout = DefaultCookieHopTimeout
	}
	current, err := url.Parse(rawURL)
	if err != nil {
		result.err = fmt.Errorf("ticket: parse cookie URL: %w", err)
		return result
	}
	if client == nil {
		client = http.DefaultClient
	}
	clone := *client
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	for redirects := 0; ; {
		hopCtx, cancel := context.WithTimeout(ctx, hopTimeout)
		req, err := http.NewRequestWithContext(hopCtx, http.MethodGet, current.String(), nil)
		if err != nil {
			cancel()
			result.err = fmt.Errorf("ticket: create cookie request: %w", err)
			return result
		}
		resp, err := clone.Do(req)
		if err != nil {
			cancel()
			result.err = err
			return result
		}

		result.statusCode = resp.StatusCode
		for _, cookie := range resp.Cookies() {
			if cookie.Name != "" {
				result.setCookie(cookie.Name, cookie.Value)
			}
		}

		var drainErr error
		if resp.Body != nil {
			_, drainErr = io.Copy(io.Discard, resp.Body)
			closeErr := resp.Body.Close()
			if drainErr == nil {
				drainErr = closeErr
			}
		}
		hopErr := hopCtx.Err()
		cancel()
		if drainErr != nil {
			result.err = fmt.Errorf("ticket: drain cookie response: %w", drainErr)
			return result
		}
		if hopErr != nil {
			result.err = hopErr
			return result
		}

		location := resp.Header.Get("Location")
		if !isCookieRedirect(resp.StatusCode) || location == "" {
			return result
		}
		if redirects >= maxCookieRedirects {
			result.err = fmt.Errorf("%w after %d redirects", ErrCookieRedirectLimit, redirects)
			return result
		}
		next, err := current.Parse(location)
		if err != nil {
			result.err = fmt.Errorf("ticket: parse cookie redirect location: %w", err)
			return result
		}
		redirects++
		current = next
	}
}

func isCookieRedirect(statusCode int) bool {
	switch statusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}
