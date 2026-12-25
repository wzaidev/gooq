package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func feedPageBody(key string, more bool, page int) string {
	return fmt.Sprintf(`_preloadCallback({"code":0,"data":{"main":{"hasMoreFeeds":%t,"error":"","begintime":"1700000000","dayspac":"5","pagenum":"%d","externparam":"basetime=1700000000&pagenum=%d&opaque=a%%26b","aisortEndTime":"17","aisortOffset":"4","aisortBeginTime":"11","aisortNextTime":"2","icServerTime":"1700000010","daylist":"d","uinlist":"10002"},"data":[{"uin":"10002","nickname":"Reader","abstime":"1700000001","appid":"311","key":"%s","html":"<li class=\"f-single\"><div class=\"f-item\" data-key=\"%s\"><div class=\"f-info\">Hello &amp; friend<br>Second line</div><i name=\"feed_data\" data-uin=\"10002\" data-fkey=\"%s\" data-tid=\"%s\"></i><a class=\"img-item\" data-originurl=\"https://example.com/full.jpg?a=1&amp;b=2\"></a></div><div class=\"f-single-foot\"><a class=\"qz_like_btn_v3\" data-likecnt=\"12\"></a></div></li>","commentcnt":"3"},null]}});`, more, page, page, key, key, key, key)
}

func TestQzoneFeedsContinuation(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			_, _ = io.WriteString(w, feedPageBody("first", true, 2))
			return
		}
		query := r.URL.Query()
		if query.Get("pagenum") != "2" || query.Get("getAisort") != "2" || query.Get("externparam") != "basetime=1700000000&pagenum=2&opaque=a%26b" {
			t.Errorf("query=%v", query)
		}
		_, _ = io.WriteString(w, feedPageBody("second", false, 3))
	}))
	defer server.Close()
	client := testClient(server.URL)
	first, err := client.GetQzoneFeeds(context.Background(), "10001", QzoneFeedsOptions{})
	if err != nil || first.NextCursor == nil || len(first.Feeds) != 1 {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	if first.Feeds[0].Content == nil || *first.Feeds[0].Content != "Hello & friend\nSecond line" || first.Feeds[0].LikeCount == nil || *first.Feeds[0].LikeCount != 12 {
		t.Fatalf("feed=%+v", first.Feeds[0])
	}
	second, err := client.GetQzoneFeeds(context.Background(), "10001", QzoneFeedsOptions{Cursor: first.NextCursor})
	if err != nil || second.HasMore || second.Feeds[0].Key != "second" {
		t.Fatalf("second=%+v err=%v", second, err)
	}
	_, err = client.GetQzoneFeeds(context.Background(), "10002", QzoneFeedsOptions{Cursor: first.NextCursor})
	if err == nil {
		t.Fatal("accepted cross-account cursor")
	}
}

func TestQzoneFeedCursorRejectsExtraState(t *testing.T) {
	state := initialQzoneFeedState()
	cursor, err := encodeQzoneFeedCursor("10001", 2, state)
	if err != nil {
		t.Fatal(err)
	}
	decoded, _ := base64.RawURLEncoding.DecodeString(cursor)
	var value map[string]any
	_ = json.Unmarshal(decoded, &value)
	value["state"].(map[string]any)["url"] = "https://example.com"
	encoded, _ := json.Marshal(value)
	foreign := base64.RawURLEncoding.EncodeToString(encoded)
	if _, _, err := decodeQzoneFeedCursor(foreign, "10001"); err == nil {
		t.Fatal("accepted cursor with extra state")
	}
}
