package ext

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type testIdentity struct {
	uin        uint64
	selfUID    string
	uins       map[string]uint64
	groupNote  string
	friendNote string
}

func (i *testIdentity) UIN() uint64     { return i.uin }
func (i *testIdentity) SelfUID() string { return i.selfUID }
func (i *testIdentity) FindUINByUID(uid string) (uint64, bool) {
	uin, ok := i.uins[uid]
	return uin, ok
}
func (i *testIdentity) ResolveUIN(_ context.Context, uid string) (uint64, bool, error) {
	uin, ok := i.uins[uid]
	return uin, ok, nil
}
func (i *testIdentity) UpdateGroupRemark(_ uint64, remark string) (bool, error) {
	i.groupNote = remark
	return true, nil
}
func (i *testIdentity) UpdateFriendRemark(_ string, _ uint64, remark string) error {
	i.friendNote = remark
	return nil
}

func TestMuteAllOptionalZeroByteOracle(t *testing.T) {
	for _, test := range []struct {
		enable bool
		state  uint64
	}{{false, 0}, {true, 0xffffffff}} {
		sender := successfulSender()
		_, err := MuteAll.Invoke(context.Background(), NewContext(sender), MuteAllParams{GroupID: 12345, Enable: test.enable})
		if err != nil {
			t.Fatal(err)
		}
		body := concatOracle(oracleVarint(1, 12345), oracleMessage(2, oracleVarint(17, test.state)))
		want := concatOracle(oracleVarint(1, 0x89a), oracleMessage(4, body))
		if !bytes.Equal(sender.calls[0].body, want) {
			t.Fatalf("enable=%v\n got %x\nwant %x", test.enable, sender.calls[0].body, want)
		}
	}
}

func TestAdminPermissionRequestByteOracle(t *testing.T) {
	sender := successfulSender()
	_, err := SetAdminPermissions.Invoke(context.Background(), NewContext(sender), SetAdminPermissionsParams{
		GroupID: 12345, UserID: 67890, RecallMemberMessage: Ptr(false), KickMember: Ptr(true), KickMemberPerDay: Ptr(uint32(20)),
	})
	if err != nil {
		t.Fatal(err)
	}
	body := concatOracle(
		oracleVarint(1, 12345), oracleVarint(2, 67890),
		oracleMessage(3, concatOracle(oracleVarint(1, 1), oracleVarint(2, 1), oracleMessage(3, oracleVarint(1, 20)))),
		oracleMessage(3, concatOracle(oracleVarint(1, 2), oracleVarint(2, 2))),
	)
	want := concatOracle(oracleVarint(1, 0x9c1c), oracleVarint(2, 2), oracleMessage(4, body))
	if !bytes.Equal(sender.calls[0].body, want) {
		t.Fatalf("request\n got %x\nwant %x", sender.calls[0].body, want)
	}
}

func TestAdminPermissionSnapshotAndRequest(t *testing.T) {
	permission := func(id, value uint64, extra []byte) []byte {
		body := concatOracle(oracleVarint(1, id), oracleVarint(2, value))
		if extra != nil {
			body = append(body, oracleMessage(3, extra)...)
		}
		return oracleMessage(1, body)
	}
	member := concatOracle(
		oracleVarint(1, 67890),
		oracleMessage(3, oracleMessage(52, concatOracle(
			permission(2, 2, nil), permission(1, 1, oracleVarint(1, 50)),
		))),
	)
	body := concatOracle(oracleVarint(1, 12345), oracleMessage(3, member))
	sender := successfulSender()
	sender.result.ResponseData = oracleMessage(4, body)
	snapshot, err := GetAdminPermissions.Invoke(context.Background(), NewContext(sender), GetAdminPermissionsParams{GroupID: 12345, UserID: 67890})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.RecallMemberMessage == nil || *snapshot.RecallMemberMessage || snapshot.KickMember == nil || !*snapshot.KickMember || snapshot.KickMemberPerDay == nil || *snapshot.KickMemberPerDay != 50 {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	requestBody := concatOracle(
		oracleVarint(1, 12345), oracleVarint(2, 67890), oracleMessage(4, oracleMessage(52, []byte{1})),
	)
	want := concatOracle(oracleVarint(1, 0x9164), oracleVarint(2, 2), oracleMessage(4, requestBody), oracleVarint(12, 1))
	if !bytes.Equal(sender.calls[0].body, want) {
		t.Fatalf("request\n got %x\nwant %x", sender.calls[0].body, want)
	}

	badSender := successfulSender()
	badSender.result.ResponseData = oracleMessage(4, concatOracle(
		oracleVarint(1, 12345),
		oracleMessage(3, concatOracle(oracleVarint(1, 67890), oracleMessage(3, oracleMessage(52, permission(1, 1, []byte{8, 128}))))),
	))
	_, err = GetAdminPermissions.Invoke(context.Background(), NewContext(badSender), GetAdminPermissionsParams{GroupID: 12345, UserID: 67890})
	if err == nil {
		t.Fatal("expected malformed limit error")
	}
}

func TestTranslateRepeatedStringsAreUnpacked(t *testing.T) {
	sender := successfulSender()
	response, err := EncodeOidbEnvelope(proton.OidbActionsBaseOidb0x990RespSchema, OidbEnvelope{Body: wire.Message{"translateResp": wire.Message{}}})
	if err != nil {
		t.Fatal(err)
	}
	sender.result.ResponseData = response
	_, err = TranslateEnToZh.Invoke(context.Background(), NewContext(sender), TranslateEnToZhParams{Words: []string{"one", "two"}})
	if err != nil {
		t.Fatal(err)
	}
	translate := concatOracle(oracleString(1, "en"), oracleString(2, "zh"), oracleString(3, "one"), oracleString(3, "two"))
	body := concatOracle(oracleMessage(2, translate), oracleVarint(10, 1), oracleVarint(12, 1))
	want := concatOracle(oracleVarint(1, 0x990), oracleVarint(2, 2), oracleMessage(4, body))
	if !bytes.Equal(sender.calls[0].body, want) {
		t.Fatalf("request\n got %x\nwant %x", sender.calls[0].body, want)
	}
}

func TestRobotRangesFixtureAndOptionalZeroRequest(t *testing.T) {
	const fixtureHex = "0896091000180022492a4708ce01120c08fee8fdb20c10fee8fdb20c" +
		"120c08cda8fed00a10cfc5ffd00a120a08c0f8e01f10c0f8e01f12" +
		"0c08c0dcb5be0e10ffe0f2be0e120c0880fd8ef80e10ffa9f1fc0e"
	fixture, err := hex.DecodeString(fixtureHex)
	if err != nil {
		t.Fatal(err)
	}
	sender := successfulSender()
	sender.result.ResponseData = fixture
	snapshot, err := FetchRobotUinRanges.Invoke(context.Background(), NewContext(sender), NoInput{})
	if err != nil {
		t.Fatal(err)
	}
	wantRanges := []RobotUinRange{
		{MinUIN: 3328144510, MaxUIN: 3328144510},
		{MinUIN: 2854196301, MaxUIN: 2854216399},
		{MinUIN: 66600000, MaxUIN: 66600000},
		{MinUIN: 3889000000, MaxUIN: 3889999999},
		{MinUIN: 4010000000, MaxUIN: 4019999999},
	}
	if snapshot.Version != 206 || !reflect.DeepEqual(snapshot.Ranges, wantRanges) {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	body := concatOracle(
		oracleVarint(5, 1), oracleVarint(6, 1), oracleVarint(7, 0), oracleVarint(8, 0),
	)
	wantRequest := concatOracle(oracleVarint(1, 0x496), oracleMessage(4, body))
	if !bytes.Equal(sender.calls[0].body, wantRequest) {
		t.Fatalf("request\n got %x\nwant %x", sender.calls[0].body, wantRequest)
	}
}

func TestGroupRequestsDualWireDecode(t *testing.T) {
	request := concatOracle(
		oracleVarint(1, 99), oracleVarint(2, 22), oracleVarint(3, 1),
		oracleMessage(4, concatOracle(oracleVarint(1, 1001), oracleString(2, "group"))),
		oracleMessage(5, concatOracle(oracleVarint(1, 1234567890), oracleString(1, "u_target"), oracleString(2, "invitee"))),
		oracleString(10, "join us"),
	)
	body := concatOracle(oracleMessage(1, request), oracleVarint(2, 1785406628779279))
	sender := successfulSender()
	sender.result.ResponseData = oracleMessage(4, body)
	result, err := FetchGroupRequests.Invoke(context.Background(), NewContext(sender), FetchGroupRequestsParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Requests) != 1 {
		t.Fatalf("result = %#v", result)
	}
	item := result.Requests[0]
	if item.Target.UIN != 1234567890 || item.Target.UID != "u_target" || item.Target.Name != "invitee" || item.Comment != "join us" {
		t.Fatalf("item = %#v", item)
	}
	if result.Field2 == nil || *result.Field2 != 1785406628779279 {
		t.Fatalf("cursor = %#v", result.Field2)
	}
}

func TestDoubtBuddyNumericAccountDecode(t *testing.T) {
	item := concatOracle(oracleVarint(1, 123456789), oracleString(2, "nick"), oracleVarint(8, 1234), oracleVarint(9, 10001))
	responseBody := oracleMessage(2, oracleMessage(1, item))
	sender := successfulSender()
	sender.result.ResponseData = oracleMessage(4, responseBody)
	result, err := GetDoubtBuddyReq.Invoke(context.Background(), NewContext(sender), GetDoubtBuddyReqParams{Count: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].UserID != 123456789 || result[0].Nick != "nick" || result[0].ReqTime != 1234 || result[0].GroupCode != "10001" {
		t.Fatalf("result = %#v", result)
	}
}

func TestSetFriendCategoryAcceptedPacketCode(t *testing.T) {
	sender := &fakeSender{result: SendPacketResult{GotResponse: true, ErrorCode: 2001002, ErrorMessage: "already applied"}}
	_, err := SetFriendCategory.Invoke(context.Background(), NewContext(sender), SetFriendCategoryParams{UID: "u_1", CategoryID: 2})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNtv2DynamicCommandAndResponseValidation(t *testing.T) {
	responseBody := wire.Message{"upload": wire.Message{"msgInfo": wire.Message{}}}
	response, err := EncodeOidbEnvelope(proton.HighwayNTV2UploadRichMediaRespSchema, OidbEnvelope{Command: 0x11c5, SubCommand: 100, Body: responseBody})
	if err != nil {
		t.Fatal(err)
	}
	sender := successfulSender()
	sender.result.ResponseData = response
	params := Ntv2UploadRequestParams{
		OIDBCmd: 0x11c5, TargetIDOrUID: "u_peer", RequestID: 1, BusinessType: 1,
		UploadInfo: []wire.Message{}, CompatQmsgSceneType: 1, ExtBizInfo: wire.Message{}, TryFast: true, ClientRandomID: 1,
	}
	if _, err := Ntv2UploadRequest.Invoke(context.Background(), NewContext(sender), params); err != nil {
		t.Fatal(err)
	}
	if sender.calls[0].command != "OidbSvcTrpcTcp.0x11c5_100" {
		t.Fatalf("command = %q", sender.calls[0].command)
	}
	envelope, err := DecodeOidbEnvelope(proton.HighwayNTV2UploadRichMediaReqSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Command != 0x11c5 || envelope.SubCommand != 100 || envelope.Reserved != 1 {
		t.Fatalf("envelope = %#v", envelope)
	}
	params.TempGroupID = Ptr(uint64(700))
	params.IsGroup = true
	before := len(sender.calls)
	if _, err := Ntv2UploadRequest.Invoke(context.Background(), NewContext(sender), params); err == nil || len(sender.calls) != before {
		t.Fatalf("invalid temp context err=%v sends=%d", err, len(sender.calls))
	}
}

func TestUnidirectionalFriendRawProtocol(t *testing.T) {
	json := `{"ActionStatus":"OK","ErrorCode":0,"rpt_block_list":[{"uint64_uin":"20002","extra":{"keep":true}}]}`
	sender := successfulSender()
	sender.result.ResponseData = concatOracle(oracleVarint(1, 0xe17), oracleVarint(2, 0), oracleVarint(3, 0), oracleString(4, json))
	deps := NewContext(sender)
	deps.Identity = &testIdentity{uin: 10001}
	result, err := InvokeGetUnidirectionalFriendList(context.Background(), deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0]["uint64_uin"] != "20002" {
		t.Fatalf("result = %#v", result)
	}
	want := concatOracle(
		oracleVarint(2, 0),
		oracleString(3, `{"uint64_uin":"10001","uint64_top":0,"uint32_req_num":99,"bytes_cookies":""}`),
	)
	if sender.calls[0].command != UnidirectionalFriendListWireName || !bytes.Equal(sender.calls[0].body, want) {
		t.Fatalf("call = %q\n got %x\nwant %x", sender.calls[0].command, sender.calls[0].body, want)
	}
}

func TestCustomFaceDeleteCapturedBytes(t *testing.T) {
	const captured = "0a0e0801120a31302e302e323632303010fc9c91c00918022a370a35323535303431393036385f305f305f305f32373635303330443131384638453034423142464238444337373343333433425f305f30"
	body, err := BuildDeleteCustomFace(DeleteCustomFaceParams{
		UIN: "2550419068", EmojiID: "2550419068_0_0_0_2765030D118F8E04B1BFB8DC773C343B_0_0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(body) != captured {
		t.Fatalf("request\n got %x\nwant %s", body, captured)
	}
}

func TestPublicProfilePresenceAndPrivilegeValidation(t *testing.T) {
	icons, err := hex.DecodeString("1a2c1204636172641a1e08022000280032066e6f726d616c3a0664656c75786542046a756d704801220408032001")
	if err != nil {
		t.Fatal(err)
	}
	profile, err := DecodePublicProfile(map[uint32][]byte{
		102: {}, 20011: []byte("mail@example.test"), 20016: {}, 20003: []byte("中国"),
		20004: []byte("省份"), 20020: []byte("城市"), 20021: []byte("学校"),
		20031: {0, 0, 2, 29}, 107: icons,
	}, map[uint32]uint32{20037: 0, 105: 0, 20009: 2, 41756: 0, 41757: 0, 42241: 0})
	if err != nil {
		t.Fatal(err)
	}
	if profile.Sign == nil || *profile.Sign != "" || profile.Age == nil || *profile.Age != 0 || profile.Level == nil || *profile.Level != 0 || profile.Sex == nil || *profile.Sex != "female" {
		t.Fatalf("profile presence = %#v", profile)
	}
	if profile.BirthdayYear != nil || profile.BirthdayMonth == nil || *profile.BirthdayMonth != 2 || profile.BirthdayDay == nil || *profile.BirthdayDay != 29 {
		t.Fatalf("birthday = %#v", profile)
	}
	if profile.VIPFlag == nil || *profile.VIPFlag || profile.VIPLevel == nil || *profile.VIPLevel != 0 || profile.PrivilegeIcons == nil || len(profile.PrivilegeIcons.Open) != 1 || len(profile.PrivilegeIcons.Closed) != 1 {
		t.Fatalf("membership/icons = %#v", profile)
	}
	if profile.PrivilegeIcons.Open[0].Level == nil || *profile.PrivilegeIcons.Open[0].Level != 0 || profile.PrivilegeIcons.Open[0].JumpURL == nil || *profile.PrivilegeIcons.Open[0].JumpURL != "jump" {
		t.Fatalf("privilege = %#v", profile.PrivilegeIcons.Open[0])
	}
	empty, err := DecodePublicProfile(map[uint32][]byte{107: {0x1a, 0}}, nil)
	if err != nil || empty.PrivilegeIcons == nil || len(empty.PrivilegeIcons.Open) != 0 {
		t.Fatalf("empty icons = %#v, %v", empty, err)
	}
	if _, err := DecodePublicProfile(map[uint32][]byte{107: {0x1a, 0xff}}, nil); err == nil {
		t.Fatal("expected truncated privilege error")
	}
	if _, err := DecodePublicProfile(map[uint32][]byte{20011: {0xff}}, nil); err == nil {
		t.Fatal("expected UTF-8 error")
	}
}

func TestFetchUserProfileRejectsMismatchedAccount(t *testing.T) {
	response, err := EncodeOidbEnvelope(proton.OidbActionsBaseOidbUserInfoResponseSchema, OidbEnvelope{Body: wire.Message{"body": wire.Message{"uin": uint32(10002)}}})
	if err != nil {
		t.Fatal(err)
	}
	sender := successfulSender()
	sender.result.ResponseData = response
	_, err = FetchUserProfile.Invoke(context.Background(), NewContext(sender), FetchUserProfileParams{UIN: 10001})
	if err == nil {
		t.Fatal("expected account mismatch")
	}
}

func TestRegistryContainsBaseFamiliesAndCanExtend(t *testing.T) {
	entries := DefaultRegistry.Entries()
	// 79 base + 20 callable group-file + 13 flash-transfer + 2 web services.
	// group-file/ntv2-download.ts is a shared helper, not a callable service.
	if len(entries) != 114 {
		t.Fatalf("registered services = %d, want 114", len(entries))
	}
	for _, id := range []string{"group-admin/mute-all", "contacts/fetch-group-requests", "custom-face/add-custom-face", "highway/ntv2-upload-request"} {
		found := false
		for _, entry := range entries {
			if entry.ID() == id {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing %s", id)
		}
	}
	registry := NewRegistry()
	registry.MustRegister("reaction", "set-reaction", SetReaction)
	if err := registry.Register("reaction", "set-reaction", SetReaction); err == nil {
		t.Fatal("expected duplicate registration error")
	}
}

func TestSetAdminReceiveVerifyRequiresTargetAck(t *testing.T) {
	sender := successfulSender()
	sender.result.ResponseData = oracleMessage(4, concatOracle(oracleVarint(1, 12345), oracleMessage(2, oracleVarint(1, 1))))
	_, err := SetAdminReceiveVerify.Invoke(context.Background(), NewContext(sender), SetAdminReceiveVerifyParams{GroupID: 12345, UserID: 67890})
	if err == nil {
		t.Fatal("expected unconfirmed target error")
	}
	sender.result.ResponseData = oracleMessage(4, concatOracle(oracleVarint(1, 12345), oracleMessage(2, oracleVarint(1, 67890))))
	if _, err = SetAdminReceiveVerify.Invoke(context.Background(), NewContext(sender), SetAdminReceiveVerifyParams{GroupID: 12345, UserID: 67890, Enable: true}); err != nil {
		t.Fatal(err)
	}
}

func TestSetAdminPermissionsRejectsBeforeSending(t *testing.T) {
	sender := successfulSender()
	_, err := SetAdminPermissions.Invoke(context.Background(), NewContext(sender), SetAdminPermissionsParams{GroupID: 1, UserID: 2, KickMember: Ptr(true)})
	if err == nil || len(sender.calls) != 0 {
		t.Fatalf("err=%v sends=%d", err, len(sender.calls))
	}
}

func TestOidbTransportErrorPropagatesOnce(t *testing.T) {
	expected := errors.New("transport disconnected")
	sender := &fakeSender{err: expected}
	_, err := SetAdminPermissions.Invoke(context.Background(), NewContext(sender), SetAdminPermissionsParams{GroupID: 1, UserID: 2, RecallMemberMessage: Ptr(false)})
	if !errors.Is(err, expected) || len(sender.calls) != 1 {
		t.Fatalf("err=%v sends=%d", err, len(sender.calls))
	}
}
