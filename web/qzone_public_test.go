package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func publicTestFeed() JSONObject {
	return JSONObject{
		"cell_common":        JSONObject{"union_id": JSONObject{"uf_key": "feed-1", "feed_id": "feed-id", "ugc_id": "9007199254740999"}, "feed_type": json.Number("1"), "domain_type": json.Number("3"), "cur_like_key": "like-key", "operate_mask": json.Number("0")},
		"cell_feed_transfer": "original-transfer",
		"cell_user_info":     JSONObject{"user": JSONObject{"uid": "author-uid", "uin": "20002", "nick": "作者"}},
		"cell_operation":     JSONObject{"share_outside": JSONObject{"share_access_resource": JSONObject{"busi_id": "qzone_feed", "resource_id": "resource"}}},
		"cell_unknown":       JSONObject{"keep": true},
	}
}

func writePublicEnvelope(w http.ResponseWriter, data any) {
	_ = json.NewEncoder(w).Encode(JSONObject{"retcode": 0, "data": data})
}

func assertPublicJSONEqual(t *testing.T, got, want any) {
	t.Helper()
	gotJSON, gotErr := json.Marshal(got)
	wantJSON, wantErr := json.Marshal(want)
	if gotErr != nil || wantErr != nil || string(gotJSON) != string(wantJSON) {
		t.Errorf("JSON=%s (err=%v), want %s (err=%v)", gotJSON, gotErr, wantJSON, wantErr)
	}
}

func assertExactPublicRequest(t *testing.T, r *http.Request, service, method, command, serviceType string, wantBody JSONObject) {
	t.Helper()
	if r.Method != http.MethodPost {
		t.Errorf("method=%s, want POST", r.Method)
	}
	wantPath := "/http2rpc/gotrpc/v1/" + service + "/" + method
	if r.URL.Path != wantPath {
		t.Errorf("path=%s, want %s", r.URL.Path, wantPath)
	}
	if got, want := r.URL.RawQuery, "g_tk="+exactQzoneBKN; got != want {
		t.Errorf("query=%q, want %q", got, want)
	}
	if got := r.Header.Get("Cookie"); got != exactQzoneCookies {
		t.Errorf("Cookie=%q, want %q", got, exactQzoneCookies)
	}
	if got := r.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type=%q", got)
	}
	if got := r.Header.Get("Referer"); got != "https://h5.qzone.qq.com/pc-qzone/index.html" {
		t.Errorf("Referer=%q", got)
	}
	if got := r.Header.Get("x-web-qua"); got != "V1_HT5_QZ_9.9.32_001_IDC_B" {
		t.Errorf("x-web-qua=%q", got)
	}
	wantOIDB := `{"uint32_command":"` + command + `","uint32_service_type":"` + serviceType + `"}`
	if got := r.Header.Get("x-oidb"); got != wantOIDB {
		t.Errorf("x-oidb=%q, want %q", got, wantOIDB)
	}
	var body any
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	if err := decoder.Decode(&body); err != nil {
		t.Errorf("decode JSON body: %v", err)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		t.Errorf("JSON body has trailing data: %v", err)
	}
	assertPublicJSONEqual(t, body, wantBody)
}

func publicExactFeed() JSONObject {
	return JSONObject{
		"cell_common": JSONObject{
			"union_id": JSONObject{
				"uf_key": "feed-1", "ugc_id": "9007199254740999", "feed_id": "feed-id",
				"ext_ids": []any{JSONObject{"numeric": "9007199254740999"}},
			},
			"feed_type": json.Number("1"), "domain_type": json.Number("3"), "cur_like_key": "like-key",
		},
		"cell_feed_transfer": JSONObject{"opaque": "transfer"},
		"cell_user_info":     JSONObject{"user": JSONObject{"uid": "author-uid", "uin": "20002", "nick": "作者"}},
		"cell_unknown":       JSONObject{"keep": true},
	}
}

func publicExactBaseParams(feed JSONObject) JSONObject {
	common := feed["cell_common"].(JSONObject)
	return JSONObject{"union_id": common["union_id"], "cell_feed_transfer": feed["cell_feed_transfer"]}
}

func publicExactComment() JSONObject {
	return JSONObject{
		"id": "comment-1", "user": JSONObject{"uin": "20002", "uid": "comment-uid", "nick": ""},
		"reply_attach_info": "reply-first", "opaque": true,
	}
}

func publicExactReply() JSONObject {
	return JSONObject{"id": "reply-1", "user": JSONObject{"uin": "30003", "uid": "reply-uid", "nick": ""}}
}

func publicExactUser() JSONObject {
	return JSONObject{"uin": "10001", "uid": "self-uid", "nick": "我"}
}

func TestQzonePublicCapabilities(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/BatchEntranceWhitelist") || r.Header.Get("x-web-qua") == "" {
			t.Errorf("path=%s headers=%v", r.URL.Path, r.Header)
		}
		var oidb map[string]string
		_ = json.Unmarshal([]byte(r.Header.Get("x-oidb")), &oidb)
		if oidb["uint32_command"] != "0x9741" || oidb["uint32_service_type"] != "0" {
			t.Errorf("oidb=%v", oidb)
		}
		writePublicEnvelope(w, JSONObject{"results": []any{JSONObject{"uin": "10001", "entrances": JSONObject{"can_upvote": true, "unknown": false}}}})
	}))
	defer server.Close()
	flags, err := testClient(server.URL).GetQzonePublicCapabilities(context.Background(), "10001")
	if err != nil || flags["can_upvote"] != true {
		t.Fatalf("flags=%v err=%v", flags, err)
	}
}

func TestQzoneHomeFeedsCursor(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			writePublicEnvelope(w, JSONObject{"feeds": []any{JSONObject{"feed": publicTestFeed()}}, "has_more": true, "attach_info": "next", "extra": "keep"})
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["attach_info"] != "next" {
			t.Errorf("body=%v", body)
		}
		writePublicEnvelope(w, JSONObject{"feeds": []any{}, "has_more": false})
	}))
	defer server.Close()
	client := testClient(server.URL)
	first, err := client.GetQzoneHomeFeeds(context.Background(), "10001", "", nil)
	if err != nil || first["extra"] != "keep" {
		t.Fatalf("first=%v err=%v", first, err)
	}
	cursor := first["next_cursor"].(string)
	second, err := client.GetQzoneHomeFeeds(context.Background(), "10001", "", &cursor)
	if err != nil || second["next_cursor"] != nil {
		t.Fatalf("second=%v err=%v", second, err)
	}
	_, err = client.GetQzoneHomeFeeds(context.Background(), "10002", "", &cursor)
	if err == nil {
		t.Fatal("accepted foreign home cursor")
	}
}

func TestQzonePublicFeedsLastNonAdUnion(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch calls {
		case 1:
			if body["refresh_id"] != "10001_1700000000123" {
				t.Errorf("refresh=%v", body["refresh_id"])
			}
			writePublicEnvelope(w, JSONObject{"feeds": []any{JSONObject{"feed": publicTestFeed()}}, "has_more": true, "attach_info": "page-2"})
		case 2:
			if _, ok := body["last_client_feed_union_id"].(map[string]any); !ok {
				t.Errorf("last union=%T", body["last_client_feed_union_id"])
			}
			ad := JSONObject{"cell_common": JSONObject{"feed_type": 3, "union_id": JSONObject{"uf_key": "ad"}}}
			writePublicEnvelope(w, JSONObject{"feeds": []any{JSONObject{"feed": ad}}, "has_more": true, "attach_info": "page-3"})
		default:
			union, ok := body["last_client_feed_union_id"].(map[string]any)
			if !ok || union["uf_key"] != "feed-1" {
				t.Errorf("last union after ad=%v", body["last_client_feed_union_id"])
			}
			writePublicEnvelope(w, JSONObject{"feeds": []any{}, "has_more": false})
		}
	}))
	defer server.Close()
	client := testClient(server.URL)
	first, err := client.GetQzonePublicFeeds(context.Background(), "10001", nil)
	if err != nil {
		t.Fatal(err)
	}
	cursor := first["next_cursor"].(string)
	second, err := client.GetQzonePublicFeeds(context.Background(), "10001", &cursor)
	if err != nil {
		t.Fatal(err)
	}
	cursor = second["next_cursor"].(string)
	if _, err := client.GetQzonePublicFeeds(context.Background(), "10001", &cursor); err != nil {
		t.Fatal(err)
	}
}

func TestQzonePublicFeedsStringFeedTypeIsNotAd(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			feed := JSONObject{"cell_common": JSONObject{"feed_type": "3", "union_id": JSONObject{"uf_key": "string-feed"}}}
			writePublicEnvelope(w, JSONObject{"feeds": []any{JSONObject{"feed": feed}}, "has_more": true, "attach_info": "page-2"})
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		union, ok := body["last_client_feed_union_id"].(map[string]any)
		if !ok || union["uf_key"] != "string-feed" {
			t.Errorf("last union=%v", body["last_client_feed_union_id"])
		}
		writePublicEnvelope(w, JSONObject{"feeds": []any{}, "has_more": false})
	}))
	defer server.Close()
	client := testClient(server.URL)
	first, err := client.GetQzonePublicFeeds(context.Background(), "10001", nil)
	if err != nil {
		t.Fatal(err)
	}
	cursor := first["next_cursor"].(string)
	if _, err := client.GetQzonePublicFeeds(context.Background(), "10001", &cursor); err != nil {
		t.Fatal(err)
	}
}

func TestQzonePersonalFeedDetailIdentity(t *testing.T) {
	tid := "1127000000f1536501000000"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		union := body["union_id"].(map[string]any)
		if union["ugc_id"] != "CLcCEJFOGIDiz6oGIgAqADIBMEIYMTEyNzAwMDAwMGYxNTM2NTAxMDAwMDAw" {
			t.Errorf("ugc=%v", union["ugc_id"])
		}
		feed := publicTestFeed()
		feed["cell_common"].(JSONObject)["union_id"] = JSONObject{"feed_id": tid, "ugc_id": union["ugc_id"]}
		writePublicEnvelope(w, JSONObject{"feed": JSONObject{"feed": feed}, "attach_info": "comments-next", "future": "keep"})
	}))
	defer server.Close()
	detail, err := testClient(server.URL).GetQzoneFeedDetail(context.Background(), strings.ToUpper(tid))
	if err != nil || detail["future"] != "keep" || detail["attach_info"] != "comments-next" {
		t.Fatalf("detail=%v err=%v", detail, err)
	}
}

func TestQzoneShareCard(t *testing.T) {
	noticeJSON := base64.StdEncoding.EncodeToString([]byte(`{"need_break":true,"tips":{"content":"分享后所有人可见"}}`))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["info"].(map[string]any)["busi_data"] != "original-transfer" {
			t.Errorf("body=%v", body)
		}
		writePublicEnvelope(w, JSONObject{"template_data": `{"app":"com.tencent.tuwen.lua"}`, "err": JSONObject{"code": 0}, "info": JSONObject{"busi_data": noticeJSON}})
	}))
	defer server.Close()
	share, err := testClient(server.URL).GetQzoneShareArk(context.Background(), publicTestFeed())
	if err != nil || !share.RequiresConfirmation || share.Notice == nil || *share.Notice != "分享后所有人可见" {
		t.Fatalf("share=%+v err=%v", share, err)
	}
}

func TestQzonePublicInteractions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/DoLike"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["like_key"] != "like-key" || body["like_type"] != float64(1) {
				t.Errorf("body=%v", body)
			}
			writePublicEnvelope(w, JSONObject{"like": JSONObject{"num": 1}})
		case strings.HasSuffix(r.URL.Path, "/AddComment"):
			writePublicEnvelope(w, JSONObject{"comment": JSONObject{"id": "comment"}})
		case strings.HasSuffix(r.URL.Path, "/Follow"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["target_uid"] != "author-uid" || body["follow_feed_id"] != "feed-1" {
				t.Errorf("body=%v", body)
			}
			writePublicEnvelope(w, JSONObject{"ret_code": "0"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := testClient(server.URL)
	if _, err := client.SetQzonePublicLike(context.Background(), publicTestFeed(), true); err != nil {
		t.Fatal(err)
	}
	user := JSONObject{"uin": "10001", "uid": "self"}
	if _, err := client.CommentQzonePublicFeed(context.Background(), publicTestFeed(), user, "中文 & +"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.SetQzonePublicFollow(context.Background(), publicTestFeed(), true); err != nil {
		t.Fatal(err)
	}
}

func TestQzonePublicVotesAndFeedLikesExactRequests(t *testing.T) {
	for _, test := range []struct {
		name       string
		feedLike   bool
		enable     bool
		service    string
		method     string
		command    string
		successKey string
	}{
		{name: "upvote", enable: true, service: "trpc.public_qzone.interaction.UFOComment", method: "Upvote", command: "0x9d18", successKey: "upvote"},
		{name: "downvote", enable: false, service: "trpc.public_qzone.interaction.UFOComment", method: "Downvote", command: "0x9d19", successKey: "upvote"},
		{name: "feed like", feedLike: true, enable: true, service: "trpc.qzone.interaction_writer.InteractionWriter", method: "DoLike", command: "0x9699", successKey: "like"},
		{name: "feed unlike", feedLike: true, enable: false, service: "trpc.qzone.interaction_writer.InteractionWriter", method: "UnLike", command: "0x969c", successKey: "like"},
	} {
		t.Run(test.name, func(t *testing.T) {
			feed := publicExactFeed()
			wantBody := publicExactBaseParams(feed)
			if test.feedLike {
				wantBody["like_key"] = "like-key"
				wantBody["like_type"] = 1
			}
			response := JSONObject{test.successKey: JSONObject{"num": 0}}
			if test.enable {
				response[test.successKey] = JSONObject{"num": 1}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assertExactPublicRequest(t, r, test.service, test.method, test.command, "1", wantBody)
				writePublicEnvelope(w, response)
			}))
			defer server.Close()
			client := testClient(server.URL)
			var result JSONObject
			var err error
			if test.feedLike {
				result, err = client.SetQzonePublicLike(context.Background(), feed, test.enable)
			} else {
				result, err = client.SetQzonePublicUpvote(context.Background(), feed, test.enable)
			}
			if err != nil {
				t.Fatalf("err=%v", err)
			}
			assertPublicJSONEqual(t, result, response)
		})
	}
}

func TestQzonePublicCommentAndReplyLikesExactRequests(t *testing.T) {
	feed := publicExactFeed()
	comment := publicExactComment()
	comment["like"] = JSONObject{"id": "comment-like-key"}
	reply := publicExactReply()
	reply["like"] = JSONObject{"id": "reply-like-key"}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		wantBody := publicExactBaseParams(feed)
		method, command := "DoLike", "0x9699"
		switch calls {
		case 1:
			wantBody["like_key"] = "comment-like-key"
			wantBody["like_type"] = 2
		case 2:
			method, command = "UnLike", "0x969c"
			wantBody["like_key"] = "reply-like-key"
			wantBody["like_type"] = 3
		default:
			t.Errorf("unexpected request %d", calls)
		}
		assertExactPublicRequest(t, r, "trpc.qzone.interaction_writer.InteractionWriter", method, command, "1", wantBody)
		writePublicEnvelope(w, JSONObject{"like": JSONObject{"count": 1}})
	}))
	defer server.Close()
	client := testClient(server.URL)
	if _, err := client.SetQzonePublicCommentLike(context.Background(), feed, comment, true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := client.SetQzonePublicCommentLike(context.Background(), feed, publicExactComment(), false, reply); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestQzonePublicCommentAndReplyCreateExactRequests(t *testing.T) {
	feed := publicExactFeed()
	user := publicExactUser()
	comment := publicExactComment()
	reply := publicExactReply()
	rich := []JSONObject{{"type": 0, "content": "文字"}, {"type": 2, "unknown": JSONObject{"keep": true}}}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		wantBody := publicExactBaseParams(feed)
		method, command := "AddComment", "0x9676"
		var response JSONObject
		switch calls {
		case 1:
			wantBody["comment"] = JSONObject{"user": user, "content": []any{JSONObject{"type": 0, "content": "中文 & +\n第二行"}}}
			response = JSONObject{"comment": comment}
		case 2:
			method, command = "AddReply", "0x9677"
			wantBody["comment"] = comment
			wantBody["reply"] = JSONObject{"user": user, "target_user": comment["user"], "content": rich}
			response = JSONObject{"reply": reply}
		case 3:
			method, command = "AddReply", "0x9677"
			wantBody["comment"] = comment
			wantBody["reply"] = JSONObject{"user": user, "target_user": reply["user"], "content": []any{JSONObject{"type": 0, "content": "回复"}}}
			response = JSONObject{"reply": reply}
		default:
			t.Errorf("unexpected request %d", calls)
			http.NotFound(w, r)
			return
		}
		assertExactPublicRequest(t, r, "trpc.qzone.interaction_writer.InteractionWriter", method, command, "1", wantBody)
		writePublicEnvelope(w, response)
	}))
	defer server.Close()
	client := testClient(server.URL)
	commentResult, err := client.CommentQzonePublicFeed(context.Background(), feed, user, "中文 & +\n第二行")
	if err != nil {
		t.Fatal(err)
	}
	assertPublicJSONEqual(t, commentResult, JSONObject{"comment": comment})
	replyResult, err := client.ReplyQzonePublicFeed(context.Background(), feed, user, comment, rich, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertPublicJSONEqual(t, replyResult, JSONObject{"reply": reply})
	replyResult, err = client.ReplyQzonePublicFeed(context.Background(), feed, user, comment, "回复", reply)
	if err != nil {
		t.Fatal(err)
	}
	assertPublicJSONEqual(t, replyResult, JSONObject{"reply": reply})
	if calls != 3 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestQzonePublicUnfollowExactRequest(t *testing.T) {
	feed := publicExactFeed()
	common := feed["cell_common"].(JSONObject)
	common["domain_type"] = json.Number("1")
	union := common["union_id"].(JSONObject)
	wantBody := JSONObject{
		"follow_from_type":   1,
		"target_uin":         "20002",
		"follow_feed_id":     union["uf_key"],
		"cell_feed_transfer": feed["cell_feed_transfer"],
	}
	response := JSONObject{"ret_code": "0"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertExactPublicRequest(t, r, "trpc.public_qzone.relation.RelationService", "Unfollow", "0x9d1b", "1", wantBody)
		writePublicEnvelope(w, response)
	}))
	defer server.Close()
	result, err := testClient(server.URL).SetQzonePublicFollow(context.Background(), feed, false)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	assertPublicJSONEqual(t, result, response)
}

func TestQzonePublicDeleteAndForwardExactRequests(t *testing.T) {
	feed := publicExactFeed()
	comment := publicExactComment()
	reply := publicExactReply()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		wantBody := publicExactBaseParams(feed)
		service := "trpc.qzone.interaction_writer.InteractionWriter"
		method, command, serviceType := "DeleteComment", "0x9989", "0"
		switch calls {
		case 1:
			wantBody["comment"] = comment
		case 2:
			method, command = "DeleteReply", "0x998a"
			wantBody["comment"] = comment
			wantBody["reply"] = reply
		case 3:
			service, method, command, serviceType = "trpc.qzone.feeds_writer.FeedsWriter", "ForwardFeed", "0x969a", "1"
			wantBody["reason"] = ""
		default:
			t.Errorf("unexpected request %d", calls)
			http.NotFound(w, r)
			return
		}
		assertExactPublicRequest(t, r, service, method, command, serviceType, wantBody)
		writePublicEnvelope(w, JSONObject{"unknown": "keep"})
	}))
	defer server.Close()
	client := testClient(server.URL)
	for _, call := range []func() (JSONObject, error){
		func() (JSONObject, error) {
			return client.DeleteQzonePublicComment(context.Background(), feed, comment)
		},
		func() (JSONObject, error) {
			return client.DeleteQzonePublicReply(context.Background(), feed, comment, reply)
		},
		func() (JSONObject, error) { return client.ForwardQzonePublicFeed(context.Background(), feed, "") },
	} {
		result, err := call()
		if err != nil {
			t.Fatal(err)
		}
		assertPublicJSONEqual(t, result, JSONObject{"unknown": "keep"})
	}
	if calls != 3 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestQzonePublicIndependentCommentReplyPagination(t *testing.T) {
	feed := publicExactFeed()
	comment := publicExactComment()
	reply := publicExactReply()
	detailResponse := JSONObject{
		"feed":        JSONObject{"feed": feed, "cell_comment": JSONObject{"comments": []any{comment}}},
		"attach_info": "comments-next", "has_more": true,
	}
	commentResponse := JSONObject{
		"cell_comment": JSONObject{"comments": []any{comment}}, "attach_info": "comments-end", "has_more": false,
	}
	firstReplyResponse := JSONObject{"replys": []any{reply}, "reply_attach_info": "reply-next", "has_more": true}
	lastReplyResponse := JSONObject{"replys": []any{}, "reply_attach_info": "reply-end", "has_more": false}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		wantBody := publicExactBaseParams(feed)
		method, command := "GetFeedDetail", "0x97b1"
		var response JSONObject
		switch calls {
		case 1:
			wantBody["feed_action_domain_type"] = 3
			wantBody["from_page"] = 1
			response = detailResponse
		case 2:
			method, command = "GetComment", "0x9bfd"
			wantBody["attach_info"] = "comments-next"
			response = commentResponse
		case 3:
			method, command = "GetReplies", "0x9bfe"
			wantBody["cur_comment"] = comment
			wantBody["comment_attach_info"] = ""
			wantBody["reply_attach_info"] = "reply-first"
			wantBody["page_size"] = 20
			response = firstReplyResponse
		case 4:
			method, command = "GetReplies", "0x9bfe"
			wantBody["cur_comment"] = comment
			wantBody["comment_attach_info"] = ""
			wantBody["reply_attach_info"] = "reply-next"
			wantBody["page_size"] = 5
			response = lastReplyResponse
		default:
			t.Errorf("unexpected request %d", calls)
			http.NotFound(w, r)
			return
		}
		assertExactPublicRequest(t, r, "trpc.qzone.feeds_reader.FeedsReader", method, command, "1", wantBody)
		writePublicEnvelope(w, response)
	}))
	defer server.Close()
	client := testClient(server.URL)
	for index, call := range []func() (JSONObject, error){
		func() (JSONObject, error) { return client.GetQzonePublicFeedDetail(context.Background(), feed) },
		func() (JSONObject, error) {
			return client.GetQzonePublicComments(context.Background(), feed, "comments-next")
		},
		func() (JSONObject, error) {
			return client.GetQzonePublicReplies(context.Background(), feed, comment, "", 20)
		},
		func() (JSONObject, error) {
			return client.GetQzonePublicReplies(context.Background(), feed, comment, "reply-next", 5)
		},
	} {
		result, err := call()
		if err != nil {
			t.Fatal(err)
		}
		assertPublicJSONEqual(t, result, []JSONObject{detailResponse, commentResponse, firstReplyResponse, lastReplyResponse}[index])
	}
	if calls != 4 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestQzonePublicActionResponseAndValidationFailures(t *testing.T) {
	feed := publicExactFeed()
	user := publicExactUser()
	comment := publicExactComment()
	comment["like"] = JSONObject{"id": "comment-like-key"}
	for _, test := range []struct {
		name string
		want string
		call func(*Client) (JSONObject, error)
	}{
		{name: "upvote", want: "缺少 upvote", call: func(client *Client) (JSONObject, error) {
			return client.SetQzonePublicUpvote(context.Background(), feed, false)
		}},
		{name: "feed like", want: "缺少 like", call: func(client *Client) (JSONObject, error) {
			return client.SetQzonePublicLike(context.Background(), feed, true)
		}},
		{name: "comment like", want: "缺少 like", call: func(client *Client) (JSONObject, error) {
			return client.SetQzonePublicCommentLike(context.Background(), feed, comment, true, nil)
		}},
		{name: "comment", want: "缺少 comment", call: func(client *Client) (JSONObject, error) {
			return client.CommentQzonePublicFeed(context.Background(), feed, user, "text")
		}},
		{name: "reply", want: "缺少 reply", call: func(client *Client) (JSONObject, error) {
			return client.ReplyQzonePublicFeed(context.Background(), feed, user, comment, "text", nil)
		}},
	} {
		t.Run(test.name+" missing success field", func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writePublicEnvelope(w, JSONObject{})
			}))
			defer server.Close()
			result, err := test.call(testClient(server.URL))
			if err == nil || !strings.Contains(err.Error(), test.want) || result != nil {
				t.Fatalf("result=%v err=%v, want %q", result, err, test.want)
			}
		})
	}

	t.Run("write envelope failure", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"retcode":4003,"message":"need login"}`)
		}))
		defer server.Close()
		result, err := testClient(server.URL).ForwardQzonePublicFeed(context.Background(), feed, "")
		if err == nil || !strings.Contains(err.Error(), "qzone public ForwardFeed failed: retcode=4003 need login") || result != nil {
			t.Fatalf("result=%v err=%v", result, err)
		}
	})

	t.Run("validation skips requests", func(t *testing.T) {
		requests := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests++
			writePublicEnvelope(w, JSONObject{})
		}))
		defer server.Close()
		client := testClient(server.URL)
		operations := []struct {
			want string
			call func() error
		}{
			{want: "like_key", call: func() error {
				_, err := client.SetQzonePublicCommentLike(context.Background(), feed, publicExactComment(), true, nil)
				return err
			}},
			{want: "user", call: func() error {
				_, err := client.ReplyQzonePublicFeed(context.Background(), feed, user, JSONObject{}, "text", nil)
				return err
			}},
			{want: "union_id", call: func() error {
				_, err := client.ForwardQzonePublicFeed(context.Background(), JSONObject{}, "")
				return err
			}},
		}
		for _, operation := range operations {
			if err := operation.call(); err == nil || !strings.Contains(err.Error(), operation.want) {
				t.Fatalf("err=%v, want %q", err, operation.want)
			}
		}
		if requests != 0 {
			t.Fatalf("validation made %d requests", requests)
		}
	})
}

func TestQzonePublicWriteTransportFailureIsNotRetried(t *testing.T) {
	transportErr := errors.New("connection closed")
	requests := 0
	client := testClient("http://public-qzone.invalid")
	client.http = &http.Client{Transport: groupWebRoundTripFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return nil, transportErr
	})}
	result, err := client.CommentQzonePublicFeed(context.Background(), publicExactFeed(), publicExactUser(), "text")
	if !errors.Is(err, transportErr) || result != nil || requests != 1 {
		t.Fatalf("requests=%d result=%v err=%v", requests, result, err)
	}
}

func TestQzonePublicEnvelopeRequiresNumericRetcode(t *testing.T) {
	for _, test := range []struct {
		name     string
		response string
		success  bool
	}{
		{name: "number", response: `{"retcode":0,"data":{"ok":true}}`, success: true},
		{name: "numeric string", response: `{"retcode":"0","data":{"ok":true}}`, success: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.response)
			}))
			defer server.Close()
			result, err := testClient(server.URL).GetQzonePublicFeedDetail(context.Background(), publicTestFeed())
			if test.success {
				if err != nil || result["ok"] != true {
					t.Fatalf("result=%v err=%v", result, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "retcode=0") {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestQzonePublicEnvelopeFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"retcode":4003,"message":"need login"}`)
	}))
	defer server.Close()
	_, err := testClient(server.URL).GetQzonePublicFeedDetail(context.Background(), publicTestFeed())
	if err == nil || !strings.Contains(err.Error(), "4003") {
		t.Fatalf("err=%v", err)
	}
}
