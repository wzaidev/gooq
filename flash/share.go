package flash

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

const maxSharePageSize = 2 * 1024 * 1024

var (
	schemePattern    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	sharePathPattern = regexp.MustCompile(`^/q/([^/]+)/?$`)
	filesetIDPattern = regexp.MustCompile(`fileset_id\\?"\s*:\s*\\?"([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)
)

// OfficialShareURL validates a plain share code or the production qfile.qq.com
// HTTPS share URL and returns its canonical form. Non-production hosts,
// redirects, credentials, encoded separators and non-default ports are rejected.
func OfficialShareURL(input string) (string, error) {
	value := strings.TrimSpace(input)
	if value == "" {
		return "", errors.New("flash: get fileset ID: share code is empty")
	}
	code := value
	if schemePattern.MatchString(value) || strings.HasPrefix(value, "//") {
		parsed, err := url.Parse(value)
		if err != nil {
			return "", fmt.Errorf("flash: get fileset ID: expected an official QQ share URL: %w", err)
		}
		port := parsed.Port()
		if !strings.EqualFold(parsed.Scheme, "https") || !strings.EqualFold(parsed.Hostname(), "qfile.qq.com") ||
			(port != "" && port != "443") || parsed.User != nil {
			return "", errors.New("flash: get fileset ID: expected an official QQ share URL")
		}
		match := sharePathPattern.FindStringSubmatch(parsed.EscapedPath())
		if match == nil {
			return "", errors.New("flash: get fileset ID: expected an official QQ share URL")
		}
		code, err = url.PathUnescape(match[1])
		if err != nil {
			return "", fmt.Errorf("flash: get fileset ID: invalid share code: %w", err)
		}
	}
	// JavaScript's code.length counts UTF-16 code units, including surrogate
	// pairs as two; preserve the same 256-unit share-code limit.
	if len(utf16.Encode([]rune(code))) > 256 {
		return "", errors.New("flash: get fileset ID: invalid share code")
	}
	for _, character := range code {
		if character <= 0x20 || character == 0x7f || strings.ContainsRune("/\\?#", character) {
			return "", errors.New("flash: get fileset ID: invalid share code")
		}
	}
	return DefaultShareOrigin + "/q/" + url.PathEscape(code), nil
}

// GetFilesetIDByCode reads the public production share page without following
// redirects and extracts its embedded fileset_id. The page is capped at 2 MiB.
func (c *Client) GetFilesetIDByCode(ctx context.Context, shareCode string) (body string, err error) {
	if ctx == nil {
		return "", errors.New("flash: nil share-page context")
	}
	requestURL, err := OfficialShareURL(shareCode)
	if err != nil {
		return "", err
	}
	timeout := DefaultShareTimeout
	if c != nil && c.ShareTimeout != 0 {
		timeout = c.ShareTimeout
	}
	if timeout < 0 {
		return "", errors.New("flash: negative share-page timeout")
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return "", fmt.Errorf("flash: create share-page request: %w", err)
	}
	baseClient := http.DefaultClient
	if c != nil && c.HTTPClient != nil {
		baseClient = c.HTTPClient
	}
	client := *baseClient
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("flash: share-page request: %w", err)
	}
	if response == nil || response.Body == nil {
		return "", errors.New("flash: share page returned an empty HTTP response")
	}
	defer func() {
		if closeErr := response.Body.Close(); err == nil && closeErr != nil {
			body = ""
			err = fmt.Errorf("flash: close share page: %w", closeErr)
		}
	}()
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		return "", errors.New("flash: get fileset ID: share page redirect is not allowed")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("flash: get fileset ID: HTTP %s", response.Status)
	}
	if declared := response.Header.Get("Content-Length"); declared != "" {
		if !regexp.MustCompile(`^\d+$`).MatchString(declared) {
			return "", errors.New("flash: get fileset ID: invalid response length")
		}
		length, parseErr := strconv.ParseInt(declared, 10, 64)
		if parseErr != nil {
			return "", errors.New("flash: get fileset ID: invalid response length")
		}
		if length > maxSharePageSize {
			return "", errors.New("flash: get fileset ID: share page too large")
		}
	}
	if response.ContentLength > maxSharePageSize {
		return "", errors.New("flash: get fileset ID: share page too large")
	}
	page, err := readBounded(&contextReader{ctx: ctx, reader: response.Body}, maxSharePageSize)
	if errors.Is(err, errResponseTooLarge) {
		return "", errors.New("flash: get fileset ID: share page too large")
	}
	if err != nil {
		return "", fmt.Errorf("flash: get fileset ID: read share page: %w", err)
	}
	match := filesetIDPattern.FindSubmatch(page)
	if match == nil {
		return "", errors.New("flash: get fileset ID: fileset_id not found in share page")
	}
	return string(match[1]), nil
}
