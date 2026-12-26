# GOOQ Signer 协议 1.0

协议 1.0（`gooq-signer/1.0`）是 **GOOQ Signer 标准 1.0** 的行为契约，定义“交换如何行为”。它与[接口格式 1.0](signer-interface.md)一起使用；标准总览见 [GOOQ Signer 标准 1.0](signer-standard.md)。

- **接口格式 1.0**：wire format——HTTP 路由、精确 JSON schema、字段约束、限制、headers、错误信封。
- **协议 1.0（本页）**：生命周期、请求身份、预发送/发送后边界、结果分类、重试禁令、worker generation、取消、就绪、关闭、安全、威胁模型、一致性测试。

只实现本页不能声称符合 GOOQ Signer 标准 1.0。pure/bare-loader 签名不是协议的一部分，已从参考实现移除；只有校验通过的固定 native 模块可以在进程内或隔离 worker 中产生签名。

> 规范原文：[`spec/signer/gooq-signer-protocol-v1.md`](https://github.com/wzaidev/gooq/blob/main/spec/signer/gooq-signer-protocol-v1.md)

---

## 1. 范围、非目标与定义

### 1.1 范围

- 认证 loopback/TLS 签名服务生命周期。
- 客户端请求准备、响应校验、结果分类与重试规则。
- 预发送失败与歧义后端结果、post-send boundary。
- HTTP 前端、固定 native 后端与隔离 worker generation 的关系。
- readiness/discovery 语义与 QQ 验收边界。
- 秘密卫生、脱敏、关闭/drain、部署/安全与一致性要求。

### 1.2 非目标

- 具体 QQ packet command 语义或 QQ 服务器接受性。本地校验通过的签名仍可能被 QQ 拒绝。
- native 加载器实现细节（除固定 profile/module/dependency 哈希与入口偏移外）。
- 通用负载均衡/多租户/多 worker 横向扩展；v1 参考实现是单 profile、单 active 后端的 loopback 服务。
- 防止合法接收签名的客户端读取签名 bytes。
- 替代 TLS、OS 账号隔离、进程沙箱、模块文件权限或 QQ 策略验证。

### 1.3 定义

| 术语 | 定义 |
|---|---|
| **标准** | GOOQ Signer 标准 1.0 = 接口格式 1.0 + 协议 1.0 |
| **尝试 / Attempt** | 一次 `POST /gooq/v1/sign`，具有唯一 `request_id` 与一个新 packet `sequence` |
| **操作 / Operation** | 调用方层面的签名意图；一次操作到达 `unknown` 后至多产生一次尝试，只在合法 `not_sent` 拒绝后才可有界重试或修正后新尝试 |
| **Profile** | 固定构建身份：版本字符串、官方模块 SHA-256、依赖哈希、固定入口偏移 |
| **准入 / Admission** | 后端在预发送阶段对有界队列槽位 + 串行 gate 的接受 |
| **预发送 / Pre-send** | 请求字节可能到达签名计算/worker IPC 之前的一切；此处失败可证明 `not_sent` |
| **post-send boundary** | 控制进入 native 签名状态或开始向 worker 写请求帧的边界；此后任何失败/取消/超时都是歧义 |
| **Delivery** | `not_sent` = 服务端保证未尝试后端签名计算；`unknown` = 无法证明未送达 |
| **歧义结果** | 可能产生了签名或部分签名；客户端必须失败关闭，绝不自动重放 |
| **Generation** | 标识一个隔离 worker 进程实例的单调计数；发送后失败会退役该 generation，后续新请求可启动新 generation |
| **退役 / Retire** | 在歧义、崩溃、超时或协议错误后永久标记 worker generation 不可用；绝不复用 |
| **陈旧 readiness** | 缓存的历史健康结果不能覆盖后续真实签名响应 |

### 1.4 与 legacy 适配器的关系

参考服务端还提供旧 `/health`、`POST /api/sign/sec-sign`、`POST /`。它们是兼容适配器，不属于 GOOQ Signer 协议 1.0；不携带 v1 请求身份、精确 key 校验保证或结构化 `delivery`/`retryable` 分类。v1 客户端必须使用 `/gooq/v1/health` 与 `/gooq/v1/sign`，不得在缺失/失败时静默降级。兼容适配器可以共享同一加固 native 后端与 worker 隔离。

---

## 2. 协议原则

1. **失败关闭**：缺失 provider、未校验模块、profile/QUA 不匹配、不支持平台、后端错误、worker 歧义、畸形响应、超时都产生失败或 unknown——绝无 unsigned 成功、假签名或静默回退。
2. **每次尝试新身份**：每个 `request_id` 只用于一次尝试；每个 `sequence` 都是新的；重试是创建新尝试，不是重放。
3. **真实 delivery 分类**：`not_sent` 是只在签名执行前给出的服务端保证；post-send boundary 之后一切都是 `unknown`。
4. **绝不自动重放 unknown**：传输错误、超时、重定向、畸形响应、`SIGNER_OUTCOME_UNKNOWN` 与发送后取消按定义都是歧义。
5. **有界并发**：本地 native 状态串行；准入有界；过载显式拒绝 `SIGNER_BUSY`，不无限排队、不静默丢弃。
6. **一请求一计算**：已接受的 health 绝不签名；已接受的 sign 恰好调用后端一次且绝不重新执行。
7. **就绪不等于验收**：`ready:true` 与 `signature_validity:"NOT_VERIFIED_WITH_QQ"` 只反映本地能力。
8. **观察到的歧义要 fencing**：一旦越界，任何中断都退役 worker generation；只有后续全新请求可启动新 generation。
9. **不泄露秘密**：token、packet 包体、签名字节、native 诊断、路径、环境细节绝不进入错误或日志。
10. **legacy 不渗入 v1**：不静默降级、不混用 payload、不把 legacy 错误重新解释为 v1。

---

## 3. 角色、部署拓扑与信任边界

```text
┌──────────────────────────┐   TLS 或 loopback HTTP + Bearer token   ┌──────────────────────────────┐
│ gooq 客户端/SDK/CLI       │  精确 /gooq/v1/health /gooq/v1/sign JSON │ GOOQ signer HTTP 父进程       │
│ 构建尝试、严格校验、分类  │ <─────────────────────────────────────> │ 认证 + 严格 schema 校验       │
└──────────────────────────┘                                         │ 准入 + 结果分类               │
                                                                     └──────────────┬───────────────┘
                                                                                    │
                                                                    串行后端 + 生命周期/准入
                                                                                    │
                                                  ┌─────────────────────────────────┴─────────────────────────────────┐
                                                  │                                                                   │
                                   进程内固定 native 后端                                        隔离 worker 后端
                                   （进程全局模块，cgo，串行）                                    （同可执行文件，子进程 IPC fd3/fd4）
                                                                                                                      │
                                                                             worker 进程：只有已校验模块；无 token、无 HTTP；
                                                                             每请求一个帧；stdout/stderr 与 IPC 隔离
                                                                                                                      │
                                                                                     官方 QQ wrapper.node（pinned profile/哈希/偏移）
                                                                                                                      │
                                                                                           QQ 服务器（外部验收边界）
```

- **客户端**：选择固定 profile/QUA，构造带 token/UIN/GUID/QUA 的 provider，每次尝试生成新 `request_id` 和新 sequence，严格校验响应、分类结果、执行重试政策。参考 provider 可在前面做可选 health 探测，但每次签名响应都会校验 profile/hash，不降级。
- **HTTP 父进程**：认证、严格校验传输/JSON、限制、readiness、有界准入、恰好一次后端调用、精确 v1 响应整形。绝不伪造签名或重试歧义尝试。
- **进程内 native 后端**：进程全局 native 状态由串行 gate 保护；每进程仅一次初始化尝试；打开前验证固定 module/dependency 哈希。不承诺可中断取消。
- **隔离 worker 后端**（`--worker-isolation`，生产推荐）：同一可执行文件以隐藏 internal worker 模式启动；不接收 token、不监听 HTTP；自身再次校验哈希后打开网络模块；通过 Linux 继承的 fd3（请求）/fd4（响应）一次处理一个在途帧；启动后发送 READY 帧绑定 version、module hash、PID、generation，父进程验证后才认为 ready。
- **QQ 服务器**：外部验收边界；health、合成测试、协议一致性都不证明 QQ 接受。

---

## 4. 服务端生命周期与 readiness 状态机

```text
                    ┌─────────────────────────────────────────────────────────┐
                    │                                                         │
                STARTING ──profile/module/dependency 校验──> READY ──准入满──> READY
                    │                                       │   (503 SIGNER_BUSY, not_sent)
                    │ 校验/启动失败                          │
                    v                                       ├──隔离 worker 丢失/退役
                FAILED（不监听、不 ready）                   v
                                                        READY（下一个新请求可启动新 worker generation）
                                                            │
                                                            └──优雅关闭/drain──> DRAINING ──> CLOSED
                                                                                （新签名预发送拒绝
                                                                                  503 SIGNER_UNAVAILABLE, not_sent）
```

要求：

1. 监听与宣告 readiness（`signer_ready` JSON 事件与 health `ready:true`）前，必须验证选定固定 profile、官方模块 SHA-256、依赖清单哈希与入口偏移；失败绝不开监听器或报告 ready。
2. Profile 是显式固定身份：参考 profile 为 `3.2.19-39038`（`0x5ADE220`）、`3.2.35-54395`（`0x6856284`）、`3.2.36-55123`（`0x69225AC`）。生产禁止从未知字节自动探测偏移。默认 profile 仍为 `3.2.19-39038`；部署应显式 `-version`/QUA 匹配。
3. 参考服务端只支持 native。`--worker-isolation` 在隔离子进程执行 native 签名；省略则在当前进程串行调用 native。没有 pure/bare-loader 后端。
4. `GET /gooq/v1/health` 绝不调用签名或改变签名状态。只有 profile 校验通过且后端可尝试新签名时才 `ready:true`（HTTP 200）。隔离 worker readiness 可能获取准入/gate、启动/验证空闲 worker（READY 身份握手）或执行有界检查；失败报告 HTTP 503 `ready:false`。
5. `DRAINING`/`CLOSED` 期间新签名必须预发送拒绝为 `503 SIGNER_UNAVAILABLE`（`not_sent`、`retryable:true`）或由监听器关闭；已准入在途工作须完成或按后端/HTTP 层分类；强制进程终止对客户端留下 unknown。
6. 新进程在宣告 ready 前必须重新验证 profile/模块/依赖哈希与 worker READY 身份。
7. 服务端绝不能宣告与实际校验/active 不同的 profile 版本或模块哈希。

---

## 5. 客户端生命周期与尝试处理

```text
CONFIGURE ──校验 URL/token/UIN/GUID/QUA/profile pin──> CONFIGURED
   │                                                       │
   │ 非法（非 loopback HTTP、userinfo/fragment、            v
   │ 畸形 token/GUID/QUA、负 UIN）                      BUILD ATTEMPT
   v                                                    （新 request_id + 新 sequence）
FAIL CLOSED（本地错误）                                     │
                                                             │ 可选：GET /gooq/v1/health
                                                             │ 200 ready + profile/hash/interface/limits 匹配 → 继续
                                                             │ 503 not ready / 不匹配 / 401 / 畸形 → FAIL CLOSED
                                                             v
                                                        POST /gooq/v1/sign
                                                             │
              ┌──────────────────────────────────────────────┼──────────────────────────────────────────────┐
              │                                              │                                              │
              v                                              v                                              v
      200 signed（全部校验通过）              合法错误信封 delivery=not_sent              delivery=unknown 或传输错误或
      精确 key、protocol、回显 ID、          (400/401/404/408/503 BUSY/UNAVAILABLE)     超时/取消/重定向/畸形或矛盾响应/
      profile version+hash+marker、          未发生后端签名计算                         非法错误信封/ID 不一致/非法签名形状/
      规范 hex/长度界限                              │                                 500 UNKNOWN
              │                                      │                                              │
              v                                      v                                              v
           SIGNED                          DEFINITE REJECTION                              OUTCOME UNKNOWN
      （QQ 验收在外部）                 仅 retryable=true：有界退避，                失败关闭，绝不自动重放
                                        新尝试（新 ID + 新 sequence）
```

### 5.1 CONFIGURE（本地校验）

参考 `NewGooqSignerProvider` 与 CLI 在任何网络访问前校验：

- URL 为绝对 HTTP(S)，无 userinfo/fragment；明文 HTTP 仅允许 `localhost` 或字面 loopback IP。
- token 非空且符合部署策略；参考服务端期望 64 位小写 hex，provider 接受合法 bearer token 且绝不记录。
- UIN `>= 0`；GUID 恰好 32 位小写 hex；QUA 非空、无首尾空白、无控制字符且包含可解析 PC 版本。
- PC command 白名单：Linux/Mac QUA 的参考 provider 对非白名单 command 直接返回 `(nil, nil)` 且不发网络请求（调用方按失败关闭策略处理缺失签名）；v1 provider 从 QUA 推导 profile 并发送 `client.qua`/`profile`。
- 参考 provider HTTP 客户端：调用方 client 超时为 0 时使用 5 秒默认超时；禁用重定向；默认 transport TLS >= 1.2；可传入自定义 `*http.Client`。
- 调用方提供 context；`nil` context 被拒绝。

### 5.2 可选发现流程

Health 是发现/就绪端点。支持预检的客户端**应**在首次使用、重连/重启或诊断失败时调用 `GET /gooq/v1/health`，严格校验精确 schema、protocol/interface、`ready`、profile version/hash、limits 与 `capabilities.sign`，未就绪或不匹配时失败关闭。

参考 `GooqSignerProvider` 不在每次 `Sign` 中强制调用 health；它依赖本地配置校验、服务端预发送校验与每次尝试的严格响应校验。实现不得用缓存的历史 `ready:true` 覆盖后续签名错误。

### 5.3 构建尝试

每次尝试（首次、修正后或对可重试拒绝的重试）：

1. 生成新的唯一 `request_id`（参考：`crypto/rand` 随机 UUIDv4，如 `9f04d5b8-8c4e-4a45-a4b8-5a9d3a42b111`）。生成失败是本地失败，不发请求。
2. 为该尝试分配新的 packet sequence；禁止复用旧 sequence。
3. 构造精确 v1 请求 key，规范小写 hex（参考：packet 字节的小写 hex），profile 等于 QUA 版本，`client` 来自 UIN/GUID/QUA，packet 为 command/sequence/body。
4. 设置 `Content-Type: application/json` 与 `Authorization: Bearer <token>`；`POST` 到签名 base URL + `/gooq/v1/sign`。
5. 本地非法输入（nil context、非法 command、body > 1 MiB）在收发前失败关闭。

### 5.4 校验响应并分类

- **网络/传输错误**（含 HTTP 层 context 取消/超时）：返回包装 `ErrOutcomeUnknown` 与 `ErrNetwork` 的错误；outcome unknown；绝不自动重放。
- **重定向 `3xx`**：`GooqSignerError{Code:"REDIRECT_NOT_ALLOWED", Category:"transport", Delivery:"unknown"}`；不跟随。
- **非 200**：要求精确错误信封（接口 §6.3）。任何畸形/不完整/矛盾信封（错误 protocol/status/key、非法 delivery、`retryable:true` 配 unknown、request ID 既非空也不等于已发送 ID）变为客户端 `INVALID_RESPONSE`、delivery `unknown`。合法信封返回带服务端 code/category/retryable/delivery/HTTP status 的 `GooqSignerError`。
- **200**：要求精确成功信封；全部 key/类型、protocol、原样回显 request ID、profile version 等于期望 QUA 版本、module SHA-256 为 64 位小写 hex、`signature_validity == "NOT_VERIFIED_WITH_QQ"`、签名 hex 规范且界限合法（`sign 1..255`、`token/extra 0..255`）。任一违规 → `INVALID_RESPONSE`、delivery `unknown`（即使 HTTP 是 200）。
- **合法 200 signed**：返回 `SignResult{Sign, Token, Extra}`；结果为 signed；QQ 仍可能拒绝。

参考 provider 响应体上限 1 MiB；超出/读取失败 → `INVALID_RESPONSE`、outcome unknown。

### 5.5 操作（operation）与尝试（attempt）

**操作**是调用方的一次签名意图。若尝试返回合法 `not_sent` 拒绝，操作可在策略内以新尝试重试。若尝试返回 `unknown`，该操作的结果是歧义：调用方必须向上升级并失败关闭，绝不自动重放。若更高层调用方决定重新开始，必须作为**新操作**（新 ID、新 sequence）并考虑第一次的歧义状态，不能把它呈现为对歧义尝试的透明重试。

---

## 6. 请求身份、sequence 与 profile 绑定

### 6.1 `request_id`

- 只用于关联；服务端不按它缓存结果，也不提供任何幂等/去重保证。
- 语法 `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`。
- 每次新尝试必须使用新 ID；重试/重放不得复用。
- 服务端在成功响应和解析出 ID 的签名错误信封中回显合法 ID；无法解析时用 `""`。参考客户端在成功响应中严格检查相等，在错误信封中接受 `""` 或已发送的精确 ID。
- 成功响应缺失/不匹配 ID 属于非法响应 → outcome unknown。

### 6.2 `packet.sequence`

- 有符号 32 位 QQ/SSO sequence（`-2147483648..2147483647`），属于签名输入。
- 每次尝试（包括 `503 SIGNER_BUSY`/`SIGNER_UNAVAILABLE` 后的重试、确定拒绝后的新尝试）都必须使用新 sequence；禁止重放旧 sequence/body。
- 服务端对每个已接受请求最多调用一次后端，绝不重新签名/重放旧 sequence/body。
- 不得把旧包体与新签名混用。

### 6.3 Profile/QUA 绑定

- 请求 `profile` 必须同时等于服务端 active backend 版本与 `client.qua` 编码的 `<version>-<build>`。
- 参考服务端只接受 Linux QUA `^V1_LNX_NQ_([0-9]+(?:\.[0-9]+)*)_([0-9]+)_GW_B$`；其他平台 QUA 失败关闭为 `400 INVALID_REQUEST`。
- 客户端接受签名前必须校验成功响应 `profile.version`、`profile.module_sha256`（64 位小写 hex）与 marker。参考 provider 检查版本相等与哈希形状；运维/health 消费者应固定并比较期望 module hash。
- profile/QUA 不匹配绝不进入后端（`not_sent`）。

---

## 7. 结果模型与分类

每次签名尝试恰好属于以下三类之一。

### 7.1 Signed

合法 HTTP 200 精确成功信封且所有接口校验通过。可以使用签名；QQ 接受仍是外部问题。

### 7.2 Definite rejection（`not_sent`）

合法错误信封且 `delivery:"not_sent"`：服务端保证在任何后端签名计算前拒绝：

- 认证/校验/路由/框架失败（`400 INVALID_REQUEST`、`401 UNAUTHORIZED`、`404 NOT_FOUND`）；
- 预发送 context 取消/超时（`408 REQUEST_ABORTED`）；
- 预发送准入/队列满（`503 SIGNER_BUSY`）或关闭/不可用/启动失败（`503 SIGNER_UNAVAILABLE`）。

恶意或畸形错误信封不是 definitively 拒绝，而是 outcome unknown。

### 7.3 Outcome unknown（`unknown`）

- 合法错误信封 `SIGNER_OUTCOME_UNKNOWN` 且 `delivery:"unknown"`。
- 任何传输/网络失败、HTTP 层超时/取消/断连、重定向、非 JSON/截断/超限响应、畸形/矛盾成功或错误信封、request ID 不匹配、profile 元数据或签名形状非法。
- 任何发送后后端中断/包装（`WorkerAmbiguousError`），即使底层是 `context.Canceled`/`context.DeadlineExceeded`。

调用方必须失败关闭且绝不自动重放。若明确决定开始新操作，必须使用新 ID/新 sequence，并考虑第一次的歧义状态。

### 7.4 完整观察分类表

| 观察结果 | delivery | 自动重试？ |
|---|---|---|
| `200 signed` 且全部精确校验通过 | signed | 否（成功） |
| `400 INVALID_REQUEST` 合法信封 | `not_sent` | 不自动；修正输入/配置或显式新尝试 |
| `401 UNAUTHORIZED` 合法信封 | `not_sent` | 否；修正 token/配置 |
| `404 NOT_FOUND` 合法信封 | `not_sent` | 否；修正 URL/路由 |
| `408 REQUEST_ABORTED` 合法信封 | `not_sent` | 不自动；由调用方以新尝试处理预发送超时/取消 |
| `503 SIGNER_BUSY` 合法信封 | `not_sent` | 可，有界退避后以新尝试 |
| `503 SIGNER_UNAVAILABLE` 合法信封 | `not_sent` | 可，有界退避后以新尝试 |
| `500 SIGNER_OUTCOME_UNKNOWN` 合法信封 | `unknown` | **绝不** |
| 合法信封中 `retryable:true` 配 `delivery:"unknown"` | 非法信封 | **绝不**（按 unknown） |
| `3xx` 重定向 | unknown | **绝不** |
| 传输错误/连接重置/DNS/TLS 失败 | unknown | **绝不** |
| HTTP 超时/HTTP 层 context 取消 | unknown | **绝不** |
| 非 JSON/截断/响应 > 1 MiB | unknown | **绝不** |
| 缺字段/未知或错误类型字段、错误 protocol/status | unknown | **绝不** |
| request ID 不一致或 profile/签名非法 | unknown | **绝不** |
| 非 200 上的非法错误信封 | unknown | **绝不** |
| 后端返回空/非法签名形状 | unknown（服务端返回 500 UNKNOWN） | **绝不** |
| Health `503 ready:false` 或 health 不匹配 | 未发起签名 | 不发送签名流量；稍后作为新操作重新发现 |
| Health `401/404` 或畸形 health | 未发起签名 | 修正配置/认证/路由 |

### 7.5 SDK 重试政策与伪代码

只有同时满足以下全部条件才允许自动重试：

1. 尝试在发送前失败，或收到了合法错误信封且精确对应本次请求 ID；
2. `delivery == "not_sent"`；
3. `retryable == true`；
4. 错误码为服务端登记表中可重试的 admission/lifecycle 码（`SIGNER_BUSY`、`SIGNER_UNAVAILABLE`）。

参考算法：

```text
attempt = 0
loop forever:
    attempt += 1
    result = 发送新尝试（新 request_id、新 sequence）
    if result 是合法 signed: return result
    if result 不是合法信封: return OUTCOME_UNKNOWN（不重试）
    if result.delivery == "unknown": return OUTCOME_UNKNOWN（不重试）
    if result.delivery != "not_sent": return 失败关闭（不重试）
    if not result.retryable or result.code 不在 {SIGNER_BUSY, SIGNER_UNAVAILABLE}:
        return DEFINITE_REJECTION（不自动重试）
    if attempt > max_retries（参考建议最多 2 次重试，即总共 3 次尝试）:
        return 最后一次 DEFINITE_REJECTION
    sleep 有界指数退避 + 抖动（禁止紧循环）
```

- 每次重试都是新尝试：新 `request_id` 与新 sequence；绝不重发上一次 HTTP body/ID/sequence。
- 绝不自动重试 `SIGNER_OUTCOME_UNKNOWN`、`INVALID_RESPONSE`、`REDIRECT_NOT_ALLOWED`、传输/超时/取消、重定向、畸形响应、`400`、`401`、`404`、`408`。
- 重试耗尽或任何 unknown/失败关闭路径，必须保留并返回类型化错误给调用方；绝不静默降级 unsigned 或切换 legacy 端点。
- v1 暂不发送 `Retry-After`；客户端不得依赖它。未来若增加只能是可选提示，不改变 delivery 语义。

---

## 8. 后端执行、歧义边界与 worker generation

### 8.1 预发送阶段（确定 `not_sent`）

调用后端签名前必须完成：

1. 传输/框架校验与恰好一个 Bearer 认证；
2. 路由/query/方法检查；
3. body 框架/大小校验；
4. 严格 JSON 精确对象/key/类型/`null`/重复/尾随校验；
5. protocol/request-id/profile/QUA/GUID/UIN/command/sequence/body hex/限制校验；
6. 预发送请求 context 检查；
7. 后端准入 gate/队列槽位获取与后端可用性/readiness 检查。

第 1–5 步失败映射 `400/401/404`；第 6 步 `408 REQUEST_ABORTED`；第 7 步准入满 `503 SIGNER_BUSY`；关闭/不可用/启动失败 `503 SIGNER_UNAVAILABLE`。全部 `delivery:"not_sent"`。只有 `503` 两个码是 `retryable:true`。

### 8.2 Post-send boundary

越过边界的时刻：

- **进程内 native 后端**：进入 native 签名调用。native 进程全局状态不可中断；任何失败、超时、取消或无法验证输出都是歧义。
- **隔离 worker 后端**：开始向 worker 写请求帧。字节可能离开父进程后，任何写错误、读错误、取消、超时、worker 崩溃、OOM、退出、帧不匹配或协议错误都是歧义。
- **任何后端**：越界后任何失败都不得返回 `not_sent`；必须 `500 SIGNER_OUTCOME_UNKNOWN` + `delivery:"unknown"`。

参考 v1 handler 分类优先级（规范性）：

1. `errors.Is(err, ErrWorkerAmbiguous)` → **先**映射 `500 SIGNER_OUTCOME_UNKNOWN/unknown`。`WorkerAmbiguousError.Unwrap()` 包含 `context.Canceled`/`context.DeadlineExceeded` 与 `ErrSignatureUnavailable`；若先检查 context 错误，会把发送后取消误判为预发送 `408`。
2. `ErrWorkerBusy` → `503 SIGNER_BUSY/not_sent/retryable:true`。
3. `ErrWorkerClosed`/`ErrWorkerUnavailable` → `503 SIGNER_UNAVAILABLE/not_sent/retryable:true`。
4. `ContextBackend` 返回的裸 `context.Canceled`/`context.DeadlineExceeded` → `408 REQUEST_ABORTED/not_sent`。后端实现必须只用裸 context 错误表示确定预发送取消；发送后中断必须包装为 `WorkerAmbiguousError`（或其他非预发送错误）。
5. 其他错误，或后端成功但空签名 / sign >255 / token >255 / extra >255 → `500 SIGNER_OUTCOME_UNKNOWN/unknown`。

### 8.3 隔离 worker 后端（`--worker-isolation`）

1. 父进程启动 worker 前验证 module/profile/dependency 哈希；worker 打开模块前再次验证。
2. worker 是同一可执行文件的隐藏 `--internal-worker` 模式；不接收 token、不监听 HTTP；要求 `-directory`，拒绝 client token/listener/fixture 选项；stdout/stderr 与 IPC 隔离（native 调试输出不进入 IPC 流）。
3. Linux 继承专用 IPC fd3（请求）/fd4（响应），帧绑定 request ID、generation、sequence。
4. 准入有界：参考默认容量 2（1 active + 1 queued，可配置 1–64）；队列满为确定预发送 `SIGNER_BUSY`。禁止无限 goroutine/队列增长。
5. 父进程等待绑定期望 version、module hash、PID、generation 的 READY 帧后才认为 worker ready；身份/启动/超时失败为预发送 `SIGNER_UNAVAILABLE` 并退役失败 generation。
6. 每次在途一个请求。发送后错误/超时/取消/崩溃/OOM/协议不匹配后，父进程必须退役该 generation，并将错误包装为 `WorkerAmbiguousError`；被中断请求绝不在任何 worker 上重放。
7. 后续**新请求**可以创建新 generation（新 PID、递增 generation）。发送新请求前观察到 worker 空闲死亡时，可为这个新请求在预发送阶段替换 generation；该新请求尚未越界。
8. 在准入/gate 等待期间取消属于预发送 `REQUEST_ABORTED`；开始写请求帧之后取消为歧义（`WorkerAmbiguousError`）并退役 generation。
9. 优雅 Close 时父进程停止准入、退役/关闭 worker、拒绝等待中的预发送请求；在途交换错误为歧义。

### 8.4 进程内 native 后端

- 进程全局 native 模块状态必须每次一个调用串行化；并发调用通过有界准入，超量立即拒绝 `SIGNER_BUSY`。
- 每个进程只有一次初始化机会；失败/部分初始化锁存失败，不换 profile/offset 重试，也不回退 unsigned/其他后端。
- 首次打开前验证 module SHA-256、依赖清单与固定入口偏移；生产禁止自动探测偏移。
- 不承诺 native 取消；可能已进入 native 调用的超时/取消为歧义。
- 参考发布中只有 Linux x86-64 cgo 构建带 native 后端；非 cgo 目标构建 fail-closed signer 表面，不提供 native 签名。

### 8.5 pure 签名已移除

pure/bare-loader 研究签名已从代码库、CLI、HTTP handler、providers 与测试中移除：没有 `-backend pure`、没有 `pure` sign-format、没有 `-tags purefixtures`、没有 live-plan `pure` signer kind，也没有响应 scope 头。服务端不得在 v1 或 legacy 端点暴露任何替代非 native 签名模式。

---

## 9. 取消、超时与并发语义

| 取消/超时位置 | 分类 | 动作 |
|---|---|---|
| 本地校验（HTTP 发送前） | 本地确定失败 | 不发网络；调用方可修正输入 |
| 后端调用前请求 context 已取消 | `408 REQUEST_ABORTED`、`not_sent` | 不调用后端 |
| 等待 worker 准入/gate 时取消（写帧前） | `408 REQUEST_ABORTED`、`not_sent` | 未写帧 |
| 写/读 worker 帧期间取消（越界后） | `WorkerAmbiguousError` → `500 UNKNOWN`、`unknown` | 退役 generation；绝不重放 |
| worker 写帧后退出/崩溃/OOM | 同上 | 退役 generation；绝不重放 |
| 进程内 native 调用被超时/取消 | `500 UNKNOWN`、`unknown` | 不声称回滚；绝不重放 |
| 客户端 HTTP 超时/取消/断连 | unknown（`ErrOutcomeUnknown`+`ErrNetwork`） | 绝不自动重放 |
| 优雅关闭时请求仍在预发送队列 | `503 SIGNER_UNAVAILABLE`、`not_sent` 或关闭拒绝 | 客户端可作为新尝试重试 |
| 在途时强杀进程 | 客户端观察到传输失败 → unknown | 绝不自动重放 |

要求：

- 认证/解析/准入必须有界（`max_request_bytes`、header 限制、有界队列）。
- 发送前排队等待必须可取消且分类 `not_sent`。
- Health readiness 检查应有界（handler 对 `CheckReady` 使用 2s 超时；worker 启动有 startup timeout）。
- 一旦发送/准入并越过边界，不得为同一请求启动第二次后端计算。
- 并发模型：单 active native 模块/worker 串行；有界准入立即拒绝超额（`SIGNER_BUSY`），绝不使用事件流 drop-oldest/静默丢弃语义。
- v1 不定义多 worker 横向扩展；参考实现使用单 active 后端/worker generation。任何未来多 worker 设计必须保留逐请求 fencing 与相同 delivery 语义。

---

## 10. Health、readiness 与 QQ 验收边界

- `GET /gooq/v1/health` 需要认证、有界、不签名。`200`+`ready:true` 表示可尝试新签名；`503`+`ready:false` 表示不要发送签名流量。
- health `ready` 只反映本地能力。`signature_validity` 在确切 profile 有权威验收证据前必须为 `NOT_VERIFIED_WITH_QQ`。health、模块哈希、48 字节签名、本地 KAT 与合成 HTTP 测试都不证明 QQ 登录/消息/上传/接收端送达。
- 支持发现的客户端应在首次使用/重连/重启后检查 health，校验 `protocol`、`interface`、`ready`、`profile.version`、`profile.module_sha256`、`limits`、`capabilities.sign`。不匹配/缺失能力必须失败关闭，不得降级 legacy/unsigned。
- 缓存的 readiness 不能覆盖后续签名响应；先前 ready 后收到 `503 SIGNER_UNAVAILABLE` 或其他签名错误，必须按签名结果处理。
- health `503` 是 `ready:false` 健康文档，不是签名尝试，也不是 `SIGNER_OUTCOME_UNKNOWN`。
- readiness 不得泄露秘密或后端诊断。

---

## 11. 优雅关闭、drain 与重启

1. 优雅关闭（参考服务 SIGINT/SIGTERM）：停止接收/准入；未发送排队工作明确拒绝为 `503 SIGNER_UNAVAILABLE`（`not_sent`、可重试）或关闭监听器；已准入在途请求在关闭截止时间内完成，否则被截断。
2. 参考服务 HTTP 关闭超时 5 秒；超时则强制 close server 并返回错误（进程退出）。在 worker/native 请求在途时强制终止会让该尝试对客户端成为 unknown；客户端必须把传输失败归为 unknown 并绝不自动重放。
3. Worker 后端关闭时停止新交换、拒绝预发送排队者并退役/终止 active worker；任何发送后中断为歧义且绝不重放。
4. 重启后的新进程必须重新验证 module/profile/dependency 与 worker READY 身份后才能宣告 ready/health 200。
5. 关闭过程不得把签名、token 或 packet 包体写进日志或 readiness 事件。参考启动 readiness 事件只含 `event:"signer_ready"`、`version`、`module_sha256`。

---

## 12. 可观测性、日志与秘密卫生

禁止进入日志、错误信封、指标标签或诊断：

- Bearer token 或 token 文件内容；
- 原始 packet 包体或完整 command payload（仅允许脱敏/聚合的操作计数）；
- 签名/token/extra 字节（成功 signed 响应本身除外）；
- native 原始错误文本、堆栈、文件路径、环境变量转储或带凭据的请求 URL。

允许的遥测：

- 请求/admitted/busy/rejected 计数；
- worker generation、PID、最后结果类别（`OK`、`SIGN_FAILED`、`TIMEOUT`、`CANCELED`、`WORKER_LOST`、`STARTUP_FAILED` 等）；
- 延迟与就绪状态；
- 符号错误 `code/category/retryable/delivery` 与回显 `request_id`。

参考加固：

- HTTP 服务端 `ErrorLog` 丢弃 net/http 日志；handler 只写固定 JSON 信封。
- `GooqSignerError.Error()` 只格式化 code/category/delivery/HTTP status，不含响应体或 cause；网络错误折叠为 `ErrNetwork`，不泄露 URL/token。
- Readiness 输出只打印 event/version/module SHA-256。

---

## 13. 安全与部署要求

1. **仅 loopback/TLS**：默认监听 `127.0.0.1:8080`；监听器校验只接受字面 loopback IP 与端口。未经单独认证、加固的反向代理和显式威胁评审，禁止通配/公网绑定。明文 HTTP 仅 loopback；远程必须 TLS 1.2+。
2. **专用 OS 账号与权限**：模块目录文件 root 所有只读；token 文件 `0400`/`0600` 或密钥库；session 文件受保护；token 绝不进命令行参数或 URL。参考 PC CLI 从 `-sign-token-file` 或 `GOOQ_SIGN_TOKEN` 读取（不能同时配置），服务端从 `-token-file` 读取（恰好 64 位小写 hex、有界文件大小）。
3. **Token 强度与比较**：参考服务端要求恰好 64 位小写 hex（32 随机字节）；常量时间比较；恰好一个 Authorization 头；认证先于解析/路由。
4. **模块固定与校验**：profile 版本 + wrapper.node SHA-256 + 依赖哈希（libbugly.so/libcrbase.so）+ 固定入口偏移必须匹配 `module.json` 与内置 profile 表；未验证/未知文件/偏移失败关闭。安装 OS 包/模块时不得关闭包/TLS 校验。
5. **Worker 隔离加固**：worker 无 token、无 HTTP 监听、stdout/stderr 与 IPC 隔离、有界 IPC、单在途调用；发送后歧义退役 generation。宿主机策略在支持时建议 `MemorySwapMax=0`、`LimitCORE=0`、worker 无网络、最小文件权限。
6. **禁止假签名/unsigned fallback**：不支持的平台/profile/后端、校验失败、后端错误、worker 错误、畸形响应都必须失败关闭。`SignProvider` 绝不凭空生成签名或静默 unsigned；`AllowUnsignedCompatibility` 是默认 live CLI 之外的显式 legacy 兼容选项，不属于 GOOQ Signer 标准 1.0。
7. **HTTP 响应卫生**：`Content-Type: application/json`、`Cache-Control: no-store`、`X-Content-Type-Options: nosniff`、显式 `Content-Length`；拒绝 query/不支持的 transfer/content encoding；不跟随重定向；有界 header/body/超时。
8. **精确 key 解析与资源界限**：拒绝未知/重复 key、`null`、错误类型、溢出、非规范 hex 与尾随 JSON；限制 body/command/ID/签名长度。
9. **无替代签名后端**：生产二进制不含 pure/bare-loader 模式、调试 fixture 钩子或测试熵/时间注入；随着 pure 签名移除，确定性 fixture 构建标签也已删除。
10. **致谢/许可卫生**：保留上游许可/声明文件（`LICENSE`、`NOTICE.md`、`signer/native/LICENSE`）；致谢不改变许可义务。

---

## 14. 威胁模型

### 14.1 资产

- Bearer token 与 token 文件内容。
- 官方模块完整性与固定 profile/offset 信任。
- 传输中的签名 bytes/token/extra 与 packet 内容。
- 合法本地客户端签名服务的可用性/正确性。
- worker generation/请求绑定完整性。

### 14.2 对手与假设

- **本地未认证进程**：假设可连接 loopback；Bearer token + 认证先于解析 + 常量时间比较阻止无 token 使用。token 保密依赖文件权限/OS 账号隔离。
- **远程 TLS 上的网络攻击者**：由 TLS 1.2+ 校验防护；明文 HTTP 仅允许 loopback；禁用重定向阻止 token 转发。
- **畸形/恶意已认证请求**：受认证、严格精确 schema、body/header 限制、预发送校验与有界准入约束；验证通过前无法进入 native 签名。
- **被攻破/崩溃的 worker**：父进程将发送后错误视为歧义、退役 generation、绝不在新 worker 重放；READY 身份绑定防止替换模块/PID/版本被接受。
- **本地内存读取/root 攻击者**：可读取 signer/worker 内存与 token；需要协议之外的 OS 隔离/沙箱；返回的签名 bytes/token 不对此类攻击者保密。
- **被攻破的客户端**：可以忽略重放/禁止重试规则并发送任意请求；服务端“一请求一计算”与 generation fencing 减少意外重复计算，但无法强迫恶意客户端遵守协议。
- **宿主/环境操纵**：未验证模块字节/偏移或依赖替换必须被哈希校验拒绝；部署必须保持模块文件/依赖只读、root 所有。

### 14.3 残余风险

- 任何协议都无法保证 QQ 服务器接受；真实登录/消息/接收端验收需要专用账号、接收端证据和人工授权。
- 本地 native 模块是加载进 signer/worker 进程的第三方可执行代码；其内存安全/行为超出协议控制。Worker 隔离能遏制崩溃/歧义，不能遏制任意代码控制流被攻破。
- 通过 OS 级检查、弱文件权限或侧信道泄露 token 不在 HTTP 协议保证范围内。
- 发送后边界之后的强制关闭/崩溃或网络分区始终留下歧义；协议通过禁止重放与暴露 unknown 缓解，而不是假装回滚。
- 参考 loopback HTTP 不加密流量；需要 TLS 时由部署/正确配置的 TLS 终止提供。

---

## 15. 一致性要求与测试矩阵

### 15.1 服务端必须（GOOQ Signer 协议 1.0）

1. 精确实现 [`GOOQ Signer 接口格式 1.0`](signer-interface.md)（认证先于解析、精确 schema、限制、精确错误码表）。
2. 在就绪/监听前验证固定 profile/模块/依赖哈希；失败关闭。
3. 只在预发送失败时返回 `not_sent`；所有发送后/歧义/后端失败（包括 `WorkerAmbiguousError` 包装的取消/超时）必须 `SIGNER_OUTCOME_UNKNOWN/unknown`。
4. 进程内 native 状态串行；准入有界；超额 `SIGNER_BUSY`；绝不静默丢弃/重放。
5. worker 模式下验证 READY 身份（version/hash/PID/generation）；发送后失败退役 generation；绝不重放被中断尝试。
6. 每个已接受请求最多调用一次后端；绝不重签旧 sequence/body；request_id 只用于关联。
7. 无权威证据时保持 `signature_validity:"NOT_VERIFIED_WITH_QQ"`；health 不签名。
8. 错误/日志脱敏 token/包体/签名/native 细节；设置 no-store/nosniff/JSON 头。
9. 不暴露 pure/bare-loader 签名端点/模式/scope 头；只有校验通过的固定 native 后端（进程内或隔离 worker）。
10. 优雅 drain/关闭不把被中断的在途工作声称为已知结果。

### 15.2 客户端/SDK 必须

1. 只构造合法配置（loopback/TLS URL 规则、token、UIN、GUID、QUA、profile pin）；本地非法输入不发网络。
2. 支持可选 health 发现并严格校验 schema/profile/hash/limits/capability；绝不静默降级 legacy/unsigned。
3. 每次尝试新的唯一 `request_id` 与新 sequence；重试绝不复用；绝不向 v1 路由发送 legacy payload。
4. 严格校验成功信封、回显 ID、profile version/module hash/marker、规范 hex 与解码界限；严格校验错误信封与 `retryable => not_sent` 不变量；拒绝 >1 MiB 响应。
5. 按 §7 分类；暴露带 delivery/unknown 状态的类型化错误（参考 `GooqSignerError`、`ErrOutcomeUnknown`）。
6. 仅对合法 `not_sent`+`retryable:true` 的 `SIGNER_BUSY`/`SIGNER_UNAVAILABLE` 做有界退避+抖动自动重试，每次都是新尝试；绝不自动重试 unknown/传输/超时/重定向/畸形/4xx。
7. 失败关闭，绝不伪造/unsigned；绝不把 health/签名称作 QQ 验收。
8. 旧研究/scope 头不再被期待；客户端没有 research scope 支持，异常响应按 unknown 拒绝。

### 15.3 最低协议一致性测试场景

| # | 场景 | 期望 |
|---|---|---|
| 1 | Health ready 精确 schema | `200`、`ready:true`、`interface:gooq-signer-http/1`、limits/capabilities 正确、后端零签名调用 |
| 2 | Health 未就绪（worker 启动失败/闭门/gate 失败） | `503` 同 schema `ready:false`、无签名副作用 |
| 3 | Health 缺失/错误认证或 query/错误方法 | `401 UNAUTHORIZED` / `404 NOT_FOUND` v1 错误信封、零后端调用 |
| 4 | 合法 v1 签名请求 | `200 signed` 精确 schema；后端仅调用一次且 command/sequence/body 匹配；回显 ID |
| 5 | 各类非法 schema/域/框架请求 | `400 INVALID_REQUEST not_sent`、回显 ID 规则正确、零后端调用 |
| 6 | Worker 准入满（`ErrWorkerBusy`） | `503 SIGNER_BUSY not_sent retryable:true`；以新 ID/新 sequence 的新尝试可成功 |
| 7 | 发送前 worker closed/unavailable/启动失败 | `503 SIGNER_UNAVAILABLE not_sent retryable:true` |
| 8 | 预发送 context 取消 / 裸 ContextBackend 取消 | `408 REQUEST_ABORTED not_sent retryable:false` |
| 9 | 发送后 worker 取消/超时/签名失败/崩溃（`WorkerAmbiguousError` 包装 context 错误/`ErrSignatureUnavailable`） | `500 SIGNER_OUTCOME_UNKNOWN unknown retryable:false`；generation 退役；绝不重放 |
| 10 | 后端空/超长签名形状 | `500 SIGNER_OUTCOME_UNKNOWN unknown` |
| 11 | 客户端收到重定向/传输错误/超时/断连/畸形/非法信封/ID 不一致 | 类型化 outcome unknown；零自动重放 |
| 12 | 客户端收到合法 503 BUSY/UNAVAILABLE 后重试 | 重试使用新 `request_id` 与新 sequence，有界退避；后端绝不看到相同 ID/sequence 两次 |
| 13 | Worker 空闲死亡发生在发送新请求前 | 下一个新请求预发送启动新 generation 并成功，不重放 |
| 14 | 优雅关闭时存在排队/在途工作 | 排队者预发送拒绝 unavailable/closed；在途完成或歧义；越界后不制造虚假 `not_sent` |
| 15 | 重启/校验失败/模块哈希不匹配 | 校验通过前不监听/不 ready；未知 profile 失败关闭 |
| 16 | pure sign-format/backend/tags/scope 头不存在 | CLI 拒绝 `pure`；无该 HTTP 后端；不发送 scope 头 |

### 15.4 参考测试位置（信息性）

- `signer/handler_v1_test.go`：v1 health/success、readiness 503、认证/路由、校验矩阵、后端分类（含 `WorkerAmbiguousError` 取消/超时）、预发送中止。
- `signer/handler_test.go`：legacy 传输/认证/schema 界限与通用错误行为。
- `common/sign/gooq_signer_provider_test.go`：v1 请求字节/头/request ID、结构化错误、畸形信封、传输/重定向、校验/白名单。
- `cmd/gooq/main_test.go`、`cmd/gooq-signer/main_test.go`：provider 格式选择、配置校验、worker 边界、纯 native 服务端配置。
- `signer/worker_backend_test.go`、`signer/worker_protocol_test.go`：worker 状态机、IPC/generation fencing、歧义/关闭/超时（在支持的 Linux worker 环境执行 native 部分）。
- `internal/livetest/*_test.go`：live plan 校验；`pure` signer kind 被拒绝。

---

## 16. 版本化、演进与互操作

- 标准版本 `1.0` = 接口 `gooq-signer-http/1` + 协议 `gooq-signer/1.0`，同时在 URL、JSON 与 health 中版本化；health 公布 limits/capabilities。
- v1 wire 对象精确闭合；任何新字段/状态/路由都属于 wire 变化，需要 `/gooq/v2/` + 新 protocol/interface 标识。
- 新服务端错误码只能在既有分类/分类规则内兼容扩展，且旧客户端必须能按 `delivery`/`retryable` 安全分类；参考客户端对未知 code 保留信封字段，并只对合法 `not_sent`+`retryable` 应用自动重试。
- 新 profile 版本必须作为显式固定身份加入，带校验过的模块/依赖哈希与入口偏移；禁止自动探测选择。
- 客户端对未知 `interface`、protocol 不匹配、缺少 capability、未知响应 key 或意外 `signature_validity` 必须失败关闭；不得猜测/降级/回退。
- 互操作矩阵：

| 服务端端点 | v1 客户端 | 旧客户端 |
|---|---|---|
| `/gooq/v1/*` | 完整标准 | 不适用 |
| `/api/sign/sec-sign`（旧 V2 适配） | 不得使用/降级 | 仅兼容适配 |
| `/`（旧 legacy 适配） | 不得使用/降级 | 已弃用适配 |
| `/health`（旧健康检查） | 不得当作 v1 发现接口 | 仅兼容适配 |
| pure/bare-loader | 已移除 | 已移除 |

- 从旧 V2/legacy 迁移到 v1 是客户端 provider/配置变化（`-sign-format gooq-v1`、`GooqSignerProvider`）；native 后端签名语义与安全不变量不变。

---

## 17. 参考实现地图（信息性）

| 层 | 符号 / 文件 |
|---|---|
| HTTP 认证/路由/框架 | `signer/handler.go`（`ServeHTTP`、`authenticated`、`readStrictJSONPayload`） |
| 严格 JSON | `signer/json.go`（`decodeJSONObject`、`requiredJSONField`）、`signer/handler_v1.go`（`v1ExactKeys` 等） |
| v1 health/sign/错误分类 | `signer/handler_v1.go`（`healthV1`、`signV1`、`writeV1Error`） |
| 后端接口与错误 | `signer/backend.go`、`signer/worker_protocol.go`（`ErrWorkerBusy`、`ErrWorkerClosed`、`ErrWorkerUnavailable`、`ErrWorkerAmbiguous`、`WorkerAmbiguousError`、`ErrSignatureUnavailable`） |
| Worker 后端/generation/IPC | `signer/worker_backend.go`、`signer/worker_protocol.go`、Linux IPC/平台文件 |
| Native 后端/模块校验 | `signer/native*.go`、`signer/module.go`、`signer/profile*.go`、`signer/native/native.c` |
| Provider/客户端分类 | `common/sign/gooq_signer_provider.go`（`GooqSignerProvider`、`GooqSignerError`、`ErrOutcomeUnknown`、`NewGooqSignerProvider`） |
| Provider HTTP 助手 | `common/sign/http.go`（`httpClient`、`parseSignURL`、禁用重定向、TLS 最低 1.2、响应界限） |
| 服务端 CLI | `cmd/gooq-signer/main.go`、`cmd/gooq-signer/worker_mode.go`（`-directory`、`-token-file`、`-version`、`-listen`、`-worker-isolation`、隐藏 `-internal-worker`） |
| PC CLI | `cmd/gooq/main.go`（`-sign-format gooq-v1|compat-v2|legacy`、`-sign-token-file`、`GOOQ_SIGN_TOKEN`） |
| Live acceptance plan | `internal/livetest/plan.go`、`internal/livetest/pc_factory.go`（legacy/v2 signer kind；`pure` 被拒绝） |

---

## 18. 致谢与变更控制

相关上游项目与贡献致谢见仓库 [`ACKNOWLEDGEMENTS.md`](https://github.com/wzaidev/gooq/blob/main/ACKNOWLEDGEMENTS.md)、[`NOTICE.md`](https://github.com/wzaidev/gooq/blob/main/NOTICE.md) 以及本站[致谢](acknowledgements.md)。致谢仅作说明并保留各自独立许可声明，不代表背书。

本协议文档与[接口格式 1.0](signer-interface.md)、[标准总览](signer-standard.md)一起版本化。任何行为/wire 变更都必须升级版本并更新一致性测试向量。
