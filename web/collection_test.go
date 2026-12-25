package web

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func collectionTestFrame(t *testing.T, head, rspBody wire.Message) []byte {
	t.Helper()
	headBytes, err := wire.Marshal(schemas.CollectionWeiyunMsgHeadRspSchema, head)
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, err := wire.Marshal(schemas.CollectionWeiyunMsgBodyRspSchema, wire.Message{"rspMsgBody": rspBody})
	if err != nil {
		t.Fatal(err)
	}
	frame, err := encodeCollectionEnvelope(headBytes, bodyBytes)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func collectionTestResponse(t *testing.T, retCode int32, retMsg, promptMsg string, rspBody wire.Message) []byte {
	t.Helper()
	head := wire.Message{"retMsg": retMsg, "promptMsg": promptMsg}
	if retCode != 0 {
		head["retCode"] = retCode
	}
	return collectionTestFrame(t, head, rspBody)
}

func decodeCollectionTestRequest(t *testing.T, data []byte) (wire.Message, wire.Message) {
	t.Helper()
	if len(data) <= collectionHeaderSize || string(data[:4]) != string(collectionMagic) ||
		string(data[4:6]) != string(collectionVersion) ||
		int(binary.BigEndian.Uint32(data[6:10])) != len(data) ||
		binary.BigEndian.Uint16(data[14:16]) != 0 {
		t.Fatalf("invalid request frame %x", data)
	}
	bodyLength := int(binary.BigEndian.Uint32(data[10:14]))
	if bodyLength <= 0 || bodyLength >= len(data)-collectionHeaderSize {
		t.Fatalf("invalid body length %d for frame %x", bodyLength, data)
	}
	offset := len(data) - bodyLength
	head, err := wire.Unmarshal(schemas.CollectionWeiyunMsgHeadReqSchema, data[collectionHeaderSize:offset])
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := wire.Unmarshal(schemas.CollectionWeiyunMsgBodyReqSchema, data[offset:])
	if err != nil {
		t.Fatal(err)
	}
	reqBody, ok := envelope["reqMsgBody"].(wire.Message)
	if !ok {
		t.Fatalf("missing reqMsgBody in %#v", envelope)
	}
	return head, reqBody
}

func collectionTestOperation(t *testing.T, reqBody wire.Message, key string) wire.Message {
	t.Helper()
	if len(reqBody) != 1 {
		t.Fatalf("reqBody has %d operations, want only %q: %#v", len(reqBody), key, reqBody)
	}
	operation, ok := reqBody[key].(wire.Message)
	if !ok {
		t.Fatalf("missing operation %q in %#v", key, reqBody)
	}
	return operation
}

func collectionTestPic() wire.Message {
	return wire.Message{
		"uri": "https://pic.invalid/a", "md5": []byte{0xab, 0xcd}, "sha1": []byte{0x01, 0x23, 0x45},
		"name": "a.png", "note": "note", "width": int32(640), "height": int32(480),
		"size": int32(1234), "type": int32(2),
		"owner": wire.Message{"type": int32(1), "numId": int64(10001), "uid": "owner-uid"},
		"picId": "pic-id",
	}
}

func collectionTestFile() wire.Message {
	return wire.Message{
		"src": int32(3), "uid": int64(40004), "bid": int32(5), "fid": "fid-1",
		"name": "file.bin", "size": int64(9999), "md5": []byte{0xfe, 0xdc},
		"sha1": []byte{0xba, 0x98}, "category": int32(2), "ntUid": "nt-uid",
	}
}

func TestCollectionFetchItemsWireAndMapping(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost || r.URL.Path != "/collector.fcg" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		if r.Host != "collector.weiyun.com" || r.Header.Get("Range") != "bytes=0-" ||
			r.Header.Get("Content-Type") != "application/octet-stream" ||
			r.Header.Get("Cookie") != "uin=10001;vt=27;vi=PSK;appid=1600001602" {
			t.Errorf("host=%q headers=%v", r.Host, r.Header)
		}
		request, _ := io.ReadAll(r.Body)
		head, reqBody := decodeCollectionTestRequest(t, request)
		wantHead := wire.Message{
			"uin": int64(10001), "seq": int32(1), "type": int32(1), "cmd": int32(20000),
			"appId": int32(1600001602), "version": int32(1552), "netType": int32(4),
			"loginType": int32(27), "loginKey": "PSK", "majorVersion": int32(8), "minorVersion": int32(9),
		}
		if !reflect.DeepEqual(head, wantHead) {
			t.Errorf("head = %#v, want %#v", head, wantHead)
		}
		operation := collectionTestOperation(t, reqBody, "getCollectionList")
		wantOperation := wire.Message{
			"type": int32(0), "category": int32(0), "filter": int32(0), "startTime": int64(-1),
			"orderType": int32(2), "endTime": int64(0), "count": int32(50),
			"reqSource": int32(1), "status": int32(0),
		}
		if !reflect.DeepEqual(operation, wantOperation) {
			t.Errorf("operation = %#v, want %#v", operation, wantOperation)
		}
		summary := wire.Message{
			"textSummary": wire.Message{"brief": "brief", "hasEmoji": true},
			"linkSummary": wire.Message{
				"url": "https://link.invalid", "title": "link", "publisher": "pub", "brief": "link brief",
				"picList": []wire.Message{collectionTestPic()}, "type": int32(4), "resourceUrl": "https://res.invalid",
			},
			"gallerySummary": wire.Message{"picList": []wire.Message{collectionTestPic()}, "notes": "gallery notes"},
			"audioSummary":   wire.Message{"duration": int32(31), "stt": "stt text", "note": "audio note"},
			"videoSummary": wire.Message{
				"title": "video", "duration": int32(61), "format": int32(2), "category": int32(3),
				"previewType": int32(1), "previewPicInfo": collectionTestPic(),
				"storeType": int32(5), "storeFileInfo": collectionTestFile(),
			},
			"fileSummary": wire.Message{"fileInfo": collectionTestFile(), "srcFileInfo": collectionTestFile()},
			"locationSummary": wire.Message{
				"name": "place", "latitude": 12.5, "longitude": -34.25, "altitude": 56.75,
				"address": "addr", "note": "loc note",
			},
			"richMediaSummary": wire.Message{
				"title": "rich", "subTitle": "sub", "brief": "rich brief",
				"picList": []wire.Message{collectionTestPic()}, "contentType": int32(1),
				"originalUri": "https://orig.invalid", "publisher": "rich pub", "richMediaVersion": int32(7),
			},
		}
		item := wire.Message{
			"cid": "cid-1", "type": int32(8), "status": int32(1),
			"author": wire.Message{
				"type": int32(1), "numId": int64(123), "strId": "str", "groupId": int64(456),
				"groupName": "group", "uid": "uid-123",
			},
			"bid": int32(5), "subBid": int32(2), "ext": "ext", "category": int32(4),
			"createTime": int64(1000), "collectTime": int64(1100), "modifyTime": int64(1200), "sequence": int64(1300),
			"bizKey": "biz", "bizDataList": []string{"one", "two"}, "summary": summary,
			"isFavorite": true, "extTime": int64(1400), "shareUrl": "https://share.invalid",
			"shareStatus": int32(6), "customGroupId": int32(7), "securityBeat": int32(1), "qzoneUgcKey": "ugc-key",
		}
		_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
			"getCollectionList": wire.Message{
				"items": []wire.Message{item}, "totalCount": int32(99), "result": int32(0),
			},
		}))
	}))
	defer server.Close()
	page, err := testClient(server.URL).FetchCollectionItems(context.Background(), "10001", CollectionFetchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || page.TotalCount != 99 || !page.HasMore || page.NextStartTime == nil || *page.NextStartTime != 1200 {
		t.Fatalf("calls=%d page=%+v", calls, page)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items = %+v", page.Items)
	}
	got := page.Items[0]
	if got.CID != "cid-1" || got.Type != CollectionTypeRichMedia || got.RawType != 8 || got.Status != 1 ||
		got.BID != 5 || got.Category != 4 || got.CreateTime != 1000 || got.CollectTime != 1100 ||
		got.ModifyTime != 1200 || got.Sequence != 1300 || got.BizKey != "biz" ||
		!reflect.DeepEqual(got.BizDataList, []string{"one", "two"}) || got.ShareURL != "https://share.invalid" ||
		got.CustomGroupID != 7 || !got.SecurityBeat || got.QzoneUGCKey != "ugc-key" {
		t.Fatalf("item = %+v", got)
	}
	wantAuthor := CollectionAuthor{Type: 1, NumID: 123, StrID: "str", GroupID: 456, GroupName: "group", UID: "uid-123"}
	if got.Author != wantAuthor {
		t.Fatalf("author = %+v", got.Author)
	}
	if got.Summary == nil || got.Summary.Text == nil || got.Summary.Text.Brief != "brief" || !got.Summary.Text.HasEmoji ||
		got.Summary.Link == nil || got.Summary.Link.URL != "https://link.invalid" || got.Summary.Link.PicList[0].MD5 != "abcd" ||
		got.Summary.Gallery == nil || got.Summary.Gallery.Notes != "gallery notes" ||
		got.Summary.Audio == nil || got.Summary.Audio.Stt != "stt text" ||
		got.Summary.Video == nil || got.Summary.Video.PreviewPicInfo == nil || got.Summary.Video.PreviewPicInfo.SHA1 != "012345" ||
		got.Summary.Video.StoreFileInfo == nil || got.Summary.Video.StoreFileInfo.MD5 != "fedc" ||
		got.Summary.File == nil || got.Summary.File.SrcFileInfo == nil || got.Summary.File.SrcFileInfo.FID != "fid-1" ||
		got.Summary.Location == nil || got.Summary.Location.Latitude != 12.5 || got.Summary.Location.Longitude != -34.25 ||
		got.Summary.RichMedia == nil || got.Summary.RichMedia.RichMediaVersion != 7 || got.Summary.RichMedia.Publisher != "rich pub" {
		t.Fatalf("summary = %+v", got.Summary)
	}
	pic := got.Summary.Link.PicList[0]
	if pic.URI != "https://pic.invalid/a" || pic.MD5 != "abcd" || pic.SHA1 != "012345" || pic.Name != "a.png" ||
		pic.Note != "note" || pic.Width != 640 || pic.Height != 480 || pic.Size != 1234 || pic.Type != 2 ||
		pic.PicID != "pic-id" || pic.Owner == nil || pic.Owner.UID != "owner-uid" || pic.Owner.NumID != 10001 {
		t.Fatalf("pic = %+v", pic)
	}
	file := got.Summary.File.FileInfo
	if file == nil || file.Src != 3 || file.UID != 40004 || file.BID != 5 || file.FID != "fid-1" ||
		file.Name != "file.bin" || file.Size != 9999 || file.MD5 != "fedc" || file.SHA1 != "ba98" ||
		file.Category != 2 || file.NtUID != "nt-uid" {
		t.Fatalf("file = %+v", file)
	}
}

func TestCollectionFetchItemsOrderingDefaultsAndSequences(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, _ := io.ReadAll(r.Body)
		head, reqBody := decodeCollectionTestRequest(t, request)
		operation := collectionTestOperation(t, reqBody, "getCollectionList")
		seq := head["seq"].(int32)
		switch seq {
		case 1:
			if operation["startTime"] != int64(0) || operation["orderType"] != int32(0) ||
				operation["reqSource"] != int32(0) || operation["count"] != int32(3) ||
				operation["type"] != int32(2) || operation["category"] != int32(4) {
				t.Errorf("first operation = %#v", operation)
			}
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
				"getCollectionList": wire.Message{
					"items": []wire.Message{
						{"cid": "a", "modifyTime": int64(100)}, {"cid": "b", "modifyTime": int64(200)},
					},
					"totalCount": int32(2),
				},
			}))
		case 2:
			if operation["startTime"] != int64(-7) || operation["reqSource"] != int32(0) ||
				operation["orderType"] != int32(2) {
				t.Errorf("second operation = %#v", operation)
			}
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
				"getCollectionList": wire.Message{
					"items": []wire.Message{{"cid": "c", "modifyTime": int64(-7)}}, "result": int32(1),
				},
			}))
		case 3:
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{}))
		default:
			t.Fatalf("unexpected seq %d", seq)
		}
	}))
	defer server.Close()
	client := testClient(server.URL)
	ascending := CollectionOrderTypeAscending
	page, err := client.FetchCollectionItems(context.Background(), "10001", CollectionFetchOptions{
		OrderType: &ascending, Count: 3, Type: 2, Category: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !page.HasMore || page.NextStartTime == nil || *page.NextStartTime != 200 {
		t.Fatalf("ascending page = %+v", page)
	}
	startTime := int64(-7)
	reqSource := int32(0)
	descending := CollectionOrderTypeDescending
	page, err = client.FetchCollectionItems(context.Background(), "10001", CollectionFetchOptions{
		StartTime: &startTime, ReqSource: &reqSource, OrderType: &descending,
	})
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalCount != 0 || page.HasMore || page.NextStartTime != nil || len(page.Items) != 1 {
		t.Fatalf("result!=0 page = %+v", page)
	}
	page, err = client.FetchCollectionItems(context.Background(), "10001", CollectionFetchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Items == nil || len(page.Items) != 0 || page.HasMore || page.NextStartTime != nil {
		t.Fatalf("missing operation page = %+v", page)
	}
	invalidOrder := CollectionOrderType(1)
	if _, err := client.FetchCollectionItems(context.Background(), "10001", CollectionFetchOptions{OrderType: &invalidOrder}); err == nil {
		t.Fatal("accepted invalid order type")
	}
	if _, err := client.FetchCollectionItems(context.Background(), "10001", CollectionFetchOptions{Count: -1}); err == nil {
		t.Fatal("accepted negative count")
	}
}

func TestCollectionFetchItemsCountZeroDefaultAndCursorEqual(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, _ := io.ReadAll(r.Body)
		_, reqBody := decodeCollectionTestRequest(t, request)
		operation := collectionTestOperation(t, reqBody, "getCollectionList")
		if operation["count"] != int32(50) || operation["startTime"] != int64(50) {
			t.Errorf("operation = %#v", operation)
		}
		_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
			"getCollectionList": wire.Message{"items": []wire.Message{{"cid": "only", "modifyTime": int64(50)}}},
		}))
	}))
	defer server.Close()
	startTime := int64(50)
	page, err := testClient(server.URL).FetchCollectionItems(context.Background(), "10001", CollectionFetchOptions{
		StartTime: &startTime,
	})
	if err != nil {
		t.Fatal(err)
	}
	if page.HasMore || page.NextStartTime != nil {
		t.Fatalf("cursor equal page = %+v", page)
	}
}

func TestCollectionFetchContentsAndFullItems(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, _ := io.ReadAll(r.Body)
		_, reqBody := decodeCollectionTestRequest(t, request)
		if operation, ok := reqBody["getCollectionContent"].(wire.Message); ok {
			if !reflect.DeepEqual(operation["cidList"], []string{"cid-a", "cid-b", "cid-c"}) {
				t.Errorf("content cidList = %#v", operation["cidList"])
			}
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
				"getCollectionContent": wire.Message{"contents": []wire.Message{
					{"textContent": wire.Message{"data": "<b>text</b>", "hasEmoji": true}},
					{"audioContent": wire.Message{"data": []byte{0x00, 0x01, 0xff}}},
					{"richMediaContent": wire.Message{
						"richMedia": wire.Message{"sections": []wire.Message{
							{"items": []wire.Message{
								{"type": int32(1), "paragraph": wire.Message{
									"text": "para", "style": wire.Message{"style1": "s1", "style2": "s2", "style3": "s3", "style4": "s4"},
								}},
								{"type": int32(2), "anchor": wire.Message{"text": "anchor", "url": "https://anchor.invalid"}},
								{"type": int32(3), "picInfo": collectionTestPic()},
							}},
						}},
						"rawData": "<div>raw</div>", "bizDataList": []string{"b1"},
						"picList": []wire.Message{collectionTestPic()}, "fileList": []wire.Message{collectionTestFile()},
					}},
					{},
				}},
			}))
			return
		}
		operation := collectionTestOperation(t, reqBody, "getCollectionFullInfo")
		if !reflect.DeepEqual(operation["cidList"], []string{"cid-a", "cid-b", "cid-c", "cid-d"}) {
			t.Errorf("full cidList = %#v", operation["cidList"])
		}
		_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
			"getCollectionFullInfo": wire.Message{"entries": []wire.Message{
				{
					"info":    wire.Message{"cid": "cid-a", "type": int32(1)},
					"content": wire.Message{"textContent": wire.Message{"data": "full", "hasEmoji": true}},
				},
				{"content": wire.Message{"audioContent": wire.Message{"data": []byte{9, 8}}}},
				{"info": wire.Message{"cid": "cid-d", "type": int32(99)}},
				{},
			}},
		}))
	}))
	defer server.Close()
	client := testClient(server.URL)
	contents, err := client.FetchCollectionContents(context.Background(), "10001", []string{"cid-a", "cid-b", "cid-c"})
	if err != nil {
		t.Fatal(err)
	}
	if len(contents) != 4 {
		t.Fatalf("contents = %+v", contents)
	}
	if contents[0].Text == nil || contents[0].Text.Data != "<b>text</b>" || !contents[0].Text.HasEmoji ||
		contents[0].Audio != nil || contents[0].RichMedia != nil {
		t.Fatalf("text content = %+v", contents[0])
	}
	if contents[1].Audio == nil || !reflect.DeepEqual(contents[1].Audio.Data, []byte{0x00, 0x01, 0xff}) {
		t.Fatalf("audio content = %+v", contents[1])
	}
	rich := contents[2].RichMedia
	if rich == nil || rich.RawData != "<div>raw</div>" || !reflect.DeepEqual(rich.BizDataList, []string{"b1"}) ||
		len(rich.PicList) != 1 || rich.PicList[0].MD5 != "abcd" || len(rich.FileList) != 1 ||
		rich.FileList[0].SHA1 != "ba98" || len(rich.Sections) != 1 || len(rich.Sections[0].Items) != 3 {
		t.Fatalf("rich content = %+v", rich)
	}
	paragraph := rich.Sections[0].Items[0].Paragraph
	if paragraph == nil || paragraph.Text != "para" || paragraph.Style == nil || paragraph.Style.Style4 != "s4" {
		t.Fatalf("paragraph = %+v", paragraph)
	}
	if anchor := rich.Sections[0].Items[1].Anchor; anchor == nil || anchor.URL != "https://anchor.invalid" {
		t.Fatalf("anchor = %+v", anchor)
	}
	if pic := rich.Sections[0].Items[2].PicInfo; pic == nil || pic.Owner == nil || pic.Owner.NumID != 10001 {
		t.Fatalf("picInfo = %+v", pic)
	}
	if contents[3].Text != nil || contents[3].Audio != nil || contents[3].RichMedia != nil {
		t.Fatalf("empty content = %+v", contents[3])
	}

	full, err := client.FetchCollectionFullItems(context.Background(), "10001", []string{"cid-a", "cid-b", "cid-c", "cid-d"})
	if err != nil {
		t.Fatal(err)
	}
	if len(full) != 4 {
		t.Fatalf("full = %+v", full)
	}
	if full[0].Item == nil || full[0].Item.CID != "cid-a" || full[0].Content == nil || full[0].Content.Text == nil ||
		full[0].Content.Text.Data != "full" {
		t.Fatalf("full[0] = %+v", full[0])
	}
	if full[1].Item != nil || full[1].Content == nil || full[1].Content.Audio == nil ||
		!reflect.DeepEqual(full[1].Content.Audio.Data, []byte{9, 8}) {
		t.Fatalf("full[1] = %+v", full[1])
	}
	if full[2].Item == nil || full[2].Item.Type != CollectionTypeUnknown || full[2].Item.RawType != 99 || full[2].Content != nil {
		t.Fatalf("full[2] = %+v", full[2])
	}
	if full[3].Item != nil || full[3].Content != nil {
		t.Fatalf("full[3] = %+v", full[3])
	}
}

func TestCollectionEmptyReadsDoNotRequest(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer server.Close()
	client := testClient(server.URL)
	contents, err := client.FetchCollectionContents(context.Background(), "not-a-uin", nil)
	if err != nil || contents == nil || len(contents) != 0 {
		t.Fatalf("contents=%#v err=%v", contents, err)
	}
	full, err := client.FetchCollectionFullItems(context.Background(), "not-a-uin", []string{})
	if err != nil || full == nil || len(full) != 0 {
		t.Fatalf("full=%#v err=%v", full, err)
	}
	deleted, err := client.DeleteCollectionItems(context.Background(), "not-a-uin", nil)
	if err != nil || deleted == nil || deleted.Results == nil || len(deleted.Results) != 0 {
		t.Fatalf("deleted=%#v err=%v", deleted, err)
	}
	if calls != 0 {
		t.Fatalf("empty operations made %d requests", calls)
	}
}

func TestCollectionCustomGroupsMappingsAndUserInfo(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, _ := io.ReadAll(r.Body)
		head, reqBody := decodeCollectionTestRequest(t, request)
		cmd := head["cmd"].(int32)
		switch cmd {
		case 20021:
			operation := collectionTestOperation(t, reqBody, "getCustomGroup")
			if operation["modifyGroupIdTime"] != int32(7) || operation["modifyGroupTime"] != int32(8) {
				t.Errorf("getCustomGroup = %#v", operation)
			}
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
				"getCustomGroup": wire.Message{
					"modifyGroupTime": int32(-1), "modifyGroupIdTime": int32(-2147483648),
					"groups": []wire.Message{{
						"groupId": int32(2), "name": "group", "createTime": int32(-2),
						"modifyTime": int32(-3), "totalCount": int32(4),
					}},
				},
			}))
		case 20026:
			operation := collectionTestOperation(t, reqBody, "getCollectionGroupList")
			if operation["startTime"] != int32(123) || operation["flag"] != int32(0) || operation["count"] != int32(50) {
				t.Errorf("getCollectionGroupList = %#v", operation)
			}
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
				"getCollectionGroupList": wire.Message{
					"items":    []wire.Message{{"cid": "cid-x", "groupId": int32(3), "modifyTime": int32(-5)}},
					"nextTime": int32(456), "hasMore": int32(1),
				},
			}))
		case 20020:
			operation := collectionTestOperation(t, reqBody, "getUserInfo")
			if operation["flag"] != int32(1) {
				t.Errorf("getUserInfo = %#v", operation)
			}
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
				"getUserInfo": wire.Message{"totalSpace": int64(1000), "usedSpace": int64(250)},
			}))
		default:
			t.Fatalf("unexpected cmd %d", cmd)
		}
	}))
	defer server.Close()
	client := testClient(server.URL)
	groups, err := client.FetchCollectionCustomGroups(context.Background(), "10001", 7, 8)
	if err != nil {
		t.Fatal(err)
	}
	wantGroups := &CollectionCustomGroupList{
		Groups: []CollectionCustomGroup{{
			GroupID: 2, Name: "group", CreateTime: 4294967294, ModifyTime: 4294967293, TotalCount: 4,
		}},
		ModifyGroupTime: 4294967295, ModifyGroupIDTime: 2147483648,
	}
	if !reflect.DeepEqual(groups, wantGroups) {
		t.Fatalf("groups = %+v, want %+v", groups, wantGroups)
	}
	mappings, err := client.FetchCollectionGroupMappings(context.Background(), "10001", 123, 0)
	if err != nil {
		t.Fatal(err)
	}
	wantMappings := &CollectionGroupMappingPage{
		Items:    []CollectionGroupMapping{{CID: "cid-x", GroupID: 3, ModifyTime: 4294967291}},
		NextTime: 456, HasMore: true,
	}
	if !reflect.DeepEqual(mappings, wantMappings) {
		t.Fatalf("mappings = %+v, want %+v", mappings, wantMappings)
	}
	userInfo, err := client.FetchCollectionUserInfo(context.Background(), "10001")
	if err != nil {
		t.Fatal(err)
	}
	if userInfo.TotalSpace != 1000 || userInfo.UsedSpace != 250 {
		t.Fatalf("userInfo = %+v", userInfo)
	}
}

func TestCollectionApplyFileDownload(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		request, _ := io.ReadAll(r.Body)
		head, reqBody := decodeCollectionTestRequest(t, request)
		if head["cmd"] != int32(20014) {
			t.Errorf("cmd = %v", head["cmd"])
		}
		operation := collectionTestOperation(t, reqBody, "applyDownloadFile")
		wantOperation := wire.Message{
			"cid": "cid-file",
			"fileInfo": wire.Message{
				"src": int32(3), "uid": int64(40004), "bid": int32(5), "fid": "fid-1",
				"name": "报告 a+b/c.txt", "size": int64(9999), "md5": []byte{0xfe, 0xdc},
				"sha1": []byte{0xba, 0x98}, "category": int32(2), "ntUid": "nt-uid",
			},
			"needThumb": true,
		}
		if !reflect.DeepEqual(operation, wantOperation) {
			t.Errorf("operation = %#v, want %#v", operation, wantOperation)
		}
		_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
			"applyDownloadFile": wire.Message{
				"downloadEncryptUrl": []byte{0xab, 0xde, 0x01}, "downloadIp": "http.invalid", "downloadPort": int32(80),
				"httpsDownloadHost": "dl.invalid", "httpsDownloadPort": int32(8443),
				"cookieName": "dlcookie", "cookieValue": "dlvalue",
			},
		}))
	}))
	defer server.Close()
	client := testClient(server.URL)
	info, err := client.ApplyCollectionFileDownload(context.Background(), "10001", "cid-file", CollectionFileInfo{
		Src: 3, UID: 40004, BID: 5, FID: "fid-1", Name: "报告 a+b/c.txt", Size: 9999,
		MD5: "FEDC", SHA1: "BA98", Category: 2, NtUID: "nt-uid",
	}, true, 64)
	if err != nil {
		t.Fatal(err)
	}
	want := &CollectionFileDownloadInfo{
		URL:    "https://dl.invalid:8443/ftn_handler/abde01/?fname=%E6%8A%A5%E5%91%8A%20a+b/c.txt&pictype=scaled&size=64*64",
		Cookie: "dlcookie=dlvalue", CookieName: "dlcookie", CookieValue: "dlvalue",
		DownloadHost: "dl.invalid", DownloadPort: 8443, IsHTTPS: true,
	}
	if !reflect.DeepEqual(info, want) {
		t.Fatalf("info = %+v, want %+v", info, want)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestCollectionApplyFileDownloadVariantsAndErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, _ := io.ReadAll(r.Body)
		_, reqBody := decodeCollectionTestRequest(t, request)
		operation := collectionTestOperation(t, reqBody, "applyDownloadFile")
		cid := operation["cid"].(string)
		switch cid {
		case "http":
			if operation["needThumb"] != true {
				t.Errorf("needThumb = %#v", operation["needThumb"])
			}
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
				"applyDownloadFile": wire.Message{
					"downloadEncryptUrl": []byte{0x00, 0xff}, "downloadIp": "http.invalid",
					"downloadPort": int32(0), "cookieName": "onlyname",
				},
			}))
		case "denied":
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
				"applyDownloadFile": wire.Message{
					"downloadControl": wire.Message{"allowDownload": int32(0), "message": ""},
				},
			}))
		case "blocked":
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
				"applyDownloadFile": wire.Message{
					"downloadControl": wire.Message{"allowDownload": int32(2), "message": "blocked by policy"},
				},
			}))
		case "missing":
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{}))
		default:
			t.Fatalf("unexpected cid %q", cid)
		}
	}))
	defer server.Close()
	client := testClient(server.URL)
	info, err := client.ApplyCollectionFileDownload(context.Background(), "10001", "http", CollectionFileInfo{Name: "a b.txt"}, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	if info.URL != "http://http.invalid/ftn_handler/00ff/?fname=a%20b.txt" || info.Cookie != "" ||
		info.DownloadHost != "http.invalid" || info.DownloadPort != 0 || info.IsHTTPS {
		t.Fatalf("http info = %+v", info)
	}
	for _, test := range []struct {
		cid     string
		code    int32
		message string
	}{
		{"denied", 0, "file is not allowed to download"},
		{"blocked", 2, "blocked by policy"},
		{"missing", -1, "Missing ApplyDownloadFile response"},
	} {
		_, err := client.ApplyCollectionFileDownload(context.Background(), "10001", test.cid, CollectionFileInfo{Name: "f"}, false, 0)
		var serviceErr *CollectionServiceError
		if !errors.As(err, &serviceErr) || serviceErr.Command != 20014 || serviceErr.RetCode != test.code ||
			serviceErr.Message != test.message {
			t.Errorf("cid=%s err=%#v", test.cid, err)
		}
	}
	if _, err := client.ApplyCollectionFileDownload(context.Background(), "10001", "", CollectionFileInfo{}, false, 0); err == nil {
		t.Fatal("accepted empty cid")
	}
	bad := []CollectionFileInfo{{MD5: "0"}, {MD5: "zz"}, {SHA1: "abc"}}
	for _, fileInfo := range bad {
		if _, err := client.ApplyCollectionFileDownload(context.Background(), "10001", "cid", fileInfo, false, 0); err == nil {
			t.Errorf("accepted invalid hex %+v", fileInfo)
		}
	}
}

func TestCollectionCreateTextItem(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		request, _ := io.ReadAll(r.Body)
		head, reqBody := decodeCollectionTestRequest(t, request)
		if head["cmd"] != int32(20009) {
			t.Errorf("cmd = %v", head["cmd"])
		}
		operation := collectionTestOperation(t, reqBody, "addRichMediaCollection")
		common := operation["commonInfo"].(wire.Message)
		wantCommon := wire.Message{
			"bid": int32(1), "category": int32(2),
			"author": wire.Message{
				"type": int32(1), "numId": int64(10001), "strId": "", "groupId": int64(0),
				"groupName": "", "uid": "uid-self",
			},
			"createTime": int64(1700000000123), "collectTime": int64(1700000000123),
			"bizKey": "", "customGroupId": int32(9), "flag": int32(0), "qzoneUgcKey": "",
		}
		if !reflect.DeepEqual(common, wantCommon) {
			t.Errorf("commonInfo = %#v, want %#v", common, wantCommon)
		}
		if list, ok := common["bizDataList"]; ok {
			t.Errorf("empty bizDataList should be omitted: %#v", list)
		}
		wantSummary := wire.Message{
			"title": "Title", "subTitle": "", "brief": "a&<>\"'\r\nb\nc\rd",
			"contentType": int32(1), "originalUri": "", "publisher": "", "richMediaVersion": int32(1),
		}
		if summary := operation["richMediaSummary"].(wire.Message); !reflect.DeepEqual(summary, wantSummary) {
			t.Errorf("summary = %#v, want %#v", summary, wantSummary)
		}
		wantContent := wire.Message{"rawData": `<div class="section last">a&amp;&lt;&gt;&quot;&#39;<br/>b<br/>c<br/>d</div>`}
		if content := operation["richMediaContent"].(wire.Message); !reflect.DeepEqual(content, wantContent) {
			t.Errorf("content = %#v, want %#v", content, wantContent)
		}
		if operation["needShareUrl"] != true {
			t.Errorf("needShareUrl = %#v", operation["needShareUrl"])
		}
		_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
			"addRichMediaCollection": wire.Message{
				"cid": "new-cid", "modifyTime": int64(777), "shareUrl": "https://share.invalid/new",
			},
		}))
	}))
	defer server.Close()
	client := testClient(server.URL)
	result, err := client.CreateCollectionTextItem(context.Background(), "10001", "uid-self",
		"a&<>\"'\r\nb\nc\rd", CollectionTextCreateOptions{
			Title: "Title", CustomGroupID: 9, NeedShareURL: true,
		})
	if err != nil {
		t.Fatal(err)
	}
	want := &CollectionCreateResult{CID: "new-cid", ModifyTime: 777, ShareURL: "https://share.invalid/new"}
	if !reflect.DeepEqual(result, want) || calls != 1 {
		t.Fatalf("result=%+v calls=%d", result, calls)
	}
}

func TestCollectionCreateTextItemDefaultsAndValidation(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		request, _ := io.ReadAll(r.Body)
		_, reqBody := decodeCollectionTestRequest(t, request)
		operation := collectionTestOperation(t, reqBody, "addRichMediaCollection")
		if operation["needShareUrl"] != false {
			t.Errorf("needShareUrl false missing: %#v", operation["needShareUrl"])
		}
		summary := operation["richMediaSummary"].(wire.Message)
		if summary["title"] != "only-title" || summary["brief"] != "only-title" {
			t.Errorf("summary = %#v", summary)
		}
		_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{}))
	}))
	defer server.Close()
	client := testClient(server.URL)
	result, err := client.CreateCollectionTextItem(context.Background(), "10001", "uid", "", CollectionTextCreateOptions{Title: "only-title"})
	if err != nil {
		t.Fatal(err)
	}
	if result.CID != "" || result.ModifyTime != 0 || result.ShareURL != "" || calls != 1 {
		t.Fatalf("result=%+v calls=%d", result, calls)
	}
	if _, err := client.CreateCollectionTextItem(context.Background(), "10001", "uid", "", CollectionTextCreateOptions{}); err == nil {
		t.Fatal("accepted empty text and title")
	}
	media := []CollectionMediaAttachment{{Kind: CollectionMediaKindImage}}
	if _, err := client.CreateCollectionTextItem(context.Background(), "10001", "uid", "text", CollectionTextCreateOptions{MediaUploads: media}); !errors.Is(err, ErrCollectionMediaUploadUnsupported) {
		t.Fatalf("media err = %v", err)
	}
	if _, err := client.CreateCollectionMediaItem(context.Background(), media[0], 1); !errors.Is(err, ErrCollectionMediaUploadUnsupported) {
		t.Fatalf("create media err = %v", err)
	}
	if calls != 1 {
		t.Fatalf("invalid create calls = %d", calls)
	}
}

func TestCollectionEditItemAndDeleteItems(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, _ := io.ReadAll(r.Body)
		head, reqBody := decodeCollectionTestRequest(t, request)
		switch head["cmd"].(int32) {
		case 20012:
			operation := collectionTestOperation(t, reqBody, "modCollection")
			info := operation["info"].(wire.Message)
			if info["cid"] != "cid-edit" || info["type"] != int32(1) || info["securityBeat"] != int32(1) ||
				info["isFavorite"] != false || info["subBid"] != int32(0) || info["ext"] != "" {
				t.Errorf("info = %#v", info)
			}
			if _, present := info["summary"]; !present {
				t.Errorf("summary missing: %#v", info)
			}
			summary := info["summary"].(wire.Message)
			if summary["textSummary"].(wire.Message)["brief"] != "brief" {
				t.Errorf("summary = %#v", summary)
			}
			link := summary["linkSummary"].(wire.Message)
			if p := link["picList"].([]wire.Message)[0]; !reflect.DeepEqual(p["md5"], []byte{0x01, 0x23}) ||
				!reflect.DeepEqual(p["sha1"], []byte{0x45}) {
				t.Errorf("link pic = %#v", p)
			}
			videofile := summary["videoSummary"].(wire.Message)["storeFileInfo"].(wire.Message)
			if !reflect.DeepEqual(videofile["md5"], []byte{0xab}) || !reflect.DeepEqual(videofile["sha1"], []byte{0xcd}) {
				t.Errorf("video file = %#v", videofile)
			}
			content := operation["content"].(wire.Message)
			text := content["textContent"].(wire.Message)
			if text["data"] != "edited" || text["hasEmoji"] != false {
				t.Errorf("textContent = %#v", text)
			}
			audio := content["audioContent"].(wire.Message)
			if !reflect.DeepEqual(audio["data"], []byte{1, 2, 3}) {
				t.Errorf("audioContent = %#v", audio)
			}
			rich := content["richMediaContent"].(wire.Message)
			if rich["rawData"] != "<div>edited</div>" || rich["bizDataList"].([]string)[0] != "biz" ||
				!reflect.DeepEqual(rich["picList"].([]wire.Message)[0]["md5"], []byte{0xde, 0xad}) ||
				!reflect.DeepEqual(rich["fileList"].([]wire.Message)[0]["sha1"], []byte{0xbe, 0xef}) {
				t.Errorf("richMediaContent = %#v", rich)
			}
			if _, present := content["locationContent"]; present {
				t.Errorf("locationContent unexpectedly present: %#v", content)
			}
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
				"modCollection": wire.Message{"modifyTime": int64(888)},
			}))
		case 20002:
			operation := collectionTestOperation(t, reqBody, "delCollection")
			if !reflect.DeepEqual(operation["cidList"], []string{"cid-1", "cid-2"}) {
				t.Errorf("del cidList = %#v", operation["cidList"])
			}
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{
				"delCollection": wire.Message{"results": []int32{0, -1}},
			}))
		default:
			t.Fatalf("unexpected cmd %v", head["cmd"])
		}
	}))
	defer server.Close()
	client := testClient(server.URL)
	item := CollectionItem{
		CID: "cid-edit", Type: CollectionTypeText, Status: 2,
		Author: CollectionAuthor{Type: 1, NumID: 10001, UID: "uid"},
		BID:    1, Category: 2, CreateTime: 10, CollectTime: 11, ModifyTime: 12, Sequence: 13,
		BizKey: "key", BizDataList: []string{"d1"}, ShareURL: "https://share.invalid", CustomGroupID: 4,
		SecurityBeat: true, QzoneUGCKey: "ugc",
		Summary: &CollectionSummary{
			Text: &CollectionTextSummary{Brief: "brief", HasEmoji: true},
			Link: &CollectionLinkSummary{
				URL: "https://link.invalid", Title: "t", Publisher: "p", Brief: "b", Type: 2, ResourceURL: "r",
				PicList: []CollectionPicInfo{{URI: "u", MD5: "0123", SHA1: "45"}},
			},
			Gallery: &CollectionGallerySummary{Notes: "n", PicList: []CollectionPicInfo{{URI: "g"}}},
			Audio:   &CollectionAudioSummary{Duration: 3, Stt: "s", Note: "n"},
			Video: &CollectionVideoSummary{
				Title: "v", Duration: 4, Format: 5, Category: 6, PreviewType: 7, StoreType: 8,
				PreviewPicInfo: &CollectionPicInfo{URI: "p"},
				StoreFileInfo:  &CollectionFileInfo{Src: 1, UID: 2, BID: 3, FID: "f", Name: "n", Size: 9, MD5: "ab", SHA1: "cd", Category: 4, NtUID: "nt"},
			},
			File: &CollectionFileSummary{
				FileInfo:    &CollectionFileInfo{FID: "f1"},
				SrcFileInfo: &CollectionFileInfo{FID: "f2"},
			},
			Location: &CollectionLocationSummary{Name: "loc", Latitude: 1.5, Longitude: 2.5, Altitude: 3.5, Address: "a", Note: "n"},
			RichMedia: &CollectionRichMediaSummary{
				Title: "rt", SubTitle: "st", Brief: "rb", ContentType: 1, OriginalURI: "orig", Publisher: "pub", RichMediaVersion: 2,
				PicList: []CollectionPicInfo{{URI: "rp"}},
			},
		},
	}
	content := CollectionContent{
		Text:  &CollectionTextContent{Data: "edited"},
		Audio: &CollectionAudioContent{Data: []byte{1, 2, 3}},
		RichMedia: &CollectionRichMediaContent{
			Sections: []CollectionRichMediaSection{{Items: []CollectionRichMediaItem{{Type: 1}}}},
			RawData:  "<div>edited</div>", BizDataList: []string{"biz"},
			PicList:  []CollectionPicInfo{{URI: "p", MD5: "dead"}},
			FileList: []CollectionFileInfo{{FID: "f", SHA1: "beef"}},
		},
	}
	result, err := client.EditCollectionItem(context.Background(), "10001", item, content, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.ModifyTime != 888 {
		t.Fatalf("edit result = %+v", result)
	}
	if _, err := client.EditCollectionItem(context.Background(), "10001", CollectionItem{}, content, nil); err == nil {
		t.Fatal("accepted empty cid")
	}
	if _, err := client.EditCollectionItem(context.Background(), "10001", item, content, []CollectionMediaAttachment{{}}); !errors.Is(err, ErrCollectionMediaUploadUnsupported) {
		t.Fatalf("edit media err = %v", err)
	}
	badItem := item
	badSummary := *item.Summary
	badLink := *item.Summary.Link
	badLink.PicList = []CollectionPicInfo{{MD5: "bad"}}
	badSummary.Link = &badLink
	badItem.Summary = &badSummary
	if _, err := client.EditCollectionItem(context.Background(), "10001", badItem, content, nil); err == nil {
		t.Fatal("accepted invalid summary hex")
	}

	deleted, err := client.DeleteCollectionItems(context.Background(), "10001", []string{"cid-1", "cid-2"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(deleted.Results, []int32{0, -1}) {
		t.Fatalf("delete results = %#v", deleted.Results)
	}
}

func TestCollectionDeleteMissingResponseAndRawType(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, _ := io.ReadAll(r.Body)
		head, reqBody := decodeCollectionTestRequest(t, request)
		switch head["cmd"].(int32) {
		case 20012:
			operation := collectionTestOperation(t, reqBody, "modCollection")
			info := operation["info"].(wire.Message)
			if info["type"] != int32(99) {
				t.Errorf("raw type override = %#v", info["type"])
			}
			content := operation["content"].(wire.Message)
			audio := content["audioContent"].(wire.Message)
			if data, present := audio["data"]; !present || len(data.([]byte)) != 0 {
				t.Errorf("empty audio content data missing: %#v", audio)
			}
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{}))
		case 20002:
			_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{}))
		default:
			t.Fatalf("unexpected cmd %v", head["cmd"])
		}
	}))
	defer server.Close()
	client := testClient(server.URL)
	item := CollectionItem{CID: "cid", RawType: 99}
	content := CollectionContent{Audio: &CollectionAudioContent{}}
	result, err := client.EditCollectionItem(context.Background(), "10001", item, content, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.ModifyTime != 0 {
		t.Fatalf("result = %+v", result)
	}
	deleted, err := client.DeleteCollectionItems(context.Background(), "10001", []string{"cid"})
	if err != nil {
		t.Fatal(err)
	}
	if deleted.Results == nil || len(deleted.Results) != 0 {
		t.Fatalf("missing del response results = %#v", deleted.Results)
	}
}

func TestCollectionUINValidationAndServiceErrors(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		request, _ := io.ReadAll(r.Body)
		_, reqBody := decodeCollectionTestRequest(t, request)
		if _, ok := reqBody["getUserInfo"]; ok {
			_, _ = w.Write(collectionTestResponse(t, -17, "denied", "", wire.Message{}))
			return
		}
		if _, ok := reqBody["getCollectionList"]; ok {
			_, _ = w.Write(collectionTestResponse(t, 5, "ret", "prompt", wire.Message{}))
			return
		}
		_, _ = w.Write(collectionTestResponse(t, 0, "", "", wire.Message{}))
	}))
	defer server.Close()
	client := testClient(server.URL)
	for _, uin := range []string{"", "0", "00", "01", "+1", "-1", " 1", "1 ", "1\n", "1.0", "1e3", "１２", "18446744073709551616"} {
		_, err := client.FetchCollectionItems(context.Background(), uin, CollectionFetchOptions{})
		if err == nil || !strings.Contains(err.Error(), "collection uin must be a positive uint64") {
			t.Errorf("uin=%q err=%v", uin, err)
		}
	}
	if calls != 0 {
		t.Fatalf("invalid UINs caused %d requests", calls)
	}
	_, err := client.FetchCollectionUserInfo(context.Background(), "10001")
	var serviceErr *CollectionServiceError
	if !errors.As(err, &serviceErr) || serviceErr.Command != 20020 || serviceErr.RetCode != -17 || serviceErr.Message != "denied" {
		t.Fatalf("error = %#v", err)
	}
	_, err = client.FetchCollectionItems(context.Background(), "10001", CollectionFetchOptions{})
	if !errors.As(err, &serviceErr) || serviceErr.Command != 20000 || serviceErr.RetCode != 5 || serviceErr.Message != "prompt" {
		t.Fatalf("prompt error = %#v", err)
	}
}

func TestCollectionFrameFailuresAndMissingPSKey(t *testing.T) {
	valid := collectionTestFrame(t, wire.Message{}, wire.Message{})
	headBytes, _ := wire.Marshal(schemas.CollectionWeiyunMsgHeadRspSchema, wire.Message{})
	bodyBytes, _ := wire.Marshal(schemas.CollectionWeiyunMsgBodyRspSchema, wire.Message{})
	noBody, _ := encodeCollectionEnvelope(headBytes, bodyBytes)

	for _, data := range [][]byte{
		valid[:10], valid[:collectionHeaderSize],
		append([]byte("bad!"), valid[4:]...),
		append(append([]byte{}, valid[:4]...), append([]byte{0, 2}, valid[6:]...)...),
		append(append([]byte{}, valid[:6]...), append([]byte{0, 0, 0, 1}, valid[10:]...)...),
		append(append([]byte{}, valid[:14]...), append([]byte{0, 1}, valid[16:]...)...),
		append(append([]byte{}, valid[:10]...), append([]byte{0, 0, 0, 0}, valid[14:]...)...),
	} {
		if _, _, err := decodeCollectionFrame(20000, data); err == nil {
			t.Errorf("accepted malformed frame %x", data)
		}
	}
	if _, _, err := decodeCollectionFrame(20000, valid); err != nil {
		t.Fatalf("valid frame error = %v", err)
	}
	_, _, err := decodeCollectionFrame(20020, noBody)
	var serviceErr *CollectionServiceError
	if !errors.As(err, &serviceErr) || serviceErr.RetCode != -1 || serviceErr.Message != "Missing Weiyun response body" {
		t.Fatalf("missing body err = %#v", err)
	}

	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer server.Close()
	noPSKey := New(Config{
		Cookies:   StaticCookies{"weiyun.com": {"p_skey": ""}},
		Endpoints: Endpoints{CollectionURL: server.URL + "/collector.fcg"},
	})
	if _, err := noPSKey.FetchCollectionUserInfo(context.Background(), "10001"); err == nil || !strings.Contains(err.Error(), "collection p_skey is empty") {
		t.Fatalf("empty pskey err = %v", err)
	}
	if calls != 0 {
		t.Fatalf("empty pskey caused %d requests", calls)
	}
}

func TestCollectionHexAndHTMLEscapingHelpers(t *testing.T) {
	if got, err := collectionHexToBytes(""); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty hex = %#v, %v", got, err)
	}
	if got, err := collectionHexToBytes("aBcd"); err != nil || !reflect.DeepEqual(got, []byte{0xab, 0xcd}) {
		t.Fatalf("hex = %#v, %v", got, err)
	}
	if _, err := collectionHexToBytes("0"); err == nil || !strings.Contains(err.Error(), "even length") {
		t.Fatalf("odd hex err = %v", err)
	}
	if _, err := collectionHexToBytes("0g"); err == nil || !strings.Contains(err.Error(), "Invalid hex character") {
		t.Fatalf("invalid hex err = %v", err)
	}
	if got := escapeCollectionHTML("x\r\ny\rz\nw"); got != "x<br/>y<br/>z<br/>w" {
		t.Fatalf("escaped = %q", got)
	}
}
