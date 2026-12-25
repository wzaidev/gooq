package sign

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// LagrangeUrlSignProvider implements the Lagrange V2 Sign API.
type LagrangeUrlSignProvider struct {
	signURL         *url.URL
	token           string
	uin             int64
	guid            string
	qua             string
	isLinuxQUA      bool
	isMacQUA        bool
	protocolVersion string
	client          *http.Client
	bareLoaderOnly  bool
}

var _ SignProvider = (*LagrangeUrlSignProvider)(nil)

// NewLagrangeUrlSignProvider constructs a Lagrange V2 URL sign provider. GUID
// must be 16 bytes of hexadecimal and QUA must be non-empty. An optional HTTP
// client may configure timeouts, proxies, or transport behavior; it is copied,
// redirects are disabled and a zero timeout receives DefaultSignProviderTimeout.
func NewLagrangeUrlSignProvider(rawURL, token string, uin int64, guid, qua string, clients ...*http.Client) (*LagrangeUrlSignProvider, error) {
	signURL, err := parseSignURL(rawURL)
	if err != nil {
		return nil, err
	}
	if token != "" && !validBearerToken(token) {
		return nil, errors.New("sign: invalid bearer token")
	}
	decodedGUID, err := hex.DecodeString(guid)
	if err != nil || len(decodedGUID) != 16 {
		return nil, errors.New("sign: GUID must contain exactly 16 bytes of hexadecimal")
	}
	if uin < 0 {
		return nil, errors.New("sign: UIN must not be negative")
	}
	if qua == "" || strings.TrimSpace(qua) != qua || containsControl(qua) {
		return nil, errors.New("sign: a valid QUA is required")
	}
	client, err := httpClient(clients)
	if err != nil {
		return nil, err
	}
	return &LagrangeUrlSignProvider{
		signURL:         signURL,
		token:           token,
		uin:             uin,
		guid:            guid,
		qua:             qua,
		isLinuxQUA:      strings.HasPrefix(qua, "V1_LNX_"),
		isMacQUA:        strings.HasPrefix(qua, "V1_MAC_"),
		protocolVersion: protocolVersionFromQUA(qua),
		client:          client,
	}, nil
}

// NewBareLoaderLagrangeUrlSignProvider constructs an explicitly offline
// research provider. It requires the pure scope header, forbids unsigned
// fallback and is rejected by client.NewPC.
func NewBareLoaderLagrangeUrlSignProvider(rawURL, token string, uin int64, guid, qua string, clients ...*http.Client) (*LagrangeUrlSignProvider, error) {
	provider, err := NewLagrangeUrlSignProvider(rawURL, token, uin, guid, qua, clients...)
	if err != nil {
		return nil, err
	}
	provider.bareLoaderOnly = true
	return provider, nil
}

// BareLoaderOnly reports the immutable construction-time session restriction.
func (p *LagrangeUrlSignProvider) BareLoaderOnly() bool {
	return p != nil && p.bareLoaderOnly
}

var pcQUAPattern = regexp.MustCompile(`^V1_(?:WIN|LNX|MAC)_NQ_([0-9]+(?:\.[0-9]+)*)_([0-9]+)_GW_B$`)

func protocolVersionFromQUA(qua string) string {
	matches := pcQUAPattern.FindStringSubmatch(qua)
	if matches == nil {
		return ""
	}
	return matches[1] + "-" + matches[2]
}

// Sign signs a command through api/sign/sec-sign below the configured URL.
// Linux and Mac QUAs use their respective command whitelists. Other QUAs are
// not filtered, matching Acidify's PC provider.
func (p *LagrangeUrlSignProvider) Sign(ctx context.Context, cmd string, seq int32, src []byte) (*SignResult, error) {
	result, err := p.sign(ctx, cmd, seq, src)
	if p.bareLoaderOnly && err != nil {
		return nil, &SessionUnsupportedError{Cause: err}
	}
	return result, err
}

func (p *LagrangeUrlSignProvider) sign(ctx context.Context, cmd string, seq int32, src []byte) (*SignResult, error) {
	if ctx == nil || !validSignCommand(cmd) || len(src) > maxSignRequestBodySize {
		return nil, errors.New("sign: invalid Lagrange signing request")
	}
	if p.isLinuxQUA {
		if _, ok := linuxCommandWhitelist[cmd]; !ok {
			return nil, nil
		}
	}
	if p.isMacQUA {
		if _, ok := macCommandWhitelist[cmd]; !ok {
			return nil, nil
		}
	}

	body, err := marshalRequest(lagrangeUrlSignRequest{
		Command: cmd,
		Seq:     seq,
		Body:    lowerHex(src),
		UIN:     p.uin,
		GUID:    p.guid,
		QUA:     p.qua,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, appendPathSegments(p.signURL, "api", "sign", "sec-sign"), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("sign: create Lagrange sign request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if p.token != "" {
		req.Header.Set("Authorization", "Bearer "+p.token)
	}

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

	var response lagrangeUrlSignResponse
	if err := decodeResponse(resp.Body, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 {
		return nil, &UrlSignError{Message: "sign service rejected request", Code: response.Code}
	}
	if response.HasVersion && (p.protocolVersion == "" || response.Version != p.protocolVersion) {
		return nil, ErrVersionMismatch
	}
	if response.Value == nil {
		return nil, &UrlSignError{Message: "sign service returned no signature", Code: response.Code}
	}

	sign, err := decodeHexValue("sec_sign", response.Value.Sign)
	if err != nil {
		return nil, err
	}
	if len(sign) == 0 {
		return nil, ErrEmptySignature
	}
	token, err := decodeHexValue("sec_token", response.Value.Token)
	if err != nil {
		return nil, err
	}
	extra, err := decodeHexValue("sec_extra", response.Value.Extra)
	if err != nil {
		return nil, err
	}
	return &SignResult{Sign: sign, Token: token, Extra: extra}, nil
}

type lagrangeUrlSignRequest struct {
	Command string `json:"command"`
	Seq     int32  `json:"seq"`
	Body    string `json:"body"`
	UIN     int64  `json:"uin"`
	GUID    string `json:"guid"`
	QUA     string `json:"qua"`
}

type lagrangeUrlSignResponse struct {
	Code       int
	Message    *string
	Version    string
	HasVersion bool
	Value      *lagrangeUrlSignValue
}

type lagrangeUrlSignValue struct {
	Sign  *string `json:"sec_sign"`
	Token *string `json:"sec_token"`
	Extra *string `json:"sec_extra"`
}

func (r *lagrangeUrlSignResponse) UnmarshalJSON(data []byte) error {
	fields, err := decodeResponseObject(data)
	if err != nil {
		return err
	}
	code, err := defaultResponseField(fields, "code", int32(0))
	if err != nil {
		return err
	}
	message, err := nullableResponseField[string](fields, "message")
	if err != nil {
		return err
	}
	version, err := defaultResponseField(fields, "version", "")
	if err != nil {
		return err
	}
	_, hasVersion := fields["version"]
	value, err := nullableResponseField[lagrangeUrlSignValue](fields, "value")
	if err != nil {
		return err
	}
	*r = lagrangeUrlSignResponse{
		Code: int(code), Message: message, Version: version, HasVersion: hasVersion, Value: value,
	}
	return nil
}

func (v *lagrangeUrlSignValue) UnmarshalJSON(data []byte) error {
	fields, err := decodeResponseObject(data)
	if err != nil {
		return err
	}
	sign, err := requiredResponseField[string](fields, "sec_sign")
	if err != nil {
		return err
	}
	token, err := requiredResponseField[string](fields, "sec_token")
	if err != nil {
		return err
	}
	extra, err := requiredResponseField[string](fields, "sec_extra")
	if err != nil {
		return err
	}
	*v = lagrangeUrlSignValue{Sign: &sign, Token: &token, Extra: &extra}
	return nil
}
