package sign

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/wzaidev/gooq/signer"
)

// ErrOutcomeUnknown marks a signing request whose outcome may be unknown:
// transport failure, timeout, redirect, malformed response, or a server
// SIGNER_OUTCOME_UNKNOWN error. Callers MUST NOT automatically replay such a
// request.
var ErrOutcomeUnknown = errors.New("sign: GOOQ signer outcome unknown")

var gooqV1LowerHex = regexp.MustCompile(`^[0-9a-f]*$`)

// GooqSignerError is a structured error returned by the GOOQ Signer Protocol
// 1.0 new interface (/gooq/v1/*). It deliberately omits response bodies and
// backend details.
type GooqSignerError struct {
	HTTPStatus int
	Code       string
	Category   string
	Retryable  bool
	Delivery   string
	RequestID  string

	cause error
}

func (e *GooqSignerError) Error() string {
	if e == nil {
		return "gooq signer: <nil>"
	}
	return fmt.Sprintf("gooq signer: %s (%s/%s, http %d)", e.Code, e.Category, e.Delivery, e.HTTPStatus)
}

func (e *GooqSignerError) Unwrap() error {
	if e == nil {
		return nil
	}
	if e.Delivery == "unknown" {
		if e.cause != nil {
			return errors.Join(ErrOutcomeUnknown, e.cause)
		}
		return ErrOutcomeUnknown
	}
	return e.cause
}

// DefiniteNotSent reports that the signer explicitly classified the request
// as not delivered to its signing backend.
func (e *GooqSignerError) DefiniteNotSent() bool {
	return e != nil && e.Delivery == "not_sent"
}

// OutcomeUnknown reports that the request may have reached the signing backend.
func (e *GooqSignerError) OutcomeUnknown() bool {
	return e != nil && e.Delivery == "unknown"
}

// GooqSignerProvider implements the new GOOQ Signer Protocol 1.0 HTTP/JSON
// interface at /gooq/v1/sign.
type GooqSignerProvider struct {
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
	newRequestID    func() (string, error)
}

var _ SignProvider = (*GooqSignerProvider)(nil)

// NewGooqSignerProvider constructs a GOOQ Signer Protocol 1.0 provider.
func NewGooqSignerProvider(rawURL, token string, uin int64, guid, qua string, clients ...*http.Client) (*GooqSignerProvider, error) {
	signURL, err := parseSignURL(rawURL)
	if err != nil {
		return nil, err
	}
	if !validBearerToken(token) {
		return nil, errors.New("sign: invalid bearer token")
	}
	if len(guid) != 32 || !gooqV1LowerHex.MatchString(guid) {
		return nil, errors.New("sign: GUID must be 32 lowercase hexadecimal characters")
	}
	if uin < 0 {
		return nil, errors.New("sign: UIN must not be negative")
	}
	if qua == "" || strings.TrimSpace(qua) != qua || containsControl(qua) {
		return nil, errors.New("sign: a valid QUA is required")
	}
	protocolVersion := protocolVersionFromQUA(qua)
	if protocolVersion == "" {
		return nil, errors.New("sign: GOOQ signer requires a PC QUA with a version")
	}
	client, err := httpClient(clients)
	if err != nil {
		return nil, err
	}
	return &GooqSignerProvider{
		signURL: signURL, token: token, uin: uin, guid: guid, qua: qua,
		isLinuxQUA: strings.HasPrefix(qua, "V1_LNX_"), isMacQUA: strings.HasPrefix(qua, "V1_MAC_"),
		protocolVersion: protocolVersion, client: client, newRequestID: newGooqRequestID,
	}, nil
}

// NewBareLoaderGooqSignerProvider constructs an explicitly scoped research
// provider that requires the pure-backend marker header.
func NewBareLoaderGooqSignerProvider(rawURL, token string, uin int64, guid, qua string, clients ...*http.Client) (*GooqSignerProvider, error) {
	provider, err := NewGooqSignerProvider(rawURL, token, uin, guid, qua, clients...)
	if err != nil {
		return nil, err
	}
	provider.bareLoaderOnly = true
	return provider, nil
}

// BareLoaderOnly reports the immutable research-scope restriction.
func (p *GooqSignerProvider) BareLoaderOnly() bool { return p != nil && p.bareLoaderOnly }

func newGooqRequestID() (string, error) {
	data := make([]byte, 16)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	data[6] = (data[6] & 0x0f) | 0x40
	data[8] = (data[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", data[0:4], data[4:6], data[6:8], data[8:10], data[10:16]), nil
}

func (p *GooqSignerProvider) Sign(ctx context.Context, cmd string, seq int32, src []byte) (*SignResult, error) {
	result, err := p.sign(ctx, cmd, seq, src)
	if p.bareLoaderOnly && err != nil {
		return nil, &SessionUnsupportedError{Cause: err}
	}
	return result, err
}

type gooqV1SignRequest struct {
	Protocol  string       `json:"protocol"`
	RequestID string       `json:"request_id"`
	Profile   string       `json:"profile"`
	Client    gooqV1Client `json:"client"`
	Packet    gooqV1Packet `json:"packet"`
}

type gooqV1Client struct {
	UIN  int64  `json:"uin"`
	GUID string `json:"guid"`
	QUA  string `json:"qua"`
}

type gooqV1Packet struct {
	Command  string `json:"command"`
	Sequence int32  `json:"sequence"`
	BodyHex  string `json:"body_hex"`
}

func (p *GooqSignerProvider) sign(ctx context.Context, cmd string, seq int32, src []byte) (*SignResult, error) {
	if ctx == nil || !validSignCommand(cmd) || len(src) > maxSignRequestBodySize {
		return nil, errors.New("sign: invalid GOOQ signing request")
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
	requestID, err := p.newRequestID()
	if err != nil {
		return nil, errors.New("sign: generate request ID")
	}
	body, err := marshalRequest(gooqV1SignRequest{
		Protocol: signer.GooqSignerProtocolVersion, RequestID: requestID, Profile: p.protocolVersion,
		Client: gooqV1Client{UIN: p.uin, GUID: p.guid, QUA: p.qua},
		Packet: gooqV1Packet{Command: cmd, Sequence: seq, BodyHex: lowerHex(src)},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, appendPathSegments(p.signURL, "gooq", "v1", "sign"), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("sign: create GOOQ sign request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.token)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOutcomeUnknown, signRequestError(ctx, err))
	}
	defer resp.Body.Close()
	if err := validateBareLoaderHTTPResponse(resp, p.bareLoaderOnly); err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, &GooqSignerError{
			HTTPStatus: resp.StatusCode, Code: "REDIRECT_NOT_ALLOWED", Category: "transport",
			Retryable: false, Delivery: "unknown", RequestID: requestID, cause: ErrRedirect,
		}
	}
	responseBytes, err := readResponseBody(resp.Body)
	if err != nil {
		return nil, &GooqSignerError{
			HTTPStatus: resp.StatusCode, Code: "INVALID_RESPONSE", Category: "transport",
			Retryable: false, Delivery: "unknown", RequestID: requestID, cause: err,
		}
	}
	if resp.StatusCode != http.StatusOK {
		fields, err := gooqV1StrictObject(responseBytes, []string{"protocol", "request_id", "status", "error"})
		if err != nil {
			return nil, &GooqSignerError{
				HTTPStatus: resp.StatusCode, Code: "INVALID_RESPONSE", Category: "transport",
				Retryable: false, Delivery: "unknown", RequestID: requestID, cause: err,
			}
		}
		protocol, protocolErr := gooqV1RequiredString(fields, "protocol")
		responseRequestID, requestIDErr := gooqV1RequiredString(fields, "request_id")
		status, statusErr := gooqV1RequiredString(fields, "status")
		errorFields, errorFieldsErr := gooqV1StrictObject(fields["error"], []string{"code", "category", "retryable", "delivery"})
		code, codeErr := gooqV1RequiredString(errorFields, "code")
		category, categoryErr := gooqV1RequiredString(errorFields, "category")
		retryable, retryableErr := gooqV1RequiredBool(errorFields, "retryable")
		delivery, deliveryErr := gooqV1RequiredString(errorFields, "delivery")
		if protocolErr != nil || protocol != signer.GooqSignerProtocolVersion ||
			requestIDErr != nil || (responseRequestID != "" && responseRequestID != requestID) ||
			statusErr != nil || status != "error" || errorFieldsErr != nil ||
			codeErr != nil || code == "" || categoryErr != nil || category == "" ||
			retryableErr != nil || deliveryErr != nil ||
			(delivery != "not_sent" && delivery != "unknown") || (retryable && delivery != "not_sent") {
			return nil, &GooqSignerError{
				HTTPStatus: resp.StatusCode, Code: "INVALID_RESPONSE", Category: "transport",
				Retryable: false, Delivery: "unknown", RequestID: requestID,
				cause: errors.New("malformed GOOQ signer error envelope"),
			}
		}
		return nil, &GooqSignerError{
			HTTPStatus: resp.StatusCode, Code: code, Category: category, Retryable: retryable,
			Delivery: delivery, RequestID: responseRequestID,
		}
	}
	result, err := gooqV1DecodeSignedResponse(responseBytes, requestID, p.protocolVersion)
	if err != nil {
		return nil, &GooqSignerError{
			HTTPStatus: resp.StatusCode, Code: "INVALID_RESPONSE", Category: "transport",
			Retryable: false, Delivery: "unknown", RequestID: requestID, cause: err,
		}
	}
	return result, nil
}

func gooqV1DecodeSignedResponse(data []byte, requestID, profileVersion string) (*SignResult, error) {
	fields, err := gooqV1StrictObject(data, []string{"protocol", "request_id", "status", "profile", "signature"})
	if err != nil {
		return nil, err
	}
	protocol, err := gooqV1RequiredString(fields, "protocol")
	if err != nil || protocol != signer.GooqSignerProtocolVersion {
		return nil, errors.New("invalid protocol")
	}
	echoedID, err := gooqV1RequiredString(fields, "request_id")
	if err != nil || echoedID != requestID {
		return nil, errors.New("request_id mismatch")
	}
	status, err := gooqV1RequiredString(fields, "status")
	if err != nil || status != "signed" {
		return nil, errors.New("invalid status")
	}
	profileFields, err := gooqV1StrictObject(fields["profile"], []string{"version", "module_sha256", "signature_validity"})
	if err != nil {
		return nil, err
	}
	version, versionErr := gooqV1RequiredString(profileFields, "version")
	moduleSHA, shaErr := gooqV1RequiredString(profileFields, "module_sha256")
	validity, validityErr := gooqV1RequiredString(profileFields, "signature_validity")
	if versionErr != nil || version != profileVersion || shaErr != nil || len(moduleSHA) != 64 || !gooqV1LowerHex.MatchString(moduleSHA) ||
		validityErr != nil || validity != "NOT_VERIFIED_WITH_QQ" {
		return nil, errors.New("invalid profile metadata")
	}
	signatureFields, err := gooqV1StrictObject(fields["signature"], []string{"sign_hex", "token_hex", "extra_hex"})
	if err != nil {
		return nil, err
	}
	signHex, err := gooqV1RequiredString(signatureFields, "sign_hex")
	if err != nil {
		return nil, err
	}
	tokenHex, err := gooqV1RequiredString(signatureFields, "token_hex")
	if err != nil {
		return nil, err
	}
	extraHex, err := gooqV1RequiredString(signatureFields, "extra_hex")
	if err != nil {
		return nil, err
	}
	sign, err := gooqV1DecodeHex("sign_hex", signHex)
	if err != nil || len(sign) == 0 || len(sign) > 255 {
		return nil, errors.New("invalid signature")
	}
	token, err := gooqV1DecodeHex("token_hex", tokenHex)
	if err != nil || len(token) > 255 {
		return nil, errors.New("invalid token")
	}
	extra, err := gooqV1DecodeHex("extra_hex", extraHex)
	if err != nil || len(extra) > 255 {
		return nil, errors.New("invalid extra")
	}
	return &SignResult{Sign: sign, Token: token, Extra: extra}, nil
}

func gooqV1DecodeHex(name, value string) ([]byte, error) {
	if len(value)%2 != 0 || !gooqV1LowerHex.MatchString(value) {
		return nil, fmt.Errorf("invalid %s", name)
	}
	decoded, err := hex.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("invalid %s", name)
	}
	return decoded, nil
}

func gooqV1StrictObject(data []byte, required []string) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil {
		return nil, errors.New("expected JSON object")
	}
	if delimiter, ok := opening.(json.Delim); !ok || delimiter != '{' {
		return nil, errors.New("expected JSON object")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, errors.New("invalid JSON key")
		}
		key, ok := token.(string)
		if !ok {
			return nil, errors.New("invalid JSON key")
		}
		if _, exists := fields[key]; exists {
			return nil, errors.New("duplicate JSON key")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, errors.New("invalid JSON value")
		}
		fields[key] = value
	}
	closing, err := decoder.Token()
	if err != nil {
		return nil, errors.New("unterminated JSON object")
	}
	if delimiter, ok := closing.(json.Delim); !ok || delimiter != '}' {
		return nil, errors.New("unterminated JSON object")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("trailing JSON data")
	}
	if len(fields) != len(required) {
		return nil, errors.New("invalid JSON fields")
	}
	for _, key := range required {
		if _, ok := fields[key]; !ok {
			return nil, errors.New("invalid JSON fields")
		}
	}
	return fields, nil
}

func gooqV1RequiredString(fields map[string]json.RawMessage, name string) (string, error) {
	raw, ok := fields[name]
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", errors.New("missing string field")
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", errors.New("invalid string field")
	}
	return value, nil
}

func gooqV1RequiredBool(fields map[string]json.RawMessage, name string) (bool, error) {
	raw, ok := fields[name]
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return false, errors.New("missing bool field")
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, errors.New("invalid bool field")
	}
	return value, nil
}
