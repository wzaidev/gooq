package ext

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type rawCall struct {
	command string
	body    []byte
	timeout []time.Duration
}

type fakeSender struct {
	calls   []rawCall
	result  SendPacketResult
	err     error
	handler func(rawCall) (SendPacketResult, error)
}

func (f *fakeSender) SendRawPacket(_ context.Context, command string, body []byte, timeout ...time.Duration) (SendPacketResult, error) {
	call := rawCall{command: command, body: append([]byte(nil), body...), timeout: append([]time.Duration(nil), timeout...)}
	f.calls = append(f.calls, call)
	if f.handler != nil {
		return f.handler(call)
	}
	if f.err != nil {
		return SendPacketResult{}, f.err
	}
	return f.result, nil
}

func successfulSender() *fakeSender {
	return &fakeSender{result: SendPacketResult{Success: true, GotResponse: true}}
}

type reactionParams struct {
	groupID  uint32
	sequence uint32
	code     string
	set      bool
}

func runtimeReactionSpec() *OidbCallSpec[*Context, reactionParams, NoOutput] {
	spec := NewOidbCallSpec(0x9082, 0,
		proton.OidbActionsBaseOidbGroupReactionSchema, proton.OidbOidbEmptySchema,
		func(_ context.Context, _ *Context, p reactionParams) (wire.Message, error) {
			kind := uint32(1)
			if len(p.code) > 3 {
				kind = 2
			}
			return wire.Message{"groupUin": p.groupID, "sequence": p.sequence, "code": p.code, "type": kind, "field6": false, "field7": false}, nil
		}, IgnoreBody[*Context])
	spec.ResolveSubCommand = func(p reactionParams, _ *Context) int32 {
		if p.set {
			return 1
		}
		return 2
	}
	return spec
}

func TestInvokeOidbDynamicCommandWireAndBytes(t *testing.T) {
	sender := successfulSender()
	ctx := NewContext(sender)
	spec := runtimeReactionSpec()
	params := reactionParams{groupID: 12345, sequence: 99, code: "76", set: true}
	_, err := InvokeOidb(context.Background(), ctx, spec, params, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(sender.calls) != 1 || sender.calls[0].command != "OidbSvcTrpcTcp.0x9082_1" {
		t.Fatalf("calls = %#v", sender.calls)
	}
	if len(sender.calls[0].timeout) != 1 || sender.calls[0].timeout[0] != 5*time.Second {
		t.Fatalf("timeout = %v", sender.calls[0].timeout)
	}
	body := concatOracle(
		oracleVarint(2, 12345), oracleVarint(3, 99), oracleString(4, "76"), oracleVarint(5, 1),
	)
	want := concatOracle(oracleVarint(1, 0x9082), oracleVarint(2, 1), oracleMessage(4, body))
	if !bytes.Equal(sender.calls[0].body, want) {
		t.Fatalf("request\n got %x\nwant %x", sender.calls[0].body, want)
	}
	built, err := BuildOidbRequest(context.Background(), ctx, spec, params)
	if err != nil {
		t.Fatal(err)
	}
	if built.WireName != sender.calls[0].command || !bytes.Equal(built.Bytes, sender.calls[0].body) {
		t.Fatalf("build/send mismatch: %#v", built)
	}
}

func TestInvokeOidbResolutionPrecedenceAndUINForm(t *testing.T) {
	sender := successfulSender()
	spec := runtimeReactionSpec()
	spec.ResolveCommand = func(reactionParams, *Context) int32 { return 0x11c5 }
	spec.ResolveSubCommand = func(reactionParams, *Context) int32 { return 100 }
	spec.UINForm = true
	spec.WireName = func(command, subCommand int32) string {
		return "custom." + OidbWireName(command, subCommand)
	}
	_, err := InvokeOidb(context.Background(), NewContext(sender), spec, reactionParams{set: false})
	if err != nil {
		t.Fatal(err)
	}
	if sender.calls[0].command != "custom.OidbSvcTrpcTcp.0x11c5_100" {
		t.Fatalf("command = %q", sender.calls[0].command)
	}
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbGroupReactionSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Command != 0x11c5 || envelope.SubCommand != 100 || envelope.Reserved != 1 {
		t.Fatalf("envelope = %#v", envelope)
	}
}

func TestInvokeOidbBlockingSerializeAndContext(t *testing.T) {
	sender := successfulSender()
	ctx := NewContext(sender)
	spec := runtimeReactionSpec()
	original := spec.Serialize
	serializeReturned := false
	spec.Serialize = func(ctx context.Context, deps *Context, p reactionParams) (wire.Message, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p.code = "resolved/" + p.code
		body, err := original(ctx, deps, p)
		serializeReturned = true
		return body, err
	}
	if _, err := InvokeOidb(context.Background(), ctx, spec, reactionParams{code: "x", set: true}); err != nil {
		t.Fatal(err)
	}
	if !serializeReturned || len(sender.calls) != 1 {
		t.Fatalf("serialize returned=%v sends=%d", serializeReturned, len(sender.calls))
	}
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbGroupReactionSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	if String(envelope.Body, "code") != "resolved/x" {
		t.Fatalf("body = %#v", envelope.Body)
	}
}

func TestInvokeOidbBodyAndEmptyBody(t *testing.T) {
	spec := NewOidbCallSpec(0xeac, 1,
		proton.OidbActionsBaseOidbGroupReactionSchema, proton.OidbActionsBaseOidbGroupReactionSchema,
		func(context.Context, *Context, NoInput) (wire.Message, error) { return wire.Message{}, nil },
		func(_ context.Context, _ *Context, body wire.Message) (uint32, error) {
			if body == nil {
				t.Fatal("nil body")
			}
			return Uint32(body, "type"), nil
		})
	response, err := EncodeOidbEnvelope(proton.OidbActionsBaseOidbGroupReactionSchema, OidbEnvelope{Body: wire.Message{"type": uint32(5)}})
	if err != nil {
		t.Fatal(err)
	}
	sender := successfulSender()
	sender.result.ResponseData = response
	got, err := InvokeOidb(context.Background(), NewContext(sender), spec, NoInput{})
	if err != nil || got != 5 {
		t.Fatalf("result=%d err=%v", got, err)
	}
	sender.result.ResponseData = nil
	got, err = InvokeOidb(context.Background(), NewContext(sender), spec, NoInput{})
	if err != nil || got != 0 {
		t.Fatalf("empty result=%d err=%v", got, err)
	}
}

func TestInvokeOidbErrorsAndAcceptedCodes(t *testing.T) {
	spec := runtimeReactionSpec()
	params := reactionParams{set: true}
	tests := []struct {
		name   string
		result SendPacketResult
		want   string
	}{
		{"send failure", SendPacketResult{GotResponse: true, ErrorMessage: "boom"}, "boom"},
		{"send fallback", SendPacketResult{GotResponse: true}, "packet send failed"},
		{"no response", SendPacketResult{Success: true, ErrorMessage: "timeout"}, "timeout"},
		{"no response fallback", SendPacketResult{Success: true}, "no response"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sender := &fakeSender{result: test.result}
			_, err := InvokeOidb(context.Background(), NewContext(sender), spec, params)
			if err == nil || err.Error() != test.want {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}

	errorBody, err := EncodeOidbEnvelope(proton.OidbOidbEmptySchema, OidbEnvelope{ErrorCode: 42, ErrorMsg: "no privilege"})
	if err != nil {
		t.Fatal(err)
	}
	sender := successfulSender()
	sender.result.ResponseData = errorBody
	_, err = InvokeOidb(context.Background(), NewContext(sender), spec, params)
	var oidbErr *OidbError
	if !errors.As(err, &oidbErr) || oidbErr.Code != 42 || oidbErr.ServerMsg != "no privilege" || oidbErr.Command != 0x9082 || oidbErr.SubCommand != 1 {
		t.Fatalf("error = %#v", err)
	}
	if !strings.Contains(err.Error(), "OIDB error 42 on 0x9082_1") {
		t.Fatalf("message = %q", err)
	}

	spec.AcceptedEnvelopeCodes = []int64{42}
	if _, err = InvokeOidb(context.Background(), NewContext(sender), spec, params); err != nil {
		t.Fatalf("accepted body code: %v", err)
	}
	packetSender := &fakeSender{result: SendPacketResult{GotResponse: true, ErrorCode: 42, ErrorMessage: "already applied"}}
	if _, err = InvokeOidb(context.Background(), NewContext(packetSender), spec, params); err != nil {
		t.Fatalf("accepted packet code: %v", err)
	}
	transport := errors.New("transport disconnected")
	failed := &fakeSender{err: transport}
	if _, err = InvokeOidb(context.Background(), NewContext(failed), spec, params); !errors.Is(err, transport) {
		t.Fatalf("transport error = %v", err)
	}
}

func TestParseOidbResponse(t *testing.T) {
	spec := NewOidbCallSpec(0x9082, 1,
		proton.OidbActionsBaseOidbGroupReactionSchema, proton.OidbActionsBaseOidbGroupReactionSchema,
		func(context.Context, *Context, NoInput) (wire.Message, error) { return wire.Message{}, nil },
		func(_ context.Context, _ *Context, body wire.Message) (uint32, error) {
			return Uint32(body, "type"), nil
		})
	response, err := EncodeOidbEnvelope(proton.OidbActionsBaseOidbGroupReactionSchema, OidbEnvelope{Body: wire.Message{"type": uint32(7)}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseOidbResponse(context.Background(), NewContext(successfulSender()), spec, response)
	if err != nil || got != 7 {
		t.Fatalf("got=%d err=%v", got, err)
	}
}

func oracleUvarint(value uint64) []byte    { return binary.AppendUvarint(nil, value) }
func oracleTag(field, wireType int) []byte { return oracleUvarint(uint64(field<<3 | wireType)) }
func oracleVarint(field int, value uint64) []byte {
	return append(oracleTag(field, 0), oracleUvarint(value)...)
}
func oracleMessage(field int, body []byte) []byte {
	out := append(oracleTag(field, 2), oracleUvarint(uint64(len(body)))...)
	return append(out, body...)
}
func oracleString(field int, value string) []byte { return oracleMessage(field, []byte(value)) }
func concatOracle(parts ...[]byte) []byte {
	var out []byte
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}
