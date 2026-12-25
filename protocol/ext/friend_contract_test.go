package ext

import (
	"context"
	"encoding/hex"
	"errors"
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func friendRemarkResponse(uid string, uin uint64, remark string) wire.Message {
	target := wire.Message{"targetUid": uid}
	if uin != 0 {
		target["targetUin"] = uin
	}
	return wire.Message{"result": wire.Message{"target": target, "remark": remark}}
}

func TestSetFriendRemarkRealServiceConfirmedRoundTrip(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsBaseOidbSetFriendRemarkResponseSchema, friendRemarkResponse("resolved-uid", 10001, "best-friend"))
	deps := contractDeps(sender)
	deps.ResolveUID = func(context.Context, uint64, *uint64) (string, error) { return "resolved-uid", nil }
	err := InvokeSetFriendRemark(context.Background(), deps, SetFriendRemarkParams{UserID: 10001, Remark: "best-friend"})
	if err != nil {
		t.Fatal(err)
	}
	checkContractCall(t, sender, proton.OidbActionsBaseOidbSetFriendRemarkSchema, "OidbSvcTrpcTcp.0x912e_0", 0x912e, 0, false, wire.Message{
		"change": wire.Message{"target": wire.Message{"targetUid": "resolved-uid"}, "remark": "best-friend"},
		"scene":  uint32(0),
	})
	if deps.Identity.(*testIdentity).friendNote != "best-friend" {
		t.Errorf("local remark = %q", deps.Identity.(*testIdentity).friendNote)
	}

	// Lock scene=0 independently of the generated schema.
	change := concatOracle(oracleMessage(1, oracleString(7, "resolved-uid")), oracleString(2, "best-friend"))
	body := concatOracle(oracleMessage(1, change), oracleVarint(2, 0))
	want := concatOracle(oracleVarint(1, 0x912e), oracleMessage(4, body))
	if hex.EncodeToString(sender.calls[0].body) != hex.EncodeToString(want) {
		t.Fatalf("request\n got %x\nwant %x", sender.calls[0].body, want)
	}
}

func TestSetFriendRemarkRealServiceRejectsUnconfirmedResults(t *testing.T) {
	tests := []struct {
		name string
		body wire.Message
		want string
	}{
		{"business error", wire.Message{"error": wire.Message{"code": int64(120), "message": "remark rejected"}}, "remark rejected"},
		{"missing result", wire.Message{}, "missing result"},
		{"wrong uid", friendRemarkResponse("another-uid", 0, "best-friend"), "target mismatch"},
		{"wrong uin", friendRemarkResponse("resolved-uid", 20002, "best-friend"), "expected UIN 10001, got 20002"},
		{"wrong remark", friendRemarkResponse("resolved-uid", 10001, "old-remark"), "does not match"},
		{"zero error object is malformed", wire.Message{"error": wire.Message{"code": int64(0), "message": "bad shape"}}, "no failure code"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			contractRespond(t, sender, proton.OidbActionsBaseOidbSetFriendRemarkResponseSchema, test.body)
			deps := contractDeps(sender)
			deps.ResolveUID = func(context.Context, uint64, *uint64) (string, error) { return "resolved-uid", nil }
			_, err := SetFriendRemark.Invoke(context.Background(), deps, SetFriendRemarkParams{UserID: 10001, Remark: "best-friend"})
			checkContractError(t, err, test.want)
			if deps.Identity.(*testIdentity).friendNote != "" {
				t.Error("unconfirmed response updated local identity")
			}
		})
	}
}

func TestSetFriendRemarkRealServiceParsesRawResult(t *testing.T) {
	sender := successfulSender()
	built, err := SetFriendRemark.Build(context.Background(), NewContext(sender), SetFriendRemarkParams{TargetUID: "u", Remark: "note"})
	if err != nil {
		t.Fatal(err)
	}
	if built.WireName != "OidbSvcTrpcTcp.0x912e_0" || built.Command != 0x912e || built.SubCommand != 0 {
		t.Errorf("built request = %#v", built)
	}
	builtEnvelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbSetFriendRemarkSchema, built.Bytes)
	if err != nil || String(Message(Message(builtEnvelope.Body, "change"), "target"), "targetUid") != "u" {
		t.Errorf("built envelope = %#v, err=%v", builtEnvelope, err)
	}
	payload := contractResponse(t, proton.OidbActionsBaseOidbSetFriendRemarkResponseSchema, friendRemarkResponse("u", 42, "note"))
	got, err := SetFriendRemark.Parse(context.Background(), NewContext(sender), payload)
	if err != nil {
		t.Fatal(err)
	}
	if got != (FriendRemarkResult{TargetUID: "u", TargetUIN: 42, Remark: "note"}) {
		t.Errorf("raw result = %#v", got)
	}
}

func TestClearAndDeleteFriendRealServices(t *testing.T) {
	t.Run("clear remark", func(t *testing.T) {
		sender := successfulSender()
		deps := contractDeps(sender)
		deps.ResolveUID = func(context.Context, uint64, *uint64) (string, error) { return "resolved-uid", nil }
		invokeContract(t, ClearFriendRemark, deps, ClearFriendRemarkParams{UserID: 10001})
		checkContractCall(t, sender, proton.OidbActionsBaseOidbClearFriendRemarkSchema, "OidbSvcTrpcTcp.0x912f_0", 0x912f, 0, false, wire.Message{
			"target": wire.Message{"targetUid": "resolved-uid"},
		})
	})

	for _, block := range []bool{false, true} {
		t.Run(map[bool]string{false: "delete without block", true: "delete with block"}[block], func(t *testing.T) {
			sender := successfulSender()
			deps := contractDeps(sender)
			deps.ResolveUID = func(context.Context, uint64, *uint64) (string, error) { return "resolved-uid", nil }
			invokeContract(t, DeleteFriend, deps, DeleteFriendParams{UserID: 10001, Block: block})
			checkContractCall(t, sender, proton.OidbActionsBaseOidbDeleteFriendSchema, "OidbSvcTrpcTcp.0x126b_0", 0x126b, 0, false, wire.Message{
				"field1": wire.Message{
					"targetUid": "resolved-uid",
					"field2":    wire.Message{"field1": uint32(130), "field2": uint32(109), "field3": wire.Message{"field1": uint32(8), "field2": uint32(8), "field3": uint32(50)}},
					"block":     block, "field4": true,
				},
			})
		})
	}
}

func TestHandleFriendRequestRealServiceUIDFlagAndDecision(t *testing.T) {
	tests := []struct {
		name       string
		flag       string
		approve    bool
		wantUID    string
		wantAccept uint32
		resolve    bool
	}{
		{"numeric flag resolved and approved", "10001", true, "resolved-from-uin", 3, true},
		{"opaque flag passed and rejected", "flag-abc", false, "flag-abc", 5, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			deps := contractDeps(sender)
			resolved := 0
			deps.ResolveUID = func(_ context.Context, uin uint64, _ *uint64) (string, error) {
				resolved++
				if uin != 10001 {
					t.Errorf("resolved uin = %d", uin)
				}
				return "resolved-from-uin", nil
			}
			invokeContract(t, HandleFriendRequest, deps, HandleFriendRequestParams{UIDOrFlag: test.flag, Approve: test.approve})
			checkContractCall(t, sender, proton.OidbActionsBaseOidbFriendRequestActionSchema, "OidbSvcTrpcTcp.0xb5d_44", 0xb5d, 44, false, wire.Message{
				"accept": test.wantAccept, "targetUid": test.wantUID,
			})
			if (resolved == 1) != test.resolve {
				t.Errorf("resolver calls = %d, want resolution %v", resolved, test.resolve)
			}
		})
	}
}

func TestDoubtBuddyFlowsRealServices(t *testing.T) {
	t.Run("get request and full string response", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsDoubtBuddyOidbDoubtGetRespSchema, wire.Message{
			"status": uint32(1),
			"body": wire.Message{"list": []wire.Message{{
				"uid": "u_alice", "nick": "Alice", "source": "可能认识", "reason": "caution", "msg": "hi", "groupCode": uint64(700000000), "reqTime": uint64(1700000000),
			}}},
		})
		got := invokeContract(t, GetDoubtBuddyReq, NewContext(sender), GetDoubtBuddyReqParams{Count: 50, Cookie: "next"})
		want := []DoubtBuddyRequest{{UID: "u_alice", Nick: "Alice", Source: "可能认识", Reason: "caution", Msg: "hi", GroupCode: "700000000", ReqTime: 1700000000}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("requests = %#v, want %#v", got, want)
		}
		checkContractCall(t, sender, proton.OidbActionsDoubtBuddyOidbDoubtGetReqSchema, "OidbSvcTrpcTcp.0xd69_0", 0xd69, 0, true, wire.Message{
			"field1": uint32(1), "inner": wire.Message{"num": uint32(50), "uk": "next"},
		})
	})

	t.Run("approve keeps self and applicant separate", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, ApproveDoubtBuddyReq, contractDeps(sender), ApproveDoubtBuddyReqParams{UID: "u_applicant"})
		checkContractCall(t, sender, proton.OidbActionsDoubtBuddyOidbDoubtApprovalReqSchema, "OidbSvcTrpcTcp.0xd72_0", 0xd72, 0, false, wire.Message{
			"selfUid": "u_self", "targetUid": "u_applicant", "field3": uint32(0), "field4": "",
		})
	})

	t.Run("approve resolves uncached self", func(t *testing.T) {
		sender := successfulSender()
		deps := contractDeps(sender)
		deps.Identity.(*testIdentity).selfUID = ""
		invokeContract(t, ApproveDoubtBuddyReq, deps, ApproveDoubtBuddyReqParams{UID: "u_applicant"})
		checkContractCall(t, sender, proton.OidbActionsDoubtBuddyOidbDoubtApprovalReqSchema, "OidbSvcTrpcTcp.0xd72_0", 0xd72, 0, false, wire.Message{
			"selfUid": "u_10001", "targetUid": "u_applicant", "field3": uint32(0), "field4": "",
		})
	})

	for _, uid := range []string{"", " "} {
		t.Run("approve rejects absent applicant", func(t *testing.T) {
			sender := successfulSender()
			_, err := ApproveDoubtBuddyReq.Invoke(context.Background(), contractDeps(sender), ApproveDoubtBuddyReqParams{UID: uid})
			checkContractError(t, err, "applicant uid is unavailable")
			if len(sender.calls) != 0 {
				t.Fatal("invalid approval sent a packet")
			}
		})
	}

	t.Run("approve propagates server refusal", func(t *testing.T) {
		sender := &fakeSender{result: SendPacketResult{Success: false, GotResponse: true, ErrorCode: 1201, ErrorMessage: "request rejected"}}
		_, err := ApproveDoubtBuddyReq.Invoke(context.Background(), contractDeps(sender), ApproveDoubtBuddyReqParams{UID: "u_applicant"})
		var oidbErr *OidbError
		if !errors.As(err, &oidbErr) || oidbErr.Code != 1201 || oidbErr.ServerMsg != "request rejected" {
			t.Errorf("error = %#v", err)
		}
	})

	t.Run("reject uses delete discriminator", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, RejectDoubtBuddyReq, NewContext(sender), RejectDoubtBuddyReqParams{UID: "u_abc"})
		checkContractCall(t, sender, proton.OidbActionsDoubtBuddyOidbDoubtDelReqSchema, "OidbSvcTrpcTcp.0xd69_0", 0xd69, 0, true, wire.Message{
			"field1": uint32(3), "inner": wire.Message{"uid": "u_abc"},
		})
	})
}
