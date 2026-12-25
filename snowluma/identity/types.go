// Package identity implements SnowLuma's protocol-only UID/UIN identity index.
// It has no QQ-process, Hook, or native dependencies.
package identity

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	// PersistenceQueueCapacity bounds accepted but not yet durable observations.
	PersistenceQueueCapacity = 256
	SnapshotVersion          = 1
)

var (
	ErrClosed               = errors.New("identity service is closed")
	ErrPersistenceQueueFull = errors.New("identity persistence retry queue full")
	ErrPersistenceSuspended = errors.New("identity persistence is suspended")
	ErrUnresolvedUID        = errors.New("failed to resolve UID")
	ErrInvalidUIN           = errors.New("invalid uin")
)

// PersistenceState describes durability, not the in-memory observation state.
// Observations remain available in memory while persistence is degraded.
type PersistenceState string

const (
	PersistenceMemoryOnly PersistenceState = "memory-only"
	PersistenceHealthy    PersistenceState = "healthy"
	PersistenceDegraded   PersistenceState = "degraded"
	PersistenceClosed     PersistenceState = "closed"
)

// PersistenceStatus is a point-in-time health snapshot.
type PersistenceStatus struct {
	State           PersistenceState
	Suspended       bool
	PendingWrites   int
	QueueCapacity   int
	LastFailedLabel string
	LastError       string
	LastFailureAt   *time.Time
	RetryAttempt    int
	NextRetryAt     *time.Time
	AbandonedWrites uint64
	SkippedWrites   uint64
}

// Observation is the common identity information carried by requests and
// incoming events. GroupID is a hint only; it does not make the user a member.
type Observation struct {
	GroupID  uint64 `json:"groupId,omitempty"`
	UID      string `json:"uid,omitempty"`
	UIN      uint64 `json:"uin,omitempty"`
	Nickname string `json:"nickname,omitempty"`
	Source   string `json:"source,omitempty"`
}

// Profile contains the identity fields used by this package. Extra protocol
// profile fields can be retained by callers alongside this value.
type Profile struct {
	UID      string `json:"uid,omitempty"`
	UIN      uint64 `json:"uin,omitempty"`
	Nickname string `json:"nickname,omitempty"`
	Remark   string `json:"remark,omitempty"`
	QID      string `json:"qid,omitempty"`
	Sex      string `json:"sex,omitempty"`
	Age      uint32 `json:"age,omitempty"`
	Sign     string `json:"sign,omitempty"`
	Avatar   string `json:"avatar,omitempty"`
	Level    uint32 `json:"level,omitempty"`
}

type Friend struct {
	UID      string `json:"uid,omitempty"`
	UIN      uint64 `json:"uin,omitempty"`
	Nickname string `json:"nickname,omitempty"`
	Remark   string `json:"remark,omitempty"`
}

type Group struct {
	GroupID     uint64 `json:"groupId"`
	GroupName   string `json:"groupName,omitempty"`
	Remark      string `json:"remark,omitempty"`
	MemberCount uint64 `json:"memberCount,omitempty"`
	MemberMax   uint64 `json:"memberMax,omitempty"`
}

type GroupMember struct {
	UID          string `json:"uid,omitempty"`
	UIN          uint64 `json:"uin,omitempty"`
	Nickname     string `json:"nickname,omitempty"`
	Card         string `json:"card,omitempty"`
	Role         string `json:"role,omitempty"`
	Level        uint32 `json:"level,omitempty"`
	Title        string `json:"title,omitempty"`
	JoinTime     uint64 `json:"joinTime,omitempty"`
	LastSentTime uint64 `json:"lastSentTime,omitempty"`
	ShutUpTime   uint64 `json:"shutUpTime,omitempty"`
	IsRobot      *bool  `json:"isRobot,omitempty"`
}

func cloneGroupMember(member GroupMember) GroupMember {
	if member.IsRobot != nil {
		isRobot := *member.IsRobot
		member.IsRobot = &isRobot
	}
	return member
}

// GroupRequest records all three identities without treating them as a live
// group roster observation.
type GroupRequest struct {
	GroupID  uint64
	Target   Observation
	Invitor  Observation
	Operator Observation
}

// NormalizeUID applies SnowLuma's sole UID normalization: surrounding Unicode
// whitespace is removed and an empty result is not an identity.
func NormalizeUID(uid string) string { return strings.TrimSpace(uid) }

// NormalizeUIN accepts the numeric and string forms accepted at TypeScript
// protocol boundaries. Finite fractional values are truncated, and only
// positive values represent a UIN. Unsupported types and overflows are misses.
func NormalizeUIN(value any) (uint64, bool) {
	switch n := value.(type) {
	case uint64:
		return n, n > 0
	case uint:
		return uint64(n), n > 0
	case uint32:
		return uint64(n), n > 0
	case uint16:
		return uint64(n), n > 0
	case uint8:
		return uint64(n), n > 0
	case int:
		if n > 0 {
			return uint64(n), true
		}
	case int64:
		if n > 0 {
			return uint64(n), true
		}
	case int32:
		if n > 0 {
			return uint64(n), true
		}
	case int16:
		if n > 0 {
			return uint64(n), true
		}
	case int8:
		if n > 0 {
			return uint64(n), true
		}
	case float64:
		return normalizeFloatUIN(n)
	case float32:
		return normalizeFloatUIN(float64(n))
	case string:
		text := strings.TrimSpace(n)
		if text == "" {
			return 0, false
		}
		// Number("0x10"), Number("0o10"), and Number("0b10") are
		// accepted by the TypeScript boundary as well.
		if len(text) > 2 && text[0] == '0' {
			base := 0
			switch text[1] {
			case 'x', 'X':
				base = 16
			case 'o', 'O':
				base = 8
			case 'b', 'B':
				base = 2
			}
			if base != 0 {
				parsed, err := strconv.ParseUint(text[2:], base, 64)
				return parsed, err == nil && parsed > 0
			}
		}
		parsed, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return 0, false
		}
		return normalizeFloatUIN(parsed)
	}
	return 0, false
}

func normalizeFloatUIN(n float64) (uint64, bool) {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	n = math.Trunc(n)
	// 2^64 is not exactly representable as uint64. This comparison also
	// rejects values rounded up to 2^64 before conversion.
	if n <= 0 || n >= math.Exp2(64) {
		return 0, false
	}
	return uint64(n), true
}

// NumericUIDAsUIN recognizes the protocol fact that some inbound UIDs are
// decimal UINs. It deliberately does not accept signs, exponents, or decimals.
func NumericUIDAsUIN(uid string) (uint64, bool) {
	uid = NormalizeUID(uid)
	if uid == "" {
		return 0, false
	}
	for _, r := range uid {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(uid, 10, 64)
	return n, err == nil && n > 0
}
