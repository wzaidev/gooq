package system

import "sync"

// recentPushSequences is a bounded FIFO duplicate cache. A sequence leaves the
// cache after capacity newer unmatched pushes, matching Acidify's behavior.
type recentPushSequences struct {
	mu       sync.Mutex
	capacity int
	seen     map[int32]struct{}
	order    []int32
	head     int
}

func newRecentPushSequences(capacity int) *recentPushSequences {
	if capacity < 1 {
		capacity = 1
	}
	return &recentPushSequences{capacity: capacity, seen: map[int32]struct{}{}, order: make([]int32, 0, capacity)}
}

func (r *recentPushSequences) isDuplicate(sequence int32) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.seen[sequence]; exists {
		return true
	}
	r.seen[sequence] = struct{}{}
	if len(r.order) < r.capacity {
		r.order = append(r.order, sequence)
		return false
	}
	oldest := r.order[r.head]
	delete(r.seen, oldest)
	r.order[r.head] = sequence
	r.head = (r.head + 1) % r.capacity
	return false
}
