package snowluma

import (
	"fmt"
	"strconv"
	"strings"
)

// GroupRequestSubtype is the OneBot request classification.
type GroupRequestSubtype string

const (
	GroupRequestAdd    GroupRequestSubtype = "add"
	GroupRequestInvite GroupRequestSubtype = "invite"
)

// GroupRequestHandle is the complete approval tuple carried by a canonical
// slreq flag. Keeping group and event type beside sequence makes delayed
// approval independent of mutable request-inbox ordering.
type GroupRequestHandle struct {
	Sequence  uint64
	GroupID   uint64
	EventType uint64
	Filtered  bool
}

// GroupRequestInfo is the request-inbox record used to enrich a UID-only push.
// UID and UIN forms are both retained because either may be absent on the wire.
type GroupRequestInfo struct {
	GroupID          uint64
	GroupName        string
	TargetUID        string
	TargetUIN        uint64
	TargetName       string
	InvitorUID       string
	InvitorUIN       uint64
	InvitorName      string
	OperatorUID      string
	OperatorUIN      uint64
	OperatorName     string
	Sequence         uint64
	State            uint32
	NotifyType       *uint32
	EventType        uint64
	Comment          string
	Filtered         bool
	OperateTransInfo []byte
}

// ApprovalHandle returns the complete tuple needed by the delayed group
// request approval operation.
func (r GroupRequestInfo) ApprovalHandle() GroupRequestHandle {
	return GroupRequestHandle{
		Sequence: r.Sequence, GroupID: r.GroupID, EventType: r.EventType, Filtered: r.Filtered,
	}
}

// IsSelfGroupInvitation reports whether a member invited the current account.
// Wire event type 10 is a refusal and is deliberately not included.
func IsSelfGroupInvitation(eventType uint64) bool {
	return eventType == 2
}

// GroupRequestSubType maps join requests and invitations to OneBot. Other wire
// discriminators return ("", false).
func GroupRequestSubType(eventType uint64) (GroupRequestSubtype, bool) {
	if eventType == 1 {
		return GroupRequestAdd, true
	}
	if IsSelfGroupInvitation(eventType) || eventType == 22 {
		return GroupRequestInvite, true
	}
	return "", false
}

// FormatGroupRequestFlag emits canonical SnowLuma schema-v1 flag text.
func FormatGroupRequestFlag(handle GroupRequestHandle) string {
	filtered := uint64(0)
	if handle.Filtered {
		filtered = 1
	}
	return fmt.Sprintf("slreq:1:%d:%d:%d:%d", handle.Sequence, handle.GroupID, handle.EventType, filtered)
}

// GroupRequestFlagKind identifies accepted canonical and legacy flag forms.
type GroupRequestFlagKind string

const (
	GroupRequestFlagCanonical GroupRequestFlagKind = "canonical"
	GroupRequestFlagSequence  GroupRequestFlagKind = "sequence"
	GroupRequestFlagLegacy    GroupRequestFlagKind = "legacy"
)

// ParsedGroupRequestFlag contains exactly one of three accepted forms:
// canonical slreq, a bare positive sequence, or legacy add/invite group+UID.
// Legacy target UIDs may contain colons; everything after group ID is preserved.
type ParsedGroupRequestFlag struct {
	Kind        GroupRequestFlagKind
	Sequence    uint64
	GroupID     uint64
	EventType   uint64
	Filtered    bool
	RequestType GroupRequestSubtype
	TargetUID   string
}

// Handle returns the canonical approval tuple. It is meaningful only when Kind
// is GroupRequestFlagCanonical.
func (p ParsedGroupRequestFlag) Handle() GroupRequestHandle {
	return GroupRequestHandle{Sequence: p.Sequence, GroupID: p.GroupID, EventType: p.EventType, Filtered: p.Filtered}
}

// ParseGroupRequestFlag parses canonical and legacy forms without silently
// accepting zero, overflowing or non-decimal identifiers.
func ParseGroupRequestFlag(flag string) (ParsedGroupRequestFlag, error) {
	if isDecimalDigits(flag) {
		sequence, err := positiveSafeInteger(flag, "sequence")
		if err != nil {
			return ParsedGroupRequestFlag{}, err
		}
		return ParsedGroupRequestFlag{Kind: GroupRequestFlagSequence, Sequence: sequence}, nil
	}
	parts := strings.Split(flag, ":")
	if parts[0] == "slreq" {
		if len(parts) != 6 || parts[1] != "1" {
			return ParsedGroupRequestFlag{}, fmt.Errorf("snowluma: unsupported canonical group request flag")
		}
		if parts[5] != "0" && parts[5] != "1" {
			return ParsedGroupRequestFlag{}, fmt.Errorf("snowluma: invalid filtered value in group request flag")
		}
		sequence, err := positiveSafeInteger(parts[2], "sequence")
		if err != nil {
			return ParsedGroupRequestFlag{}, err
		}
		groupID, err := positiveSafeInteger(parts[3], "group_id")
		if err != nil {
			return ParsedGroupRequestFlag{}, err
		}
		eventType, err := positiveSafeInteger(parts[4], "event_type")
		if err != nil {
			return ParsedGroupRequestFlag{}, err
		}
		return ParsedGroupRequestFlag{
			Kind: GroupRequestFlagCanonical, Sequence: sequence, GroupID: groupID,
			EventType: eventType, Filtered: parts[5] == "1",
		}, nil
	}

	requestType := GroupRequestSubtype(parts[0])
	if (requestType != GroupRequestAdd && requestType != GroupRequestInvite) || len(parts) < 3 {
		return ParsedGroupRequestFlag{}, fmt.Errorf("snowluma: invalid group request flag")
	}
	groupID, err := positiveSafeInteger(parts[1], "group_id")
	if err != nil {
		return ParsedGroupRequestFlag{}, err
	}
	targetUID := strings.Join(parts[2:], ":")
	if targetUID == "" {
		return ParsedGroupRequestFlag{}, fmt.Errorf("snowluma: invalid request target in flag")
	}
	return ParsedGroupRequestFlag{
		Kind: GroupRequestFlagLegacy, RequestType: requestType, GroupID: groupID, TargetUID: targetUID,
	}, nil
}

func positiveSafeInteger(value, field string) (uint64, error) {
	if !isDecimalDigits(value) {
		return 0, fmt.Errorf("snowluma: invalid %s in group request flag", field)
	}
	parsed, err := strconv.ParseUint(value, 10, 64)
	if err != nil || parsed == 0 || parsed > uint64(maxSafeInteger) {
		return 0, fmt.Errorf("snowluma: invalid %s in group request flag", field)
	}
	return parsed, nil
}

func isDecimalDigits(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}
