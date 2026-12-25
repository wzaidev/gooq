package snowluma

import (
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

func TestVideoUploadConcurrencyValidationAndSnapshot(t *testing.T) {
	for _, value := range []int{0, -1, 5} {
		if err := SetVideoUploadConcurrency(value); err == nil {
			t.Errorf("accepted concurrency %d", value)
		}
	}
	if err := SetVideoUploadConcurrency(3); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetVideoUploadConcurrency(1) })
	if got := GetVideoUploadConcurrency(); got != 3 {
		t.Fatalf("concurrency = %d", got)
	}
	_, uploads, err := BuildVideoUpload(&PreparedVideo{Thumb: Thumbnail{Bytes: []byte{1}}, FileSize: 1}, false, "target")
	if err != nil {
		t.Fatal(err)
	}
	if uploads[0].Concurrency != 3 {
		t.Fatalf("file did not snapshot deployment concurrency: %d", uploads[0].Concurrency)
	}
	if err := SetVideoUploadConcurrency(2); err != nil {
		t.Fatal(err)
	}
	if uploads[0].Concurrency != 3 {
		t.Fatal("in-flight file concurrency changed after a later deployment update")
	}
}
