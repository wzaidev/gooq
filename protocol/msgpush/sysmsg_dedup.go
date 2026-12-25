package msgpush

import (
	"fmt"
	"strconv"
	"sync"
)

const DefaultSysMsgDedupCapacity = 1024

// SysMsgChatType is QQ NT's native system-message conversation type.
type SysMsgChatType uint8

const (
	SysMsgChatC2C   SysMsgChatType = 1
	SysMsgChatGroup SysMsgChatType = 2
)

// SysMsgDedupIdentity is QQ NT's native composite key. MsgID is ContentHead
// field 4 (called random by the native sys_msg_mgr implementation).
type SysMsgDedupIdentity struct {
	PeerUID  string
	ChatType SysMsgChatType
	Sequence uint32
	MsgID    uint32
}

// NativeSysMsgChatType returns a chat type only for the static routes used by
// QQ NT's system-message manager. Ordinary chat and unknown routes fail open.
func NativeSysMsgChatType(msgType, subType uint32) (SysMsgChatType, bool) {
	if msgType == 528 && subType == 290 {
		return SysMsgChatC2C, true
	}
	if msgType == 166 && (subType == 75 || subType == 129 || subType == 131 || subType == 133 || subType == 135) {
		return SysMsgChatC2C, true
	}
	if msgType == 167 && subType == 133 {
		return SysMsgChatC2C, true
	}
	if msgType == 732 && (subType == 12 || subType == 16 || subType == 20) {
		return SysMsgChatGroup, true
	}
	if (msgType == 33 || msgType == 34 || msgType == 85) && subType == 0 {
		return SysMsgChatGroup, true
	}
	return 0, false
}

// DeriveSysMsgDedupIdentity constructs the native key for a listed route.
// Missing sequence, msgId, or route-specific peer identity fails open rather
// than collapsing unrelated pushes onto a default-valued key.
func DeriveSysMsgDedupIdentity(ctx Context) (SysMsgDedupIdentity, bool) {
	chatType, listed := NativeSysMsgChatType(ctx.Head.MsgType, ctx.Head.SubType)
	if !listed || ctx.Head.Sequence == 0 || ctx.Head.MsgID == 0 {
		return SysMsgDedupIdentity{}, false
	}

	var peerUID string
	if chatType == SysMsgChatC2C {
		peerUID = ctx.FromUID
	} else if ctx.FromUIN != 0 {
		peerUID = strconv.FormatUint(uint64(ctx.FromUIN), 10)
	}
	if peerUID == "" {
		return SysMsgDedupIdentity{}, false
	}

	return SysMsgDedupIdentity{
		PeerUID:  peerUID,
		ChatType: chatType,
		Sequence: ctx.Head.Sequence,
		MsgID:    ctx.Head.MsgID,
	}, true
}

// SysMsgDedup is a bounded, concurrency-safe ring of native system-message
// keys. Seeing a duplicate does not refresh its eviction position.
type SysMsgDedup struct {
	mu     sync.Mutex
	seen   map[string]struct{}
	ring   []string
	cursor int
}

// NewSysMsgDedup constructs the native-size 1024-entry tracker.
func NewSysMsgDedup() *SysMsgDedup {
	return NewSysMsgDedupWithCapacity(DefaultSysMsgDedupCapacity)
}

// NewSysMsgDedupWithCapacity constructs a bounded tracker. Capacity must be
// positive; the smaller form is useful for deterministic eviction tests.
func NewSysMsgDedupWithCapacity(capacity int) *SysMsgDedup {
	if capacity <= 0 {
		panic("msgpush: system-message dedup capacity must be positive")
	}
	return &SysMsgDedup{
		seen: make(map[string]struct{}, capacity),
		ring: make([]string, capacity),
	}
}

// SeenDuplicate records a complete identity and reports whether it was already
// present. Incomplete identities are never recorded and always return false.
// A nil tracker also fails open, matching SnowLuma's no-tracker reparse path.
func (d *SysMsgDedup) SeenDuplicate(identity SysMsgDedupIdentity) bool {
	if d == nil || identity.Sequence == 0 || identity.MsgID == 0 || identity.PeerUID == "" {
		return false
	}

	key := fmt.Sprintf("%s_%d_%d_%d", identity.PeerUID, identity.ChatType, identity.Sequence, identity.MsgID)
	d.mu.Lock()
	defer d.mu.Unlock()

	if _, exists := d.seen[key]; exists {
		return true
	}
	if evicted := d.ring[d.cursor]; evicted != "" {
		delete(d.seen, evicted)
	}
	d.ring[d.cursor] = key
	d.seen[key] = struct{}{}
	d.cursor = (d.cursor + 1) % len(d.ring)
	return false
}

// SeenContextDuplicate derives and checks a push in one call. It is intended
// for the live system-push entry point, before route-specific event decoding.
// Unlisted and incomplete contexts are left untouched.
func (d *SysMsgDedup) SeenContextDuplicate(ctx Context) bool {
	identity, ok := DeriveSysMsgDedupIdentity(ctx)
	return ok && d.SeenDuplicate(identity)
}
