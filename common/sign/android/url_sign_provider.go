package android

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"

	commonsign "github.com/wzaidev/gooq/common/sign"
)

// UrlSignProvider implements the current Android JSON-over-HTTP sign API.
type UrlSignProvider struct {
	base   *url.URL
	client *http.Client
}

var _ SignProvider = (*UrlSignProvider)(nil)

// NewUrlSignProvider constructs a current Android URL sign provider. An
// optional HTTP client may configure timeouts, proxies, or transport behavior.
func NewUrlSignProvider(rawURL string, clients ...*http.Client) (*UrlSignProvider, error) {
	base, err := parseSignURL(rawURL)
	if err != nil {
		return nil, err
	}
	client, err := httpClient(clients)
	if err != nil {
		return nil, err
	}
	return &UrlSignProvider{base: base, client: client}, nil
}

// Sign signs a command through POST $BASE/sign.
func (p *UrlSignProvider) Sign(ctx context.Context, uin int64, cmd string, buffer []byte, guid string, seq int32, version, qua string) (*SignResult, error) {
	body, err := marshalRequest(urlSignRequest{
		UIN:     uin,
		Cmd:     cmd,
		Buffer:  hex.EncodeToString(buffer),
		GUID:    guid,
		Seq:     seq,
		Version: version,
		QUA:     qua,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, appendPathSegments(p.base, "sign"), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("sign/android: create sign request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, signRequestError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, commonsign.ErrRedirect
	}
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode)
	}
	var response serviceResponse[urlSignValue]
	if err := decodeResponse(resp.Body, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 || response.Data == nil {
		return nil, &UrlSignError{Message: "sign service rejected request", Code: response.Code}
	}
	return response.Data.result()
}

// Energy retrieves TLV 0x544 material through POST $BASE/energy.
func (p *UrlSignProvider) Energy(ctx context.Context, uin int64, data, guid, ver, version, qua string) ([]byte, error) {
	body, err := marshalRequest(urlEnergyRequest{
		UIN:     uin,
		Data:    data,
		GUID:    guid,
		Ver:     ver,
		Version: version,
		QUA:     qua,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, appendPathSegments(p.base, "energy"), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("sign/android: create energy request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, signRequestError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, commonsign.ErrRedirect
	}
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode)
	}
	var response serviceResponse[string]
	if err := decodeResponse(resp.Body, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 || response.Data == nil {
		return nil, &UrlSignError{Message: "sign service rejected request", Code: response.Code}
	}
	return decodeHexValue("data", response.Data)
}

// GetDebugXwid retrieves TLV 0x553 material through POST $BASE/get_tlv553.
func (p *UrlSignProvider) GetDebugXwid(ctx context.Context, uin int64, data, guid, version, qua string) ([]byte, error) {
	body, err := marshalRequest(urlDebugXwidRequest{
		UIN:     uin,
		Data:    data,
		GUID:    guid,
		Version: version,
		QUA:     qua,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, appendPathSegments(p.base, "get_tlv553"), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("sign/android: create DebugXwid request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, signRequestError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, commonsign.ErrRedirect
	}
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode)
	}
	var response serviceResponse[string]
	if err := decodeResponse(resp.Body, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 || response.Data == nil {
		return nil, &UrlSignError{Message: "sign service rejected request", Code: response.Code}
	}
	return decodeHexValue("data", response.Data)
}

type urlSignRequest struct {
	UIN     int64  `json:"uin"`
	Cmd     string `json:"cmd"`
	Buffer  string `json:"buffer"`
	GUID    string `json:"guid"`
	Seq     int32  `json:"seq"`
	Version string `json:"version"`
	QUA     string `json:"qua"`
}

type urlEnergyRequest struct {
	UIN     int64  `json:"uin"`
	Data    string `json:"data"`
	GUID    string `json:"guid"`
	Ver     string `json:"ver"`
	Version string `json:"version"`
	QUA     string `json:"qua"`
}

type urlDebugXwidRequest struct {
	UIN     int64  `json:"uin"`
	Data    string `json:"data"`
	GUID    string `json:"guid"`
	Version string `json:"version"`
	QUA     string `json:"qua"`
}
