package service

import (
	"sync"
	"testing"
)

func TestSequenceAllocatorPostIncrementAndWrap(t *testing.T) {
	allocator := NewSequenceAllocator(0x7fffffff)
	if got := allocator.Next(); got != 0x7fffffff {
		t.Fatalf("first Next() = %d, want MaxInt32", got)
	}
	if got := allocator.Next(); got != -0x80000000 {
		t.Fatalf("wrapped Next() = %d, want MinInt32", got)
	}
}

func TestRandomSequenceAllocatorUsesAcidifyRange(t *testing.T) {
	for range 100 {
		got := NewRandomSequenceAllocator().Next()
		if got < initialSequenceMin || got >= initialSequenceMax {
			t.Fatalf("initial sequence = %#x, want [0x10000, 0x20000)", got)
		}
	}
}

func TestSequenceAllocatorConcurrentUniqueness(t *testing.T) {
	const count = 500
	allocator := NewSequenceAllocator(1000)
	sequences := make(chan int32, count)
	var wait sync.WaitGroup
	wait.Add(count)
	for range count {
		go func() {
			defer wait.Done()
			sequences <- allocator.Next()
		}()
	}
	wait.Wait()
	close(sequences)
	seen := make(map[int32]struct{}, count)
	for sequence := range sequences {
		if _, duplicate := seen[sequence]; duplicate {
			t.Fatalf("duplicate sequence %d", sequence)
		}
		seen[sequence] = struct{}{}
	}
	if len(seen) != count {
		t.Fatalf("unique sequences = %d, want %d", len(seen), count)
	}
	for offset := range count {
		if _, ok := seen[int32(1000+offset)]; !ok {
			t.Fatalf("missing sequence %d", 1000+offset)
		}
	}
}
