package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func groupNoticeProfileClient(t *testing.T, profile ProtocolProfile, body string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	client := testClient(server.URL)
	client.profile = profile
	return client
}

func TestAcidifyUnescapeHTTPExactEntities(t *testing.T) {
	input := "&nbsp;&lt;&gt;&amp;&quot;&apos;&#160;&#x41;&#X42;&copy;&COPY;&amp;copy;&amp;#65;"
	want := "\u00a0<>&\"'\u00a0AB&copy;&COPY;&copy;&#65;"
	if got := unescapeHttp(input); got != want {
		t.Fatalf("unescapeHttp(%q) = %q, want %q", input, got, want)
	}
	for _, unchanged := range []string{"&;", "&#;", "&#x;", "&#xGG;", "&#999999999999;", "&without-semicolon"} {
		if got := unescapeHttp(unchanged); got != unchanged {
			t.Errorf("unescapeHttp(%q) = %q, want unchanged input", unchanged, got)
		}
	}
}

func TestAcidifyGroupAnnounceDefaults(t *testing.T) {
	client := groupNoticeProfileClient(t, ProtocolAcidify, `{"feeds":[{}]}`)
	page, err := client.GetGroupNotice(context.Background(), "123", -1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if page.EC != 0 || page.EM != "" || page.NextIndex != 0 || len(page.Feeds) != 1 || page.NewMember == nil || len(page.NewMember) != 0 {
		t.Fatalf("defaulted response = %#v", page)
	}
	feed := page.Feeds[0]
	if feed.FID != "" || feed.Text != "" || feed.UIN != 0 || feed.Time != 0 || feed.Type != 0 || feed.Pinned != 0 {
		t.Fatalf("defaulted feed = %#v", feed)
	}
	if feed.Settings == nil || len(feed.Settings) != 0 || feed.Pics == nil || len(feed.Pics) != 0 {
		t.Fatalf("defaulted feed collections = settings %#v, pics %#v", feed.Settings, feed.Pics)
	}
	announcements, err := client.GetGroupAnnouncements(context.Background(), "123")
	if err != nil || len(announcements) != 1 || announcements[0].GroupUIN != 123 || announcements[0].Content != "" {
		t.Fatalf("defaulted high-level announcements = %#v, err = %v", announcements, err)
	}

	publish := groupNoticeProfileClient(t, ProtocolAcidify, `{"new_fid":"default-ec"}`)
	result, err := publish.SetGroupNotice(context.Background(), "123", "notice", GroupNoticeOptions{})
	if err != nil || result.EC != 0 || result.NewFID != "default-ec" {
		t.Fatalf("publish result = %#v, err = %v", result, err)
	}
}

func TestSnowLumaGroupNoticeRequiredFieldsRemainStrict(t *testing.T) {
	for _, test := range []struct {
		name    string
		body    string
		wantErr string
	}{
		{name: "response ec", body: `{}`, wantErr: "missing ec"},
		{name: "feed fid", body: `{"ec":0,"feeds":[{}]}`, wantErr: "missing fid"},
		{name: "feed message", body: `{"ec":0,"feeds":[{"fid":"f"}]}`, wantErr: "missing msg"},
		{name: "message text", body: `{"ec":0,"feeds":[{"fid":"f","msg":{}}]}`, wantErr: "missing text"},
		{name: "feed settings", body: `{"ec":0,"feeds":[{"fid":"f","msg":{"text":"text"}}]}`, wantErr: "missing settings"},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := groupNoticeProfileClient(t, ProtocolSnowLuma, test.body)
			_, err := client.GetGroupNotice(context.Background(), "123", -1, 20)
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("err = %v, want substring %q", err, test.wantErr)
			}
		})
	}

	publish := groupNoticeProfileClient(t, ProtocolSnowLuma, `{"new_fid":"missing-ec"}`)
	if _, err := publish.SetGroupNotice(context.Background(), "123", "notice", GroupNoticeOptions{}); err == nil || !strings.Contains(err.Error(), "missing ec") {
		t.Fatalf("publish missing-ec err = %v", err)
	}
}

func TestGroupAnnouncementEscapeProfilesAndNumericGroupUIN(t *testing.T) {
	const body = `{"ec":0,"feeds":[{"fid":"f","msg":{"text":"&nbsp;&lt;&gt;&amp;&quot;&apos;&copy;&#160;&#x41;&#X42;"},"settings":{}}],"inst":[]}`
	for _, test := range []struct {
		name    string
		profile ProtocolProfile
		want    string
	}{
		{name: "Acidify uses only its HTTP entities", profile: ProtocolAcidify, want: "\u00a0<>&\"'&copy;\u00a0AB"},
		{name: "SnowLuma retains its compatibility normalization", profile: ProtocolSnowLuma, want: "\u00a0<>&\"'©\u00a0AB"},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := groupNoticeProfileClient(t, test.profile, body)
			announcements, err := client.GetGroupAnnouncements(context.Background(), "123")
			if err != nil || len(announcements) != 1 {
				t.Fatalf("announcements = %#v, err = %v", announcements, err)
			}
			var groupUIN int64 = announcements[0].GroupUIN
			if groupUIN != 123 || announcements[0].Content != test.want {
				t.Fatalf("announcement = %#v, want group 123 and content %q", announcements[0], test.want)
			}
		})
	}
}

func TestGroupNoticeImageUploadEscapeProfiles(t *testing.T) {
	for _, test := range []struct {
		name       string
		profile    ProtocolProfile
		body       string
		wantID     string
		wantWidth  int64
		wantHeight int64
	}{
		{
			name:    "Acidify unescapes named and numeric references",
			profile: ProtocolAcidify,
			body:    `{"ec":0,"id":"{&quot;id&quot;:&quot;pic&amp;&#45;&copy;&quot;,&quot;w&quot;:&quot;54&#48;&quot;,&quot;h&quot;:&quot;&#x33;6&#x30;&quot;}"}`,
			wantID:  "pic&-&copy;", wantWidth: 540, wantHeight: 360,
		},
		{
			name:    "SnowLuma replaces only quotes",
			profile: ProtocolSnowLuma,
			body:    `{"ec":0,"id":"{&quot;id&quot;:&quot;pic&amp;&copy;&quot;,&quot;w&quot;:&quot;640&quot;,&quot;h&quot;:&quot;360&quot;}"}`,
			wantID:  `pic&amp;&copy;`, wantWidth: 640, wantHeight: 360,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := groupNoticeProfileClient(t, test.profile, test.body)
			image, err := client.UploadGroupNoticeImage(context.Background(), []byte("image"), "", "")
			if err != nil || image.ID != test.wantID || image.Width != test.wantWidth || image.Height != test.wantHeight {
				t.Fatalf("image = %#v, err = %v", image, err)
			}
		})
	}
}
