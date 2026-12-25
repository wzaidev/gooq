package ext

import (
	"context"
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestGroupAdminMemberMutationsRealServices(t *testing.T) {
	t.Run("mute member including zero duration", func(t *testing.T) {
		sender := successfulSender()
		deps := contractDeps(sender)
		var hinted *uint64
		deps.ResolveUID = func(_ context.Context, uin uint64, group *uint64) (string, error) {
			hinted = group
			return "resolved-uid", nil
		}
		invokeContract(t, MuteMember, deps, MuteMemberParams{GroupID: 12345, UserID: 67890, Duration: 0})
		checkContractCall(t, sender, proton.OidbActionsBaseOidbMuteMemberSchema, "OidbSvcTrpcTcp.0x1253_1", 0x1253, 1, false, wire.Message{
			"groupUin": uint32(12345), "type": uint32(1), "body": wire.Message{"targetUid": "resolved-uid"},
		})
		if hinted == nil || *hinted != 12345 {
			t.Errorf("group hint = %#v", hinted)
		}
	})

	t.Run("kick member and per-member result", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsBaseOidbKickMemberResponseSchema, wire.Message{
			"groupUin": uint32(12345), "results": []wire.Message{{"result": uint32(0), "uid": "u_abcdefghijklmnopqrstuv"}},
		})
		deps := contractDeps(sender)
		deps.ResolveUID = func(context.Context, uint64, *uint64) (string, error) { return "resolved-uid", nil }
		invokeContract(t, KickMember, deps, KickMemberParams{GroupID: 12345, UserID: 67890, Reject: true, Reason: "bye"})
		checkContractCall(t, sender, proton.OidbActionsBaseOidbKickMemberSchema, "OidbSvcTrpcTcp.0x8a0_1", 0x8a0, 1, false, wire.Message{
			"groupUin": uint32(12345), "targetUid": "resolved-uid", "rejectAddRequest": true, "reason": "bye",
		})
	})

	t.Run("kick member rejects numeric result not uid", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsBaseOidbKickMemberResponseSchema, wire.Message{
			"results": []wire.Message{{"result": uint32(7), "uid": "u_abcdefghijklmnopqrstuv"}},
		})
		_, err := KickMember.Invoke(context.Background(), contractDeps(sender), KickMemberParams{GroupID: 12345, UserID: 67890})
		checkContractError(t, err, "kick member failed: result=7")
	})

	t.Run("kick members preserves order and checks every result", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsBaseOidbKickMemberResponseSchema, wire.Message{
			"results": []wire.Message{{"result": uint32(0), "uid": "uid-a"}, {"result": uint32(0), "uid": "uid-b"}},
		})
		invokeContract(t, KickMembers, contractDeps(sender), KickMembersParams{GroupID: 12345, UserIDs: []uint64{11, 22}, Reject: true})
		checkContractCall(t, sender, proton.OidbActionsBaseOidb0x8a0ReqSchema, "OidbSvcTrpcTcp.0x8a0_1", 0x8a0, 1, false, wire.Message{
			"groupId": uint64(12345), "targetUids": []string{"u_11", "u_22"}, "rejectAddRequest": uint32(1),
		})
	})

	t.Run("kick members failure", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsBaseOidbKickMemberResponseSchema, wire.Message{
			"results": []wire.Message{{"result": uint32(0)}, {"result": uint32(7)}},
		})
		_, err := KickMembers.Invoke(context.Background(), contractDeps(sender), KickMembersParams{GroupID: 12345, UserIDs: []uint64{11, 22}})
		checkContractError(t, err, "kick members failed: result=7")
	})
}

func TestGroupAdminSimpleMutationsRealServices(t *testing.T) {
	t.Run("leave group", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, LeaveGroup, NewContext(sender), LeaveGroupParams{GroupID: 12345})
		checkContractCall(t, sender, proton.OidbActionsBaseOidbLeaveGroupSchema, "OidbSvcTrpcTcp.0x1097_1", 0x1097, 1, false, wire.Message{"groupUin": uint32(12345)})
	})

	t.Run("set administrator false is not lost", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, SetAdmin, contractDeps(sender), SetAdminParams{GroupID: 12345, UserID: 67890, Enable: false})
		envelope := checkContractCall(t, sender, proton.OidbActionsBaseOidbSetAdminSchema, "OidbSvcTrpcTcp.0x1096_1", 0x1096, 1, false, wire.Message{
			"groupUin": uint32(12345), "uid": "u_67890",
		})
		if Bool(envelope.Body, "isAdmin") {
			t.Error("false administrator flag decoded as true")
		}
	})

	t.Run("set member card preserves explicit empty", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, SetMemberCard, contractDeps(sender), SetMemberCardParams{GroupID: 12345, UserID: 67890, Card: ""})
		checkContractCall(t, sender, proton.OidbActionsBaseOidbRenameMemberSchema, "OidbSvcTrpcTcp.0x8fc_3", 0x8fc, 3, false, wire.Message{
			"groupUin": uint32(12345), "body": wire.Message{"targetUid": "u_67890", "targetName": ""},
		})
	})

	t.Run("set group name", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, SetGroupName, NewContext(sender), SetGroupNameParams{GroupID: 12345, Name: "new-name"})
		checkContractCall(t, sender, proton.OidbActionsBaseOidbRenameGroupSchema, "OidbSvcTrpcTcp.0x89a_15", 0x89a, 15, false, wire.Message{
			"groupUin": uint32(12345), "body": wire.Message{"targetName": "new-name"},
		})
	})

	t.Run("set group remark updates local identity after ack", func(t *testing.T) {
		sender := successfulSender()
		deps := contractDeps(sender)
		invokeContract(t, SetGroupRemark, deps, SetGroupRemarkParams{GroupID: 12345, Remark: "group-note"})
		checkContractCall(t, sender, proton.OidbActionsBaseOidb0xf16ReqSchema, "OidbSvcTrpcTcp.0xf16_1", 0xf16, 1, false, wire.Message{
			"inner": wire.Message{"groupId": uint64(12345), "remark": "group-note"},
		})
		identity := deps.Identity.(*testIdentity)
		if identity.groupNote != "group-note" {
			t.Errorf("local group remark = %q", identity.groupNote)
		}
	})

	t.Run("set special title includes negative expiry and empty strings", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, SetSpecialTitle, contractDeps(sender), SetSpecialTitleParams{GroupID: 12345, UserID: 67890, Title: ""})
		checkContractCall(t, sender, proton.OidbActionsBaseOidbSpecialTitleSchema, "OidbSvcTrpcTcp.0x8fc_2", 0x8fc, 2, false, wire.Message{
			"groupUin": uint32(12345),
			"body":     wire.Message{"targetUid": "u_67890", "specialTitle": "", "expireTime": int32(-1), "uinName": ""},
		})
	})
}

type contractMissingGroupIdentity struct{ *testIdentity }

func (i *contractMissingGroupIdentity) UpdateGroupRemark(_ uint64, _ string) (bool, error) {
	return false, nil
}

func TestSetGroupRemarkRealServiceReportsMissingLocalTarget(t *testing.T) {
	sender := successfulSender()
	deps := contractDeps(sender)
	deps.Identity = &contractMissingGroupIdentity{testIdentity: &testIdentity{}}
	warnings := 0
	deps.OnLocalWarning = func(operation string) {
		warnings++
		if operation != "local group roster did not contain server-confirmed remark target" {
			t.Errorf("warning = %q", operation)
		}
	}
	invokeContract(t, SetGroupRemark, deps, SetGroupRemarkParams{GroupID: 12345, Remark: "note"})
	if warnings != 1 {
		t.Errorf("warnings = %d, want 1", warnings)
	}
}

func TestSetAddOptionRealServiceQuestionModes(t *testing.T) {
	t.Run("ordinary option has no question fields", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, SetAddOption, NewContext(sender), SetAddOptionParams{GroupID: 12345, AddType: 2})
		checkContractCall(t, sender, proton.OidbActionsBaseOidb0x89a0AddOptionSchema, "OidbSvcTrpcTcp.0x89a_0", 0x89a, 0, false, wire.Message{
			"groupUin": uint64(12345), "settings": wire.Message{"addType": uint32(2)},
		})
	})

	for _, test := range []struct {
		name     string
		addType  uint32
		question string
		answer   *string
		want     wire.Message
	}{
		{"question and answer", 4, "q", Ptr("a"), wire.Message{"addType": uint32(4), "groupQuestion": "q", "groupAnswer": "a"}},
		{"question only clears answer", 5, "why", Ptr("ignored"), wire.Message{"addType": uint32(5), "groupQuestion": "why", "groupAnswer": ""}},
		{"legacy 55 maps to 5", 55, "q", nil, wire.Message{"addType": uint32(5), "groupQuestion": "q", "groupAnswer": ""}},
		{"explicit empty strings retained", 4, "", Ptr(""), wire.Message{"addType": uint32(4), "groupQuestion": "", "groupAnswer": ""}},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			invokeContract(t, SetAddOption, NewContext(sender), SetAddOptionParams{GroupID: 12345, AddType: test.addType, GroupQuestion: Ptr(test.question), GroupAnswer: test.answer})
			checkContractCall(t, sender, proton.OidbActionsBaseOidb0x89a0AddOptionSchema, "OidbSvcTrpcTcp.0x89a_0", 0x89a, 0, false, wire.Message{
				"groupUin": uint64(12345), "settings": test.want,
			})
		})
	}
}

func TestSetAddRequestRealServiceWireVariants(t *testing.T) {
	tests := []struct {
		name    string
		params  SetAddRequestParams
		sub     int32
		accept  uint32
		message string
		extra   []byte
	}{
		{"approve ordinary", SetAddRequestParams{GroupID: 12345, Sequence: 5, EventType: 1, Approve: true, Reason: "ok"}, 1, 1, "ok", nil},
		{"reject filtered", SetAddRequestParams{GroupID: 12345, Sequence: 5, EventType: 1, Reason: "no", Filtered: true}, 2, 2, "no", nil},
		{"empty reason is a space", SetAddRequestParams{GroupID: 1, Sequence: 1, EventType: 1, Approve: true}, 1, 1, " ", nil},
		{"transaction bytes", SetAddRequestParams{GroupID: 1, Sequence: 1, EventType: 1, Approve: true, Reason: "ok", OperateTransInfo: []byte{1, 2, 3}}, 1, 1, "ok", []byte{1, 2, 3}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			invokeContract(t, SetAddRequest, NewContext(sender), test.params)
			body := wire.Message{"sequence": test.params.Sequence, "eventType": test.params.EventType, "groupUin": test.params.GroupID, "message": test.message}
			if test.extra != nil {
				body["operateTransInfo"] = test.extra
			}
			checkContractCall(t, sender, proton.OidbActionsBaseOidbGroupRequestActionSchema, OidbWireName(0x10c8, test.sub), 0x10c8, test.sub, true, wire.Message{
				"accept": test.accept, "body": body,
			})
		})
	}
}

func TestGroupAdminPrivilegeSettingsRealServices(t *testing.T) {
	t.Run("search preserves both explicit zeros", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, SetSearch, NewContext(sender), SetSearchParams{GroupID: 12345, NoFingerOpen: Ptr(uint32(0)), NoCodeFingerOpen: Ptr(uint32(0))})
		checkContractCall(t, sender, proton.OidbActionsBaseOidb0x89a0SearchSchema, "OidbSvcTrpcTcp.0x89a_0", 0x89a, 0, false, wire.Message{
			"groupUin": uint64(12345), "settings": wire.Message{"noFingerOpen": uint32(0), "noCodeFingerOpen": uint32(0)},
		})
	})

	t.Run("member invite policy merges only its mask", func(t *testing.T) {
		sender := successfulSender()
		current := uint32(0x82100001)
		invokeContract(t, SetMemberInvitePolicy, NewContext(sender), SetMemberInvitePolicyParams{GroupID: 12345, CurrentPrivilegeFlag: current, Policy: MemberInviteDisabled})
		checkContractCall(t, sender, proton.OidbActionsBaseOidb0x89a0InvitePolicySchema, "OidbSvcTrpcTcp.0x89a_0", 0x89a, 0, false, wire.Message{
			"groupUin": uint64(12345), "settings": wire.Message{"appPrivilegeFlag": uint32(0x84000001), "appPrivilegeMask": MemberInvitePrivilegeMask, "allowMemberInvite": uint32(0)},
		})
	})

	t.Run("unknown invite policy does not send", func(t *testing.T) {
		sender := successfulSender()
		_, err := SetMemberInvitePolicy.Invoke(context.Background(), NewContext(sender), SetMemberInvitePolicyParams{GroupID: 1, Policy: "invalid"})
		checkContractError(t, err, "unknown group member invite policy")
		if len(sender.calls) != 0 {
			t.Fatal("invalid policy sent a packet")
		}
	})

	for _, visible := range []bool{false, true} {
		t.Run("history visibility "+map[bool]string{false: "hidden", true: "visible"}[visible], func(t *testing.T) {
			sender := successfulSender()
			invokeContract(t, SetNewMemberHistoryVisibility, NewContext(sender), SetNewMemberHistoryVisibilityParams{GroupID: 12345, Visible: visible})
			value := uint32(0)
			if visible {
				value = GroupHistoryVisibilityMask
			}
			checkContractCall(t, sender, proton.OidbActionsBaseOidb0x89a0HistoryVisibilitySchema, "OidbSvcTrpcTcp.0x89a_0", 0x89a, 0, false, wire.Message{
				"groupUin": uint64(12345), "settings": wire.Message{"groupFlagExt4Mask": GroupHistoryVisibilityMask, "groupFlagExt4": value},
			})
		})
	}

	t.Run("member permission uses inverted allow bits", func(t *testing.T) {
		sender := successfulSender()
		current := uint32(0x82000001)
		invokeContract(t, SetMemberPermission, NewContext(sender), SetMemberPermissionParams{GroupID: 12345, CurrentPrivilegeFlag: current, Permission: MemberTemporarySession, Allow: false})
		checkContractCall(t, sender, proton.OidbActionsBaseOidb0x89a0MemberPermissionSchema, "OidbSvcTrpcTcp.0x89a_0", 0x89a, 0, false, wire.Message{
			"groupUin": uint64(12345), "settings": wire.Message{"appPrivilegeFlag": uint32(0x82010001), "appPrivilegeMask": GroupMemberPermissionMasks[MemberTemporarySession]},
		})
	})

	t.Run("unknown member permission does not send", func(t *testing.T) {
		sender := successfulSender()
		_, err := SetMemberPermission.Invoke(context.Background(), NewContext(sender), SetMemberPermissionParams{GroupID: 1, Permission: "invalid"})
		checkContractError(t, err, "unknown group member permission")
		if len(sender.calls) != 0 {
			t.Fatal("invalid permission sent a packet")
		}
	})
}

func TestGroupExtInfoRealServices(t *testing.T) {
	t.Run("modify is a no-op without options", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, ModifyGroupExtInfo, NewContext(sender), ModifyGroupExtInfoParams{GroupID: 12345})
		if len(sender.calls) != 0 {
			t.Fatal("empty modification sent a packet")
		}
	})

	t.Run("modify emits both explicit zero options", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsGroupExtOidbModifyGroupExtRespSchema, wire.Message{"groupCode": uint32(12345), "result": int64(0)})
		invokeContract(t, ModifyGroupExtInfo, NewContext(sender), ModifyGroupExtInfoParams{GroupID: 12345, RobotMemberSwitch: Ptr(uint32(0)), RobotMemberExamine: Ptr(uint32(0))})
		checkContractCall(t, sender, proton.OidbActionsGroupExtOidbModifyGroupExtReqSchema, "OidbSvcTrpcTcp.0xf00_3", 0xf00, 3, true, wire.Message{
			"groupCode": uint32(12345), "info": wire.Message{"groupCode": uint32(12345), "ext": wire.Message{"inviteRobotMemberSwitch": uint32(0), "inviteRobotMemberExamine": uint32(0)}},
		})
	})

	t.Run("modify surfaces business result", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsGroupExtOidbModifyGroupExtRespSchema, wire.Message{"result": int64(5)})
		_, err := ModifyGroupExtInfo.Invoke(context.Background(), NewContext(sender), ModifyGroupExtInfoParams{GroupID: 1, RobotMemberSwitch: Ptr(uint32(1))})
		checkContractError(t, err, "modifyGroupExtInfo failed: result=5")
	})

	t.Run("fetch request and conversion", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsGroupExtOidbGetGroupExtRespSchema, wire.Message{
			"items": []wire.Message{{"groupCode": uint64(12345), "ext": wire.Message{"inviteRobotMemberSwitch": uint32(1), "inviteRobotMemberExamine": uint32(2)}}},
		})
		got := invokeContract(t, FetchGroupExtInfo, NewContext(sender), GetGroupExtInfoParams{GroupID: 12345})
		if got != (GroupExtRobotOption{RobotMemberSwitch: 1, RobotMemberExamine: 2}) {
			t.Errorf("options = %#v", got)
		}
		checkContractCall(t, sender, proton.OidbActionsGroupExtOidbGetGroupExtReqSchema, "OidbSvcTrpcTcp.0xef0_1", 0xef0, 1, true, wire.Message{
			"groupCodes": []uint64{12345}, "filter": wire.Message{"inviteRobotMemberSwitch": uint32(1), "inviteRobotMemberExamine": uint32(1)},
		})
	})

	for _, test := range []struct {
		name string
		body wire.Message
		want string
	}{
		{"empty items", wire.Message{}, "unable to read group robot-add option"},
		{"failed item", wire.Message{"items": []wire.Message{{"resultCode": uint32(5)}}}, "result=5"},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			contractRespond(t, sender, proton.OidbActionsGroupExtOidbGetGroupExtRespSchema, test.body)
			_, err := FetchGroupExtInfo.Invoke(context.Background(), NewContext(sender), GetGroupExtInfoParams{GroupID: 12345})
			checkContractError(t, err, test.want)
		})
	}
}

func TestGetAtAllRemainRealService(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsBaseOidb0x8a7RespSchema, wire.Message{"canAtAll": true, "groupRemain": uint32(12), "uinRemain": uint32(5)})
	got := invokeContract(t, GetAtAllRemain, contractDeps(sender), GetAtAllRemainParams{GroupID: 12345})
	want := AtAllRemain{CanAtAll: true, RemainAtAllCountForGroup: 12, RemainAtAllCountForUIN: 5}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("remain = %#v, want %#v", got, want)
	}
	checkContractCall(t, sender, proton.OidbActionsBaseOidb0x8a7ReqSchema, "OidbSvcTrpcTcp.0x8a7_0", 0x8a7, 0, false, wire.Message{
		"basic1": uint32(1), "basic2": uint32(2), "basic3": uint32(1), "uin": uint64(10001), "groupId": uint64(12345),
	})
}
