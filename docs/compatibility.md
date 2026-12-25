# 兼容性说明

## 有意保持的源行为

- SSO 12/13 的布局、三种 TEA 标志、zlib 响应、默认 `Int.MAX_VALUE` 帧上限。
- Proton 普通 repeated 非 packed 编码与负数 `int_32` 的 5 字节形式。
- Kotlin `@ProtoPacked` 对应的 `RP` 编码，及 `pb_optional` 显式零值。
- 临时 Kotlinx 实验证明非空默认 ByteArray 必须保留，故 KT 使用 `wire.ON`；nullable 才使用 `wire.O` 并在 nil 时省略。
- SSO pending、推送去重、DROP_OLDEST、连接退避、在线恢复、续约和心跳顺序。
- Kotlin 兼容的有符号 JSON 数字字节数组，而不是 Go Base64。
- `group-file/ntv2-download.ts` 这类 helper-only 文件不会被注册成可调用服务。

## 有意的加固或差异

- SSO 响应解码使用 `headLength` 界定头部并拒绝尾随 payload 字节；Kotlin 会忽略其中部分畸形输入。
- TLV 的字符串长度前缀按 Kotlin `String.length` 使用 UTF-16 code unit 数，随后仍写 UTF-8 字节；长度/count 的 uint16 转换也保留环绕语义。这意味着源中可能产生畸形非 ASCII 包的行为已被逐字保留，而不是静默改成另一套线协议。
- Highway/Sign/Web 不伪造登录、上传或业务成功；显式安全限制与源错误语义分别记录。Acidify 与 SnowLuma 不同的 Web 请求/错误行为通过 `ProtocolProfile` 分开，不用统一“加固”覆盖源兼容性。
- Acidify 的 RichMediaDownload 不检查内层 retCode/domain/urlPath；Go 为防止把失败协商变成假 HTTPS URL，保留非零 retCode 和空 domain/path 校验。这是明确、带测试的安全差异，不计为“逐字一致”。
- P-256 使用 Go 标准库常数时间实现；secp192k1 自实现 Jacobian/标量选择，但其底层 `big.Int` 运算不承诺恒定时间。
- Windows 的 Go `os.FileMode` 不等价于 Unix ACL/chmod；会话权限测试按平台区分。
- Go 构造器不立即拨号，首次 Login/Online/SendPacket 会幂等懒启动，避免库构造产生不可控网络副作用；首次上线顺序与显式 Start 均有测试。
- SnowLuma pipeline 使用结构化 hooks 和同步包处理，不逐字复刻 TypeScript 日志或 fire-and-forget 调度；事件订阅者仍并行且错误隔离。机器人专用 UIN 范围未获取时保留 IsRobot=unknown，不伪造布尔值。
- `group-file` 源模块数量与可注册服务数量分别统计；纯 helper 不计入可调用 API。
- 点赞次数和 reaction 查询类型使用可变参数：省略时为 1，显式 0 原样发送；`SetGroupMessageReactionDefault` 提供省略类型的设置操作，原 `SetGroupMessageReaction` 始终保留显式类型。原始 service 不改写任何值。
- 签名默认改为失败关闭，并把签名纳入总请求 deadline；缺少 provider、provider 错误、空/畸形签名、版本不匹配和重定向均不会发包。非 nil signer 的 `(nil, nil)` 仍保留 Acidify 的“策略决定免签”语义。需要旧的非关键命令无签名回退时，必须显式使用 `AllowUnsignedCompatibility` / `WithAllowUnsignedCompatibility`，详见 `docs/signing.md`。
- HTTP 签名服务禁止自动重定向，远程明文 HTTP 被拒绝，默认增加 5 秒 provider timeout 和响应上限；公开错误不回显 Bearer token、GUID、QUA、URL 查询参数或服务端私有消息。这些是有意的安全差异。

## 尚未替代的验收

离线 golden、fake sender、`net.Pipe`、`httptest` 和 Race 不能证明真实 QQ 服务端行为或客户端展示效果。最终仍需要测试账号验证登录、消息、媒体和 Web 操作。
