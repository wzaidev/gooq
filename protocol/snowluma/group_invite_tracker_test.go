package snowluma

import (
	"errors"
	"fmt"
	"testing"
)

func TestGroupInviteTrackerNoticeThenCardResolvesApprovalSequence(t *testing.T) {
	now := int64(100)
	tracker := NewGroupInviteTracker(GroupInviteTrackerOptions{Now: func() int64 { return now }})
	if !tracker.ReceiveNotice(12345, "u_inviter") {
		t.Fatal("first notice was suppressed")
	}
	now += 2_999
	if tracker.ReceiveCard(12345, 777, "u_inviter") {
		t.Fatal("card paired to earlier notice should be suppressed")
	}
	sequence, found, err := tracker.SelfInviteApprovalSequence(12345, "u_inviter")
	if err != nil || !found || sequence != 777 {
		t.Fatalf("approval sequence = %d, %v, %v", sequence, found, err)
	}
	notice, found, err := tracker.GetSelfInviteNotice(12345, "u_inviter")
	if err != nil || !found || notice.CardSequence == nil || *notice.CardSequence != 777 {
		t.Fatalf("notice = %#v, %v, %v", notice, found, err)
	}
}

func TestGroupInviteTrackerCardFirstSuppressesNoticeAndDuplicateCard(t *testing.T) {
	tracker := NewGroupInviteTracker()
	if !tracker.ReceiveCard(12345, 777, "u_inviter") {
		t.Fatal("first card was suppressed")
	}
	if tracker.ReceiveCard(12345, 777, "u_inviter") {
		t.Fatal("duplicate card was not suppressed")
	}
	if tracker.ReceiveNotice(12345, "u_inviter") {
		t.Fatal("notice paired to earlier card was not suppressed")
	}
	if _, found, err := tracker.GetSelfInviteNotice(12345, "u_inviter"); err != nil || found {
		t.Fatalf("card-first path unexpectedly stored legacy notice: found=%v err=%v", found, err)
	}
}

func TestGroupInviteTrackerPairWindowBoundary(t *testing.T) {
	for _, test := range []struct {
		name       string
		advance    int64
		cardEmit   bool
		approvalOK bool
	}{
		{name: "2999ms pairs", advance: 2_999, cardEmit: false, approvalOK: true},
		{name: "3000ms expires", advance: 3_000, cardEmit: true, approvalOK: false},
		{name: "later also expires", advance: 3_001, cardEmit: true, approvalOK: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			now := int64(10_000)
			tracker := NewGroupInviteTracker(GroupInviteTrackerOptions{Now: func() int64 { return now }})
			tracker.ReceiveNotice(1, "u")
			now += test.advance
			if got := tracker.ReceiveCard(1, 99, "u"); got != test.cardEmit {
				t.Fatalf("ReceiveCard = %v, want %v", got, test.cardEmit)
			}
			_, found, err := tracker.SelfInviteApprovalSequence(1, "u")
			if err != nil || found != test.approvalOK {
				t.Fatalf("approval found = %v, want %v (err %v)", found, test.approvalOK, err)
			}
		})
	}
}

func TestGroupInviteTrackerAmbiguousLegacyFlagFailsClosed(t *testing.T) {
	tracker := NewGroupInviteTracker()
	if !tracker.ReceiveNotice(7, "same") || !tracker.ReceiveNotice(7, "same") {
		t.Fatal("distinct pending notices must not be silently deduplicated")
	}
	if _, _, err := tracker.GetSelfInviteNotice(7, "same"); !errors.Is(err, ErrAmbiguousSelfInvite) {
		t.Fatalf("ambiguous notice error = %v", err)
	}
	// Pairing one of the notices cannot make the already-emitted shared legacy
	// flag unambiguous.
	if tracker.ReceiveCard(7, 88, "same") {
		t.Fatal("card did not pair")
	}
	if _, _, err := tracker.SelfInviteApprovalSequence(7, "same"); !errors.Is(err, ErrAmbiguousSelfInvite) {
		t.Fatalf("ambiguous approval error = %v", err)
	}
}

func TestGroupInviteTrackerCardLookupAndAmbiguity(t *testing.T) {
	tracker := NewGroupInviteTracker()
	tracker.ReceiveCard(10, 1, "")
	tracker.ReceiveCard(10, 2, "")
	tracker.ReceiveCard(20, 2, "")
	if sequence, found := tracker.GetCardSequence(10); !found || sequence != 2 {
		t.Fatalf("latest card sequence = %d, %v", sequence, found)
	}
	if _, _, err := tracker.FindCardGroup(2); !errors.Is(err, ErrAmbiguousInviteCardSequence) {
		t.Fatalf("ambiguous sequence error = %v", err)
	}
	if group, found, err := tracker.FindCardGroup(2, 20); err != nil || !found || group != 20 {
		t.Fatalf("hinted card group = %d, %v, %v", group, found, err)
	}
	if _, found, err := tracker.FindCardGroup(3); err != nil || found {
		t.Fatalf("unknown card = found %v, err %v", found, err)
	}
}

func TestGroupInviteTrackerUnpairedBoundEvictsOldest(t *testing.T) {
	populate := func() *GroupInviteTracker {
		tracker := NewGroupInviteTracker()
		for i := 0; i < MaxTrackedGroupInvites+1; i++ {
			tracker.ReceiveNotice(int64(i+1), "u")
		}
		return tracker
	}
	// Notice group 1 was evicted from pairing state, so its card is new. In a
	// fresh identically bounded tracker, group 2 remains and is suppressed.
	if !populate().ReceiveCard(1, 1001, "u") {
		t.Fatal("oldest unpaired notice was not evicted at 1025 entries")
	}
	if populate().ReceiveCard(2, 1002, "u") {
		t.Fatal("newer unpaired notice was unexpectedly evicted")
	}
}

func TestGroupInviteTrackerCardAndNoticeBounds(t *testing.T) {
	t.Run("cards", func(t *testing.T) {
		tracker := NewGroupInviteTracker()
		for i := 0; i < MaxTrackedGroupInvites+1; i++ {
			tracker.ReceiveCard(1, int64(i), "")
		}
		if _, found, err := tracker.FindCardGroup(0); err != nil || found {
			t.Fatalf("oldest card retained: found=%v err=%v", found, err)
		}
		if group, found, err := tracker.FindCardGroup(1); err != nil || !found || group != 1 {
			t.Fatalf("second card missing: %d %v %v", group, found, err)
		}
		if sequence, found := tracker.GetCardSequence(1); !found || sequence != MaxTrackedGroupInvites {
			t.Fatalf("latest bounded card = %d, %v", sequence, found)
		}
	})

	t.Run("notices", func(t *testing.T) {
		tracker := NewGroupInviteTracker()
		for i := 0; i < MaxTrackedGroupInvites+1; i++ {
			tracker.ReceiveNotice(1, fmt.Sprintf("u%d", i))
		}
		if _, found, err := tracker.GetSelfInviteNotice(1, "u0"); err != nil || found {
			t.Fatalf("oldest notice retained: found=%v err=%v", found, err)
		}
		if _, found, err := tracker.GetSelfInviteNotice(1, "u1"); err != nil || !found {
			t.Fatalf("second notice missing: found=%v err=%v", found, err)
		}
	})
}
