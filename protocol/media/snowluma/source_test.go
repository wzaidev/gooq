package snowluma

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestSourceClassificationAndBoundedLocalBase64Loads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "clip video.bin")
	if err := os.WriteFile(path, []byte("SNOW"), 0o600); err != nil {
		t.Fatal(err)
	}
	fileURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
	for source, want := range map[string]SourceKind{path: SourceLocal, fileURL: SourceFile, "HTTPS://example.test/a": SourceHTTP, "base64://U05PVw==": SourceBase64, "data:audio/wav;base64,U05PVw==": SourceBase64} {
		got, err := ClassifySource(source)
		if err != nil || got != want {
			t.Fatalf("ClassifySource(%q)=%v,%v want %v", source, got, err, want)
		}
	}
	loader := Downloader{}
	local, err := loader.Load(context.Background(), fileURL, "test", 4)
	if err != nil || !bytes.Equal(local.Bytes, []byte("SNOW")) || local.FileName != "clip video.bin" {
		t.Fatalf("local load %#v, %v", local, err)
	}
	inline, err := loader.Load(context.Background(), "base64://U05P\nVw==", "test", 4)
	if err != nil || !bytes.Equal(inline.Bytes, []byte("SNOW")) {
		t.Fatalf("inline load %#v, %v", inline, err)
	}
	if _, err := loader.Load(context.Background(), "base64://aGVsbG8=", "test", 4); err == nil {
		t.Fatal("oversize decoded base64 was accepted")
	} else {
		var tooLarge *SourceTooLargeError
		if !errors.As(err, &tooLarge) {
			t.Fatalf("wrong oversize error %T", err)
		}
	}
	if _, err := ClassifySource("data:text/plain,hello"); err == nil {
		t.Fatal("non-base64 data URL accepted")
	}
}

func TestHTTPDownloadRefererRetry(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		if r.Header.Get("User-Agent") != DownloadUserAgent || r.Header.Get("Accept") != "*/*" {
			t.Errorf("missing browser headers: %#v", r.Header)
		}
		if call == 1 {
			if r.Header.Get("Referer") != "" {
				t.Error("first attempt unexpectedly had Referer")
			}
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Header.Get("Referer") != "http://"+r.Host+r.URL.String() {
			t.Errorf("Referer %q", r.Header.Get("Referer"))
		}
		_, _ = w.Write([]byte{0xaa, 0xbb, 0xcc})
	}))
	defer server.Close()
	loaded, err := (Downloader{}).Load(context.Background(), server.URL+"/packs/retry%20file.bin?sig=1", "media", 3)
	if err != nil || !bytes.Equal(loaded.Bytes, []byte{0xaa, 0xbb, 0xcc}) || loaded.FileName != "retry file.bin" {
		t.Fatalf("retry load %#v, %v", loaded, err)
	}
	if calls.Load() != 2 {
		t.Fatalf("got %d calls, want 2", calls.Load())
	}
}

func TestHTTPDownloadCapsDoNotRetry(t *testing.T) {
	t.Run("declared", func(t *testing.T) {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.Header().Set("Content-Length", "80")
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		_, err := (Downloader{}).Load(context.Background(), server.URL, "media", 16)
		var tooLarge *SourceTooLargeError
		if !errors.As(err, &tooLarge) || calls.Load() != 1 {
			t.Fatalf("declared overflow err=%v calls=%d", err, calls.Load())
		}
	})
	t.Run("streamed", func(t *testing.T) {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.(http.Flusher).Flush()
			_, _ = w.Write(bytes.Repeat([]byte{0x11}, 80))
		}))
		defer server.Close()
		_, err := (Downloader{}).Load(context.Background(), server.URL, "media", 16)
		var tooLarge *SourceTooLargeError
		if !errors.As(err, &tooLarge) || calls.Load() != 1 {
			t.Fatalf("stream overflow err=%v calls=%d", err, calls.Load())
		}
	})
}

func TestDownloadSettingsDefaultsAndParsing(t *testing.T) {
	defaults := DownloadSettingsFromEnv(nil)
	if defaults.Timeout != 60*time.Second || defaults.MaxBytes != 1024*1024*1024 {
		t.Fatalf("defaults %#v", defaults)
	}
	configured := DownloadSettingsFromEnv(map[string]string{
		"SNOWLUMA_HTTP_DOWNLOAD_TIMEOUT_MS":  " 180000 ",
		"SNOWLUMA_MAX_BINARY_DOWNLOAD_BYTES": fmt.Sprint(int64(2) << 30),
	})
	if configured.Timeout != 180*time.Second || configured.MaxBytes != int64(2)<<30 {
		t.Fatalf("configured %#v", configured)
	}
	for _, env := range []map[string]string{
		{"SNOWLUMA_HTTP_DOWNLOAD_TIMEOUT_MS": "0"},
		{"SNOWLUMA_HTTP_DOWNLOAD_TIMEOUT_MS": "soon"},
		{"SNOWLUMA_HTTP_DOWNLOAD_TIMEOUT_MS": "2147483648"},
		{"SNOWLUMA_MAX_BINARY_DOWNLOAD_BYTES": "-5"},
		{"SNOWLUMA_MAX_BINARY_DOWNLOAD_BYTES": "1.5"},
		{"SNOWLUMA_MAX_BINARY_DOWNLOAD_BYTES": fmt.Sprint(MaxBinaryDownloadBytes + 1)},
	} {
		got := DownloadSettingsFromEnv(env)
		if got != defaults {
			t.Fatalf("invalid env %#v produced %#v", env, got)
		}
	}
}
