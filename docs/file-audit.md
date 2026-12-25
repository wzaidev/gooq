# 逐文件移植审计

> 审计原则：每个源文件都要有 Go 实现或有明确排除理由；每个行为都要能由 golden、fake sender、`net.Pipe`、`httptest` 或独立纯函数测试证明。不能仅依据包数量或 `go test ./...` 判断完成。

## 源文件清单

`docs/source-files.tsv` 由工作区直接枚举生成，共 **583 个目标源文件**：

| 来源 | 文件数 | 审计状态 |
|---|---:|---|
| Acidify Kotlin | 368 | 368 mapped，离线证据完成 |
| SnowLuma protocol | 185 | 181 mapped + 4 helper-only 排除 |
| SnowLuma proto-defs | 30 | 30 mapped，Schema 已验证 |
| **合计** | **583** | **579 mapped + 4 excluded；真实验收待执行** |

## 分组审计记录

- [x] Acidify 公共模型、签名、密码学、TLV、登录与续约
- [x] Acidify system/friend/group/message/file/media 服务
- [x] Acidify 消息模型、实体、事件与客户端公开操作
- [x] SnowLuma OIDB 服务、helper、独立 Web、Highway、Dataline、富消息与完整管线
- [x] 最终逐文件遗漏检查、全量测试、Race、vet、gofmt 和两端构建
- [ ] 真实 QQ 账号登录、消息、媒体、MsgInfo、接收端播放及 Web 验收
- [x] Windows x64 合成短 PCM/WAV 的兼容 FFmpeg/NT SILK 真实转码、时长与清理验收，见 `ntsilk-acceptance.md`

## 当前验证证据

- 本轮修改后 `go test ./... -count=1 -timeout=120s`：全部通过。
- `go test -race ./... -count=1 -timeout=120s`：全部通过。
- `go vet ./...`：无输出，退出码 0。
- `go build ./cmd/acidify-go` 与 `go build ./cmd/acidify-android`：均通过。
- `gofmt -l .`：无未格式化文件。
- 真实 QQ 账号登录、消息、媒体和 Web：尚未验收，离线测试不构成真实服务端证明。

## 审计覆盖发现

- Acidify `internal/service` 共 73 个 Kotlin 文件，未发现整个服务缺失；发现的问题主要是默认值、公开组合和 Highway 身份。
- SnowLuma 共 114 个可注册 OIDB 服务，命令/subcommand/uinForm 和 helper 边界完整；发现的问题主要是直接 Parse、票据链和 Web 边界。
- Android 签名命令 508 的计数经复核正确。`Trpc`/`TRPC`、`Get`/`get` 是不同字符串，不是重复项；`TestAndroidSignRequiredCommandsComplete` 已单独运行通过。

## 发现与修正

此区域只记录有具体源/Go 文件与行号的发现，不用“可能”“基本覆盖”代替证据。

- **已修正：**`GroupOps.kt` 的公告/精华公开方法在 PCClient 缺少直接封装。新增 `client/group_web.go`，覆盖公告列表、图片上传、发布、删除和精华转换；`client/group_web_test.go` 已通过真实 `httptest` 路径、multipart 和表单断言。
- **已修正：**`SystemOps.kt` 的 Pins、CustomFace、昵称/签名和票据辅助方法缺少直接封装。新增 `client/system.go`；`client/system_test.go` 验证 UID 解析、资料字段、pin 和自定义表情 URL。
- **已修正：**`GroupOps.kt` 的公开通知模型与事件辅助查询被混用。新增 `client/notifications.go`，公开 `GetGroupNotifications` 只取一页并转换 JoinRequest/AdminChange/Kick/Quit/InvitedJoinRequest；`client/notifications_test.go` 验证转换和 nextSequence。
- **已修正：**`AbstractBot.createLogger` 在两端缺少统一入口。PCOptions/AndroidBotOptions 增加 MinLogLevel/LogHandler，并由 `CreateLogger(tag)` 返回懒加载 Logger；两端等级过滤测试通过。
- **已修正：**冷扫码后事件仍捕获 UIN=0、表情元数据使用构造时快照、冷群缓存不加载。`event/msg_push_snapshot_test.go`、两端 event 测试覆盖 UIN 0→非零、三类表情及管理员/成员变化。
- **已修正：**PC 图片/语音秒传空 uKey 仍打开源并调用 Highway。`client/media_test.go` 证明空 uKey 不解析 MsgInfo、不开源、不发 Highway；非空仍上传。
- **已修正：**回复查找失败中止整条消息、Text/Mention/SourceMsg/LightApp/MessageBody 非空空字节默认值缺失、显式空 LightApp 被丢弃、TriSHA1 中间偏移错误。`message/{outgoing,incoming,forward,models}_test.go` 含逐字节 golden 和 31MiB 以上样本。
- **已修正：**事件只有同步单回调。新增 `event/flow.go`，每个订阅者独立 100 项 DROP_OLDEST 队列；两端可在 Start 前订阅，慢回调不阻塞发布。缓存 Get/GetAll 现显式传播取消，普通加载失败仍保留旧数据。
- **已修正：**SessionStore 缺少内容 equals/hashCode。`common/session_equality.go` 包含临时字段、nil/空数组区别、UTF-16 字符串哈希；939997455 的 JVM 对照值由独立 Java 程序生成。
- **已修正：**TLV543/AndroidThirdPartyLoginResponse 默认嵌套消息被误拒绝，TLV Build 非消费及 UTF-16 长度/uint16 环绕被改成 Go 自有语义。`protocol/tlv` 已恢复源行为并有默认、消费、非 ASCII 和溢出测试。
- **已修正：**Android 票据原先原子提交，与 Acidify 逐项赋值不同。`ticket_commit_test.go` 证明后续 PSKey 解析失败时先前票据与部分 PSKey 保留。
- **已修正：**Highway URL 使用动态 UIN、请求头却写静态 0；同时补 buildVer/bytesLoginSig、MsgInfoBody 默认子消息和群文件 sha3。真实请求头 golden 覆盖图片、语音、缩略图、私/群文件。
- **已修正：**文件 0x6d6/0x6d7/0xe37、群名片/头衔 0x8fc、NTLogin、私文件广播等非空默认字段缺失。对应协议目录已有 literal wire golden；Highway discovery 空 A2 保留显式空字段。
- **已修正：**PC 精华 random 自动历史查询、群邀请封装、Android 类型化单页通知、点赞/回应默认值、Android 票据便捷方法、未知通知多余 UID 查询均有直接 fake-sender 测试。
- **已修正：**MsgPush 通知辅助查询原先遍历全部页；PC/Android 现各只请求 30 条普通或 10 条过滤通知的一页，已有 nextStartSeq 存在仍不追页测试。
- **已修正：**扩展 Set/GetAdminReceiveVerify、GetAdminPermissions、SetFriendRemark、RequestDbKey 直接 Parse 与 Invoke 混用。新增 RawExtensionService 分离原始反序列化和高层校验；AI voice 保留未知字段，真实 SetReaction 测试 UTF-16 长度。
- **已修正：**ptlogin 只读首跳且丢 keyIndex。`ticket/cookies.go` 支持五跳、相对 Location、逐跳超时、部分 Cookie fail-open；PC 默认 ForceFetchClientKey 保留动态 keyIndex，legacy 默认 19。
- **已修正：**签名响应 encoding/json 大小写不敏感和 null 透传。PC/Android 当前及 legacy provider 已改为精确字段解码，wrong-case/null 测试通过。
- **已修正：**AES 仅登录 envelope，缺少通用模式/HMAC/SHA1Stream。新增 `crypto/aes`、`crypto/hash`，含 FIPS/NIST/RFC 向量；底层 GCM Verify 的空标签/16 字节前缀源行为也有单独测试。
- **已修正：**Web 非空 `ec` 一律改错误、删除公告方法冲突、荣誉失败语义、QZone nullish/数值严格性、群相册源加载/ffprobe、集合 UIN、群签到与 subcode 差异。Acidify/SnowLuma 共用方法通过 `web.ProtocolProfile` 显式分流，独立 Web 默认 SnowLuma，PC/Android 自动 Acidify。
- **已修正：**PreOffline 失败仍发送 BotOffline 且下线未与登录互斥。两端恢复同锁和跳过分支；net.Pipe 在线状态测试证明失败后清理但不发包，成功路径仍发送。
- **已修正：**BotOfflineEvent 增加源码字段 Reason（Message 保留兼容别名）；Friend/Group/GroupMember 增加并实际注入 Bot 所有者引用。
- **有意保留安全差异：**Acidify 的 RichMediaDownload 会无条件拼接内层响应，甚至可得到 `https://`/`https:///p`。为避免假 URL，Go 继续拒绝非零内层 retCode 和空 domain/path；`download_test.go` 固定该差异，不把它误记为源行为完全一致。
- **测试证据已补：**QZone 删除、点赞、普通/富文本评论、黑名单、完整 UpdateRight，以及 public upvote/comment/reply/forward/独立分页均有 exact-form httptest；`SetQzoneBlack` 和 `UpdateQzoneMsgRight` 的 subcode 优先级差异已修复。

## 核心补充实现证据

- `highway/`：严格 errorCode+msgSegHead+echo ACK、候选轮换、特殊退避、30s idle/30min total、节点 TTL、1–4 并行与最终屏障；核心测试重复 10 次通过。完整 SnowLuma 候选构造器位于 `highway/session.go`，Acidify 仍保留 servers[1][0]。
- `protocol/dataline`、`protocol/msgpush`：Dataline 文本/FTN/虚拟设备、自消息 peer、离线回执过滤、空白保留和 1024 复合去重有源测试；默认 Acidify transformer 未被强行改写。
- `message/snowluma`：全部 SnowLuma 输出元素类型、legacy/quoted/nested、兼容去重、XML、4/8MiB 解压预算和独立 fail-open 诊断；包测试与 vet 通过。
- `protocol/snowluma`：Qidian、邀请配对、QQ flag/format、系统表情索引与原子持久化；测试、vet 和 Race 通过。
- `snowluma/identity`、`eventbus`、`bridge`、`extadapter`：身份规范化/陈旧映射移除、profile fallback、256 持久化队列、并行事件隔离、缓存/序列生成与真实 ext 适配；测试和 Race 通过。
- Acidify SSO：首次注册成功后才提交 online intent，失败不自动重试；construct-then-login/sendPacket 懒启动，默认可见推送队列恢复单个 15 项 DROP_OLDEST，相关用例重复 50 次通过。
- `protocol/snowelements/runtime.go`：真实绑定 ext/Highway/账号缓存/系统表情；正常图片和语音发送不再依赖调用方手工注入。`runtime_test.go` 覆盖成功元数据、SILK stage、兼容播放字段及失败不修改原 Element。
- `docs/generate_file_coverage.py` 已机械生成 583 行无重复矩阵，当前为 579 mapped / 0 partial / 0 missing / 4 helper-only excluded。

## 尚未签署的审计项

- [x] SnowLuma 核心缺口已补独立实现：严格 ACK/重试/节点/退避/并行、主视频 Highway、Dataline、富消息、过滤/去重、身份持久化、额外路由与 `snowluma/pipeline` 账号装配均有测试。
- [x] Acidify Packet/Highway/FlashTransfer/Sign context 和其余 util/struct：368 个文件均有映射与行为证据；阻塞 Reader 取消、Flash 头、首次上线及 JSON/日志项已补测。
- [x] 通用 Web 请求上限、Cookie 顺序、trace 生命周期，以及基础扩展稀疏测试区；114 个扩展服务全部有调用路径，QZone 公开方法均有直接测试。
- **已修正并复跑：**基础扩展新增真实 FetchGroupDetail 测试覆盖空字符串 mask 字段物理保留；114 个服务均有调用路径。另修复 `profile_types.go` VIP 位掩码 off-by-one，`1<<5` 正确解为等级 7。`go test ./protocol/ext -count=1` 通过。
- [x] 最终矩阵 missing/partial 已清零，全量 Race/vet/gofmt/构建已通过；本地 NT SILK 真实编解码已验收，真实 QQ 账号验收仍独立待执行。
