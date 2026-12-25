package file

import (
	"context"
	"errors"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestEveryOIDBServicePreservesEnvelopeErrors(t *testing.T) {
	tests := []struct {
		name       string
		command    int32
		subcommand int32
		parse      func([]byte) error
	}{
		{"UploadGroupFile", 0x6d6, 0, func(payload []byte) error { _, err := UploadGroupFile.Parse(payload); return err }},
		{"UploadPrivateFile", 0xe37, 1700, func(payload []byte) error { _, err := UploadPrivateFile.Parse(payload); return err }},
		{"GetGroupFileDownloadUrl", 0x6d6, 2, func(payload []byte) error { _, err := GetGroupFileDownloadUrl.Parse(payload); return err }},
		{"GetPrivateFileDownloadUrl", 0xe37, 1200, func(payload []byte) error { _, err := GetPrivateFileDownloadUrl.Parse(payload); return err }},
		{"GetGroupFileList", 0x6d8, 1, func(payload []byte) error { _, err := GetGroupFileList.Parse(payload); return err }},
		{"RenameGroupFile", 0x6d6, 4, func(payload []byte) error { _, err := RenameGroupFile.Parse(payload); return err }},
		{"MoveGroupFile", 0x6d6, 5, func(payload []byte) error { _, err := MoveGroupFile.Parse(payload); return err }},
		{"DeleteGroupFile", 0x6d6, 3, func(payload []byte) error { _, err := DeleteGroupFile.Parse(payload); return err }},
		{"PersistGroupFile", 0x6d9, 0, func(payload []byte) error { _, err := PersistGroupFile.Parse(payload); return err }},
		{"CreateGroupFolder", 0x6d7, 0, func(payload []byte) error { _, err := CreateGroupFolder.Parse(payload); return err }},
		{"RenameGroupFolder", 0x6d7, 2, func(payload []byte) error { _, err := RenameGroupFolder.Parse(payload); return err }},
		{"DeleteGroupFolder", 0x6d7, 1, func(payload []byte) error { _, err := DeleteGroupFolder.Parse(payload); return err }},
		{"BroadcastGroupFile", 0x6d9, 4, func(payload []byte) error { _, err := BroadcastGroupFile.Parse(payload); return err }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// The malformed inner body proves the envelope error takes precedence.
			err := test.parse(oidbResponse(t, test.command, test.subcommand, 12345, "business denied", []byte{0x08}).Response)
			var oidbError *service.OidbException
			if !errors.As(err, &oidbError) {
				t.Fatalf("error type = %T: %v", err, err)
			}
			if oidbError.OidbCommand != test.command || oidbError.OidbService != test.subcommand || oidbError.OidbResult != 12345 || oidbError.OidbErrorMsg != "business denied" {
				t.Fatalf("OIDB error = %#v", oidbError)
			}
		})
	}
}

func TestBusinessReturnCodeValidation(t *testing.T) {
	newD6Body := func(field string) []byte {
		return mustMarshal(t, acidifyschemas.OidbOidb0x6D6RespSchema, wire.Message{
			field: wire.Message{"retCode": int32(555), "retMsg": "denied"},
		})
	}
	newD7Body := func(field string) []byte {
		return mustMarshal(t, acidifyschemas.OidbOidb0x6D7RespSchema, wire.Message{
			field: wire.Message{"retCode": int32(555), "retMsg": "denied"},
		})
	}
	tests := []struct {
		name        string
		command     int32
		subcommand  int32
		body        []byte
		wantMessage string
		parse       func([]byte) error
	}{
		{
			name: "UploadGroupFile", command: 0x6d6, subcommand: 0, body: newD6Body("uploadFile"), wantMessage: "denied",
			parse: func(payload []byte) error { _, err := UploadGroupFile.Parse(payload); return err },
		},
		{
			name: "UploadPrivateFile", command: 0xe37, subcommand: 1700, wantMessage: "denied",
			body:  mustMarshal(t, acidifyschemas.OidbOidb0xE37RespSchema, wire.Message{"uploadBody": wire.Message{"retCode": int32(555), "retMsg": "denied"}}),
			parse: func(payload []byte) error { _, err := UploadPrivateFile.Parse(payload); return err },
		},
		{
			name: "GetGroupFileList", command: 0x6d8, subcommand: 1, wantMessage: "",
			body:  mustMarshal(t, acidifyschemas.OidbGroupFileListRespSchema, wire.Message{"listResp": wire.Message{"retCode": int32(555)}}),
			parse: func(payload []byte) error { _, err := GetGroupFileList.Parse(payload); return err },
		},
		{
			name: "RenameGroupFile", command: 0x6d6, subcommand: 4, body: newD6Body("renameFile"), wantMessage: "denied",
			parse: func(payload []byte) error { _, err := RenameGroupFile.Parse(payload); return err },
		},
		{
			name: "MoveGroupFile", command: 0x6d6, subcommand: 5, body: newD6Body("moveFile"), wantMessage: "denied",
			parse: func(payload []byte) error { _, err := MoveGroupFile.Parse(payload); return err },
		},
		{
			name: "DeleteGroupFile", command: 0x6d6, subcommand: 3, body: newD6Body("deleteFile"), wantMessage: "denied",
			parse: func(payload []byte) error { _, err := DeleteGroupFile.Parse(payload); return err },
		},
		{
			name: "CreateGroupFolder", command: 0x6d7, subcommand: 0, body: newD7Body("createFolder"), wantMessage: "denied",
			parse: func(payload []byte) error { _, err := CreateGroupFolder.Parse(payload); return err },
		},
		{
			name: "RenameGroupFolder", command: 0x6d7, subcommand: 2, body: newD7Body("renameFolder"), wantMessage: "denied",
			parse: func(payload []byte) error { _, err := RenameGroupFolder.Parse(payload); return err },
		},
		{
			name: "DeleteGroupFolder", command: 0x6d7, subcommand: 1, body: newD7Body("deleteFolder"), wantMessage: "denied",
			parse: func(payload []byte) error { _, err := DeleteGroupFolder.Parse(payload); return err },
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.parse(successfulOIDBPayload(t, test.command, test.subcommand, test.body))
			var internalError *service.ServiceInternalException
			if !errors.As(err, &internalError) {
				t.Fatalf("error type = %T: %v", err, err)
			}
			if internalError.ServiceName != test.name || internalError.RetCode != 555 || internalError.RetMsg != test.wantMessage {
				t.Fatalf("internal error = %#v", internalError)
			}
		})
	}
}

func TestMalformedResponseErrors(t *testing.T) {
	tests := []struct {
		name    string
		command int32
		service int32
		parse   func([]byte) error
	}{
		{"UploadGroupFile", 0x6d6, 0, func(payload []byte) error { _, err := UploadGroupFile.Parse(payload); return err }},
		{"UploadPrivateFile", 0xe37, 1700, func(payload []byte) error { _, err := UploadPrivateFile.Parse(payload); return err }},
		{"GetGroupFileDownloadUrl", 0x6d6, 2, func(payload []byte) error { _, err := GetGroupFileDownloadUrl.Parse(payload); return err }},
		{"GetPrivateFileDownloadUrl", 0xe37, 1200, func(payload []byte) error { _, err := GetPrivateFileDownloadUrl.Parse(payload); return err }},
		{"GetGroupFileList", 0x6d8, 1, func(payload []byte) error { _, err := GetGroupFileList.Parse(payload); return err }},
		{"RenameGroupFile", 0x6d6, 4, func(payload []byte) error { _, err := RenameGroupFile.Parse(payload); return err }},
		{"MoveGroupFile", 0x6d6, 5, func(payload []byte) error { _, err := MoveGroupFile.Parse(payload); return err }},
		{"DeleteGroupFile", 0x6d6, 3, func(payload []byte) error { _, err := DeleteGroupFile.Parse(payload); return err }},
		{"CreateGroupFolder", 0x6d7, 0, func(payload []byte) error { _, err := CreateGroupFolder.Parse(payload); return err }},
		{"RenameGroupFolder", 0x6d7, 2, func(payload []byte) error { _, err := RenameGroupFolder.Parse(payload); return err }},
		{"DeleteGroupFolder", 0x6d7, 1, func(payload []byte) error { _, err := DeleteGroupFolder.Parse(payload); return err }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.parse(successfulOIDBPayload(t, test.command, test.service, []byte{0x08})); err == nil {
				t.Fatal("malformed inner response unexpectedly succeeded")
			}
		})
	}
	if _, err := BroadcastPrivateFile.Parse([]byte{0x08}); err == nil {
		t.Fatal("malformed BroadcastPrivateFile response unexpectedly succeeded")
	}
}

func TestDispatcherErrorsRemainVisible(t *testing.T) {
	extra := "sso denied"
	sender := &fakeSender{responses: []system.SsoResponse{{RetCode: 140400, Extra: &extra}}}
	_, err := CallUploadGroupFile(context.Background(), newFakeDispatcher(sender), UploadGroupFileInput{})
	var serviceError *service.ServiceException
	if !errors.As(err, &serviceError) || serviceError.Cmd != "OidbSvcTrpcTcp.0x6d6_0" || serviceError.RetCode != 140400 || serviceError.Extra != extra {
		t.Fatalf("SSO error = %#v (%v)", serviceError, err)
	}

	transportError := errors.New("network unavailable")
	sender = &fakeSender{errors: []error{transportError}}
	_, err = CallBroadcastPrivateFile(context.Background(), newFakeDispatcher(sender), BroadcastPrivateFileInput{})
	if !errors.Is(err, transportError) {
		t.Fatalf("transport error = %v", err)
	}
}
