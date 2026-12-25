package pipeline

import (
	"testing"

	"github.com/wzaidev/gooq/protocol/snowpush"
	"github.com/wzaidev/gooq/snowluma/identity"
)

func TestIdentityEffectsAdminRemarkAndActorObservations(t *testing.T) {
	pipeline, service, capture, _, _ := newTestPipeline(t, Options{})
	if err := service.RememberGroups([]identity.Group{{GroupID: 42, GroupName: "group"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberGroupMembers(42, []identity.GroupMember{
		{UID: "u_member", UIN: 222, Role: "member"},
		{UID: "u_owner", UIN: 333, Role: "owner"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberFriends([]identity.Friend{{UID: "u_friend", UIN: 444, Nickname: "Friend", Remark: "old"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberUserProfile(identity.Profile{UID: "u_friend", UIN: 444, Remark: "old"}); err != nil {
		t.Fatal(err)
	}

	admin := &snowpush.GroupAdmin{
		Common:  snowpush.Common{Kind: "group_admin", Time: 1, SelfUin: testSelfUIN},
		GroupId: 42, UserUin: 222, Set: true,
	}
	owner := &snowpush.GroupAdmin{
		Common:  snowpush.Common{Kind: "group_admin", Time: 1, SelfUin: testSelfUIN},
		GroupId: 42, UserUin: 333, Set: false,
	}
	remark := &snowpush.FriendRemarkChanged{
		Common:  snowpush.Common{Kind: "friend_remark_changed", Time: 1, SelfUin: testSelfUIN},
		UserUid: "u_friend", UserUin: 444, Remark: "server remark",
	}
	friend := &snowpush.FriendMessage{
		Common:    snowpush.Common{Kind: "friend_message", Time: 1, SelfUin: testSelfUIN},
		SenderUid: "u_exact_peer", SenderUin: 555,
	}
	processEvents(t, pipeline, admin, owner, remark, friend)

	member, _ := service.FindGroupMember(42, 222)
	if member.Role != "admin" {
		t.Fatalf("member role = %q", member.Role)
	}
	ownerMember, _ := service.FindGroupMember(42, 333)
	if ownerMember.Role != "owner" {
		t.Fatalf("owner was downgraded: %#v", ownerMember)
	}
	friendRecord, _ := service.FindFriend(444)
	if friendRecord.Remark != "server remark" {
		t.Fatalf("friend remark = %q", friendRecord.Remark)
	}
	if uin, found := service.FindUINByUID("u_exact_peer"); !found || uin != 555 {
		t.Fatalf("friend-message identity = %d, %v", uin, found)
	}
	if len(capture.snapshot()) != 4 {
		t.Fatalf("side effects prevented events: %#v", capture.snapshot())
	}
}
