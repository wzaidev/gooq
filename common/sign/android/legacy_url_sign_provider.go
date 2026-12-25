package android

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	commonsign "github.com/wzaidev/gooq/common/sign"
)

const legacyDebugXwidHex = "0A93010A9001413441393532384243323537343030303644314445303543333538313245363041454239333935424444364433323731454644454542394634304536383734313141444439393835353341364436414132413433363637373839463746424236333442443444443031443436353735323238373339393032373836443445384333313241443631444346424537413246"

var legacyDebugXwid = func() []byte {
	value, err := hex.DecodeString(legacyDebugXwidHex)
	if err != nil {
		panic(err)
	}
	return value
}()

// LegacyUrlSignProvider implements the older form/query Android sign API,
// including device registration and its single automatic retry.
type LegacyUrlSignProvider struct {
	base         *url.URL
	fullVersion  string
	fekitVersion string
	androidID    string
	qimei36      string
	client       *http.Client
	basicAuth    string
}

var _ SignProvider = (*LegacyUrlSignProvider)(nil)

// NewLegacyUrlSignProvider constructs a legacy Android sign provider. If the
// URL contains both a non-empty username and password, Basic authentication is
// performed after a 401 challenge, matching Ktor's default Auth behavior.
func NewLegacyUrlSignProvider(rawURL, fullVersion, fekitVersion, androidID, qimei36 string, clients ...*http.Client) (*LegacyUrlSignProvider, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("sign/android: invalid legacy provider URL")
	}
	userinfo := parsed.User
	parsed.User = nil
	base, err := parseSignURL(parsed.String())
	if err != nil {
		return nil, err
	}
	client, err := httpClient(clients)
	if err != nil {
		return nil, err
	}
	provider := &LegacyUrlSignProvider{
		base:         base,
		fullVersion:  fullVersion,
		fekitVersion: fekitVersion,
		androidID:    androidID,
		qimei36:      qimei36,
		client:       client,
	}
	if userinfo != nil {
		username := userinfo.Username()
		password, _ := userinfo.Password()
		if username != "" && password != "" {
			provider.basicAuth = "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
		}
	}
	return provider, nil
}

// Sign signs through POST $BASE/sign using an ordered form body. The version
// argument is accepted for interface compatibility; legacy requests use the
// provider's fullVersion instead.
func (p *LegacyUrlSignProvider) Sign(ctx context.Context, uin int64, cmd string, buffer []byte, guid string, seq int32, version, qua string) (*SignResult, error) {
	return p.signInternal(ctx, uin, cmd, buffer, guid, seq, qua, true)
}

func (p *LegacyUrlSignProvider) signInternal(ctx context.Context, uin int64, cmd string, buffer []byte, guid string, seq int32, qua string, allowRegisterRetry bool) (*SignResult, error) {
	form := encodeParameters([]parameter{
		{name: "ver", value: p.fullVersion},
		{name: "fekit_ver", value: p.fekitVersion},
		{name: "qua", value: qua},
		{name: "uin", value: fmt.Sprintf("%d", uin)},
		{name: "cmd", value: cmd},
		{name: "seq", value: fmt.Sprintf("%d", seq)},
		{name: "android_id", value: p.androidID},
		{name: "qimei36", value: p.qimei36},
		{name: "buffer", value: hex.EncodeToString(buffer)},
		{name: "guid", value: guid},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, appendPathSegments(p.base, "sign"), strings.NewReader(form))
	if err != nil {
		return nil, fmt.Errorf("sign/android: create legacy sign request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.do(req)
	if err != nil {
		return nil, fmt.Errorf("sign/android: legacy sign request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, commonsign.ErrRedirect
	}
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode)
	}
	var body serviceResponse[urlSignValue]
	if err := decodeResponse(resp.Body, &body); err != nil {
		return nil, err
	}
	if body.Code == 1 && allowRegisterRetry && strings.Contains(body.Msg, "Uin is not registered.") {
		registered, err := p.register(ctx, uin, guid)
		if err != nil {
			return nil, err
		}
		if registered {
			return p.signInternal(ctx, uin, cmd, buffer, guid, seq, qua, false)
		}
	}
	if body.Data == nil || body.Code != 0 {
		return nil, &UrlSignError{Message: "sign service rejected request", Code: body.Code}
	}
	return body.Data.result()
}

// Energy retrieves TLV 0x544 material through GET $BASE/energy. The legacy API
// names the application version "ver" and the WtLogin SDK version "version".
func (p *LegacyUrlSignProvider) Energy(ctx context.Context, uin int64, data, guid, ver, version, qua string) ([]byte, error) {
	return p.energyInternal(ctx, uin, data, guid, ver, version, true)
}

func (p *LegacyUrlSignProvider) energyInternal(ctx context.Context, uin int64, data, guid, ver, version string, allowRegisterRetry bool) ([]byte, error) {
	req, err := p.newQueryRequest(ctx, "energy", []parameter{
		{name: "ver", value: version},
		{name: "fekit_ver", value: p.fekitVersion},
		{name: "uin", value: fmt.Sprintf("%d", uin)},
		{name: "data", value: data},
		{name: "android_id", value: p.androidID},
		{name: "qimei36", value: p.qimei36},
		{name: "guid", value: guid},
		{name: "version", value: ver},
	})
	if err != nil {
		return nil, fmt.Errorf("sign/android: create legacy energy request: %w", err)
	}
	resp, err := p.do(req)
	if err != nil {
		return nil, fmt.Errorf("sign/android: legacy energy request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, commonsign.ErrRedirect
	}
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode)
	}
	var body serviceResponse[string]
	if err := decodeResponse(resp.Body, &body); err != nil {
		return nil, err
	}
	if body.Code == 1 && allowRegisterRetry && strings.Contains(body.Msg, "Uin is not registered.") {
		registered, err := p.register(ctx, uin, guid)
		if err != nil {
			return nil, err
		}
		if registered {
			return p.energyInternal(ctx, uin, data, guid, ver, version, false)
		}
	}
	if body.Data == nil || body.Code != 0 {
		return nil, &UrlSignError{Message: "sign service rejected request", Code: body.Code}
	}
	return decodeHexValue("data", body.Data)
}

// GetDebugXwid returns the fixed legacy TLV 0x553 value without making a
// request. Each call returns an independent byte slice.
func (p *LegacyUrlSignProvider) GetDebugXwid(_ context.Context, _ int64, _, _, _, _ string) ([]byte, error) {
	result := make([]byte, len(legacyDebugXwid))
	copy(result, legacyDebugXwid)
	return result, nil
}

// RegisterDevice explicitly registers a device through GET $BASE/register.
func (p *LegacyUrlSignProvider) RegisterDevice(ctx context.Context, uin int64, guid string) (bool, error) {
	return p.register(ctx, uin, guid)
}

func (p *LegacyUrlSignProvider) register(ctx context.Context, uin int64, guid string) (bool, error) {
	req, err := p.newQueryRequest(ctx, "register", []parameter{
		{name: "ver", value: p.fullVersion},
		{name: "fekit_ver", value: p.fekitVersion},
		{name: "uin", value: fmt.Sprintf("%d", uin)},
		{name: "android_id", value: p.androidID},
		{name: "qimei36", value: p.qimei36},
		{name: "guid", value: guid},
	})
	if err != nil {
		return false, fmt.Errorf("sign/android: create register request: %w", err)
	}
	resp, err := p.do(req)
	if err != nil {
		return false, fmt.Errorf("sign/android: register request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return false, commonsign.ErrRedirect
	}
	if resp.StatusCode != http.StatusOK {
		return false, statusError(resp.StatusCode)
	}
	var body serviceResponse[json.RawMessage]
	if err := decodeResponse(resp.Body, &body); err != nil {
		return false, err
	}
	return body.Code == 0, nil
}

func (p *LegacyUrlSignProvider) newQueryRequest(ctx context.Context, path string, parameters []parameter) (*http.Request, error) {
	endpoint, err := url.Parse(appendPathSegments(p.base, path))
	if err != nil {
		return nil, err
	}
	query := encodeParameters(parameters)
	if endpoint.RawQuery != "" {
		endpoint.RawQuery += "&" + query
	} else {
		endpoint.RawQuery = query
	}
	return http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
}

func (p *LegacyUrlSignProvider) do(req *http.Request) (*http.Response, error) {
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, signRequestError(req.Context(), err)
	}
	if resp.StatusCode != http.StatusUnauthorized || p.basicAuth == "" || !hasBasicChallenge(resp.Header) {
		return resp, nil
	}
	resp.Body.Close()

	retry := req.Clone(req.Context())
	retry.Header = req.Header.Clone()
	retry.Header.Set("Authorization", p.basicAuth)
	if req.GetBody != nil {
		retry.Body, err = req.GetBody()
		if err != nil {
			return nil, err
		}
	}
	response, err := p.client.Do(retry)
	if err != nil {
		return nil, signRequestError(req.Context(), err)
	}
	return response, nil
}

func hasBasicChallenge(header http.Header) bool {
	for _, value := range header.Values("WWW-Authenticate") {
		for _, challenge := range strings.Split(value, ",") {
			challenge = strings.TrimSpace(challenge)
			if len(challenge) < len("Basic") || !strings.EqualFold(challenge[:len("Basic")], "Basic") {
				continue
			}
			if len(challenge) == len("Basic") || challenge[len("Basic")] == ' ' || challenge[len("Basic")] == '\t' {
				return true
			}
		}
	}
	return false
}

type parameter struct {
	name  string
	value string
}

func encodeParameters(parameters []parameter) string {
	var encoded strings.Builder
	for i, parameter := range parameters {
		if i > 0 {
			encoded.WriteByte('&')
		}
		encoded.WriteString(url.QueryEscape(parameter.name))
		encoded.WriteByte('=')
		encoded.WriteString(url.QueryEscape(parameter.value))
	}
	return encoded.String()
}
