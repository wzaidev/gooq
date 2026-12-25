package ext

import (
	"context"
	"errors"
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestGetPskeyFakeSenderAndFiltering(t *testing.T) {
	response, err := EncodeOidbEnvelope(proton.OidbActionsBaseOidbGetPskeyRespSchema, OidbEnvelope{
		Command: 0x102a,
		Body: wire.Message{"pskeyItems": []wire.Message{
			{"domain": "qun.qq.com", "pskey": "first"},
			{"domain": "qzone.qq.com", "pskey": "pskey-qzone"},
			{"domain": "missing-pskey.example"},
			{"pskey": "missing-domain"},
			{"domain": "qun.qq.com", "pskey": "last"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := successfulSender()
	sender.result.ResponseData = response
	result, err := GetPskey.Invoke(context.Background(), NewContext(sender), GetPskeyParams{
		DomainList: []string{"qun.qq.com", "qzone.qq.com"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"qun.qq.com": "last", "qzone.qq.com": "pskey-qzone"}
	if !reflect.DeepEqual(result.DomainPskeyMap, want) {
		t.Fatalf("pskey map = %#v, want %#v", result.DomainPskeyMap, want)
	}
	if len(sender.calls) != 1 || sender.calls[0].command != "OidbSvcTrpcTcp.0x102a_0" {
		t.Fatalf("calls = %#v", sender.calls)
	}
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbGetPskeyReqSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	if domains := Strings(envelope.Body, "domainList"); !reflect.DeepEqual(domains, []string{"qun.qq.com", "qzone.qq.com"}) {
		t.Fatalf("domain list = %#v", domains)
	}

	sender.result.ResponseData = nil
	empty, err := GetPskey.Invoke(context.Background(), NewContext(sender), GetPskeyParams{})
	if err != nil || empty.DomainPskeyMap == nil || len(empty.DomainPskeyMap) != 0 {
		t.Fatalf("empty pskey result = %#v, %v", empty, err)
	}
}

func TestForceFetchClientKeyValuesFallbackAndErrors(t *testing.T) {
	response, err := EncodeOidbEnvelope(proton.OidbActionsBaseOidbClientKeyRespSchema, OidbEnvelope{
		Command: 0x102a, SubCommand: 1,
		Body: wire.Message{"clientKey": "KEY", "keyIndex": uint32(7), "expireTime": uint32(600)},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := successfulSender()
	sender.result.ResponseData = response
	info, err := ForceFetchClientKey.Invoke(context.Background(), NewContext(sender), NoInput{})
	if err != nil {
		t.Fatal(err)
	}
	if info != (ClientKeyInfo{ClientKey: "KEY", KeyIndex: "7", ExpireTime: "600"}) {
		t.Fatalf("client key = %#v", info)
	}
	if len(sender.calls) != 1 || sender.calls[0].command != "OidbSvcTrpcTcp.0x102a_1" {
		t.Fatalf("calls = %#v", sender.calls)
	}
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbClientKeyReqSchema, sender.calls[0].body)
	if err != nil || envelope.Body == nil || len(envelope.Body) != 0 {
		t.Fatalf("empty client-key request = %#v, %v", envelope, err)
	}

	sender.result.ResponseData = nil
	fallback, err := ForceFetchClientKey.Invoke(context.Background(), NewContext(sender), NoInput{})
	if err != nil || fallback != (ClientKeyInfo{KeyIndex: "19", ExpireTime: "1800"}) {
		t.Fatalf("fallback = %#v, %v", fallback, err)
	}

	// JavaScript's || fallback also applies to explicitly present numeric zero.
	sender.result.ResponseData = concatOracle(oracleMessage(4, concatOracle(
		oracleVarint(2, 0), oracleString(3, ""), oracleVarint(4, 0),
	)))
	fallback, err = ForceFetchClientKey.Invoke(context.Background(), NewContext(sender), NoInput{})
	if err != nil || fallback != (ClientKeyInfo{KeyIndex: "19", ExpireTime: "1800"}) {
		t.Fatalf("explicit-zero fallback = %#v, %v", fallback, err)
	}

	errorResponse, err := EncodeOidbEnvelope(proton.OidbActionsBaseOidbClientKeyRespSchema, OidbEnvelope{
		Command: 0x102a, SubCommand: 1, ErrorCode: 9001, ErrorMsg: "ticket rejected",
	})
	if err != nil {
		t.Fatal(err)
	}
	sender.result.ResponseData = errorResponse
	_, err = ForceFetchClientKey.Invoke(context.Background(), NewContext(sender), NoInput{})
	var oidbErr *OidbError
	if !errors.As(err, &oidbErr) || oidbErr.Code != 9001 || oidbErr.ServerMsg != "ticket rejected" {
		t.Fatalf("client-key error = %#v", err)
	}
}

func TestWebRegistryEntries(t *testing.T) {
	for _, test := range []struct {
		name       string
		subcommand int32
	}{
		{"get-pskey", 0},
		{"force-fetch-client-key", 1},
	} {
		entry, ok := DefaultRegistry.Lookup("web", test.name)
		if !ok || entry.Command != 0x102a || entry.SubCommand != test.subcommand || entry.UINForm {
			t.Errorf("web/%s entry = %#v, found=%v", test.name, entry, ok)
		}
	}
}
