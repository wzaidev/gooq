package service

import (
	"context"
	"errors"
	"reflect"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestOIDBCommandFormatting(t *testing.T) {
	for _, test := range []struct {
		command    int32
		subcommand int32
		want       string
	}{
		{command: 0xEAC, subcommand: 1, want: "OidbSvcTrpcTcp.0xeac_1"},
		{command: 0x9082, subcommand: 12, want: "OidbSvcTrpcTcp.0x9082_12"},
		{command: 0x0B5D, subcommand: 44, want: "OidbSvcTrpcTcp.0xb5d_44"},
		{command: 0, subcommand: 0, want: "OidbSvcTrpcTcp.0x0_0"},
	} {
		if got := OIDBCommand(test.command, test.subcommand); got != test.want {
			t.Errorf("OIDBCommand(%#x, %d) = %q, want %q", test.command, test.subcommand, got, test.want)
		}
	}
}

func TestOIDBServiceExactEnvelopeAndResponse(t *testing.T) {
	response, err := EncodeOIDBEnvelope(0xe37, 2, []byte{0xde, 0xad}, false)
	if err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{response: system.SsoResponse{Response: response}}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility(), WithSequenceAllocator(NewSequenceAllocator(91)))
	var parsedBody []byte
	svc := NewOIDBService(0xe37, 2, true, func(input []byte) ([]byte, error) {
		return input, nil
	}, func(body []byte) (string, error) {
		parsedBody = append([]byte(nil), body...)
		return string(body), nil
	})

	got, err := Call(context.Background(), dispatcher, svc, []byte{0xaa, 0xbb})
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != string([]byte{0xde, 0xad}) || !reflect.DeepEqual(parsedBody, []byte{0xde, 0xad}) {
		t.Fatalf("parsed result = %q, body = %v", got, parsedBody)
	}
	if sender.request.Command != "OidbSvcTrpcTcp.0xe37_2" {
		t.Fatalf("command = %q", sender.request.Command)
	}
	// command=0xe37 (field 1), service=2 (field 2), body=aabb (field 4),
	// reserved=true (field 12). This is intentionally a literal wire fixture.
	wantBody := []byte{0x08, 0xb7, 0x1c, 0x10, 0x02, 0x22, 0x02, 0xaa, 0xbb, 0x60, 0x01}
	if !reflect.DeepEqual(sender.request.Payload, wantBody) {
		t.Fatalf("OIDB request = %x, want %x", sender.request.Payload, wantBody)
	}
}

func TestOIDBEnvelopeResultError(t *testing.T) {
	errorResponse, err := encodeOIDBTestEnvelope(42, "no privilege", []byte("ignored"))
	if err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{response: system.SsoResponse{Response: errorResponse}}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility())
	parsed := false
	svc := NewOIDBService(0xeac, 1, false, func(struct{}) ([]byte, error) { return nil, nil }, func([]byte) (struct{}, error) {
		parsed = true
		return struct{}{}, nil
	})
	_, err = Call(context.Background(), dispatcher, svc, struct{}{})
	var oidbErr *OidbException
	if !errors.As(err, &oidbErr) {
		t.Fatalf("error = %T %v, want *OidbException", err, err)
	}
	want := &OidbException{OidbCommand: 0xeac, OidbService: 1, OidbResult: 42, OidbErrorMsg: "no privilege"}
	if !reflect.DeepEqual(oidbErr, want) {
		t.Fatalf("OidbException = %#v, want %#v", oidbErr, want)
	}
	if got, want := oidbErr.Error(), "Oidb(cmd=eac, svc=1) failed with 42: no privilege"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if parsed {
		t.Fatal("inner parser ran for non-zero OIDB result")
	}
}

func TestOIDBSSOErrorTakesPrecedenceOverEnvelope(t *testing.T) {
	extra := "sso failed"
	errorResponse, err := encodeOIDBTestEnvelope(42, "oidb failed", nil)
	if err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{response: system.SsoResponse{RetCode: 100, Extra: &extra, Response: errorResponse}}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility())
	svc := NewNoOutputOIDBService(0xeac, 1, false, func(struct{}) ([]byte, error) { return nil, nil })
	err = CallNoOutput(context.Background(), dispatcher, svc, struct{}{})
	var serviceErr *ServiceException
	if !errors.As(err, &serviceErr) {
		t.Fatalf("error = %T %v, want *ServiceException", err, err)
	}
	var oidbErr *OidbException
	if errors.As(err, &oidbErr) {
		t.Fatalf("SSO error was replaced by OIDB error: %v", err)
	}
}

func TestNoOutputOIDBServiceStillValidatesEnvelope(t *testing.T) {
	for _, test := range []struct {
		name       string
		result     int32
		message    string
		body       []byte
		wantResult int32
	}{
		{name: "success ignores arbitrary inner bytes", body: []byte{0xff, 0x00, 0x22}},
		{name: "error is retained", result: 7, message: "denied", wantResult: 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			response, err := encodeOIDBTestEnvelope(test.result, test.message, test.body)
			if err != nil {
				t.Fatal(err)
			}
			sender := &fakeSender{response: system.SsoResponse{Response: response}}
			dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility())
			svc := NewNoOutputOIDBService(0x9082, 1, false, func(struct{}) ([]byte, error) { return nil, nil })
			err = CallNoOutput(context.Background(), dispatcher, svc, struct{}{})
			if test.wantResult == 0 {
				if err != nil {
					t.Fatalf("CallNoOutput() error = %v", err)
				}
				return
			}
			var oidbErr *OidbException
			if !errors.As(err, &oidbErr) || oidbErr.OidbResult != test.wantResult {
				t.Fatalf("error = %T %v, want OIDB result %d", err, err, test.wantResult)
			}
		})
	}
}

func TestNoOutputOIDBServiceAcceptsEmptyEnvelope(t *testing.T) {
	sender := &fakeSender{response: system.SsoResponse{Response: nil}}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility())
	svc := NewNoOutputOIDBService(0x9082, 1, false, func(struct{}) ([]byte, error) { return nil, nil })
	if err := CallNoOutput(context.Background(), dispatcher, svc, struct{}{}); err != nil {
		t.Fatalf("empty successful envelope returned %v", err)
	}
}

func TestOIDBResponseMissingBodyPassesNilToParser(t *testing.T) {
	response, err := encodeOIDBTestEnvelope(0, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{response: system.SsoResponse{Response: response}}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility())
	parserCalled := false
	svc := NewOIDBService(0x88d, 0, false, func(struct{}) ([]byte, error) { return nil, nil }, func(body []byte) (bool, error) {
		parserCalled = true
		return body == nil, nil
	})
	got, err := Call(context.Background(), dispatcher, svc, struct{}{})
	if err != nil || !got || !parserCalled {
		t.Fatalf("Call() = %v, %v, parserCalled=%v; want true, nil, true", got, err, parserCalled)
	}
}

func TestOIDBMalformedEnvelopeDoesNotRunInnerParser(t *testing.T) {
	sender := &fakeSender{response: system.SsoResponse{Response: []byte{0x22, 0x02, 0xaa}}}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility())
	parsed := false
	svc := NewOIDBService(0x88d, 0, false, func(struct{}) ([]byte, error) { return nil, nil }, func([]byte) (struct{}, error) {
		parsed = true
		return struct{}{}, nil
	})
	_, err := Call(context.Background(), dispatcher, svc, struct{}{})
	if err == nil {
		t.Fatal("malformed envelope returned nil error")
	}
	var oidbErr *OidbException
	if errors.As(err, &oidbErr) {
		t.Fatalf("decode failure was misreported as OidbException: %v", err)
	}
	if parsed {
		t.Fatal("inner parser ran for malformed envelope")
	}
}

func TestOIDBInnerBuildErrorSkipsTransport(t *testing.T) {
	buildErr := errors.New("inner build failed")
	sender := &fakeSender{}
	dispatcher := NewDispatcher(sender, nil, WithAllowUnsignedCompatibility())
	svc := NewNoOutputOIDBService(0x88d, 0, false, func(struct{}) ([]byte, error) { return nil, buildErr })
	err := CallNoOutput(context.Background(), dispatcher, svc, struct{}{})
	if !errors.Is(err, buildErr) || sender.calls != 0 {
		t.Fatalf("error = %v, sends = %d; want build error and no send", err, sender.calls)
	}
}

func TestDecodeOIDBEnvelopeDefaultsAndReservedFalse(t *testing.T) {
	encoded, err := EncodeOIDBEnvelope(0, 0, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) != 0 {
		t.Fatalf("zero envelope encoded as %x, want empty protobuf", encoded)
	}
	envelope, err := DecodeOIDBEnvelope(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(envelope, OIDBEnvelope{}) {
		t.Fatalf("decoded zero envelope = %#v", envelope)
	}
}

func encodeOIDBTestEnvelope(result int32, message string, body []byte) ([]byte, error) {
	return wire.Marshal(acidifyschemas.OidbOidbSchema, wire.Message{
		"result":  result,
		"message": message,
		"body":    body,
	})
}
