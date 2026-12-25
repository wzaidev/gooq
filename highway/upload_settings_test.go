package highway

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func TestHighwayUploadTimeoutsFromEnv(t *testing.T) {
	defaults, err := HighwayUploadTimeoutsFromEnv(map[string]string{})
	if err != nil || defaults.Idle != 30*time.Second || defaults.Total != 30*time.Minute {
		t.Fatalf("defaults = %#v, %v", defaults, err)
	}
	custom, err := HighwayUploadTimeoutsFromEnv(map[string]string{
		"SNOWLUMA_HIGHWAY_UPLOAD_IDLE_TIMEOUT_MS": " 5000 ",
		"SNOWLUMA_HIGHWAY_UPLOAD_TIMEOUT_MS":      "120000",
	})
	if err != nil || custom.Idle != 5*time.Second || custom.Total != 2*time.Minute {
		t.Fatalf("custom = %#v, %v", custom, err)
	}
	for _, value := range []string{"", " ", "0", "-1", "1.5", "NaN", "Infinity", "1e3", "200ms", "2147483648"} {
		for _, name := range []string{"SNOWLUMA_HIGHWAY_UPLOAD_IDLE_TIMEOUT_MS", "SNOWLUMA_HIGHWAY_UPLOAD_TIMEOUT_MS"} {
			if _, err := HighwayUploadTimeoutsFromEnv(map[string]string{name: value}); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%q error = %v", name, value, err)
			}
		}
	}
}

func TestUploaderReadsEnvironmentBeforeNetwork(t *testing.T) {
	t.Setenv("SNOWLUMA_HIGHWAY_UPLOAD_TIMEOUT_MS", "not-a-timeout")
	uploader := &Uploader{Host: "127.0.0.1", Port: 1}
	err := uploader.Upload(context.Background(), UploadRequest{
		Source: bytes.NewReader(nil), DataSize: 0, MD5: make([]byte, 16),
	})
	if err == nil || !strings.Contains(err.Error(), "SNOWLUMA_HIGHWAY_UPLOAD_TIMEOUT_MS") {
		t.Fatalf("upload did not apply environment settings: %v", err)
	}
}
