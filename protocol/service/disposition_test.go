package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

type auditedDispositionSender struct {
	calls       int
	request     system.PacketRequest
	response    system.SsoResponse
	disposition system.RequestDisposition
	err         error
}

func (s *auditedDispositionSender) send(request system.PacketRequest) {
	s.calls++
	s.request = request
}

func (s *auditedDispositionSender) SendPacket(_ context.Context, request system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
	s.send(request)
	return s.response, s.err
}

func (s *auditedDispositionSender) SendPacketWithDisposition(_ context.Context, request system.PacketRequest, _ ...time.Duration) (system.SsoResponse, system.RequestDisposition, error) {
	s.send(request)
	return s.response, s.disposition, s.err
}

func decodedDisposition(id uint64, sequence int32, generation uint64) system.RequestDisposition {
	return system.RequestDisposition{
		RequestID: id, Sequence: sequence, Generation: generation,
		Write: system.RequestWriteComplete, Response: system.RequestResponseDecoded,
		Outcome: system.RequestOutcomeResponseDecoded, Reason: system.RequestReasonNone,
	}
}

func TestCallWithDispositionExactTypedAndRawAssociation(t *testing.T) {
	t.Run("typed Call", func(t *testing.T) {
		expected := decodedDisposition(19, 501, 7)
		sender := &auditedDispositionSender{response: system.SsoResponse{Response: []byte("reply")}, disposition: expected}
		dispatcher := NewDispatcher(sender, func(context.Context, string, int32, []byte) (wire.Message, error) {
			return system.Secure([]byte{1}, nil, nil), nil
		}, WithSequenceAllocator(NewSequenceAllocator(501)))
		svc := NewService("Example.Command", func(string) ([]byte, error) { return []byte("body"), nil }, func(body []byte) (string, error) {
			return "parsed:" + string(body), nil
		})
		result, disposition, err := CallWithDisposition(context.Background(), dispatcher, svc, "input")
		if err != nil || result != "parsed:reply" || disposition != expected {
			t.Fatalf("typed audited call = %q, %+v, %v", result, disposition, err)
		}
		if sender.request.Sequence != 501 || disposition.Sequence != sender.request.Sequence {
			t.Fatalf("request/disposition sequence mismatch: request=%d disposition=%d", sender.request.Sequence, disposition.Sequence)
		}
	})

	t.Run("raw SendPacket preserves nonzero response", func(t *testing.T) {
		expected := decodedDisposition(20, 502, 8)
		sender := &auditedDispositionSender{response: system.SsoResponse{RetCode: 1009, Response: []byte("raw")}, disposition: expected}
		dispatcher := NewDispatcher(sender, func(context.Context, string, int32, []byte) (wire.Message, error) {
			return system.Secure([]byte{1}, nil, nil), nil
		}, WithSequenceAllocator(NewSequenceAllocator(502)))
		response, disposition, err := dispatcher.SendPacketWithDisposition(context.Background(), "Raw.Command", []byte{1})
		if err != nil || response.RetCode != 1009 || disposition != expected {
			t.Fatalf("raw audited call = %#v, %+v, %v", response, disposition, err)
		}
	})
}

func TestCallWithDispositionPreWritePostWriteAndBusinessError(t *testing.T) {
	t.Run("pre-write", func(t *testing.T) {
		expected := system.RequestDisposition{
			RequestID: 21, Sequence: 601, Write: system.RequestPreWrite,
			Response: system.RequestResponseNone, Outcome: system.RequestOutcomeNotWritten,
			Reason: system.RequestReasonCanceled,
		}
		sender := &auditedDispositionSender{disposition: expected, err: context.Canceled}
		dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility(), WithSequenceAllocator(NewSequenceAllocator(601)))
		svc := NewNoOutputService("Example.Command", func(NoInput) ([]byte, error) { return nil, nil })
		_, disposition, err := CallWithDisposition(context.Background(), dispatcher, svc, NoInput{})
		if !errors.Is(err, context.Canceled) || disposition != expected {
			t.Fatalf("pre-write result = %+v, %v", disposition, err)
		}
	})

	t.Run("post-write unknown", func(t *testing.T) {
		expected := system.RequestDisposition{
			RequestID: 22, Sequence: 602, Generation: 9, Write: system.RequestWriteComplete,
			Response: system.RequestResponseNone, Outcome: system.RequestOutcomeUnknown,
			Reason: system.RequestReasonTimeout,
		}
		sender := &auditedDispositionSender{disposition: expected, err: context.DeadlineExceeded}
		dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility(), WithSequenceAllocator(NewSequenceAllocator(602)))
		svc := NewNoOutputService("Example.Command", func(NoInput) ([]byte, error) { return nil, nil })
		_, disposition, err := CallWithDisposition(context.Background(), dispatcher, svc, NoInput{})
		if !errors.Is(err, context.DeadlineExceeded) || disposition != expected {
			t.Fatalf("post-write result = %+v, %v", disposition, err)
		}
	})

	t.Run("decoded business rejection", func(t *testing.T) {
		expected := decodedDisposition(23, 603, 10)
		sender := &auditedDispositionSender{response: system.SsoResponse{RetCode: 1009}, disposition: expected}
		dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility(), WithSequenceAllocator(NewSequenceAllocator(603)))
		svc := NewNoOutputService("Example.Command", func(NoInput) ([]byte, error) { return nil, nil })
		_, disposition, err := CallWithDisposition(context.Background(), dispatcher, svc, NoInput{})
		var serviceErr *ServiceException
		if !errors.As(err, &serviceErr) || serviceErr.RetCode != 1009 || disposition != expected {
			t.Fatalf("business rejection = %+v, %v", disposition, err)
		}
	})
}

func TestCallWithDispositionMissingAndAmbiguousCorrelation(t *testing.T) {
	t.Run("legacy sender fails before build or send", func(t *testing.T) {
		sender := &fakeSender{}
		dispatcher := NewDispatcher(sender, nil, WithSequenceAllocator(NewSequenceAllocator(701)))
		buildCalls := 0
		svc := NewNoOutputService("Example.Command", func(NoInput) ([]byte, error) {
			buildCalls++
			return nil, nil
		})
		_, disposition, err := CallWithDisposition(context.Background(), dispatcher, svc, NoInput{})
		if !errors.Is(err, ErrDispositionUnavailable) || disposition.RequestID != 0 || sender.calls != 0 || buildCalls != 0 {
			t.Fatalf("legacy sender result = %+v, %v, sends=%d builds=%d", disposition, err, sender.calls, buildCalls)
		}
	})

	for _, test := range []struct {
		name        string
		disposition system.RequestDisposition
		want        error
	}{
		{name: "missing request ID", disposition: decodedDisposition(0, 702, 1), want: ErrDispositionUnavailable},
		{name: "wrong sequence", disposition: decodedDisposition(30, 999, 1), want: ErrDispositionCorrelation},
		{name: "decoded generation zero", disposition: decodedDisposition(30, 702, 0), want: ErrDispositionCorrelation},
		{name: "nondecoded success", disposition: system.RequestDisposition{
			RequestID: 30, Sequence: 702, Generation: 1, Write: system.RequestWriteComplete,
			Outcome: system.RequestOutcomeUnknown, Reason: system.RequestReasonResponseLoss,
		}, want: ErrDispositionCorrelation},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := &auditedDispositionSender{response: system.SsoResponse{Response: []byte("reply")}, disposition: test.disposition}
			dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility(), WithSequenceAllocator(NewSequenceAllocator(702)))
			parseCalls := 0
			svc := NewService("Example.Command", func(NoInput) ([]byte, error) { return nil, nil }, func([]byte) (NoOutput, error) {
				parseCalls++
				return NoOutput{}, nil
			})
			_, disposition, err := CallWithDisposition(context.Background(), dispatcher, svc, NoInput{})
			if !errors.Is(err, test.want) || disposition.RequestID != 0 || parseCalls != 0 {
				t.Fatalf("ambiguous result = %+v, %v, parses=%d", disposition, err, parseCalls)
			}
		})
	}
}
