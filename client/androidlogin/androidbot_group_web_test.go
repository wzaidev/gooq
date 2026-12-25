package androidlogin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/message"
	"github.com/wzaidev/gooq/retry"
	"github.com/wzaidev/gooq/ticket"
	"github.com/wzaidev/gooq/web"
)

type androidRoundTripFunc func(*http.Request) (*http.Response, error)

func (f androidRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func newAndroidWebTestBot(t *testing.T, h *loginHarness, server *httptest.Server, domains *[]string) *AndroidBot {
	t.Helper()
	ticketHTTP := &http.Client{Transport: androidRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusForbidden, Status: "403 Forbidden", Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader("")), Request: request,
		}, nil
	})}
	manager, err := ticket.NewManager(ticket.ManagerConfig{
		UIN: func() int64 { return h.client.Session.UIN },
		ClientKey: func(context.Context) (string, error) {
			return "client-key", nil
		},
		PSKey: func(_ context.Context, domain string) (string, error) {
			*domains = append(*domains, domain)
			return "PSK", nil
		},
		HTTPClient: ticketHTTP,
		Retry:      retry.Policy{MaxAttempts: 1, Multiplier: 1},
		SKeyFallback: func(context.Context) (string, error) {
			return "SK", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.client.Tickets = manager
	return newAndroidBot(h.client, nil, AndroidBotOptions{
		WebHTTPClient: server.Client(),
		WebEndpoints:  web.Endpoints{QunWeb: server.URL, Qun: server.URL},
	})
}

func requireAndroidWebCookies(t *testing.T, request *http.Request) {
	t.Helper()
	cookie := request.Header.Get("Cookie")
	for _, expected := range []string{"p_skey=PSK", "skey=SK", "p_uin=o16909060", "uin=16909060"} {
		if !strings.Contains(cookie, expected) {
			t.Errorf("Cookie %q does not contain %q", cookie, expected)
		}
	}
}

func TestAndroidBotGroupAnnouncementWebOperations(t *testing.T) {
	var publishForm, deleteForm url.Values
	var uploadFilename, uploadContentType, deleteMethod string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requireAndroidWebCookies(t, r)
		switch r.URL.Path {
		case "/cgi-bin/announce/list_announce":
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.PostForm.Get("qid") != "20001" || r.PostForm.Get("bkn") != "" || r.URL.Query().Get("bkn") != web.CalculateBKN("SK") {
				t.Errorf("list query=%v form=%v", r.URL.Query(), r.PostForm)
			}
			_, _ = io.WriteString(w, `{"ec":0,"next_index":0,"feeds":[{"fid":"notice-1","u":10002,"pubt":20,"type":1,"pinned":1,"msg":{"text":"A &amp; B"},"settings":{"is_show_edit_card":1}}],"inst":[]}`)
		case "/cgi-bin/announce/upload_img":
			if err := r.ParseMultipartForm(1024); err != nil {
				t.Error(err)
				return
			}
			file, header, err := r.FormFile("pic_up")
			if err != nil {
				t.Error(err)
				return
			}
			data, err := io.ReadAll(file)
			_ = file.Close()
			if err != nil || string(data) != "announcement-image" {
				t.Errorf("image = %q, %v", data, err)
			}
			uploadFilename = header.Filename
			uploadContentType = header.Header.Get("Content-Type")
			_, _ = io.WriteString(w, `{"ec":0,"id":"{&quot;id&quot;:&quot;server-picture&quot;,&quot;w&quot;:&quot;640&quot;,&quot;h&quot;:&quot;360&quot;}"}`)
		case "/cgi-bin/announce/add_qun_notice":
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			publishForm = r.PostForm
			if r.PostForm.Get("text") == "service-error" {
				_, _ = io.WriteString(w, `{"ec":14,"em":"permission denied"}`)
				return
			}
			_, _ = io.WriteString(w, `{"ec":0,"new_fid":"new-notice-id"}`)
		case "/cgi-bin/announce/del_feed":
			deleteMethod = r.Method
			deleteForm = r.URL.Query()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	h := newLoginHarness(t)
	var domains []string
	bot := newAndroidWebTestBot(t, h, server, &domains)

	announcements, err := bot.GetGroupAnnouncements(context.Background(), 20001)
	if err != nil || len(announcements) != 1 || announcements[0].Content != "A & B" || !announcements[0].IsPinned {
		t.Fatalf("announcements = %#v, %v", announcements, err)
	}
	format := message.ImageFormatPNG
	noticeID, err := bot.SendGroupAnnouncement(
		context.Background(), 20001, "new announcement", message.NewBytesMediaSource([]byte("announcement-image")), &format,
		false, true, true, true,
	)
	if err != nil || noticeID != "new-notice-id" {
		t.Fatalf("noticeID = %q, %v", noticeID, err)
	}
	if uploadFilename != "group-announcement.png" || uploadContentType != "image/png" {
		t.Fatalf("upload filename=%q contentType=%q", uploadFilename, uploadContentType)
	}
	if publishForm.Get("pic") != "server-picture" || publishForm.Get("imgWidth") != "640" || publishForm.Get("imgHeight") != "360" ||
		publishForm.Get("pinned") != "1" || publishForm.Get("text") != "new announcement" {
		t.Fatalf("publish form = %v", publishForm)
	}
	failedID, err := bot.SendGroupAnnouncement(context.Background(), 20001, "service-error", nil, nil, false, true, true, false)
	if err == nil || failedID != "" || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("service-error noticeID = %q, %v", failedID, err)
	}
	if err := bot.DeleteGroupAnnouncement(context.Background(), 20001, noticeID); err != nil {
		t.Fatal(err)
	}
	if deleteMethod != http.MethodGet || deleteForm.Get("fid") != noticeID || deleteForm.Get("qid") != "20001" ||
		deleteForm.Get("ft") != "23" || deleteForm.Get("op") != "1" || deleteForm.Get("bkn") != web.CalculateBKN("SK") {
		t.Fatalf("delete method=%s query=%v", deleteMethod, deleteForm)
	}
	if len(domains) == 0 || domains[0] != "qun.qq.com" {
		t.Fatalf("ticket cookie domains = %v", domains)
	}
}

func TestAndroidBotGroupEssenceWebListing(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requireAndroidWebCookies(t, r)
		if r.URL.Path != "/cgi-bin/group_digest/digest_list" {
			http.NotFound(w, r)
			return
		}
		query := r.URL.Query()
		if query.Get("group_code") != "20001" || query.Get("page_start") != "2" || query.Get("page_limit") != "3" ||
			query.Get("bkn") != web.CalculateBKN("SK") || query.Get("random") != "7800" || query.Get("X-CROSS-ORIGIN") != "fetch" {
			t.Errorf("essence query = %v", query)
		}
		_, _ = io.WriteString(w, `{"retcode":0,"data":{"is_end":true,"msg_list":[{"msg_seq":44,"msg_random":55,"sender_uin":"10002","sender_nick":"Member","sender_time":1234,"add_digest_uin":"10003","add_digest_nick":"Admin","add_digest_time":1235,"msg_content":[{"msg_type":1,"text":"text"},{"msg_type":2,"face_index":7},{"msg_type":3,"image_url":"`+server.URL+`/image"},{"msg_type":4,"file_thumbnail_url":"`+server.URL+`/video"},{"msg_type":99,"text":"ignored"}]},{"msg_seq":45,"sender_uin":"10004","msg_content":[{"msg_type":99}]},null]}}`)
	}))
	defer server.Close()
	h := newLoginHarness(t)
	var domains []string
	bot := newAndroidWebTestBot(t, h, server, &domains)
	result, err := bot.GetGroupEssenceMessages(context.Background(), 20001, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsEnd || len(result.Messages) != 1 {
		t.Fatalf("essence result = %#v", result)
	}
	essence := result.Messages[0]
	if essence.GroupUIN != 20001 || essence.MessageSeq != 44 || essence.MessageTime != 1234 || essence.SenderUIN != 10002 ||
		essence.SenderName != "Member" || essence.OperatorUIN != 10003 || essence.OperatorName != "Admin" || essence.OperationTime != 1235 {
		t.Fatalf("essence metadata = %#v", essence)
	}
	if len(essence.Segments) != 4 {
		t.Fatalf("essence segments = %#v", essence.Segments)
	}
	if text, ok := essence.Segments[0].(message.EssenceText); !ok || text.Text != "text" {
		t.Fatalf("text segment = %#v", essence.Segments[0])
	}
	if face, ok := essence.Segments[1].(message.EssenceFace); !ok || face.FaceID != 7 {
		t.Fatalf("face segment = %#v", essence.Segments[1])
	}
	if image, ok := essence.Segments[2].(message.EssenceImage); !ok || image.ImageURL != server.URL+"/image" {
		t.Fatalf("image segment = %#v", essence.Segments[2])
	}
	if video, ok := essence.Segments[3].(message.EssenceVideo); !ok || video.ThumbnailURL != server.URL+"/video" {
		t.Fatalf("video segment = %#v", essence.Segments[3])
	}
}
