package ext

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common/media"
	"github.com/wzaidev/gooq/flash"
	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestFlashSliceUploadLoopbackValidatesEverySlice(t *testing.T) {
	sourceBytes := make([]byte, flash.ChunkSize+17)
	for index := range sourceBytes {
		sourceBytes[index] = byte(index*131 + 7)
	}
	requests := make(chan wire.Message, 2)
	handlerErrors := make(chan error, 2)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			handlerErrors <- fmt.Errorf("method = %s", request.Method)
			writer.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		payload, err := io.ReadAll(request.Body)
		if err != nil {
			handlerErrors <- err
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		message, err := wire.Unmarshal(proton.OidbActionsFlashTransferFlashSliceUploadBodySchema, payload)
		if err != nil {
			handlerErrors <- err
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- message
		response, err := wire.Marshal(proton.OidbActionsFlashTransferFlashSliceUploadRespSchema, wire.Message{"status": "success"})
		if err != nil {
			handlerErrors <- err
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = writer.Write(response)
	}))
	defer server.Close()

	client := &flash.Client{HTTPClient: server.Client(), SliceUploadURL: server.URL, SliceTimeout: 5 * time.Second}
	hashes, err := UploadFlashTransferSlices(
		context.Background(), client, "real-rkey", flash.MainAppID, media.NewByteArraySource(sourceBytes),
	)
	if err != nil {
		t.Fatal(err)
	}
	close(requests)
	close(handlerErrors)
	for err := range handlerErrors {
		t.Error(err)
	}
	if hashes.Size != int64(len(sourceBytes)) || hashes.SliceCount != 2 {
		t.Fatalf("hashes = %#v", hashes)
	}
	for index, message := range requestsSlice(requests) {
		if !Has(message, "field1") || Uint32(message, "field1") != 0 || Uint32(message, "appid") != flash.MainAppID {
			t.Errorf("slice %d header = %#v", index, message)
		}
		payload := Message(message, "payload")
		start := uint32(index * flash.ChunkSize)
		end := uint32(len(sourceBytes) - 1)
		if index == 0 {
			end = flash.ChunkSize - 1
		}
		if String(payload, "rkey") != "real-rkey" || !Has(payload, "start") || Uint32(payload, "start") != start ||
			!Has(payload, "end") || Uint32(payload, "end") != end {
			t.Errorf("slice %d payload = %#v", index, payload)
		}
		if !bytes.Equal(Bytes(payload, "chunk"), sourceBytes[start:end+1]) {
			t.Errorf("slice %d bytes differ", index)
		}
		if states := Messages(Message(payload, "sha1StateV"), "state"); len(states) != 0 {
			t.Errorf("sha1StateV decoded as messages: %#v", states)
		}
		stateValues := Values(Message(payload, "sha1StateV"), "state")
		if len(stateValues) != 2 {
			t.Errorf("slice %d cumulative states = %d, want 2", index, len(stateValues))
		}
	}
}

func TestFlashSliceUploadLoopbackRejectsBusinessFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		response, _ := wire.Marshal(proton.OidbActionsFlashTransferFlashSliceUploadRespSchema, wire.Message{
			"status": "file range data sha1 not match",
		})
		_, _ = writer.Write(response)
	}))
	defer server.Close()
	client := &flash.Client{HTTPClient: server.Client(), SliceUploadURL: server.URL, SliceTimeout: 5 * time.Second}
	source := media.NewByteArraySource([]byte("not-a-successful-upload"))
	hashes, err := flash.ScanSource(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	err = UploadFlashTransferSlicesHashed(context.Background(), client, "bad-rkey", flash.MainAppID, source, hashes)
	if err == nil || !strings.Contains(err.Error(), "file range data sha1 not match") {
		t.Fatalf("HTTP 200 business failure was hidden: %v", err)
	}
	if _, err = UploadFlashTransferSlices(context.Background(), nil, "key", flash.MainAppID, source); err == nil {
		t.Fatal("nil HTTP client was accepted")
	}
}

func requestsSlice(requests <-chan wire.Message) []wire.Message {
	result := make([]wire.Message, 0, cap(requests))
	for request := range requests {
		result = append(result, request)
	}
	return result
}
