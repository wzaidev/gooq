package service

import (
	"context"
	"errors"
	"time"

	"github.com/wzaidev/gooq/protocol/system"
)

var (
	// ErrDispositionUnavailable prevents an audited mutation from silently
	// falling back to sequence/history correlation when the sender lacks support.
	ErrDispositionUnavailable = errors.New("service: exact transport disposition unavailable")
	// ErrDispositionCorrelation rejects missing, duplicate or mismatched metadata
	// instead of associating a business result with a different SSO request.
	ErrDispositionCorrelation = errors.New("service: transport disposition does not match this request")
)

// DispositionPacketSender is implemented by system.Transport and by wrappers
// which preserve the exact request/result association. PacketSender remains
// unchanged for legacy callers.
type DispositionPacketSender interface {
	SendPacketWithDisposition(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, system.RequestDisposition, error)
}

// CallWithDisposition is the audited counterpart of Call. It never substitutes
// the latest journal record or message-level clientSequence/random correlation.
func CallWithDisposition[T, R any](ctx context.Context, dispatcher *Dispatcher, svc Service[T, R], payload T, timeout ...time.Duration) (R, system.RequestDisposition, error) {
	var zero R
	if dispatcher == nil {
		return zero, system.RequestDisposition{}, errors.New("service: nil dispatcher")
	}
	if dispatcher.sender == nil {
		return zero, system.RequestDisposition{}, errors.New("service: nil packet sender")
	}
	if dispatcher.sequences == nil {
		return zero, system.RequestDisposition{}, errors.New("service: nil sequence allocator")
	}
	if svc == nil {
		return zero, system.RequestDisposition{}, errors.New("service: nil service")
	}
	if ctx == nil {
		return zero, system.RequestDisposition{}, errors.New("service: nil context")
	}
	if len(timeout) > 1 {
		return zero, system.RequestDisposition{}, errors.New("service: multiple request timeouts")
	}
	sender, ok := dispatcher.sender.(DispositionPacketSender)
	if !ok {
		return zero, system.RequestDisposition{}, ErrDispositionUnavailable
	}

	sequence := dispatcher.sequences.Next()
	body, err := svc.Build(payload)
	if err != nil {
		return zero, system.RequestDisposition{}, err
	}
	responseBody, disposition, err := dispatcher.sendWithDisposition(ctx, sender, svc.Command(), svc.Metadata(), sequence, body, timeout...)
	if err != nil {
		return zero, disposition, err
	}
	parsed, err := svc.Parse(responseBody)
	return parsed, disposition, err
}

func (d *Dispatcher) sendWithDisposition(ctx context.Context, sender DispositionPacketSender, command string, metadata Metadata, sequence int32, body []byte, timeout ...time.Duration) ([]byte, system.RequestDisposition, error) {
	requestTimeout := d.timeout
	if len(timeout) == 1 {
		requestTimeout = timeout[0]
	}
	if requestTimeout <= 0 {
		return nil, system.RequestDisposition{}, errors.New("service: non-positive request timeout")
	}
	requestCtx, cancel := contextWithRequestTimeout(ctx, requestTimeout)
	defer cancel()
	secureInfo, err := d.secureInfoForCall(requestCtx, command, sequence, body)
	if err != nil {
		return nil, system.RequestDisposition{}, err
	}
	if err := requestCtx.Err(); err != nil {
		return nil, system.RequestDisposition{}, err
	}
	response, disposition, err := sender.SendPacketWithDisposition(requestCtx, system.PacketRequest{
		Command: command, Sequence: sequence, Payload: body,
		SsoReservedMsgType: metadata.SsoReservedMsgType,
		RequestType:        metadata.RequestType, EncryptType: metadata.EncryptType,
		SsoSecureInfo: secureInfo,
	}, requestTimeout)
	if correlationErr := validateDisposition(sequence, disposition, err); correlationErr != nil {
		if err != nil {
			return nil, system.RequestDisposition{}, errors.Join(err, correlationErr)
		}
		return nil, system.RequestDisposition{}, correlationErr
	}
	if err != nil {
		return nil, disposition, err
	}
	if response.RetCode != 0 {
		extra := ""
		if response.Extra != nil {
			extra = *response.Extra
		}
		return nil, disposition, &ServiceException{Cmd: command, RetCode: response.RetCode, Extra: extra}
	}
	return response.Response, disposition, nil
}

func validateDisposition(sequence int32, disposition system.RequestDisposition, requestErr error) error {
	if disposition.RequestID == 0 {
		return ErrDispositionUnavailable
	}
	if disposition.Sequence != sequence {
		return ErrDispositionCorrelation
	}
	switch disposition.Outcome {
	case system.RequestOutcomeNotWritten:
		if disposition.Write != system.RequestPreWrite || disposition.Response != system.RequestResponseNone {
			return ErrDispositionCorrelation
		}
	case system.RequestOutcomeUnknown:
		if disposition.Write == system.RequestPreWrite || disposition.Response == system.RequestResponseDecoded ||
			disposition.Reason == system.RequestReasonNone {
			return ErrDispositionCorrelation
		}
	case system.RequestOutcomeResponseDecoded:
		if disposition.Generation == 0 || disposition.Response != system.RequestResponseDecoded ||
			disposition.Write != system.RequestWriteComplete || disposition.Reason != system.RequestReasonNone {
			return ErrDispositionCorrelation
		}
	default:
		return ErrDispositionCorrelation
	}
	if requestErr == nil && disposition.Outcome != system.RequestOutcomeResponseDecoded {
		return ErrDispositionCorrelation
	}
	return nil
}

// SendPacketWithDisposition is the raw counterpart of SendPacket. Non-zero SSO
// return codes retain raw response semantics; metadata is validated identically.
func (d *Dispatcher) SendPacketWithDisposition(ctx context.Context, command string, payload []byte, timeout ...time.Duration) (system.SsoResponse, system.RequestDisposition, error) {
	var zero system.SsoResponse
	if d == nil || d.sender == nil || d.sequences == nil {
		return zero, system.RequestDisposition{}, errors.New("service: dispatcher is not fully initialized")
	}
	if ctx == nil {
		return zero, system.RequestDisposition{}, errors.New("service: nil context")
	}
	if len(timeout) > 1 {
		return zero, system.RequestDisposition{}, errors.New("service: multiple request timeouts")
	}
	requestTimeout := d.timeout
	if len(timeout) == 1 {
		requestTimeout = timeout[0]
	}
	if requestTimeout <= 0 {
		return zero, system.RequestDisposition{}, errors.New("service: non-positive request timeout")
	}
	sender, ok := d.sender.(DispositionPacketSender)
	if !ok {
		return zero, system.RequestDisposition{}, ErrDispositionUnavailable
	}
	sequence := d.sequences.Next()
	requestCtx, cancel := contextWithRequestTimeout(ctx, requestTimeout)
	defer cancel()
	secureInfo, err := d.sign(requestCtx, command, sequence, payload)
	if err != nil {
		if d.signingPolicy != AllowUnsignedCompatibility || !errors.Is(err, ErrSignProviderRequired) {
			return zero, system.RequestDisposition{}, err
		}
		secureInfo = nil
	}
	if err := requestCtx.Err(); err != nil {
		return zero, system.RequestDisposition{}, err
	}
	response, disposition, err := sender.SendPacketWithDisposition(requestCtx, system.PacketRequest{
		Command: command, Sequence: sequence, Payload: payload,
		SsoReservedMsgType: 0, RequestType: system.RequestD2Auth, EncryptType: system.EncryptWithD2Key,
		SsoSecureInfo: secureInfo,
	}, requestTimeout)
	if correlationErr := validateDisposition(sequence, disposition, err); correlationErr != nil {
		if err != nil {
			return system.SsoResponse{}, system.RequestDisposition{}, errors.Join(err, correlationErr)
		}
		return system.SsoResponse{}, system.RequestDisposition{}, correlationErr
	}
	return response, disposition, err
}
