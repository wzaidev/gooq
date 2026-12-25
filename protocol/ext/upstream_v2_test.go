package ext

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/wzaidev/gooq/wire"
)

func TestFriendCategoryServicesWireContracts(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, pullFriendCategoriesRespSchema, wire.Message{"categories": []wire.Message{
		{"id": uint64(2), "name": "B", "sortId": uint64(20)},
		{"id": uint64(1), "name": "A", "sortId": uint64(10)},
	}})
	categories := invokeContract(t, FetchFriendCategories, NewContext(sender), NoInput{})
	if len(categories) != 2 || categories[0].Name != "A" || categories[1].ID != 2 {
		t.Fatalf("categories = %#v", categories)
	}
	checkContractCall(t, sender, pullFriendCategoriesRespSchema, "OidbSvcTrpcTcp.0x1121_1", 0x1121, 1, false, wire.Message{})

	sender = successfulSender()
	contractRespond(t, sender, addFriendCategoryRespSchema, wire.Message{"groupInfo": wire.Message{"id": uint64(9), "name": "Friends", "sortId": uint64(3)}})
	created := invokeContract(t, CreateFriendCategory, NewContext(sender), CreateFriendCategoryParams{Name: "Friends", SortID: 3})
	if created.ID != 9 || created.Name != "Friends" || created.SortID != 3 {
		t.Fatalf("created = %#v", created)
	}
	checkContractCall(t, sender, addFriendCategoryReqSchema, "OidbSvcTrpcTcp.0x1124_1", 0x1124, 1, false, wire.Message{"name": "Friends", "sortId": uint64(3)})

	sender = successfulSender()
	invokeContract(t, DeleteFriendCategory, NewContext(sender), DeleteFriendCategoryParams{CategoryID: 9})
	checkContractCall(t, sender, deleteFriendCategoryReqSchema, "OidbSvcTrpcTcp.0x1125_1", 0x1125, 1, false, wire.Message{"id": uint64(9)})

	sender = successfulSender()
	name := "Renamed"
	sortID := uint32(7)
	invokeContract(t, UpdateFriendCategories, NewContext(sender), UpdateFriendCategoriesParams{Items: []UpdateFriendCategoryItem{{ID: 9, Name: &name, SortID: &sortID}}})
	checkContractCall(t, sender, updateFriendCategoriesReqSchema, "OidbSvcTrpcTcp.0x1126_1", 0x1126, 1, false, wire.Message{"items": []wire.Message{{"id": uint64(9), "name": "Renamed", "sortId": uint64(7)}}})
}

func TestSetFriendDoNotDisturbAndPtloginContracts(t *testing.T) {
	sender := successfulSender()
	invokeContract(t, SetFriendDoNotDisturb, NewContext(sender), SetFriendDoNotDisturbParams{
		FriendUID: "u_friend", IsDoNotDisturb: true, TimestampMillis: 1700000000123,
	})
	value := make([]byte, 8)
	binary.BigEndian.PutUint32(value[:4], 1700000000)
	binary.BigEndian.PutUint32(value[4:], 0xffffffff)
	checkContractCall(t, sender, setFriendDoNotDisturbReqSchema, "OidbSvcTrpcTcp.0x5d6_19", 0x5d6, 19, false, wire.Message{
		"type": uint32(1),
		"info": wire.Message{"friendUid": "u_friend", "field400": wire.Message{"field1": uint32(13579), "value": value}},
	})

	sender = successfulSender()
	invokeContract(t, SetFriendDoNotDisturb, NewContext(sender), SetFriendDoNotDisturbParams{FriendUID: "u_friend", IsDoNotDisturb: false})
	checkContractCall(t, sender, setFriendDoNotDisturbReqSchema, "OidbSvcTrpcTcp.0x5d6_19", 0x5d6, 19, false, wire.Message{
		"type": uint32(1),
		"info": wire.Message{"friendUid": "u_friend", "field400": wire.Message{"field1": uint32(13579)}},
	})

	sender = successfulSender()
	contractRespond(t, sender, fetchPtloginCipherRespSchema, wire.Message{"flag": uint32(1), "aesKey": []byte{1, 2}, "cipherTicket": []byte{3, 4}})
	cipher := invokeContract(t, FetchPtloginCipher, NewContext(sender), NoInput{})
	if !bytes.Equal(cipher.AESKey, []byte{1, 2}) || !bytes.Equal(cipher.CipherTicket, []byte{3, 4}) {
		t.Fatalf("cipher = %#v", cipher)
	}
	checkContractCall(t, sender, fetchPtloginCipherReqSchema, "OidbSvcTrpcTcp.0x773_0", 0x773, 0, false, wire.Message{"flag": uint32(255)})
}

func TestMarketFacePackagesAndKeys(t *testing.T) {
	sender := successfulSender()
	deps := NewContext(sender)
	deps.Identity = &testIdentity{uin: 10001}
	response := wire.Message{
		"subCmd": uint32(2),
		"fetchTabRsp": wire.Message{
			"timeStamp": uint32(1234), "segmentFlag": int32(5),
			"ordinaryTabs": []wire.Message{{"tabId": uint32(1), "tabName": "normal", "expireTime": uint32(99), "flags": int32(3), "wordingId": int32(4)}},
			"magicTabs":    []wire.Message{{"tabId": uint32(2), "tabName": "magic"}},
			"smallTabs":    []wire.Message{{"tabId": uint32(3), "tabName": "small"}},
		},
	}
	encoded, err := wire.Marshal(marketResponseSchema, response)
	if err != nil {
		t.Fatal(err)
	}
	sender.result.ResponseData = encoded
	got, err := FetchMarketFacePackages(context.Background(), deps, FetchMarketFacePackagesParams{TimeStamp: 12, SegmentFlag: 3, PlatformID: 1031, AppVersion: "3.2.36-55123"})
	if err != nil {
		t.Fatal(err)
	}
	if got.TimeStamp != 1234 || got.SegmentFlag != 5 || len(got.Packages) != 3 || got.Packages[0].TabType != MarketFaceTabNormal || got.Packages[1].TabType != MarketFaceTabMagic || got.Packages[2].TabType != MarketFaceTabSmall {
		t.Fatalf("market packages = %#v", got)
	}
	call := sender.calls[0]
	if call.command != MarketEmoticonCommand {
		t.Fatalf("command = %q", call.command)
	}
	request, err := wire.Unmarshal(marketRequestSchema, call.body)
	if err != nil || Uint32(request, "subCmd") != 2 || Uint64(request, "uin") != 10001 || Uint32(request, "platId") != 1031 || Uint32(Message(request, "fetchTabReq"), "timeStamp") != 12 {
		t.Fatalf("request = %#v err=%v", request, err)
	}

	sender = successfulSender()
	deps = NewContext(sender)
	deps.Identity = &testIdentity{uin: 10001}
	encoded, _ = wire.Marshal(marketResponseSchema, wire.Message{
		"subCmd": uint32(3), "fetchKeyRsp": wire.Message{"keys": []string{"k1", "k2"}},
	})
	sender.result.ResponseData = encoded
	keys, err := FetchMarketFaceKeys(context.Background(), deps, FetchMarketFaceKeysParams{EmojiPackageID: 7, EmojiIDs: []string{"a", "b"}, AppVersion: "3.2.36-55123"})
	if err != nil || len(keys) != 2 || keys[0] != "k1" || keys[1] != "k2" {
		t.Fatalf("keys=%v err=%v", keys, err)
	}
}
