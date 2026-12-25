// Generated from Acidify 2.0 misc/Cmd0x346.kt; request scalars use optional presence.
// Source: kt:misc/Cmd0x346.kt
package schemas

import "github.com/wzaidev/gooq/wire"

var (
	MiscCmd0x346ApplyDownloadReqSchema                   *wire.Schema
	MiscCmd0x346ApplyDownloadReqApplyDownloadReqSchema   *wire.Schema
	MiscCmd0x346ApplyDownloadRespSchema                  *wire.Schema
	MiscCmd0x346ApplyDownloadRespApplyDownloadRespSchema *wire.Schema
	MiscCmd0x346ApplyDownloadRespDownloadInfoSchema      *wire.Schema
)

func init() {
	// MiscCmd0x346ApplyDownloadReqSchema is ported from kt:misc/Cmd0x346.kt.
	MiscCmd0x346ApplyDownloadReqSchema = wire.NewSchema("Cmd0x346ApplyDownloadReq",
		wire.O("cmd", 1, wire.Int32),
		wire.O("seq", 2, wire.Int32),
		wire.ML("applyDownloadReq", 14, func() *wire.Schema { return MiscCmd0x346ApplyDownloadReqApplyDownloadReqSchema }),
		wire.O("businessId", 101, wire.Int32),
		wire.O("clientType", 102, wire.Int32),
	)

	// MiscCmd0x346ApplyDownloadReqApplyDownloadReqSchema is ported from kt:misc/Cmd0x346.kt.
	MiscCmd0x346ApplyDownloadReqApplyDownloadReqSchema = wire.NewSchema("Cmd0x346ApplyDownloadReq_ApplyDownloadReq",
		wire.O("uin", 10, wire.Int64),
		wire.O("uuid", 20, wire.Bytes),
		wire.O("ownerType", 30, wire.Int32),
		wire.O("extUinType", 500, wire.Int32),
	)

	// MiscCmd0x346ApplyDownloadRespSchema is ported from kt:misc/Cmd0x346.kt.
	MiscCmd0x346ApplyDownloadRespSchema = wire.NewSchema("Cmd0x346ApplyDownloadResp",
		wire.F("cmd", 1, wire.Int32),
		wire.F("seq", 2, wire.Int32),
		wire.ML("applyDownloadResp", 14, func() *wire.Schema { return MiscCmd0x346ApplyDownloadRespApplyDownloadRespSchema }),
	)

	// MiscCmd0x346ApplyDownloadRespApplyDownloadRespSchema is ported from kt:misc/Cmd0x346.kt.
	MiscCmd0x346ApplyDownloadRespApplyDownloadRespSchema = wire.NewSchema("Cmd0x346ApplyDownloadResp_ApplyDownloadResp",
		wire.F("retCode", 10, wire.Int32),
		wire.F("retMsg", 20, wire.String),
		wire.ML("downloadInfo", 30, func() *wire.Schema { return MiscCmd0x346ApplyDownloadRespDownloadInfoSchema }),
	)

	// MiscCmd0x346ApplyDownloadRespDownloadInfoSchema is ported from kt:misc/Cmd0x346.kt.
	MiscCmd0x346ApplyDownloadRespDownloadInfoSchema = wire.NewSchema("Cmd0x346ApplyDownloadResp_DownloadInfo",
		wire.ON("downloadKey", 10),
		wire.F("downloadIp", 20, wire.String),
		wire.F("downloadDomain", 30, wire.String),
		wire.F("port", 40, wire.Int32),
		wire.F("downloadUrl", 50, wire.String),
		wire.R("downloadIpList", 60, wire.String),
		wire.F("cookie", 70, wire.String),
		wire.F("httpsPort", 80, wire.Int32),
		wire.F("httpsDomain", 90, wire.String),
		wire.F("downloadDns", 110, wire.String),
	)

}
