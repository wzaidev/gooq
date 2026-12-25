package qzone

import (
	"errors"
	"reflect"
	"regexp"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

var qzoneTestUUIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func qzoneTestQWebResponse(t *testing.T, retCode int64, errMsg, busiBuff []byte) []byte {
	t.Helper()
	message := wire.Message{"busiBuff": busiBuff}
	if retCode != 0 {
		message["retCode"] = retCode
	}
	if len(errMsg) != 0 {
		message["errMsg"] = errMsg
	}
	payload, err := wire.Marshal(schemas.QzoneQWebRspSchema, message)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func qzoneTestQWebRequest(t *testing.T, payload []byte) (wire.Message, []byte) {
	t.Helper()
	request, err := wire.Unmarshal(schemas.QzoneQWebReqSchema, payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(request) != 5 {
		t.Fatalf("QWebReq fields = %#v", request)
	}
	seq, ok := request["seq"].(int64)
	if !ok || seq < 1 || seq > 2147483646 {
		t.Errorf("seq = %#v", request["seq"])
	}
	if request["qua"] != qzoneQWebQUA {
		t.Errorf("qua = %#v", request["qua"])
	}
	traceID, ok := request["traceId"].(string)
	if !ok || !qzoneTestUUIDPattern.MatchString(traceID) {
		t.Errorf("traceId = %#v", request["traceId"])
	}
	entries, ok := request["extInfo"].([]wire.Message)
	if !ok || len(entries) != 1 || entries[0]["key"] != "fc-appid" || entries[0]["value"] != "100" {
		t.Errorf("extInfo = %#v", request["extInfo"])
	}
	busiBuff, ok := request["busiBuff"].([]byte)
	if !ok {
		t.Fatalf("busiBuff = %#v", request["busiBuff"])
	}
	return request, busiBuff
}

func TestQzoneQWebRequestEnvelopeAndInnerPresence(t *testing.T) {
	tests := []struct {
		name   string
		build  func() ([]byte, error)
		schema *wire.Schema
		want   wire.Message
	}{
		{
			name: "main page", build: func() ([]byte, error) {
				return FetchGroupAlbumMainPage.Build(FetchGroupAlbumMainPageParams{GroupUIN: 12345})
			},
			schema: schemas.QzoneQunGetMainPageReqSchema,
			want:   wire.Message{"qunId": "12345"},
		},
		{
			name: "album list", build: func() ([]byte, error) {
				return FetchGroupAlbumList.Build(FetchGroupAlbumListParams{GroupUIN: 12345})
			},
			schema: schemas.QzoneQunGetAlbumListReqSchema,
			want:   wire.Message{"qunId": "12345", "attachInfo": ""},
		},
		{
			name: "album info", build: func() ([]byte, error) {
				return FetchGroupAlbumInfo.Build(FetchGroupAlbumInfoParams{GroupUIN: 12345, AlbumID: "alb"})
			},
			schema: schemas.QzoneQunGetAlbumInfoReqSchema,
			want:   wire.Message{"qunId": "12345", "albumId": "alb"},
		},
		{
			name: "media list zero fields", build: func() ([]byte, error) {
				return FetchGroupAlbumMediaList.Build(FetchGroupAlbumMediaListParams{GroupUIN: 12345, AlbumID: "alb"})
			},
			schema: schemas.QzoneQunGetMediaListReqSchema,
			want: wire.Message{
				"qunId": "12345", "albumId": "alb", "batchId": int64(0), "lloc": "",
				"attachInfo": "", "downloadStatus": int32(0), "needDownloadedMask": false,
			},
		},
		{
			name: "all album list", build: func() ([]byte, error) {
				return FetchAllGroupAlbumList.Build(FetchAllGroupAlbumListParams{})
			},
			schema: schemas.QzoneQunGetAllAlbumListReqSchema,
			want:   wire.Message{"attachInfo": ""},
		},
		{
			name: "rights", build: func() ([]byte, error) {
				return FetchGroupAlbumRights.Build(FetchGroupAlbumRightsParams{GroupUIN: 12345})
			},
			schema: schemas.QzoneQunGetRightReqSchema,
			want:   wire.Message{"qunId": "12345"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			payload, err := test.build()
			if err != nil {
				t.Fatal(err)
			}
			_, busiBuff := qzoneTestQWebRequest(t, payload)
			inner, err := wire.Unmarshal(test.schema, busiBuff)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(inner, test.want) {
				t.Fatalf("inner = %#v, want %#v", inner, test.want)
			}
		})
	}
	// Non-empty attachInfo and media cursor fields are also preserved.
	payload, err := FetchGroupAlbumMediaList.Build(FetchGroupAlbumMediaListParams{
		GroupUIN: 7, AlbumID: "a", BatchID: 8, Lloc: "loc", AttachInfo: "cursor",
		DownloadStatus: 2, NeedDownloadedMask: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, busiBuff := qzoneTestQWebRequest(t, payload)
	inner, err := wire.Unmarshal(schemas.QzoneQunGetMediaListReqSchema, busiBuff)
	if err != nil {
		t.Fatal(err)
	}
	want := wire.Message{
		"qunId": "7", "albumId": "a", "batchId": int64(8), "lloc": "loc",
		"attachInfo": "cursor", "downloadStatus": int32(2), "needDownloadedMask": true,
	}
	if !reflect.DeepEqual(inner, want) {
		t.Fatalf("media cursor inner = %#v", inner)
	}
}

func TestQzoneGroupAlbumServiceMetadata(t *testing.T) {
	for _, test := range []struct {
		name string
		svc  interface {
			Command() string
			Metadata() service.Metadata
		}
		command string
	}{
		{"main", FetchGroupAlbumMainPage, "QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetMainPage"},
		{"albums", FetchGroupAlbumList, "QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetAlbumList"},
		{"info", FetchGroupAlbumInfo, "QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetAlbumInfo"},
		{"media", FetchGroupAlbumMediaList, "QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetMediaList"},
		{"all", FetchAllGroupAlbumList, "QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetAllAlbumList"},
		{"rights", FetchGroupAlbumRights, "QunAlbum.trpc.qzone.webapp_qun_feeds.FeedsReader.GetQunRight"},
	} {
		if test.svc.Command() != test.command {
			t.Errorf("%s command = %q", test.name, test.svc.Command())
		}
		metadata := test.svc.Metadata()
		if metadata.SsoReservedMsgType != 0 || metadata.RequestType != service.DefaultMetadata().RequestType ||
			metadata.EncryptType != service.DefaultMetadata().EncryptType {
			t.Errorf("%s metadata = %+v", test.name, metadata)
		}
	}
}

func TestQzoneGroupAlbumMainPageAndInfoParsing(t *testing.T) {
	mainPayload, err := wire.Marshal(schemas.QzoneQunGetMainPageRspSchema, wire.Message{
		"albumCount": int32(5), "mediaCount": int32(6),
	})
	if err != nil {
		t.Fatal(err)
	}
	main, err := FetchGroupAlbumMainPage.Parse(qzoneTestQWebResponse(t, 0, nil, mainPayload))
	if err != nil || main.AlbumCount != 5 || main.MediaCount != 6 {
		t.Fatalf("main = %+v, err = %v", main, err)
	}

	infoPayload, err := wire.Marshal(schemas.QzoneQunGetAlbumInfoRspSchema, wire.Message{
		"albumInfo": wire.Message{"albumId": "album-1", "name": "Album", "owner": "10001"},
	})
	if err != nil {
		t.Fatal(err)
	}
	album, err := FetchGroupAlbumInfo.Parse(qzoneTestQWebResponse(t, 0, nil, infoPayload))
	if err != nil || album == nil || album.AlbumID != "album-1" || album.Name != "Album" || album.Owner != "10001" {
		t.Fatalf("album = %+v, err = %v", album, err)
	}
	missingPayload, err := wire.Marshal(schemas.QzoneQunGetAlbumInfoRspSchema, wire.Message{})
	if err != nil {
		t.Fatal(err)
	}
	album, err = FetchGroupAlbumInfo.Parse(qzoneTestQWebResponse(t, 0, nil, missingPayload))
	if err != nil || album != nil {
		t.Fatalf("missing album = %#v, err = %v", album, err)
	}
}

func TestQzoneGroupAlbumListAndAllAlbumParsing(t *testing.T) {
	media := wire.Message{
		"type": int32(1),
		"image": wire.Message{
			"name": "img", "sloc": "sloc", "lloc": "lloc",
			"photoUrl": []wire.Message{
				{"spec": int32(1), "url": wire.Message{"url": "https://big.invalid", "width": int32(100), "height": int32(200)}},
				{"spec": int32(2), "url": wire.Message{"url": "   "}},
				{"spec": int32(4)},
			},
			"defaultUrl": wire.Message{"url": "https://default.invalid", "width": int32(10), "height": int32(20)},
			"isGif":      int64(1),
			"hasRaw":     int64(0),
		},
		"video": wire.Message{
			"id": "vid", "url": "https://video.invalid", "width": int32(640), "height": int32(480),
			"videoTime": int64(12),
			"cover":     wire.Message{"name": "cover", "defaultUrl": wire.Message{"url": ""}},
			"videoUrl":  []wire.Message{{"spec": int32(6), "url": wire.Message{"url": "https://download.invalid"}}},
		},
		"desc": "desc", "uploader": "uploader", "batchId": int64(9), "uploadTime": int64(10),
		"uploadOrder": int32(2), "shootTime": int64(11), "linkId": int64(99), "lbsSource": int32(3),
		"isLivePhoto": int64(1), "clientKey": "key", "fileSize": int64(123),
		"comment":    wire.Message{"count": int32(4)},
		"like":       wire.Message{"key": "like-key", "count": int32(5), "liked": int64(1)},
		"uploadUser": wire.Message{"uid": "uid", "nick": "nick", "portrait": "portrait", "dittoUin": "20002"},
		"lbs":        wire.Message{"location": "loc", "address": "addr", "gps": wire.Message{"lat": int64(30), "lon": int64(40)}},
	}
	albumWire := wire.Message{
		"albumId": "album-1", "owner": "owner", "name": "Album", "desc": "album desc",
		"createTime": int64(1), "modifyTime": int64(2), "lastUploadTime": int64(3), "uploadNumber": int64(4),
		"cover":   media,
		"creator": wire.Message{"uin": "not-a-number", "dittoUin": "30003", "uid": "creator"},
		"topFlag": int64(1), "busiType": int32(2), "status": int32(3), "allowShare": int64(1),
		"isSubscribe": int64(4), "bitmap": "bitmap", "isShareAlbum": int64(5),
		"qzAlbumType": int32(6), "coverType": int32(7), "defaultDesc": "default", "sortType": int32(8),
	}
	rightsWire := wire.Message{"rights": []int32{1, 3, 99}, "normalUpload": int64(1)}
	listPayload, err := wire.Marshal(schemas.QzoneQunGetAlbumListRspSchema, wire.Message{
		"albumList":  []wire.Message{albumWire, {"albumId": "empty"}},
		"attachInfo": "next-cursor", "hasMore": int64(1), "right": rightsWire,
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := FetchGroupAlbumList.Parse(qzoneTestQWebResponse(t, 0, nil, listPayload))
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Albums) != 2 || page.NextAttachInfo == nil || *page.NextAttachInfo != "next-cursor" {
		t.Fatalf("page = %+v", page)
	}
	album := page.Albums[0]
	if album.AlbumID != "album-1" || album.Owner != "owner" || album.Name != "Album" || album.Desc != "album desc" ||
		album.CreateTime != 1 || album.ModifyTime != 2 || album.LastUploadTime != 3 || album.UploadNumber != 4 ||
		album.TopFlag != 1 || !album.AllowShare || album.SortType != 8 || album.Cover == nil || album.Creator == nil {
		t.Fatalf("album = %+v", album)
	}
	if album.Creator.UIN != 30003 || album.Creator.UID != "creator" {
		t.Fatalf("creator = %+v", album.Creator)
	}
	if page.Rights == nil || page.Rights.NormalUpload != true ||
		!reflect.DeepEqual(page.Rights.Rights, []GroupAlbumRight{
			GroupAlbumRightAddAlbum, GroupAlbumRightUploadMedia, GroupAlbumRightUnknown,
		}) {
		t.Fatalf("rights = %+v", page.Rights)
	}
	if page.Albums[1].Cover != nil || page.Albums[1].Creator != nil {
		t.Fatalf("empty album = %+v", page.Albums[1])
	}
	gotMedia := *album.Cover
	if gotMedia.Type != GroupAlbumMediaTypeVideo || gotMedia.Desc != "desc" || gotMedia.Uploader != "uploader" ||
		gotMedia.BatchID != 9 || gotMedia.UploadTime != 10 || gotMedia.UploadOrder != 2 || gotMedia.ShootTime != 11 ||
		!gotMedia.IsLivePhoto || gotMedia.ClientKey != "key" || gotMedia.FileSize != 123 || gotMedia.CommentCount != 4 {
		t.Fatalf("media = %+v", gotMedia)
	}
	if gotMedia.UploadUser == nil || gotMedia.UploadUser.UIN != 20002 || gotMedia.UploadUser.Nickname != "nick" {
		t.Fatalf("upload user = %+v", gotMedia.UploadUser)
	}
	if gotMedia.Lbs == nil || gotMedia.Lbs.Latitude != 30 || gotMedia.Lbs.Longitude != 40 {
		t.Fatalf("lbs = %+v", gotMedia.Lbs)
	}
	if gotMedia.Like == nil || gotMedia.Like.Key != "like-key" || gotMedia.Like.Count != 5 || !gotMedia.Like.Liked {
		t.Fatalf("like = %+v", gotMedia.Like)
	}
	if gotMedia.Image == nil || gotMedia.Image.Name != "img" || !gotMedia.Image.IsGif || gotMedia.Image.HasRaw ||
		len(gotMedia.Image.URLs) != 1 || gotMedia.Image.URLs[0].Spec != GroupAlbumPhotoSpecBig ||
		gotMedia.Image.URLs[0].Width != 100 || gotMedia.Image.DefaultURL == nil ||
		gotMedia.Image.DefaultURL.Spec != GroupAlbumPhotoSpecCurrent || gotMedia.Image.DefaultURL.URL != "https://default.invalid" {
		t.Fatalf("image = %+v", gotMedia.Image)
	}
	if gotMedia.Video == nil || gotMedia.Video.ID != "vid" || gotMedia.Video.Duration != 12 ||
		len(gotMedia.Video.URLs) != 1 || gotMedia.Video.URLs[0].Spec != GroupAlbumPhotoSpecDownload ||
		gotMedia.Video.Cover == nil || gotMedia.Video.Cover.DefaultURL != nil {
		t.Fatalf("video = %+v", gotMedia.Video)
	}

	noMoreList, err := wire.Marshal(schemas.QzoneQunGetAlbumListRspSchema, wire.Message{
		"attachInfo": "same", "hasMore": int64(0),
	})
	if err != nil {
		t.Fatal(err)
	}
	noMorePage, err := FetchGroupAlbumList.Parse(qzoneTestQWebResponse(t, 0, nil, noMoreList))
	if err != nil || noMorePage.Albums == nil || len(noMorePage.Albums) != 0 || noMorePage.NextAttachInfo != nil || noMorePage.Rights != nil {
		t.Fatalf("no-more page = %+v, err = %v", noMorePage, err)
	}

	allPayload, err := wire.Marshal(schemas.QzoneQunGetAllAlbumListRspSchema, wire.Message{
		"qunList": []wire.Message{{
			"qunId": "12345", "qunName": "Group", "qunIconUrl": "icon", "albumNum": int32(2),
			"mediaNum": int32(3), "latestPromptText": "new", "latestPromptUin": "67890",
			"mediaList": []wire.Message{media}, "unreadNum": int32(4), "isTopped": int64(1),
		}},
		"attachInfo": "all-next", "hasMore": int64(1),
	})
	if err != nil {
		t.Fatal(err)
	}
	allPage, err := FetchAllGroupAlbumList.Parse(qzoneTestQWebResponse(t, 0, nil, allPayload))
	if err != nil {
		t.Fatal(err)
	}
	if len(allPage.Groups) != 1 || allPage.NextAttachInfo == nil || *allPage.NextAttachInfo != "all-next" {
		t.Fatalf("allPage = %+v", allPage)
	}
	summary := allPage.Groups[0]
	if summary.GroupUIN != 12345 || summary.GroupName != "Group" || summary.GroupIconURL != "icon" ||
		summary.AlbumCount != 2 || summary.MediaCount != 3 || summary.LatestPromptText != "new" ||
		summary.LatestPromptUIN != 67890 || summary.UnreadCount != 4 || !summary.IsTopped ||
		len(summary.RecentMedias) != 1 || summary.RecentMedias[0].Image == nil {
		t.Fatalf("summary = %+v", summary)
	}
}

func TestQzoneGroupAlbumMediaListAndRightsParsing(t *testing.T) {
	media := wire.Message{
		"type": int32(7), "batchId": int64(4), "desc": "m",
		"image": wire.Message{"defaultUrl": wire.Message{"url": "https://m.invalid"}},
	}
	batch := wire.Message{
		"batchId": int64(4), "desc": "batch", "showTime": "time",
		"user": wire.Message{"uin": "555"}, "lbs": wire.Message{"location": "loc"},
		"medias": []wire.Message{media}, "originUploadNumber": int64(1), "uploadNumber": int64(2),
		"linkType": int32(9), "subTitle": "sub", "dayTime": int64(3),
	}
	mediaPayload, err := wire.Marshal(schemas.QzoneQunGetMediaListRspSchema, wire.Message{
		"album":          wire.Message{"albumId": "album-1", "name": "Album"},
		"batchList":      []wire.Message{batch},
		"mediaList":      []wire.Message{media, {"type": int32(0)}},
		"prevAttachInfo": "prev", "nextAttachInfo": "next",
		"prevHasMore": int64(1), "nextHasMore": int64(1),
		"mediaIndex": int32(2), "right": wire.Message{"rights": []int32{0, 2, 6}},
		"filterMaskMaxPullCount": int32(9), "totalCount": int32(10),
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := FetchGroupAlbumMediaList.Parse(qzoneTestQWebResponse(t, 0, nil, mediaPayload))
	if err != nil {
		t.Fatal(err)
	}
	if page.Album == nil || page.Album.AlbumID != "album-1" || len(page.Batches) != 1 ||
		len(page.Medias) != 2 || page.Medias[0].Type != GroupAlbumMediaTypeUnknown ||
		page.Medias[1].Type != GroupAlbumMediaTypeImage ||
		page.PrevAttachInfo == nil || *page.PrevAttachInfo != "prev" ||
		page.NextAttachInfo == nil || *page.NextAttachInfo != "next" ||
		page.MediaIndex != 2 || page.TotalCount != 10 {
		t.Fatalf("page = %+v", page)
	}
	if page.Rights == nil || page.Rights.NormalUpload ||
		!reflect.DeepEqual(page.Rights.Rights, []GroupAlbumRight{
			GroupAlbumRightNone, GroupAlbumRightModifyAlbum, GroupAlbumRightDeleteAlbum,
		}) {
		t.Fatalf("rights = %+v", page.Rights)
	}
	gotBatch := page.Batches[0]
	if gotBatch.BatchID != 4 || gotBatch.Desc != "batch" || gotBatch.ShowTime != "time" ||
		gotBatch.User == nil || gotBatch.User.UIN != 555 || gotBatch.Lbs == nil || gotBatch.Lbs.Location != "loc" ||
		len(gotBatch.Medias) != 1 || gotBatch.OriginUploadNumber != 1 || gotBatch.UploadNumber != 2 ||
		gotBatch.SubTitle != "sub" || gotBatch.DayTime != 3 {
		t.Fatalf("batch = %+v", gotBatch)
	}

	emptyMediaPayload, err := wire.Marshal(schemas.QzoneQunGetMediaListRspSchema, wire.Message{
		"prevAttachInfo": "same", "nextAttachInfo": "same", "prevHasMore": int64(0), "nextHasMore": int64(0),
	})
	if err != nil {
		t.Fatal(err)
	}
	emptyPage, err := FetchGroupAlbumMediaList.Parse(qzoneTestQWebResponse(t, 0, nil, emptyMediaPayload))
	if err != nil || emptyPage.Album != nil || emptyPage.Batches == nil || emptyPage.Medias == nil ||
		emptyPage.PrevAttachInfo != nil || emptyPage.NextAttachInfo != nil || emptyPage.Rights != nil {
		t.Fatalf("empty media page = %+v, err = %v", emptyPage, err)
	}

	rightsPayload, err := wire.Marshal(schemas.QzoneQunGetRightRspSchema, wire.Message{
		"right": wire.Message{"rights": []int32{1, 2, 6, 100}, "normalUpload": int64(1)},
	})
	if err != nil {
		t.Fatal(err)
	}
	rights, err := FetchGroupAlbumRights.Parse(qzoneTestQWebResponse(t, 0, nil, rightsPayload))
	if err != nil || !rights.NormalUpload || !reflect.DeepEqual(rights.Rights, []GroupAlbumRight{
		GroupAlbumRightAddAlbum, GroupAlbumRightModifyAlbum, GroupAlbumRightDeleteAlbum, GroupAlbumRightUnknown,
	}) {
		t.Fatalf("rights = %+v, err = %v", rights, err)
	}
	emptyRightsPayload, err := wire.Marshal(schemas.QzoneQunGetRightRspSchema, wire.Message{})
	if err != nil {
		t.Fatal(err)
	}
	emptyRights, err := FetchGroupAlbumRights.Parse(qzoneTestQWebResponse(t, 0, nil, emptyRightsPayload))
	if err != nil || emptyRights.Rights == nil || len(emptyRights.Rights) != 0 || emptyRights.NormalUpload {
		t.Fatalf("empty rights = %+v, err = %v", emptyRights, err)
	}
}

func TestQzoneQWebResponseErrors(t *testing.T) {
	payload := qzoneTestQWebResponse(t, 123, []byte("denied"), []byte{0xff})
	_, err := FetchGroupAlbumList.Parse(payload)
	var internal *service.ServiceInternalException
	if !errors.As(err, &internal) || internal.ServiceName != "FetchGroupAlbumList" ||
		internal.RetCode != 123 || internal.RetMsg != "denied" {
		t.Fatalf("service internal err = %#v", err)
	}
	if _, err := FetchGroupAlbumList.Parse([]byte{0xff, 0xff}); err == nil {
		t.Fatal("accepted malformed QWebRsp")
	}
	badInner := qzoneTestQWebResponse(t, 0, nil, []byte{0xff, 0xff})
	if _, err := FetchGroupAlbumList.Parse(badInner); err == nil {
		t.Fatal("accepted malformed business response")
	}
}
