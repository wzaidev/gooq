package ext

import (
	"context"
	"encoding/hex"
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	contractEmojiAID  = "2550419068_0_0_0_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA_0_0"
	contractEmojiAMD5 = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	contractEmojiBID  = "2550419068_0_0_0_BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB_0_0"
	contractEmojiBMD5 = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
)

func TestFetchCustomFaceListRealServiceRawRequestResponseAndFailures(t *testing.T) {
	sender := successfulSender()
	response, err := wire.Marshal(proton.OidbActionsBaseFaceroamOpRespSchema, wire.Message{
		"retCode": uint32(0), "item": wire.Message{"faceIds": []string{contractEmojiAID, contractEmojiBID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender.result.ResponseData = response
	ids, err := InvokeFetchCustomFaceList(context.Background(), NewContext(sender), FetchCustomFaceListParams{UIN: "10001"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids, []string{contractEmojiAID, contractEmojiBID}) {
		t.Errorf("ids = %#v", ids)
	}
	if len(sender.calls) != 1 || sender.calls[0].command != FaceroamService {
		t.Fatalf("calls = %#v", sender.calls)
	}
	request, err := wire.Unmarshal(proton.OidbActionsBaseFaceroamOpReqSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	wantRequest := wire.Message{
		"inner": wire.Message{"field1": uint32(1), "osVersion": "10.0.26200", "qqVersion": "9.9.28-46928"},
		"uin":   uint64(10001), "field3": uint32(1), "field6": uint32(1),
	}
	if !reflect.DeepEqual(request, wantRequest) {
		t.Errorf("request = %#v, want %#v", request, wantRequest)
	}

	t.Run("missing item is empty list", func(t *testing.T) {
		sender := successfulSender()
		sender.result.ResponseData = wire.MustMarshal(proton.OidbActionsBaseFaceroamOpRespSchema, wire.Message{"retCode": uint32(0)})
		ids, err := InvokeFetchCustomFaceList(context.Background(), NewContext(sender), FetchCustomFaceListParams{UIN: "10001"})
		if err != nil || !reflect.DeepEqual(ids, []string{}) {
			t.Errorf("ids=%#v err=%v", ids, err)
		}
	})

	t.Run("transport timeout", func(t *testing.T) {
		sender := &fakeSender{result: SendPacketResult{Success: false, GotResponse: false, ErrorMessage: "timeout"}}
		_, err := InvokeFetchCustomFaceList(context.Background(), NewContext(sender), FetchCustomFaceListParams{UIN: "10001"})
		checkContractError(t, err, "timeout")
	})

	t.Run("business refusal", func(t *testing.T) {
		sender := successfulSender()
		sender.result.ResponseData = wire.MustMarshal(proton.OidbActionsBaseFaceroamOpRespSchema, wire.Message{"retCode": uint32(1), "message": "denied"})
		_, err := InvokeFetchCustomFaceList(context.Background(), NewContext(sender), FetchCustomFaceListParams{UIN: "10001"})
		checkContractError(t, err, "fetch custom face error: denied")
	})
}

func TestDeleteCustomFaceRealServiceRawRequestAndFailures(t *testing.T) {
	params := DeleteCustomFaceParams{UIN: "10001", EmojiID: contractEmojiAID}
	sender := successfulSender()
	if err := InvokeDeleteCustomFace(context.Background(), NewContext(sender), params); err != nil {
		t.Fatal(err)
	}
	if len(sender.calls) != 1 || sender.calls[0].command != FaceroamService {
		t.Fatalf("calls = %#v", sender.calls)
	}
	request, err := wire.Unmarshal(proton.OidbActionsBaseFaceroamOpReqSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	want := wire.Message{
		"inner": wire.Message{"field1": uint32(1), "osVersion": "10.0.26200"},
		"uin":   uint64(10001), "field3": uint32(2), "body": wire.Message{"emojiId": contractEmojiAID},
	}
	if !reflect.DeepEqual(request, want) {
		t.Errorf("request = %#v, want %#v", request, want)
	}

	for _, test := range []struct {
		name   string
		result SendPacketResult
		want   string
	}{
		{"no response", SendPacketResult{Success: true, GotResponse: false, ErrorMessage: "timeout"}, "timeout"},
		{"send failure", SendPacketResult{Success: false, GotResponse: true, ErrorMessage: "denied"}, "denied"},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := &fakeSender{result: test.result}
			err := InvokeDeleteCustomFace(context.Background(), NewContext(sender), params)
			checkContractError(t, err, test.want)
		})
	}
}

func TestFetchCustomFaceDetailRealServiceRequestDescriptionsAndValidation(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsBaseCustomFaceModifyRespSchema, wire.Message{
		"retCode": uint32(0),
		"entries": []wire.Message{
			{"emoji": wire.Message{"emojiId": contractEmojiAID}, "legacyDesc": "旧版描述"},
			{"emoji": wire.Message{"emojiId": contractEmojiBID}, "legacyDesc": "旧值", "desc": "新版描述"},
		},
	})
	params := FetchCustomFaceDetailParams{Emojis: []CustomFaceEmojiItem{
		{EmojiID: contractEmojiAID, MD5: contractEmojiAMD5}, {EmojiID: contractEmojiBID, MD5: contractEmojiBMD5},
	}}
	got := invokeContract(t, FetchCustomFaceDetail, NewContext(sender), params)
	want := []CustomFaceDetail{{EmojiID: contractEmojiAID, Desc: "旧版描述"}, {EmojiID: contractEmojiBID, Desc: "新版描述"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("details = %#v, want %#v", got, want)
	}
	checkContractCall(t, sender, proton.OidbActionsBaseCustomFaceMoveBodySchema, "OidbSvcTrpcTcp.0x902e_1", 0x902e, 1, true, wire.Message{
		"field1": uint32(1), "osVersion": "10.0.26200", "opType": uint32(2),
		"emojis": []wire.Message{{"emojiId": contractEmojiAID, "md5": contractEmojiAMD5}, {"emojiId": contractEmojiBID, "md5": contractEmojiBMD5}},
	})

	for _, test := range []struct {
		name string
		body wire.Message
		want string
	}{
		{"missing id", wire.Message{"entries": []wire.Message{{"desc": "missing id"}}}, "has no emoji id"},
		{"duplicate id", wire.Message{"entries": []wire.Message{{"emoji": wire.Message{"emojiId": contractEmojiAID}}, {"emoji": wire.Message{"emojiId": contractEmojiAID}}}}, "duplicate emoji id"},
		{"business error", wire.Message{"retCode": uint32(5), "errMsg": "denied"}, "denied"},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			contractRespond(t, sender, proton.OidbActionsBaseCustomFaceModifyRespSchema, test.body)
			_, err := FetchCustomFaceDetail.Invoke(context.Background(), NewContext(sender), params)
			checkContractError(t, err, test.want)
		})
	}
}

func TestModifyCustomFaceRealServiceCapturedWireAndError(t *testing.T) {
	const emojiID = "2550419068_0_0_0_ABCDEF0123456789ABCDEF0123456789_0_0"
	const md5 = "ABCDEF0123456789ABCDEF0123456789"
	const captured = "08aea002100122730801120a31302e302e323632303018032a5f0a590a35323535303431393036385f305f305f305f41424344454630313233343536373839414243444546303132333435363738395f305f3012204142434445463031323334353637383941424344454630313233343536373839120268696001"
	sender := successfulSender()
	invokeContract(t, ModifyCustomFace, NewContext(sender), ModifyCustomFaceParams{EmojiID: emojiID, MD5: md5, Desc: "hi"})
	if sender.calls[0].command != "OidbSvcTrpcTcp.0x902e_1" || hex.EncodeToString(sender.calls[0].body) != captured {
		t.Errorf("call = %q\n got %x\nwant %s", sender.calls[0].command, sender.calls[0].body, captured)
	}
	checkContractCall(t, sender, proton.OidbActionsBaseCustomFaceModifyBodySchema, "OidbSvcTrpcTcp.0x902e_1", 0x902e, 1, false, wire.Message{
		"field1": uint32(1), "osVersion": "10.0.26200", "opType": uint32(3),
		"entry": wire.Message{"emoji": wire.Message{"emojiId": emojiID, "md5": md5}, "desc": "hi"}, "field12": uint32(1),
	})

	failed := successfulSender()
	contractRespond(t, failed, proton.OidbActionsBaseCustomFaceModifyRespSchema, wire.Message{"retCode": uint32(5), "errMsg": "bad"})
	_, err := ModifyCustomFace.Invoke(context.Background(), NewContext(failed), ModifyCustomFaceParams{EmojiID: emojiID, MD5: md5})
	checkContractError(t, err, "modify custom face error: bad")
}

func TestMoveCustomFaceRealServiceCapturedWireAndError(t *testing.T) {
	const captured = "08aea002100122c6010801120a31302e302e3236323030180222590a35323535303431393036385f305f305f305f41414141414141414141414141414141414141414141414141414141414141415f305f301220414141414141414141414141414141414141414141414141414141414141414122590a35323535303431393036385f305f305f305f42424242424242424242424242424242424242424242424242424242424242425f305f30122042424242424242424242424242424242424242424242424242424242424242426001"
	sender := successfulSender()
	params := MoveCustomFaceParams{Emojis: []CustomFaceEmojiItem{{EmojiID: contractEmojiAID, MD5: contractEmojiAMD5}, {EmojiID: contractEmojiBID, MD5: contractEmojiBMD5}}}
	invokeContract(t, MoveCustomFace, NewContext(sender), params)
	if sender.calls[0].command != "OidbSvcTrpcTcp.0x902e_1" || hex.EncodeToString(sender.calls[0].body) != captured {
		t.Errorf("call = %q\n got %x\nwant %s", sender.calls[0].command, sender.calls[0].body, captured)
	}
	checkContractCall(t, sender, proton.OidbActionsBaseCustomFaceMoveBodySchema, "OidbSvcTrpcTcp.0x902e_1", 0x902e, 1, true, wire.Message{
		"field1": uint32(1), "osVersion": "10.0.26200", "opType": uint32(2),
		"emojis": []wire.Message{{"emojiId": contractEmojiAID, "md5": contractEmojiAMD5}, {"emojiId": contractEmojiBID, "md5": contractEmojiBMD5}},
	})

	failed := successfulSender()
	contractRespond(t, failed, proton.OidbActionsBaseCustomFaceModifyRespSchema, wire.Message{"retCode": uint32(5), "errMsg": "bad"})
	_, err := MoveCustomFace.Invoke(context.Background(), NewContext(failed), params)
	checkContractError(t, err, "move custom face error: bad")
}

func TestOrderCustomFaceRealServiceCapturedWireAndError(t *testing.T) {
	const emojiID = "2550419068_0_0_0_3BC06CE836D6134326EA2C1B37BF1584_0_0"
	const captured = "08afa002100122520a17088008120a31302e302e32363230301a06392e392e32361235323535303431393036385f305f305f305f33424330364345383336443631333433323645413243314233374246313538345f305f3018016001"
	sender := successfulSender()
	invokeContract(t, OrderCustomFace, NewContext(sender), OrderCustomFaceParams{EmojiID: emojiID, Position: 1})
	if sender.calls[0].command != "OidbSvcTrpcTcp.0x902f_1" || hex.EncodeToString(sender.calls[0].body) != captured {
		t.Errorf("call = %q\n got %x\nwant %s", sender.calls[0].command, sender.calls[0].body, captured)
	}
	checkContractCall(t, sender, proton.OidbActionsBaseCustomFaceOrderBodySchema, "OidbSvcTrpcTcp.0x902f_1", 0x902f, 1, true, wire.Message{
		"env":     wire.Message{"field1": uint32(1024), "osVersion": "10.0.26200", "buildVersion": "9.9.26"},
		"emojiId": emojiID, "position": uint32(1),
	})

	failed := successfulSender()
	contractRespond(t, failed, proton.OidbActionsBaseCustomFaceModifyRespSchema, wire.Message{"retCode": uint32(5), "errMsg": "bad"})
	_, err := OrderCustomFace.Invoke(context.Background(), NewContext(failed), OrderCustomFaceParams{EmojiID: emojiID, Position: 1})
	checkContractError(t, err, "order custom face error: bad")
}
