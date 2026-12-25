# Go 移植覆盖清单（2026-12-08）

> 状态：持续开发，尚未完整交付。本文只记录已有代码与离线证据，不代表真实 QQ 账号验收已经完成。

## 已完成 Schema 与基础协议

- 全量生成 160 个源文件、1,142 个源消息、4,393 个字段；清单：`docs/schema-inventory.json`。
- `binary`：大端、长度前缀、TLV、SSO 帧边界。
- `wire`：标量/嵌套/repeated/packed/optional、未知字段、递归与并发安全延迟引用。
- `crypto/tea`：QQ 非标准 TEA 状态机。
- `crypto/ecdh`：secp192k1、prime256v1、点验证和共享密钥。
- `crypto/aesgcm`：12 字节 IV 的 `iv || ciphertext || tag`。
- `crypto/pow`：登录 PoW 与 TLV548。
- `protocol/tlv`：PC、二维码和 Android TLV 构建及计数边界。

## 已完成 SSO 与上线主体

- `protocol/system`：协议 12/13 固定字节编码、三种加密、zlib 响应、错误解码。
- `Session`：串行写、pending、重复序列拒绝、乱序响应、取消、断连、2048 推送去重。
- `Transport`：1s→30s 退避、在线恢复、旧会话隔离、动态票据、续约、关闭。
- 心跳：立即 Alive、10s 调度、27 次完整心跳、服务错误离线回调。
- 上线服务：PC Register/UnRegister、Android SsoInfoSync、Alive/Heartbeat。
- 上线后初始化：ClientKey→SKey、PSKey、CSRF、Cookie、Highway `servers[1][0]`。
- `client.PCClient`：动态 SessionStore、SignProvider、原始 sendPacket、Online/Offline。
- 假 TCP 服务端已实际覆盖 Register→ClientKey→HighwayInfo→Alive→UnRegister。

## 已完成公共模型与 Service

- `common`：全部 PC AppInfo、SessionStore、Kotlin 兼容 JSON 数字字节数组。
- `common/sign`：PC 现代/legacy 签名及 526 条白名单。
- `common/android`：Phone/Pad/Harmony 与 legacy 模型、AndroidSessionStore。
- `common/sign/android`：sign/energy/debugXwid/registerDevice 与一次性重注册重试。
- `protocol/service`：显式默认 D2Auth+WithD2Key+msgType32、签名策略、序列、OIDB 和原始入口。
- `protocol/service/system`：用户资料、ClientKey、PSKey、Pins、Profile、Face、HighwayInfo。
- `protocol/service/friend`：好友分页、普通/风险请求、点赞、删除、请求处理。
- `protocol/service/group`：17 个群服务族及全部分页/变更变体。
- `protocol/service/message`：发送、历史、撤回、已读、长消息和 gzip。
- `protocol/service/file`：14 个文件服务及列表分页、广播。
- `protocol/tlv`、`logging`、`retry`、`ticket` 均有独立测试。

## 已完成消息、实体与 Highway 基础

- `message`：公开消息段模型、builder、全部 incoming factory、嵌套转发、媒体元数据。
- `client` 消息操作：文本发送、历史、回复依赖、撤回、已读、转发上传/接收。
- `entity`：并发合并刷新、保留实体指针、顺序、失败回退、群主/成员绑定。
- `client` 身份与实体：UIN↔UID 缓存、好友/群/成员缓存与操作。
- `highway`：1 MiB 分块、可自定义块大小、逐块 MD5、帧/响应校验、1200s 默认超时和取消。
- `common/media` 与 `protocol/service/media` 全部 12 个上传/下载服务及真实 Highway 组合。
- PC/Android 登录与续约、完整签名命令、SessionStoreUpdatedEvent 和可执行入口。
- 完整 MsgPush、公开事件、实体缓存变更及 PC/Android 事件循环。
- SnowLuma 扩展 OIDB 114 个可调用服务；helper-only 文件不注册为伪服务。
- 独立 Web：QZone、收藏、公告、相册、精华、签到、装扮等及 PC/Android Cookie 装配。
- `cmd/acidify-go` 与 `cmd/acidify-android` 完整登录、持久化、信号退出和 UnRegister 生命周期。

## 此前组合修正（最终状态以逐文件审计为准）

- Android 主视频 FlashTransfer 与公告/精华 Web 已接入并通过 loopback/httptest。
- 全仓库 `go test ./...` 和 `go test -race ./...` 已全部通过；两个可执行入口均构建成功。
- Windows x64 已用固定版本 ffmpeg/ffprobe 和合成短 PCM/WAV 完成真实 NT SILK 编码、解码、时长、采样率、通道、失败、取消及清理验收；证据与工具 hash 见 `ntsilk-acceptance.md`。

## 尚待完成

- 真实账号验收；需要测试账号及手动二维码/验证码流程。离线测试和本地 NT SILK 转码不能替代线上登录、消息、媒体、MsgInfo、接收端播放和 Web 验证。

离线矩阵已完成：579 mapped、0 partial、0 missing、4 helper-only excluded；最终全量测试、Race、vet、gofmt 和两端构建已通过。

## 已完成的对照实验

- 临时 Kotlinx 项目实际输出 `0a001a020a00` 和 `0a0012001a020a00`，证明非空默认 ByteArray 与空消息均保留。
- 生成器现以 `wire.ON` 表达非空 ByteArray 默认值，nullable 仍使用 `wire.O`；富媒体 extension、空 OIDB body 和 pin timestamp golden 已同步修正。
- 全仓库测试、Race、vet 与两端构建均已通过。

## 验证证据

最近实际运行并通过：

```powershell
go test ./... -count=1 -timeout=120s
go vet ./...
```

广泛 Race 回归覆盖 client、common、highway、ticket、retry、protocol/system 和各已完成 Service 包。另对写超时竞态执行了 50 次重复测试。最终仍需在这些变更稳定后再次运行完整 `go test -race ./...`。

## 明确边界

- 未使用 DLL 注入、Hook 或原生 QQ 内存操作。
- 未用空实现、假 URL、假 MsgInfo 或假登录/上传成功填充功能。
- 媒体/回复等未接依赖会返回明确错误，而不是静默成功。
- 独立包测试不等同于全功能或真实 QQ 验收。
