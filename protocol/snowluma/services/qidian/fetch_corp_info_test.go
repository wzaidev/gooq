package qidian_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/ext"
	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/snowluma/services/qidian"
	"github.com/wzaidev/gooq/wire"
)

type rawCall struct {
	command string
	body    []byte
	timeout []time.Duration
}

type fakeSender struct {
	call   rawCall
	result ext.SendPacketResult
	err    error
}

func (f *fakeSender) SendRawPacket(_ context.Context, command string, body []byte, timeout ...time.Duration) (ext.SendPacketResult, error) {
	f.call = rawCall{command: command, body: append([]byte(nil), body...), timeout: append([]time.Duration(nil), timeout...)}
	return f.result, f.err
}

func response(t *testing.T, fields wire.Message) []byte {
	t.Helper()
	encoded, err := wire.Marshal(proton.QidianCorpQidianCorpInfoResponseSchema, fields)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	return encoded
}

func TestFetchCorpInfoUsesSsoCorpInfoAndMapsAllFields(t *testing.T) {
	sender := &fakeSender{result: ext.SendPacketResult{
		Success: true, GotResponse: true,
		ResponseData: response(t, wire.Message{
			"corpName": "示例企业", "intro": "简介", "website": "https://example.invalid",
			"slogan": "标语", "address": "地址", "phone": "10000", "email": "corp@example.invalid",
		}),
	}}
	timeout := 2700 * time.Millisecond
	info, err := qidian.FetchCorpInfo(context.Background(), sender, 300, timeout)
	if err != nil {
		t.Fatalf("FetchCorpInfo: %v", err)
	}
	want := &qidian.CorpInfo{
		Name: "示例企业", Intro: "简介", Website: "https://example.invalid", Slogan: "标语",
		Address: "地址", Phone: "10000", Email: "corp@example.invalid",
	}
	if !reflect.DeepEqual(info, want) {
		t.Fatalf("info = %#v, want %#v", info, want)
	}
	if sender.call.command != qidian.QidianCorpInfoCommand {
		t.Fatalf("command = %q", sender.call.command)
	}
	// field 1 / varint 300: the request is the raw Qidian body, not an OIDB envelope.
	if !reflect.DeepEqual(sender.call.body, []byte{0x08, 0xac, 0x02}) {
		t.Fatalf("request bytes = %x", sender.call.body)
	}
	if !reflect.DeepEqual(sender.call.timeout, []time.Duration{timeout}) {
		t.Fatalf("timeout = %v", sender.call.timeout)
	}
}

func TestFetchCorpInfoBestEffortNullAndPartialMapping(t *testing.T) {
	tests := []struct {
		name   string
		result ext.SendPacketResult
		want   *qidian.CorpInfo
	}{
		{name: "packet failure", result: ext.SendPacketResult{GotResponse: true, ResponseData: response(t, wire.Message{"corpName": "ignored"})}},
		{name: "no response", result: ext.SendPacketResult{Success: true}},
		{name: "empty body", result: ext.SendPacketResult{Success: true, GotResponse: true}},
		{name: "missing name", result: ext.SendPacketResult{Success: true, GotResponse: true, ResponseData: response(t, wire.Message{"intro": "ignored"})}},
		{
			name: "missing optional fields stay empty",
			result: ext.SendPacketResult{Success: true, GotResponse: true, ResponseData: response(t, wire.Message{
				"corpName": "企业", "phone": "123",
			})},
			want: &qidian.CorpInfo{Name: "企业", Phone: "123"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sender := &fakeSender{result: test.result}
			got, err := qidian.FetchQidianCorpInfo(context.Background(), sender, 10001)
			if err != nil {
				t.Fatalf("FetchQidianCorpInfo: %v", err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("got %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestFetchCorpInfoDoesNotHideTransportOrDecodeFailures(t *testing.T) {
	transportErr := errors.New("transport unavailable")
	sender := &fakeSender{err: transportErr}
	if _, err := qidian.FetchCorpInfo(context.Background(), sender, 1); !errors.Is(err, transportErr) {
		t.Fatalf("transport error = %v", err)
	}

	sender = &fakeSender{result: ext.SendPacketResult{Success: true, GotResponse: true, ResponseData: []byte{0xff}}}
	if _, err := qidian.FetchCorpInfo(context.Background(), sender, 1); err == nil {
		t.Fatal("malformed protobuf unexpectedly succeeded")
	}
}
