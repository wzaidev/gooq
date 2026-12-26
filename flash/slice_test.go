package flash

import (
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common/media"
	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type countingSource struct {
	data       []byte
	secondData []byte
	opens      atomic.Int32
}

func (s *countingSource) Size() int64 { return int64(len(s.data)) }
func (s *countingSource) Open(ctx context.Context) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	open := s.opens.Add(1)
	data := s.data
	if open == 2 && s.secondData != nil {
		data = s.secondData
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func TestUploadTwoPassOneMiBChunksAndStates(t *testing.T) {
	data := synthBytes(ChunkSize+37, 13)
	source := &countingSource{data: data}
	success := testMarshal(t, schemas.OidbActionsFlashTransferFlashSliceUploadRespSchema, wire.Message{"status": "success"})
	type captured struct {
		message wire.Message
		body    []byte
	}
	var requests []captured
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.Header.Get("Accept") != "*/*" ||
			request.Header.Get("Expect") != "100-continue" || request.Header.Get("Connection") != "Keep-Alive" ||
			request.Header.Get("Accept-Encoding") != "gzip" || request.Header.Get("X-Retried-Times") != "" ||
			request.Header.Get("User-Agent") != "" || request.Header.Get("Pragma") != "" ||
			request.Header.Get("Cache-Control") != "" || request.ContentLength <= 0 {
			http.Error(writer, "bad request metadata", http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		message, err := wire.Unmarshal(schemas.OidbActionsFlashTransferFlashSliceUploadBodySchema, body)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		requests = append(requests, captured{message: message, body: body})
		_, _ = writer.Write(success)
	}))
	defer server.Close()
	client := &Client{HTTPClient: server.Client(), SliceUploadURL: server.URL, SliceTimeout: time.Second}
	hashes, err := client.Upload(context.Background(), "rkey-main", MainAppID, source)
	if err != nil {
		t.Fatal(err)
	}
	if source.opens.Load() != 2 {
		t.Fatalf("source opens = %d, want exactly 2", source.opens.Load())
	}
	if len(requests) != 2 || hashes.SliceCount != 2 {
		t.Fatalf("requests = %d, slices = %d; want 2", len(requests), hashes.SliceCount)
	}
	wholeSHA1 := sha1.Sum(data)
	for index, captured := range requests {
		if uint32Value(captured.message, "appid") != MainAppID || uint32Value(captured.message, "field1") != 0 ||
			uint32Value(captured.message, "field3") != 2 {
			t.Fatalf("slice %d outer fields: %#v", index, captured.message)
		}
		payload := child(captured.message, "payload")
		start := index * ChunkSize
		end := min(start+ChunkSize, len(data))
		if stringValue(payload, "rkey") != "rkey-main" || uint32Value(payload, "start") != uint32(start) ||
			uint32Value(payload, "end") != uint32(end-1) || !bytes.Equal(bytesValue(payload, "chunk"), data[start:end]) {
			t.Fatalf("slice %d payload mismatch: %#v", index, payload)
		}
		if _, present := payload["start"]; !present {
			t.Fatalf("slice %d explicit start=0 was omitted", index)
		}
		chunkSHA1 := sha1.Sum(data[start:end])
		if !bytes.Equal(bytesValue(payload, "sha1"), chunkSHA1[:]) {
			t.Fatalf("slice %d chunk SHA1 mismatch", index)
		}
		states, ok := child(payload, "sha1StateV")["state"].([][]byte)
		if !ok || len(states) != 2 || !bytes.Equal(states[1], wholeSHA1[:]) ||
			!bytes.Equal(states[0], hashes.SHA1States[0]) {
			t.Fatalf("slice %d states mismatch: %#v", index, states)
		}
	}
}

func TestUploadRejectsChangedSecondPassBeforeNetwork(t *testing.T) {
	data := synthBytes(ChunkSize+1, 3)
	changed := append([]byte(nil), data...)
	changed[ChunkSize] ^= 0xff
	source := &countingSource{data: data, secondData: changed}
	var requests atomic.Int32
	success := testMarshal(t, schemas.OidbActionsFlashTransferFlashSliceUploadRespSchema, wire.Message{"status": "success"})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		// Drain the slice request before replying; otherwise net/http may close
		// the connection while the client is still writing a large body.
		_, _ = io.Copy(io.Discard, request.Body)
		_, _ = writer.Write(success)
	}))
	defer server.Close()
	client := &Client{HTTPClient: server.Client(), SliceUploadURL: server.URL}
	_, err := client.Upload(context.Background(), "key", MainAppID, source)
	if !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("error = %v, want ErrSourceChanged", err)
	}
	if requests.Load() != 1 { // The unchanged first slice precedes the mutated tail.
		t.Fatalf("HTTP requests = %d, want 1", requests.Load())
	}
}

func TestUploadHTTPAndBusinessFailures(t *testing.T) {
	for _, test := range []struct {
		name     string
		status   int
		response []byte
		want     string
	}{
		{"HTTP failure", http.StatusBadGateway, []byte("upstream down"), "502 Bad Gateway"},
		{"business failure", http.StatusOK, testMarshal(t, schemas.OidbActionsFlashTransferFlashSliceUploadRespSchema, wire.Message{"status": "file range data sha1 not match"}), "sha1 not match"},
		{"missing status", http.StatusOK, nil, "no status"},
		{"malformed response", http.StatusOK, []byte{0xff}, "decode sliceupload"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.WriteHeader(test.status)
				_, _ = writer.Write(test.response)
			}))
			defer server.Close()
			client := &Client{HTTPClient: server.Client(), SliceUploadURL: server.URL}
			_, err := client.Upload(context.Background(), "key", MainAppID, media.NewByteArrayMediaSource([]byte("abc")))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestUploadTimeoutAndPreCancellation(t *testing.T) {
	releaseHandler := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		<-releaseHandler
	}))
	defer server.Close()
	client := &Client{HTTPClient: server.Client(), SliceUploadURL: server.URL, SliceTimeout: 30 * time.Millisecond}
	_, err := client.Upload(context.Background(), "key", MainAppID, media.NewByteArrayMediaSource([]byte("abc")))
	close(releaseHandler)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error = %v", err)
	}

	source := &countingSource{data: []byte("abc")}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = client.Upload(ctx, "key", MainAppID, source)
	if !errors.Is(err, context.Canceled) || source.opens.Load() != 0 {
		t.Fatalf("pre-cancellation error=%v opens=%d", err, source.opens.Load())
	}
}

func TestUploadRejectsEmptyAndOversizedSources(t *testing.T) {
	client := &Client{}
	if _, err := client.Upload(context.Background(), "key", MainAppID, media.NewByteArrayMediaSource(nil)); err == nil {
		t.Fatal("empty source accepted")
	}
	if _, err := ScanSource(context.Background(), sizedSource{size: MaxFileSize + 1}); err == nil {
		t.Fatal("oversized source accepted")
	}
}

type sizedSource struct{ size int64 }

func (s sizedSource) Size() int64 { return s.size }
func (s sizedSource) Open(context.Context) (io.ReadCloser, error) {
	return nil, fmt.Errorf("must not open oversized source")
}
