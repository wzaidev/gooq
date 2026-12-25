package web

import (
	"context"
	"strings"
	"testing"
)

func TestAcidifyGroupEssenceDefaults(t *testing.T) {
	for _, test := range []struct {
		name        string
		body        string
		wantEnd     bool
		wantEntries int
	}{
		{name: "entire response defaults", body: `{}`},
		{name: "data defaults", body: `{"retcode":0,"data":{}}`},
		{name: "retcode and is_end default", body: `{"data":{"msg_list":null}}`},
		{name: "null list before end", body: `{"data":{"is_end":false,"msg_list":null}}`},
		{name: "omitted ended list", body: `{"data":{"is_end":true}}`, wantEnd: true},
		{name: "present list still decodes", body: `{"data":{"msg_list":[{"msg_seq":9}]}}`, wantEntries: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := groupNoticeProfileClient(t, ProtocolAcidify, test.body)
			result, err := client.GetGroupEssenceMsg(context.Background(), "123", 0, 50)
			if err != nil {
				t.Fatal(err)
			}
			if result.RetCode != 0 || result.RetMsg != "" || result.Data.IsEnd != test.wantEnd {
				t.Fatalf("result = %#v", result)
			}
			if result.Data.MsgList == nil || len(result.Data.MsgList) != test.wantEntries {
				t.Fatalf("msg_list = %#v, want non-nil length %d", result.Data.MsgList, test.wantEntries)
			}
			if test.wantEntries == 1 && (result.Data.MsgList[0] == nil || result.Data.MsgList[0].MsgSeq != 9) {
				t.Fatalf("decoded message = %#v", result.Data.MsgList[0])
			}
		})
	}
}

func TestSnowLumaGroupEssenceRequiredFieldsRemainStrict(t *testing.T) {
	for _, test := range []struct {
		name    string
		body    string
		wantErr string
	}{
		{name: "retcode", body: `{}`, wantErr: "retcode is missing"},
		{name: "data", body: `{"retcode":0}`, wantErr: "data.is_end is missing"},
		{name: "is_end", body: `{"retcode":0,"data":{"msg_list":[]}}`, wantErr: "data.is_end is missing"},
		{name: "omitted list before end", body: `{"retcode":0,"data":{"is_end":false}}`, wantErr: "msg_list is missing before the end"},
		{name: "null list before end", body: `{"retcode":0,"data":{"is_end":false,"msg_list":null}}`, wantErr: "msg_list is missing before the end"},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := groupNoticeProfileClient(t, ProtocolSnowLuma, test.body)
			_, err := client.GetGroupEssenceMsg(context.Background(), "123", 0, 50)
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("err = %v, want substring %q", err, test.wantErr)
			}
		})
	}

	client := groupNoticeProfileClient(t, ProtocolSnowLuma, `{"retcode":0,"data":{"is_end":true,"msg_list":null}}`)
	result, err := client.GetGroupEssenceMsg(context.Background(), "123", 0, 50)
	if err != nil || result.Data.MsgList == nil || len(result.Data.MsgList) != 0 {
		t.Fatalf("ended empty page = %#v, err = %v", result, err)
	}
}
