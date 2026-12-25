package sign

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

const maxSignRequestBodySize = 1 << 20

func validSignCommand(command string) bool {
	if len(command) == 0 || len(command) > 256 {
		return false
	}
	for _, r := range command {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-' {
			continue
		}
		return false
	}
	return true
}

// AuthenticatedLegacySignProvider implements the versioned legacy HTTP
// contract used by NeoLuna's local signer: POST {cmd,seq,src} with a bearer
// token, and require {version,value:{sign,token,extra}} in return.
//
// Unlike UrlSignProvider, this provider deliberately requires a protocol
// version and does not require the unrelated legacy platform field. The URL is
// the complete request URL; no path is appended.
type AuthenticatedLegacySignProvider struct {
	signURL         *url.URL
	token           string
	protocolVersion string
	qua             string
	client          *http.Client
	bareLoaderOnly  bool
}

var _ SignProvider = (*AuthenticatedLegacySignProvider)(nil)

// NewAuthenticatedLegacySignProvider constructs a bounded, authenticated
// legacy provider. Plain HTTP is accepted only for literal loopback hosts or
// localhost; remote providers must use HTTPS. An optional HTTP client is copied
// and redirect handling is always disabled. A zero client timeout receives
// DefaultSignProviderTimeout.
func NewAuthenticatedLegacySignProvider(rawURL, token, protocolVersion, qua string, clients ...*http.Client) (*AuthenticatedLegacySignProvider, error) {
	signURL, err := parseSignURL(rawURL)
	if err != nil {
		return nil, err
	}
	if !validBearerToken(token) {
		return nil, errors.New("sign: a printable, non-empty bearer token is required")
	}
	if protocolVersion == "" || strings.TrimSpace(protocolVersion) != protocolVersion {
		return nil, errors.New("sign: a protocol version is required")
	}
	if strings.TrimSpace(qua) != qua || containsControl(qua) {
		return nil, errors.New("sign: invalid QUA")
	}
	client, err := httpClient(clients)
	if err != nil {
		return nil, err
	}
	return &AuthenticatedLegacySignProvider{
		signURL: signURL, token: token, protocolVersion: protocolVersion,
		qua: qua, client: client,
	}, nil
}

// NewBareLoaderAuthenticatedLegacySignProvider constructs an explicitly offline
// research provider. It requires the pure scope header, forbids unsigned
// fallback and is rejected by client.NewPC.
func NewBareLoaderAuthenticatedLegacySignProvider(rawURL, token, protocolVersion, qua string, clients ...*http.Client) (*AuthenticatedLegacySignProvider, error) {
	provider, err := NewAuthenticatedLegacySignProvider(rawURL, token, protocolVersion, qua, clients...)
	if err != nil {
		return nil, err
	}
	provider.bareLoaderOnly = true
	return provider, nil
}

// BareLoaderOnly reports the immutable construction-time session restriction.
func (p *AuthenticatedLegacySignProvider) BareLoaderOnly() bool {
	return p != nil && p.bareLoaderOnly
}

// Sign signs whitelisted commands for the QUA's PC platform. A command outside
// the platform whitelist returns (nil, nil), which is an explicit
// unsigned-by-policy result. Unknown QUA platforms fail closed by requesting a
// signature for every command.
func (p *AuthenticatedLegacySignProvider) Sign(ctx context.Context, cmd string, seq int32, src []byte) (*SignResult, error) {
	result, err := p.sign(ctx, cmd, seq, src)
	if p.bareLoaderOnly && err != nil {
		return nil, &SessionUnsupportedError{Cause: err}
	}
	return result, err
}

func (p *AuthenticatedLegacySignProvider) sign(ctx context.Context, cmd string, seq int32, src []byte) (*SignResult, error) {
	if ctx == nil || !validSignCommand(cmd) || len(src) > maxSignRequestBodySize {
		return nil, errors.New("sign: invalid legacy signing request")
	}
	if strings.HasPrefix(p.qua, "V1_LNX_") {
		if _, ok := linuxCommandWhitelist[cmd]; !ok {
			return nil, nil
		}
	}
	if strings.HasPrefix(p.qua, "V1_MAC_") {
		if _, ok := macCommandWhitelist[cmd]; !ok {
			return nil, nil
		}
	}
	body, err := marshalRequest(urlSignRequest{Cmd: cmd, Seq: seq, Src: lowerHex(src)})
	if err != nil {
		return nil, errors.New("sign: could not encode legacy signing request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.signURL.String(), bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("sign: could not create legacy signing request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.token)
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
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &UrlSignError{Message: statusDescription(resp.StatusCode), Code: resp.StatusCode}
	}
	var response authenticatedLegacySignResponse
	if err := decodeHTTPResponseLimit(resp, maxAuthenticatedLegacyResponseBodySize, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 {
		return nil, &UrlSignError{Message: "sign service rejected request", Code: response.Code}
	}
	if response.Version != p.protocolVersion {
		return nil, ErrVersionMismatch
	}
	signature, err := decodeHexValue("sign", response.Value.Sign)
	if err != nil {
		return nil, err
	}
	if len(signature) == 0 {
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
	return &SignResult{Sign: signature, Token: token, Extra: extra}, nil
}

type authenticatedLegacySignResponse struct {
	Code    int
	Version string
	Value   *urlSignValue
}

func (r *authenticatedLegacySignResponse) UnmarshalJSON(data []byte) error {
	fields, err := decodeResponseObject(data)
	if err != nil {
		return err
	}
	code, err := defaultResponseField(fields, "code", int32(0))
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
	*r = authenticatedLegacySignResponse{Code: int(code), Version: version, Value: &value}
	return nil
}

func validBearerToken(token string) bool {
	if token == "" || strings.TrimSpace(token) != token {
		return false
	}
	for _, r := range token {
		if r < 0x21 || r > 0x7e {
			return false
		}
	}
	return true
}

func containsControl(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
