package file

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestFakeSenderUploadGroupFileRoundTrip(t *testing.T) {
	responseBody := mustMarshal(t, acidifyschemas.OidbOidb0x6D6RespSchema, wire.Message{
		"uploadFile": wire.Message{"fileId": "group-file", "fileKey": []byte{1}, "checkKey": []byte{2}, "uploadIp": "1.2.3.4", "uploadPort": int32(80)},
	})
	sender := &fakeSender{responses: []system.SsoResponse{successfulOIDBResponse(t, 0x6d6, 0, responseBody)}}
	input := UploadGroupFileInput{
		GroupUin: 10001, FileName: "a.txt", FileSize: 4096,
		FileMd5: []byte{1, 2, 3}, FileSha1: []byte{4, 5}, FileTriSha1: []byte{0xaa, 0xbb}, ParentFolderId: "/docs",
	}
	result, err := CallUploadGroupFile(context.Background(), newFakeDispatcher(sender), input)
	if err != nil {
		t.Fatal(err)
	}
	if result.FileId != "group-file" || result.UploadIp != "1.2.3.4" || result.UploadPort != 80 {
		t.Fatalf("result = %#v", result)
	}
	if len(sender.requests) != 1 {
		t.Fatalf("requests = %d", len(sender.requests))
	}
	request := sender.requests[0]
	if request.Command != "OidbSvcTrpcTcp.0x6d6_0" || request.Sequence != 73 || request.SsoReservedMsgType != 32 || request.RequestType != system.RequestD2Auth || request.EncryptType != system.EncryptWithD2Key {
		t.Fatalf("request = %#v", request)
	}
	envelope, err := service.DecodeOIDBEnvelope(request.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Command != 0x6d6 || envelope.Service != 0 || !envelope.Reserved {
		t.Fatalf("envelope = %#v", envelope)
	}
	wantBody := mustHex(t, "0a2f08914e1007186620062a052f646f63733205612e7478743a062f612e7478744080204a0204055202aabb5a030102031a0022002a003200")
	if !bytes.Equal(envelope.Body, wantBody) {
		t.Fatalf("request body = %x, want %x", envelope.Body, wantBody)
	}
}

func TestCallHelpersCommandsAndMetadata(t *testing.T) {
	tests := []struct {
		name       string
		command    string
		oidb       bool
		oidbCmd    int32
		subcommand int32
		reserved   bool
		call       func(context.Context, *service.Dispatcher) error
	}{
		{"UploadGroupFile", "OidbSvcTrpcTcp.0x6d6_0", true, 0x6d6, 0, true, func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallUploadGroupFile(ctx, d, UploadGroupFileInput{})
			return err
		}},
		{"UploadPrivateFile", "OidbSvcTrpcTcp.0xe37_1700", true, 0xe37, 1700, false, func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallUploadPrivateFile(ctx, d, UploadPrivateFileInput{})
			return err
		}},
		{"GetGroupFileDownloadUrl", "OidbSvcTrpcTcp.0x6d6_2", true, 0x6d6, 2, true, func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallGetGroupFileDownloadUrl(ctx, d, GetGroupFileDownloadUrlInput{})
			return err
		}},
		{"GetPrivateFileDownloadUrl", "OidbSvcTrpcTcp.0xe37_1200", true, 0xe37, 1200, true, func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallGetPrivateFileDownloadUrl(ctx, d, GetPrivateFileDownloadUrlInput{})
			return err
		}},
		{"GetGroupFileList", "OidbSvcTrpcTcp.0x6d8_1", true, 0x6d8, 1, true, func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallGetGroupFileList(ctx, d, GetGroupFileListInput{})
			return err
		}},
		{"RenameGroupFile", "OidbSvcTrpcTcp.0x6d6_4", true, 0x6d6, 4, true, func(ctx context.Context, d *service.Dispatcher) error {
			return CallRenameGroupFile(ctx, d, RenameGroupFileInput{})
		}},
		{"MoveGroupFile", "OidbSvcTrpcTcp.0x6d6_5", true, 0x6d6, 5, true, func(ctx context.Context, d *service.Dispatcher) error {
			return CallMoveGroupFile(ctx, d, MoveGroupFileInput{})
		}},
		{"DeleteGroupFile", "OidbSvcTrpcTcp.0x6d6_3", true, 0x6d6, 3, true, func(ctx context.Context, d *service.Dispatcher) error {
			return CallDeleteGroupFile(ctx, d, DeleteGroupFileInput{})
		}},
		{"PersistGroupFile", "OidbSvcTrpcTcp.0x6d9_0", true, 0x6d9, 0, true, func(ctx context.Context, d *service.Dispatcher) error {
			return CallPersistGroupFile(ctx, d, PersistGroupFileInput{})
		}},
		{"CreateGroupFolder", "OidbSvcTrpcTcp.0x6d7_0", true, 0x6d7, 0, true, func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallCreateGroupFolder(ctx, d, CreateGroupFolderInput{})
			return err
		}},
		{"RenameGroupFolder", "OidbSvcTrpcTcp.0x6d7_2", true, 0x6d7, 2, true, func(ctx context.Context, d *service.Dispatcher) error {
			return CallRenameGroupFolder(ctx, d, RenameGroupFolderInput{})
		}},
		{"DeleteGroupFolder", "OidbSvcTrpcTcp.0x6d7_1", true, 0x6d7, 1, true, func(ctx context.Context, d *service.Dispatcher) error {
			return CallDeleteGroupFolder(ctx, d, DeleteGroupFolderInput{})
		}},
		{"BroadcastGroupFile", "OidbSvcTrpcTcp.0x6d9_4", true, 0x6d9, 4, false, func(ctx context.Context, d *service.Dispatcher) error {
			return CallBroadcastGroupFile(ctx, d, BroadcastGroupFileInput{})
		}},
		{"BroadcastPrivateFile", "MessageSvc.PbSendMsg", false, 0, 0, false, func(ctx context.Context, d *service.Dispatcher) error {
			_, err := CallBroadcastPrivateFile(ctx, d, BroadcastPrivateFileInput{})
			return err
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := system.SsoResponse{}
			if test.oidb {
				response = successfulOIDBResponse(t, test.oidbCmd, test.subcommand, nil)
			}
			sender := &fakeSender{responses: []system.SsoResponse{response}}
			if err := test.call(context.Background(), newFakeDispatcher(sender)); err != nil {
				t.Fatal(err)
			}
			if len(sender.requests) != 1 {
				t.Fatalf("requests = %d", len(sender.requests))
			}
			request := sender.requests[0]
			if request.Command != test.command || request.Sequence != 73 || request.SsoReservedMsgType != 32 || request.RequestType != system.RequestD2Auth || request.EncryptType != system.EncryptWithD2Key {
				t.Fatalf("request = %#v", request)
			}
			if test.oidb {
				envelope, err := service.DecodeOIDBEnvelope(request.Payload)
				if err != nil {
					t.Fatal(err)
				}
				if envelope.Command != test.oidbCmd || envelope.Service != test.subcommand || envelope.Reserved != test.reserved {
					t.Fatalf("envelope = %#v", envelope)
				}
			} else if _, err := wire.Unmarshal(acidifyschemas.MessageActionPbSendMsgReqSchema, request.Payload); err != nil {
				t.Fatalf("private broadcast body: %v", err)
			}
		})
	}
}

func TestCallGetAllGroupFilesPaginatesLikeFileOps(t *testing.T) {
	firstBody := mustMarshal(t, acidifyschemas.OidbGroupFileListRespSchema, wire.Message{
		"listResp": wire.Message{"isEnd": false, "items": []wire.Message{{
			"type": int32(1), "fileInfo": wire.Message{"fileId": "page-one-file"},
		}}},
	})
	secondBody := mustMarshal(t, acidifyschemas.OidbGroupFileListRespSchema, wire.Message{
		"listResp": wire.Message{"isEnd": true, "items": []wire.Message{{
			"type": int32(2), "folderInfo": wire.Message{"folderId": "page-two-folder"},
		}}},
	})
	sender := &fakeSender{responses: []system.SsoResponse{
		successfulOIDBResponse(t, 0x6d8, 1, firstBody),
		successfulOIDBResponse(t, 0x6d8, 1, secondBody),
	}}
	got, err := CallGetAllGroupFiles(context.Background(), newFakeDispatcher(sender), 10001, "/docs", 7)
	if err != nil {
		t.Fatal(err)
	}
	want := GroupFileSystemList{
		Files:   []GroupFileEntry{{FileId: "page-one-file"}},
		Folders: []GroupFolderEntry{{FolderId: "page-two-folder"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("result = %#v, want %#v", got, want)
	}
	if len(sender.requests) != 2 {
		t.Fatalf("requests = %d", len(sender.requests))
	}
	for index, request := range sender.requests {
		envelope, err := service.DecodeOIDBEnvelope(request.Payload)
		if err != nil {
			t.Fatal(err)
		}
		list := childMessage(decodeBody(t, acidifyschemas.OidbGroupFileListReqSchema, envelope.Body), "listReq")
		if got, want := int32Value(list, "startIndex"), int32(7+index*100); got != want {
			t.Fatalf("request %d startIndex = %d, want %d", index, got, want)
		}
		if got := int32Value(list, "fileCount"); got != 100 {
			t.Fatalf("request %d fileCount = %d", index, got)
		}
		if got := stringValue(list, "targetDirectory"); got != "/docs" {
			t.Fatalf("request %d targetDirectory = %q", index, got)
		}
	}
}

func TestCallGetAllGroupFilesBoundsPermanentNonEnd(t *testing.T) {
	body := mustMarshal(t, acidifyschemas.OidbGroupFileListRespSchema, wire.Message{
		"listResp": wire.Message{"isEnd": false, "items": []wire.Message{{
			"type": int32(1), "fileInfo": wire.Message{"fileId": "file"},
		}}},
	})
	response := successfulOIDBResponse(t, 0x6d8, 1, body)
	responses := make([]system.SsoResponse, maxPaginationPages)
	for index := range responses {
		responses[index] = response
	}
	sender := &fakeSender{responses: responses}
	got, err := CallGetAllGroupFiles(context.Background(), newFakeDispatcher(sender), 10001, "/", 0)
	if got.Files != nil || got.Folders != nil {
		t.Fatalf("partial files returned with pagination error: %#v", got)
	}
	var paginationErr *PaginationError
	if !errors.As(err, &paginationErr) || paginationErr.Reason != paginationPageLimit {
		t.Fatalf("error = %#v, want page-limit PaginationError", err)
	}
	if paginationErr.Pages != maxPaginationPages || len(sender.requests) != maxPaginationPages {
		t.Fatalf("pages = %d, requests = %d, want %d", paginationErr.Pages, len(sender.requests), maxPaginationPages)
	}
	for _, requestIndex := range []int{0, maxPaginationPages - 1} {
		envelope, decodeErr := service.DecodeOIDBEnvelope(sender.requests[requestIndex].Payload)
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		list := childMessage(decodeBody(t, acidifyschemas.OidbGroupFileListReqSchema, envelope.Body), "listReq")
		want := int32(requestIndex * 100)
		if start := int32Value(list, "startIndex"); start != want {
			t.Fatalf("request %d startIndex = %d, want %d", requestIndex, start, want)
		}
	}
}

func TestCallGetAllGroupFilesRejectsIndexWithoutProgress(t *testing.T) {
	body := mustMarshal(t, acidifyschemas.OidbGroupFileListRespSchema, wire.Message{
		"listResp": wire.Message{"isEnd": false, "items": []wire.Message{{
			"type": int32(1), "fileInfo": wire.Message{"fileId": "file"},
		}}},
	})
	sender := &fakeSender{responses: []system.SsoResponse{successfulOIDBResponse(t, 0x6d8, 1, body)}}
	got, err := CallGetAllGroupFiles(context.Background(), newFakeDispatcher(sender), 10001, "/", int32(1<<31-1))
	if got.Files != nil || got.Folders != nil {
		t.Fatalf("partial files returned with pagination error: %#v", got)
	}
	var paginationErr *PaginationError
	if !errors.As(err, &paginationErr) || paginationErr.Reason != paginationNoProgress || paginationErr.Pages != 1 {
		t.Fatalf("error = %#v, want no-progress PaginationError after one page", err)
	}
	if len(sender.requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(sender.requests))
	}
}

func TestFilePaginationSharesOneDeadlineAcrossPages(t *testing.T) {
	firstBody := mustMarshal(t, acidifyschemas.OidbGroupFileListRespSchema, wire.Message{
		"listResp": wire.Message{"isEnd": false},
	})
	lastBody := mustMarshal(t, acidifyschemas.OidbGroupFileListRespSchema, wire.Message{
		"listResp": wire.Message{"isEnd": true},
	})
	sender := &fakeSender{responses: []system.SsoResponse{
		successfulOIDBResponse(t, 0x6d8, 1, firstBody),
		successfulOIDBResponse(t, 0x6d8, 1, lastBody),
	}}
	var deadlines []time.Time
	sender.observeContext = func(ctx context.Context) {
		deadline, _ := ctx.Deadline()
		deadlines = append(deadlines, deadline)
	}
	if _, err := CallGetAllGroupFiles(context.Background(), newFakeDispatcher(sender), 10001, "/", 0, time.Minute); err != nil {
		t.Fatal(err)
	}
	if len(deadlines) != 2 || !deadlines[0].Equal(deadlines[1]) {
		t.Fatalf("page deadlines = %v, want two identical deadlines", deadlines)
	}
}
