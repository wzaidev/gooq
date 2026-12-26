package signer

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"
)

const (
	// GooqSignerProtocolVersion is the new GOOQ Signer Protocol 1.0 version.
	GooqSignerProtocolVersion = "gooq-signer/1.0"
	// GooqSignerInterfaceVersion identifies the HTTP/JSON interface format.
	GooqSignerInterfaceVersion = "gooq-signer-http/1"

	v1HealthPath = "/gooq/v1/health"
	v1SignPath   = "/gooq/v1/sign"

	v1DeliveryNotSent = "not_sent"
	v1DeliveryUnknown = "unknown"
)

var (
	v1RequestIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	v1GUIDPattern      = regexp.MustCompile(`^[0-9a-f]{32}$`)
	v1LowerHexPattern  = regexp.MustCompile(`^[0-9a-f]*$`)
)

type v1Profile struct {
	Version           string `json:"version"`
	ModuleSHA256      string `json:"module_sha256"`
	SignatureValidity string `json:"signature_validity"`
}

type v1Limits struct {
	MaxPacketBytes  int `json:"max_packet_bytes"`
	MaxRequestBytes int `json:"max_request_bytes"`
}

type v1Capabilities struct {
	Sign bool `json:"sign"`
}

type v1HealthResponse struct {
	Protocol     string         `json:"protocol"`
	Interface    string         `json:"interface"`
	Ready        bool           `json:"ready"`
	Profile      v1Profile      `json:"profile"`
	Limits       v1Limits       `json:"limits"`
	Capabilities v1Capabilities `json:"capabilities"`
}

type v1ErrorDetail struct {
	Code      string `json:"code"`
	Category  string `json:"category"`
	Retryable bool   `json:"retryable"`
	Delivery  string `json:"delivery"`
}

type v1ErrorResponse struct {
	Protocol  string        `json:"protocol"`
	RequestID string        `json:"request_id"`
	Status    string        `json:"status"`
	Error     v1ErrorDetail `json:"error"`
}

type v1Signature struct {
	SignHex  string `json:"sign_hex"`
	TokenHex string `json:"token_hex"`
	ExtraHex string `json:"extra_hex"`
}

type v1SignedResponse struct {
	Protocol  string      `json:"protocol"`
	RequestID string      `json:"request_id"`
	Status    string      `json:"status"`
	Profile   v1Profile   `json:"profile"`
	Signature v1Signature `json:"signature"`
}

func (h *handler) v1Profile() v1Profile {
	return v1Profile{
		Version:           h.backend.Version(),
		ModuleSHA256:      h.backend.ModuleSHA256(),
		SignatureValidity: "NOT_VERIFIED_WITH_QQ",
	}
}

func (h *handler) healthV1(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, status, v1HealthResponse{
		Protocol:     GooqSignerProtocolVersion,
		Interface:    GooqSignerInterfaceVersion,
		Ready:        ready,
		Profile:      h.v1Profile(),
		Limits:       v1Limits{MaxPacketBytes: MaxSourceBytes, MaxRequestBytes: MaxRequestBody},
		Capabilities: v1Capabilities{Sign: true},
	})
}

func writeV1Error(w http.ResponseWriter, requestID string, status int, code, category string, retryable bool, delivery string) {
	writeJSON(w, status, v1ErrorResponse{
		Protocol: GooqSignerProtocolVersion, RequestID: requestID, Status: "error",
		Error: v1ErrorDetail{Code: code, Category: category, Retryable: retryable, Delivery: delivery},
	})
}

func v1ExactKeys(fields map[string]json.RawMessage, required []string) bool {
	if len(fields) != len(required) {
		return false
	}
	for _, key := range required {
		if _, present := fields[key]; !present {
			return false
		}
	}
	return true
}

func v1RequestID(fields map[string]json.RawMessage) (string, bool) {
	raw, present := fields["request_id"]
	if !present || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", false
	}
	var requestID string
	if err := json.Unmarshal(raw, &requestID); err != nil || !v1RequestIDPattern.MatchString(requestID) {
		return "", false
	}
	return requestID, true
}

func v1PacketFields(packet map[string]json.RawMessage) (string, int32, []byte, error) {
	command, err := requiredJSONField[string](packet, "command")
	if err != nil || !validCommand(command) {
		return "", 0, nil, errors.New("invalid command")
	}
	sequence, err := requiredJSONField[int32](packet, "sequence")
	if err != nil {
		return "", 0, nil, errors.New("invalid sequence")
	}
	bodyHex, err := requiredJSONField[string](packet, "body_hex")
	if err != nil || len(bodyHex) > 2*MaxSourceBytes || len(bodyHex)%2 != 0 || !v1LowerHexPattern.MatchString(bodyHex) {
		return "", 0, nil, errors.New("invalid body_hex")
	}
	body, err := hex.DecodeString(bodyHex)
	if err != nil || len(body) > MaxSourceBytes {
		return "", 0, nil, errors.New("invalid body_hex")
	}
	return command, sequence, body, nil
}

func (h *handler) signV1(w http.ResponseWriter, r *http.Request) {
	payload, err := readStrictJSONPayload(r)
	if err != nil {
		writeV1Error(w, "", http.StatusBadRequest, "INVALID_REQUEST", "client", false, v1DeliveryNotSent)
		return
	}
	fields, err := decodeJSONObject(payload, nil)
	if err != nil {
		writeV1Error(w, "", http.StatusBadRequest, "INVALID_REQUEST", "client", false, v1DeliveryNotSent)
		return
	}
	requestID, requestIDValid := v1RequestID(fields)
	if !requestIDValid {
		writeV1Error(w, "", http.StatusBadRequest, "INVALID_REQUEST", "client", false, v1DeliveryNotSent)
		return
	}
	reject := func() {
		writeV1Error(w, requestID, http.StatusBadRequest, "INVALID_REQUEST", "client", false, v1DeliveryNotSent)
	}
	if !v1ExactKeys(fields, []string{"protocol", "request_id", "profile", "client", "packet"}) {
		reject()
		return
	}
	protocol, err := requiredJSONField[string](fields, "protocol")
	if err != nil || protocol != GooqSignerProtocolVersion {
		reject()
		return
	}
	profile, err := requiredJSONField[string](fields, "profile")
	if err != nil || profile != h.backend.Version() {
		reject()
		return
	}
	clientFields, err := decodeJSONObject(fields["client"], []string{"uin", "guid", "qua"})
	if err != nil {
		reject()
		return
	}
	uin, err := requiredJSONField[int64](clientFields, "uin")
	if err != nil || uin < 0 {
		reject()
		return
	}
	guid, err := requiredJSONField[string](clientFields, "guid")
	if err != nil || !v1GUIDPattern.MatchString(guid) {
		reject()
		return
	}
	qua, err := requiredJSONField[string](clientFields, "qua")
	if err != nil || !matchesBackendQUA(qua, h.backend.Version()) {
		reject()
		return
	}
	packetFields, err := decodeJSONObject(fields["packet"], []string{"command", "sequence", "body_hex"})
	if err != nil {
		reject()
		return
	}
	command, sequence, body, err := v1PacketFields(packetFields)
	if err != nil {
		reject()
		return
	}
	if r.Context().Err() != nil {
		writeV1Error(w, requestID, http.StatusRequestTimeout, "REQUEST_ABORTED", "transport", false, v1DeliveryNotSent)
		return
	}
	var signature Signature
	if backend, ok := h.backend.(ContextBackend); ok {
		signature, err = backend.SignContext(r.Context(), command, sequence, body)
	} else {
		signature, err = h.backend.Sign(command, sequence, body)
	}
	if err != nil {
		switch {
		case errors.Is(err, ErrWorkerAmbiguous):
			// Post-send cancellations/timeouts are wrapped with
			// WorkerAmbiguousError, which also unwraps context.Canceled or
			// context.DeadlineExceeded. Check ambiguity first so they can never
			// be misclassified as a definite pre-send abort.
			writeV1Error(w, requestID, http.StatusInternalServerError, "SIGNER_OUTCOME_UNKNOWN", "backend", false, v1DeliveryUnknown)
		case errors.Is(err, ErrWorkerBusy):
			writeV1Error(w, requestID, http.StatusServiceUnavailable, "SIGNER_BUSY", "admission", true, v1DeliveryNotSent)
		case errors.Is(err, ErrWorkerClosed), errors.Is(err, ErrWorkerUnavailable):
			writeV1Error(w, requestID, http.StatusServiceUnavailable, "SIGNER_UNAVAILABLE", "lifecycle", true, v1DeliveryNotSent)
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			writeV1Error(w, requestID, http.StatusRequestTimeout, "REQUEST_ABORTED", "transport", false, v1DeliveryNotSent)
		default:
			writeV1Error(w, requestID, http.StatusInternalServerError, "SIGNER_OUTCOME_UNKNOWN", "backend", false, v1DeliveryUnknown)
		}
		return
	}
	if len(signature.Sign) == 0 || len(signature.Sign) > 255 || len(signature.Token) > 255 || len(signature.Extra) > 255 {
		writeV1Error(w, requestID, http.StatusInternalServerError, "SIGNER_OUTCOME_UNKNOWN", "backend", false, v1DeliveryUnknown)
		return
	}
	writeJSON(w, http.StatusOK, v1SignedResponse{
		Protocol: GooqSignerProtocolVersion, RequestID: requestID, Status: "signed",
		Profile: h.v1Profile(),
		Signature: v1Signature{
			SignHex: hex.EncodeToString(signature.Sign), TokenHex: hex.EncodeToString(signature.Token),
			ExtraHex: hex.EncodeToString(signature.Extra),
		},
	})
}
