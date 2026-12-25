// Ported from Acidify 2.0 message/extra/ExtSnsFlagChange.kt (multi-body form).
package schemas

import "github.com/wzaidev/gooq/wire"

var (
	MessageExtraExtSnsFlagChangeSchema                               *wire.Schema
	MessageExtraExtSnsFlagChangeBodySchema                           *wire.Schema
	MessageExtraExtSnsFlagDelFriendSchema                            *wire.Schema
	MessageExtraExtSnsFlagChangeConfigurationSchema                  *wire.Schema
	MessageExtraExtSnsFlagChangeConfigurationConfigurationBodySchema *wire.Schema
	MessageExtraExtSnsFlagChangeConfigurationInfoSchema              *wire.Schema
)

func init() {
	MessageExtraExtSnsFlagChangeSchema = wire.NewSchema("ExtSnsFlagChange",
		wire.MRL("bodies", 1, func() *wire.Schema { return MessageExtraExtSnsFlagChangeBodySchema }),
	)
	MessageExtraExtSnsFlagChangeBodySchema = wire.NewSchema("ExtSnsFlagChange_Body",
		wire.F("type", 2, wire.Int32),
		wire.MLO("delFriend", 14, func() *wire.Schema { return MessageExtraExtSnsFlagDelFriendSchema }),
		wire.MLO("configuration", 20, func() *wire.Schema { return MessageExtraExtSnsFlagChangeConfigurationSchema }),
	)
	MessageExtraExtSnsFlagDelFriendSchema = wire.NewSchema("ExtSnsFlagChange_DelFriend",
		wire.R("uids", 1, wire.String),
	)
	MessageExtraExtSnsFlagChangeConfigurationSchema = wire.NewSchema("ExtSnsFlagChange_Configuration",
		wire.MRL("bodies", 1, func() *wire.Schema { return MessageExtraExtSnsFlagChangeConfigurationConfigurationBodySchema }),
	)
	MessageExtraExtSnsFlagChangeConfigurationConfigurationBodySchema = wire.NewSchema("ExtSnsFlagChange_Configuration_ConfigurationBody",
		wire.F("uid", 1, wire.String),
		wire.O("groupUin", 2, wire.Int64),
		wire.F("result", 3, wire.Int32),
		wire.MRL("infos", 400, func() *wire.Schema { return MessageExtraExtSnsFlagChangeConfigurationInfoSchema }),
	)
	MessageExtraExtSnsFlagChangeConfigurationInfoSchema = wire.NewSchema("ExtSnsFlagChange_ConfigurationInfo",
		wire.F("extSnsFlagKey", 1, wire.Int32),
		wire.F("value", 2, wire.Bytes),
	)
}
