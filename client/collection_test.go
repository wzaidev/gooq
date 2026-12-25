package client

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/web"
	"github.com/wzaidev/gooq/wire"
)

func collectionPCResponse(t *testing.T, rspBody wire.Message) []byte {
	t.Helper()
	headBytes, err := wire.Marshal(schemas.CollectionWeiyunMsgHeadRspSchema, wire.Message{})
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, err := wire.Marshal(schemas.CollectionWeiyunMsgBodyRspSchema, wire.Message{"rspMsgBody": rspBody})
	if err != nil {
		t.Fatal(err)
	}
	total := 16 + len(headBytes) + len(bodyBytes)
	out := make([]byte, total)
	copy(out[0:4], []byte{0x20, 0x13, 0x03, 0x29})
	copy(out[4:6], []byte{0x00, 0x01})
	binary.BigEndian.PutUint32(out[6:10], uint32(total))
	binary.BigEndian.PutUint32(out[10:14], uint32(len(bodyBytes)))
	copy(out[16:], headBytes)
	copy(out[16+len(headBytes):], bodyBytes)
	return out
}

func collectionPCRequest(t *testing.T, data []byte) (wire.Message, wire.Message) {
	t.Helper()
	bodyLength := int(binary.BigEndian.Uint32(data[10:14]))
	offset := len(data) - bodyLength
	head, err := wire.Unmarshal(schemas.CollectionWeiyunMsgHeadReqSchema, data[16:offset])
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := wire.Unmarshal(schemas.CollectionWeiyunMsgBodyReqSchema, data[offset:])
	if err != nil {
		t.Fatal(err)
	}
	return head, envelope["reqMsgBody"].(wire.Message)
}

func TestPCCollectionWrappers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "uin=90001;vt=27;vi=PSK;appid=1600001602" {
			t.Errorf("cookie = %q", r.Header.Get("Cookie"))
		}
		request, _ := io.ReadAll(r.Body)
		head, reqBody := collectionPCRequest(t, request)
		if head["uin"] != int64(90001) {
			t.Errorf("head uin = %#v", head["uin"])
		}
		switch head["cmd"].(int32) {
		case 20000:
			if _, ok := reqBody["getCollectionList"]; !ok {
				t.Errorf("body = %#v", reqBody)
			}
			_, _ = w.Write(collectionPCResponse(t, wire.Message{
				"getCollectionList": wire.Message{
					"items":      []wire.Message{{"cid": "cid-1", "type": int32(1), "modifyTime": int64(10)}},
					"totalCount": int32(1),
				},
			}))
		case 20020:
			_, _ = w.Write(collectionPCResponse(t, wire.Message{
				"getUserInfo": wire.Message{"totalSpace": int64(100), "usedSpace": int64(20)},
			}))
		case 20009:
			operation := reqBody["addRichMediaCollection"].(wire.Message)
			common := operation["commonInfo"].(wire.Message)
			author := common["author"].(wire.Message)
			if author["numId"] != int64(90001) || author["uid"] != "self" {
				t.Errorf("author = %#v", author)
			}
			if operation["richMediaSummary"].(wire.Message)["brief"] != "hello" {
				t.Errorf("summary = %#v", operation["richMediaSummary"])
			}
			_, _ = w.Write(collectionPCResponse(t, wire.Message{
				"addRichMediaCollection": wire.Message{
					"cid": "created", "modifyTime": int64(55), "shareUrl": "https://share.invalid",
				},
			}))
		default:
			t.Errorf("unexpected cmd %v", head["cmd"])
		}
	}))
	defer server.Close()
	client := newContactTestClient(t, &contactSender{})
	client.Web = web.New(web.Config{
		Cookies: web.StaticCookies{"weiyun.com": {"p_skey": "PSK"}}, HTTPClient: server.Client(),
		Endpoints: web.Endpoints{CollectionURL: server.URL + "/collector.fcg"},
		Now:       func() time.Time { return time.UnixMilli(1234) },
	})
	descending := web.CollectionOrderTypeDescending
	page, err := client.FetchCollectionItems(context.Background(), web.CollectionFetchOptions{OrderType: &descending})
	if err != nil || len(page.Items) != 1 || page.Items[0].CID != "cid-1" || page.Items[0].Type != web.CollectionTypeText {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	quota, err := client.FetchCollectionUserInfo(context.Background())
	if err != nil || quota.TotalSpace != 100 || quota.UsedSpace != 20 {
		t.Fatalf("quota = %+v, err = %v", quota, err)
	}
	created, err := client.CreateCollectionTextItem(context.Background(), "hello", web.CollectionTextCreateOptions{Title: "T"})
	if err != nil || created.CID != "created" || created.ModifyTime != 55 || created.ShareURL != "https://share.invalid" {
		t.Fatalf("created = %+v, err = %v", created, err)
	}
	if _, err := client.CreateCollectionMediaItem(context.Background(), web.CollectionMediaAttachment{Kind: web.CollectionMediaKindFile}, 0); !errors.Is(err, web.ErrCollectionMediaUploadUnsupported) {
		t.Fatalf("media err = %v", err)
	}
}

func TestPCCollectionEmptyAndUnconfigured(t *testing.T) {
	client := &PCClient{}
	if contents, err := client.FetchCollectionContents(context.Background(), nil); err != nil || contents == nil || len(contents) != 0 {
		t.Fatalf("contents=%#v err=%v", contents, err)
	}
	if full, err := client.FetchCollectionFullItems(context.Background(), []string{}); err != nil || full == nil || len(full) != 0 {
		t.Fatalf("full=%#v err=%v", full, err)
	}
	if deleted, err := client.DeleteCollectionItems(context.Background(), nil); err != nil || deleted == nil || deleted.Results == nil || len(deleted.Results) != 0 {
		t.Fatalf("deleted=%#v err=%v", deleted, err)
	}
	if _, err := client.FetchCollectionUserInfo(context.Background()); err == nil {
		t.Fatal("reached collection API without a web client")
	}
}
