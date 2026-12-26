package signer

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// BareLoaderOnlyHeader prevents first-party HTTP clients from mistaking a
	// scoped pure response for a general QQ Session signature.
	BareLoaderOnlyHeader = "X-Gooq-Bare-Loader-Only"

	// MaxSourceBytes is the maximum decoded packet size accepted by either API.
	MaxSourceBytes = 1 << 20
	// MaxRequestBody bounds the encoded JSON request, including hexadecimal.
	MaxRequestBody = 2*MaxSourceBytes + 4096
)

var linuxQUAPattern = regexp.MustCompile(`^V1_LNX_NQ_([0-9]+(?:\.[0-9]+)*)_([0-9]+)_GW_B$`)

type handler struct {
	backend      Backend
	expectedAuth string
}

// NewHandler constructs the strict legacy and Lagrange V2 HTTP API. The token
// must be exactly 64 lowercase hexadecimal characters. Backend errors and
// request contents are never logged or copied into HTTP errors.
func NewHandler(backend Backend, token string) (http.Handler, error) {
	if backend == nil {
		return nil, errors.New("signer: backend is required")
	}
	if !validToken(token) {
		return nil, ErrInvalidToken
	}
	if backend.Version() == "" || strings.TrimSpace(backend.Version()) != backend.Version() || !validToken(backend.ModuleSHA256()) {
		return nil, errors.New("signer: invalid backend metadata")
	}
	return &handler{backend: backend, expectedAuth: "Bearer " + token}, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if backend, ok := h.backend.(interface{ BareLoaderOnly() bool }); ok && backend.BareLoaderOnly() {
		w.Header().Set(BareLoaderOnlyHeader, "true")
	}
	v1Route := strings.HasPrefix(r.URL.Path, "/gooq/v1/")
	if !h.authenticated(r) {
		if v1Route {
			writeV1Error(w, "", http.StatusUnauthorized, "UNAUTHORIZED", "authentication", false, v1DeliveryNotSent)
		} else {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "UNAUTHORIZED"})
		}
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		if v1Route {
			writeV1Error(w, "", http.StatusNotFound, "NOT_FOUND", "routing", false, v1DeliveryNotSent)
		} else {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "NOT_FOUND"})
		}
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/health":
		h.health(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/":
		h.signLegacy(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/sign/sec-sign":
		h.signV2(w, r)
	case r.Method == http.MethodGet && r.URL.Path == v1HealthPath:
		h.healthV1(w, r)
	case r.Method == http.MethodPost && r.URL.Path == v1SignPath:
		h.signV1(w, r)
	default:
		if v1Route {
			writeV1Error(w, "", http.StatusNotFound, "NOT_FOUND", "routing", false, v1DeliveryNotSent)
			return
		}
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "NOT_FOUND"})
	}
}

func (h *handler) authenticated(r *http.Request) bool {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(values[0]), []byte(h.expectedAuth)) == 1
}

func (h *handler) health(w http.ResponseWriter, r *http.Request) {
	ready := true
	status := http.StatusOK
	if backend, ok := h.backend.(ReadinessBackend); ok {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := backend.CheckReady(ctx); err != nil {
			ready = false
			status = http.StatusServiceUnavailable
		}
	}
	writeJSON(w, status, healthResponse{
		Ready:             ready,
		Version:           h.backend.Version(),
		ModuleSHA256:      h.backend.ModuleSHA256(),
		SignatureValidity: "NOT_VERIFIED_WITH_QQ",
	})
}

func (h *handler) signLegacy(w http.ResponseWriter, r *http.Request) {
	payload, ok := readJSONRequest(w, r)
	if !ok {
		return
	}
	fields, err := decodeJSONObject(payload, []string{"cmd", "seq", "src"})
	if err != nil {
		rejectSigningRequest(w)
		return
	}
	command, sequence, body, err := parseSigningFields(fields, "cmd", "src")
	if err != nil {
		rejectSigningRequest(w)
		return
	}
	signature, ok := h.callBackend(w, r, command, sequence, body)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, legacyResponse{
		Version: h.backend.Version(),
		Value: legacyValue{
			Sign:  hex.EncodeToString(signature.Sign),
			Token: hex.EncodeToString(signature.Token),
			Extra: hex.EncodeToString(signature.Extra),
		},
	})
}

func (h *handler) signV2(w http.ResponseWriter, r *http.Request) {
	payload, ok := readJSONRequest(w, r)
	if !ok {
		return
	}
	fields, err := decodeJSONObject(payload, []string{"command", "seq", "body", "uin", "guid", "qua"})
	if err != nil {
		rejectSigningRequest(w)
		return
	}
	command, sequence, body, err := parseSigningFields(fields, "command", "body")
	if err != nil {
		rejectSigningRequest(w)
		return
	}
	uin, err := requiredJSONField[int64](fields, "uin")
	if err != nil || uin < 0 {
		rejectSigningRequest(w)
		return
	}
	guid, err := requiredJSONField[string](fields, "guid")
	if err != nil || len(guid) != 32 {
		rejectSigningRequest(w)
		return
	}
	if _, err := hex.DecodeString(guid); err != nil {
		rejectSigningRequest(w)
		return
	}
	qua, err := requiredJSONField[string](fields, "qua")
	if err != nil || !matchesBackendQUA(qua, h.backend.Version()) {
		rejectSigningRequest(w)
		return
	}
	signature, ok := h.callBackend(w, r, command, sequence, body)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, v2Response{
		Code:    0,
		Message: "ok",
		Value: v2Value{
			Sign:  hex.EncodeToString(signature.Sign),
			Token: hex.EncodeToString(signature.Token),
			Extra: hex.EncodeToString(signature.Extra),
		},
		Version: h.backend.Version(),
	})
}

func (h *handler) callBackend(w http.ResponseWriter, r *http.Request, command string, sequence int32, body []byte) (Signature, bool) {
	if r.Context().Err() != nil {
		rejectSigningRequest(w)
		return Signature{}, false
	}
	var signature Signature
	var err error
	if backend, ok := h.backend.(ContextBackend); ok {
		signature, err = backend.SignContext(r.Context(), command, sequence, body)
	} else {
		signature, err = h.backend.Sign(command, sequence, body)
	}
	if err != nil {
		// Only definite pre-send worker states get a retryable 503. Ambiguous
		// post-send outcomes stay under the generic 400 contract so clients do
		// not treat them as an ordinary overload signal.
		switch {
		case errors.Is(err, ErrWorkerBusy):
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "SIGNER_BUSY"})
			return Signature{}, false
		case errors.Is(err, ErrWorkerClosed), errors.Is(err, ErrWorkerUnavailable):
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "SIGNER_UNAVAILABLE"})
			return Signature{}, false
		}
	}
	if err != nil || len(signature.Sign) == 0 || len(signature.Sign) > 255 || len(signature.Token) > 255 || len(signature.Extra) > 255 {
		rejectSigningRequest(w)
		return Signature{}, false
	}
	return signature, true
}

func parseSigningFields(fields map[string]json.RawMessage, commandKey, bodyKey string) (string, int32, []byte, error) {
	command, err := requiredJSONField[string](fields, commandKey)
	if err != nil || !validCommand(command) {
		return "", 0, nil, errors.New("invalid command")
	}
	sequence, err := requiredJSONField[int32](fields, "seq")
	if err != nil {
		return "", 0, nil, errors.New("invalid sequence")
	}
	encodedBody, err := requiredJSONField[string](fields, bodyKey)
	if err != nil || len(encodedBody) > 2*MaxSourceBytes || len(encodedBody)%2 != 0 {
		return "", 0, nil, errors.New("invalid body")
	}
	body := make([]byte, len(encodedBody)/2)
	if _, err := hex.Decode(body, []byte(encodedBody)); err != nil {
		return "", 0, nil, errors.New("invalid body")
	}
	return command, sequence, body, nil
}

func validCommand(command string) bool {
	if len(command) == 0 || len(command) > 256 {
		return false
	}
	for i := 0; i < len(command); i++ {
		character := command[i]
		if character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' || character == '_' || character == '.' || character == '-' {
			continue
		}
		return false
	}
	return true
}

func matchesBackendQUA(qua, version string) bool {
	matches := linuxQUAPattern.FindStringSubmatch(qua)
	return matches != nil && matches[1]+"-"+matches[2] == version
}

func readJSONRequest(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	payload, err := readStrictJSONPayload(r)
	if err != nil {
		rejectSigningRequest(w)
		return nil, false
	}
	return payload, true
}

func readStrictJSONPayload(r *http.Request) ([]byte, error) {
	if len(r.TransferEncoding) != 0 || len(r.Header.Values("Transfer-Encoding")) != 0 ||
		len(r.Header.Values("Content-Encoding")) != 0 {
		return nil, errors.New("unsupported transfer encoding")
	}
	contentTypes := r.Header.Values("Content-Type")
	if len(contentTypes) != 1 {
		return nil, errors.New("invalid content type")
	}
	mediaType, _, err := mime.ParseMediaType(contentTypes[0])
	if err != nil || mediaType != "application/json" {
		return nil, errors.New("invalid content type")
	}
	if r.ContentLength < 1 || r.ContentLength > MaxRequestBody || r.Body == nil {
		return nil, errors.New("invalid content length")
	}
	contentLengths := r.Header.Values("Content-Length")
	if len(contentLengths) > 1 {
		return nil, errors.New("multiple content lengths")
	}
	if len(contentLengths) == 1 {
		declared, ok := decimalContentLength(contentLengths[0])
		if !ok || declared != r.ContentLength {
			return nil, errors.New("invalid content length")
		}
	}
	payload, err := io.ReadAll(io.LimitReader(r.Body, MaxRequestBody+1))
	if err != nil || len(payload) > MaxRequestBody || int64(len(payload)) != r.ContentLength {
		return nil, errors.New("invalid request body")
	}
	return payload, nil
}

func decimalContentLength(value string) (int64, bool) {
	if value == "" {
		return 0, false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return 0, false
		}
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	return parsed, err == nil
}

func rejectSigningRequest(w http.ResponseWriter) {
	writeJSON(w, http.StatusBadRequest, errorResponse{Error: "SIGNING_REQUEST_REJECTED"})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	encoded, err := json.Marshal(value)
	if err != nil {
		// Every response in this package consists only of strings, integers, and
		// booleans. Keep a no-store JSON fallback if that ever changes.
		encoded = []byte(`{"error":"INTERNAL_ERROR"}`)
		status = http.StatusInternalServerError
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(encoded)))
	w.WriteHeader(status)
	_, _ = w.Write(encoded)
}

type errorResponse struct {
	Error string `json:"error"`
}

type healthResponse struct {
	Ready             bool   `json:"ready"`
	Version           string `json:"version"`
	ModuleSHA256      string `json:"module_sha256"`
	SignatureValidity string `json:"signature_validity"`
}

type legacyResponse struct {
	Version string      `json:"version"`
	Value   legacyValue `json:"value"`
}

type legacyValue struct {
	Sign  string `json:"sign"`
	Token string `json:"token"`
	Extra string `json:"extra"`
}

type v2Response struct {
	Code    int     `json:"code"`
	Message string  `json:"message"`
	Value   v2Value `json:"value"`
	Version string  `json:"version"`
}

type v2Value struct {
	Sign  string `json:"sec_sign"`
	Token string `json:"sec_token"`
	Extra string `json:"sec_extra"`
}
