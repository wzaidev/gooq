package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGroupAlbumSourceStagingFormsAndCleanup(t *testing.T) {
	root := t.TempDir()
	stageRoot := filepath.Join(root, "stages")
	if err := os.Mkdir(stageRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x04, 0xff, 0xd9}
	localPath := filepath.Join(root, "local image.jpg")
	if err := os.WriteFile(localPath, jpeg, 0o600); err != nil {
		t.Fatal(err)
	}
	localURLPath := filepath.ToSlash(localPath)
	if !strings.HasPrefix(localURLPath, "/") {
		localURLPath = "/" + localURLPath
	}
	localURL := (&url.URL{Scheme: "file", Path: localURLPath}).String()

	remoteRequests := 0
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteRequests++
		if r.URL.Path != "/remote image.jpg" || r.URL.Query().Get("download") != "1" {
			t.Errorf("remote request URL = %s", r.URL.String())
		}
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "Mozilla/5.0") || r.Header.Get("Accept") != "*/*" {
			t.Errorf("download headers = %v", r.Header)
		}
		_, _ = w.Write(jpeg)
	}))
	defer remote.Close()
	encoded := base64.StdEncoding.EncodeToString(jpeg)
	tests := []struct {
		name     string
		source   string
		fileName string
	}{
		{name: "raw local path", source: localPath, fileName: "local image.jpg"},
		{name: "file URL", source: localURL, fileName: "local image.jpg"},
		{name: "remote", source: "HTTP" + remote.URL[4:] + "/remote%20image.jpg?download=1", fileName: "remote image.jpg"},
		{name: "base64 shorthand", source: "BaSe64://" + strings.TrimRight(encoded, "=")},
		{name: "data URL", source: "data:image/jpeg;charset=binary;BASE64," + encoded},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			staged, err := stageGroupAlbumSource(context.Background(), testClient(remote.URL), test.source, "album image", groupAlbumSourceConfig{
				maxBytes: 1024, tempDir: stageRoot, httpTimeout: 2 * time.Second,
			})
			if err != nil {
				t.Fatal(err)
			}
			if staged.fileName != test.fileName || staged.size != int64(len(jpeg)) {
				t.Fatalf("staged metadata = %+v, want filename %q size %d", staged, test.fileName, len(jpeg))
			}
			data, err := os.ReadFile(staged.path)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != string(jpeg) {
				t.Fatalf("staged bytes = %x, want %x", data, jpeg)
			}
			if staged.path == localPath {
				t.Fatal("local source was not copied into private staging storage")
			}
			staged.cleanup()
			staged.cleanup() // cleanup is intentionally idempotent
			if _, err := os.Stat(staged.path); !os.IsNotExist(err) {
				t.Fatalf("staged file remains after cleanup: %v", err)
			}
			assertGroupAlbumDirEmpty(t, stageRoot)
		})
	}
	if remoteRequests != 1 {
		t.Fatalf("remote requests = %d, want 1", remoteRequests)
	}
	if data, err := os.ReadFile(localPath); err != nil || string(data) != string(jpeg) {
		t.Fatalf("caller-owned local file was changed: data=%x err=%v", data, err)
	}
}

func TestGroupAlbumSourceHTTPRetry(t *testing.T) {
	root := t.TempDir()
	payload := []byte("remote-media")
	var sourceURL string
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests == 1 {
			if r.Header.Get("Referer") != "" {
				t.Errorf("first attempt unexpectedly sent Referer")
			}
			http.Error(w, "blocked", http.StatusForbidden)
			return
		}
		if r.Header.Get("Referer") != sourceURL {
			t.Errorf("retry Referer = %q, want %q", r.Header.Get("Referer"), sourceURL)
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	sourceURL = server.URL + "/media.mp4"
	staged, err := stageGroupAlbumSource(context.Background(), testClient(server.URL), sourceURL, "album video", groupAlbumSourceConfig{
		maxBytes: 1024, tempDir: root, httpTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer staged.cleanup()
	data, err := os.ReadFile(staged.path)
	if err != nil || string(data) != string(payload) || requests != 2 {
		t.Fatalf("data=%q requests=%d err=%v", data, requests, err)
	}
}

func TestGroupAlbumSourceSizeCeilingAndFailureCleanup(t *testing.T) {
	root := t.TempDir()
	stageRoot := filepath.Join(root, "stages")
	if err := os.Mkdir(stageRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	oversized := []byte("12345")
	localPath := filepath.Join(root, "oversized.bin")
	if err := os.WriteFile(localPath, oversized, 0o600); err != nil {
		t.Fatal(err)
	}

	requests := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests[r.URL.Path]++
		if r.URL.Path == "/declared" {
			w.Header().Set("Content-Length", "5")
			_, _ = w.Write(oversized)
			return
		}
		w.(http.Flusher).Flush() // force a chunked response without Content-Length
		_, _ = w.Write(oversized)
	}))
	defer server.Close()

	sources := []string{
		localPath,
		"base64://" + base64.StdEncoding.EncodeToString(oversized),
		server.URL + "/declared",
		server.URL + "/streamed",
	}
	for _, source := range sources {
		_, err := stageGroupAlbumSource(context.Background(), testClient(server.URL), source, "album video", groupAlbumSourceConfig{
			maxBytes: 4, tempDir: stageRoot, httpTimeout: 2 * time.Second,
		})
		var sizeErr *groupAlbumSourceSizeError
		if !errors.As(err, &sizeErr) {
			t.Fatalf("source %q error = %v, want groupAlbumSourceSizeError", source, err)
		}
		assertGroupAlbumDirEmpty(t, stageRoot)
	}
	if requests["/declared"] != 1 || requests["/streamed"] != 1 {
		t.Fatalf("oversized responses were retried: %v", requests)
	}

	invalidData := []string{"data:image/jpeg;base64", "data:image/jpeg,AAAA", "base64://A"}
	for _, source := range invalidData {
		if _, err := stageGroupAlbumSource(context.Background(), testClient(server.URL), source, "album image", groupAlbumSourceConfig{
			maxBytes: 4, tempDir: stageRoot, httpTimeout: time.Second,
		}); err == nil {
			t.Fatalf("accepted invalid inline source %q", source)
		}
		assertGroupAlbumDirEmpty(t, stageRoot)
	}
}

func TestGroupAlbumImageFromSourcePassesMetadataAndCleansAfterUploadFailure(t *testing.T) {
	root := t.TempDir()
	stageRoot := filepath.Join(root, "stages")
	if err := os.Mkdir(stageRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	jpeg := []byte{0xff, 0xd8, 0xff, 0xd9}
	localPath := filepath.Join(root, "metadata image.jpg")
	if err := os.WriteFile(localPath, jpeg, 0o600); err != nil {
		t.Fatal(err)
	}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode control request: %v", err)
		}
		control := body["control_req"].([]any)[0].(map[string]any)
		biz := control["biz_req"].(map[string]any)
		if biz["sPicTitle"] != "metadata image.jpg" || control["file_len"] != float64(len(jpeg)) {
			t.Errorf("control metadata = %+v", control)
		}
		_, _ = io.WriteString(w, `{"ret":9,"msg":"stop after metadata"}`)
	}))
	defer server.Close()
	err := testClient(server.URL).UploadGroupAlbumImageFromSource(
		context.Background(), "123", "album", "Album", localPath, "10000",
		GroupAlbumSourceOptions{MaxBytes: 1024, TempDir: stageRoot},
	)
	if err == nil || !strings.Contains(err.Error(), "stop after metadata") {
		t.Fatalf("error = %v, want actual server rejection", err)
	}
	if requests != 1 {
		t.Fatalf("upload requests = %d, want 1", requests)
	}
	assertGroupAlbumDirEmpty(t, stageRoot)
	if _, err := os.Stat(localPath); err != nil {
		t.Fatalf("local source was removed: %v", err)
	}
}

func TestGroupAlbumVideoFromSourceProbesAndCleansAfterUploadFailure(t *testing.T) {
	root := t.TempDir()
	stageRoot := filepath.Join(root, "temporaries")
	if err := os.Mkdir(stageRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	video, err := base64.StdEncoding.DecodeString("AAAAGGZ0eXBtcDQyAAAAAG1wNDJpc29t")
	if err != nil {
		t.Fatal(err)
	}
	runner := &recordingGroupAlbumCommandRunner{duration: "6.077", cover: []byte{0xff, 0xd8, 0xff, 0xd9}, writeCover: true}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode control request: %v", err)
		}
		control := body["control_req"].([]any)[0].(map[string]any)
		biz := control["biz_req"].(map[string]any)
		if biz["iPlayTime"] != 6077.0 || biz["sPicTitle"] != "video.mp4" {
			t.Errorf("probed video metadata = %+v", biz)
		}
		_, _ = io.WriteString(w, `{"ret":9,"msg":"stop after probe"}`)
	}))
	defer server.Close()
	result, err := testClient(server.URL).UploadGroupAlbumVideoFromSource(
		context.Background(), "123", "album", "Album", "base64://"+base64.StdEncoding.EncodeToString(video), "10000",
		GroupAlbumVideoSourceOptions{
			MaxBytes: 1024, TempDir: stageRoot, CommandRunner: runner,
			FFprobePath: "ffprobe-test", FFmpegPath: "ffmpeg-test", MaxCoverBytes: 1024,
		},
	)
	if err == nil || !strings.Contains(err.Error(), "stop after probe") || result != nil {
		t.Fatalf("result=%+v error=%v, want actual server rejection", result, err)
	}
	if requests != 1 || len(runner.calls) != 2 {
		t.Fatalf("upload requests=%d probe commands=%d, want 1 and 2", requests, len(runner.calls))
	}
	probeInput := runner.calls[0].args[len(runner.calls[0].args)-1]
	if _, err := os.Stat(probeInput); !os.IsNotExist(err) {
		t.Fatalf("staged probe input remains after return: %v", err)
	}
	assertGroupAlbumDirEmpty(t, stageRoot)
}

func TestGroupAlbumVideoFromSourceRejectsImageBeforeProbeOrUpload(t *testing.T) {
	root := t.TempDir()
	probeCalls := 0
	uploadRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploadRequests++
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer server.Close()
	_, err := testClient(server.URL).UploadGroupAlbumVideoFromSource(
		context.Background(), "123", "album", "Album", "base64:///9j/2Q==", "10000",
		GroupAlbumVideoSourceOptions{TempDir: root, Probe: GroupAlbumVideoProbeFunc(func(context.Context, string) (GroupAlbumVideoProbe, error) {
			probeCalls++
			return GroupAlbumVideoProbe{Duration: 1, Cover: []byte("cover")}, nil
		})},
	)
	if err == nil || !strings.Contains(err.Error(), "ISO BMFF") {
		t.Fatalf("error = %v", err)
	}
	if probeCalls != 0 || uploadRequests != 0 {
		t.Fatalf("probe calls=%d upload requests=%d, want zero", probeCalls, uploadRequests)
	}
	assertGroupAlbumDirEmpty(t, root)
}

func TestGroupAlbumListMissingDataIsUndefinedLike(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ret":0,"message":"no albums"}`)
	}))
	defer server.Close()
	result, err := testClient(server.URL).GetGroupAlbumList(context.Background(), "123", "10000")
	if err != nil || result != nil {
		t.Fatalf("result=%+v err=%v, want nil, nil", result, err)
	}
}
