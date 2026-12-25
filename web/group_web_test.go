package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

type groupWebRoundTripFunc func(*http.Request) (*http.Response, error)

func (f groupWebRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func groupWebTransportErrorClient(err error) *Client {
	client := testClient("http://group-web.invalid")
	client.http = &http.Client{Transport: groupWebRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, err
	})}
	return client
}

func TestGroupNoticePublishAndDelete(t *testing.T) {
	var publishForm, deleteForm url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/announce/add_qun_notice":
			_ = r.ParseForm()
			publishForm = r.PostForm
			if r.URL.Query().Get("bkn") != CalculateBKN("PSK") {
				t.Errorf("url bkn=%s", r.URL.Query().Get("bkn"))
			}
			_, _ = io.WriteString(w, `{"ec":0,"new_fid":"FID"}`)
		case "/cgi-bin/announce/del_feed":
			_ = r.ParseForm()
			deleteForm = r.PostForm
			_, _ = io.WriteString(w, `{"ec":0}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := testClient(server.URL)
	result, err := client.SetGroupNotice(context.Background(), "12345", "regular & notice", GroupNoticeOptions{
		Pinned: IntOption(1), IsShowEditCard: IntOption(0), TipWindowType: IntOption(0), ConfirmRequired: IntOption(0),
		PicID: "pic-id", ImageWidth: 640, ImageHeight: 360,
	})
	if err != nil || result.NewFID != "FID" {
		t.Fatalf("publish result=%+v err=%v", result, err)
	}
	if publishForm.Get("bkn") != CalculateBKN("SK") || publishForm.Get("pic") != "pic-id" || publishForm.Get("imgWidth") != "640" {
		t.Fatalf("publish form=%v", publishForm)
	}
	var settings map[string]int
	if err := json.Unmarshal([]byte(publishForm.Get("settings")), &settings); err != nil || settings["tip_window_type"] != 0 {
		t.Fatalf("settings=%v err=%v", settings, err)
	}
	if ok := client.DeleteGroupNotice(context.Background(), "12345", "FID"); !ok || deleteForm.Get("fid") != "FID" {
		t.Fatalf("delete form=%v ok=%t", deleteForm, ok)
	}
}

func TestGroupNoticeRawResponseAndFailureContracts(t *testing.T) {
	t.Run("publish returns nonzero ec", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"ec":14,"em":"permission denied"}`)
		}))
		defer server.Close()
		result, err := testClient(server.URL).SetGroupNotice(context.Background(), "123", "notice", GroupNoticeOptions{})
		if err != nil || result.EC != 14 || result.EM != "permission denied" || result.NewFID != "" {
			t.Fatalf("publish result=%+v err=%v", result, err)
		}
	})

	t.Run("publish and list reject malformed JSON", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"ec":`)
		}))
		defer server.Close()
		client := testClient(server.URL)
		if _, err := client.SetGroupNotice(context.Background(), "123", "notice", GroupNoticeOptions{}); err == nil {
			t.Fatal("publish accepted malformed JSON")
		}
		if _, err := client.GetGroupNotice(context.Background(), "123", -1, 20); err == nil {
			t.Fatal("list accepted malformed JSON")
		}
	})

	t.Run("publish and list propagate transport failure", func(t *testing.T) {
		client := groupWebTransportErrorClient(errors.New("socket closed"))
		if _, err := client.SetGroupNotice(context.Background(), "123", "notice", GroupNoticeOptions{}); err == nil || !strings.Contains(err.Error(), "socket closed") {
			t.Fatalf("publish transport err=%v", err)
		}
		if _, err := client.GetGroupNotice(context.Background(), "123", -1, 20); err == nil || !strings.Contains(err.Error(), "socket closed") {
			t.Fatalf("list transport err=%v", err)
		}
	})
}

func TestGroupNoticeDeleteFailureContracts(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "nonzero ec", body: `{"ec":14,"em":"denied"}`},
		{name: "malformed JSON", body: `{"ec":`},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			client := testClient(server.URL)
			if client.DeleteGroupNotice(context.Background(), "123", "FID") {
				t.Fatal("boolean delete reported success")
			}
			if err := client.DeleteGroupNoticeWithError(context.Background(), "123", "FID"); err == nil {
				t.Fatal("error delete discarded the failure")
			}
		})
	}

	t.Run("transport", func(t *testing.T) {
		client := groupWebTransportErrorClient(errors.New("socket closed"))
		if client.DeleteGroupNotice(context.Background(), "123", "FID") {
			t.Fatal("boolean delete reported success")
		}
		if err := client.DeleteGroupNoticeWithError(context.Background(), "123", "FID"); err == nil || !strings.Contains(err.Error(), "socket closed") {
			t.Fatalf("error delete transport err=%v", err)
		}
	})

	t.Run("cancellation remains available on error path", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		client := testClient("http://group-web.invalid")
		if client.DeleteGroupNotice(ctx, "123", "FID") {
			t.Fatal("boolean delete reported success after cancellation")
		}
		if err := client.DeleteGroupNoticeWithError(ctx, "123", "FID"); !errors.Is(err, context.Canceled) {
			t.Fatalf("error delete cancellation err=%v", err)
		}
	})
}

func TestGroupNoticeValidation(t *testing.T) {
	_, err := ResolveGroupNoticeOptions(GroupNoticeOptions{Type: 1, SendToNewMembers: BoolOption(true)})
	if err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("conflict err=%v", err)
	}
	if _, err := GroupNoticeImageURL("a/b"); err == nil {
		t.Fatal("accepted path-like image id")
	}
	if _, err := ParseGroupNoticeImageUploadResponse(`{"ec":14,"em":"denied"}`); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("upload error=%v", err)
	}
}

func TestGroupNoticeUpload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || !strings.HasPrefix(mediaType, "multipart/") {
			t.Fatalf("content type=%q err=%v", mediaType, err)
		}
		reader := multipart.NewReader(r.Body, params["boundary"])
		fields := map[string]string{}
		var image []byte
		for {
			part, err := reader.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			data, _ := io.ReadAll(part)
			if part.FormName() == "pic_up" {
				image = data
			} else {
				fields[part.FormName()] = string(data)
			}
		}
		if string(image) != "image" || fields["source"] != "troopNotice" || fields["bkn"] != CalculateBKN("SK") {
			t.Errorf("multipart fields=%v image=%q", fields, image)
		}
		_, _ = io.WriteString(w, `{"ec":0,"id":"{&quot;id&quot;:&quot;pic-1&quot;,&quot;w&quot;:&quot;640&quot;,&quot;h&quot;:&quot;360&quot;}"}`)
	}))
	defer server.Close()
	image, err := testClient(server.URL).UploadGroupNoticeImage(context.Background(), []byte("image"), "", "")
	if err != nil || image.ID != "pic-1" || image.Width != 640 {
		t.Fatalf("image=%+v err=%v", image, err)
	}
}

func TestGroupAnnouncementsMergeAndError(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = r.ParseForm()
		if calls == 1 {
			_, _ = io.WriteString(w, `{"ec":0,"next_index":0,"feeds":[{"fid":"b","u":2,"pubt":10,"type":1,"pinned":0,"msg":{"text":"B &amp; B"},"settings":{}}],"inst":[{"fid":"a","u":1,"pubt":20,"type":20,"pinned":1,"msg":{"text":"A","pics":[{"id":"pic","w":"1","h":"1"}]},"settings":{"is_show_edit_card":1}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"ec":14,"em":"denied","feeds":"ignored","next_index":"bad"}`)
	}))
	defer server.Close()
	client := testClient(server.URL)
	announcements, err := client.GetGroupAnnouncements(context.Background(), "123")
	if err != nil || len(announcements) != 2 {
		t.Fatalf("announcements=%+v err=%v", announcements, err)
	}
	if announcements[0].AnnouncementID != "a" || !announcements[0].IsPinned || announcements[1].Content != "B & B" {
		t.Fatalf("order/content=%+v", announcements)
	}
	page, err := client.GetGroupNotice(context.Background(), "123", -1, 20)
	if err != nil || page.EC != 14 || page.EM != "denied" || len(page.Feeds) != 0 {
		t.Fatalf("raw list page=%+v err=%v", page, err)
	}
	_, err = client.GetGroupAnnouncements(context.Background(), "123")
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("high-level list error=%v", err)
	}
}

func TestGroupEssenceValidationAndPagination(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			_, _ = io.WriteString(w, `{"retcode":0,"data":{"is_end":false,"msg_list":[]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"retcode":0,"data":{"is_end":true}}`)
	}))
	defer server.Close()
	pages, err := testClient(server.URL).GetGroupEssenceMsgAll(context.Background(), "123")
	if err != nil || len(pages) != 2 || pages[1].Data.MsgList == nil {
		t.Fatalf("pages=%+v err=%v", pages, err)
	}
}

func TestGroupEssenceRejectsFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"retcode":100,"retmsg":"permission denied","data":{"is_end":true,"msg_list":[]}}`)
	}))
	defer server.Close()
	_, err := testClient(server.URL).GetGroupEssenceMsg(context.Background(), "123", 0, 50)
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("essence err=%v", err)
	}
}

func TestGroupSignin(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("g_tk") != CalculateBKN("PSK") {
			t.Errorf("g_tk=%s", r.URL.Query().Get("g_tk"))
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["dayYmd"] != "20260102" || body["groupId"] != "54321" {
			t.Errorf("body=%v", body)
		}
		_, _ = io.WriteString(w, `{"retCode":0,"funcCode":0,"response":{"page":[{"infos":[{"uid":"777","uidGroupNick":"Z","signedTimeStamp":"1700000000","signInRank":3}],"offset":0,"total":1}]}}`)
	}))
	defer server.Close()
	members, err := testClient(server.URL).GetDaySignedList(context.Background(), "54321", "10000", time.Date(2026, 1, 2, 0, 0, 0, 0, time.Local))
	if err != nil || len(members) != 1 || members[0].Rank != 2 || members[0].UserID != 777 {
		t.Fatalf("members=%+v err=%v", members, err)
	}
}

func TestGroupSigninDoesNotInventServiceOrEvenRankRejections(t *testing.T) {
	value, err := decodeJSON([]byte(`{"retCode":17,"funcCode":0,"response":{"ret":{"code":"500","msg":"denied"},"page":[{"infos":[{"uid":"777","uidGroupNick":"Z","signedTimeStamp":"1700000000","signInRank":4}],"offset":0,"total":1}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	members, err := mapDaySignedList(value)
	if err != nil || len(members) != 1 || members[0].UserID != 777 || members[0].Rank != 2.5 {
		t.Fatalf("members=%+v err=%v", members, err)
	}
}

func TestGroupSigninFailureContracts(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "malformed JSON", body: `{"response":`},
		{name: "missing page", body: `{"retCode":17,"response":{}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			if _, err := testClient(server.URL).GetDaySignedList(context.Background(), "123", "10000", time.Time{}); err == nil {
				t.Fatal("accepted invalid sign-in response")
			}
		})
	}

	t.Run("transport", func(t *testing.T) {
		transportErr := errors.New("socket closed")
		client := groupWebTransportErrorClient(transportErr)
		if _, err := client.GetDaySignedList(context.Background(), "123", "10000", time.Time{}); !errors.Is(err, transportErr) {
			t.Fatalf("err=%v", err)
		}
	})
}

func TestGroupHonor(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<script>window.__INITIAL_STATE__={"talkativeList":[{"uin":10001,"name":"Alice","avatar":"a","desc":"d"}]};</script>`)
	}))
	defer server.Close()
	items, err := testClient(server.URL).GetHonorList(context.Background(), "123", 1)
	if err != nil || len(items) != 1 || items[0].Nickname != "Alice" {
		t.Fatalf("honor=%+v err=%v", items, err)
	}
}

func TestGroupHonorFailuresReturnEmpty(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "HTML", body: `<html>login required</html>`},
		{name: "JSON", body: `<script>window.__INITIAL_STATE__={"talkativeList":[};</script>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			items, err := testClient(server.URL).GetHonorList(context.Background(), "123", 1)
			if err != nil || items == nil || len(items) != 0 {
				t.Fatalf("honor items=%+v err=%v", items, err)
			}
		})
	}

	t.Run("transport", func(t *testing.T) {
		client := groupWebTransportErrorClient(errors.New("socket closed"))
		items, err := client.GetHonorList(context.Background(), "123", 1)
		if err != nil || items == nil || len(items) != 0 {
			t.Fatalf("honor items=%+v err=%v", items, err)
		}
	})

	t.Run("cancellation remains observable", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		items, err := testClient("http://group-web.invalid").GetHonorList(ctx, "123", 1)
		if !errors.Is(err, context.Canceled) || items == nil || len(items) != 0 {
			t.Fatalf("honor items=%+v err=%v", items, err)
		}
	})
}

func TestFriendDressFixture(t *testing.T) {
	document, err := os.ReadFile("testdata/friend-dress-sample.html")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "targetUin=10000") || !strings.Contains(r.URL.RawQuery, "&traceDetail=base64-") {
			t.Errorf("query=%s", r.URL.RawQuery)
		}
		if !strings.Contains(r.UserAgent(), "QQ/") {
			t.Errorf("UA=%s", r.UserAgent())
		}
		_, _ = w.Write(document)
	}))
	defer server.Close()
	dress, err := testClient(server.URL).GetFriendDress(context.Background(), "10000")
	if err != nil {
		t.Fatal(err)
	}
	if !dress.IsSVIP || len(dress.Items) != 5 || dress.Items[0].AppID != 15 || dress.Items[2].VideoURL != "https://tianquan.gtimg.cn/funcall/funCall/2730/media.mp4" {
		t.Fatalf("dress=%+v", dress)
	}
}

func TestFriendDressErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<script>window.__INITIAL_ASYNCDATA__={"targetUin":"20000","rawUsingList":[]};(function(){})()</script>`)
	}))
	defer server.Close()
	_, err := testClient(server.URL).GetFriendDress(context.Background(), "10000")
	var dressErr *FriendDressError
	if !errors.As(err, &dressErr) || dressErr.Kind != FriendDressUINMismatch {
		t.Fatalf("err=%T %v", err, err)
	}
}
