package snowluma

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func storageSnapshot() SysFaceCatalogSnapshot {
	return SysFaceCatalogSnapshot{
		SchemaVersion: 1,
		FetchedAt:     123,
		Packs: []SysFacePackEntry{{
			PackName: "经典",
			Emojis: []SysFaceEntry{
				{QSid: "14", QDes: "/微笑", EmCode: "14", EmojiNameAlias: []string{"smile"}},
				{QSid: "15", QDes: "/眨眼", EmCode: "15", EmojiNameAlias: []string{}},
			},
		}},
	}
}

func TestJSONSysFaceStorageMissingAndRoundTrip(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "nested", "sys-faces.json")
	storage := NewJSONSysFaceCatalogStorage(filePath)
	loaded, err := storage.Load(context.Background())
	if err != nil || loaded != nil {
		t.Fatalf("missing Load = %#v, %v", loaded, err)
	}
	want := storageSnapshot()
	if err := storage.Save(context.Background(), want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err = storage.Load(context.Background())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(loaded, &want) {
		t.Fatalf("snapshot = %#v, want %#v", loaded, &want)
	}
	if loaded.Packs[0].Emojis[1].EmojiNameAlias == nil {
		t.Fatal("empty alias array round-tripped as null")
	}
	// Replacing an existing destination exercises the atomic rename path used
	// by every refresh after the first snapshot.
	want.FetchedAt = 124
	if err := storage.Save(context.Background(), want); err != nil {
		t.Fatalf("replacement Save: %v", err)
	}
	loaded, err = storage.Load(context.Background())
	if err != nil || loaded.FetchedAt != 124 {
		t.Fatalf("replacement Load = %#v, %v", loaded, err)
	}
	encoded, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(encoded, &raw); err != nil {
		t.Fatal(err)
	}
	if string(encoded) == "" || !strings.Contains(string(encoded), `"qSid"`) || strings.Contains(string(encoded), `"QSid"`) {
		t.Fatalf("snapshot does not use SnowLuma JSON names: %s", encoded)
	}
	matches, err := filepath.Glob(filePath + ".tmp-*")
	if err != nil || len(matches) != 0 {
		t.Fatalf("temporary files after save = %v, %v", matches, err)
	}
}

func TestJSONSysFaceStorageSurfacesMalformedJSONAndReadErrors(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "sys-faces.json")
	if err := os.WriteFile(filePath, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	storage := NewJSONSysFaceCatalogStorage(filePath)
	if _, err := storage.Load(context.Background()); err == nil || !strings.Contains(err.Error(), filePath) {
		t.Fatalf("malformed JSON error = %v", err)
	}

	readErr := errors.New("read denied")
	storage.ops.readFile = func(string) ([]byte, error) { return nil, readErr }
	if _, err := storage.Load(context.Background()); !errors.Is(err, readErr) {
		t.Fatalf("read error = %v", err)
	}
}

func TestJSONSysFaceStorageFailureCleanupAndCounter(t *testing.T) {
	storage := NewJSONSysFaceCatalogStorage(filepath.Join(t.TempDir(), "nested", "faces.json"))
	storage.pid = 77
	storage.now = func() int64 { return 456 }
	writeErr := errors.New("disk full")
	storage.ops.mkdir = func(string, os.FileMode) error { return nil }
	storage.ops.writeFile = func(string, []byte, os.FileMode) error { return writeErr }
	var removed []string
	storage.ops.remove = func(path string) error {
		removed = append(removed, path)
		return nil
	}
	storage.ops.rename = func(string, string) error { t.Fatal("rename called after write failure"); return nil }

	for i := 0; i < 2; i++ {
		if err := storage.Save(context.Background(), storageSnapshot()); !errors.Is(err, writeErr) {
			t.Fatalf("Save error = %v", err)
		}
	}
	wantRemoved := []string{
		storage.filePath + ".tmp-77-456-1",
		storage.filePath + ".tmp-77-456-2",
	}
	if !reflect.DeepEqual(removed, wantRemoved) {
		t.Fatalf("removed = %v, want %v", removed, wantRemoved)
	}
}

func TestJSONSysFaceStorageRenameFailureRemovesTemporaryAndPreservesOldFile(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "faces.json")
	if err := os.WriteFile(filePath, []byte("old snapshot"), 0o600); err != nil {
		t.Fatal(err)
	}
	storage := NewJSONSysFaceCatalogStorage(filePath)
	storage.now = func() int64 { return 1 }
	renameErr := errors.New("rename rejected")
	storage.ops.rename = func(string, string) error { return renameErr }
	if err := storage.Save(context.Background(), storageSnapshot()); !errors.Is(err, renameErr) {
		t.Fatalf("Save error = %v", err)
	}
	encoded, err := os.ReadFile(filePath)
	if err != nil || string(encoded) != "old snapshot" {
		t.Fatalf("old file = %q, %v", encoded, err)
	}
	matches, err := filepath.Glob(filePath + ".tmp-*")
	if err != nil || len(matches) != 0 {
		t.Fatalf("temporary files after failed rename = %v, %v", matches, err)
	}
}

func TestJSONSysFaceStorageCleanupFailureIsNotHidden(t *testing.T) {
	storage := NewJSONSysFaceCatalogStorage(filepath.Join(t.TempDir(), "faces.json"))
	storage.ops.mkdir = func(string, os.FileMode) error { return nil }
	storage.ops.writeFile = func(string, []byte, os.FileMode) error { return nil }
	renameErr, cleanupErr := errors.New("rename failed"), errors.New("cleanup denied")
	storage.ops.rename = func(string, string) error { return renameErr }
	storage.ops.remove = func(string) error { return cleanupErr }
	err := storage.Save(context.Background(), storageSnapshot())
	if !errors.Is(err, renameErr) || !errors.Is(err, cleanupErr) {
		t.Fatalf("joined Save error = %v", err)
	}
}

func TestJSONSysFaceStorageCancellationAfterWriteCleansUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	storage := NewJSONSysFaceCatalogStorage(filepath.Join(t.TempDir(), "faces.json"))
	storage.ops.mkdir = func(string, os.FileMode) error { return nil }
	storage.ops.writeFile = func(string, []byte, os.FileMode) error {
		cancel()
		return nil
	}
	removed := false
	storage.ops.remove = func(string) error { removed = true; return nil }
	storage.ops.rename = func(string, string) error { t.Fatal("rename called after cancellation"); return nil }
	if err := storage.Save(ctx, storageSnapshot()); !errors.Is(err, context.Canceled) || !removed {
		t.Fatalf("Save error = %v, removed = %v", err, removed)
	}
}
