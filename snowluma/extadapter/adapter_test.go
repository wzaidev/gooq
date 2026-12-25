package extadapter

import (
	"context"
	"math"
	"testing"

	"github.com/wzaidev/gooq/protocol/ext"
	"github.com/wzaidev/gooq/snowluma/identity"
)

func TestAdapterBindsProductionContextAndIdentitySurface(t *testing.T) {
	service := identity.NewMemory("10001")
	if err := service.RememberUserProfile(identity.Profile{UID: "u_self", UIN: 10001}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberRequestIdentity(identity.Observation{UID: "u_friend", UIN: 22222}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberFriends([]identity.Friend{{UID: "u_friend", UIN: 22222, Remark: "old"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberGroups([]identity.Group{{GroupID: 99, Remark: "old"}}); err != nil {
		t.Fatal(err)
	}
	runtime := ext.NewContext(nil)
	adapter, err := New(service, runtime)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Identity != adapter || runtime.ResolveUID == nil {
		t.Fatal("extension context was not bound")
	}
	if adapter.UIN() != 10001 || adapter.SelfUID() != "u_self" {
		t.Fatalf("unexpected self identity: uin=%d uid=%q", adapter.UIN(), adapter.SelfUID())
	}
	if uin, ok := adapter.FindUINByUID("u_friend"); !ok || uin != 22222 {
		t.Fatalf("adapter lookup = %d, %v", uin, ok)
	}
	uid, err := runtime.ResolveUserUID(context.Background(), 22222)
	if err != nil || uid != "u_friend" {
		t.Fatalf("bound ResolveUID = %q, %v", uid, err)
	}
	if err := adapter.UpdateFriendRemark("u_friend", 22222, "new"); err != nil {
		t.Fatal(err)
	}
	friend, _ := service.FindFriend(22222)
	if friend.Remark != "new" {
		t.Fatalf("friend remark = %q", friend.Remark)
	}
	updated, err := adapter.UpdateGroupRemark(99, "new-group")
	if err != nil || !updated {
		t.Fatalf("group remark = %v, %v", updated, err)
	}
	group, _ := service.FindGroup(99)
	if group.Remark != "new-group" {
		t.Fatalf("group remark = %q", group.Remark)
	}
}

func TestAdapterInboundMissStaysGracefulWithoutSender(t *testing.T) {
	service := identity.NewMemory("10001")
	adapter, err := New(service, ext.NewContext(nil))
	if err != nil {
		t.Fatal(err)
	}
	uin, found, err := adapter.ResolveUIN(context.Background(), "u_unresolved")
	if err != nil || found || uin != 0 {
		t.Fatalf("unresolved inbound = %d, %v, %v", uin, found, err)
	}
	if _, err := adapter.FetchProfile(context.Background(), math.MaxUint32+1); err == nil {
		t.Fatal("oversized UIN reached the uint32 profile wire field")
	}
}
