// Code generated from Acidify 2.0 collection protobuf declarations; request scalars use optional presence.
// Source: kt:collection/CollectionDataProto.kt
package schemas

import "github.com/wzaidev/gooq/wire"

var (
	CollectionCollectionInfoPbSchema                *wire.Schema
	CollectionCollectionAuthorPbSchema              *wire.Schema
	CollectionCollectionPicInfoPbSchema             *wire.Schema
	CollectionCollectionFileInfoPbSchema            *wire.Schema
	CollectionCollectionFileInfoReqPbSchema         *wire.Schema
	CollectionCollectionSummaryPbSchema             *wire.Schema
	CollectionCollectionTextSummaryPbSchema         *wire.Schema
	CollectionCollectionLinkSummaryPbSchema         *wire.Schema
	CollectionCollectionGallerySummaryPbSchema      *wire.Schema
	CollectionCollectionAudioSummaryPbSchema        *wire.Schema
	CollectionCollectionVideoSummaryPbSchema        *wire.Schema
	CollectionCollectionFileSummaryPbSchema         *wire.Schema
	CollectionCollectionLocationSummaryPbSchema     *wire.Schema
	CollectionCollectionRichMediaSummaryPbSchema    *wire.Schema
	CollectionCollectionContentPbSchema             *wire.Schema
	CollectionCollectionTextContentPbSchema         *wire.Schema
	CollectionCollectionAudioContentPbSchema        *wire.Schema
	CollectionCollectionRichMediaContentPbSchema    *wire.Schema
	CollectionCollectionRichMediaPbSchema           *wire.Schema
	CollectionCollectionRichMediaSectionPbSchema    *wire.Schema
	CollectionCollectionRichMediaItemPbSchema       *wire.Schema
	CollectionCollectionParagraphPbSchema           *wire.Schema
	CollectionCollectionAnchorPbSchema              *wire.Schema
	CollectionCollectionStylePbSchema               *wire.Schema
	CollectionCollectionAuthorReqPbSchema           *wire.Schema
	CollectionCollectionPicInfoReqPbSchema          *wire.Schema
	CollectionCollectionCommonInfoReqPbSchema       *wire.Schema
	CollectionCollectionTextSummaryReqPbSchema      *wire.Schema
	CollectionCollectionLinkSummaryReqPbSchema      *wire.Schema
	CollectionCollectionGallerySummaryReqPbSchema   *wire.Schema
	CollectionCollectionAudioSummaryReqPbSchema     *wire.Schema
	CollectionCollectionVideoSummaryReqPbSchema     *wire.Schema
	CollectionCollectionFileSummaryReqPbSchema      *wire.Schema
	CollectionCollectionLocationSummaryReqPbSchema  *wire.Schema
	CollectionCollectionRichMediaSummaryReqPbSchema *wire.Schema
	CollectionCollectionSummaryReqPbSchema          *wire.Schema
	CollectionCollectionInfoReqPbSchema             *wire.Schema
	CollectionCollectionTextContentReqPbSchema      *wire.Schema
	CollectionCollectionAudioContentReqPbSchema     *wire.Schema
	CollectionCollectionEmptyContentReqPbSchema     *wire.Schema
	CollectionCollectionRichMediaContentReqPbSchema *wire.Schema
	CollectionCollectionContentReqPbSchema          *wire.Schema
)

func init() {
	// CollectionCollectionInfoPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionInfoPbSchema = wire.NewSchema("CollectionInfoPb",
		wire.F("cid", 1, wire.String),
		wire.F("type", 2, wire.Int32),
		wire.F("status", 3, wire.Int32),
		wire.ML("author", 4, func() *wire.Schema { return CollectionCollectionAuthorPbSchema }),
		wire.F("bid", 5, wire.Int32),
		wire.F("subBid", 6, wire.Int32),
		wire.F("ext", 7, wire.String),
		wire.F("category", 8, wire.Int32),
		wire.F("createTime", 9, wire.Int64),
		wire.F("collectTime", 10, wire.Int64),
		wire.F("modifyTime", 11, wire.Int64),
		wire.F("sequence", 12, wire.Int64),
		wire.F("bizKey", 13, wire.String),
		wire.R("bizDataList", 14, wire.String),
		wire.MLO("summary", 15, func() *wire.Schema { return CollectionCollectionSummaryPbSchema }),
		wire.F("isFavorite", 16, wire.Bool),
		wire.F("extTime", 17, wire.Int64),
		wire.F("shareUrl", 18, wire.String),
		wire.F("shareStatus", 19, wire.Int32),
		wire.F("customGroupId", 20, wire.Int32),
		wire.F("securityBeat", 21, wire.Int32),
		wire.F("qzoneUgcKey", 506, wire.String),
	)

	// CollectionCollectionAuthorPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionAuthorPbSchema = wire.NewSchema("CollectionAuthorPb",
		wire.F("type", 1, wire.Int32),
		wire.F("numId", 2, wire.Int64),
		wire.F("strId", 3, wire.String),
		wire.F("groupId", 4, wire.Int64),
		wire.F("groupName", 5, wire.String),
		wire.F("uid", 6, wire.String),
	)

	// CollectionCollectionPicInfoPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionPicInfoPbSchema = wire.NewSchema("CollectionPicInfoPb",
		wire.F("uri", 1, wire.String),
		wire.ON("md5", 2),
		wire.ON("sha1", 3),
		wire.F("name", 4, wire.String),
		wire.F("note", 5, wire.String),
		wire.F("width", 6, wire.Int32),
		wire.F("height", 7, wire.Int32),
		wire.F("size", 8, wire.Int32),
		wire.F("type", 9, wire.Int32),
		wire.MLO("owner", 10, func() *wire.Schema { return CollectionCollectionAuthorPbSchema }),
		wire.F("picId", 11, wire.String),
	)

	// CollectionCollectionFileInfoPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionFileInfoPbSchema = wire.NewSchema("CollectionFileInfoPb",
		wire.F("src", 1, wire.Int32),
		wire.F("uid", 2, wire.Int64),
		wire.F("bid", 3, wire.Int32),
		wire.F("fid", 4, wire.String),
		wire.F("name", 5, wire.String),
		wire.F("size", 6, wire.Int64),
		wire.ON("md5", 7),
		wire.ON("sha1", 8),
		wire.F("category", 9, wire.Int32),
		wire.F("ntUid", 10, wire.String),
	)

	// CollectionCollectionFileInfoReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionFileInfoReqPbSchema = wire.NewSchema("CollectionFileInfoReqPb",
		wire.O("src", 1, wire.Int32),
		wire.O("uid", 2, wire.Int64),
		wire.O("bid", 3, wire.Int32),
		wire.O("fid", 4, wire.String),
		wire.O("name", 5, wire.String),
		wire.O("size", 6, wire.Int64),
		wire.O("md5", 7, wire.Bytes),
		wire.O("sha1", 8, wire.Bytes),
		wire.O("category", 9, wire.Int32),
		wire.O("ntUid", 10, wire.String),
	)

	// CollectionCollectionSummaryPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionSummaryPbSchema = wire.NewSchema("CollectionSummaryPb",
		wire.MLO("textSummary", 1, func() *wire.Schema { return CollectionCollectionTextSummaryPbSchema }),
		wire.MLO("linkSummary", 2, func() *wire.Schema { return CollectionCollectionLinkSummaryPbSchema }),
		wire.MLO("gallerySummary", 3, func() *wire.Schema { return CollectionCollectionGallerySummaryPbSchema }),
		wire.MLO("audioSummary", 4, func() *wire.Schema { return CollectionCollectionAudioSummaryPbSchema }),
		wire.MLO("videoSummary", 5, func() *wire.Schema { return CollectionCollectionVideoSummaryPbSchema }),
		wire.MLO("fileSummary", 6, func() *wire.Schema { return CollectionCollectionFileSummaryPbSchema }),
		wire.MLO("locationSummary", 7, func() *wire.Schema { return CollectionCollectionLocationSummaryPbSchema }),
		wire.MLO("richMediaSummary", 8, func() *wire.Schema { return CollectionCollectionRichMediaSummaryPbSchema }),
	)

	// CollectionCollectionTextSummaryPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionTextSummaryPbSchema = wire.NewSchema("CollectionTextSummaryPb",
		wire.F("brief", 1, wire.String),
		wire.F("hasEmoji", 2, wire.Bool),
	)

	// CollectionCollectionLinkSummaryPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionLinkSummaryPbSchema = wire.NewSchema("CollectionLinkSummaryPb",
		wire.F("url", 1, wire.String),
		wire.F("title", 2, wire.String),
		wire.F("publisher", 3, wire.String),
		wire.F("brief", 4, wire.String),
		wire.MRL("picList", 5, func() *wire.Schema { return CollectionCollectionPicInfoPbSchema }),
		wire.F("type", 6, wire.Int32),
		wire.F("resourceUrl", 7, wire.String),
	)

	// CollectionCollectionGallerySummaryPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionGallerySummaryPbSchema = wire.NewSchema("CollectionGallerySummaryPb",
		wire.MRL("picList", 1, func() *wire.Schema { return CollectionCollectionPicInfoPbSchema }),
		wire.F("notes", 2, wire.String),
	)

	// CollectionCollectionAudioSummaryPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionAudioSummaryPbSchema = wire.NewSchema("CollectionAudioSummaryPb",
		wire.F("duration", 1, wire.Int32),
		wire.F("stt", 2, wire.String),
		wire.F("note", 3, wire.String),
	)

	// CollectionCollectionVideoSummaryPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionVideoSummaryPbSchema = wire.NewSchema("CollectionVideoSummaryPb",
		wire.F("title", 1, wire.String),
		wire.F("duration", 2, wire.Int32),
		wire.F("format", 3, wire.Int32),
		wire.F("category", 10, wire.Int32),
		wire.F("previewType", 20, wire.Int32),
		wire.MLO("previewPicInfo", 21, func() *wire.Schema { return CollectionCollectionPicInfoPbSchema }),
		wire.F("storeType", 30, wire.Int32),
		wire.MLO("storeFileInfo", 31, func() *wire.Schema { return CollectionCollectionFileInfoPbSchema }),
	)

	// CollectionCollectionFileSummaryPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionFileSummaryPbSchema = wire.NewSchema("CollectionFileSummaryPb",
		wire.MLO("fileInfo", 1, func() *wire.Schema { return CollectionCollectionFileInfoPbSchema }),
		wire.MLO("srcFileInfo", 2, func() *wire.Schema { return CollectionCollectionFileInfoPbSchema }),
	)

	// CollectionCollectionLocationSummaryPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionLocationSummaryPbSchema = wire.NewSchema("CollectionLocationSummaryPb",
		wire.F("name", 1, wire.String),
		wire.F("latitude", 2, wire.Double),
		wire.F("longitude", 3, wire.Double),
		wire.F("altitude", 4, wire.Double),
		wire.F("address", 5, wire.String),
		wire.F("note", 6, wire.String),
	)

	// CollectionCollectionRichMediaSummaryPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionRichMediaSummaryPbSchema = wire.NewSchema("CollectionRichMediaSummaryPb",
		wire.F("title", 1, wire.String),
		wire.F("subTitle", 2, wire.String),
		wire.F("brief", 3, wire.String),
		wire.MRL("picList", 4, func() *wire.Schema { return CollectionCollectionPicInfoPbSchema }),
		wire.F("contentType", 5, wire.Int32),
		wire.F("originalUri", 6, wire.String),
		wire.F("publisher", 7, wire.String),
		wire.F("richMediaVersion", 8, wire.Int32),
	)

	// CollectionCollectionContentPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionContentPbSchema = wire.NewSchema("CollectionContentPb",
		wire.MLO("textContent", 1, func() *wire.Schema { return CollectionCollectionTextContentPbSchema }),
		wire.MLO("audioContent", 4, func() *wire.Schema { return CollectionCollectionAudioContentPbSchema }),
		wire.MLO("richMediaContent", 8, func() *wire.Schema { return CollectionCollectionRichMediaContentPbSchema }),
	)

	// CollectionCollectionTextContentPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionTextContentPbSchema = wire.NewSchema("CollectionTextContentPb",
		wire.F("data", 1, wire.String),
		wire.F("hasEmoji", 2, wire.Bool),
	)

	// CollectionCollectionAudioContentPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionAudioContentPbSchema = wire.NewSchema("CollectionAudioContentPb",
		wire.ON("data", 1),
	)

	// CollectionCollectionRichMediaContentPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionRichMediaContentPbSchema = wire.NewSchema("CollectionRichMediaContentPb",
		wire.MLO("richMedia", 1, func() *wire.Schema { return CollectionCollectionRichMediaPbSchema }),
		wire.F("rawData", 2, wire.String),
		wire.R("bizDataList", 3, wire.String),
		wire.MRL("picList", 4, func() *wire.Schema { return CollectionCollectionPicInfoPbSchema }),
		wire.MRL("fileList", 5, func() *wire.Schema { return CollectionCollectionFileInfoPbSchema }),
	)

	// CollectionCollectionRichMediaPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionRichMediaPbSchema = wire.NewSchema("CollectionRichMediaPb",
		wire.MRL("sections", 1, func() *wire.Schema { return CollectionCollectionRichMediaSectionPbSchema }),
	)

	// CollectionCollectionRichMediaSectionPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionRichMediaSectionPbSchema = wire.NewSchema("CollectionRichMediaSectionPb",
		wire.MRL("items", 1, func() *wire.Schema { return CollectionCollectionRichMediaItemPbSchema }),
	)

	// CollectionCollectionRichMediaItemPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionRichMediaItemPbSchema = wire.NewSchema("CollectionRichMediaItemPb",
		wire.F("type", 1, wire.Int32),
		wire.MLO("paragraph", 2, func() *wire.Schema { return CollectionCollectionParagraphPbSchema }),
		wire.MLO("anchor", 3, func() *wire.Schema { return CollectionCollectionAnchorPbSchema }),
		wire.MLO("picInfo", 4, func() *wire.Schema { return CollectionCollectionPicInfoPbSchema }),
	)

	// CollectionCollectionParagraphPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionParagraphPbSchema = wire.NewSchema("CollectionParagraphPb",
		wire.F("text", 1, wire.String),
		wire.MLO("style", 2, func() *wire.Schema { return CollectionCollectionStylePbSchema }),
	)

	// CollectionCollectionAnchorPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionAnchorPbSchema = wire.NewSchema("CollectionAnchorPb",
		wire.F("text", 1, wire.String),
		wire.F("url", 2, wire.String),
	)

	// CollectionCollectionStylePbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionStylePbSchema = wire.NewSchema("CollectionStylePb",
		wire.F("style1", 1, wire.String),
		wire.F("style2", 2, wire.String),
		wire.F("style3", 3, wire.String),
		wire.F("style4", 4, wire.String),
	)

	// CollectionCollectionAuthorReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionAuthorReqPbSchema = wire.NewSchema("CollectionAuthorReqPb",
		wire.O("type", 1, wire.Int32),
		wire.O("numId", 2, wire.Int64),
		wire.O("strId", 3, wire.String),
		wire.O("groupId", 4, wire.Int64),
		wire.O("groupName", 5, wire.String),
		wire.O("uid", 6, wire.String),
	)

	// CollectionCollectionPicInfoReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionPicInfoReqPbSchema = wire.NewSchema("CollectionPicInfoReqPb",
		wire.O("uri", 1, wire.String),
		wire.O("md5", 2, wire.Bytes),
		wire.O("sha1", 3, wire.Bytes),
		wire.O("name", 4, wire.String),
		wire.O("note", 5, wire.String),
		wire.O("width", 6, wire.Int32),
		wire.O("height", 7, wire.Int32),
		wire.O("size", 8, wire.Int32),
		wire.O("type", 9, wire.Int32),
		wire.MLO("owner", 10, func() *wire.Schema { return CollectionCollectionAuthorReqPbSchema }),
		wire.O("picId", 11, wire.String),
	)

	// CollectionCollectionCommonInfoReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionCommonInfoReqPbSchema = wire.NewSchema("CollectionCommonInfoReqPb",
		wire.O("bid", 1, wire.Int32),
		wire.O("category", 2, wire.Int32),
		wire.ML("author", 3, func() *wire.Schema { return CollectionCollectionAuthorReqPbSchema }),
		wire.O("createTime", 4, wire.Int64),
		wire.O("collectTime", 5, wire.Int64),
		wire.O("bizKey", 6, wire.String),
		wire.R("bizDataList", 7, wire.String),
		wire.O("customGroupId", 9, wire.Int32),
		wire.O("flag", 10, wire.Int32),
		wire.O("qzoneUgcKey", 507, wire.String),
	)

	// CollectionCollectionTextSummaryReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionTextSummaryReqPbSchema = wire.NewSchema("CollectionTextSummaryReqPb",
		wire.O("brief", 1, wire.String),
		wire.O("hasEmoji", 2, wire.Bool),
	)

	// CollectionCollectionLinkSummaryReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionLinkSummaryReqPbSchema = wire.NewSchema("CollectionLinkSummaryReqPb",
		wire.O("url", 1, wire.String),
		wire.O("title", 2, wire.String),
		wire.O("publisher", 3, wire.String),
		wire.O("brief", 4, wire.String),
		wire.MRL("picList", 5, func() *wire.Schema { return CollectionCollectionPicInfoReqPbSchema }),
		wire.O("type", 6, wire.Int32),
		wire.O("resourceUrl", 7, wire.String),
	)

	// CollectionCollectionGallerySummaryReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionGallerySummaryReqPbSchema = wire.NewSchema("CollectionGallerySummaryReqPb",
		wire.MRL("picList", 1, func() *wire.Schema { return CollectionCollectionPicInfoReqPbSchema }),
		wire.O("notes", 2, wire.String),
	)

	// CollectionCollectionAudioSummaryReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionAudioSummaryReqPbSchema = wire.NewSchema("CollectionAudioSummaryReqPb",
		wire.O("duration", 1, wire.Int32),
		wire.O("stt", 2, wire.String),
		wire.O("note", 3, wire.String),
	)

	// CollectionCollectionVideoSummaryReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionVideoSummaryReqPbSchema = wire.NewSchema("CollectionVideoSummaryReqPb",
		wire.O("title", 1, wire.String),
		wire.O("duration", 2, wire.Int32),
		wire.O("format", 3, wire.Int32),
		wire.O("category", 10, wire.Int32),
		wire.O("previewType", 20, wire.Int32),
		wire.MLO("previewPicInfo", 21, func() *wire.Schema { return CollectionCollectionPicInfoReqPbSchema }),
		wire.O("storeType", 30, wire.Int32),
		wire.MLO("storeFileInfo", 31, func() *wire.Schema { return CollectionCollectionFileInfoReqPbSchema }),
	)

	// CollectionCollectionFileSummaryReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionFileSummaryReqPbSchema = wire.NewSchema("CollectionFileSummaryReqPb",
		wire.MLO("fileInfo", 1, func() *wire.Schema { return CollectionCollectionFileInfoReqPbSchema }),
		wire.MLO("srcFileInfo", 2, func() *wire.Schema { return CollectionCollectionFileInfoReqPbSchema }),
	)

	// CollectionCollectionLocationSummaryReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionLocationSummaryReqPbSchema = wire.NewSchema("CollectionLocationSummaryReqPb",
		wire.O("name", 1, wire.String),
		wire.O("latitude", 2, wire.Double),
		wire.O("longitude", 3, wire.Double),
		wire.O("altitude", 4, wire.Double),
		wire.O("address", 5, wire.String),
		wire.O("note", 6, wire.String),
	)

	// CollectionCollectionRichMediaSummaryReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionRichMediaSummaryReqPbSchema = wire.NewSchema("CollectionRichMediaSummaryReqPb",
		wire.O("title", 1, wire.String),
		wire.O("subTitle", 2, wire.String),
		wire.O("brief", 3, wire.String),
		wire.MRL("picList", 4, func() *wire.Schema { return CollectionCollectionPicInfoReqPbSchema }),
		wire.O("contentType", 5, wire.Int32),
		wire.O("originalUri", 6, wire.String),
		wire.O("publisher", 7, wire.String),
		wire.O("richMediaVersion", 8, wire.Int32),
	)

	// CollectionCollectionSummaryReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionSummaryReqPbSchema = wire.NewSchema("CollectionSummaryReqPb",
		wire.MLO("textSummary", 1, func() *wire.Schema { return CollectionCollectionTextSummaryReqPbSchema }),
		wire.MLO("linkSummary", 2, func() *wire.Schema { return CollectionCollectionLinkSummaryReqPbSchema }),
		wire.MLO("gallerySummary", 3, func() *wire.Schema { return CollectionCollectionGallerySummaryReqPbSchema }),
		wire.MLO("audioSummary", 4, func() *wire.Schema { return CollectionCollectionAudioSummaryReqPbSchema }),
		wire.MLO("videoSummary", 5, func() *wire.Schema { return CollectionCollectionVideoSummaryReqPbSchema }),
		wire.MLO("fileSummary", 6, func() *wire.Schema { return CollectionCollectionFileSummaryReqPbSchema }),
		wire.MLO("locationSummary", 7, func() *wire.Schema { return CollectionCollectionLocationSummaryReqPbSchema }),
		wire.MLO("richMediaSummary", 8, func() *wire.Schema { return CollectionCollectionRichMediaSummaryReqPbSchema }),
	)

	// CollectionCollectionInfoReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionInfoReqPbSchema = wire.NewSchema("CollectionInfoReqPb",
		wire.O("cid", 1, wire.String),
		wire.O("type", 2, wire.Int32),
		wire.O("status", 3, wire.Int32),
		wire.ML("author", 4, func() *wire.Schema { return CollectionCollectionAuthorReqPbSchema }),
		wire.O("bid", 5, wire.Int32),
		wire.O("subBid", 6, wire.Int32),
		wire.O("ext", 7, wire.String),
		wire.O("category", 8, wire.Int32),
		wire.O("createTime", 9, wire.Int64),
		wire.O("collectTime", 10, wire.Int64),
		wire.O("modifyTime", 11, wire.Int64),
		wire.O("sequence", 12, wire.Int64),
		wire.O("bizKey", 13, wire.String),
		wire.R("bizDataList", 14, wire.String),
		wire.MLO("summary", 15, func() *wire.Schema { return CollectionCollectionSummaryReqPbSchema }),
		wire.O("isFavorite", 16, wire.Bool),
		wire.O("extTime", 17, wire.Int64),
		wire.O("shareUrl", 18, wire.String),
		wire.O("shareStatus", 19, wire.Int32),
		wire.O("customGroupId", 20, wire.Int32),
		wire.O("securityBeat", 21, wire.Int32),
		wire.O("qzoneUgcKey", 506, wire.String),
	)

	// CollectionCollectionTextContentReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionTextContentReqPbSchema = wire.NewSchema("CollectionTextContentReqPb",
		wire.O("data", 1, wire.String),
		wire.O("hasEmoji", 2, wire.Bool),
	)

	// CollectionCollectionAudioContentReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionAudioContentReqPbSchema = wire.NewSchema("CollectionAudioContentReqPb",
		wire.O("data", 1, wire.Bytes),
	)

	// CollectionCollectionEmptyContentReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionEmptyContentReqPbSchema = wire.NewSchema("CollectionEmptyContentReqPb")

	// CollectionCollectionRichMediaContentReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionRichMediaContentReqPbSchema = wire.NewSchema("CollectionRichMediaContentReqPb",
		wire.O("rawData", 2, wire.String),
		wire.R("bizDataList", 3, wire.String),
		wire.MRL("picList", 4, func() *wire.Schema { return CollectionCollectionPicInfoReqPbSchema }),
		wire.MRL("fileList", 5, func() *wire.Schema { return CollectionCollectionFileInfoReqPbSchema }),
	)

	// CollectionCollectionContentReqPbSchema is ported from kt:CollectionDataProto.kt.
	CollectionCollectionContentReqPbSchema = wire.NewSchema("CollectionContentReqPb",
		wire.MLO("textContent", 1, func() *wire.Schema { return CollectionCollectionTextContentReqPbSchema }),
		wire.MLO("audioContent", 4, func() *wire.Schema { return CollectionCollectionAudioContentReqPbSchema }),
		wire.MLO("locationContent", 7, func() *wire.Schema { return CollectionCollectionEmptyContentReqPbSchema }),
		wire.MLO("richMediaContent", 8, func() *wire.Schema { return CollectionCollectionRichMediaContentReqPbSchema }),
	)

}
