package web

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGroupAlbumList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("qunId") != "123" || r.URL.Query().Get("g_tk") != CalculateBKN("PSK") {
			t.Errorf("query=%v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"data":{"album":[{"id":"a","name":"Album","picNum":2,"createTime":1700000000}],"unknown":"keep"}}`)
	}))
	defer server.Close()
	result, err := testClient(server.URL).GetGroupAlbumList(context.Background(), "123", "10000")
	if err != nil || len(result.Albums) != 1 || result.Albums[0].PicNum != 2 || result.Raw["unknown"] != "keep" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestGroupAlbumRejectsWrongMedia(t *testing.T) {
	client := testClient("http://127.0.0.1:1")
	if err := client.UploadGroupAlbumImage(context.Background(), "1", "a", "A", "v.mp4", "10000", []byte("\x00\x00\x00\x18ftypmp42")); err == nil {
		t.Fatal("accepted video as image")
	}
	_, err := client.UploadGroupAlbumVideo(context.Background(), "1", "a", "A", "10000", GroupAlbumVideo{Data: []byte{0xff, 0xd8}, Cover: []byte("cover")})
	if err == nil {
		t.Fatal("accepted image as video")
	}
}

func TestGroupAlbumImageUpload(t *testing.T) {
	sessions, slices := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "FileBatchControl") {
			sessions++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			request := body["control_req"].([]any)[0].(map[string]any)
			if request["appid"] != "qun" || request["check_type"] != float64(0) || r.URL.Query().Get("g_tk") != CalculateBKN("SK") {
				t.Errorf("request=%v gtk=%s", request, r.URL.Query().Get("g_tk"))
			}
			_, _ = io.WriteString(w, `{"ret":0,"msg":"","data":{"session":"image-session"}}`)
			return
		}
		if strings.Contains(r.URL.Path, "FileUpload") {
			slices++
			if err := r.ParseMultipartForm(1024); err != nil {
				t.Errorf("multipart: %v", err)
			}
			if r.FormValue("session") != "image-session" || r.FormValue("slice_size") != "16384" {
				t.Errorf("form=%v", r.Form)
			}
			_, _ = io.WriteString(w, `{"ret":0,"msg":"","data":{"biz":{}}}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	jpeg := []byte{0xff, 0xd8, 0xff, 0xd9}
	if err := testClient(server.URL).UploadGroupAlbumImage(context.Background(), "123", "a", "Album", "image.jpg", "10000", jpeg); err != nil || sessions != 1 || slices != 1 {
		t.Fatalf("sessions=%d slices=%d err=%v", sessions, slices, err)
	}
}

func TestGroupAlbumVideoUpload(t *testing.T) {
	video, _ := base64.StdEncoding.DecodeString("AAAAGGZ0eXBtcDQyAAAAAG1wNDJpc29t")
	cover := []byte("album-cover")
	videoHash := sha1.Sum(video)
	coverHash := md5.Sum(cover)
	var sessions []map[string]any
	slices := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "FileBatchControl") {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			request := body["control_req"].([]any)[0].(map[string]any)
			sessions = append(sessions, request)
			if request["appid"] == "video_qun" {
				if !strings.Contains(r.URL.Path, hex.EncodeToString(videoHash[:])) {
					t.Errorf("video checksum path=%s", r.URL.Path)
				}
				_, _ = io.WriteString(w, `{"ret":0,"data":{"session":"video-session","slice_size":16384}}`)
				return
			}
			if !strings.Contains(r.URL.Path, hex.EncodeToString(coverHash[:])) {
				t.Errorf("cover checksum path=%s", r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"ret":0,"data":{"session":"cover-session","slice_size":16384}}`)
			return
		}
		if strings.Contains(r.URL.Path, "FileUpload") {
			slices++
			if strings.Contains(r.URL.Path, "FileUploadVideo") {
				_, _ = io.WriteString(w, `{"ret":0,"data":{"biz":{"sVid":"VID123"}}}`)
				return
			}
			_, _ = io.WriteString(w, `{"ret":0,"data":{"biz":{"sPhotoID":"PID","sBURL":"https://example/v.jpg"}}}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	result, err := testClient(server.URL).UploadGroupAlbumVideo(context.Background(), "123", "a", "Album", "10000", GroupAlbumVideo{Data: video, Filename: "video.mp4", Duration: 6.077, Cover: cover})
	if err != nil || result.ID != "VID123" || len(sessions) != 2 || slices != 2 {
		t.Fatalf("result=%+v sessions=%d slices=%d err=%v", result, len(sessions), slices, err)
	}
	videoBiz := sessions[0]["biz_req"].(map[string]any)
	if videoBiz["iPlayTime"] != 6077.0 || videoBiz["iUploadType"] != float64(3) {
		t.Errorf("video biz=%v", videoBiz)
	}
	coverBiz := sessions[1]["biz_req"].(map[string]any)
	extend := coverBiz["stExtendInfo"].(map[string]any)["mapParams"].(map[string]any)
	if extend["vid"] != "VID123" || coverBiz["iUploadType"] != float64(2) {
		t.Errorf("cover biz=%v", coverBiz)
	}
}

func TestGroupAlbumVideoRequiresID(t *testing.T) {
	video, _ := base64.StdEncoding.DecodeString("AAAAGGZ0eXBtcDQyAAAAAG1wNDJpc29t")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "FileBatchControl") {
			_, _ = io.WriteString(w, `{"ret":0,"data":{"session":"video-session","slice_size":16384}}`)
			return
		}
		_, _ = io.WriteString(w, `{"ret":0,"data":{"biz":{}}}`)
	}))
	defer server.Close()
	_, err := testClient(server.URL).UploadGroupAlbumVideo(context.Background(), "123", "a", "Album", "10000", GroupAlbumVideo{Data: video, Duration: 6, Cover: []byte("cover")})
	if err == nil || !strings.Contains(err.Error(), "视频上传未返回视频 id") {
		t.Fatalf("err=%v", err)
	}
}
