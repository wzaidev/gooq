package flash

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

const testFilesetUUID = "8e40afa1-829d-498b-852f-092394ddb31f"

func newCreateSender(t *testing.T) *fakeSender {
	t.Helper()
	return &fakeSender{handle: func(_ context.Context, request system.PacketRequest) (system.SsoResponse, error) {
		envelope := requestEnvelope(t, request)
		switch {
		case envelope.Command == 0x93cf && envelope.Service == 1:
			body := testMarshal(t, schemas.OidbActionsFlashTransferFlashApplyFilesetRespSchema, wire.Message{
				"filesetUuid": testFilesetUUID, "uploadKey": testFilesetUUID,
				"uploadUrl": "https://qfile.qq.com/q/share-code", "expire": uint64(2000), "ttl": uint32(100),
			})
			return successfulOIDBResponse(t, envelope.Command, envelope.Service, body), nil
		case envelope.Command == 0x93d0 && envelope.Service == 1:
			body := testMarshal(t, schemas.OidbActionsFlashTransferFlashCommitFileRespSchema, wire.Message{
				"field1": uint32(1), "filesetUuid": testFilesetUUID, "uploadKey": testFilesetUUID,
			})
			return successfulOIDBResponse(t, envelope.Command, envelope.Service, body), nil
		case envelope.Command == 0x12a9 && envelope.Service == 100:
			prepare := testUnmarshal(t, schemas.OidbActionsFlashTransferFlashPrepareUploadReqSchema, envelope.Body)
			info := child(child(child(prepare, "payload"), "wrapper"), "fileInfo")
			// Main files have no dimensions and require slices. Thumbnails take
			// the seconds-pass branch, while still requiring apply-upload.
			if uint32Value(info, "field6") == 0 {
				body := testMarshal(t, schemas.OidbActionsFlashTransferFlashPrepareUploadRespSchema, wire.Message{
					"rkeyWrap": wire.Message{"rkey": "rkey-" + stringValue(child(child(prepare, "payload"), "filesetWrap"), "fileUuid")},
				})
				return successfulOIDBResponse(t, envelope.Command, envelope.Service, body), nil
			}
			return successfulOIDBResponse(t, envelope.Command, envelope.Service, nil), nil
		case (envelope.Command == 0x93db || envelope.Command == 0x93d1) && envelope.Service == 1,
			envelope.Command == 0x12a9 && envelope.Service == 103:
			return successfulOIDBResponse(t, envelope.Command, envelope.Service, nil), nil
		default:
			return oidbResponse(t, envelope.Command, envelope.Service, 999, "unexpected operation", nil), nil
		}
	}}
}

func TestCreateCompleteMultiFileChain(t *testing.T) {
	dataA := synthBytes(ChunkSize+11, 1)
	dataB := synthBytes(29, 2)
	sourceA := &countingSource{data: dataA}
	sourceB := &countingSource{data: dataB}
	sender := newCreateSender(t)
	success := testMarshal(t, schemas.OidbActionsFlashTransferFlashSliceUploadRespSchema, wire.Message{"status": "success"})
	var sliceRequests []wire.Message
	var oidbAtFirstSlice int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if oidbAtFirstSlice == 0 {
			oidbAtFirstSlice = int32(len(sender.Requests()))
		}
		body, _ := io.ReadAll(request.Body)
		message, err := wire.Unmarshal(schemas.OidbActionsFlashTransferFlashSliceUploadBodySchema, body)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		sliceRequests = append(sliceRequests, message)
		_, _ = writer.Write(success)
	}))
	defer server.Close()
	var progress []Progress
	client := NewClient(newFakeDispatcher(sender), UploaderInfo{UIN: "10001", Nickname: "self", UID: "self-uid"})
	client.HTTPClient = server.Client()
	client.SliceUploadURL = server.URL
	client.Random = bytes.NewReader(make([]byte, 4096))
	client.Now = func() time.Time { return time.Unix(1781871226, 0) }
	client.OnProgress = func(value Progress) { progress = append(progress, value) }
	created, err := client.Create(context.Background(), CreateRequest{Files: []FileInput{
		{Source: sourceA, Name: "a.mp4", FileUUID: "file-a"},
		{Source: sourceB, Name: "b.zip", FileUUID: "file-b"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if created.FilesetUUID != testFilesetUUID || created.ShareURL != "https://qfile.qq.com/q/share-code" {
		t.Fatalf("wrong create result: %#v", created)
	}
	if sourceA.opens.Load() != 2 || sourceB.opens.Load() != 2 {
		t.Fatalf("source opens = %d/%d, want two passes each", sourceA.opens.Load(), sourceB.opens.Load())
	}
	if len(sliceRequests) != 3 || oidbAtFirstSlice != 7 {
		t.Fatalf("slices=%d OIDB before first slice=%d, want 3 and 7", len(sliceRequests), oidbAtFirstSlice)
	}
	for _, request := range sliceRequests {
		if uint32Value(request, "appid") != MainAppID {
			t.Fatalf("unexpected thumbnail HTTP slice: appid=%d", uint32Value(request, "appid"))
		}
	}
	requests := sender.Requests()
	if len(requests) != 12 { // 3 setup + 4 main prepare/apply + 4 thumbnail + status.
		t.Fatalf("OIDB calls = %d, want 12", len(requests))
	}
	if requests[len(requests)-1].Command != "OidbSvcTrpcTcp.0x93d1_1" {
		t.Fatalf("last command = %q, want set-status", requests[len(requests)-1].Command)
	}
	commitEnvelope := requestEnvelope(t, requests[1])
	commit := testUnmarshal(t, schemas.OidbActionsFlashTransferFlashCommitFileReqSchema, commitEnvelope.Body)
	entries := children(commit, "commitInfo")
	if len(entries) != 2 || uint32Value(entries[0], "field6") != 1 || uint32Value(entries[1], "field6") != 2 ||
		uint32Value(entries[0], "formatCode") != 2 || uint32Value(entries[1], "formatCode") != 4 {
		t.Fatalf("wrong multi-file commit: %#v", entries)
	}
	applyEnvelope := requestEnvelope(t, requests[0])
	apply := testUnmarshal(t, schemas.OidbActionsFlashTransferFlashApplyFilesetReqSchema, applyEnvelope.Body)
	if stringValue(child(apply, "fileInfo"), "fileName") != "a.mp4等2个文件" ||
		uint64Value(child(apply, "fileInfo"), "fileSize") != uint64(len(dataA)+len(dataB)) {
		t.Fatalf("wrong fileset title/size: %#v", apply)
	}
	if len(progress) != 3 || progress[len(progress)-1].Uploaded != int64(len(dataB)) {
		t.Fatalf("progress = %#v", progress)
	}
}

func TestCreateSliceFailureStopsBeforeStatus(t *testing.T) {
	sender := newCreateSender(t)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "disk full", http.StatusInternalServerError)
	}))
	defer server.Close()
	client := NewClient(newFakeDispatcher(sender), UploaderInfo{UIN: "1", UID: "u_1"})
	client.HTTPClient = server.Client()
	client.SliceUploadURL = server.URL
	_, err := client.Create(context.Background(), CreateRequest{Files: []FileInput{
		{Source: &countingSource{data: []byte("abc")}, Name: "a.txt", FileUUID: "file-a"},
	}})
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("error = %v", err)
	}
	for _, request := range sender.Requests() {
		if request.Command == "OidbSvcTrpcTcp.0x93d1_1" {
			t.Fatal("set-status called after failed slice")
		}
	}
}

func TestCreateRejectsEmptyBeforeNetwork(t *testing.T) {
	sender := newCreateSender(t)
	client := NewClient(newFakeDispatcher(sender), UploaderInfo{UIN: "1", UID: "u_1"})
	_, err := client.Create(context.Background(), CreateRequest{Files: []FileInput{
		{Source: &countingSource{data: nil}, Name: "empty.bin"},
	}})
	if err == nil || len(sender.Requests()) != 0 {
		t.Fatalf("error=%v requests=%d", err, len(sender.Requests()))
	}
}

func TestManagementOperationsUseRealServices(t *testing.T) {
	sender := &fakeSender{handle: func(_ context.Context, request system.PacketRequest) (system.SsoResponse, error) {
		envelope := requestEnvelope(t, request)
		if envelope.Command == 0x93d2 || envelope.Command == 0x93d3 {
			schema := schemas.OidbActionsFlashTransferFlashListFilesetsRespSchema
			if envelope.Command == 0x93d3 {
				schema = schemas.OidbActionsFlashTransferFlashGetDetailRespSchema
			}
			body := testMarshal(t, schema, wire.Message{"entries": []wire.Message{{
				"filesetUuid": testFilesetUUID, "uploadUrlWrap": wire.Message{"uploadUrl": "https://qfile.qq.com/q/code"},
			}}})
			return successfulOIDBResponse(t, envelope.Command, envelope.Service, body), nil
		}
		return successfulOIDBResponse(t, envelope.Command, envelope.Service, nil), nil
	}}
	client := NewClient(newFakeDispatcher(sender), UploaderInfo{})
	client.OIDBTimeout = 25 * time.Millisecond
	ctx := context.Background()
	if _, err := client.List(ctx, ListFilesetsInput{}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Detail(ctx, testFilesetUUID); err != nil {
		t.Fatal(err)
	}
	if err := client.Delete(ctx, testFilesetUUID); err != nil {
		t.Fatal(err)
	}
	if err := client.Rename(ctx, testFilesetUUID, "renamed.bin"); err != nil {
		t.Fatal(err)
	}
	if err := client.SetStatus(ctx, SetStatusInput{FilesetUUID: testFilesetUUID}); err != nil {
		t.Fatal(err)
	}
	if err := client.Send(ctx, SendInput{FilesetUUID: testFilesetUUID, GroupUin: 123}); err != nil {
		t.Fatal(err)
	}
	share, err := client.ShareLink(ctx, testFilesetUUID)
	if err != nil || share != "https://qfile.qq.com/q/code" {
		t.Fatalf("share=%q err=%v", share, err)
	}
	requests := sender.Requests()
	if len(requests) != 7 {
		t.Fatalf("requests = %d, want 7", len(requests))
	}
	for index, timeouts := range sender.timeouts {
		if len(timeouts) != 1 || timeouts[0] != 25*time.Millisecond {
			t.Errorf("request %d timeouts = %v, want [25ms]", index, timeouts)
		}
	}
	rename := requestEnvelope(t, requests[3])
	if rename.Command != 0x9427 || rename.Service != 0 || !rename.Reserved {
		t.Fatalf("wrong rename envelope: %#v", rename)
	}
}

func TestCreateOIDBCancellation(t *testing.T) {
	started := make(chan struct{})
	sender := &fakeSender{handle: func(ctx context.Context, _ system.PacketRequest) (system.SsoResponse, error) {
		close(started)
		<-ctx.Done()
		return system.SsoResponse{}, ctx.Err()
	}}
	client := NewClient(newFakeDispatcher(sender), UploaderInfo{UIN: "1", UID: "u_1"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := client.Create(ctx, CreateRequest{Files: []FileInput{{
			Source: &countingSource{data: []byte("abc")}, Name: "a.bin",
		}}})
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}

func TestCreateRejectsShortRandomSource(t *testing.T) {
	client := NewClient(newFakeDispatcher(&fakeSender{}), UploaderInfo{UIN: "1", UID: "u_1"})
	client.Random = bytes.NewReader([]byte{1, 2})
	_, err := client.Create(context.Background(), CreateRequest{Files: []FileInput{{
		Source: &countingSource{data: []byte("abc")}, Name: "a.bin",
	}}})
	if err == nil || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("error = %v", err)
	}
}
