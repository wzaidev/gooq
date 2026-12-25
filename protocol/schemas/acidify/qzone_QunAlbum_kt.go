// Generated from Acidify 2.0 qzone protobuf declarations; request scalars use optional presence.
// Source: kt:qzone/QunAlbum.kt
package schemas

import "github.com/wzaidev/gooq/wire"

var (
	QzoneQunGetMainPageReqSchema     *wire.Schema
	QzoneQunGetAlbumListReqSchema    *wire.Schema
	QzoneQunGetAlbumInfoReqSchema    *wire.Schema
	QzoneQunGetMediaListReqSchema    *wire.Schema
	QzoneQunGetAllAlbumListReqSchema *wire.Schema
	QzoneQunGetRightReqSchema        *wire.Schema
	QzoneQunGetMainPageRspSchema     *wire.Schema
	QzoneQunGetAlbumListRspSchema    *wire.Schema
	QzoneQunGetAlbumInfoRspSchema    *wire.Schema
	QzoneQunGetMediaListRspSchema    *wire.Schema
	QzoneQunGetAllAlbumListRspSchema *wire.Schema
	QzoneQunGetRightRspSchema        *wire.Schema
	QzoneQunRightSchema              *wire.Schema
	QzoneQunAlbumInfoSchema          *wire.Schema
	QzoneQunBatchInfoSchema          *wire.Schema
	QzoneQunMediaSchema              *wire.Schema
	QzoneQunImageSchema              *wire.Schema
	QzoneQunVideoSchema              *wire.Schema
	QzoneQunSpecUrlSchema            *wire.Schema
	QzoneQunUserSchema               *wire.Schema
	QzoneQunLikeSchema               *wire.Schema
	QzoneQunMediaCommentSchema       *wire.Schema
	QzoneQunLbsSchema                *wire.Schema
	QzoneQunGpsSchema                *wire.Schema
	QzoneQunAlbumSummaryProtoSchema  *wire.Schema
)

func init() {
	// QzoneQunGetMainPageReqSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetMainPageReqSchema = wire.NewSchema("QunGetMainPageReq",
		wire.O("qunId", 1, wire.String),
	)

	// QzoneQunGetAlbumListReqSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetAlbumListReqSchema = wire.NewSchema("QunGetAlbumListReq",
		wire.O("qunId", 1, wire.String),
		wire.O("attachInfo", 2, wire.String),
	)

	// QzoneQunGetAlbumInfoReqSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetAlbumInfoReqSchema = wire.NewSchema("QunGetAlbumInfoReq",
		wire.O("qunId", 1, wire.String),
		wire.O("albumId", 2, wire.String),
	)

	// QzoneQunGetMediaListReqSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetMediaListReqSchema = wire.NewSchema("QunGetMediaListReq",
		wire.O("qunId", 1, wire.String),
		wire.O("albumId", 2, wire.String),
		wire.O("batchId", 3, wire.Int64),
		wire.O("lloc", 4, wire.String),
		wire.O("attachInfo", 5, wire.String),
		wire.O("downloadStatus", 6, wire.Int32),
		wire.O("needDownloadedMask", 7, wire.Bool),
	)

	// QzoneQunGetAllAlbumListReqSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetAllAlbumListReqSchema = wire.NewSchema("QunGetAllAlbumListReq",
		wire.O("attachInfo", 1, wire.String),
	)

	// QzoneQunGetRightReqSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetRightReqSchema = wire.NewSchema("QunGetRightReq",
		wire.O("qunId", 1, wire.String),
	)

	// QzoneQunGetMainPageRspSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetMainPageRspSchema = wire.NewSchema("QunGetMainPageRsp",
		wire.F("albumCount", 1, wire.Int32),
		wire.F("mediaCount", 2, wire.Int32),
	)

	// QzoneQunGetAlbumListRspSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetAlbumListRspSchema = wire.NewSchema("QunGetAlbumListRsp",
		wire.MRL("albumList", 1, func() *wire.Schema { return QzoneQunAlbumInfoSchema }),
		wire.F("attachInfo", 2, wire.String),
		wire.F("hasMore", 3, wire.Int64),
		wire.MLO("right", 4, func() *wire.Schema { return QzoneQunRightSchema }),
	)

	// QzoneQunGetAlbumInfoRspSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetAlbumInfoRspSchema = wire.NewSchema("QunGetAlbumInfoRsp",
		wire.MLO("albumInfo", 1, func() *wire.Schema { return QzoneQunAlbumInfoSchema }),
	)

	// QzoneQunGetMediaListRspSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetMediaListRspSchema = wire.NewSchema("QunGetMediaListRsp",
		wire.MLO("album", 1, func() *wire.Schema { return QzoneQunAlbumInfoSchema }),
		wire.MRL("batchList", 2, func() *wire.Schema { return QzoneQunBatchInfoSchema }),
		wire.MRL("mediaList", 3, func() *wire.Schema { return QzoneQunMediaSchema }),
		wire.F("prevAttachInfo", 4, wire.String),
		wire.F("nextAttachInfo", 5, wire.String),
		wire.F("prevHasMore", 6, wire.Int64),
		wire.F("nextHasMore", 7, wire.Int64),
		wire.F("mediaIndex", 8, wire.Int32),
		wire.MLO("right", 9, func() *wire.Schema { return QzoneQunRightSchema }),
		wire.F("filterMaskMaxPullCount", 11, wire.Int32),
		wire.F("totalCount", 12, wire.Int32),
	)

	// QzoneQunGetAllAlbumListRspSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetAllAlbumListRspSchema = wire.NewSchema("QunGetAllAlbumListRsp",
		wire.MRL("qunList", 1, func() *wire.Schema { return QzoneQunAlbumSummaryProtoSchema }),
		wire.F("attachInfo", 2, wire.String),
		wire.F("hasMore", 3, wire.Int64),
	)

	// QzoneQunGetRightRspSchema is ported from kt:QunAlbum.kt.
	QzoneQunGetRightRspSchema = wire.NewSchema("QunGetRightRsp",
		wire.MLO("right", 1, func() *wire.Schema { return QzoneQunRightSchema }),
	)

	// QzoneQunRightSchema is ported from kt:QunAlbum.kt.
	QzoneQunRightSchema = wire.NewSchema("QunRight",
		wire.R("rights", 1, wire.Int32),
		wire.F("normalUpload", 2, wire.Int64),
	)

	// QzoneQunAlbumInfoSchema is ported from kt:QunAlbum.kt.
	QzoneQunAlbumInfoSchema = wire.NewSchema("QunAlbumInfo",
		wire.F("albumId", 1, wire.String),
		wire.F("owner", 2, wire.String),
		wire.F("name", 3, wire.String),
		wire.F("desc", 4, wire.String),
		wire.F("createTime", 5, wire.Int64),
		wire.F("modifyTime", 6, wire.Int64),
		wire.F("lastUploadTime", 7, wire.Int64),
		wire.F("uploadNumber", 8, wire.Int64),
		wire.MLO("cover", 9, func() *wire.Schema { return QzoneQunMediaSchema }),
		wire.MLO("creator", 10, func() *wire.Schema { return QzoneQunUserSchema }),
		wire.F("topFlag", 11, wire.Int64),
		wire.F("busiType", 12, wire.Int32),
		wire.F("status", 13, wire.Int32),
		wire.F("allowShare", 15, wire.Int64),
		wire.F("isSubscribe", 16, wire.Int64),
		wire.F("bitmap", 17, wire.String),
		wire.F("isShareAlbum", 18, wire.Int64),
		wire.F("qzAlbumType", 20, wire.Int32),
		wire.F("coverType", 23, wire.Int32),
		wire.F("defaultDesc", 26, wire.String),
		wire.F("sortType", 30, wire.Int32),
	)

	// QzoneQunBatchInfoSchema is ported from kt:QunAlbum.kt.
	QzoneQunBatchInfoSchema = wire.NewSchema("QunBatchInfo",
		wire.F("batchId", 1, wire.Int64),
		wire.F("desc", 2, wire.String),
		wire.F("showTime", 3, wire.String),
		wire.MLO("user", 4, func() *wire.Schema { return QzoneQunUserSchema }),
		wire.MLO("lbs", 5, func() *wire.Schema { return QzoneQunLbsSchema }),
		wire.MRL("medias", 6, func() *wire.Schema { return QzoneQunMediaSchema }),
		wire.F("originUploadNumber", 7, wire.Int64),
		wire.F("uploadNumber", 8, wire.Int64),
		wire.F("linkType", 10, wire.Int32),
		wire.F("subTitle", 11, wire.String),
		wire.F("dayTime", 13, wire.Int64),
	)

	// QzoneQunMediaSchema is ported from kt:QunAlbum.kt.
	QzoneQunMediaSchema = wire.NewSchema("QunMedia",
		wire.F("type", 1, wire.Int32),
		wire.MLO("image", 2, func() *wire.Schema { return QzoneQunImageSchema }),
		wire.MLO("video", 3, func() *wire.Schema { return QzoneQunVideoSchema }),
		wire.F("desc", 4, wire.String),
		wire.MLO("lbs", 5, func() *wire.Schema { return QzoneQunLbsSchema }),
		wire.F("uploader", 6, wire.String),
		wire.F("batchId", 7, wire.Int64),
		wire.F("uploadTime", 8, wire.Int64),
		wire.F("uploadOrder", 9, wire.Int32),
		wire.MLO("like", 10, func() *wire.Schema { return QzoneQunLikeSchema }),
		wire.MLO("comment", 11, func() *wire.Schema { return QzoneQunMediaCommentSchema }),
		wire.MLO("uploadUser", 12, func() *wire.Schema { return QzoneQunUserSchema }),
		wire.F("shootTime", 14, wire.Int64),
		wire.F("linkId", 15, wire.Int64),
		wire.F("lbsSource", 17, wire.Int32),
		wire.F("isLivePhoto", 18, wire.Int64),
		wire.F("clientKey", 20, wire.String),
		wire.F("fileSize", 21, wire.Int64),
	)

	// QzoneQunImageSchema is ported from kt:QunAlbum.kt.
	QzoneQunImageSchema = wire.NewSchema("QunImage",
		wire.F("name", 1, wire.String),
		wire.F("sloc", 2, wire.String),
		wire.F("lloc", 3, wire.String),
		wire.MRL("photoUrl", 4, func() *wire.Schema { return QzoneQunSpecUrlSchema }),
		wire.MLO("defaultUrl", 5, func() *wire.Schema { return QzonePicUrlSchema }),
		wire.F("isGif", 6, wire.Int64),
		wire.F("hasRaw", 7, wire.Int64),
	)

	// QzoneQunVideoSchema is ported from kt:QunAlbum.kt.
	QzoneQunVideoSchema = wire.NewSchema("QunVideo",
		wire.F("id", 1, wire.String),
		wire.F("url", 2, wire.String),
		wire.MLO("cover", 3, func() *wire.Schema { return QzoneQunImageSchema }),
		wire.F("width", 4, wire.Int32),
		wire.F("height", 5, wire.Int32),
		wire.F("videoTime", 6, wire.Int64),
		wire.MRL("videoUrl", 7, func() *wire.Schema { return QzoneQunSpecUrlSchema }),
	)

	// QzoneQunSpecUrlSchema is ported from kt:QunAlbum.kt.
	QzoneQunSpecUrlSchema = wire.NewSchema("QunSpecUrl",
		wire.F("spec", 1, wire.Int32),
		wire.MLO("url", 2, func() *wire.Schema { return QzonePicUrlSchema }),
	)

	// QzoneQunUserSchema is ported from kt:QunAlbum.kt.
	QzoneQunUserSchema = wire.NewSchema("QunUser",
		wire.F("uid", 1, wire.String),
		wire.F("nick", 2, wire.String),
		wire.F("portrait", 8, wire.String),
		wire.F("dittoUin", 10, wire.String),
		wire.F("uin", 13, wire.String),
	)

	// QzoneQunLikeSchema is ported from kt:QunAlbum.kt.
	QzoneQunLikeSchema = wire.NewSchema("QunLike",
		wire.F("key", 1, wire.String),
		wire.F("count", 2, wire.Int32),
		wire.F("liked", 3, wire.Int64),
	)

	// QzoneQunMediaCommentSchema is ported from kt:QunAlbum.kt.
	QzoneQunMediaCommentSchema = wire.NewSchema("QunMediaComment",
		wire.F("count", 1, wire.Int32),
	)

	// QzoneQunLbsSchema is ported from kt:QunAlbum.kt.
	QzoneQunLbsSchema = wire.NewSchema("QunLbs",
		wire.MLO("gps", 1, func() *wire.Schema { return QzoneQunGpsSchema }),
		wire.F("location", 2, wire.String),
		wire.F("lbsId", 3, wire.String),
		wire.F("address", 4, wire.String),
	)

	// QzoneQunGpsSchema is ported from kt:QunAlbum.kt.
	QzoneQunGpsSchema = wire.NewSchema("QunGps",
		wire.F("lat", 1, wire.Int64),
		wire.F("lon", 2, wire.Int64),
		wire.F("eType", 3, wire.Int64),
		wire.F("alt", 4, wire.Int64),
	)

	// QzoneQunAlbumSummaryProtoSchema is ported from kt:QunAlbum.kt.
	QzoneQunAlbumSummaryProtoSchema = wire.NewSchema("QunAlbumSummaryProto",
		wire.F("qunId", 1, wire.String),
		wire.F("qunName", 2, wire.String),
		wire.F("qunIconUrl", 3, wire.String),
		wire.F("albumNum", 4, wire.Int32),
		wire.F("mediaNum", 5, wire.Int32),
		wire.F("latestPromptText", 6, wire.String),
		wire.F("latestPromptUin", 7, wire.String),
		wire.MRL("mediaList", 8, func() *wire.Schema { return QzoneQunMediaSchema }),
		wire.F("unreadNum", 9, wire.Int32),
		wire.F("isTopped", 10, wire.Int64),
	)

}
