package snowluma

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStageBase64PartSyncRenameAndIdempotentCleanup(t *testing.T) {
	stager := NewStager(t.TempDir())
	syncs, dirSyncs, renames := 0, 0, 0
	stager.syncFile = func(file *os.File) error {
		syncs++
		return file.Sync()
	}
	stager.syncDir = func(dir string) error {
		dirSyncs++
		return nil
	}
	rename := stager.rename
	stager.rename = func(oldPath, newPath string) error {
		renames++
		if !strings.HasSuffix(oldPath, ".part") {
			t.Fatalf("rename source %q is not .part", oldPath)
		}
		if _, err := os.Stat(oldPath); err != nil {
			t.Fatalf("part missing before atomic rename: %v", err)
		}
		if _, err := os.Stat(newPath); !os.IsNotExist(err) {
			t.Fatalf("final path visible before rename: %v", err)
		}
		return rename(oldPath, newPath)
	}
	staged, err := stager.Stage(context.Background(), "base64://U05PVw==", 4)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(staged.FilePath)
	if err != nil || string(data) != "SNOW" || staged.FileSize != 4 {
		t.Fatalf("staged %q size=%d err=%v", data, staged.FileSize, err)
	}
	if syncs != 1 || dirSyncs != 1 || renames != 1 || !stager.isActive(staged.FilePath) {
		t.Fatalf("sync=%d dirSync=%d rename=%d active=%v", syncs, dirSyncs, renames, stager.isActive(staged.FilePath))
	}
	staged.Cleanup()
	staged.Cleanup()
	if _, err := os.Stat(staged.FilePath); !os.IsNotExist(err) {
		t.Fatal("staged file survived cleanup")
	}
	entries, _ := os.ReadDir(stager.Dir)
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".part") {
			t.Fatalf("orphan part %s", entry.Name())
		}
	}
}

func TestStageLocalHardlinkAndCopyFallback(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.mp4")
	payload := []byte{0xde, 0xad, 0xbe, 0xef}
	if err := os.WriteFile(source, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	stager := NewStager(filepath.Join(dir, "stage"))
	staged, err := stager.Stage(context.Background(), source, 4)
	if err != nil {
		t.Fatal(err)
	}
	sourceInfo, _ := os.Stat(source)
	stagedInfo, _ := os.Stat(staged.FilePath)
	if !os.SameFile(sourceInfo, stagedInfo) {
		t.Fatal("local stage did not use a hardlink")
	}
	staged.Cleanup()
	if _, err := os.Stat(source); err != nil {
		t.Fatal("cleanup removed caller's original")
	}

	stager.link = func(_, _ string) error { return errors.New("EXDEV") }
	copied, err := stager.Stage(context.Background(), source, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer copied.Cleanup()
	copiedInfo, _ := os.Stat(copied.FilePath)
	if os.SameFile(sourceInfo, copiedInfo) {
		t.Fatal("copy fallback still aliases source inode")
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(copied.FilePath)
	if err != nil || string(data) != string(payload) {
		t.Fatalf("copy did not pin bytes: %x, %v", data, err)
	}
}

func TestStageHTTPOverflowLeavesNoPart(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush()
		_, _ = w.Write(make([]byte, 80))
	}))
	defer server.Close()
	stager := NewStager(t.TempDir())
	if _, err := stager.Stage(context.Background(), server.URL, 16); err == nil {
		t.Fatal("oversize HTTP stage succeeded")
	}
	entries, err := os.ReadDir(stager.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed stage left files: %#v", entries)
	}
}

func TestStageOrphanReaperSkipsActiveAndTTLBoundary(t *testing.T) {
	dir := t.TempDir()
	stager := NewStager(filepath.Join(dir, "stage"))
	source := filepath.Join(dir, "active.bin")
	if err := os.WriteFile(source, []byte("active"), 0o600); err != nil {
		t.Fatal(err)
	}
	active, err := stager.Stage(context.Background(), source, 6)
	if err != nil {
		t.Fatal(err)
	}
	defer active.Cleanup()
	now := time.Unix(2_000_000_000, 0)
	oldPath := filepath.Join(stager.Dir, "stage-old.part")
	edgePath := filepath.Join(stager.Dir, "stage-edge.bin")
	unrelated := filepath.Join(stager.Dir, "keep.txt")
	for path, contents := range map[string]string{oldPath: "old", edgePath: "edge", unrelated: "keep"} {
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := now.Add(-StageOrphanTTL - time.Second)
	edge := now.Add(-StageOrphanTTL)
	_ = os.Chtimes(oldPath, old, old)
	_ = os.Chtimes(edgePath, edge, edge)
	_ = os.Chtimes(active.FilePath, old, old)
	removed := stager.Sweep(now)
	if removed != 1 {
		t.Fatalf("removed %d entries, want 1", removed)
	}
	for _, path := range []string{active.FilePath, edgePath, unrelated} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("reaper removed protected %s: %v", path, err)
		}
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatal("old orphan was not reaped")
	}
}
