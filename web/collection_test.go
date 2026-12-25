package web

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func collectionTestResponse(t *testing.T, retCode int32, message string, items []wire.Message, reachedBottom uint32) []byte {
	t.Helper()
	head := wire.Message{"retMsg": message, wire.UnknownKey: []wire.UnknownField{{Number: 1, Wire: 2, Value: []byte("response")}}}
	if retCode != 0 {
		head["retCode"] = retCode
	}
	headBytes, err := wire.Marshal(schemas.CollectionCollectionResponseHeadSchema, head)
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, err := wire.Marshal(schemas.CollectionCollectionResponseBodySchema, wire.Message{
		"operation": wire.Message{"getCollectionList": wire.Message{"items": items, "totalCount": uint32(len(items)), "reachedBottom": reachedBottom}},
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := encodeCollectionEnvelope(headBytes, bodyBytes)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func decodeCollectionRequest(t *testing.T, data []byte) (wire.Message, wire.Message) {
	t.Helper()
	if len(data) <= 16 || string(data[:4]) != string(collectionMagic) || int(binary.BigEndian.Uint32(data[6:10])) != len(data) {
		t.Fatalf("invalid request envelope %x", data)
	}
	bodyLength := int(binary.BigEndian.Uint32(data[10:14]))
	offset := len(data) - bodyLength
	head, err := wire.Unmarshal(schemas.CollectionCollectionRequestHeadSchema, data[16:offset])
	if err != nil {
		t.Fatal(err)
	}
	body, err := wire.Unmarshal(schemas.CollectionCollectionRequestBodySchema, data[offset:])
	if err != nil {
		t.Fatal(err)
	}
	operation := body["operation"].(wire.Message)
	return head, operation["getCollectionList"].(wire.Message)
}

func TestCollectionListWireAndMapping(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "collector.weiyun.com" || r.Header.Get("Range") != "bytes=0-" || r.Header.Get("Cookie") != "uin=10001;vt=27;vi=PSK;appid=5004" {
			t.Errorf("host=%q headers=%v", r.Host, r.Header)
		}
		request, _ := io.ReadAll(r.Body)
		head, body := decodeCollectionRequest(t, request)
		if head["uin"] != uint64(10001) || head["operationId"] != uint32(20000) || head["ticket"] != "PSK" || body["timeStamp"] != uint64(^uint64(0)) {
			t.Errorf("head=%v body=%v", head, body)
		}
		item := wire.Message{
			"cid": "cid-1", "type": uint32(2), "author": wire.Message{"type": uint32(2), "numId": uint64(123), "groupId": uint64(456)},
			"category": uint32(4), "createTime": uint64(1000), "collectTime": uint64(1100), "modifyTime": uint64(1200), "sequence": uint64(1300),
			"summary": wire.Message{"linkSummary": wire.Message{"url": "https://example.invalid", "brief": "Candy summary", "picList": []wire.Message{{"url": "cover", "field6": uint32(1280)}}}},
		}
		_, _ = w.Write(collectionTestResponse(t, 0, "", []wire.Message{item}, 1))
	}))
	defer server.Close()
	result, err := testClient(server.URL).GetCollectionList(context.Background(), "10001", CollectionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	items := result.CollectionSearchList.CollectionItemList
	if len(items) != 1 || items[0].CID != "cid-1" || items[0].Author.NumID != "123" || result.CollectionSearchList.BottomTimeStamp != "1200" {
		t.Fatalf("result=%+v", result)
	}
	link := items[0].Summary["linkSummary"].(JSONObject)
	if link["brief"] != "Candy summary" || items[0].Summary["richMediaSummary"] != nil {
		t.Fatalf("summary=%v", items[0].Summary)
	}
}

func TestCollectionFilteredPagination(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		request, _ := io.ReadAll(r.Body)
		_, body := decodeCollectionRequest(t, request)
		if calls == 1 {
			item := wire.Message{"cid": "other", "author": wire.Message{}, "category": uint32(2), "modifyTime": uint64(1200)}
			_, _ = w.Write(collectionTestResponse(t, 0, "", []wire.Message{item}, 0))
			return
		}
		if body["timeStamp"] != uint64(1200) {
			t.Errorf("cursor=%v", body["timeStamp"])
		}
		item := wire.Message{"cid": "match", "author": wire.Message{}, "category": uint32(4), "modifyTime": uint64(900)}
		_, _ = w.Write(collectionTestResponse(t, 0, "", []wire.Message{item}, 1))
	}))
	defer server.Close()
	result, err := testClient(server.URL).GetCollectionList(context.Background(), "10001", CollectionOptions{Category: 4, Count: 1})
	if err != nil || calls != 2 || len(result.CollectionSearchList.CollectionItemList) != 1 || result.CollectionSearchList.HasMore {
		t.Fatalf("calls=%d result=%+v err=%v", calls, result, err)
	}
}

func TestCollectionUINRequiresCanonicalPositiveDecimal(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
	defer server.Close()
	client := testClient(server.URL)
	for _, uin := range []string{"", "0", "00", "01", "+1", "-1", " 1", "1 ", "1\n", "1.0", "1e3", "１２", "18446744073709551616"} {
		_, err := client.GetCollectionList(context.Background(), uin, CollectionOptions{})
		if err == nil || !strings.Contains(err.Error(), "collection uin must be a positive uint64") {
			t.Errorf("uin=%q err=%v", uin, err)
		}
	}
	if calls != 0 {
		t.Fatalf("invalid UINs caused %d requests", calls)
	}
}

func TestCollectionFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("empty") != "" {
			_, _ = w.Write(collectionTestResponse(t, 0, "", nil, 0))
			return
		}
		_, _ = w.Write(collectionTestResponse(t, -17, "denied", nil, 1))
	}))
	defer server.Close()
	client := testClient(server.URL)
	_, err := client.GetCollectionList(context.Background(), "10001", CollectionOptions{})
	if err == nil || !strings.Contains(err.Error(), "collection service error -17: denied") {
		t.Fatalf("service err=%v", err)
	}
	_, err = client.GetCollectionList(context.Background(), "10001", CollectionOptions{Count: 501})
	if err == nil {
		t.Fatal("accepted excessive count")
	}
	client.endpoints.CollectionURL = server.URL + "/collector.fcg?empty=1"
	_, err = client.GetCollectionList(context.Background(), "10001", CollectionOptions{Category: 4, Count: 1})
	if err == nil || !strings.Contains(err.Error(), "made no progress") {
		t.Fatalf("pagination err=%v", err)
	}
}
