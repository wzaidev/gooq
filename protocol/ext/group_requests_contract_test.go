package ext

import (
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestFetchGroupRequestsRealServiceFilteredPageRequest(t *testing.T) {
	sender := successfulSender()
	invokeContract(t, FetchGroupRequests, NewContext(sender), FetchGroupRequestsParams{Filtered: true, Count: Ptr(uint32(25)), Cursor: 99})
	checkContractCall(t, sender, proton.OidbActionsBaseOidbGroupRequestListSchema, "OidbSvcTrpcTcp.0x10c0_2", 0x10c0, 2, true, wire.Message{
		"count": uint32(25), "field2": uint64(99),
	})
}

func TestFetchGroupRequestsByUIDRealServicePageAndRawResponse(t *testing.T) {
	body := wire.Message{
		"requests": []wire.Message{{
			"sequence": uint64(7), "eventType": uint32(1), "state": uint32(1),
			"group":  wire.Message{"groupUin": uint32(12345), "groupName": "group"},
			"target": wire.Message{"uid": "u_target", "name": "target"}, "comment": "join",
		}},
		"newLatestSeq": uint64(8),
	}
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbOidbSvcTrpcTcp0x10C0ResponseSchema, body)
	got := invokeContract(t, FetchGroupRequestsByUID, NewContext(sender), FetchGroupRequestsParams{Count: Ptr(uint32(0)), Cursor: 6})
	if !reflect.DeepEqual(got, body) {
		t.Errorf("raw response = %#v, want %#v", got, body)
	}
	envelope := checkContractCall(t, sender, proton.OidbActionsBaseOidbGroupRequestListSchema, "OidbSvcTrpcTcp.0x10c0_1", 0x10c0, 1, false, wire.Message{
		"field2": uint64(6),
	})
	if Uint32(envelope.Body, "count") != 0 {
		t.Errorf("explicit zero page count = %d", Uint32(envelope.Body, "count"))
	}
}

func TestGroupRequestNotifyTypeMapping(t *testing.T) {
	want := map[uint32]uint32{
		0: 0, 1: 7, 2: 1, 3: 8, 6: 9, 7: 10, 8: 16, 10: 2, 11: 3, 12: 4,
		13: 11, 15: 12, 16: 13, 17: 14, 19: 15, 22: 5, 35: 6, 100: 17,
	}
	for event, notify := range want {
		got, ok := GroupRequestNotifyType(event)
		if !ok || got != notify {
			t.Errorf("GroupRequestNotifyType(%d) = %d, %v; want %d, true", event, got, ok, notify)
		}
	}
	if got, ok := GroupRequestNotifyType(4); ok || got != 0 {
		t.Errorf("unknown mapping = %d, %v", got, ok)
	}
}
