package snowluma

import (
	"reflect"
	"testing"
)

func TestGroupRequestClassification(t *testing.T) {
	for _, eventType := range []uint64{2} {
		if !IsSelfGroupInvitation(eventType) {
			t.Fatalf("event type %d is a self invitation", eventType)
		}
	}
	for _, eventType := range []uint64{0, 1, 10, 22} {
		if IsSelfGroupInvitation(eventType) {
			t.Fatalf("event type %d misclassified as self invitation", eventType)
		}
	}
	for _, test := range []struct {
		eventType uint64
		want      GroupRequestSubtype
		ok        bool
	}{
		{eventType: 1, want: GroupRequestAdd, ok: true},
		{eventType: 2, want: GroupRequestInvite, ok: true},
		{eventType: 22, want: GroupRequestInvite, ok: true},
		{eventType: 10, ok: false},
		{eventType: 0, ok: false},
	} {
		got, ok := GroupRequestSubType(test.eventType)
		if got != test.want || ok != test.ok {
			t.Errorf("GroupRequestSubType(%d) = %q, %v; want %q, %v", test.eventType, got, ok, test.want, test.ok)
		}
	}
}

func TestCanonicalGroupRequestFlagRoundTrip(t *testing.T) {
	for _, handle := range []GroupRequestHandle{
		{Sequence: 777, GroupID: 12345, EventType: 2},
		{Sequence: 1 << 52, GroupID: 1<<53 - 1, EventType: 22, Filtered: true},
	} {
		flag := FormatGroupRequestFlag(handle)
		parsed, err := ParseGroupRequestFlag(flag)
		if err != nil {
			t.Fatalf("ParseGroupRequestFlag(%q): %v", flag, err)
		}
		if parsed.Kind != GroupRequestFlagCanonical || parsed.Handle() != handle {
			t.Fatalf("round trip = %#v, handle %#v; want %#v", parsed, parsed.Handle(), handle)
		}
	}
	if got := FormatGroupRequestFlag(GroupRequestHandle{Sequence: 777, GroupID: 12345, EventType: 2}); got != "slreq:1:777:12345:2:0" {
		t.Fatalf("canonical flag = %q", got)
	}
}

func TestParseLegacyGroupRequestFlags(t *testing.T) {
	sequence, err := ParseGroupRequestFlag("000777")
	if err != nil || sequence.Kind != GroupRequestFlagSequence || sequence.Sequence != 777 {
		t.Fatalf("sequence flag = %#v, %v", sequence, err)
	}
	legacy, err := ParseGroupRequestFlag("invite:12345:u:part:with-colons")
	if err != nil {
		t.Fatal(err)
	}
	want := ParsedGroupRequestFlag{Kind: GroupRequestFlagLegacy, RequestType: GroupRequestInvite, GroupID: 12345, TargetUID: "u:part:with-colons"}
	if !reflect.DeepEqual(legacy, want) {
		t.Fatalf("legacy = %#v, want %#v", legacy, want)
	}
}

func TestParseGroupRequestFlagRejectsInvalidAndUnsafeValues(t *testing.T) {
	invalid := []string{
		"", "0", "-1", "+1", "1.0", "9007199254740992", "18446744073709551616",
		"slreq", "slreq:2:1:1:1:0", "slreq:1:0:1:1:0", "slreq:1:1:0:1:0",
		"slreq:1:1:1:0:0", "slreq:1:1:1:1:2", "slreq:1:1:1:1",
		"add:1", "other:1:u", "invite:0:u", "invite:1:", "invite:x:u",
	}
	for _, flag := range invalid {
		t.Run(flag, func(t *testing.T) {
			if parsed, err := ParseGroupRequestFlag(flag); err == nil {
				t.Fatalf("ParseGroupRequestFlag(%q) = %#v, want error", flag, parsed)
			}
		})
	}
}
