package ext

import (
	"context"
	"encoding/hex"
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestSendPokeRealServiceGroupFriendAndDefaults(t *testing.T) {
	target := uint32(67890)
	tests := []struct {
		name   string
		params SendPokeParams
		body   wire.Message
	}{
		{"group target", SendPokeParams{IsGroup: true, PeerUIN: 12345, TargetUIN: &target}, wire.Message{"uin": uint32(67890), "groupUin": uint32(12345)}},
		{"group default target", SendPokeParams{IsGroup: true, PeerUIN: 12345}, wire.Message{"uin": uint32(12345), "groupUin": uint32(12345)}},
		{"friend target", SendPokeParams{PeerUIN: 67890, TargetUIN: &target}, wire.Message{"uin": uint32(67890), "friendUin": uint32(67890)}},
		{"friend default target", SendPokeParams{PeerUIN: 67890}, wire.Message{"uin": uint32(67890), "friendUin": uint32(67890)}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			invokeContract(t, SendPoke, NewContext(sender), test.params)
			checkContractCall(t, sender, proton.OidbActionsBaseOidbPokeSchema, "OidbSvcTrpcTcp.0xed3_1", 0xed3, 1, false, test.body)
			// These scalar fields are non-optional in the native schema: zero is
			// the default when absent, rather than an invented optional presence.
			envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbPokeSchema, sender.calls[0].body)
			if err != nil {
				t.Fatal(err)
			}
			if Uint32(envelope.Body, "ext") != 0 || Uint32(envelope.Body, "friendUin") != 0 && test.params.IsGroup || Uint32(envelope.Body, "groupUin") != 0 && !test.params.IsGroup {
				t.Errorf("zero-valued poke routing fields lost: %#v", envelope.Body)
			}
		})
	}
}

func TestSendLikeRealServiceUIDOnlyAndResolutionFailure(t *testing.T) {
	sender := successfulSender()
	deps := contractDeps(sender)
	invokeContract(t, SendLike, deps, SendLikeParams{UserID: 10001, Count: 5})
	envelope := checkContractCall(t, sender, proton.OidbActionsBaseOidbLikeSchema, "OidbSvcTrpcTcp.0x7e5_104", 0x7e5, 104, false, wire.Message{
		"targetUid": "u_10001", "sourceId": uint32(71), "count": uint32(5),
	})
	for _, field := range wire.Unknown(envelope.Body) {
		if field.Number == 10 {
			t.Fatal("obsolete targetUin field 10 must never be sent")
		}
	}

	empty := successfulSender()
	emptyDeps := contractDeps(empty)
	emptyDeps.ResolveUID = func(context.Context, uint64, *uint64) (string, error) { return "", nil }
	_, err := SendLike.Invoke(context.Background(), emptyDeps, SendLikeParams{UserID: 10001, Count: 1})
	checkContractError(t, err, "failed to resolve uid")
	if len(empty.calls) != 0 {
		t.Fatalf("unresolved like sent %d packets", len(empty.calls))
	}
}

func TestSetEssenceRealServiceDynamicSubcommandsAndZeroRandom(t *testing.T) {
	for _, test := range []struct {
		enable bool
		sub    int32
	}{{true, 1}, {false, 2}} {
		sender := successfulSender()
		invokeContract(t, SetEssence, NewContext(sender), SetEssenceParams{GroupID: 12345, Sequence: 99, Random: 0, Enable: test.enable})
		checkContractCall(t, sender, proton.OidbActionsBaseOidbEssenceSchema, OidbWireName(0xeac, test.sub), 0xeac, test.sub, false, wire.Message{
			"groupUin": uint32(12345), "sequence": uint32(99),
		})
		envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidbEssenceSchema, sender.calls[0].body)
		if err != nil {
			t.Fatal(err)
		}
		if Uint32(envelope.Body, "random") != 0 {
			t.Errorf("random = %d", Uint32(envelope.Body, "random"))
		}
	}
}

func TestGetEmojiLikesRealServiceRequestByteOracleAndResponse(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsBaseOidb0x9083RespSchema, wire.Message{
		"users":  []wire.Message{{"uin": uint64(10001)}, {"uin": uint64(0)}, {"uin": uint64(20002)}},
		"cookie": "next", "isLast": false,
	})
	result := invokeContract(t, GetEmojiLikes, NewContext(sender), GetEmojiLikesParams{
		GroupID: 12345, Sequence: 99, EmojiID: "76", EmojiType: Ptr(uint32(1)), Count: Ptr(uint32(20)),
	})
	wantResult := GetEmojiLikesResult{Users: []EmojiLikeUser{{UIN: 10001}, {UIN: 20002}}, Cookie: "next", IsLast: false}
	if !reflect.DeepEqual(result, wantResult) {
		t.Fatalf("result = %#v, want %#v", result, wantResult)
	}
	body := concatOracle(oracleVarint(2, 12345), oracleVarint(3, 99), oracleVarint(4, 1), oracleString(5, "76"), oracleVarint(8, 20))
	wantRequest := concatOracle(oracleVarint(1, 0x9083), oracleVarint(2, 1), oracleMessage(4, body))
	if hex.EncodeToString(sender.calls[0].body) != hex.EncodeToString(wantRequest) {
		t.Fatalf("request\n got %x\nwant %x", sender.calls[0].body, wantRequest)
	}
	if sender.calls[0].command != "OidbSvcTrpcTcp.0x9083_1" {
		t.Fatalf("command = %q", sender.calls[0].command)
	}
}

func TestGetEmojiLikesRealServiceDefaultsExplicitZeroAndPaging(t *testing.T) {
	tests := []struct {
		name   string
		params GetEmojiLikesParams
		body   wire.Message
		reply  wire.Message
		want   GetEmojiLikesResult
	}{
		{
			"first page defaults", GetEmojiLikesParams{GroupID: 1, Sequence: 2, EmojiID: "128516"},
			wire.Message{"groupId": uint64(1), "sequence": uint64(2), "emojiType": uint32(1), "emojiId": "128516", "count": uint32(10)},
			wire.Message{}, GetEmojiLikesResult{Users: []EmojiLikeUser{}, Cookie: "", IsLast: true},
		},
		{
			"explicit zero options and continuation", GetEmojiLikesParams{GroupID: 1, Sequence: 2, EmojiID: "x", EmojiType: Ptr(uint32(0)), Count: Ptr(uint32(0)), Cookie: "next"},
			wire.Message{"groupId": uint64(1), "sequence": uint64(2), "emojiId": "x", "cookie": "next"},
			wire.Message{"users": []wire.Message{{"uin": uint64(10001)}}, "cookie": "", "isLast": true},
			GetEmojiLikesResult{Users: []EmojiLikeUser{{UIN: 10001}}, Cookie: "", IsLast: true},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			contractRespond(t, sender, proton.OidbActionsBaseOidb0x9083RespSchema, test.reply)
			got := invokeContract(t, GetEmojiLikes, NewContext(sender), test.params)
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("result = %#v, want %#v", got, test.want)
			}
			checkContractCall(t, sender, proton.OidbActionsBaseOidb0x9083ReqSchema, "OidbSvcTrpcTcp.0x9083_1", 0x9083, 1, false, test.body)
			envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidb0x9083ReqSchema, sender.calls[0].body)
			if err != nil {
				t.Fatal(err)
			}
			if test.params.EmojiType != nil && Uint32(envelope.Body, "emojiType") != *test.params.EmojiType || test.params.Count != nil && Uint32(envelope.Body, "count") != *test.params.Count {
				t.Errorf("explicit options were not preserved: %#v", envelope.Body)
			}
		})
	}
}

func TestFetchReactionSummaryRealServiceRequestAndConversion(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsBaseOidb0x9084RespSchema, wire.Message{
		"entries": []wire.Message{
			{"lastReactionTime": uint64(1779456439), "count": uint32(3), "emojiType": uint32(1), "emojiId": "76"},
			{"lastReactionTime": uint64(1779456962), "count": uint32(1), "emojiType": uint32(2), "emojiId": "124"},
			{"emojiType": uint32(1), "emojiId": "66"},
			{"count": uint32(5), "lastReactionTime": uint64(1700000000)},
		},
	})
	result := invokeContract(t, FetchReactionSummary, NewContext(sender), FetchReactionSummaryParams{GroupID: 1022489779, Sequence: 1730183})
	want := []ReactionSummaryEntry{
		{EmojiID: "76", EmojiType: 1, Count: 3, LastReactionTime: 1779456439},
		{EmojiID: "124", EmojiType: 2, Count: 1, LastReactionTime: 1779456962},
		{EmojiID: "", EmojiType: 1, Count: 5, LastReactionTime: 1700000000},
	}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("summary = %#v, want %#v", result, want)
	}
	checkContractCall(t, sender, proton.OidbActionsBaseOidb0x9084ReqSchema, "OidbSvcTrpcTcp.0x9084_1", 0x9084, 1, false, wire.Message{
		"groupId": uint64(1022489779), "sequence": uint64(1730183), "field12": uint32(1),
	})
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsBaseOidb0x9084ReqSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	if String(envelope.Body, "emojiId") != "" || Uint32(envelope.Body, "emojiType") != 0 || len(Bytes(envelope.Body, "cookie")) != 0 || Uint32(envelope.Body, "count") != 0 {
		t.Errorf("summary filter defaults changed: %#v", envelope.Body)
	}
}
