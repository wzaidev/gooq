package ext

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/wzaidev/gooq/wire"
)

// contractDeps supplies the same account and deterministic UID mapping to every
// real-service test. Individual tests replace ResolveUID when they need to
// assert lookup errors or group hints.
func contractDeps(sender *fakeSender) *Context {
	deps := NewContext(sender)
	deps.Identity = &testIdentity{
		uin:     10001,
		selfUID: "u_self",
		uins: map[string]uint64{
			"u_cached":   20002,
			"shared-uid": 30003,
		},
	}
	deps.ResolveUID = func(_ context.Context, uin uint64, _ *uint64) (string, error) {
		if uin == 0 {
			return "", fmt.Errorf("invalid test uin")
		}
		return fmt.Sprintf("u_%d", uin), nil
	}
	return deps
}

func contractResponse(t *testing.T, schema *wire.Schema, body wire.Message) []byte {
	t.Helper()
	response, err := EncodeOidbEnvelope(schema, OidbEnvelope{Body: body})
	if err != nil {
		t.Fatalf("encode response: %v", err)
	}
	return response
}

func contractRespond(t *testing.T, sender *fakeSender, schema *wire.Schema, body wire.Message) {
	t.Helper()
	sender.result.ResponseData = contractResponse(t, schema, body)
}

func invokeContract[P, R any](t *testing.T, service *ExtensionService[*Context, P, R], deps *Context, params P) R {
	t.Helper()
	result, err := service.Invoke(context.Background(), deps, params)
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	return result
}

// checkContractCall decodes the actual bytes captured from the fake sender with
// the generated request schema. The body comparison is exact, including the
// presence of optional zero values; it is not a symmetric encode/decode test.
func checkContractCall(
	t *testing.T,
	sender *fakeSender,
	requestSchema *wire.Schema,
	wireName string,
	command, subCommand int32,
	uinForm bool,
	wantBody wire.Message,
) OidbEnvelope {
	t.Helper()
	if len(sender.calls) != 1 {
		t.Fatalf("packet calls = %d, want 1", len(sender.calls))
	}
	call := sender.calls[0]
	if call.command != wireName {
		t.Errorf("wire name = %q, want %q", call.command, wireName)
	}
	envelope, err := DecodeOidbEnvelope(requestSchema, call.body)
	if err != nil {
		t.Fatalf("decode captured request: %v", err)
	}
	if envelope.Command != command || envelope.SubCommand != subCommand {
		t.Errorf("envelope command = 0x%x_%d, want 0x%x_%d", envelope.Command, envelope.SubCommand, command, subCommand)
	}
	wantReserved := int32(0)
	if uinForm {
		wantReserved = 1
	}
	if envelope.Reserved != wantReserved {
		t.Errorf("envelope reserved = %d, want %d", envelope.Reserved, wantReserved)
	}
	if !reflect.DeepEqual(envelope.Body, wantBody) {
		t.Errorf("request body mismatch\n got: %#v\nwant: %#v", envelope.Body, wantBody)
	}
	return envelope
}

func checkContractError(t *testing.T, err error, contains string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q", contains)
	}
	if contains != "" && !containsString(err.Error(), contains) {
		t.Fatalf("error = %q, want substring %q", err, contains)
	}
}

func containsString(value, substring string) bool {
	if substring == "" {
		return true
	}
	for i := 0; i+len(substring) <= len(value); i++ {
		if value[i:i+len(substring)] == substring {
			return true
		}
	}
	return false
}
