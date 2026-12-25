package service

import (
	"math/rand/v2"
	"sync/atomic"
)

const (
	initialSequenceMin = 0x10000
	initialSequenceMax = 0x20000
)

// SequenceAllocator hands out the signed 32-bit SSO sequence values used by
// PacketRequest. Its post-increment behavior is safe for concurrent callers
// and wraps exactly like an atomic Int32 increment.
type SequenceAllocator struct {
	next atomic.Int32
}

// NewSequenceAllocator constructs a deterministic allocator. Next returns
// initial first, then initial+1, and so on.
func NewSequenceAllocator(initial int32) *SequenceAllocator {
	allocator := &SequenceAllocator{}
	allocator.next.Store(initial)
	return allocator
}

// NewRandomSequenceAllocator starts in Acidify's [0x10000, 0x20000) range.
func NewRandomSequenceAllocator() *SequenceAllocator {
	initial := int32(initialSequenceMin + rand.Uint32()%uint32(initialSequenceMax-initialSequenceMin))
	return NewSequenceAllocator(initial)
}

// Next returns the current value and atomically increments the allocator.
func (a *SequenceAllocator) Next() int32 {
	return a.next.Add(1) - 1
}
