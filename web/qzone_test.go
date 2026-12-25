package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const exactQzoneBKN = "193466931"

var exactQzoneCookies = CookieString(testCookies())

func assertExactQzoneRequest(t *testing.T, r *http.Request, method, path string, query, form url.Values) {
	t.Helper()
	if r.Method != method {
		t.Errorf("method=%s, want %s", r.Method, method)
	}
	if r.URL.Path != path {
		t.Errorf("path=%s, want %s", r.URL.Path, path)
	}
	if !reflect.DeepEqual(r.URL.Query(), query) {
		t.Errorf("query=%v, want %v", r.URL.Query(), query)
	}
	if got := r.Header.Get("Cookie"); got != exactQzoneCookies {
		t.Errorf("Cookie=%q, want %q", got, exactQzoneCookies)
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Errorf("read request body: %v", err)
		return
	}
	if form == nil {
		if len(body) != 0 {
			t.Errorf("body=%q, want empty", body)
		}
		return
	}
	if got := r.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type=%q", got)
	}
	parsed, err := url.ParseQuery(string(body))
	if err != nil {
		t.Errorf("parse form %q: %v", body, err)
		return
	}
	if !reflect.DeepEqual(parsed, form) {
		t.Errorf("form=%v, want %v", parsed, form)
	}
}

func exactQzoneQuery() url.Values {
	return url.Values{"g_tk": {exactQzoneBKN}}
}

func TestQzoneParsersAndSanitizedFeedFixture(t *testing.T) {
	parsed, err := ParseQzoneJSON(`_preloadCallback({"code":0,"msglist":[]});`)
	if err != nil || parsed["code"].(json.Number).String() != "0" {
		t.Fatalf("parsed=%v err=%v", parsed, err)
	}
	if _, err := ParseQzoneJSON("<html>login</html>"); err == nil {
		t.Fatal("accepted HTML error page")
	}
	fixture, err := os.ReadFile("testdata/qzone-feeds-sample.jsonp")
	if err != nil {
		t.Fatal(err)
	}
	callback, err := ParseQzoneCallback(string(fixture))
	if err != nil {
		t.Fatal(err)
	}
	page, err := mapQzoneFeeds(callback)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Feeds) != 1 || page.Feeds[0].UIN != 20050606 || page.Feeds[0].Key != "aef23101297f236ae4f10600" || page.HasMore {
		t.Fatalf("page=%+v", page)
	}
	feed := page.Feeds[0]
	if feed.TID == nil || *feed.TID != feed.Key || feed.Content == nil || !strings.Contains(*feed.Content, "QQ空间") || strings.Contains(*feed.Content, "展开全文") || feed.ContentComplete == nil || *feed.ContentComplete {
		t.Fatalf("content=%+v", feed.QzoneFeedContent)
	}
	if feed.LikeCount == nil || *feed.LikeCount != 3173513 || feed.CommentCount != nil || len(feed.Images) != 0 {
		t.Fatalf("counts/images=%+v", feed.QzoneFeedContent)
	}
}

func TestQzoneCallbackRejectsExecutableForms(t *testing.T) {
	for _, body := range []string{
		`_preloadCallback({x: process})`, `_preloadCallback({x: callback.constructor})`,
		`_preloadCallback({x: (function(){return 1})()})`, `_preloadCallback(eval("1+1"))`,
	} {
		if _, err := ParseQzoneCallback(body); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	parsed, err := ParseQzoneCallback(`_preloadCallback({s:'\x3Cb\x3E&\/x',"__proto__":{"polluted":1}})`)
	if err != nil || parsed["s"] != "<b>&/x" || parsed["__proto__"] != nil {
		t.Fatalf("parsed=%v err=%v", parsed, err)
	}
}

func TestQzoneFeedContentExclusions(t *testing.T) {
	result := ParseQzoneFeedContent(`<div class="f-item" data-key="post"><div class="f-info">&lt;b&gt;&#128512;<script>throw 1</script><style>secret</style><p>Next</p></div><div class="f-ct-video"><a class="img-item"><img src="https://example.com/video.jpg"></a></div><div class="mod-comments"><a class="img-item"><img src="https://example.com/comment.jpg"></a></div><a class="img-item"><img truesrc="//example.com/photo.jpg?a=1&amp;b=2"></a></div>`, "post", 10002, 311, "", nil)
	if result.Content == nil || *result.Content != "<b>😀\nNext" || len(result.Images) != 1 || result.Images[0] != "https://example.com/photo.jpg?a=1&b=2" {
		t.Fatalf("result=%+v", result)
	}
}

func TestQzoneFeedContentNullishImageAttributes(t *testing.T) {
	result := ParseQzoneFeedContent(`<div class="f-item" data-key="post"><a class="img-item" data-url3="https://example.com/url3.jpg"></a><a class="img-item" data-originurl="" data-url3="https://example.com/ignored-url3.jpg"></a><a class="img-item"><img truesrc="" src="https://example.com/ignored-src.jpg"></a><a class="img-item"><img src="https://example.com/src.jpg"></a></div>`, "post", 10002, 311, nil, nil)
	want := []string{"https://example.com/url3.jpg", "https://example.com/src.jpg"}
	if len(result.Images) != len(want) {
		t.Fatalf("images=%v", result.Images)
	}
	for index := range want {
		if result.Images[index] != want[index] {
			t.Fatalf("images=%v", result.Images)
		}
	}
}

func TestQzoneMsgListFallback(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.Contains(r.URL.Path, "taotao.qzone.qq.com") {
			_, _ = io.WriteString(w, `{"code":-10000,"message":"rate limited"}`)
			return
		}
		if !strings.Contains(r.URL.Path, "taotao.qq.com") || r.Header.Get("Referer") != serverURL(r)+"/10000" {
			t.Errorf("path=%s referer=%s", r.URL.Path, r.Header.Get("Referer"))
		}
		_, _ = io.WriteString(w, `{"code":0,"total":1,"msglist":[{"tid":"T1","content":"hi","created_time":1700000000,"cmtnum":2,"secret":0,"pic":[{"url1":"a","url3":"c"}]}]}`)
	}))
	defer server.Close()
	result, err := testClient(server.URL).GetQzoneMsgList(context.Background(), "10000", 0, 20)
	if err != nil || calls != 2 || len(result.MsgList) != 1 || result.MsgList[0].Images[0] != "c" {
		t.Fatalf("calls=%d result=%+v err=%v", calls, result, err)
	}
}

func serverURL(r *http.Request) string {
	return "http://" + r.Host
}

func TestQzonePublishAndUpload(t *testing.T) {
	var publishForm, uploadForm url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_publish_v6":
			publishForm = r.PostForm
			_, _ = io.WriteString(w, `{"code":0,"t1_tid":"NEWTID","t1_time":"1700000000"}`)
		case "/cgi-bin/upload/cgi_upload_image":
			uploadForm = r.PostForm
			_, _ = io.WriteString(w, `<script>frameElement.callback({"code":0,"data":{"albumid":"12345","lloc":"abc","url":"https://example/image.jpg","type":22,"height":800,"width":600}});</script>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := testClient(server.URL)
	published, err := client.PublishQzoneMsg(context.Background(), "10000", "hello 世界 & friends", QzonePublishOptions{UGCRight: 16, TargetUINs: "10001 | 10002|10001"})
	if err != nil || published.TID != "NEWTID" || publishForm.Get("allow_uins") != "10001|10002" || publishForm.Get("con") != "hello 世界 & friends" {
		t.Fatalf("published=%+v form=%v err=%v", published, publishForm, err)
	}
	uploaded, err := client.UploadQzoneImage(context.Background(), "10000", "AQID")
	if err != nil || uploaded.RichVal != ",12345,abc,abc,22,800,600,,800,600" || uploadForm.Get("picfile") != "AQID" {
		t.Fatalf("uploaded=%+v form=%v err=%v", uploaded, uploadForm, err)
	}
}

func TestQzoneRejectsMissingPublishID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"code":0,"t1_time":"1700000000"}`)
	}))
	defer server.Close()
	_, err := testClient(server.URL).PublishQzoneMsg(context.Background(), "10000", "hi", QzonePublishOptions{})
	if err == nil || !strings.Contains(err.Error(), "tid") {
		t.Fatalf("err=%v", err)
	}
}

func TestQzoneMsgListAndPublishCodeContracts(t *testing.T) {
	t.Run("message list ignores subcode", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"code":0,"subcode":-7,"total":0,"msglist":[]}`)
		}))
		defer server.Close()
		result, err := testClient(server.URL).GetQzoneMsgList(context.Background(), "10000", 0, 20)
		if err != nil || result.Total != 0 || result.MsgList == nil || len(result.MsgList) != 0 {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	})

	t.Run("publish ignores subcode", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"code":0,"subcode":-7,"t1_tid":"NEWTID","t1_time":"1700000000"}`)
		}))
		defer server.Close()
		result, err := testClient(server.URL).PublishQzoneMsg(context.Background(), "10000", "hello", QzonePublishOptions{})
		if err != nil || result.TID != "NEWTID" {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	})

	for _, test := range []struct {
		name string
		body string
		call func(*Client) error
	}{
		{
			name: "message list rejects nonzero code",
			body: `{"code":-3000,"subcode":0,"message":"need login"}`,
			call: func(client *Client) error {
				_, err := client.GetQzoneMsgList(context.Background(), "10000", 0, 20)
				return err
			},
		},
		{
			name: "publish rejects nonzero code",
			body: `{"code":-10000,"subcode":0,"message":"too frequent"}`,
			call: func(client *Client) error {
				_, err := client.PublishQzoneMsg(context.Background(), "10000", "hello", QzonePublishOptions{})
				return err
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			if err := test.call(testClient(server.URL)); err == nil || !strings.Contains(err.Error(), "code=") {
				t.Fatalf("err=%v", err)
			}
		})
	}

	t.Run("sibling delete still rejects subcode", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"code":0,"subcode":-12,"message":"sub error"}`)
		}))
		defer server.Close()
		err := testClient(server.URL).DeleteQzoneMsg(context.Background(), "10000", "TID")
		if err == nil || !strings.Contains(err.Error(), "subcode=-12") {
			t.Fatalf("err=%v", err)
		}
	})
}

func TestQzoneMsgListAndPublishMalformedAndTransportFailures(t *testing.T) {
	operations := []struct {
		name string
		call func(*Client) error
	}{
		{
			name: "message list",
			call: func(client *Client) error {
				_, err := client.GetQzoneMsgList(context.Background(), "10000", 0, 20)
				return err
			},
		},
		{
			name: "publish",
			call: func(client *Client) error {
				_, err := client.PublishQzoneMsg(context.Background(), "10000", "hello", QzonePublishOptions{})
				return err
			},
		},
	}
	for _, operation := range operations {
		t.Run(operation.name+" malformed JSON", func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, `not json`)
			}))
			defer server.Close()
			if err := operation.call(testClient(server.URL)); err == nil {
				t.Fatal("accepted malformed response")
			}
		})

		t.Run(operation.name+" transport", func(t *testing.T) {
			transportErr := errors.New("socket closed")
			client := groupWebTransportErrorClient(transportErr)
			if err := operation.call(client); !errors.Is(err, transportErr) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestQzoneDetailAndReply(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/proxy/domain/taotao.qq.com/cgi-bin/emotion_cgi_msgdetail_v6":
			_, _ = io.WriteString(w, `_preloadCallback({"code":0,"tid":"T1","content":"Post","cmtnum":12,"commentlist":[{"tid":0,"uin":"20002","name":"Reader","create_time":"1700000001","content":"Hello","list_3":[{"tid":1,"uin":10000,"name":"Bot","create_time":1700000002,"content":"Thanks"}]}]});`)
		case "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_addreply_ugc":
			_ = r.ParseForm()
			if r.PostForm.Get("topicId") != "20002_T1" || r.PostForm.Get("hostuin") != "10000" {
				t.Errorf("form=%v", r.PostForm)
			}
			_, _ = io.WriteString(w, `{"code":0,"data":{"id":0}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := testClient(server.URL)
	detail, err := client.GetQzoneMsgDetail(context.Background(), "30003", "T1", 0, 20)
	if err != nil || len(detail.Comments) != 1 || detail.Comments[0].Replies[0].ParentCommentID != "0" {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}
	reply, err := client.ReplyQzoneComment(context.Background(), "10000", "20002", "T1", "Reply", QzoneReplyTarget{CommentID: "0", CommentUIN: "30003"})
	if err != nil || reply.CommentID != "0" {
		t.Fatalf("reply=%+v err=%v", reply, err)
	}
}

func TestQzoneReplyRequiresID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"code":0,"data":{}}`)
	}))
	defer server.Close()
	_, err := testClient(server.URL).ReplyQzoneComment(context.Background(), "10000", "20002", "T1", "Reply", QzoneReplyTarget{CommentID: "0", CommentUIN: "30003"})
	if err == nil || !strings.Contains(err.Error(), "check delivery") {
		t.Fatalf("err=%v", err)
	}
}

func TestBuildQzoneUpdatePayload(t *testing.T) {
	form, err := BuildQzoneUpdatePayload(JSONObject{
		"tid": "T2", "uin": json.Number("10000"), "content": "ignored", "conlist": []any{JSONObject{"con": "pi"}, JSONObject{"con": "cs"}},
		"richtype": json.Number("1"), "pic": []any{JSONObject{"pic_id": "X,ALBUM1,LLOC1,extra", "pictype": json.Number("22"), "height": json.Number("800"), "width": json.Number("600"), "url1": "https://photo/a.jpg?bo=abc%2Cdef&x=1"}},
	}, "10000")
	if err != nil || form.Get("con") != "pics" || form.Get("richval") != ",ALBUM1,LLOC1,LLOC1,22,800,600,,0,0" || form.Get("pic_bo") != "abc,def\tabc,def" {
		t.Fatalf("form=%v err=%v", form, err)
	}
}

func TestBuildQzoneUpdatePayloadNullishMetadata(t *testing.T) {
	form, err := BuildQzoneUpdatePayload(JSONObject{
		"tid": "T3", "uin": nil, "richtype": json.Number("1"), "t1_subtype": nil, "subrichtype": json.Number("2"),
		"pic": []any{
			JSONObject{"pic_id": "X,ALBUM1,LLOC1", "pictype": nil, "type": json.Number("7"), "height": nil, "b_height": json.Number("480"), "width": nil, "b_width": json.Number("640")},
			JSONObject{"pic_id": "X,ALBUM2,LLOC2", "pictype": nil, "type": nil, "height": nil, "b_height": nil, "width": nil, "b_width": nil},
			JSONObject{"pic_id": "X,ALBUM3,LLOC3", "pictype": "", "type": json.Number("9"), "height": "", "b_height": json.Number("900"), "width": "", "b_width": json.Number("900")},
		},
	}, "10000")
	wantRichVal := strings.Join([]string{
		",ALBUM1,LLOC1,LLOC1,7,480,640,,0,0",
		",ALBUM2,LLOC2,LLOC2,22,0,0,,0,0",
		",ALBUM3,LLOC3,LLOC3,,,,,0,0",
	}, "\t")
	if err != nil || form.Get("richval") != wantRichVal || form.Get("subrichtype") != "2" || form.Get("hostuin") != "10000" {
		t.Fatalf("form=%v err=%v", form, err)
	}
}

func TestDeleteQzoneMsgExactFormAndCodes(t *testing.T) {
	for _, test := range []struct {
		name      string
		response  string
		wantError string
	}{
		{name: "success", response: `{"code":0,"subcode":0,"message":""}`},
		{name: "absent codes are success", response: `{"message":""}`},
		{name: "code precedes subcode", response: `{"code":-4001,"subcode":-12,"message":"no permission"}`, wantError: "qzone delete failed: code=-4001 no permission"},
		{name: "subcode failure", response: `{"code":0,"subcode":-12,"message":"sub error"}`, wantError: "qzone delete failed: subcode=-12 sub error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assertExactQzoneRequest(t, r, http.MethodPost, "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_delete_v6", exactQzoneQuery(), url.Values{
					"hostuin": {"10000"}, "tid": {"TID123"}, "t1_source": {"1"}, "code_version": {"1"},
					"format": {"fs"}, "qzreferrer": {server.URL + "/10000"},
				})
				_, _ = io.WriteString(w, test.response)
			}))
			defer server.Close()
			err := testClient(server.URL).DeleteQzoneMsg(context.Background(), "10000", "TID123")
			if test.wantError == "" && err != nil {
				t.Fatalf("err=%v", err)
			}
			if test.wantError != "" && (err == nil || !strings.Contains(err.Error(), test.wantError)) {
				t.Fatalf("err=%v, want %q", err, test.wantError)
			}
		})
	}
}

func TestSetQzoneLikeExactFormsAndCodes(t *testing.T) {
	for _, test := range []struct {
		name      string
		like      bool
		abstime   int64
		response  string
		wantError string
	}{
		{name: "like", like: true, abstime: 1700000000, response: `{"code":0,"subcode":0}`},
		{name: "unlike with zero abstime", like: false, response: `{"code":0}`},
		{name: "like code precedes subcode", like: true, response: `{"code":-3000,"subcode":-7,"message":"no perm"}`, wantError: "qzone like failed: code=-3000 no perm"},
		{name: "unlike subcode", like: false, response: `{"code":0,"subcode":-7,"message":"denied"}`, wantError: "qzone unlike failed: subcode=-7 denied"},
	} {
		t.Run(test.name, func(t *testing.T) {
			cgi := "internal_unlike_app"
			if test.like {
				cgi = "internal_dolike_app"
			}
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				unikey := "http://user.qzone.qq.com/20002/mood/TIDX"
				assertExactQzoneRequest(t, r, http.MethodPost, "/proxy/domain/w.qzone.qq.com/cgi-bin/likes/"+cgi, exactQzoneQuery(), url.Values{
					"qzreferrer": {server.URL + "/10000"}, "opuin": {"10000"}, "unikey": {unikey}, "curkey": {unikey},
					"appid": {"311"}, "typeid": {"0"}, "abstime": {strconv.FormatInt(test.abstime, 10)}, "fid": {"TIDX"},
					"from": {"1"}, "active": {"0"}, "fupdate": {"1"}, "format": {"json"},
				})
				_, _ = io.WriteString(w, test.response)
			}))
			defer server.Close()
			err := testClient(server.URL).SetQzoneLike(context.Background(), "10000", "20002", "TIDX", test.like, test.abstime)
			if test.wantError == "" && err != nil {
				t.Fatalf("err=%v", err)
			}
			if test.wantError != "" && (err == nil || !strings.Contains(err.Error(), test.wantError)) {
				t.Fatalf("err=%v, want %q", err, test.wantError)
			}
		})
	}
}

func TestCommentQzoneMsgExactFormsAndResponses(t *testing.T) {
	richType := 1
	for _, test := range []struct {
		name      string
		content   string
		rich      QzoneRichOptions
		response  string
		wantID    string
		wantError string
	}{
		{name: "numeric comment id", content: "说得好 & 顶", response: `{"code":0,"commentid":987}`, wantID: "987"},
		{name: "camel case comment id", content: "hi", response: `{"code":0,"commentId":"abc"}`, wantID: "abc"},
		{name: "missing comment id", content: "hi", response: `{"code":0}`},
		{name: "direct URL rich values", content: "pics", rich: QzoneRichOptions{RichType: &richType, RichVal: "https://example.qzone.qq.com/a.jpg\thttps://example.qzone.qq.com/b.jpg"}, response: `{"code":0,"commentid":987}`, wantID: "987"},
		{name: "code precedes subcode", content: "hi", response: `{"code":-3000,"subcode":-7,"message":"forbidden"}`, wantError: "qzone comment failed: code=-3000 forbidden"},
		{name: "subcode failure", content: "hi", response: `{"code":0,"subcode":-7,"message":"denied"}`, wantError: "qzone comment failed: subcode=-7 denied"},
	} {
		t.Run(test.name, func(t *testing.T) {
			richTypeValue, richVal := "", ""
			if test.rich.RichType != nil {
				richTypeValue = strconv.Itoa(*test.rich.RichType)
				richVal = test.rich.RichVal
			}
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assertExactQzoneRequest(t, r, http.MethodPost, "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_re_feeds", exactQzoneQuery(), url.Values{
					"qzreferrer": {server.URL + "/10000"}, "inCharset": {"utf-8"}, "outCharset": {"utf-8"},
					"hostUin": {"20002"}, "format": {"json"}, "ref": {"feeds"}, "topicId": {"20002_TIDX__1"},
					"feedsType": {"100"}, "private": {"0"}, "paramstr": {"1"}, "richtype": {richTypeValue},
					"richval": {richVal}, "isSignIn": {""}, "uin": {"10000"}, "content": {test.content},
					"plat": {"qzone"}, "source": {"ic"}, "platformid": {"52"},
				})
				_, _ = io.WriteString(w, test.response)
			}))
			defer server.Close()
			result, err := testClient(server.URL).CommentQzoneMsg(context.Background(), "10000", "20002", "TIDX", test.content, test.rich)
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) || result != nil {
					t.Fatalf("result=%+v err=%v, want %q", result, err, test.wantError)
				}
				return
			}
			if err != nil || result == nil || result.CommentID != test.wantID {
				t.Fatalf("result=%+v err=%v, want id %q", result, err, test.wantID)
			}
		})
	}
}

func TestSetQzoneBlackExactFormsAndCodes(t *testing.T) {
	for _, test := range []struct {
		name      string
		ban       bool
		response  string
		wantError string
	}{
		{name: "ban", ban: true, response: `frameElement.callback({"code":0,"subcode":0,"data":{name:"Ack"}});`},
		{name: "unban", ban: false, response: `frameElement.callback({"code":0,"subcode":0,"data":{name:"Ack"}});`},
		{name: "subcode precedes code", ban: true, response: `{"code":-3000,"subcode":-12,"msg":"denied"}`, wantError: "qzone ban failed: subcode=-12 denied"},
		{name: "code failure", ban: false, response: `{"code":-3000,"subcode":0,"message":"no permission"}`, wantError: "qzone unban failed: code=-3000 no permission"},
	} {
		t.Run(test.name, func(t *testing.T) {
			action := "2"
			if test.ban {
				action = "1"
			}
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assertExactQzoneRequest(t, r, http.MethodPost, "/proxy/domain/w.qzone.qq.com/cgi-bin/right/cgi_black_action_new", exactQzoneQuery(), url.Values{
					"uin": {"10000"}, "act_uin": {"20002"}, "action": {action}, "fupdate": {"1"},
					"qzreferrer": {server.URL + "/10000/main"},
				})
				_, _ = io.WriteString(w, test.response)
			}))
			defer server.Close()
			err := testClient(server.URL).SetQzoneBlack(context.Background(), "10000", "20002", test.ban)
			if test.wantError == "" && err != nil {
				t.Fatalf("err=%v", err)
			}
			if test.wantError != "" && (err == nil || !strings.Contains(err.Error(), test.wantError)) {
				t.Fatalf("err=%v, want %q", err, test.wantError)
			}
		})
	}
}

func TestUpdateQzoneMsgRightExactDetailAndFullUpdate(t *testing.T) {
	calls := 0
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch calls {
		case 1:
			assertExactQzoneRequest(t, r, http.MethodGet, "/proxy/domain/taotao.qq.com/cgi-bin/emotion_cgi_msgdetail_v6", url.Values{
				"tid": {"T1"}, "uin": {"10000"}, "t1_source": {"1"}, "not_trunc_con": {"1"},
				"need_right": {"1"}, "not_adapt_outpic": {"1"}, "g_tk": {exactQzoneBKN},
			}, nil)
			_, _ = io.WriteString(w, `_Callback({"code":0,"subcode":0,"tid":"T1","uin":10000,"content":"ignored","conlist":[{"con":"pi"},{"con":"cs"}],"ugc_right":1,"to_sign":0,"ugcright_id":"RIGHT1","feedversion":"2","ver":3,"code_version":"4","richtype":1,"pic_template":"pic-template","special_url":"special","t1_subtype":1,"pic":[{"pic_id":"X,ALBUM1,LLOC1,extra","pictype":22,"height":800,"width":600,"url1":"https://photo.example/a.jpg?bo=abc%2Cdef&x=1"}]});`)
		case 2:
			assertExactQzoneRequest(t, r, http.MethodPost, "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_update", exactQzoneQuery(), url.Values{
				"syn_tweet_verson": {"1"}, "tid": {"T1"}, "paramstr": {"1"}, "pic_template": {"pic-template"},
				"richtype": {"1"}, "richval": {",ALBUM1,LLOC1,LLOC1,22,800,600,,0,0"}, "special_url": {"special"},
				"subrichtype": {"1"}, "pic_bo": {"abc,def\tabc,def"}, "con": {"pics"}, "feedversion": {"2"},
				"ver": {"3"}, "ugc_right": {"64"}, "to_sign": {"0"}, "ugcright_id": {"RIGHT1"},
				"hostuin": {"10000"}, "code_version": {"4"}, "format": {"fs"}, "qzreferrer": {server.URL + "/10000"},
			})
			_, _ = io.WriteString(w, `frameElement.callback({"code":0,"subcode":0,"ugc_right":64});`)
		default:
			t.Errorf("unexpected request %d", calls)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	result, err := testClient(server.URL).UpdateQzoneMsgRight(context.Background(), "10000", "T1", 64, "ignored")
	if err != nil || result == nil || result.UGCRight != 64 || calls != 2 {
		t.Fatalf("calls=%d result=%+v err=%v", calls, result, err)
	}
}

func TestUpdateQzoneMsgRightRestrictedExactForm(t *testing.T) {
	calls := 0
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			assertExactQzoneRequest(t, r, http.MethodGet, "/proxy/domain/taotao.qq.com/cgi-bin/emotion_cgi_msgdetail_v6", url.Values{
				"tid": {"T1"}, "uin": {"10000"}, "t1_source": {"1"}, "not_trunc_con": {"1"},
				"need_right": {"1"}, "not_adapt_outpic": {"1"}, "g_tk": {exactQzoneBKN},
			}, nil)
			_, _ = io.WriteString(w, `{"code":0,"subcode":0,"tid":"T1","uin":10000,"content":"hello","ugc_right":1}`)
			return
		}
		assertExactQzoneRequest(t, r, http.MethodPost, "/proxy/domain/taotao.qzone.qq.com/cgi-bin/emotion_cgi_update", exactQzoneQuery(), url.Values{
			"syn_tweet_verson": {"1"}, "tid": {"T1"}, "paramstr": {"1"}, "pic_template": {""},
			"richtype": {""}, "richval": {""}, "special_url": {""}, "subrichtype": {""}, "pic_bo": {""},
			"con": {"hello"}, "feedversion": {"1"}, "ver": {"1"}, "ugc_right": {"16"}, "to_sign": {"0"},
			"ugcright_id": {"T1"}, "hostuin": {"10000"}, "code_version": {"1"}, "format": {"fs"},
			"qzreferrer": {server.URL + "/10000"}, "allow_uins": {"10001|10002"},
		})
		_, _ = io.WriteString(w, `{"code":0,"subcode":0}`)
	}))
	defer server.Close()
	result, err := testClient(server.URL).UpdateQzoneMsgRight(context.Background(), "10000", "T1", 16, "10001|10001|10002")
	if err != nil || result == nil || result.UGCRight != 16 || calls != 2 {
		t.Fatalf("calls=%d result=%+v err=%v", calls, result, err)
	}
}

func TestUpdateQzoneMsgRightFailures(t *testing.T) {
	t.Run("detail failure skips update", func(t *testing.T) {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			assertExactQzoneRequest(t, r, http.MethodGet, "/proxy/domain/taotao.qq.com/cgi-bin/emotion_cgi_msgdetail_v6", url.Values{
				"tid": {"T1"}, "uin": {"10000"}, "t1_source": {"1"}, "not_trunc_con": {"1"},
				"need_right": {"1"}, "not_adapt_outpic": {"1"}, "g_tk": {exactQzoneBKN},
			}, nil)
			_, _ = io.WriteString(w, `{"code":-3000,"subcode":0,"message":"need login"}`)
		}))
		defer server.Close()
		_, err := testClient(server.URL).UpdateQzoneMsgRight(context.Background(), "10000", "T1", 64, "")
		if err == nil || !strings.Contains(err.Error(), "code=-3000") || calls != 1 {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	})

	t.Run("update subcode precedes code", func(t *testing.T) {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if calls == 1 {
				_, _ = io.WriteString(w, `{"code":0,"subcode":0,"tid":"T1","uin":10000,"content":"hello"}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":-100,"subcode":-200,"message":"denied"}`)
		}))
		defer server.Close()
		_, err := testClient(server.URL).UpdateQzoneMsgRight(context.Background(), "10000", "T1", 64, "")
		if err == nil || !strings.Contains(err.Error(), "qzone update right failed: subcode=-200 denied") || calls != 2 {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	})
}

func TestQzoneActionValidationAndFailures(t *testing.T) {
	richType := 1
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = io.WriteString(w, `{"code":0}`)
	}))
	defer server.Close()
	client := testClient(server.URL)
	for _, test := range []struct {
		name string
		want string
		call func() error
	}{
		{name: "delete tid", want: "tid is required", call: func() error { return client.DeleteQzoneMsg(context.Background(), "10000", "") }},
		{name: "like tid", want: "tid is required", call: func() error { return client.SetQzoneLike(context.Background(), "10000", "20002", "", true, 0) }},
		{name: "comment tid", want: "tid is required", call: func() error {
			_, err := client.CommentQzoneMsg(context.Background(), "10000", "20002", "", "hi", QzoneRichOptions{})
			return err
		}},
		{name: "comment content", want: "content is required", call: func() error {
			_, err := client.CommentQzoneMsg(context.Background(), "10000", "20002", "TIDX", "", QzoneRichOptions{})
			return err
		}},
		{name: "comment rich type without value", want: "richType and richval", call: func() error {
			_, err := client.CommentQzoneMsg(context.Background(), "10000", "20002", "TIDX", "hi", QzoneRichOptions{RichType: &richType})
			return err
		}},
		{name: "comment rich value without type", want: "richType and richval", call: func() error {
			_, err := client.CommentQzoneMsg(context.Background(), "10000", "20002", "TIDX", "hi", QzoneRichOptions{RichVal: "https://example.com/img.jpg"})
			return err
		}},
		{name: "black target", want: "targetUin is required", call: func() error { return client.SetQzoneBlack(context.Background(), "10000", "", true) }},
		{name: "update tid", want: "tid is required", call: func() error {
			_, err := client.UpdateQzoneMsgRight(context.Background(), "10000", "", 64, "")
			return err
		}},
		{name: "update right", want: "ugc_right must be one of", call: func() error {
			_, err := client.UpdateQzoneMsgRight(context.Background(), "10000", "T1", 2, "")
			return err
		}},
		{name: "update targets", want: "target_uins is required", call: func() error {
			_, err := client.UpdateQzoneMsgRight(context.Background(), "10000", "T1", 128, "")
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.call(); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err=%v, want %q", err, test.want)
			}
		})
	}
	if requests != 0 {
		t.Fatalf("validation made %d requests", requests)
	}
}

func TestQzoneActionMalformedAndTransportFailures(t *testing.T) {
	operations := []struct {
		name string
		call func(*Client) error
	}{
		{name: "delete", call: func(client *Client) error { return client.DeleteQzoneMsg(context.Background(), "10000", "TID") }},
		{name: "like", call: func(client *Client) error {
			return client.SetQzoneLike(context.Background(), "10000", "20002", "TID", true, 0)
		}},
		{name: "comment", call: func(client *Client) error {
			_, err := client.CommentQzoneMsg(context.Background(), "10000", "20002", "TID", "hi", QzoneRichOptions{})
			return err
		}},
		{name: "black", call: func(client *Client) error { return client.SetQzoneBlack(context.Background(), "10000", "20002", true) }},
		{name: "update", call: func(client *Client) error {
			_, err := client.UpdateQzoneMsgRight(context.Background(), "10000", "TID", 64, "")
			return err
		}},
	}
	for _, operation := range operations {
		t.Run(operation.name+" malformed response", func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, `not json`)
			}))
			defer server.Close()
			if err := operation.call(testClient(server.URL)); err == nil {
				t.Fatal("accepted malformed response")
			}
		})
		t.Run(operation.name+" transport", func(t *testing.T) {
			transportErr := errors.New("socket closed")
			if err := operation.call(groupWebTransportErrorClient(transportErr)); !errors.Is(err, transportErr) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestQzoneProfile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"code":0,"data":{"spacename":"我的空间","desc":"生活 & 照片"}}`)
			return
		}
		_ = r.ParseForm()
		if r.PostForm.Get("mb") != "6144" || r.PostForm.Get("desc") != "第一行\n第二行" {
			t.Errorf("form=%v", r.PostForm)
		}
		_, _ = io.WriteString(w, `{"code":0}`)
	}))
	defer server.Close()
	client := testClient(server.URL)
	profile, err := client.GetQzoneProfile(context.Background(), "10000", "")
	if err != nil || profile.Name != "我的空间" {
		t.Fatalf("profile=%+v err=%v", profile, err)
	}
	name, description := "名称", "第一行\r\n第二行"
	if err := client.SetQzoneProfile(context.Background(), "10000", QzoneProfileUpdate{Name: &name, Description: &description}); err != nil {
		t.Fatal(err)
	}
}

func TestQzoneBase64Normalization(t *testing.T) {
	normalized, err := normalizeQzoneImageBase64("base64://data:image/png;base64,AQID")
	if err != nil || normalized != "AQID" {
		t.Fatalf("normalized=%q err=%v", normalized, err)
	}
	if _, err := normalizeQzoneImageBase64("not base64?"); err == nil {
		t.Fatal("accepted invalid base64")
	}
	if _, err := base64.StdEncoding.DecodeString(normalized); err != nil {
		t.Fatal(err)
	}
}
