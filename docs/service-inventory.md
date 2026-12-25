# 服务源目录 → Go 实现映射

> 状态以当前测试为准。`protocol/schemas` 的逐消息/字段映射另见 `schema-inventory.json`。

| 源目录 | Go 实现 | 状态 |
|---|---|---|
| `acidify-core/.../internal/context/PacketContext.kt` | `protocol/system/{sso,session,transport,pending,recent_push,heartbeat}.go` | 完成并有 net.Pipe/Race |
| `internal/context/TicketContext.kt` | `ticket/`、`client/contexts.go`、`client/androidlogin/contexts.go` | 完成并有 httptest |
| `internal/service/system` | `protocol/service/system`、`protocol/system/online.go` | 完成 |
| `internal/service/friend` | `protocol/service/friend`、`client/contacts.go` | 完成 |
| `internal/service/group` | `protocol/service/group`、`client/groups.go` | 完成 |
| `internal/service/message` | `protocol/service/message`、`client/messages.go` | 完成 |
| `internal/service/file` | `protocol/service/file`、`client/files.go` | 完成 |
| `internal/crypto/{tea,ecdh,aes,pow}` | `crypto/{tea,ecdh,aesgcm,pow}` | 完成并有独立向量 |
| `internal/tlv` | `protocol/tlv` | 完成并有边界测试 |
| `common/{AppInfo,SessionStore,SignProvider}` | `common/`、`common/sign/` | 完成 PC 与 legacy |
| `common/android` | `common/android`、`common/sign/android` | 完成 Phone/Pad/Harmony |
| `LoginOps.kt`（PC） | `client/login` | 完成 QR/NTLogin/KeyExchange/renewal |
| `LoginOps.kt`（Android） | `client/androidlogin/{login,renewal,wtlogin}.go` | 完成 password/captcha/SMS/renewal |
| `message/` | `message/`、`client/messages.go` | 全部 incoming factory 与公开操作 |
| `event/` | `event/`、`client/events.go`、`client/androidlogin/events.go` | 完整 MsgPush/Kick |
| `internal/context/HighwayContext.kt` | `highway/`、`client/media.go`、`client/files.go` | 分块/MD5/取消与业务组合 |
| `internal/context/FlashTransferContext.kt` | `flash/` | 两遍 SHA1、sliceupload、分享/下载/管理 |
| `SnowLuma/protocol/src/oidb-service.ts` | `protocol/ext/{oidb,context,service,registry}.go` | 通用运行时完成 |
| `SnowLuma/protocol/src/oidb-services` | `protocol/ext/` | 114 个可调用服务；helper-only 单列 |
| `SnowLuma/protocol/src/web` | `web/` | 独立 Web 与 fixtures |
| PC 公开 Bot API | `client/`、`cmd/acidify-go` | 完整上线、消息、媒体、文件、Web、事件 |
| Android 公开 Bot API | `client/androidlogin`、`cmd/acidify-android` | 登录/续约/公开操作与事件均已实现并测试 |

## 计数边界

- Schema：160 个源文件、1,142 个源消息、4,393 个字段。
- SnowLuma 扩展：79 个基础服务 + 20 个 group-file + 13 个 flash-transfer + 2 个 web = **114 个可调用服务**。
- `group-file/ntv2-download.ts` 是纯 helper，不注册为服务；不会为了数量匹配而创建假 API。
- Android 签名表：508 个 `signRequiredCommand`，直接从 `KuromeClient.kt` 生成并计数校验。
