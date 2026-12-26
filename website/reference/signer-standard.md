# GOOQ Signer 标准 1.0 总览

GOOQ Signer 标准 1.0 是**一个标准，两件必须配套使用的事**：

| 组成 | 标识 | 回答的问题 | 详细页面 | 规范原文 |
|---|---|---|---|---|
| **接口格式 1.0** | `gooq-signer-http/1` | **交换什么字节**：路由、精确 JSON 对象、字段约束、HTTP 头、限制、错误码表 | [接口格式 1.0](signer-interface.md) | [`spec/signer/gooq-signer-interface-v1.md`](https://github.com/wzaidev/gooq/blob/main/spec/signer/gooq-signer-interface-v1.md) |
| **协议 1.0** | `gooq-signer/1.0` | **交换如何行为**：生命周期、请求身份、预发送/发送后边界、结果分类、重试禁令、worker generation、取消、就绪、关闭、安全、威胁模型 | [协议 1.0](signer-protocol.md) | [`spec/signer/gooq-signer-protocol-v1.md`](https://github.com/wzaidev/gooq/blob/main/spec/signer/gooq-signer-protocol-v1.md) |

只实现其中一个文档**不能**声称支持 GOOQ Signer 标准 1.0。接口格式定义 wire contract；协议定义失败语义、重试规则、并发/worker 隔离和一致性要求。两者共同构成从 `/gooq/v1/health`、`/gooq/v1/sign` 到 fail-closed 交付语义的完整契约。

> 上游致谢相关项目：[致谢](acknowledgements.md) · 仓库 [`ACKNOWLEDGEMENTS.md`](https://github.com/wzaidev/gooq/blob/main/ACKNOWLEDGEMENTS.md) / [`NOTICE.md`](https://github.com/wzaidev/gooq/blob/main/NOTICE.md)

---

## 1. 为什么是新标准

GOOQ Signer 标准 1.0 不是旧接口的别名或包装：

1. **新端点**：只有 `GET /gooq/v1/health` 与 `POST /gooq/v1/sign` 属于标准。旧 `/health`、`POST /api/sign/sec-sign`、`POST /` 仅保留为兼容适配层，不属于标准。
2. **新接口格式**：v1 对象 key 精确闭合；拒绝未知/重复 key、`null` 必填字段、错误类型、浮点整数、非小写/奇数 hex、尾随 JSON、query string、chunked/编码请求体和超限请求。
3. **新结果分类**：每个签名错误信封都有 `code`、`category`、`retryable`、`delivery`。`delivery:"not_sent"` 是“未尝试后端签名”的服务端保证；`delivery:"unknown"` 表示结果未知、禁止自动重放。
4. **新尝试身份**：每次尝试都使用新的 `request_id` 与新的 packet `sequence`；`request_id` 只用于关联，不是幂等键，服务端不按它去重。
5. **显式发送后边界**：worker 请求帧写入开始后发生取消/超时/崩溃/OOM/协议错误，一律 `500 SIGNER_OUTCOME_UNKNOWN` + `delivery:"unknown"`，退役当前 worker generation，绝不重放。
6. **移除 pure/bare-loader 签名**：没有 pure backend、pure sign-format、bare-loader provider、scope 响应头、research fixtures 构建标签或 live-plan pure kind。只有固定哈希校验通过的 native 模块可以在进程内或隔离 worker 中产生签名。
7. **QQ 验收边界**：`ready:true` 只代表本地可以尝试签名；`signature_validity` 保持 `NOT_VERIFIED_WITH_QQ`，除非针对确切 profile 发布真实账号/接收端证据。

---

## 2. 角色与部署拓扑

```text
┌──────────────────────────────┐   loopback HTTP / TLS + Bearer   ┌────────────────────────────────┐
│ gooq 客户端 / SDK / CLI       │  /gooq/v1/health  /gooq/v1/sign │ GOOQ signer HTTP 父进程         │
│ 生成尝试、严格校验响应、分类  │ <─────────────────────────────> │ 认证 → 路由 → 严格校验 → 准入   │
│ 结果、执行重试政策            │                                  │ 一次后端调用 → 响应整形         │
└──────────────────────────────┘                                  └───────────────┬────────────────┘
                                                                                  │
                                                                   串行后端 + 生命周期/准入
                                                                                  │
                                             ┌────────────────────────────────────┴────────────────────────────────────┐
                                             │                                                                         │
                             进程内 native backend                                             隔离 worker backend
                             （进程全局模块，必须串行，cgo）                          （同一可执行文件，Linux fd3/fd4 IPC）
                                                                                                                 │
                                                                       worker 子进程：再次校验模块；无 token、无 HTTP；
                                                                       stdout/stderr 与 IPC 隔离；单并发
                                                                                                                 │
                                                                            官方 wrapper.node（pinned profile/哈希/偏移）
                                                                                                                 │
                                                                                 QQ 服务器（外部验收边界）
```

- **客户端/SDK**：本地校验配置；为每次尝试生成新 `request_id` 和新 sequence；发送精确请求；严格校验响应；按 `delivery` 分类；只对合法 `not_sent` + `retryable:true` 做有界退避重试（且必须是新尝试）。
- **HTTP 父进程**：先认证再解析；执行精确路由/字段/限制校验；不伪造签名、不重试歧义请求；保持 QQ 验收标记诚实。
- **后端**：固定 profile 的 native 模块。进程内模式串行调用并锁存初始化/失败；隔离 worker 模式用 generation fencing 隔离崩溃/超时歧义。
- **QQ 服务器**：外部边界。health、模块哈希、48 字节签名、合成测试或本地 KAT 都不能证明 QQ 会接受登录、消息、媒体上传或续期。

---

## 3. 端点一览

| 方法 | 路径 | 认证 | 结果 |
|---|---|---|---|
| `GET` | `/gooq/v1/health` | 恰好一个 `Authorization: Bearer <token>` | `200` 健康文档 `ready:true`；`503` 同结构 `ready:false`；`401/404` 使用 v1 错误信封 |
| `POST` | `/gooq/v1/sign` | 恰好一个 `Authorization: Bearer <token>` | `200 signed`；`400 INVALID_REQUEST`；`401 UNAUTHORIZED`；`404 NOT_FOUND`；`408 REQUEST_ABORTED`；`500 SIGNER_OUTCOME_UNKNOWN`；`503 SIGNER_BUSY`/`SIGNER_UNAVAILABLE` |

固定限制：`max_packet_bytes = 1048576`（1 MiB decoded）、`max_request_bytes = 2101248`、`request_id` 1–128 字符、`command` 1–256 ASCII `[A-Za-z0-9_.-]`、`sign` 1–255 字节、`token`/`extra` 0–255 字节、参考客户端响应体上限 1 MiB。

接口细节见 [接口格式 1.0](signer-interface.md)。

---

## 4. 一次签名尝试的完整生命周期

```text
1. 本地配置校验
   URL 必须绝对 HTTP(S)、无 userinfo/fragment；明文 HTTP 仅 loopback；
   token 非空且不进日志；UIN>=0；GUID=32 位小写 hex；QUA 合法并编码 profile。
   └─ 不合法 → 本地失败关闭（不发网络请求）

2. 可选 health 发现（推荐但非每次强制）
   GET /gooq/v1/health → 校验 protocol/interface/ready/profile/hash/limits/capabilities
   └─ 503 ready:false / profile 不匹配 / 401 / 畸形响应 → 不发送签名流量，失败关闭
   （参考 GooqSignerProvider 依赖每次请求的服务端校验和响应校验，不强制每次先 health）

3. 构建新尝试
   新 request_id（UUIDv4 等唯一值）+ 新的 packet sequence +
   精确请求对象（protocol/request_id/profile/client/packet，规范小写 hex）
   └─ request_id 生成失败/command/body 超限 → 本地失败关闭

4. POST /gooq/v1/sign
   Authorization: Bearer <token>; Content-Type: application/json; 已知有界 Content-Length

5. 服务端预发送管线
   认证 → query/路由 → 传输框架 → 严格 JSON → 域校验 → 预发送取消检查 → 后端准入
   └─ 任何一步失败：delivery="not_sent"，不调用后端签名

6. 后端调用（最多一次；越过 post-send boundary）
   ├─ 发送后取消/超时/崩溃/OOM/协议错误/普通失败/非法签名形状 → 500 UNKNOWN / delivery="unknown"
   ├─ 准入满 → 503 BUSY / not_sent / retryable=true
   └─ 关闭/不可用/启动失败（发送前）→ 503 UNAVAILABLE / not_sent / retryable=true

7. 客户端严格校验响应
   200：精确 key、protocol、request_id 回显、profile version/hash、signature_validity、
        规范 hex 与解码长度；任一失败 → 视为 unknown（INVALID_RESPONSE）
   非 2xx：精确错误信封、status="error"、delivery∈{not_sent,unknown}、
          retryable=true 仅允许配 not_sent；非法信封 → unknown

8. 分类与动作
   SIGNED → 返回签名（QQ 是否接受仍未知）
   DEFINITE REJECTION → 明确失败；仅合法 503 not_sent retryable=true 可新尝试重试
   UNKNOWN → 失败关闭，绝不自动重放
```

---

## 5. 结果模型与重试规则

| 观察结果 | delivery | 自动重试？ | 动作 |
|---|---|---|---|
| `200 signed` 且全部严格校验通过 | signed | 否（成功） | 使用签名；QQ 验收在外部 |
| 合法 `400/401/404/408` 错误信封 | `not_sent` | 否 | 修正输入/token/URL；由调用方显式发起新尝试 |
| 合法 `503 SIGNER_BUSY` / `SIGNER_UNAVAILABLE` | `not_sent` | **可**，仅退避后以**新尝试**（新 ID + 新 sequence） | 有界次数（建议最多 2 次重试） + 指数退避/抖动 |
| 合法 `500 SIGNER_OUTCOME_UNKNOWN` | `unknown` | **绝不** | 失败关闭 |
| `3xx`、网络错误、超时、断连、取消 | unknown | **绝不** | 失败关闭（`ErrOutcomeUnknown`/`ErrNetwork`） |
| 非 JSON/截断/>1 MiB/缺字段/错 key/错类型/错 protocol/错 status | unknown | **绝不** | `INVALID_RESPONSE`，失败关闭 |
| request_id 不一致、profile 元数据或签名字段非法 | unknown | **绝不** | `INVALID_RESPONSE`，失败关闭 |
| 非 2xx 但错误信封畸形，或 `retryable:true` 配 `unknown` | unknown | **绝不** | 按 unknown 失败关闭 |
| Health `503 ready:false` / profile 不匹配 | 未发起签名 | 不适用 | 不要发送签名流量；稍后作为新操作重新发现 |
| Header 标明 legacy scope / 旧研究头（已移除） | 不适用 | 不适用 | 标准无研究后端；异常响应按 unknown 拒绝 |

关键规则：

1. `retryable:true` **绝不**表示重放同一个请求；每次自动重试都必须重新生成 `request_id` 和 `sequence`。
2. 只有服务端登记表中的 `SIGNER_BUSY` / `SIGNER_UNAVAILABLE` 携带合法 `not_sent` + `retryable:true` 才允许自动重试；实现建议有界退避并加抖动。
3. 任何 `unknown`、传输超时/取消、重定向、非法响应、非法错误信封都绝不自动重试。
4. 服务端本身不对同一请求自动重试或重放；孤立 worker 发送后失败会退役 generation，后续**新请求**才可启动新 generation。
5. 失败的 `unknown` 尝试意味着更高层操作可能已产生签名；调用方若决定重新开始，必须作为新操作并考虑第一次的歧义状态，不能伪装成透明重试。

详细判定与 SDK 伪代码见 [协议 1.0 §7](signer-protocol.md#_7-结果模型与分类)。

---

## 6. 服务端处理管线（规范顺序）

1. 监听器接受连接（仅 loopback/TLS；参考服务 5s 读请求头、10s 读超时、30s idle、16 KiB header 上限、丢弃 net/http ErrorLog）。
2. `/gooq/v1/` 路由前缀判定 + 认证（恰好一个 Bearer 头，常量时间比较）；失败 → `401 UNAUTHORIZED`、`not_sent`、`request_id:""`。
3. query 检查（`RawQuery` 或 trailing `?`）；失败 → `404 NOT_FOUND`、`not_sent`、`request_id:""`。
4. 精确路由/方法分发：仅 `GET /gooq/v1/health`、`POST /gooq/v1/sign`；其他 → `404 NOT_FOUND`。
5. health：可选有界 `CheckReady`（2s 超时），只读，不签名。
6. sign：传输框架校验（拒绝 `Transfer-Encoding`、`Content-Encoding`；恰好一个 `application/json` Content-Type；已知有界 Content-Length；读取长度严格匹配）。
7. 严格 JSON 解析（单一对象、无重复 key、精确顶层 key、无尾随数据；提取合法 request_id 用于关联）。
8. 域校验（protocol 精确、profile 与后端一致、client/packet 精确 key、QUA 版本匹配、UIN/GUID/command/sequence/body_hex）。
9. 预发送 context 检查；已取消/超时 → `408 REQUEST_ABORTED`、`not_sent`。
10. 后端调用（恰好一次；进入 native 调用或开始向 worker 写请求帧即越过 post-send boundary）。
11. 后端错误分类（先判 `ErrWorkerAmbiguous`，再 BUSY、CLOSED/UNAVAILABLE、裸 context 取消、其他错误/非法签名形状）。
12. 成功整形（小写 hex、精确成功信封、回显 request_id/profile）。

第 1–9 步属于 pre-send；第 10 步开始后任何失败都不能再声称 `not_sent`。

---

## 7. Worker generation 与歧义隔离

推荐生产启用 `--worker-isolation`：

1. 父进程在启动 worker 前验证 profile/module/dependency 哈希；worker 打开模块前再次验证。
2. worker 是同一个可执行文件的隐藏 `--internal-worker` 模式；不接受 token 文件、不监听端口；stdout/stderr 与专用 IPC 完全隔离。
3. Linux 使用继承的 fd3（请求）/fd4（响应）帧，帧内绑定 request ID、generation、sequence。
4. 准入有界（参考默认容量 2：1 active + 1 queued，可配置 1–64）；满时明确 pre-send `503 SIGNER_BUSY`，不无限排队、不静默丢弃。
5. 父进程等待 READY 帧绑定 version/module hash/PID/generation 后才标记 worker ready；启动/身份失败是 pre-send `503 SIGNER_UNAVAILABLE` 并退役失败 generation。
6. 每个 worker 同时只处理一个请求。开始写请求帧之后发生任何错误/超时/取消/崩溃/OOM/帧不匹配，父进程必须：
   - 退役该 generation（不再复用该 worker 进程）；
   - 将错误包装为 `WorkerAmbiguousError`（即使底层是 `context.Canceled`/`context.DeadlineExceeded`/`ErrSignatureUnavailable`）；
   - v1 handler **先**检查 `ErrWorkerAmbiguous`，映射 `500 SIGNER_OUTCOME_UNKNOWN` + `delivery:"unknown"` + `retryable:false`；
   - 绝不把该请求重放到任何 worker。
7. 后续**新请求**可以启动新 generation（新 PID、递增 generation）。若在发送新请求前发现 worker 空闲死亡，则可为这个新请求发送前替换 generation，这是 pre-send 安全行为。
8. 在准入/gate 等待阶段被取消属于 pre-send `408 REQUEST_ABORTED`；一旦请求帧写入开始后取消则为歧义。
9. 优雅关闭时停止准入、退役/关闭 worker、拒绝仍在等待的预发送请求；在途交换错误为歧义。

进程内 native 模式：进程全局状态必须串行；每个进程只有一次初始化机会，失败/部分初始化锁存失败；打开前验证模块/依赖哈希与固定入口偏移；native 调用不可中断，进入后超时/取消均按 unknown 处理。

---

## 8. 取消、超时与并发矩阵

| 取消/超时位置 | 分类 | 动作 |
|---|---|---|
| 本地校验失败（发 HTTP 前） | 本地失败 | 不发网络；修正输入 |
| 请求 context 在后端调用前已取消 | `408 REQUEST_ABORTED`、`not_sent` | 不调用后端 |
| 等待 worker 准入/gate 时取消（写帧前） | `408 REQUEST_ABORTED`、`not_sent` | 未写帧 |
| 写/读 worker 帧期间取消（越界后） | `WorkerAmbiguousError` → `500 UNKNOWN`、`unknown` | 退役 generation；绝不重放 |
| worker 越界后退出/崩溃/OOM | 同上 | 退役 generation；绝不重放 |
| 进程内 native 调用被超时/取消 | `500 UNKNOWN`、`unknown` | 不声称回滚；绝不重放 |
| 客户端 HTTP 超时/取消/断连 | unknown（`ErrOutcomeUnknown` + `ErrNetwork`） | 绝不自动重放 |
| 优雅关闭时仍在预发送队列 | `503 SIGNER_UNAVAILABLE`、`not_sent` 或关闭拒绝 | 客户端可作为新尝试重试 |
| 发送后在途时强杀进程 | 客户端观察传输失败 → unknown | 绝不自动重放 |

并发约束：单 native 模块/单 active worker 串行；准入有界；过载立即 `503 SIGNER_BUSY` 而非按事件流 DROP_OLDEST 语义丢弃；v1 不定义多 worker 横向扩展；每个已接受请求最多调用一次后端。

---

## 9. Health 与 QQ 验收边界

- `GET /gooq/v1/health` 需要认证、有界、只读、不执行签名。`200 ready:true` 只说明可尝试新签名；`503 ready:false` 表示不要发送签名流量。
- 支持发现流程的客户端应在首次使用/重连/重启后调用 health，严格校验 `protocol`、`interface`、`ready`、`profile.version`、`profile.module_sha256`、`limits`、`capabilities.sign`；不 ready、不匹配或缺少能力必须失败关闭，不能降级到 legacy 或 unsigned。
- 缓存的历史 `ready:true` 不能覆盖后续签名响应中的错误/不可用状态。
- health `503` 是 `ready:false` 的健康文档，不是错误信封，也不属于签名 `unknown`。
- `profile.signature_validity` 必须保持 `NOT_VERIFIED_WITH_QQ`，除非确切 profile 有权威 QQ 验收证据。48 字节签名、合成 KAT、模块哈希或 health 成功都不是 QQ 验收证据。
- 参考服务在启动时输出只含 `event:"signer_ready"`、`version`、`module_sha256` 的 JSON；不打印 token、请求体或签名。

---

## 10. 关闭、重启与秘密卫生

- 优雅关闭（SIGINT/SIGTERM）：停止接收/准入；未发送的排队请求明确拒绝为 `503 SIGNER_UNAVAILABLE`（`not_sent`）；参考 HTTP 父进程有 5 秒 graceful shutdown 截止时间，超时后强制 close。
- 强制终止/崩溃时在途请求不会留下“已知未发送”的虚假结论；客户端必须把传输失败归为 unknown 且绝不自动重放。
- 重启后必须重新校验模块/profile/依赖哈希与 worker READY 身份后才能宣告 ready。
- 日志/错误/指标标签禁止出现：Bearer token、token 文件内容、原始 packet 包体/命令内容、签名/token/extra 字节（成功响应本身除外）、native 原始错误/堆栈/路径/环境变量。
- 允许的遥测：请求/准入/busy/rejected 计数、worker generation/PID/最后结果类别（OK、SIGN_FAILED、TIMEOUT、CANCELED、WORKER_LOST、STARTUP_FAILED 等）、延迟、就绪状态、符号错误枚举与回显 `request_id`。
- 参考实现 `GooqSignerError.Error()` 只输出符号 code/category/delivery/HTTP status；网络错误折叠为 `ErrNetwork`，不带 URL/token；HTTP `ErrorLog` 被丢弃。
- 旧 legacy adapter 不携带 v1 request ID/结构化分类；新集成不得依赖它们，也不得把 legacy 响应解释为 v1 结果。

---

## 11. 版本化与兼容边界

- URL `/gooq/v1/`、JSON `protocol:"gooq-signer/1.0"`、health `interface:"gooq-signer-http/1"` 同时版本化。
- v1 对象 key 精确闭合；增加字段/状态/路由属于 wire 变化，必须走 `/gooq/v2/` 和新 protocol/interface 标识。
- 客户端不得从 v1 静默降级到 `/api/sign/sec-sign`、`/` 或 `/health`；不得把 legacy 请求/响应字段混入 v1。
- 新 profile 必须作为显式 pinned 身份加入，校验模块/依赖 SHA-256 与入口偏移；禁止生产自动探测 offset。
- 从旧 V2/legacy 迁移到 v1 是客户端 provider/配置变化（`-sign-format gooq-v1` / `GooqSignerProvider`），不改变 native 后端语义和安全不变量。

| 服务端端点 | v1 客户端 | 旧客户端 |
|---|---|---|
| `/gooq/v1/*` | 完整标准 | 不适用 |
| `/api/sign/sec-sign`（旧 V2 兼容） | 不得使用/降级 | 仅兼容适配 |
| `/`（旧 legacy 兼容） | 不得使用/降级 | 已弃用适配 |
| `/health`（旧健康检查） | 不得当作 v1 发现接口 | 仅兼容适配 |
| pure/bare-loader | 已移除 | 已移除 |

---

## 12. 一致性级别

### 12.1 服务端必须

1. 精确实现 v1 接口（认证先于解析/路由、精确 schema、限制、错误码表），否则不能声称标准 1.0。
2. 监听/ready 前验证 pinned profile、module SHA-256、依赖清单与固定偏移；失败关闭。
3. 仅预发送失败可为 `not_sent`；所有发送后/歧义/后端失败（包括 worker 取消/超时包装）必须 `500 SIGNER_OUTCOME_UNKNOWN`/`unknown`。
4. 进程内 native 串行；准入有界，超额 `SIGNER_BUSY`；绝不静默丢弃/重放。
5. worker 隔离时验证 READY 身份（version/hash/PID/generation）；发送后失败退役 generation；绝不重放被中断请求。
6. 每个已接受请求最多调用一次后端；绝不重签旧 sequence/body；request_id 仅用于关联。
7. health 不签名；`signature_validity` 无权威证据时保持 `NOT_VERIFIED_WITH_QQ`。
8. 错误/日志脱敏；响应含 JSON/no-store/nosniff；关闭与 drain 不把在途中断伪装成已知。
9. 不暴露 pure/bare-loader/研究 fixture/替代签名后端。

### 12.2 客户端/SDK 必须

1. 仅构造合法配置；本地非法输入不发网络；明文 HTTP 仅 loopback。
2. 支持可选 health 发现并严格校验；不静默降级到 legacy/unsigned。
3. 每次尝试使用新唯一 `request_id` 和新 sequence；重试绝不复用；绝不向 v1 路由发送 legacy payload。
4. 严格校验成功信封、回显 ID、profile version/hash/marker、规范 hex/长度；严格校验错误信封及 `retryable => not_sent`；拒绝 >1 MiB 响应。
5. 按 §5 分类并暴露类型化错误（参考 `GooqSignerError`、`ErrOutcomeUnknown`）。
6. 仅对合法 `not_sent`+`retryable:true` 的 `SIGNER_BUSY`/`SIGNER_UNAVAILABLE` 做有界退避自动重试，且每次都是新尝试。
7. 绝不自动重试 unknown/传输/超时/取消/重定向/非法响应/4xx；绝不伪造签名或静默 unsigned。
8. 不把 health/签名称作 QQ 验收。

### 12.3 最低一致性测试场景

1. Health 200 精确 schema、后端零签名调用；未就绪 503 `ready:false`；缺失/错误认证 401；query/错误方法 404。
2. 正常签名 200 精确 schema、request_id 回显、后端只调用一次且 command/sequence/body 正确。
3. 所有非法字段/传输类返回 400/401/404/408 `not_sent`、请求 ID 回显规则正确、零后端调用：未知/重复 key、大写/奇数 hex、`null`、浮点/溢出、protocol/profile/QUA/GUID/UIN/command 非法、超限、错误 Content-Type/Length/Encoding/Transfer-Encoding、尾随 JSON、query。
4. `ErrWorkerBusy` → 503 BUSY `not_sent retryable:true`；`ErrWorkerClosed/Unavailable` → 503 UNAVAILABLE `not_sent retryable:true`。
5. 裸预发送 `context.Canceled` → 408 `not_sent`；`WorkerAmbiguousError` 包装 `context.Canceled`/`context.DeadlineExceeded` → 500 UNKNOWN `unknown retryable:false`；空/超长签名形状 → 500 UNKNOWN。
6. 客户端收到重定向/传输错误/超时/断连/畸形或矛盾响应/ID 不一致/非法错误信封 → unknown，绝不重放。
7. 客户端收到合法 503 BUSY/UNAVAILABLE → 重试使用新 `request_id` 与新 sequence，有界退避。
8. worker 空闲死亡后的新请求可启动新 generation 成功；越界后失败退役 generation 且不重放。
9. 优雅关闭/重启/验证失败/模块哈希不匹配：未验证不监听/不 ready；关闭不制造虚假 `not_sent`。
10. pure 选项/后端/构建标签/scope 头不存在，`pure` 被 CLI/plan 拒绝。

---

## 13. 参考实现地图

| 关注点 | 代码位置 |
|---|---|
| v1 路由、认证、query/传输框架、legacy 适配 | `signer/handler.go`、`signer/json.go` |
| v1 health/sign/错误 schema/校验/后端分类 | `signer/handler_v1.go` |
| 协议/接口常量 | `signer.GooqSignerProtocolVersion`、`GooqSignerInterfaceVersion` |
| 后端接口与错误 sentinel | `signer/backend.go`、`signer/worker_protocol.go` |
| 隔离 worker backend / generation / IPC | `signer/worker_backend.go`、`signer/worker_protocol.go`、平台 IPC 文件、`cmd/gooq-signer/worker_mode.go` |
| native 模块校验/加载 | `signer/module.go`、`signer/profile*.go`、`signer/native*.go`、`signer/native/native.c` |
| v1 客户端 provider | `common/sign/gooq_signer_provider.go` |
| provider HTTP 安全助手 | `common/sign/http.go` |
| 服务端 CLI | `cmd/gooq-signer/main.go` |
| PC CLI | `cmd/gooq/main.go` |
| 测试 | `signer/handler_v1_test.go`、`signer/handler_test.go`、`common/sign/gooq_signer_provider_test.go`、`signer/worker_*_test.go`、`cmd/gooq*/main_test.go`、`internal/livetest/*_test.go` |

CLI 与部署步骤见 [签名与安全指南](../guide/signing.md)、[命令参考](commands.md)。

---

## 14. 推荐阅读顺序

1. **新接入方**：本页 → [协议 §3–§7](signer-protocol.md)（生命周期、结果/重试）→ [接口格式 §4–§6](signer-interface.md)（头、严格 JSON、端点 schema）→ 两份文档的一致性清单。
2. **服务端运维**：本页 → [签名与安全指南](../guide/signing.md) → 协议生命周期/health/关闭/安全/威胁模型 → 接口限制/管线/兼容边界。
3. **SDK 实现者**：接口严格 JSON/请求响应/错误码 → 协议客户端生命周期/结果分类/SDK 重试伪代码/一致性测试。
4. **审计者**：接口与协议的一致性清单、测试向量、参考实现地图及对应测试源码。

相关项目与许可信息见 [致谢](acknowledgements.md)。
