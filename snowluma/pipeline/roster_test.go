package pipeline

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/snowpush"
	"github.com/wzaidev/gooq/snowluma/identity"
)

type rosterStub struct {
	groupErr  error
	memberErr error
	started   chan int64
	release   chan struct{}

	mu          sync.Mutex
	groupCalls  int
	memberCalls int
}

func (r *rosterStub) FetchGroupList(context.Context) error {
	r.mu.Lock()
	r.groupCalls++
	r.mu.Unlock()
	return r.groupErr
}

func (r *rosterStub) FetchGroupMemberList(_ context.Context, groupID int64) error {
	r.mu.Lock()
	r.memberCalls++
	r.mu.Unlock()
	if r.started != nil {
		r.started <- groupID
	}
	if r.release != nil {
		<-r.release
	}
	return r.memberErr
}

func (r *rosterStub) calls() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.groupCalls, r.memberCalls
}

func TestRosterFailureKeepsEventAndCoalescesSameGroupRefresh(t *testing.T) {
	roster := &rosterStub{
		memberErr: errors.New("member network down"),
		started:   make(chan int64, 2), release: make(chan struct{}),
	}
	pipeline, service, capture, _, pipelineErrors := newTestPipeline(t, Options{Roster: roster})
	if err := service.RememberGroups([]identity.Group{{GroupID: 42, GroupName: "group"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberGroupMembers(42, []identity.GroupMember{{UID: "u_member", UIN: 222, Role: "member"}}); err != nil {
		t.Fatal(err)
	}
	leave := &snowpush.GroupMemberLeave{
		Common:  snowpush.Common{Kind: "group_member_leave", Time: 1, SelfUin: testSelfUIN},
		GroupId: 42, UserUin: 222, UserUid: "u_member", LeaveType: "leave",
	}
	if terminal := processEvents(t, pipeline, leave); terminal.Outcome != "completed" {
		t.Fatalf("leave terminal = %#v", terminal)
	}
	select {
	case groupID := <-roster.started:
		if groupID != 42 {
			t.Fatalf("refresh group = %d", groupID)
		}
	case <-time.After(time.Second):
		t.Fatal("member refresh did not start")
	}
	admin := &snowpush.GroupAdmin{
		Common:  snowpush.Common{Kind: "group_admin", Time: 1, SelfUin: testSelfUIN},
		GroupId: 42, UserUin: 222, Set: true,
	}
	if terminal := processEvents(t, pipeline, admin); terminal.Outcome != "completed" {
		t.Fatalf("admin terminal = %#v", terminal)
	}
	select {
	case <-roster.started:
		t.Fatal("active same-group refresh was duplicated")
	case <-time.After(30 * time.Millisecond):
	}
	close(roster.release)
	pipeline.WaitRefresh()
	if groupCalls, memberCalls := roster.calls(); groupCalls != 0 || memberCalls != 1 {
		t.Fatalf("roster calls = groups:%d members:%d", groupCalls, memberCalls)
	}
	if len(capture.snapshot()) != 2 {
		t.Fatalf("roster failure erased events: %#v", capture.snapshot())
	}
	if _, found := service.FindGroupMember(42, 222); found {
		t.Fatal("leave did not remove the member before asynchronous refresh")
	}
	foundError := false
	for _, err := range pipelineErrors.snapshot() {
		if strings.Contains(err.Error(), "member network down") {
			foundError = true
		}
	}
	if !foundError {
		t.Fatalf("member refresh error was not reported: %v", pipelineErrors.snapshot())
	}
}

func TestUnknownGroupListFailureSkipsMembersWithoutErasingJoin(t *testing.T) {
	roster := &rosterStub{groupErr: errors.New("group list down")}
	pipeline, service, capture, _, pipelineErrors := newTestPipeline(t, Options{Roster: roster})
	join := &snowpush.GroupMemberJoin{
		Common:  snowpush.Common{Kind: "group_member_join", Time: 1, SelfUin: testSelfUIN},
		GroupId: 99, UserUin: 222, UserUid: "u_new",
	}
	if terminal := processEvents(t, pipeline, join); terminal.Outcome != "completed" {
		t.Fatalf("join terminal = %#v", terminal)
	}
	pipeline.WaitRefresh()
	if groupCalls, memberCalls := roster.calls(); groupCalls != 1 || memberCalls != 0 {
		t.Fatalf("unknown-group calls = groups:%d members:%d", groupCalls, memberCalls)
	}
	if len(capture.ofKind("group_member_join")) != 1 {
		t.Fatal("group-list failure erased the join")
	}
	if _, found := service.FindGroup(99); found {
		t.Fatal("failed group-list call fabricated a roster group")
	}
	foundError := false
	for _, err := range pipelineErrors.snapshot() {
		if strings.Contains(err.Error(), "group list down") {
			foundError = true
		}
	}
	if !foundError {
		t.Fatalf("group-list error was not reported: %v", pipelineErrors.snapshot())
	}
}
