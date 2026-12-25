package client

import (
	"context"
	"errors"
	"reflect"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	qzoneservice "github.com/wzaidev/gooq/protocol/service/qzone"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func groupAlbumQWebResponse(t *testing.T, retCode int64, errMsg string, innerSchema *wire.Schema, inner wire.Message) []byte {
	t.Helper()
	busiBuff, err := wire.Marshal(innerSchema, inner)
	if err != nil {
		t.Fatal(err)
	}
	response := wire.Message{"busiBuff": busiBuff}
	if retCode != 0 {
		response["retCode"] = retCode
	}
	if errMsg != "" {
		response["errMsg"] = []byte(errMsg)
	}
	payload, err := wire.Marshal(schemas.QzoneQWebRspSchema, response)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func TestPCGroupAlbumReadOnlyWrappers(t *testing.T) {
	sender := &contactSender{responses: []system.SsoResponse{
		{Response: groupAlbumQWebResponse(t, 0, "", schemas.QzoneQunGetMainPageRspSchema, wire.Message{
			"albumCount": int32(1), "mediaCount": int32(2),
		})},
		{Response: groupAlbumQWebResponse(t, 0, "", schemas.QzoneQunGetAlbumListRspSchema, wire.Message{
			"albumList":  []wire.Message{{"albumId": "a1", "name": "Album"}},
			"attachInfo": "same-cursor", "hasMore": int64(1),
			"right": wire.Message{"rights": []int32{3}, "normalUpload": int64(1)},
		})},
		{Response: groupAlbumQWebResponse(t, 0, "", schemas.QzoneQunGetMediaListRspSchema, wire.Message{
			"mediaList":      []wire.Message{{"type": int32(0)}},
			"prevAttachInfo": "same-cursor", "prevHasMore": int64(1),
			"nextAttachInfo": "other-cursor", "nextHasMore": int64(1),
			"totalCount": int32(1),
		})},
		{Response: groupAlbumQWebResponse(t, 0, "", schemas.QzoneQunGetAllAlbumListRspSchema, wire.Message{
			"qunList":    []wire.Message{{"qunId": "123", "qunName": "Group"}},
			"attachInfo": "same-cursor", "hasMore": int64(1),
		})},
		{Response: groupAlbumQWebResponse(t, 0, "", schemas.QzoneQunGetRightRspSchema, wire.Message{
			"right": wire.Message{"rights": []int32{1, 3}, "normalUpload": int64(1)},
		})},
		{Response: groupAlbumQWebResponse(t, 0, "", schemas.QzoneQunGetAlbumInfoRspSchema, wire.Message{
			"albumInfo": wire.Message{"albumId": "album-info", "name": "Info"},
		})},
	}}
	client := newContactTestClient(t, sender)
	main, err := client.FetchGroupAlbumMainPage(context.Background(), 123)
	if err != nil || main.AlbumCount != 1 || main.MediaCount != 2 {
		t.Fatalf("main = %+v, err = %v", main, err)
	}
	page, err := client.FetchGroupAlbums(context.Background(), 123, "same-cursor")
	if err != nil || len(page.Albums) != 1 || page.Albums[0].AlbumID != "a1" ||
		page.NextAttachInfo != nil || page.Rights == nil || !page.Rights.NormalUpload ||
		!reflect.DeepEqual(page.Rights.Rights, []qzoneservice.GroupAlbumRight{qzoneservice.GroupAlbumRightUploadMedia}) {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	mediaPage, err := client.FetchGroupAlbumMediaList(context.Background(), 123, "album-info", "same-cursor", 0, "")
	if err != nil || len(mediaPage.Medias) != 1 || mediaPage.PrevAttachInfo != nil ||
		mediaPage.NextAttachInfo == nil || *mediaPage.NextAttachInfo != "other-cursor" || mediaPage.TotalCount != 1 {
		t.Fatalf("mediaPage = %+v, err = %v", mediaPage, err)
	}
	allPage, err := client.FetchAllGroupAlbums(context.Background(), "same-cursor")
	if err != nil || len(allPage.Groups) != 1 || allPage.Groups[0].GroupUIN != 123 || allPage.NextAttachInfo != nil {
		t.Fatalf("allPage = %+v, err = %v", allPage, err)
	}
	rights, err := client.FetchGroupAlbumRights(context.Background(), 123)
	if err != nil || !rights.NormalUpload || !reflect.DeepEqual(rights.Rights, []qzoneservice.GroupAlbumRight{
		qzoneservice.GroupAlbumRightAddAlbum, qzoneservice.GroupAlbumRightUploadMedia,
	}) {
		t.Fatalf("rights = %+v, err = %v", rights, err)
	}
	album, err := client.FetchGroupAlbumInfo(context.Background(), 123, "album-info")
	if err != nil || album == nil || album.AlbumID != "album-info" || album.Name != "Info" {
		t.Fatalf("album = %+v, err = %v", album, err)
	}

	wantCommands := []string{
		"QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetMainPage",
		"QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetAlbumList",
		"QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetMediaList",
		"QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetAllAlbumList",
		"QunAlbum.trpc.qzone.webapp_qun_feeds.FeedsReader.GetQunRight",
		"QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetAlbumInfo",
	}
	if len(sender.requests) != len(wantCommands) {
		t.Fatalf("requests = %d, want %d", len(sender.requests), len(wantCommands))
	}
	for index, request := range sender.requests {
		if request.Command != wantCommands[index] || request.SsoReservedMsgType != 0 ||
			request.RequestType != service.DefaultMetadata().RequestType ||
			request.EncryptType != service.DefaultMetadata().EncryptType {
			t.Errorf("request[%d] = %+v", index, request)
		}
		webRequest, err := wire.Unmarshal(schemas.QzoneQWebReqSchema, request.Payload)
		if err != nil {
			t.Fatal(err)
		}
		entries, ok := webRequest["extInfo"].([]wire.Message)
		if !ok || len(entries) != 1 || entries[0]["key"] != "fc-appid" || entries[0]["value"] != "100" {
			t.Errorf("request[%d] extInfo = %#v", index, webRequest["extInfo"])
		}
		if index == 2 {
			inner, err := wire.Unmarshal(schemas.QzoneQunGetMediaListReqSchema, webRequest["busiBuff"].([]byte))
			if err != nil {
				t.Fatal(err)
			}
			wantInner := wire.Message{
				"qunId": "123", "albumId": "album-info", "batchId": int64(0), "lloc": "",
				"attachInfo": "same-cursor", "downloadStatus": int32(0), "needDownloadedMask": false,
			}
			if !reflect.DeepEqual(inner, wantInner) {
				t.Errorf("media inner = %#v, want %#v", inner, wantInner)
			}
		}
	}
}

func TestPCGroupAlbumServiceError(t *testing.T) {
	sender := &contactSender{responses: []system.SsoResponse{{
		Response: groupAlbumQWebResponse(t, 42, "denied", schemas.QzoneQunGetMainPageRspSchema, wire.Message{}),
	}}}
	client := newContactTestClient(t, sender)
	_, err := client.FetchGroupAlbumMainPage(context.Background(), 123)
	var internal *service.ServiceInternalException
	if !errors.As(err, &internal) || internal.ServiceName != "FetchGroupAlbumMainPage" ||
		internal.RetCode != 42 || internal.RetMsg != "denied" {
		t.Fatalf("err = %#v", err)
	}
	// The QWeb error must be surfaced without parsing the garbage business body.
	sender.responses = []system.SsoResponse{{Response: groupAlbumQWebResponse(t, 0, "", schemas.QzoneQunGetAlbumListRspSchema, wire.Message{})}}
	page, err := client.FetchGroupAlbums(context.Background(), 123, "cursor")
	if err != nil || page.NextAttachInfo != nil || page.Albums == nil || len(page.Albums) != 0 {
		t.Fatalf("empty page = %+v, err = %v", page, err)
	}
}
