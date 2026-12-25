package ext

import (
	"reflect"
	"testing"
)

func TestGroupAdminSettingMaskHelpersContracts(t *testing.T) {
	const current = uint32(0x8a510001)
	inviteCases := []struct {
		policy GroupMemberInvitePolicy
		want   GroupMemberInvitePolicy
	}{
		{MemberInviteDisabled, MemberInviteDisabled},
		{MemberInviteRequireApproval, MemberInviteRequireApproval},
		{MemberInviteNoApproval, MemberInviteNoApproval},
		{MemberInviteNoApprovalUnder100, MemberInviteNoApprovalUnder100},
	}
	for _, test := range inviteCases {
		t.Run(string(test.policy), func(t *testing.T) {
			merged, err := MergeMemberInvitePrivilegeFlag(current, test.policy)
			if err != nil {
				t.Fatal(err)
			}
			if merged&^MemberInvitePrivilegeMask != current&^MemberInvitePrivilegeMask {
				t.Errorf("unrelated privilege bits changed: current=%08x merged=%08x", current, merged)
			}
			if got := DecodeMemberInvitePolicy(merged); got != test.want {
				t.Errorf("round-trip policy = %q, want %q", got, test.want)
			}
		})
	}

	for _, test := range []struct {
		flag    uint32
		visible bool
	}{{0, false}, {1, true}, {GroupHistoryVisibilityMask, true}, {0x80000000, false}, {0x80000004, true}} {
		if got := DecodeGroupHistoryVisibility(test.flag); got != test.visible {
			t.Errorf("DecodeGroupHistoryVisibility(%08x) = %v, want %v", test.flag, got, test.visible)
		}
	}
	const historyBase = uint32(0x80000001)
	if got := MergeGroupHistoryVisibility(historyBase, true); got != historyBase|GroupHistoryVisibilityMask {
		t.Errorf("visible merge = %08x", got)
	}
	if got := MergeGroupHistoryVisibility(historyBase|GroupHistoryVisibilityMask, false); got != historyBase {
		t.Errorf("hidden merge = %08x", got)
	}

	permissions := []GroupMemberPermission{MemberUploadAlbum, MemberTemporarySession, MemberCreateGroup}
	for _, permission := range permissions {
		allowed, err := MergeGroupMemberPermission(current, permission, true)
		if err != nil {
			t.Fatal(err)
		}
		if allowed&GroupMemberPermissionMasks[permission] != 0 {
			t.Errorf("allow %s left inverted permission bit set: %08x", permission, allowed)
		}
		denied, err := MergeGroupMemberPermission(allowed, permission, false)
		if err != nil {
			t.Fatal(err)
		}
		if denied&GroupMemberPermissionMasks[permission] == 0 {
			t.Errorf("deny %s did not set inverted permission bit: %08x", permission, denied)
		}
	}
	if got, want := DecodeGroupMemberPermissions(0), (GroupMemberPermissions{AllowMemberUploadAlbum: true, AllowMemberTemporarySession: true, AllowMemberCreateGroup: true}); !reflect.DeepEqual(got, want) {
		t.Errorf("zero permissions = %#v, want %#v", got, want)
	}
	if got, want := DecodeGroupMemberPermissions(0x10001), (GroupMemberPermissions{AllowMemberCreateGroup: true}); !reflect.DeepEqual(got, want) {
		t.Errorf("masked permissions = %#v, want %#v", got, want)
	}
}
