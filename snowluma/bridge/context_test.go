package bridge

import (
	"sync"
	"testing"
	"time"
)

func TestSeededGeneratorsMatchSnowLumaSequences(t *testing.T) {
	generators := NewSeededGenerators(41, 0)
	if got := generators.NextClientSequence(); got != 42 {
		t.Fatalf("first client sequence = %d, want 42", got)
	}
	if got := generators.NextClientSequence(); got != 43 {
		t.Fatalf("second client sequence = %d, want 43", got)
	}
	if got := generators.NextMessageRandom(); got != 0x1e3779b9 {
		t.Fatalf("first message random = %#x", got)
	}
	if got := generators.NextMessageRandom(); got != 0x3c6ef372 {
		t.Fatalf("second message random = %#x", got)
	}
	generators = NewSeededGenerators(0, 0x80000000)
	if got := generators.NextMessageRandom(); got != 0x1e3779b9 {
		t.Fatalf("wrapped/masked message random = %#x", got)
	}
}

func TestGeneratorsAreConcurrentAndClientSequenceUnique(t *testing.T) {
	generators := NewGenerators(time.UnixMilli(1700000000))
	const count = 128
	values := make(chan uint64, count)
	var wait sync.WaitGroup
	wait.Add(count)
	for i := 0; i < count; i++ {
		go func() {
			defer wait.Done()
			values <- generators.NextClientSequence()
			_ = generators.NextMessageRandom()
		}()
	}
	wait.Wait()
	close(values)
	seen := map[uint64]bool{}
	for value := range values {
		if seen[value] {
			t.Fatalf("duplicate client sequence %d", value)
		}
		seen[value] = true
	}
	if len(seen) != count {
		t.Fatalf("got %d unique sequences, want %d", len(seen), count)
	}
}

func TestUploadedFileCacheEvictsOldestAndCopiesBytes(t *testing.T) {
	cache := NewUploadedFileCache(2)
	cache.Remember(UploadedFileMeta{})
	first := UploadedFileMeta{FileID: "first", FileMD5: []byte{1, 2}, FileSHA1: []byte{3, 4}}
	cache.Remember(first)
	first.FileMD5[0] = 99
	cache.Remember(UploadedFileMeta{FileID: "second"})
	if got, ok := cache.Recall("first"); !ok || got.FileMD5[0] != 1 {
		t.Fatalf("cache retained caller-owned bytes: %#v, %v", got, ok)
	}
	got, _ := cache.Recall("first")
	got.FileSHA1[0] = 88
	again, _ := cache.Recall("first")
	if again.FileSHA1[0] != 3 {
		t.Fatal("Recall exposed mutable cached bytes")
	}

	_, _ = cache.Recall("first") // recall must not refresh insertion recency.
	cache.Remember(UploadedFileMeta{FileID: "third"})
	if _, ok := cache.Recall("first"); ok {
		t.Fatal("oldest inserted entry was not evicted")
	}
	if _, ok := cache.Recall("second"); !ok {
		t.Fatal("recall incorrectly refreshed or removed second entry")
	}
	if _, ok := cache.Recall("third"); !ok || cache.Len() != 2 {
		t.Fatalf("unexpected cache contents after eviction, len=%d", cache.Len())
	}
}
