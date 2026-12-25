// Generated from Acidify 2.0 qzone protobuf declarations; request scalars use optional presence.
// Source: kt:qzone/QWeb.kt
package schemas

import "github.com/wzaidev/gooq/wire"

var (
	QzoneQWebReqSchema             *wire.Schema
	QzoneQWebReqExtInfoEntrySchema *wire.Schema
	QzoneQWebRspSchema             *wire.Schema
)

func init() {
	// QzoneQWebReqExtInfoEntrySchema is the synthetic map entry for QWebReq.extInfo.
	QzoneQWebReqExtInfoEntrySchema = wire.NewSchema("QWebReq_ExtInfoEntry",
		wire.F("key", 1, wire.String),
		wire.F("value", 2, wire.String),
	)

	// QzoneQWebReqSchema is ported from kt:QWeb.kt.
	QzoneQWebReqSchema = wire.NewSchema("QWebReq",
		wire.O("seq", 1, wire.Int64),
		wire.O("qua", 2, wire.String),
		wire.O("busiBuff", 4, wire.Bytes),
		wire.O("traceId", 5, wire.String),
		wire.MRL("extInfo", 10, func() *wire.Schema { return QzoneQWebReqExtInfoEntrySchema }),
	)

	// QzoneQWebRspSchema is ported from kt:QWeb.kt.
	QzoneQWebRspSchema = wire.NewSchema("QWebRsp",
		wire.F("seq", 1, wire.Int64),
		wire.F("retCode", 2, wire.Int64),
		wire.ON("errMsg", 3),
		wire.ON("busiBuff", 4),
	)

}
