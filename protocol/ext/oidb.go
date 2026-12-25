// Package ext implements SnowLuma's independently callable protocol
// extensions. Its OIDB runtime mirrors oidb-service.ts while using the
// generated Proton schemas and acidify-go's existing packet dispatcher.
package ext

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

// NoInput and NoOutput are shared with the core service package so callers can
// use the same markers for ordinary and extension services.
type NoInput = service.NoInput
type NoOutput = service.NoOutput

// SendPacketResult is the raw-packet result contract used by SnowLuma. Keeping
// GotResponse separate from Success is important: a failed SSO result can still
// contain a valid OIDB envelope whose accepted code must be inspected.
type SendPacketResult struct {
	Success      bool
	GotResponse  bool
	ErrorCode    int64
	ErrorMessage string
	ResponseData []byte
}

// OidbSender is the only transport capability required by a wire-only call.
// Implementations must return transport errors rather than hiding them in a
// successful empty result. DispatcherSender adapts service.Dispatcher.
type OidbSender interface {
	SendRawPacket(context.Context, string, []byte, ...time.Duration) (SendPacketResult, error)
}

// DispatcherSender exposes service.Dispatcher.SendPacket through OidbSender.
// The dispatcher continues to own sequence allocation, signing, PacketRequest
// construction and timeout handling.
type DispatcherSender struct {
	Dispatcher *service.Dispatcher
}

func (s DispatcherSender) SendRawPacket(ctx context.Context, command string, body []byte, timeout ...time.Duration) (SendPacketResult, error) {
	if s.Dispatcher == nil {
		return SendPacketResult{}, errors.New("ext: nil dispatcher")
	}
	response, err := s.Dispatcher.SendPacket(ctx, command, body, timeout...)
	if err != nil {
		return SendPacketResult{}, err
	}
	result := SendPacketResult{
		Success:      response.RetCode == 0,
		GotResponse:  true,
		ErrorCode:    int64(response.RetCode),
		ResponseData: response.Response,
	}
	if response.Extra != nil {
		result.ErrorMessage = *response.Extra
	}
	return result, nil
}

// OidbEnvelope is the generated OidbBase<T> value in typed form. Body is nil
// only when field 4 was absent on the wire; an empty, present message is
// distinct from nil and is encoded as a zero-length field 4.
type OidbEnvelope struct {
	Command    int32
	SubCommand int32
	ErrorCode  int64
	Body       wire.Message
	ErrorMsg   string
	Properties []wire.Message
	Reserved   int32
}

// MakeOidbEnvelope builds the request value without encoding it. UINForm sets
// reserved=1, SnowLuma's historical name for the UIN-keyed request variant.
func MakeOidbEnvelope(command, subCommand int32, body wire.Message, uinForm bool) OidbEnvelope {
	reserved := int32(0)
	if uinForm {
		reserved = 1
	}
	return OidbEnvelope{
		Command: command, SubCommand: subCommand, Body: body, Reserved: reserved,
	}
}

// OidbWireName returns the default lower-case hexadecimal SSO command.
func OidbWireName(command, subCommand int32) string {
	return "OidbSvcTrpcTcp.0x" + strconv.FormatInt(int64(command), 16) + "_" + strconv.FormatInt(int64(subCommand), 10)
}

// EncodeOidbEnvelope serializes an envelope with the supplied generated body
// schema. Proton's normal scalar omission, explicit optional and repeated
// scalar rules are inherited from wire.Marshal.
func EncodeOidbEnvelope(bodySchema *wire.Schema, envelope OidbEnvelope) ([]byte, error) {
	if bodySchema == nil {
		return nil, errors.New("ext: nil OIDB body schema")
	}
	message := wire.Message{
		"command":    envelope.Command,
		"subCommand": envelope.SubCommand,
		"errorCode":  envelope.ErrorCode,
		"errorMsg":   envelope.ErrorMsg,
		"reserved":   envelope.Reserved,
	}
	if envelope.Body != nil {
		message["body"] = envelope.Body
	}
	if envelope.Properties != nil {
		message["properties"] = envelope.Properties
	}
	encoded, err := wire.Marshal(proton.OidbOidbBaseSchema(bodySchema), message)
	if err != nil {
		return nil, fmt.Errorf("ext: encode OIDB envelope: %w", err)
	}
	return encoded, nil
}

// DecodeOidbEnvelope decodes an envelope using the supplied response schema.
func DecodeOidbEnvelope(bodySchema *wire.Schema, payload []byte) (OidbEnvelope, error) {
	if bodySchema == nil {
		return OidbEnvelope{}, errors.New("ext: nil OIDB body schema")
	}
	message, err := wire.Unmarshal(proton.OidbOidbBaseSchema(bodySchema), payload)
	if err != nil {
		return OidbEnvelope{}, fmt.Errorf("ext: decode OIDB envelope: %w", err)
	}
	return oidbEnvelopeFromMessage(message), nil
}

func oidbEnvelopeFromMessage(message wire.Message) OidbEnvelope {
	envelope := OidbEnvelope{
		Command:    int32(Uint32(message, "command")),
		SubCommand: int32(Uint32(message, "subCommand")),
		ErrorCode:  int64(Uint32(message, "errorCode")),
		ErrorMsg:   String(message, "errorMsg"),
		Reserved:   int32(Int64(message, "reserved")),
		Body:       Message(message, "body"),
		Properties: Messages(message, "properties"),
	}
	return envelope
}

// SerializeFunc may perform blocking cache or network lookups before returning
// the body. This is the normal-Go equivalent of SnowLuma's async serialize:
// InvokeOidb does not send until the function returns.
type SerializeFunc[TCtx OidbSender, TParams any] func(context.Context, TCtx, TParams) (wire.Message, error)

// DeserializeFunc transforms a decoded response body into its business result.
type DeserializeFunc[TCtx OidbSender, TResult any] func(context.Context, TCtx, wire.Message) (TResult, error)

// OidbCallSpec is the generic command specification. ResolveCommand and
// ResolveSubCommand take precedence over their static counterparts, exactly as
// in SnowLuma. Encode and Decode permit the rare dual-wire-shape services to
// customize decoding without changing the runtime.
type OidbCallSpec[TCtx OidbSender, TParams, TResult any] struct {
	Command               int32
	SubCommand            int32
	ResolveCommand        func(TParams, TCtx) int32
	ResolveSubCommand     func(TParams, TCtx) int32
	AcceptedEnvelopeCodes []int64
	UINForm               bool
	WireName              func(command, subCommand int32) string
	Serialize             SerializeFunc[TCtx, TParams]
	Deserialize           DeserializeFunc[TCtx, TResult]
	Encode                func(OidbEnvelope) ([]byte, error)
	Decode                func([]byte) (OidbEnvelope, error)
}

// NewOidbCallSpec constructs a spec backed by generated Proton body schemas.
func NewOidbCallSpec[TCtx OidbSender, TParams, TResult any](
	command, subCommand int32,
	requestSchema, responseSchema *wire.Schema,
	serialize SerializeFunc[TCtx, TParams],
	deserialize DeserializeFunc[TCtx, TResult],
) *OidbCallSpec[TCtx, TParams, TResult] {
	return &OidbCallSpec[TCtx, TParams, TResult]{
		Command: command, SubCommand: subCommand,
		Serialize: serialize, Deserialize: deserialize,
		Encode: func(envelope OidbEnvelope) ([]byte, error) {
			return EncodeOidbEnvelope(requestSchema, envelope)
		},
		Decode: func(payload []byte) (OidbEnvelope, error) {
			return DecodeOidbEnvelope(responseSchema, payload)
		},
	}
}

// BuiltOidbRequest is the exact command and payload InvokeOidb would send.
type BuiltOidbRequest struct {
	WireName   string
	Bytes      []byte
	Command    int32
	SubCommand int32
}

func resolveOidbCall[TCtx OidbSender, TParams, TResult any](spec *OidbCallSpec[TCtx, TParams, TResult], params TParams, ctx TCtx) (int32, int32) {
	command, subCommand := spec.Command, spec.SubCommand
	if spec.ResolveCommand != nil {
		command = spec.ResolveCommand(params, ctx)
	}
	if spec.ResolveSubCommand != nil {
		subCommand = spec.ResolveSubCommand(params, ctx)
	}
	return command, subCommand
}

func acceptedEnvelopeCode[TCtx OidbSender, TParams, TResult any](spec *OidbCallSpec[TCtx, TParams, TResult], code int64) bool {
	if code == 0 {
		return true
	}
	for _, accepted := range spec.AcceptedEnvelopeCodes {
		if code == accepted {
			return true
		}
	}
	return false
}

// OidbError reports either a packet-level or response-envelope OIDB failure.
type OidbError struct {
	Code       int64
	ServerMsg  string
	Command    int32
	SubCommand int32
}

func (e *OidbError) Error() string {
	return fmt.Sprintf("OIDB error %d on 0x%x_%d: %s", e.Code, e.Command, e.SubCommand, e.ServerMsg)
}

// BuildOidbRequest runs command resolution and serialization without sending.
func BuildOidbRequest[TCtx OidbSender, TParams, TResult any](
	ctx context.Context, runtimeCtx TCtx, spec *OidbCallSpec[TCtx, TParams, TResult], params TParams,
) (BuiltOidbRequest, error) {
	var zero BuiltOidbRequest
	if ctx == nil {
		return zero, errors.New("ext: nil context")
	}
	if spec == nil {
		return zero, errors.New("ext: nil OIDB call spec")
	}
	if spec.Serialize == nil || spec.Encode == nil || spec.Decode == nil || spec.Deserialize == nil {
		return zero, errors.New("ext: incomplete OIDB call spec")
	}
	command, subCommand := resolveOidbCall(spec, params, runtimeCtx)
	body, err := spec.Serialize(ctx, runtimeCtx, params)
	if err != nil {
		return zero, err
	}
	if body == nil {
		body = wire.Message{}
	}
	envelope := MakeOidbEnvelope(command, subCommand, body, spec.UINForm)
	encoded, err := spec.Encode(envelope)
	if err != nil {
		return zero, err
	}
	wireName := OidbWireName(command, subCommand)
	if spec.WireName != nil {
		wireName = spec.WireName(command, subCommand)
	}
	return BuiltOidbRequest{WireName: wireName, Bytes: encoded, Command: command, SubCommand: subCommand}, nil
}

// InvokeOidb builds, sends, validates and transforms one extension call.
func InvokeOidb[TCtx OidbSender, TParams, TResult any](
	ctx context.Context, runtimeCtx TCtx, spec *OidbCallSpec[TCtx, TParams, TResult], params TParams, timeout ...time.Duration,
) (TResult, error) {
	var zero TResult
	if len(timeout) > 1 {
		return zero, errors.New("ext: multiple request timeouts")
	}
	request, err := BuildOidbRequest(ctx, runtimeCtx, spec, params)
	if err != nil {
		return zero, err
	}
	result, err := runtimeCtx.SendRawPacket(ctx, request.WireName, request.Bytes, timeout...)
	if err != nil {
		return zero, err
	}
	if !result.GotResponse {
		if result.ErrorMessage != "" {
			return zero, errors.New(result.ErrorMessage)
		}
		return zero, errors.New("no response")
	}
	if !result.Success {
		if result.ErrorCode != 0 {
			if !acceptedEnvelopeCode(spec, result.ErrorCode) {
				return zero, &OidbError{Code: result.ErrorCode, ServerMsg: result.ErrorMessage, Command: request.Command, SubCommand: request.SubCommand}
			}
		} else {
			if result.ErrorMessage != "" {
				return zero, errors.New(result.ErrorMessage)
			}
			return zero, errors.New("packet send failed")
		}
	}

	responseBytes := result.ResponseData
	if len(responseBytes) > 0 {
		meta, decodeErr := wire.Unmarshal(proton.OidbOidbBaseMetaSchema, responseBytes)
		if decodeErr != nil {
			return zero, fmt.Errorf("ext: decode OIDB response metadata: %w", decodeErr)
		}
		code := int64(Uint32(meta, "errorCode"))
		if code != 0 && !acceptedEnvelopeCode(spec, code) {
			return zero, &OidbError{Code: code, ServerMsg: String(meta, "errorMsg"), Command: request.Command, SubCommand: request.SubCommand}
		}
	}

	envelope, err := spec.Decode(responseBytes)
	if err != nil {
		return zero, err
	}
	body := envelope.Body
	if body == nil {
		body = wire.Message{}
	}
	return spec.Deserialize(ctx, runtimeCtx, body)
}

// ParseOidbResponse is the symmetric offline helper for BuildOidbRequest. As in
// SnowLuma, it decodes and deserializes but does not perform InvokeOidb's sender
// or metadata checks.
func ParseOidbResponse[TCtx OidbSender, TParams, TResult any](
	ctx context.Context, runtimeCtx TCtx, spec *OidbCallSpec[TCtx, TParams, TResult], payload []byte,
) (TResult, error) {
	var zero TResult
	if ctx == nil {
		return zero, errors.New("ext: nil context")
	}
	if spec == nil || spec.Decode == nil || spec.Deserialize == nil {
		return zero, errors.New("ext: incomplete OIDB call spec")
	}
	envelope, err := spec.Decode(payload)
	if err != nil {
		return zero, err
	}
	body := envelope.Body
	if body == nil {
		body = wire.Message{}
	}
	return spec.Deserialize(ctx, runtimeCtx, body)
}
