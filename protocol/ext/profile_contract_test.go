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

func TestSetInputStatusRealService(t *testing.T) {
	sender := successfulSender()
	invokeContract(t, SetInputStatus, contractDeps(sender), SetInputStatusParams{UserID: 10001, EventType: 7})
	envelope := checkContractCall(t, sender, proton.OidbActionsBaseOidb0xcd4ReqSchema, "OidbSvcTrpcTcp.0xcd4_1", 0xcd4, 1, false, wire.Message{
		"reqBody": wire.Message{"uid": "u_10001", "eventType": uint32(7)},
	})
	if Uint32(Message(envelope.Body, "reqBody"), "chatType") != 0 {
		t.Error("chatType default changed")
	}

	empty := successfulSender()
	deps := contractDeps(empty)
	deps.ResolveUID = func(context.Context, uint64, *uint64) (string, error) { return "", nil }
	_, err := SetInputStatus.Invoke(context.Background(), deps, SetInputStatusParams{UserID: 10001, EventType: 1})
	checkContractError(t, err, "target uid not found")
	if len(empty.calls) != 0 {
		t.Fatal("unresolved input status sent a packet")
	}
}

func TestSetProfileRealServiceNoOpAndExplicitEmptyValues(t *testing.T) {
	t.Run("all nil is a local no-op", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, SetProfile, NewContext(sender), SetProfileParams{})
		if len(sender.calls) != 0 {
			t.Fatal("empty profile mutation sent a packet")
		}
	})

	t.Run("empty strings and zero sex are updates not no-ops", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, SetProfile, contractDeps(sender), SetProfileParams{Nickname: Ptr(""), PersonalNote: Ptr(""), Sex: Ptr(uint64(0))})
		checkContractCall(t, sender, proton.OidbActionsBaseOidbSetProfileSchema, "OidbSvcTrpcTcp.0x112a_2", 0x112a, 2, false, wire.Message{
			"uin":            uint64(10001),
			"stringProfiles": []wire.Message{{"fieldId": uint32(20002)}, {"fieldId": uint32(102)}},
			"intProfiles":    []wire.Message{{"fieldId": uint32(20009)}},
		})
	})

	t.Run("ordinary values keep field order", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, SetProfile, contractDeps(sender), SetProfileParams{Nickname: Ptr("Foo"), PersonalNote: Ptr("Bar"), Sex: Ptr(uint64(1))})
		checkContractCall(t, sender, proton.OidbActionsBaseOidbSetProfileSchema, "OidbSvcTrpcTcp.0x112a_2", 0x112a, 2, false, wire.Message{
			"uin":            uint64(10001),
			"stringProfiles": []wire.Message{{"fieldId": uint32(20002), "value": "Foo"}, {"fieldId": uint32(102), "value": "Bar"}},
			"intProfiles":    []wire.Message{{"fieldId": uint32(20009), "value": uint64(1)}},
		})
	})
}

func TestSetSelfLongNickRealServiceAndClearingByteOracle(t *testing.T) {
	t.Run("ordinary", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, SetSelfLongNick, contractDeps(sender), SetSelfLongNickParams{LongNick: "hello world"})
		checkContractCall(t, sender, proton.OidbActionsBaseOidb0x112aReqSchema, "OidbSvcTrpcTcp.0x112a_2", 0x112a, 2, false, wire.Message{
			"uin": uint64(10001), "profile": wire.Message{"tag": uint32(102), "value": "hello world"},
		})
	})

	t.Run("clear signature preserves profile and omits scalar value", func(t *testing.T) {
		sender := successfulSender()
		invokeContract(t, SetSelfLongNick, contractDeps(sender), SetSelfLongNickParams{LongNick: ""})
		const captured = "08aa221002220708914e12020866"
		if hex.EncodeToString(sender.calls[0].body) != captured {
			t.Fatalf("request\n got %x\nwant %s", sender.calls[0].body, captured)
		}
		checkContractCall(t, sender, proton.OidbActionsBaseOidb0x112aReqSchema, "OidbSvcTrpcTcp.0x112a_2", 0x112a, 2, false, wire.Message{
			"uin": uint64(10001), "profile": wire.Message{"tag": uint32(102)},
		})
	})
}

func fullLikeResponse() wire.Message {
	return wire.Message{"userLikeInfos": []wire.Message{{
		"uid": "u", "time": uint32(1700000000),
		"favoriteInfo": wire.Message{
			"totalCount": uint32(5), "lastTime": uint32(1), "todayCount": uint32(1),
			"userInfos": []wire.Message{{"uid": "favorite-user", "nick": "收藏者", "count": uint32(3)}},
		},
		"voteInfo": wire.Message{
			"totalCount": uint32(7), "newCount": uint32(2), "newNearbyCount": uint32(1), "lastVisitTime": uint32(2),
			"userInfos": []wire.Message{{
				"uid": "vote-user", "src": uint32(4), "latestTime": uint32(3), "count": uint32(2), "giftCount": uint32(1),
				"customId": uint32(5), "lastCharged": uint32(6), "availableCount": uint32(7), "todayVotedCount": uint32(8),
				"nick": "点赞者", "gender": uint32(1), "age": uint32(20), "isFriend": true, "isVip": true, "isSvip": false,
			}},
		},
	}}}
}

func TestGetLikeRealServiceOtherUserPaginationAndConversion(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsBaseOidb0x7edRespSchema, fullLikeResponse())
	deps := contractDeps(sender)
	deps.Identity.(*testIdentity).uins = map[string]uint64{"favorite-user": 20003, "vote-user": 12345}
	other := uint64(99999)
	got := invokeContract(t, GetLike, deps, GetLikeParams{UserID: &other, Start: Ptr(uint32(5)), Limit: Ptr(uint32(50))})
	checkContractCall(t, sender, proton.OidbActionsBaseOidb0x7edReqSchema, "OidbSvcTrpcTcp.0x7ed_12", 0x7ed, 12, false, wire.Message{
		"targetUids": []string{"u_99999"}, "basic": uint32(1), "vote": uint32(1), "userProfile": uint32(1), "start": uint32(5), "limit": uint32(50),
	})
	if got.UID != "u" || got.Time != 1700000000 || got.FavoriteInfo.TotalCount != 5 || got.FavoriteInfo.LastTime != 1 || got.FavoriteInfo.TodayCount != 1 || got.VoteInfo.TotalCount != 7 || got.VoteInfo.NewCount != 2 || got.VoteInfo.NewNearbyCount != 1 || got.VoteInfo.LastVisitTime != 2 {
		t.Errorf("like summary = %#v", got)
	}
	favorite := []ProfileLikeUserInfo{{UID: "favorite-user", UIN: 20003, Count: 3, Nick: "收藏者"}}
	if !reflect.DeepEqual(got.FavoriteInfo.UserInfos, favorite) {
		t.Errorf("favorite users = %#v, want %#v", got.FavoriteInfo.UserInfos, favorite)
	}
	vote := []ProfileLikeUserInfo{{
		UID: "vote-user", UIN: 12345, Src: 4, LatestTime: 3, Count: 2, GiftCount: 1, CustomID: 5, LastCharged: 6,
		BAvailableCnt: 7, BTodayVotedCnt: 8, Nick: "点赞者", Gender: 1, Age: 20, IsFriend: true, IsVIP: true, IsSVIP: false,
	}}
	if !reflect.DeepEqual(got.VoteInfo.UserInfos, vote) {
		t.Errorf("vote users = %#v, want %#v", got.VoteInfo.UserInfos, vote)
	}
}

func TestGetLikeRealServiceSelfDefaultsAndCachedUID(t *testing.T) {
	for _, explicitSelf := range []bool{false, true} {
		t.Run(map[bool]string{false: "omitted self", true: "explicit self"}[explicitSelf], func(t *testing.T) {
			sender := successfulSender()
			contractRespond(t, sender, proton.OidbActionsBaseOidb0x7edRespSchema, wire.Message{"userLikeInfos": []wire.Message{{"uid": "u_self", "favoriteInfo": wire.Message{}, "voteInfo": wire.Message{}}}})
			deps := contractDeps(sender)
			params := GetLikeParams{}
			if explicitSelf {
				params.UserID = Ptr(uint64(10001))
			}
			got := invokeContract(t, GetLike, deps, params)
			if got.UID != "u_self" {
				t.Errorf("uid = %q", got.UID)
			}
			envelope := checkContractCall(t, sender, proton.OidbActionsBaseOidb0x7edReqSchema, "OidbSvcTrpcTcp.0x7ed_13", 0x7ed, 13, false, wire.Message{
				"targetUids": []string{"u_self"}, "basic": uint32(1), "vote": uint32(1), "userProfile": uint32(1), "limit": uint32(10),
			})
			if Uint32(envelope.Body, "start") != 0 || Uint32(envelope.Body, "favorite") != 0 {
				t.Errorf("self defaults = %#v", envelope.Body)
			}
		})
	}
}

type contractResolutionIdentity struct {
	*testIdentity
	calls []string
	err   error
}

func (i *contractResolutionIdentity) ResolveUIN(_ context.Context, uid string) (uint64, bool, error) {
	i.calls = append(i.calls, uid)
	if i.err != nil {
		return 0, false, i.err
	}
	if uid == "shared-uid" {
		return 30003, true, nil
	}
	return 0, false, nil
}

func TestGetLikeRealServiceBackfillsUnresolvedUINOncePerUID(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsBaseOidb0x7edRespSchema, wire.Message{"userLikeInfos": []wire.Message{{
		"uid":          "u_self",
		"favoriteInfo": wire.Message{"userInfos": []wire.Message{{"uid": "shared-uid", "nick": "收藏"}}},
		"voteInfo":     wire.Message{"userInfos": []wire.Message{{"uid": "shared-uid", "nick": "点赞"}, {"uid": "miss-uid"}}},
	}}})
	identity := &contractResolutionIdentity{testIdentity: &testIdentity{uin: 10001, selfUID: "u_self", uins: map[string]uint64{}}}
	deps := contractDeps(sender)
	deps.Identity = identity
	got := invokeContract(t, GetLike, deps, GetLikeParams{})
	if !reflect.DeepEqual(identity.calls, []string{"miss-uid", "shared-uid"}) && !reflect.DeepEqual(identity.calls, []string{"shared-uid", "miss-uid"}) {
		t.Errorf("ResolveUIN calls = %#v, want once for each unresolved UID", identity.calls)
	}
	if got.FavoriteInfo.UserInfos[0].UIN != 30003 || got.VoteInfo.UserInfos[0].UIN != 30003 || got.VoteInfo.UserInfos[1].UIN != 0 {
		t.Errorf("backfilled users = %#v / %#v", got.FavoriteInfo.UserInfos, got.VoteInfo.UserInfos)
	}
}

func TestGetLikeRealServiceCacheHitAndResponseErrors(t *testing.T) {
	t.Run("cache hit needs no network UIN resolution", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsBaseOidb0x7edRespSchema, wire.Message{"userLikeInfos": []wire.Message{{
			"uid": "u_self", "voteInfo": wire.Message{"userInfos": []wire.Message{{"uid": "u_cached", "nick": "点赞者"}}},
		}}})
		identity := &contractResolutionIdentity{testIdentity: &testIdentity{uin: 10001, selfUID: "u_self", uins: map[string]uint64{"u_cached": 20002}}}
		deps := contractDeps(sender)
		deps.Identity = identity
		got := invokeContract(t, GetLike, deps, GetLikeParams{})
		if len(identity.calls) != 0 || got.VoteInfo.UserInfos[0].UIN != 20002 {
			t.Errorf("calls=%v user=%#v", identity.calls, got.VoteInfo.UserInfos[0])
		}
	})

	for _, test := range []struct {
		name string
		body wire.Message
		want string
	}{
		{"empty infos", wire.Message{}, "get profile like info empty"},
		{"missing user uid", wire.Message{"userLikeInfos": []wire.Message{{"uid": "u", "voteInfo": wire.Message{"userInfos": []wire.Message{{"nick": "broken"}}}}}}, "get profile like user uid missing"},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			contractRespond(t, sender, proton.OidbActionsBaseOidb0x7edRespSchema, test.body)
			_, err := GetLike.Invoke(context.Background(), contractDeps(sender), GetLikeParams{})
			checkContractError(t, err, test.want)
		})
	}

	t.Run("backfill error remains visible", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsBaseOidb0x7edRespSchema, wire.Message{"userLikeInfos": []wire.Message{{
			"uid": "u_self", "voteInfo": wire.Message{"userInfos": []wire.Message{{"uid": "miss-uid"}}},
		}}})
		expected := errors.New("uin lookup failed")
		identity := &contractResolutionIdentity{testIdentity: &testIdentity{uin: 10001, selfUID: "u_self", uins: map[string]uint64{}}, err: expected}
		deps := contractDeps(sender)
		deps.Identity = identity
		_, err := GetLike.Invoke(context.Background(), deps, GetLikeParams{})
		if !errors.Is(err, expected) {
			t.Errorf("error = %v", err)
		}
	})
}
