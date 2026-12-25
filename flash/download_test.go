package flash

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

const resolvedMainURL = "https://multimedia.qfile.qq.com/download?appid=14901&fileid=main-id&rkey=main-rkey"

func metadataResponse(t *testing.T, fileID string) []byte {
	t.Helper()
	return testMarshal(t, schemas.OidbActionsFlashTransferFlashGetDownloadUrlRespSchema, wire.Message{
		"entry": wire.Message{"fileInfo": []wire.Message{{
			"filesetUuid": testFilesetUUID, "fileUuid": "file-uuid", "field6": uint32(1),
			"fileName": "file.bin", "fileSize": uint64(4), "mainFile": wire.Message{"fileId": fileID},
		}}},
	})
}

func mainDownloadResponse(t *testing.T, includeURL bool) []byte {
	t.Helper()
	if !includeURL {
		return nil
	}
	raw := []byte("multimedia.qfile.qq.com\x00/download?appid=14901&fileid=main-id\x00rkey=main-rkey")
	return testMarshal(t, schemas.OidbActionsFlashTransferFlashGetDownloadRespSchema, wire.Message{"body": raw})
}

func newDownloadSender(t *testing.T, emptyFirst *atomic.Int32, includeURL bool) *fakeSender {
	t.Helper()
	return &fakeSender{handle: func(_ context.Context, request system.PacketRequest) (system.SsoResponse, error) {
		envelope := requestEnvelope(t, request)
		switch {
		case envelope.Command == 0x93d4 && envelope.Service == 1:
			fileID := "main-id"
			if emptyFirst != nil && emptyFirst.CompareAndSwap(0, 1) {
				fileID = ""
			}
			return successfulOIDBResponse(t, envelope.Command, envelope.Service, metadataResponse(t, fileID)), nil
		case envelope.Command == 0x12a9 && envelope.Service == 200:
			return successfulOIDBResponse(t, envelope.Command, envelope.Service, mainDownloadResponse(t, includeURL)), nil
		default:
			return oidbResponse(t, envelope.Command, envelope.Service, 999, "unexpected", nil), nil
		}
	}}
}

func TestResolveDownloadPollsOnlyForMissingMainID(t *testing.T) {
	var first atomic.Int32
	sender := newDownloadSender(t, &first, true)
	client := NewClient(newFakeDispatcher(sender), UploaderInfo{})
	client.DownloadRetryDelays = []time.Duration{0}
	info, err := client.ResolveDownload(context.Background(), testFilesetUUID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if info.URL != resolvedMainURL || info.FileName != "file.bin" || info.FileSize != 4 || info.FileID != "main-id" {
		t.Fatalf("info = %#v", info)
	}
	requests := sender.Requests()
	if len(requests) != 3 || requests[0].Command != requests[1].Command || requests[2].Command != "OidbSvcTrpcTcp.0x12a9_200" {
		t.Fatalf("requests = %#v", requests)
	}
}

func TestResolveDownloadNoURLDoesNotRetryAfterSub200(t *testing.T) {
	sender := newDownloadSender(t, nil, false)
	client := NewClient(newFakeDispatcher(sender), UploaderInfo{})
	client.DownloadRetryDelays = []time.Duration{time.Hour}
	_, err := client.ResolveDownload(context.Background(), testFilesetUUID, 1)
	if !errors.Is(err, ErrNoDownloadURL) || len(sender.Requests()) != 2 {
		t.Fatalf("error=%v requests=%d", err, len(sender.Requests()))
	}
}

func TestResolveDownloadRetryBudgetAndCancellation(t *testing.T) {
	t.Run("budget", func(t *testing.T) {
		sender := &fakeSender{handle: func(_ context.Context, request system.PacketRequest) (system.SsoResponse, error) {
			envelope := requestEnvelope(t, request)
			return successfulOIDBResponse(t, envelope.Command, envelope.Service, metadataResponse(t, "")), nil
		}}
		client := NewClient(newFakeDispatcher(sender), UploaderInfo{})
		client.DownloadRetryDelays = []time.Duration{}
		_, err := client.ResolveDownload(context.Background(), testFilesetUUID, 1)
		if !errors.Is(err, ErrNoDownloadURL) || len(sender.Requests()) != 1 {
			t.Fatalf("error=%v requests=%d", err, len(sender.Requests()))
		}
	})
	t.Run("cancel during delay", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		sender := &fakeSender{handle: func(_ context.Context, request system.PacketRequest) (system.SsoResponse, error) {
			envelope := requestEnvelope(t, request)
			cancel()
			return successfulOIDBResponse(t, envelope.Command, envelope.Service, metadataResponse(t, "")), nil
		}}
		client := NewClient(newFakeDispatcher(sender), UploaderInfo{})
		client.DownloadRetryDelays = []time.Duration{time.Hour}
		_, err := client.ResolveDownload(ctx, testFilesetUUID, 1)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestDownloadWritesExactMainFile(t *testing.T) {
	sender := newDownloadSender(t, nil, true)
	client := NewClient(newFakeDispatcher(sender), UploaderInfo{})
	client.DownloadRetryDelays = []time.Duration{}
	var requests atomic.Int32
	client.HTTPClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests.Add(1)
		if request.Method != http.MethodGet || request.URL.String() != resolvedMainURL {
			t.Errorf("unexpected download request: %s %s", request.Method, request.URL)
		}
		return &http.Response{
			StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader("data")),
			ContentLength: 4, Header: make(http.Header), Request: request,
		}, nil
	})}
	var destination bytes.Buffer
	result, err := client.Download(context.Background(), testFilesetUUID, 1, &destination)
	if err != nil {
		t.Fatal(err)
	}
	if destination.String() != "data" || result.BytesWritten != 4 || requests.Load() != 1 {
		t.Fatalf("body=%q result=%#v HTTP=%d", destination.String(), result, requests.Load())
	}
}

func TestDownloadRejectsTruncatedBody(t *testing.T) {
	sender := newDownloadSender(t, nil, true)
	client := NewClient(newFakeDispatcher(sender), UploaderInfo{})
	client.DownloadRetryDelays = []time.Duration{}
	client.HTTPClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader("abc")),
			ContentLength: -1, Header: make(http.Header), Request: request,
		}, nil
	})}
	_, err := client.Download(context.Background(), testFilesetUUID, 1, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "expected 4") {
		t.Fatalf("error = %v", err)
	}
}
