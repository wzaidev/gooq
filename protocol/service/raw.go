package service

import (
	"context"
	"errors"
	"time"

	"github.com/wzaidev/gooq/protocol/system"
)

// SendPacket implements AbstractBot's unsafe/raw packet entry point. It uses
// the shared sequence allocator, D2Auth + D2-key encryption and reserved message
// type 0. Signing errors and non-zero SSO responses are returned directly;
// unlike Call, the latter are not converted to ServiceException. Explicit
// compatibility mode retains only the upstream missing-provider unsigned case.
func (d *Dispatcher) SendPacket(ctx context.Context, command string, payload []byte, timeout ...time.Duration) (system.SsoResponse, error) {
	var zero system.SsoResponse
	if d == nil || d.sender == nil || d.sequences == nil {
		return zero, errors.New("service: dispatcher is not fully initialized")
	}
	if ctx == nil {
		return zero, errors.New("service: nil context")
	}
	if len(timeout) > 1 {
		return zero, errors.New("service: multiple request timeouts")
	}
	requestTimeout := d.timeout
	if len(timeout) == 1 {
		requestTimeout = timeout[0]
	}
	if requestTimeout <= 0 {
		return zero, errors.New("service: non-positive request timeout")
	}
	sequence := d.sequences.Next()
	requestCtx, cancel := contextWithRequestTimeout(ctx, requestTimeout)
	defer cancel()
	secureInfo, err := d.sign(requestCtx, command, sequence, payload)
	if err != nil {
		// Acidify treated a missing provider as unsigned even through the raw
		// entry point. Preserve only that narrow compatibility case; actual
		// provider failures remain fatal for raw calls as they were upstream.
		if d.signingPolicy != AllowUnsignedCompatibility || !errors.Is(err, ErrSignProviderRequired) {
			return zero, err
		}
		secureInfo = nil
	}
	if err := requestCtx.Err(); err != nil {
		return zero, err
	}
	return d.sender.SendPacket(requestCtx, system.PacketRequest{
		Command: command, Sequence: sequence, Payload: payload,
		SsoReservedMsgType: 0, RequestType: system.RequestD2Auth, EncryptType: system.EncryptWithD2Key,
		SsoSecureInfo: secureInfo,
	}, requestTimeout)
}
