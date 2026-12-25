package service

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

type fakeSender struct {
	calls    int
	request  system.PacketRequest
	timeouts []time.Duration
	response system.SsoResponse
	err      error
	before   func()
}

func (f *fakeSender) SendPacket(_ context.Context, request system.PacketRequest, timeout ...time.Duration) (system.SsoResponse, error) {
	f.calls++
	request.Payload = append([]byte(nil), request.Payload...)
	f.request = request
	f.timeouts = append([]time.Duration(nil), timeout...)
	if f.before != nil {
		f.before()
	}
	return f.response, f.err
}

func TestDefaultMetadata(t *testing.T) {
	got := DefaultMetadata()
	want := Metadata{
		RequestType:        system.RequestD2Auth,
		EncryptType:        system.EncryptWithD2Key,
		SsoReservedMsgType: 32,
	}
	if got != want {
		t.Fatalf("DefaultMetadata() = %#v, want %#v", got, want)
	}
}

func TestCallServiceExactRequestAndSigning(t *testing.T) {
	var order []string
	secure := system.Secure([]byte{0x11}, []byte{0x22}, []byte{0x33})
	sender := &fakeSender{
		response: system.SsoResponse{Response: []byte("reply")},
		before:   func() { order = append(order, "send") },
	}
	var signedCommand string
	var signedSequence int32
	var signedBody []byte
	dispatcher := NewDispatcher(sender, func(_ context.Context, command string, sequence int32, body []byte) (wire.Message, error) {
		order = append(order, "sign")
		signedCommand = command
		signedSequence = sequence
		signedBody = append([]byte(nil), body...)
		return secure, nil
	}, WithSequenceAllocator(NewSequenceAllocator(0x10203)))
	svc := NewService("Example.Command", func(input string) ([]byte, error) {
		order = append(order, "build")
		return []byte("request:" + input), nil
	}, func(body []byte) (string, error) {
		order = append(order, "parse")
		return "parsed:" + string(body), nil
	})

	got, err := CallService(context.Background(), dispatcher, svc, "input")
	if err != nil {
		t.Fatalf("CallService() error = %v", err)
	}
	if got != "parsed:reply" {
		t.Fatalf("CallService() = %q, want parsed:reply", got)
	}
	if signedCommand != "Example.Command" || signedSequence != 0x10203 || string(signedBody) != "request:input" {
		t.Fatalf("sign arguments = (%q, %d, %q)", signedCommand, signedSequence, signedBody)
	}
	if sender.calls != 1 {
		t.Fatalf("SendPacket calls = %d, want 1", sender.calls)
	}
	wantRequest := system.PacketRequest{
		Command:            "Example.Command",
		Sequence:           0x10203,
		Payload:            []byte("request:input"),
		SsoReservedMsgType: 32,
		RequestType:        system.RequestD2Auth,
		EncryptType:        system.EncryptWithD2Key,
		SsoSecureInfo:      secure,
	}
	if !reflect.DeepEqual(sender.request, wantRequest) {
		t.Fatalf("PacketRequest = %#v, want %#v", sender.request, wantRequest)
	}
	if !reflect.DeepEqual(sender.timeouts, []time.Duration{DefaultTimeout}) {
		t.Fatalf("timeouts = %v, want [%v]", sender.timeouts, DefaultTimeout)
	}
	if !reflect.DeepEqual(order, []string{"build", "sign", "send", "parse"}) {
		t.Fatalf("operation order = %v", order)
	}
}

func TestCallMetadataOverrideAndTimeout(t *testing.T) {
	sender := &fakeSender{response: system.SsoResponse{Response: []byte{0xff, 0x00}}}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility(), WithSequenceAllocator(NewSequenceAllocator(77)))
	svc := NewNoOutputService("Heartbeat.Alive", func(NoInput) ([]byte, error) {
		return []byte{0xaa}, nil
	})
	svc.Meta = Metadata{
		RequestType:        system.RequestSimple,
		EncryptType:        system.EncryptNone,
		SsoReservedMsgType: 0,
	}

	if err := CallNoOutput(context.Background(), dispatcher, svc, NoInput{}, 250*time.Millisecond); err != nil {
		t.Fatalf("CallNoOutput() error = %v", err)
	}
	if sender.request.RequestType != system.RequestSimple || sender.request.EncryptType != system.EncryptNone || sender.request.SsoReservedMsgType != 0 {
		t.Fatalf("overridden metadata not preserved: %#v", sender.request)
	}
	if sender.request.SsoSecureInfo != nil {
		t.Fatalf("SsoSecureInfo = %#v, want nil without signer", sender.request.SsoSecureInfo)
	}
	if !reflect.DeepEqual(sender.timeouts, []time.Duration{250 * time.Millisecond}) {
		t.Fatalf("timeouts = %v", sender.timeouts)
	}
}

func TestCallNoInput(t *testing.T) {
	sender := &fakeSender{response: system.SsoResponse{Response: []byte("ok")}}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility(), WithSequenceAllocator(NewSequenceAllocator(1)))
	svc := NewNoInputService("No.Input", func() ([]byte, error) {
		return []byte{1, 2}, nil
	}, func(body []byte) (string, error) {
		return string(body), nil
	})
	got, err := CallNoInput(context.Background(), dispatcher, svc)
	if err != nil || got != "ok" {
		t.Fatalf("CallNoInput() = %q, %v; want ok, nil", got, err)
	}
	if !reflect.DeepEqual(sender.request.Payload, []byte{1, 2}) {
		t.Fatalf("payload = %v", sender.request.Payload)
	}
}

func TestCallSSOReturnCode(t *testing.T) {
	extra := "permission denied"
	sender := &fakeSender{response: system.SsoResponse{RetCode: 9001, Extra: &extra, Response: []byte("ignored")}}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility(), WithSequenceAllocator(NewSequenceAllocator(8)))
	parsed := false
	svc := NewService("Example.Denied", func(struct{}) ([]byte, error) {
		return []byte{1}, nil
	}, func([]byte) (string, error) {
		parsed = true
		return "", nil
	})

	_, err := Call(context.Background(), dispatcher, svc, struct{}{})
	var serviceErr *ServiceException
	if !errors.As(err, &serviceErr) {
		t.Fatalf("error = %T %v, want *ServiceException", err, err)
	}
	want := &ServiceException{Cmd: "Example.Denied", RetCode: 9001, Extra: extra}
	if !reflect.DeepEqual(serviceErr, want) {
		t.Fatalf("ServiceException = %#v, want %#v", serviceErr, want)
	}
	if parsed {
		t.Fatal("response parser ran for a non-zero SSO return code")
	}
}

func TestCallSSOReturnCodeWithNilExtra(t *testing.T) {
	sender := &fakeSender{response: system.SsoResponse{RetCode: -3}}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility())
	svc := NewNoOutputService("Example.Error", func(struct{}) ([]byte, error) { return nil, nil })
	err := CallNoOutput(context.Background(), dispatcher, svc, struct{}{})
	var serviceErr *ServiceException
	if !errors.As(err, &serviceErr) {
		t.Fatalf("error = %T %v, want *ServiceException", err, err)
	}
	if serviceErr.Extra != "" {
		t.Fatalf("Extra = %q, want empty", serviceErr.Extra)
	}
}

func TestCallTransportErrorIsNotServiceException(t *testing.T) {
	transportErr := errors.New("offline transport failure")
	sender := &fakeSender{err: transportErr}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility())
	parsed := false
	svc := NewService("Example.Transport", func(struct{}) ([]byte, error) { return nil, nil }, func([]byte) (struct{}, error) {
		parsed = true
		return struct{}{}, nil
	})
	_, err := Call(context.Background(), dispatcher, svc, struct{}{})
	if !errors.Is(err, transportErr) {
		t.Fatalf("error = %v, want transport error", err)
	}
	var serviceErr *ServiceException
	if errors.As(err, &serviceErr) {
		t.Fatalf("transport error was converted to ServiceException: %v", err)
	}
	if parsed {
		t.Fatal("response parser ran after transport error")
	}
}

func TestCallBuildErrorSkipsSigningAndSending(t *testing.T) {
	buildErr := errors.New("cannot encode")
	sender := &fakeSender{}
	signCalled := false
	allocator := NewSequenceAllocator(7)
	dispatcher := NewDispatcher(sender, func(context.Context, string, int32, []byte) (wire.Message, error) {
		signCalled = true
		return nil, nil
	}, WithSequenceAllocator(allocator))
	svc := NewService("Example.BuildError", func(struct{}) ([]byte, error) {
		return nil, buildErr
	}, func([]byte) (struct{}, error) { return struct{}{}, nil })
	_, err := Call(context.Background(), dispatcher, svc, struct{}{})
	if !errors.Is(err, buildErr) {
		t.Fatalf("error = %v, want build error", err)
	}
	if signCalled || sender.calls != 0 {
		t.Fatalf("signCalled = %v, sends = %d; want false, 0", signCalled, sender.calls)
	}
	if got := allocator.Next(); got != 8 {
		t.Fatalf("next sequence = %d, want 8 (failed build consumed 7)", got)
	}
}

func TestCriticalURLSignFailuresAbortBeforeSend(t *testing.T) {
	for _, command := range []string{"wtlogin.trans_emp", "wtlogin.login", "MessageSvc.PbSendMsg"} {
		t.Run(command, func(t *testing.T) {
			sender := &fakeSender{}
			signErr := &UrlSignException{Message: "sign service unavailable", Code: 503}
			observed := false
			dispatcher := NewDispatcher(sender, func(context.Context, string, int32, []byte) (wire.Message, error) {
				return nil, signErr
			}, WithSignErrorHandler(func(string, int32, error) { observed = true }))
			svc := NewNoOutputService(command, func(struct{}) ([]byte, error) { return []byte{0xaa}, nil })
			err := CallNoOutput(context.Background(), dispatcher, svc, struct{}{})
			if !errors.Is(err, signErr) {
				t.Fatalf("error = %v, want UrlSignException", err)
			}
			var typed *UrlSignException
			if !errors.As(err, &typed) || typed.Code != 503 {
				t.Fatalf("error = %T %v, want UrlSignException code 503", err, err)
			}
			if sender.calls != 0 {
				t.Fatalf("SendPacket calls = %d, want 0", sender.calls)
			}
			if observed {
				t.Fatal("fatal signing error was reported as ignored")
			}
		})
	}
}

func TestNonCriticalSignFailuresSendUnsignedRequest(t *testing.T) {
	for _, test := range []struct {
		name    string
		command string
		err     error
	}{
		{name: "URL sign error", command: "Example.NonCritical", err: &UrlSignException{Message: "busy", Code: 429}},
		{name: "unknown error", command: "Example.NonCritical", err: errors.New("unexpected signer panic")},
		{name: "unknown error on critical command", command: "wtlogin.login", err: errors.New("unexpected signer panic")},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := &fakeSender{response: system.SsoResponse{Response: []byte("ok")}}
			var observedCommand string
			var observedSequence int32
			var observedErr error
			dispatcher := NewDispatcher(sender, func(context.Context, string, int32, []byte) (wire.Message, error) {
				return system.Secure([]byte{1}, nil, nil), test.err
			}, WithAllowUnsignedCompatibility(), WithSequenceAllocator(NewSequenceAllocator(44)), WithSignErrorHandler(func(command string, sequence int32, err error) {
				observedCommand, observedSequence, observedErr = command, sequence, err
			}))
			svc := NewService(test.command, func(struct{}) ([]byte, error) { return []byte{9}, nil }, func(body []byte) (string, error) {
				return string(body), nil
			})
			got, err := Call(context.Background(), dispatcher, svc, struct{}{})
			if err != nil || got != "ok" {
				t.Fatalf("Call() = %q, %v; want ok, nil", got, err)
			}
			if sender.calls != 1 || sender.request.SsoSecureInfo != nil {
				t.Fatalf("calls = %d, secure info = %#v; want one unsigned request", sender.calls, sender.request.SsoSecureInfo)
			}
			if observedCommand != test.command || observedSequence != 44 || !errors.Is(observedErr, test.err) {
				t.Fatalf("observed failure = (%q, %d, %v)", observedCommand, observedSequence, observedErr)
			}
		})
	}
}

func TestFailClosedSigningFailuresNeverSend(t *testing.T) {
	tests := []struct {
		name   string
		signer SignFunc
		want   error
	}{
		{name: "missing provider", want: ErrSignProviderRequired},
		{name: "provider error", signer: func(context.Context, string, int32, []byte) (wire.Message, error) {
			return nil, errors.New("private provider detail")
		}},
		{name: "URL provider error on non-critical command", signer: func(context.Context, string, int32, []byte) (wire.Message, error) {
			return nil, &UrlSignException{Message: "unavailable", Code: 503}
		}},
		{name: "empty signature", signer: func(context.Context, string, int32, []byte) (wire.Message, error) {
			return system.Secure(nil, nil, nil), nil
		}, want: ErrEmptySignature},
		{name: "malformed secure info", signer: func(context.Context, string, int32, []byte) (wire.Message, error) {
			return wire.Message{"sign": []byte{1}}, nil
		}, want: ErrMalformedSecureInfo},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sender := &fakeSender{}
			dispatcher := NewDispatcher(sender, test.signer)
			svc := NewNoOutputService("Example.NonCritical", func(struct{}) ([]byte, error) { return nil, nil })
			err := CallNoOutput(context.Background(), dispatcher, svc, struct{}{})
			if err == nil || (test.want != nil && !errors.Is(err, test.want)) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if sender.calls != 0 {
				t.Fatalf("SendPacket calls = %d, want 0", sender.calls)
			}
		})
	}
}

func TestNilSignResultIsUnsignedByPolicy(t *testing.T) {
	sender := &fakeSender{response: system.SsoResponse{Response: []byte("ok")}}
	dispatcher := NewDispatcher(sender, func(context.Context, string, int32, []byte) (wire.Message, error) {
		return nil, nil
	})
	svc := NewNoInputService("Heartbeat.Alive", func() ([]byte, error) { return nil, nil }, func(body []byte) (string, error) {
		return string(body), nil
	})
	got, err := CallNoInput(context.Background(), dispatcher, svc)
	if err != nil || got != "ok" || sender.calls != 1 || sender.request.SsoSecureInfo != nil {
		t.Fatalf("CallNoInput = %q, %v; sends = %d, secure = %#v", got, err, sender.calls, sender.request.SsoSecureInfo)
	}
}

func TestSigningSharesRequestDeadlineAndTimeoutCannotSend(t *testing.T) {
	t.Run("deadline reaches signer and sender", func(t *testing.T) {
		sender := &fakeSender{response: system.SsoResponse{Response: []byte("ok")}}
		var signerHasDeadline bool
		dispatcher := NewDispatcher(sender, func(ctx context.Context, _ string, _ int32, _ []byte) (wire.Message, error) {
			_, signerHasDeadline = ctx.Deadline()
			return nil, nil
		})
		svc := NewNoInputService("Heartbeat.Alive", func() ([]byte, error) { return nil, nil }, func(body []byte) (string, error) {
			return string(body), nil
		})
		if _, err := CallNoInput(context.Background(), dispatcher, svc, 50*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if !signerHasDeadline {
			t.Fatal("signer context has no request deadline")
		}
	})

	t.Run("expired during signing", func(t *testing.T) {
		sender := &fakeSender{}
		dispatcher := NewDispatcher(sender, func(ctx context.Context, _ string, _ int32, _ []byte) (wire.Message, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
		svc := NewNoOutputService("wtlogin.login", func(struct{}) ([]byte, error) { return nil, nil })
		err := CallNoOutput(context.Background(), dispatcher, svc, struct{}{}, 20*time.Millisecond)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want deadline exceeded", err)
		}
		if sender.calls != 0 {
			t.Fatalf("SendPacket calls = %d, want 0", sender.calls)
		}
	})
}

func TestCallRejectsInvalidArguments(t *testing.T) {
	svc := NewNoOutputService("Example", func(struct{}) ([]byte, error) { return nil, nil })
	if err := CallNoOutput(context.Background(), nil, svc, struct{}{}); err == nil {
		t.Fatal("nil dispatcher returned nil error")
	}
	if err := CallNoOutput(context.Background(), NewDispatcher(nil, nil), svc, struct{}{}); err == nil {
		t.Fatal("nil sender returned nil error")
	}
	dispatcher := NewDispatcher(&fakeSender{}, nil, WithAllowUnsignedCompatibility())
	if err := CallNoOutput(nil, dispatcher, svc, struct{}{}); err == nil {
		t.Fatal("nil context returned nil error")
	}
	if err := CallNoOutput(context.Background(), dispatcher, svc, struct{}{}, time.Second, time.Second); err == nil {
		t.Fatal("multiple timeouts returned nil error")
	}
	if err := CallNoOutput(context.Background(), dispatcher, svc, struct{}{}, 0); err == nil {
		t.Fatal("zero timeout returned nil error")
	}
}
