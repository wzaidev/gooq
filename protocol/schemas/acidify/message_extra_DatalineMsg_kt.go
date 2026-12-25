// Generated from Acidify 2.0 message/extra/DatalineMsg.kt.
// Source: kt:message/extra/DatalineMsg.kt
package schemas

import "github.com/wzaidev/gooq/wire"

var (
	MessageExtraDatalineMsgBodySchema              *wire.Schema
	MessageExtraDatalineMsgBodyHeaderSchema        *wire.Schema
	MessageExtraDatalineMsgBodyActionInfoSchema    *wire.Schema
	MessageExtraDatalineMsgBodyFtnNotifySchema     *wire.Schema
	MessageExtraDatalineMsgBodyNfcNotifySchema     *wire.Schema
	MessageExtraDatalineMsgBodyGenericSubCmdSchema *wire.Schema
	MessageExtraDatalineMsgBodyTextMsgSchema       *wire.Schema
	MessageExtraDatalineMsgBodyTextMsgItemSchema   *wire.Schema
)

func init() {
	// MessageExtraDatalineMsgBodySchema is ported from kt:message/extra/DatalineMsg.kt.
	MessageExtraDatalineMsgBodySchema = wire.NewSchema("DatalineMsgBody",
		wire.F("subCmd", 1, wire.Int32),
		wire.MLO("msgHeader", 2, func() *wire.Schema { return MessageExtraDatalineMsgBodyHeaderSchema }),
		wire.MRL("ftnNotifies", 3, func() *wire.Schema { return MessageExtraDatalineMsgBodyFtnNotifySchema }),
		wire.MRL("nfcNotifies", 4, func() *wire.Schema { return MessageExtraDatalineMsgBodyNfcNotifySchema }),
		wire.MLO("genericSubCmd", 6, func() *wire.Schema { return MessageExtraDatalineMsgBodyGenericSubCmdSchema }),
	)

	// MessageExtraDatalineMsgBodyHeaderSchema is ported from kt:message/extra/DatalineMsg.kt.
	MessageExtraDatalineMsgBodyHeaderSchema = wire.NewSchema("DatalineMsgBody_Header",
		wire.F("srcAppId", 1, wire.Int32),
		wire.F("srcInstId", 2, wire.Int32),
		wire.F("dstAppId", 3, wire.Int32),
		wire.F("dstInstId", 4, wire.Int32),
		wire.F("srcTerType", 9, wire.Int32),
		wire.F("dstTerType", 10, wire.Int32),
	)

	// MessageExtraDatalineMsgBodyActionInfoSchema is ported from kt:message/extra/DatalineMsg.kt.
	MessageExtraDatalineMsgBodyActionInfoSchema = wire.NewSchema("DatalineMsgBody_ActionInfo",
		wire.F("serviceName", 1, wire.String),
		wire.ON("buf", 2),
	)

	// MessageExtraDatalineMsgBodyFtnNotifySchema is ported from kt:message/extra/DatalineMsg.kt.
	MessageExtraDatalineMsgBodyFtnNotifySchema = wire.NewSchema("DatalineMsgBody_FtnNotify",
		wire.F("sessionId", 1, wire.Int64),
		wire.F("fileName", 2, wire.String),
		wire.F("fileIndex", 3, wire.String),
		wire.ON("fileMd5", 4),
		wire.ON("fileKey", 5),
		wire.F("fileLen", 6, wire.Int64),
		wire.F("groupId", 9, wire.Int32),
		wire.F("groupSize", 10, wire.Int32),
		wire.F("groupCurIndex", 11, wire.Int32),
		wire.MLO("actionInfo", 20, func() *wire.Schema { return MessageExtraDatalineMsgBodyActionInfoSchema }),
		wire.F("batchId", 21, wire.Int32),
		wire.F("groupFlag", 22, wire.Int32),
	)

	// MessageExtraDatalineMsgBodyNfcNotifySchema is ported from kt:message/extra/DatalineMsg.kt.
	MessageExtraDatalineMsgBodyNfcNotifySchema = wire.NewSchema("DatalineMsgBody_NfcNotify",
		wire.F("sessionId", 1, wire.Int64),
		wire.F("fileName", 2, wire.String),
		wire.ON("fileMd5", 3),
		wire.F("fixed32Ip", 4, wire.Fixed32),
		wire.F("port", 5, wire.Int32),
		wire.ON("urlNotify", 6),
		wire.ON("tokenKey", 7),
		wire.F("fileLen", 8, wire.Int64),
		wire.F("groupId", 11, wire.Int32),
		wire.F("groupSize", 12, wire.Int32),
		wire.F("groupCurIndex", 13, wire.Int32),
		wire.MLO("actionInfo", 20, func() *wire.Schema { return MessageExtraDatalineMsgBodyActionInfoSchema }),
	)

	// MessageExtraDatalineMsgBodyGenericSubCmdSchema is ported from kt:message/extra/DatalineMsg.kt.
	MessageExtraDatalineMsgBodyGenericSubCmdSchema = wire.NewSchema("DatalineMsgBody_GenericSubCmd",
		wire.F("sessionId", 1, wire.Int64),
		wire.F("size", 2, wire.Int32),
		wire.F("index", 3, wire.Int32),
		wire.F("type", 4, wire.Int32),
		wire.MLO("textMsg", 5, func() *wire.Schema { return MessageExtraDatalineMsgBodyTextMsgSchema }),
	)

	// MessageExtraDatalineMsgBodyTextMsgSchema is ported from kt:message/extra/DatalineMsg.kt.
	MessageExtraDatalineMsgBodyTextMsgSchema = wire.NewSchema("DatalineMsgBody_TextMsg",
		wire.MRL("items", 1, func() *wire.Schema { return MessageExtraDatalineMsgBodyTextMsgItemSchema }),
	)

	// MessageExtraDatalineMsgBodyTextMsgItemSchema is ported from kt:message/extra/DatalineMsg.kt.
	MessageExtraDatalineMsgBodyTextMsgItemSchema = wire.NewSchema("DatalineMsgBody_TextMsg_Item",
		wire.ON("text", 2),
	)

}
