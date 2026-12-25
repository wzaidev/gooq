package pipeline

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/wzaidev/gooq/protocol/snowpush"
	"github.com/wzaidev/gooq/snowluma/identity"
)

type resolverCalls struct {
	mu    sync.Mutex
	calls map[string]int
}

func (r *resolverCalls) ResolveUin(_ context.Context, uid string, _ int64) (int64, error) {
	r.mu.Lock()
	r.calls[uid]++
	r.mu.Unlock()
	switch uid {
	case "u_new":
		return 222, nil
	case "u_inviter":
		return 333, nil
	case "u_broken":
		return 0, errors.New("profile lookup failed")
	default:
		return 0, nil
	}
}

func TestJoinIdentityResolutionPrecedesDispatchAndDoesNotUseRosterPorts(t *testing.T) {
	resolver := &resolverCalls{calls: make(map[string]int)}
	roster := &rosterStub{}
	pipeline, service, capture, _, _ := newTestPipeline(t, Options{
		UinResolver: snowpush.UinRefresherFunc(resolver.ResolveUin), Roster: roster,
	})
	if err := service.RememberGroups([]identity.Group{{GroupID: 42, GroupName: "group"}}); err != nil {
		t.Fatal(err)
	}
	join := &snowpush.GroupMemberJoin{
		Common:  snowpush.Common{Kind: "group_member_join", Time: 1, SelfUin: testSelfUIN},
		GroupId: 42, UserUid: "u_new", InvitorUid: "u_inviter",
	}
	terminal := processEvents(t, pipeline, join)
	if terminal.Dispatched != 1 || join.UserUin != 222 || join.InvitorUin != 333 {
		t.Fatalf("resolved join = %#v, terminal %#v", join, terminal)
	}
	resolver.mu.Lock()
	if resolver.calls["u_new"] != 1 || resolver.calls["u_inviter"] != 1 {
		t.Fatalf("resolver calls = %#v", resolver.calls)
	}
	resolver.mu.Unlock()
	pipeline.WaitRefresh()
	if groupCalls, memberCalls := roster.calls(); groupCalls != 0 || memberCalls != 1 {
		t.Fatalf("UID resolution incorrectly used roster ports: groups=%d members=%d", groupCalls, memberCalls)
	}
	member, found := service.FindGroupMember(42, 222)
	if !found || member.UID != "u_new" {
		t.Fatalf("resolved joiner was not remembered: %#v, %v", member, found)
	}
	if len(capture.ofKind("group_member_join")) != 1 {
		t.Fatal("resolved join was not emitted")
	}
}

func TestJoinIdentityFailureIsDegradedButObservable(t *testing.T) {
	resolver := &resolverCalls{calls: make(map[string]int)}
	pipeline, _, capture, _, pipelineErrors := newTestPipeline(t, Options{
		UinResolver: snowpush.UinRefresherFunc(resolver.ResolveUin),
	})
	join := &snowpush.GroupMemberJoin{
		Common:  snowpush.Common{Kind: "group_member_join", Time: 1, SelfUin: testSelfUIN},
		GroupId: 42, UserUid: "u_new", InvitorUid: "u_broken",
	}
	terminal := processEvents(t, pipeline, join)
	if terminal.Outcome != "completed" || join.UserUin != 222 || join.InvitorUin != 0 {
		t.Fatalf("degraded join = %#v, terminal %#v", join, terminal)
	}
	if len(capture.ofKind("group_member_join")) != 1 {
		t.Fatal("identity resolution failure erased the join")
	}
	foundError := false
	for _, err := range pipelineErrors.snapshot() {
		if strings.Contains(err.Error(), "profile lookup failed") {
			foundError = true
		}
	}
	if !foundError {
		t.Fatalf("identity failure was hidden: %v", pipelineErrors.snapshot())
	}
}
