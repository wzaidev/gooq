// Code generated from Acidify 2.0 collection protobuf declarations; request scalars use optional presence.
// Source: kt:collection/WeiyunCollectorProto.kt
package schemas

import "github.com/wzaidev/gooq/wire"

var (
	CollectionWeiyunMsgHeadReqSchema          *wire.Schema
	CollectionWeiyunMsgHeadRspSchema          *wire.Schema
	CollectionWeiyunMsgBodyReqSchema          *wire.Schema
	CollectionWeiyunMsgBodyRspSchema          *wire.Schema
	CollectionWeiyunReqMsgBodySchema          *wire.Schema
	CollectionWeiyunRspMsgBodySchema          *wire.Schema
	CollectionGetCollectionListReqSchema      *wire.Schema
	CollectionGetCollectionListRspSchema      *wire.Schema
	CollectionGetCollectionContentReqSchema   *wire.Schema
	CollectionGetCollectionContentRspSchema   *wire.Schema
	CollectionGetCollectionFullInfoReqSchema  *wire.Schema
	CollectionGetCollectionFullInfoRspSchema  *wire.Schema
	CollectionCollectionFullInfoEntryPbSchema *wire.Schema
	CollectionApplyDownloadFileReqSchema      *wire.Schema
	CollectionApplyDownloadFileRspSchema      *wire.Schema
	CollectionDownloadControlPbSchema         *wire.Schema
	CollectionGetCollectorUserInfoReqSchema   *wire.Schema
	CollectionGetCollectorUserInfoRspSchema   *wire.Schema
	CollectionGetCustomGroupReqSchema         *wire.Schema
	CollectionGetCustomGroupRspSchema         *wire.Schema
	CollectionCollectionCustomGroupPbSchema   *wire.Schema
	CollectionGetCollectionGroupListReqSchema *wire.Schema
	CollectionGetCollectionGroupListRspSchema *wire.Schema
	CollectionCollectionGroupMappingPbSchema  *wire.Schema
	CollectionDelCollectionReqSchema          *wire.Schema
	CollectionDelCollectionRspSchema          *wire.Schema
	CollectionAddRichMediaCollectionReqSchema *wire.Schema
	CollectionAddRichMediaCollectionRspSchema *wire.Schema
	CollectionModCollectionReqSchema          *wire.Schema
	CollectionModCollectionRspSchema          *wire.Schema
)

func init() {
	// CollectionWeiyunMsgHeadReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionWeiyunMsgHeadReqSchema = wire.NewSchema("WeiyunMsgHeadReq",
		wire.O("uin", 1, wire.Int64),
		wire.O("seq", 2, wire.Int32),
		wire.O("type", 3, wire.Int32),
		wire.O("cmd", 4, wire.Int32),
		wire.O("appId", 5, wire.Int32),
		wire.O("version", 6, wire.Int32),
		wire.O("netType", 7, wire.Int32),
		wire.O("loginType", 10, wire.Int32),
		wire.O("loginKey", 11, wire.String),
		wire.O("majorVersion", 14, wire.Int32),
		wire.O("minorVersion", 15, wire.Int32),
	)

	// CollectionWeiyunMsgHeadRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionWeiyunMsgHeadRspSchema = wire.NewSchema("WeiyunMsgHeadRsp",
		wire.F("retCode", 101, wire.Int32),
		wire.F("retMsg", 102, wire.String),
		wire.F("promptMsg", 103, wire.String),
	)

	// CollectionWeiyunMsgBodyReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionWeiyunMsgBodyReqSchema = wire.NewSchema("WeiyunMsgBodyReq",
		wire.ML("reqMsgBody", 1, func() *wire.Schema { return CollectionWeiyunReqMsgBodySchema }),
	)

	// CollectionWeiyunMsgBodyRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionWeiyunMsgBodyRspSchema = wire.NewSchema("WeiyunMsgBodyRsp",
		wire.MLO("rspMsgBody", 2, func() *wire.Schema { return CollectionWeiyunRspMsgBodySchema }),
	)

	// CollectionWeiyunReqMsgBodySchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionWeiyunReqMsgBodySchema = wire.NewSchema("WeiyunReqMsgBody",
		wire.MLO("getCollectionList", 20000, func() *wire.Schema { return CollectionGetCollectionListReqSchema }),
		wire.MLO("getCollectionContent", 20001, func() *wire.Schema { return CollectionGetCollectionContentReqSchema }),
		wire.MLO("delCollection", 20002, func() *wire.Schema { return CollectionDelCollectionReqSchema }),
		wire.MLO("addRichMediaCollection", 20009, func() *wire.Schema { return CollectionAddRichMediaCollectionReqSchema }),
		wire.MLO("modCollection", 20012, func() *wire.Schema { return CollectionModCollectionReqSchema }),
		wire.MLO("getCollectionFullInfo", 20013, func() *wire.Schema { return CollectionGetCollectionFullInfoReqSchema }),
		wire.MLO("applyDownloadFile", 20014, func() *wire.Schema { return CollectionApplyDownloadFileReqSchema }),
		wire.MLO("getUserInfo", 20020, func() *wire.Schema { return CollectionGetCollectorUserInfoReqSchema }),
		wire.MLO("getCustomGroup", 20021, func() *wire.Schema { return CollectionGetCustomGroupReqSchema }),
		wire.MLO("getCollectionGroupList", 20026, func() *wire.Schema { return CollectionGetCollectionGroupListReqSchema }),
	)

	// CollectionWeiyunRspMsgBodySchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionWeiyunRspMsgBodySchema = wire.NewSchema("WeiyunRspMsgBody",
		wire.MLO("getCollectionList", 20000, func() *wire.Schema { return CollectionGetCollectionListRspSchema }),
		wire.MLO("getCollectionContent", 20001, func() *wire.Schema { return CollectionGetCollectionContentRspSchema }),
		wire.MLO("delCollection", 20002, func() *wire.Schema { return CollectionDelCollectionRspSchema }),
		wire.MLO("addRichMediaCollection", 20009, func() *wire.Schema { return CollectionAddRichMediaCollectionRspSchema }),
		wire.MLO("modCollection", 20012, func() *wire.Schema { return CollectionModCollectionRspSchema }),
		wire.MLO("getCollectionFullInfo", 20013, func() *wire.Schema { return CollectionGetCollectionFullInfoRspSchema }),
		wire.MLO("applyDownloadFile", 20014, func() *wire.Schema { return CollectionApplyDownloadFileRspSchema }),
		wire.MLO("getUserInfo", 20020, func() *wire.Schema { return CollectionGetCollectorUserInfoRspSchema }),
		wire.MLO("getCustomGroup", 20021, func() *wire.Schema { return CollectionGetCustomGroupRspSchema }),
		wire.MLO("getCollectionGroupList", 20026, func() *wire.Schema { return CollectionGetCollectionGroupListRspSchema }),
	)

	// CollectionGetCollectionListReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCollectionListReqSchema = wire.NewSchema("GetCollectionListReq",
		wire.O("type", 1, wire.Int32),
		wire.O("category", 2, wire.Int32),
		wire.O("filter", 3, wire.Int32),
		wire.O("startTime", 4, wire.Int64),
		wire.O("orderType", 5, wire.Int32),
		wire.O("endTime", 6, wire.Int64),
		wire.O("count", 7, wire.Int32),
		wire.O("reqSource", 8, wire.Int32),
		wire.O("status", 9, wire.Int32),
	)

	// CollectionGetCollectionListRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCollectionListRspSchema = wire.NewSchema("GetCollectionListRsp",
		wire.MRL("items", 1, func() *wire.Schema { return CollectionCollectionInfoPbSchema }),
		wire.F("totalCount", 2, wire.Int32),
		wire.F("result", 3, wire.Int32),
	)

	// CollectionGetCollectionContentReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCollectionContentReqSchema = wire.NewSchema("GetCollectionContentReq",
		wire.R("cidList", 1, wire.String),
	)

	// CollectionGetCollectionContentRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCollectionContentRspSchema = wire.NewSchema("GetCollectionContentRsp",
		wire.MRL("contents", 1, func() *wire.Schema { return CollectionCollectionContentPbSchema }),
	)

	// CollectionGetCollectionFullInfoReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCollectionFullInfoReqSchema = wire.NewSchema("GetCollectionFullInfoReq",
		wire.R("cidList", 1, wire.String),
	)

	// CollectionGetCollectionFullInfoRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCollectionFullInfoRspSchema = wire.NewSchema("GetCollectionFullInfoRsp",
		wire.MRL("entries", 1, func() *wire.Schema { return CollectionCollectionFullInfoEntryPbSchema }),
	)

	// CollectionCollectionFullInfoEntryPbSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionCollectionFullInfoEntryPbSchema = wire.NewSchema("CollectionFullInfoEntryPb",
		wire.MLO("info", 1, func() *wire.Schema { return CollectionCollectionInfoPbSchema }),
		wire.MLO("content", 2, func() *wire.Schema { return CollectionCollectionContentPbSchema }),
	)

	// CollectionApplyDownloadFileReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionApplyDownloadFileReqSchema = wire.NewSchema("ApplyDownloadFileReq",
		wire.O("cid", 1, wire.String),
		wire.ML("fileInfo", 2, func() *wire.Schema { return CollectionCollectionFileInfoReqPbSchema }),
		wire.O("needThumb", 3, wire.Bool),
	)

	// CollectionApplyDownloadFileRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionApplyDownloadFileRspSchema = wire.NewSchema("ApplyDownloadFileRsp",
		wire.ON("downloadEncryptUrl", 1),
		wire.F("downloadIp", 2, wire.String),
		wire.F("downloadPort", 3, wire.Int32),
		wire.F("cookieName", 4, wire.String),
		wire.F("cookieValue", 5, wire.String),
		wire.MLO("downloadControl", 6, func() *wire.Schema { return CollectionDownloadControlPbSchema }),
		wire.F("httpsDownloadHost", 7, wire.String),
		wire.F("httpsDownloadPort", 8, wire.Int32),
	)

	// CollectionDownloadControlPbSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionDownloadControlPbSchema = wire.NewSchema("DownloadControlPb",
		wire.F("allowDownload", 1, wire.Int32),
		wire.F("flag2", 2, wire.Int32),
		wire.F("flag3", 3, wire.Int32),
		wire.F("message", 4, wire.String),
	)

	// CollectionGetCollectorUserInfoReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCollectorUserInfoReqSchema = wire.NewSchema("GetCollectorUserInfoReq",
		wire.O("flag", 1, wire.Int32),
	)

	// CollectionGetCollectorUserInfoRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCollectorUserInfoRspSchema = wire.NewSchema("GetCollectorUserInfoRsp",
		wire.F("totalSpace", 1, wire.Int64),
		wire.F("usedSpace", 2, wire.Int64),
	)

	// CollectionGetCustomGroupReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCustomGroupReqSchema = wire.NewSchema("GetCustomGroupReq",
		wire.O("modifyGroupIdTime", 1, wire.Int32),
		wire.O("modifyGroupTime", 2, wire.Int32),
	)

	// CollectionGetCustomGroupRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCustomGroupRspSchema = wire.NewSchema("GetCustomGroupRsp",
		wire.F("flag1", 1, wire.Int32),
		wire.F("modifyGroupTime", 2, wire.Int32),
		wire.F("modifyGroupIdTime", 3, wire.Int32),
		wire.MRL("groups", 4, func() *wire.Schema { return CollectionCollectionCustomGroupPbSchema }),
		wire.F("flag5", 5, wire.Int32),
	)

	// CollectionCollectionCustomGroupPbSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionCollectionCustomGroupPbSchema = wire.NewSchema("CollectionCustomGroupPb",
		wire.F("groupId", 1, wire.Int32),
		wire.F("name", 2, wire.String),
		wire.F("createTime", 3, wire.Int32),
		wire.F("modifyTime", 4, wire.Int32),
		wire.F("totalCount", 5, wire.Int32),
	)

	// CollectionGetCollectionGroupListReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCollectionGroupListReqSchema = wire.NewSchema("GetCollectionGroupListReq",
		wire.O("startTime", 1, wire.Int32),
		wire.O("flag", 2, wire.Int32),
		wire.O("count", 3, wire.Int32),
	)

	// CollectionGetCollectionGroupListRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionGetCollectionGroupListRspSchema = wire.NewSchema("GetCollectionGroupListRsp",
		wire.MRL("items", 1, func() *wire.Schema { return CollectionCollectionGroupMappingPbSchema }),
		wire.F("nextTime", 2, wire.Int32),
		wire.F("hasMore", 3, wire.Int32),
	)

	// CollectionCollectionGroupMappingPbSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionCollectionGroupMappingPbSchema = wire.NewSchema("CollectionGroupMappingPb",
		wire.F("cid", 1, wire.String),
		wire.F("groupId", 2, wire.Int32),
		wire.F("modifyTime", 3, wire.Int32),
	)

	// CollectionDelCollectionReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionDelCollectionReqSchema = wire.NewSchema("DelCollectionReq",
		wire.R("cidList", 1, wire.String),
	)

	// CollectionDelCollectionRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionDelCollectionRspSchema = wire.NewSchema("DelCollectionRsp",
		wire.R("results", 1, wire.Int32),
	)

	// CollectionAddRichMediaCollectionReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionAddRichMediaCollectionReqSchema = wire.NewSchema("AddRichMediaCollectionReq",
		wire.ML("commonInfo", 1, func() *wire.Schema { return CollectionCollectionCommonInfoReqPbSchema }),
		wire.ML("richMediaSummary", 2, func() *wire.Schema { return CollectionCollectionRichMediaSummaryReqPbSchema }),
		wire.ML("richMediaContent", 3, func() *wire.Schema { return CollectionCollectionRichMediaContentReqPbSchema }),
		wire.O("needShareUrl", 4, wire.Bool),
	)

	// CollectionAddRichMediaCollectionRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionAddRichMediaCollectionRspSchema = wire.NewSchema("AddRichMediaCollectionRsp",
		wire.F("cid", 1, wire.String),
		wire.F("modifyTime", 2, wire.Int64),
		wire.F("shareUrl", 3, wire.String),
	)

	// CollectionModCollectionReqSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionModCollectionReqSchema = wire.NewSchema("ModCollectionReq",
		wire.ML("info", 1, func() *wire.Schema { return CollectionCollectionInfoReqPbSchema }),
		wire.ML("content", 2, func() *wire.Schema { return CollectionCollectionContentReqPbSchema }),
	)

	// CollectionModCollectionRspSchema is ported from kt:WeiyunCollectorProto.kt.
	CollectionModCollectionRspSchema = wire.NewSchema("ModCollectionRsp",
		wire.F("modifyTime", 1, wire.Int64),
	)

}
