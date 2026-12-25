package ext

import (
	"context"
	"errors"
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestFetchDownloadRkeysRealServiceScopesRawResponseAndFailure(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsMediaNTV2RichMediaRespSchema, wire.Message{
		"respHead": wire.Message{"retCode": uint32(0)},
		"downloadRkey": wire.Message{"rkeys": []wire.Message{
			{"rkey": "private-key", "rkeyTtlSec": uint64(3600), "storeId": uint32(1), "rkeyCreateTime": uint32(1700000000), "type": uint32(10)},
			{"rkey": "group-key", "rkeyTtlSec": uint64(7200), "type": uint32(20)},
		}},
	})
	got := invokeContract(t, FetchDownloadRkeys, NewContext(sender), NoInput{})
	rkeys := Messages(Message(got, "downloadRkey"), "rkeys")
	if len(rkeys) != 2 || String(rkeys[0], "rkey") != "private-key" || Uint64(rkeys[0], "rkeyTtlSec") != 3600 || Uint32(rkeys[0], "storeId") != 1 || Uint32(rkeys[0], "rkeyCreateTime") != 1700000000 || Uint32(rkeys[0], "type") != 10 || String(rkeys[1], "rkey") != "group-key" || Uint32(rkeys[1], "type") != 20 {
		t.Errorf("rkeys = %#v", got)
	}
	checkContractCall(t, sender, proton.OidbActionsMediaNTV2RichMediaReqSchema, "OidbSvcTrpcTcp.0x9067_202", 0x9067, 202, true, wire.Message{
		"reqHead": wire.Message{
			"common": wire.Message{"requestId": uint32(1), "command": uint32(202)},
			"scene":  wire.Message{"requestType": uint32(2), "businessType": uint32(1)},
			"client": wire.Message{"agentType": uint32(2)},
		},
		"downloadRkey": wire.Message{"types": []uint32{10, 20, 2}},
	})

	failed := successfulSender()
	contractRespond(t, failed, proton.OidbActionsMediaNTV2RichMediaRespSchema, wire.Message{"respHead": wire.Message{"retCode": uint32(42), "message": "bad"}})
	_, err := FetchDownloadRkeys.Invoke(context.Background(), NewContext(failed), NoInput{})
	checkContractError(t, err, "bad")
}

func TestGetGroupShareLinkRealServiceURLsOptionalFlagsAndErrors(t *testing.T) {
	for _, test := range []struct {
		name       string
		short      bool
		additional string
		url        string
	}{
		{"short link", true, "", "https://qm.qq.com/q/example"},
		{"long link with additional parameter", false, "source=群二维码&test=1", "https://qm.qq.com/cgi-bin/qm/qr?k=example&jump_from=webapi"},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			contractRespond(t, sender, proton.OidbActionsGroupShareLinkOidbGroupShareLinkResponseSchema, wire.Message{"group": wire.Message{"url": test.url}})
			got := invokeContract(t, GetGroupShareLink, NewContext(sender), GetGroupShareLinkParams{GroupID: 12345, NeedShortURL: test.short, SrcID: 73, AdditionalParam: test.additional})
			if got != test.url {
				t.Errorf("url = %q", got)
			}
			checkContractCall(t, sender, proton.OidbActionsGroupShareLinkOidbGroupShareLinkRequestSchema, "OidbSvcTrpcTcp.0x9060_3", 0x9060, 3, true, wire.Message{
				"type": uint64(2), "group": wire.Message{"groupCode": uint64(12345), "additionalParam": test.additional, "needShortUrl": test.short},
			})
		})
	}

	for _, body := range []wire.Message{{}, {"group": wire.Message{}}, {"group": wire.Message{"url": ""}}, {"group": wire.Message{"url": "   "}}} {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsGroupShareLinkOidbGroupShareLinkResponseSchema, body)
		_, err := GetGroupShareLink.Invoke(context.Background(), NewContext(sender), GetGroupShareLinkParams{GroupID: 12345})
		checkContractError(t, err, "group share link response did not include a URL")
	}

	t.Run("outer server error is not hidden by url", func(t *testing.T) {
		sender := successfulSender()
		payload, err := EncodeOidbEnvelope(proton.OidbActionsGroupShareLinkOidbGroupShareLinkResponseSchema, OidbEnvelope{
			ErrorCode: 403, ErrorMsg: "permission denied", Body: wire.Message{"group": wire.Message{"url": "https://qm.qq.com/q/example"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		sender.result.ResponseData = payload
		_, err = GetGroupShareLink.Invoke(context.Background(), NewContext(sender), GetGroupShareLinkParams{GroupID: 12345})
		var oidbErr *OidbError
		if !errors.As(err, &oidbErr) || oidbErr.Code != 403 || oidbErr.ServerMsg != "permission denied" {
			t.Errorf("error = %#v", err)
		}
	})
}

func TestRecommendArkRealServices(t *testing.T) {
	t.Run("group", func(t *testing.T) {
		sender := successfulSender()
		const ark = `{"app":"com.tencent.structmsg"}`
		contractRespond(t, sender, proton.OidbActionsContactArkOidbGroupRecommendArkRespSchema, wire.Message{"errCode": uint32(0), "arkJson": ark})
		got := invokeContract(t, GetGroupRecommendArk, NewContext(sender), GetGroupRecommendArkParams{GroupID: 12345})
		if got != ark {
			t.Errorf("ark = %q", got)
		}
		checkContractCall(t, sender, proton.OidbActionsContactArkOidbGroupRecommendArkReqSchema, "OidbSvcTrpcTcp.0x8b7_5", 0x8b7, 5, true, wire.Message{
			"reqType": uint32(1), "groupCode": uint32(12345), "flag": uint32(1),
		})
	})

	for _, phone := range []string{"", "123"} {
		t.Run("buddy phone "+phone, func(t *testing.T) {
			sender := successfulSender()
			const ark = `{"app":"com.tencent.contact.lua"}`
			contractRespond(t, sender, proton.OidbActionsContactArkOidbBuddyRecommendArkRespSchema, wire.Message{"ark": ark})
			got := invokeContract(t, GetBuddyRecommendArk, NewContext(sender), GetBuddyRecommendArkParams{UserID: 10000, PhoneNumber: phone})
			if got != ark {
				t.Errorf("ark = %q", got)
			}
			if phone == "" {
				phone = "-"
			}
			checkContractCall(t, sender, proton.OidbActionsContactArkOidbBuddyRecommendArkReqSchema, "OidbSvcTrpcTcp.0x12b6_0", 0x12b6, 0, false, wire.Message{
				"uin": uint32(10000), "phoneNumber": phone,
				"jumpUrl": "mqqapi://card/show_pslcard?src_type=internal&source=sharecard&version=1&uin=10000",
			})
		})
	}
}

func TestSetFriendCategoryRealServiceRequest(t *testing.T) {
	sender := successfulSender()
	invokeContract(t, SetFriendCategory, NewContext(sender), SetFriendCategoryParams{UID: "u_1", CategoryID: 2})
	checkContractCall(t, sender, proton.OidbActionsBaseOidbSetFriendCategoryRequestSchema, "OidbSvcTrpcTcp.0x1255_0", 0x1255, 0, true, wire.Message{"uid": "u_1", "categoryId": uint32(2)})
}

func tuwenRequestBody(params SendTuwenArkParams) wire.Message {
	return wire.Message{
		"appInfo": wire.Message{
			"appId": uint32(100446242), "field2": uint32(1), "field3": uint32(0),
			"field5": wire.Message{"field1": uint32(1)}, "targetId": params.TargetID,
			"content": wire.Message{
				"flag": uint32(1), "title": params.Title, "desc": params.Desc, "summary": params.Summary,
				"jumpUrl": params.JumpURL, "previewUrl": params.PreviewURL,
			},
		},
		"meta": wire.Message{"peerType": params.PeerType, "targetId": params.TargetID},
	}
}

func TestSendTuwenArkRealServiceDeliveryAndOptionalZeroFields(t *testing.T) {
	for _, params := range []SendTuwenArkParams{
		{TargetID: 2863253201, PeerType: 0, Title: "QQ开放平台", Desc: "QQ小程序", Summary: "[分享] QQ开放平台", JumpURL: "https://q.qq.com/r", PreviewURL: "https://example.test/preview.png"},
		{TargetID: 123456789, PeerType: 1, Title: "测试标题", Desc: "测试描述", Summary: "测试摘要", JumpURL: "https://example.com/jump", PreviewURL: ""},
	} {
		t.Run(map[uint32]string{0: "c2c", 1: "group"}[params.PeerType], func(t *testing.T) {
			sender := successfulSender()
			contractRespond(t, sender, proton.OidbActionsContactArkOidb0xdc234RespSchema, wire.Message{"results": []wire.Message{{"targetId": uint32(params.TargetID), "errorCode": uint32(0)}}})
			invokeContract(t, SendTuwenArk, NewContext(sender), params)
			checkContractCall(t, sender, proton.OidbActionsContactArkOidb0xdc234ReqSchema, "OidbSvcTrpcTcp.0xdc2_34", 0xdc2, 34, false, tuwenRequestBody(params))
		})
	}
}

func TestSendTuwenArkRealServiceDeliveryErrorsAndValidation(t *testing.T) {
	t.Run("business refusal", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsContactArkOidb0xdc234RespSchema, wire.Message{"results": []wire.Message{
			{"errorCode": uint32(0)}, {"errorCode": uint32(901501), "errorMessage": "imagent service_error:319_[oidb] rule type not match appid"},
		}})
		_, err := SendTuwenArk.Invoke(context.Background(), NewContext(sender), SendTuwenArkParams{TargetID: 10001, JumpURL: "https://example.com"})
		var oidbErr *OidbError
		if !errors.As(err, &oidbErr) || oidbErr.Code != 901501 || oidbErr.Command != 0xdc2 || oidbErr.SubCommand != 34 {
			t.Errorf("error = %#v", err)
		}
	})

	t.Run("missing acknowledgement", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsContactArkOidb0xdc234RespSchema, wire.Message{})
		_, err := SendTuwenArk.Invoke(context.Background(), NewContext(sender), SendTuwenArkParams{TargetID: 10001})
		checkContractError(t, err, "no delivery result")
	})

	t.Run("invalid peer type", func(t *testing.T) {
		sender := successfulSender()
		_, err := SendTuwenArk.Invoke(context.Background(), NewContext(sender), SendTuwenArkParams{TargetID: 10001, PeerType: 2})
		checkContractError(t, err, "peer type must be 0 or 1")
		if len(sender.calls) != 0 {
			t.Fatal("invalid peer type sent a packet")
		}
	})
}

func TestRawRosterResponsesRetainGeneratedValues(t *testing.T) {
	// Guard the raw-body service contract itself: results are not replaced by a
	// reduced test-only DTO, and the exact generated message is returned.
	sender := successfulSender()
	body := wire.Message{"groupInfo": wire.Message{"uin": uint64(1), "results": wire.Message{"name": "X"}}}
	contractRespond(t, sender, proton.OidbOidbSvcTrpcTcp0x88D0ResponseSchema, body)
	got := invokeContract(t, FetchGroupDetail, NewContext(sender), FetchGroupDetailParams{GroupUIN: 1})
	if !reflect.DeepEqual(got, body) {
		t.Errorf("raw body = %#v, want %#v", got, body)
	}
}
