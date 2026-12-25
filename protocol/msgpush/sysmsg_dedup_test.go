package msgpush

import "testing"

func nativeContext(msgType, subType uint32) Context {
	return Context{
		Head: Head{
			MsgType: msgType, SubType: subType, Sequence: 500,
			Timestamp: 1781540572, MsgID: 12345,
		},
		FromUIN: 700,
		FromUID: "u_peer",
	}
}

func baseIdentity() SysMsgDedupIdentity {
	return SysMsgDedupIdentity{PeerUID: "700", ChatType: SysMsgChatGroup, Sequence: 500, MsgID: 12345}
}

func TestDeriveNativeC2CRoutes(t *testing.T) {
	routes := [][2]uint32{{528, 290}, {166, 75}, {166, 129}, {166, 131}, {166, 133}, {166, 135}, {167, 133}}
	for _, route := range routes {
		ctx := nativeContext(route[0], route[1])
		identity, ok := DeriveSysMsgDedupIdentity(ctx)
		if !ok {
			t.Errorf("route %d/%d did not derive an identity", route[0], route[1])
			continue
		}
		want := (SysMsgDedupIdentity{PeerUID: "u_peer", ChatType: SysMsgChatC2C, Sequence: 500, MsgID: 12345})
		if identity != want {
			t.Errorf("route %d/%d identity = %+v, want %+v", route[0], route[1], identity, want)
		}
	}
}

func TestDeriveNativeGroupRoutes(t *testing.T) {
	routes := [][2]uint32{{732, 12}, {732, 16}, {732, 20}, {33, 0}, {34, 0}, {85, 0}}
	for _, route := range routes {
		ctx := nativeContext(route[0], route[1])
		ctx.FromUID = "ignored"
		identity, ok := DeriveSysMsgDedupIdentity(ctx)
		want := baseIdentity()
		if !ok || identity != want {
			t.Errorf("route %d/%d identity = %+v, %v, want %+v", route[0], route[1], identity, ok, want)
		}
	}
}

func TestDeriveFailsOpenForUnlistedRoute(t *testing.T) {
	if identity, ok := DeriveSysMsgDedupIdentity(nativeContext(528, 99)); ok {
		t.Fatalf("unlisted route derived %+v", identity)
	}
}

func TestDeriveFailsOpenForIncompleteServerIdentity(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Context)
	}{
		{name: "sequence", mutate: func(ctx *Context) { ctx.Head.Sequence = 0 }},
		{name: "msgId", mutate: func(ctx *Context) { ctx.Head.MsgID = 0 }},
		{name: "group peer", mutate: func(ctx *Context) { ctx.FromUIN = 0 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := nativeContext(33, 0)
			test.mutate(&ctx)
			if identity, ok := DeriveSysMsgDedupIdentity(ctx); ok {
				t.Fatalf("incomplete identity = %+v", identity)
			}
		})
	}
	ctx := nativeContext(528, 290)
	ctx.FromUID = ""
	if identity, ok := DeriveSysMsgDedupIdentity(ctx); ok {
		t.Fatalf("missing C2C UID identity = %+v", identity)
	}
}

func TestDedupFlagsSecondIdenticalNativeKey(t *testing.T) {
	dedup := NewSysMsgDedup()
	identity := baseIdentity()
	if dedup.SeenDuplicate(identity) {
		t.Fatal("first identity was a duplicate")
	}
	if !dedup.SeenDuplicate(identity) {
		t.Fatal("second identity was not a duplicate")
	}
}

func TestDedupCompositeKeyFieldsAreDistinct(t *testing.T) {
	dedup := NewSysMsgDedup()
	if dedup.SeenDuplicate(baseIdentity()) {
		t.Fatal("first identity was a duplicate")
	}
	identities := []SysMsgDedupIdentity{baseIdentity(), baseIdentity(), baseIdentity(), baseIdentity()}
	identities[0].Sequence = 501
	identities[1].MsgID = 99999
	identities[2].PeerUID = "701"
	identities[3].ChatType = SysMsgChatC2C
	for i, identity := range identities {
		if dedup.SeenDuplicate(identity) {
			t.Errorf("changed identity %d was suppressed: %+v", i, identity)
		}
	}
}

func TestListedOuterRoutesShareNativeIdentity(t *testing.T) {
	first, ok := DeriveSysMsgDedupIdentity(nativeContext(166, 133))
	if !ok {
		t.Fatal("first route was not listed")
	}
	alternate, ok := DeriveSysMsgDedupIdentity(nativeContext(167, 133))
	if !ok || alternate != first {
		t.Fatalf("alternate identity = %+v, %v, first = %+v", alternate, ok, first)
	}
	dedup := NewSysMsgDedup()
	if dedup.SeenDuplicate(first) || !dedup.SeenDuplicate(alternate) {
		t.Fatal("listed outer routes did not share native dedup state")
	}
}

func TestUnlistedRouteDoesNotRecordIdentity(t *testing.T) {
	dedup := NewSysMsgDedup()
	if _, ok := DeriveSysMsgDedupIdentity(nativeContext(528, 99)); ok {
		t.Fatal("unlisted route unexpectedly derived an identity")
	}
	listed, ok := DeriveSysMsgDedupIdentity(nativeContext(528, 290))
	if !ok || dedup.SeenDuplicate(listed) {
		t.Fatal("unlisted route affected the first listed identity")
	}
}

func TestManualIncompleteIdentitiesNeverDedup(t *testing.T) {
	dedup := NewSysMsgDedup()
	sequenceZero := baseIdentity()
	sequenceZero.Sequence = 0
	if dedup.SeenDuplicate(sequenceZero) || dedup.SeenDuplicate(sequenceZero) {
		t.Fatal("zero sequence was recorded")
	}
	msgIDZero := baseIdentity()
	msgIDZero.MsgID = 0
	if dedup.SeenDuplicate(msgIDZero) || dedup.SeenDuplicate(msgIDZero) {
		t.Fatal("zero msgId was recorded")
	}
	peerMissing := baseIdentity()
	peerMissing.PeerUID = ""
	if dedup.SeenDuplicate(peerMissing) || dedup.SeenDuplicate(peerMissing) {
		t.Fatal("empty peer was recorded")
	}
}

func TestDedupEvictsOldestAtCapacity(t *testing.T) {
	dedup := NewSysMsgDedupWithCapacity(2)
	for _, sequence := range []uint32{1, 2, 3} {
		identity := baseIdentity()
		identity.Sequence = sequence
		identity.MsgID = 1
		if dedup.SeenDuplicate(identity) {
			t.Fatalf("first sequence %d was a duplicate", sequence)
		}
	}
	evicted := baseIdentity()
	evicted.Sequence = 1
	evicted.MsgID = 1
	if dedup.SeenDuplicate(evicted) {
		t.Fatal("oldest identity was not evicted")
	}
	retained := baseIdentity()
	retained.Sequence = 3
	retained.MsgID = 1
	if !dedup.SeenDuplicate(retained) {
		t.Fatal("newest identity was not retained")
	}
}

func TestDefaultDedupRingHas1024Entries(t *testing.T) {
	if DefaultSysMsgDedupCapacity != 1024 {
		t.Fatalf("default capacity = %d", DefaultSysMsgDedupCapacity)
	}
	dedup := NewSysMsgDedup()
	for sequence := uint32(1); sequence <= 1025; sequence++ {
		identity := baseIdentity()
		identity.Sequence = sequence
		if dedup.SeenDuplicate(identity) {
			t.Fatalf("first sequence %d was a duplicate", sequence)
		}
	}
	first := baseIdentity()
	first.Sequence = 1
	if dedup.SeenDuplicate(first) {
		t.Fatal("sequence 1 remained after 1024 subsequent inserts")
	}
	last := baseIdentity()
	last.Sequence = 1025
	if !dedup.SeenDuplicate(last) {
		t.Fatal("sequence 1025 should still be in the ring")
	}
}

func TestSeenContextDuplicateIsLivePipelineIntegrationPoint(t *testing.T) {
	dedup := NewSysMsgDedup()
	if dedup.SeenContextDuplicate(nativeContext(167, 133)) {
		t.Fatal("first listed route was a duplicate")
	}
	// The 167 route need not have its own event decoder for its identity to
	// suppress a matching listed 166 route before dispatch.
	if !dedup.SeenContextDuplicate(nativeContext(166, 133)) {
		t.Fatal("matching listed route was not suppressed")
	}
	ordinary := nativeContext(166, 0)
	if dedup.SeenContextDuplicate(ordinary) || dedup.SeenContextDuplicate(ordinary) {
		t.Fatal("ordinary chat route must not be deduplicated")
	}
	var nilTracker *SysMsgDedup
	if nilTracker.SeenContextDuplicate(nativeContext(33, 0)) {
		t.Fatal("nil tracker must fail open")
	}
}
