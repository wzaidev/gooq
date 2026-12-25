package sign

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/wzaidev/gooq/common"
)

// UrlSignProvider implements the legacy Lagrange sign API. New integrations
// should use LagrangeUrlSignProvider.
//
// Deprecated: use LagrangeUrlSignProvider for the Lagrange V2 Sign API.
type UrlSignProvider struct {
	signURL        *url.URL
	client         *http.Client
	bareLoaderOnly bool
}

var _ SignProvider = (*UrlSignProvider)(nil)

// NewUrlSignProvider constructs a legacy URL sign provider. An optional HTTP
// client may configure timeouts, proxies, or transport behavior; it is copied,
// redirects are disabled and a zero timeout receives DefaultSignProviderTimeout.
func NewUrlSignProvider(rawURL string, clients ...*http.Client) (*UrlSignProvider, error) {
	signURL, err := parseSignURL(rawURL)
	if err != nil {
		return nil, err
	}
	client, err := httpClient(clients)
	if err != nil {
		return nil, err
	}
	return &UrlSignProvider{signURL: signURL, client: client}, nil
}

// NewBareLoaderUrlSignProvider constructs an explicitly offline research
// provider. It requires the pure scope header, forbids unsigned fallback and is
// rejected by client.NewPC; it is not a general QQ Session provider.
func NewBareLoaderUrlSignProvider(rawURL string, clients ...*http.Client) (*UrlSignProvider, error) {
	provider, err := NewUrlSignProvider(rawURL, clients...)
	if err != nil {
		return nil, err
	}
	provider.bareLoaderOnly = true
	return provider, nil
}

// BareLoaderOnly reports the immutable construction-time session restriction.
func (p *UrlSignProvider) BareLoaderOnly() bool { return p != nil && p.bareLoaderOnly }

// Sign signs a command through the configured legacy endpoint. Commands outside
// the Linux whitelist return (nil, nil) without making an HTTP request.
func (p *UrlSignProvider) Sign(ctx context.Context, cmd string, seq int32, src []byte) (*SignResult, error) {
	result, err := p.sign(ctx, cmd, seq, src)
	if p.bareLoaderOnly && err != nil {
		return nil, &SessionUnsupportedError{Cause: err}
	}
	return result, err
}

func (p *UrlSignProvider) sign(ctx context.Context, cmd string, seq int32, src []byte) (*SignResult, error) {
	if _, ok := linuxCommandWhitelist[cmd]; !ok {
		return nil, nil
	}
	if ctx == nil || !validSignCommand(cmd) || len(src) > maxSignRequestBodySize {
		return nil, fmt.Errorf("sign: invalid legacy signing request")
	}

	body, err := marshalRequest(urlSignRequest{
		Cmd: cmd,
		Seq: seq,
		Src: lowerHex(src),
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.signURL.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("sign: create legacy sign request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, signRequestError(ctx, err)
	}
	defer resp.Body.Close()
	if err := validateBareLoaderHTTPResponse(resp, p.bareLoaderOnly); err != nil {
		return nil, err
	}

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, ErrRedirect
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &UrlSignError{Message: statusDescription(resp.StatusCode), Code: resp.StatusCode}
	}

	var response urlSignResponse
	if err := decodeResponse(resp.Body, &response); err != nil {
		return nil, err
	}
	if response.Platform == nil {
		return nil, fmt.Errorf("sign: response is missing %q", "platform")
	}
	if response.Version == nil {
		return nil, fmt.Errorf("sign: response is missing %q", "version")
	}
	if response.Value == nil {
		return nil, fmt.Errorf("sign: response is missing %q", "value")
	}

	sign, err := decodeHexValue("sign", response.Value.Sign)
	if err != nil {
		return nil, err
	}
	if len(sign) == 0 {
		return nil, ErrEmptySignature
	}
	token, err := decodeHexValue("token", response.Value.Token)
	if err != nil {
		return nil, err
	}
	extra, err := decodeHexValue("extra", response.Value.Extra)
	if err != nil {
		return nil, err
	}
	return &SignResult{Sign: sign, Token: token, Extra: extra}, nil
}

// GetAppInfo retrieves app information from the appinfo path below the
// configured legacy endpoint. As in Acidify, a non-200 response returns
// (nil, nil).
func (p *UrlSignProvider) GetAppInfo(ctx context.Context) (*common.AppInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, appendPathSegments(p.signURL, "appinfo"), nil)
	if err != nil {
		return nil, fmt.Errorf("sign: create appinfo request: %w", err)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, signRequestError(ctx, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, ErrRedirect
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	var info common.AppInfo
	if err := decodeResponse(resp.Body, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

type urlSignRequest struct {
	Cmd string `json:"cmd"`
	Seq int32  `json:"seq"`
	Src string `json:"src"`
}

type urlSignResponse struct {
	Platform *string       `json:"platform"`
	Version  *string       `json:"version"`
	Value    *urlSignValue `json:"value"`
}

type urlSignValue struct {
	Sign  *string `json:"sign"`
	Token *string `json:"token"`
	Extra *string `json:"extra"`
}

// UnmarshalJSON matches the Kotlin UrlSignResponse: all three fields are
// required and non-null, while unknown keys are ignored.
func (r *urlSignResponse) UnmarshalJSON(data []byte) error {
	fields, err := decodeResponseObject(data)
	if err != nil {
		return err
	}
	platform, err := requiredResponseField[string](fields, "platform")
	if err != nil {
		return err
	}
	version, err := requiredResponseField[string](fields, "version")
	if err != nil {
		return err
	}
	value, err := requiredResponseField[urlSignValue](fields, "value")
	if err != nil {
		return err
	}
	*r = urlSignResponse{Platform: &platform, Version: &version, Value: &value}
	return nil
}

// UnmarshalJSON prevents encoding/json's case-insensitive fallback from
// accepting a differently-cased key as one of the required sign values.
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

func statusDescription(code int) string {
	if description := http.StatusText(code); description != "" {
		return description
	}
	return "Unknown Status Code"
}
