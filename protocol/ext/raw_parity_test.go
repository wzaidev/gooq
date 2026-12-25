package ext

import (
	"bytes"
	"context"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestSetAdminReceiveVerifyRawParseAndValidatedInvoke(t *testing.T) {
	ctx := context.Background()
	params := SetAdminReceiveVerifyParams{GroupID: 12345, UserID: 67890, Enable: true}
	body := concatOracle(
		oracleVarint(1, params.GroupID),
		oracleMessage(2, oracleVarint(1, params.UserID)),
	)
	payload := oracleMessage(4, body)

	raw, err := SetAdminReceiveVerify.Parse(ctx, NewContext(successfulSender()), payload)
	if err != nil {
		t.Fatal(err)
	}
	if Uint64(raw, "groupCode") != params.GroupID {
		t.Fatalf("raw response = %#v", raw)
	}
	if got := Uint64s(Message(raw, "result"), "successfulUins"); len(got) != 1 || got[0] != params.UserID {
		t.Fatalf("raw successfulUins = %#v", got)
	}

	sender := successfulSender()
	sender.result.ResponseData = payload
	if _, err := SetAdminReceiveVerify.Invoke(ctx, NewContext(sender), params); err != nil {
		t.Fatal(err)
	}

	unconfirmed := oracleMessage(4, concatOracle(
		oracleVarint(1, params.GroupID),
		oracleMessage(2, oracleVarint(1, 1)),
	))
	if raw, err = SetAdminReceiveVerify.Parse(ctx, NewContext(successfulSender()), unconfirmed); err != nil {
		t.Fatalf("raw Parse must not apply Invoke acknowledgement validation: %v", err)
	}
	if got := Uint64s(Message(raw, "result"), "successfulUins"); len(got) != 1 || got[0] != 1 {
		t.Fatalf("unconfirmed raw response = %#v", raw)
	}
	sender.result.ResponseData = unconfirmed
	if _, err := SetAdminReceiveVerify.Invoke(ctx, NewContext(sender), params); err == nil {
		t.Fatal("Invoke accepted an unconfirmed target")
	}
}

func TestGetAdminReceiveVerifyRawParseAndValidatedInvoke(t *testing.T) {
	ctx := context.Background()
	params := GetAdminReceiveVerifyParams{GroupID: 12345, UserID: 67890}
	member := func(uid string, uin, flag uint64) []byte {
		return oracleMessage(2, concatOracle(
			oracleMessage(1, concatOracle(oracleString(2, uid), oracleVarint(4, uin))),
			oracleVarint(104, flag),
		))
	}
	payload := oracleMessage(4, concatOracle(
		oracleVarint(1, params.GroupID),
		member("unrelated-member", 10001, 0),
		member("target-member", params.UserID, 64),
	))

	raw, err := GetAdminReceiveVerify.Parse(ctx, NewContext(successfulSender()), payload)
	if err != nil {
		t.Fatal(err)
	}
	if Uint64(raw, "groupCode") != params.GroupID || len(Messages(raw, "members")) != 2 {
		t.Fatalf("raw response = %#v", raw)
	}

	sender := successfulSender()
	sender.result.ResponseData = payload
	deps := NewContext(sender)
	deps.ResolveUID = func(_ context.Context, uin uint64, groupID *uint64) (string, error) {
		if uin != params.UserID || groupID == nil || *groupID != params.GroupID {
			t.Fatalf("ResolveUID(%d, %v)", uin, groupID)
		}
		return "target-member", nil
	}
	enabled, err := GetAdminReceiveVerify.Invoke(ctx, deps, params)
	if err != nil {
		t.Fatal(err)
	}
	if enabled == nil || *enabled {
		t.Fatalf("Invoke enabled = %v, want false", enabled)
	}
}

func TestGetAdminPermissionsRawParseAndSnapshotInvoke(t *testing.T) {
	ctx := context.Background()
	params := GetAdminPermissionsParams{GroupID: 12345, UserID: 67890}
	permission := func(id, value uint64, extra []byte) []byte {
		body := concatOracle(oracleVarint(1, id), oracleVarint(2, value))
		if extra != nil {
			body = append(body, oracleMessage(3, extra)...)
		}
		return oracleMessage(1, body)
	}
	member := func(uin uint64, permissions []byte) []byte {
		return oracleMessage(3, concatOracle(
			oracleVarint(1, uin),
			oracleMessage(3, oracleMessage(52, permissions)),
		))
	}
	targetPermissions := concatOracle(
		permission(999, 1, nil),
		permission(2, 2, nil),
		permission(1, 1, oracleVarint(1, 50)),
	)
	payload := oracleMessage(4, concatOracle(
		oracleVarint(1, params.GroupID),
		member(10001, permission(2, 1, nil)),
		member(params.UserID, targetPermissions),
	))

	raw, err := GetAdminPermissions.Parse(ctx, NewContext(successfulSender()), payload)
	if err != nil {
		t.Fatal(err)
	}
	if Uint64(raw, "groupCode") != params.GroupID || len(Messages(raw, "members")) != 2 {
		t.Fatalf("raw response = %#v", raw)
	}
	items := Messages(Message(Message(Messages(raw, "members")[1], "ext"), "permissions"), "items")
	if len(items) != 3 || Uint32(items[0], "item") != 999 {
		t.Fatalf("raw permission items = %#v", items)
	}

	sender := successfulSender()
	sender.result.ResponseData = payload
	snapshot, err := GetAdminPermissions.Invoke(ctx, NewContext(sender), params)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.RecallMemberMessage == nil || *snapshot.RecallMemberMessage ||
		snapshot.KickMember == nil || !*snapshot.KickMember ||
		snapshot.KickMemberPerDay == nil || *snapshot.KickMemberPerDay != 50 {
		t.Fatalf("Invoke snapshot = %#v", snapshot)
	}
}

func TestSetFriendRemarkRawResultAndErrorOnlyInvoke(t *testing.T) {
	ctx := context.Background()
	params := SetFriendRemarkParams{UserID: 10001, Remark: "best-friend"}
	payload := oracleMessage(4, oracleMessage(1, concatOracle(
		oracleMessage(1, concatOracle(
			oracleVarint(3, params.UserID),
			oracleString(7, "resolved-uid"),
		)),
		oracleString(2, params.Remark),
	)))

	raw, err := SetFriendRemark.Parse(ctx, NewContext(successfulSender()), payload)
	if err != nil {
		t.Fatal(err)
	}
	if raw.TargetUID != "resolved-uid" || raw.TargetUIN != params.UserID || raw.Remark != params.Remark {
		t.Fatalf("raw FriendRemarkResult = %#v", raw)
	}

	sender := successfulSender()
	sender.result.ResponseData = payload
	deps := NewContext(sender)
	identity := &testIdentity{}
	deps.Identity = identity
	deps.ResolveUID = func(_ context.Context, uin uint64, groupID *uint64) (string, error) {
		if uin != params.UserID || groupID != nil {
			t.Fatalf("ResolveUID(%d, %v)", uin, groupID)
		}
		return "resolved-uid", nil
	}
	if _, err := SetFriendRemark.Invoke(ctx, deps, params); err != nil {
		t.Fatal(err)
	}
	if identity.friendNote != params.Remark {
		t.Fatalf("synchronized remark = %q", identity.friendNote)
	}
}

func TestRequestDbKeyRawStringAndResultInvoke(t *testing.T) {
	ctx := context.Background()
	payload := oracleMessage(4, oracleMessage(2, oracleString(1, "database-key")))

	raw, err := RequestDbKey.Parse(ctx, NewContext(successfulSender()), payload)
	if err != nil {
		t.Fatal(err)
	}
	if raw != "database-key" {
		t.Fatalf("raw database key = %q", raw)
	}

	sender := successfulSender()
	sender.result.ResponseData = payload
	result, err := RequestDbKey.Invoke(ctx, NewContext(sender), RequestDbKeyParams{DBSalt: "salt"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Success || result.DBKey != raw || result.ErrorCode != nil || result.ErrorMsg != "" {
		t.Fatalf("Invoke result = %#v", result)
	}

	missing := oracleMessage(4, nil)
	if _, err := RequestDbKey.Parse(ctx, NewContext(successfulSender()), missing); err == nil {
		t.Fatal("raw Parse accepted a missing database key")
	}
	sender.result.ResponseData = missing
	result, err = RequestDbKey.Invoke(ctx, NewContext(sender), RequestDbKeyParams{DBSalt: "salt"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Success || result.ErrorCode == nil || *result.ErrorCode != -1 || result.ErrorMsg == "" {
		t.Fatalf("missing-key Invoke result = %#v", result)
	}
}

func TestFetchAiVoiceListPreservesRawRuntimeFields(t *testing.T) {
	ctx := context.Background()
	voiceBody := concatOracle(
		oracleString(1, "v1"),
		oracleString(2, "Voice One"),
		oracleString(3, "https://example.test/v1"),
		oracleString(100, "future-voice-value"),
	)
	categoryBody := concatOracle(
		oracleString(1, "cute"),
		oracleMessage(2, voiceBody),
		oracleVarint(101, 7),
	)
	payload := oracleMessage(4, oracleMessage(1, categoryBody))

	assertResult := func(t *testing.T, categories []AiVoiceCategory) {
		t.Helper()
		if len(categories) != 1 || categories[0].Category != "cute" || len(categories[0].Voices) != 1 {
			t.Fatalf("categories = %#v", categories)
		}
		category := categories[0]
		voice := category.Voices[0]
		if voice.VoiceID != "v1" || voice.VoiceDisplayName != "Voice One" || voice.VoiceExampleURL != "https://example.test/v1" {
			t.Fatalf("typed voice = %#v", voice)
		}
		categoryUnknown := wire.Unknown(category.Raw)
		if len(categoryUnknown) != 1 || categoryUnknown[0].Number != 101 || categoryUnknown[0].Value != uint64(7) {
			t.Fatalf("category unknown fields = %#v", categoryUnknown)
		}
		voiceUnknown := wire.Unknown(voice.Raw)
		if len(voiceUnknown) != 1 || voiceUnknown[0].Number != 100 || !bytes.Equal(voiceUnknown[0].Value.([]byte), []byte("future-voice-value")) {
			t.Fatalf("voice unknown fields = %#v", voiceUnknown)
		}
	}

	parsed, err := FetchAiVoiceList.Parse(ctx, NewContext(successfulSender()), payload)
	if err != nil {
		t.Fatal(err)
	}
	assertResult(t, parsed)

	roundTrip, err := EncodeOidbEnvelope(proton.OidbActionsMediaOidbAiVoiceListRespSchema, OidbEnvelope{
		Body: wire.Message{"content": []wire.Message{parsed[0].Raw}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(roundTrip, payload) {
		t.Fatalf("raw voice list did not round-trip\n got %x\nwant %x", roundTrip, payload)
	}

	sender := successfulSender()
	sender.result.ResponseData = payload
	invoked, err := FetchAiVoiceList.Invoke(ctx, NewContext(sender), FetchAiVoiceListParams{GroupID: 4242, ChatType: 2})
	if err != nil {
		t.Fatal(err)
	}
	assertResult(t, invoked)
}

func TestSetReactionAstralUnicodeUsesUTF16Length(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		name        string
		code        string
		isSet       bool
		wantType    uint32
		wantCommand string
	}{
		{name: "two astral code points are four UTF-16 units", code: "😀😀", isSet: true, wantType: 2, wantCommand: "OidbSvcTrpcTcp.0x9082_1"},
		{name: "ASCII plus astral is three UTF-16 units", code: "a😀", isSet: false, wantType: 1, wantCommand: "OidbSvcTrpcTcp.0x9082_2"},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			params := SetReactionParams{GroupID: 12345, Sequence: 99, Code: test.code, IsSet: test.isSet}
			if _, err := SetReaction.Invoke(ctx, NewContext(sender), params); err != nil {
				t.Fatal(err)
			}
			if len(sender.calls) != 1 || sender.calls[0].command != test.wantCommand {
				t.Fatalf("calls = %#v", sender.calls)
			}
			envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbGroupReactionSchema, sender.calls[0].body)
			if err != nil {
				t.Fatal(err)
			}
			if envelope.Command != 0x9082 || Uint32(envelope.Body, "groupUin") != params.GroupID ||
				Uint32(envelope.Body, "sequence") != params.Sequence || String(envelope.Body, "code") != test.code ||
				Uint32(envelope.Body, "type") != test.wantType {
				t.Fatalf("reaction request = %#v, body = %#v", envelope, envelope.Body)
			}
		})
	}
}
