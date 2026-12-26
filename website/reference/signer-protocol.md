# GOOQ Signer 协议 1.0

GOOQ 签名服务器标准是**两件事**：

1. **接口格式**：[`GOOQ Signer 接口格式 1.0`](signer-interface.md) 定义 HTTP/JSON wire format（端点、字段、限制、headers、错误信封）。
2. **协议（本页）**：`gooq-signer/1.0` 定义行为语义：生命周期、请求身份、预发送/歧义结果、重试规则、worker generation、取消、就绪、关闭、安全和一致性。

接口格式回答“传输什么字节”；协议回答“这些交换如何行为”。两者缺一不可。

> 规范原文：[`spec/signer/gooq-signer-protocol-v1.md`](https://github.com/wzaidev/gooq/blob/main/spec/signer/gooq-signer-protocol-v1.md)

## 1. 角色与信任边界

```text
gooq 客户端/SDK
      │  HTTPS 或 loopback HTTP + Bearer + GOOQ v1 JSON
      ▼
GOOQ signer HTTP 父进程
  ├─ 认证 / 严格字段校验 / 请求关联
  ├─ 预发送准入 / 有界队列 / 生命周期
  ├─ 进程内 native backend（进程全局模块，必须串行）
  └─ worker isolation backend
          │ 专用 IPC fd3/fd4
          ▼
       worker 子进程（无 token、无监听端口，只加载已校验 native 模块）
```

- **客户端**：选择 profile/QUA，创建新的 `request_id` 和新 `sequence`，严格校验响应并分类结果。
- **HTTP 父进程**：认证、解析/校验、准入、转发、整形响应；绝不伪造签名。
- **Backend**：进程内 native、隔离 worker 或显式范围内的 research backend。
- **Worker**：子进程，不接收客户端 token，不监听 HTTP，只通过专用 IPC 执行单并发签名；stdout/stderr 与 IPC 隔离。
- **QQ 服务器**：外部验收边界；health 和合成测试都不能证明 QQ 接受。

## 2. 服务端生命周期

```text
STARTING ──profile/模块哈希校验──> READY ──busy/队列拒绝──> READY
    │                              │
    │ 校验/启动失败                 ├──drain/关闭──> DRAINING ──> CLOSED
    └──────────> FAILED/CLOSED     └──worker 丢失──> READY
                                        （下一个新请求创建新 generation）
```

要求：

1. 开始监听/宣告 ready 前，必须验证选定 pinned profile、模块 SHA-256 以及依赖清单哈希；未验证或哈希不匹配绝不 ready。
2. 默认是 pinned `native` profile。参考 profile：`3.2.19-39038`、`3.2.35-54395`、`3.2.36-55123`。profile 必须显式选择，生产不得自动探测未知 offset。
3. `GET /gooq/v1/health` 仅在服务和 backend 能够尝试新签名请求时返回 `ready:true`；未就绪返回 `503` + `"ready":false`，不得接受签名流量。
4. `ready:true` 不代表 QQ 接受；除非有该 profile 的真实 QQ 验收证据，`profile.signature_validity` 必须保持 `NOT_VERIFIED_WITH_QQ`。
5. drain/closed 期间必须拒绝新请求（`503 SIGNER_UNAVAILABLE`，`not_sent`，`retryable:true`）或在 listener 层拒绝；在途请求必须完成或按协议分类，强杀导致 unknown。
6. 服务端不得报告一个与已校验模块不一致的 profile。

## 3. 客户端生命周期

```text
DISCOVER ──health ready 且 profile 匹配──> READY
   │                                         │
   │ health 503 / 未就绪 / profile 不匹配     │ 创建新 attempt
   ▼                                         ▼
FAIL_CLOSED                             SIGNING
                                              │
                    ┌─────────────────────────┼─────────────────────────┐
                    │                         │                         │
              200 signed 且严格校验      delivery=not_sent          delivery=unknown 或
                    │                         │                    传输/超时/重定向/非法响应
                    ▼                         ▼                         ▼
                 VALIDATED             DEFINITE_REJECTION          OUTCOME_UNKNOWN
                    │                         │                         │
                  成功             仅 retryable=true 时可              失败关闭
                                   以“新请求”有限重试               绝不自动重放
```

1. **DISCOVER**：带认证调用 `/gooq/v1/health`，校验 `protocol/interface/ready/profile.version/profile.module_sha256/signature_validity/limits/capabilities`。
2. 未 ready 或 profile/hash 不匹配必须失败关闭，不应继续发送 `/gooq/v1/sign`；可稍后作为新操作重新 discovery。
3. **READY → SIGNING**：生成新的唯一 `request_id`（例如 UUIDv4）并使用新的 QQ packet sequence，构造精确请求。
4. **VALIDATED**：收到 `200 signed` 后必须校验全部字段严格匹配；全部通过后才能把签名交给调用方。
5. **DEFINITE_REJECTION**：`delivery:"not_sent"` 表示后端计算没有发生；修正输入/配置后可作为新请求重试，只有 `retryable:true` 才允许 SDK 做自动有限重试，且必须新 ID/新 sequence。
6. **OUTCOME_UNKNOWN**：任何 `delivery:"unknown"`、传输错误、超时、断连、重定向、非法/矛盾响应都表示可能已到达签名后端；必须失败关闭且绝不自动重放。

## 4. 请求身份、sequence 与 profile 绑定

### 4.1 `request_id`

- `request_id` 是**关联 ID**，不是服务端幂等键；服务端不缓存结果，也不保证按它去重。
- 每次新的签名尝试必须使用新的 `request_id`；重试/重放不得复用旧 ID。
- 服务端解析出合法 ID 时必须在成功响应和错误信封里回显；无法解析时返回 `""`。
- 成功响应必须原样回显请求 ID，不一致属于非法响应 → `unknown`。

### 4.2 `sequence`

- `packet.sequence` 是有符号 int32 QQ/SSO sequence。
- 每次新签名尝试（包括 503 后的新请求、以及在确定拒绝后重新发起的请求）必须使用新的 sequence。
- 服务端不得重放、重新签名或自动重算旧 sequence/body；每个接受的请求恰好调用一次 backend。
- 不得把旧包体与新签名混用。

### 4.3 Profile / QUA 绑定

- `profile` 必须同时等于服务端当前 profile 与 `client.qua` 编码的版本。
- 服务端在调用 backend 前校验二者；不匹配返回 `400 INVALID_REQUEST`（`not_sent`）。
- 参考实现支持锁定 Linux PC QUA；版本不匹配的 QUA 被拒绝。
- 客户端接受签名前必须校验响应 profile version/module hash 与期望 profile 一致。

## 5. 结果模型

每次签名尝试只有三种结果。

### 5.1 Signed

- HTTP `200`，`status:"signed"`，完整合法成功信封。
- `request_id` 回显、profile 元数据、`signature_validity`、各 hex 字段及长度全部合法。
- 结果：**已签名**。但 QQ 仍可能拒绝，验收在外部。

### 5.2 Definite not sent

- 合法 GOOQ 错误信封且 `delivery:"not_sent"`。
- 服务端保证请求在后端签名执行前被拒绝：认证、字段校验、路由、预发送取消、准入 busy、后端未就绪/关闭。
- 结果：**确定未送达**，可明确报告失败。
- 只有 `retryable:true`（`SIGNER_BUSY`、`SIGNER_UNAVAILABLE`）允许自动重试；且必须是带新 `request_id` 和新 sequence 的**新尝试**，并受调用方退避策略限制。

### 5.3 Outcome unknown

- 合法错误信封 `delivery:"unknown"` / `SIGNER_OUTCOME_UNKNOWN`；或
- 传输错误、连接重置、超时、发送后取消、重定向、非 JSON/畸形响应、request ID 不一致、签名形状非法、非 2xx 但信封不合法、未知 HTTP 状态。
- 结果：**未知**。后端可能已产生或部分产生签名。
- 调用方必须失败关闭，不得自动重放。若调用方决定重新开始签名操作，必须作为新操作使用新 `request_id` 与新 sequence，并在更高层协议状态里考虑第一次结果未知。

### 5.4 判定表

| 观察结果 | delivery | 自动重试 |
|---|---|---|
| `200 signed` 且全部校验通过 | signed | 否（成功） |
| `400/401/404/408` 合法信封 | `not_sent` | 不自动；修正后由调用方发新请求 |
| `503 SIGNER_BUSY` / `SIGNER_UNAVAILABLE` 合法信封 | `not_sent` | 可退避后以新请求有限重试 |
| `500 SIGNER_OUTCOME_UNKNOWN` 合法信封 | `unknown` | 绝不 |
| `3xx` 重定向 | unknown | 绝不 |
| 网络错误/超时/断连 | unknown | 绝不 |
| 非法响应/非法错误信封 | unknown | 绝不 |
| 后端返回空/非法签名形状 | unknown | 绝不 |
| Health `503 ready:false` | 未发起签名 | 稍后重新 discovery |

### 5.5 SDK 重试政策

如果 SDK 实现自动重试：

- 仅对合法信封中 `delivery=="not_sent"` 且 `retryable==true` 的 `SIGNER_BUSY` / `SIGNER_UNAVAILABLE` 重试。
- 有界次数（例如最多 2 次），指数退避 + 抖动，禁止紧循环。
- 每次重试必须生成新 `request_id` 和新 sequence；它不是重放旧请求。
- 绝不自动重试 `SIGNER_OUTCOME_UNKNOWN`、传输失败、重定向、非法响应、400/401/404/408。
- 重试耗尽后向调用方返回 fail-closed 错误。

## 6. 后端执行与歧义边界

### 6.1 预发送阶段（确定 not_sent）

调用 backend 签名前必须完成：

1. 传输/请求头检查与唯一 Bearer 认证。
2. JSON 对象/key/类型/null/重复字段/长度严格校验。
3. `protocol/request_id/profile/QUA/GUID/UIN/command/sequence/body_hex/limits` 校验。
4. readiness/profile 身份检查。
5. backend 准入（有界队列/worker 可用性）。
6. 预发送取消检查（`REQUEST_ABORTED`）。

阶段 1–3 失败映射到 400/401/404；取消映射 408（`not_sent`）；准入满映射 `503 SIGNER_BUSY`（`not_sent`，可新请求重试）；关闭/启动失败映射 `503 SIGNER_UNAVAILABLE`（`not_sent`，可新请求重试）。

### 6.2 发送后边界（歧义）

**post-send boundary** 从请求字节可能送达 backend 开始：

- 进程内 native：进入 native 调用即越界；native 全局状态不可中断，任何失败或无法验证输出都是 unknown。
- Worker：请求帧开始写入 worker stdin 即越界；写入后取消/超时/worker 崩溃/帧不匹配都是 unknown。
- 任何越界后的 backend 失败必须返回 `500 SIGNER_OUTCOME_UNKNOWN` + `delivery:"unknown"`；服务端不得自动重试，也不得在新 worker 上重放同一请求。

### 6.3 Worker 隔离与 generation

`native --worker-isolation` 推荐生产使用：

1. 父进程在启动 worker 前验证模块/profile/依赖哈希；worker 打开模块前再次验证。
2. worker 是**同一个可执行文件**的隐藏 `--internal-worker` 模式；不接收 token，不监听 HTTP；stdout/stderr 与 IPC 隔离。
3. Linux 使用继承的专用 IPC fd3/fd4，帧内绑定 request ID、generation、sequence。native 调试输出从不进入 IPC 流。
4. 每个 worker 同时只处理一个请求。准入有界（参考默认容量 2：1 个 active + 1 个排队，可配置 1–64）；满时明确 pre-send `SIGNER_BUSY`。
5. 父进程必须等待与期望 version/module hash/PID/generation 绑定的 READY 帧；身份不匹配/启动失败属于 pre-send `SIGNER_UNAVAILABLE`。
6. 发送后发生 worker 错误/超时/崩溃/OOM，必须退役当前 generation；新的**新请求**可以创建新 generation，旧请求绝不重放。
7. 排队等待 gate 时取消属于预发送 `REQUEST_ABORTED`；一旦发出后被中断则为歧义。
8. 发送新请求前发现 worker 空闲死亡，可为这个新请求启动新 generation（pre-send 替换）。

### 6.4 进程内 native backend

- 进程全局 native 状态必须串行，一次一个调用。
- 每个进程只有一次 native 初始化机会；失败或部分初始化必须按进程锁存失败，不能换 profile/offset 再试。
- 首次打开前验证模块/依赖清单哈希与 pinned entry offset；生产禁止自动探测未验证 offset。
- 进程内 native 不承诺取消；超时/取消若可能已进入 native 调用必须按 unknown 处理。

### 6.5 Pure / bare-loader 研究范围

- `pure` 是明确的实验研究范围，不是通用生产 Session backend。
- 服务端必须给 pure 后端所有响应（v1 与 legacy）加 `X-Gooq-Bare-Loader-Only: true`。
- 普通 Session 客户端/provider 必须拒绝带此头的响应（`ErrPureSessionUnsupported`）；只有显式研究 provider 可以要求该头。
- 不得把 pure 响应当作真实 QQ Session 签名或宣称 QQ 接受。

## 7. 取消、超时与并发

### 7.1 取消

- 后端准入/发送前的取消属于确定 pre-send（`REQUEST_ABORTED`，`not_sent`）。
- 越过 post-send boundary 后的取消是歧义；v1 映射为 `SIGNER_OUTCOME_UNKNOWN`（`unknown`）。参考 worker backend 将发送后中断包装为歧义并退役 generation。
- 客户端超时不证明未送达；若字节可能已发出或无法证明未发出，必须按 unknown 处理且不自动重放。

### 7.2 服务端超时与排队

- 认证/解析和准入必须有界（`max_request_bytes`、有界队列）。
- 等待发送前的排队必须可取消，并分类 `not_sent`。
- health readiness 检查应有界（参考 2 秒）。
- 请求一旦准入并发送，不得为同一请求启动第二次 backend 计算。

### 7.3 并发

- 单 native 模块：调用串行；并发调用通过有界准入，超额立即 `SIGNER_BUSY`，禁止无限 goroutine/队列增长。
- v1 不定义多 worker 横向扩展；参考服务使用单个 active native backend/worker generation。
- 签名不能使用事件流的 DROP_OLDEST 队列语义；过载必须显式拒绝 `SIGNER_BUSY`。

## 8. Health、关闭与可观测性

### 8.1 就绪协议

- 客户端应在首次签名前、以及重连/重启后调用 `/gooq/v1/health`；缓存的 readiness 不得覆盖后续签名响应。
- Health `503 ready:false` 表示不要发送签名流量；退避后重新 health。
- health 检查不得调用签名操作。
- health 绝不宣称 QQ 接受；`signature_validity` 是边界标记。
- 客户端应拒绝与期望 pinned profile 不一致的 version/module hash。

### 8.2 优雅关闭与 drain

- 优雅关闭时停止接收新请求；已完成准入的请求必须完成，未发送的必须明确分类为 `SIGNER_UNAVAILABLE`（`not_sent`）。
- worker 请求在途时强杀会留下 unknown；客户端必须按 unknown 处理且不自动重放。
- 新进程必须重新验证模块/profile 哈希与 worker READY 身份后才能宣告就绪。

### 8.3 日志与敏感信息

服务端/客户端不得记录、回显或写入诊断：

- Bearer token 或 token 文件内容；
- 原始 packet 包体/命令内容（仅允许脱敏计数）；
- 签名/token/extra 字节（成功响应本身除外）；
- native 原始错误文本、堆栈、环境变量或文件路径。

允许的遥测：请求计数、admitted/busy/rejected、worker generation/PID/结果类别、延迟、就绪状态。错误只包含符号 `code/category/retryable/delivery` 和回显 `request_id`。

## 9. 安全与部署要求

1. **仅 loopback/TLS**：默认 `127.0.0.1:8080`；未经认证反向代理边界不得监听公网/通配地址。
2. **专用 OS 账号与文件权限**：模块文件只读/root 所有；token 文件 `0600` 或密钥库；Session 文件受保护；token 不得进命令行/URL。
3. **Token 强度**：至少 32 字节随机；参考用 64 位小写 hex；常量时间比较；唯一 Authorization 头。
4. **模块锁定**：profile 版本 + module SHA-256 + 依赖哈希 + entry offset 必须匹配；未知文件/哈希必须失败关闭。
5. **Worker 加固**：worker 无 token；stdout/stderr 隔离；有界 IPC；单并发；歧义失败退役 generation；宿主机支持时建议 `MemorySwapMax=0`、`LimitCORE=0`、worker 无网络、最小文件权限。
6. **禁止假签名/unsigned fallback**：不支持的平台/profile/backend/worker 必须失败关闭；SignProvider 绝不凭空生成签名或静默 unsigned。
7. **响应头**：`Cache-Control: no-store`、`X-Content-Type-Options: nosniff`；拒绝 query 和非法传输编码。
8. **范围边界**：pure/bare-loader 必须显式 scope，并被生产 Session 客户端拒绝。

## 10. 威胁模型

- 本地客户端主机和 signer 服务在配置信任边界内；Bearer token 防止无 token 的本地进程调用 loopback。
- 能读 signer/native worker 内存的攻击者可获得签名或 token；需要 OS 隔离和敏感信息卫生。
- 被攻破的客户端总能发送签名并忽略客户端重放规则；服务端“一次请求一次调用”和 worker generation fencing 只能减少意外重复，不能强迫恶意客户端遵守协议。
- 签名 bytes 返回后不再是秘密；协议保护传输和错误中的 token/包体，不保护预期客户端。
- 任何协议都不能保证 QQ 服务器接受签名。真实验收需要专用账号和接收端证据。

## 11. 一致性要求

### 11.1 服务端必须

1. 实现精确的 v1 接口（[`signer-interface.md`](signer-interface.md)）。
2. 先认证再解析 body；常量时间 token 比较；唯一 Bearer 头。
3. 调用后端前拒绝未知/重复 key、null、错误类型、非小写/奇数 hex、query/编码/超限 body。
4. 校验 protocol/profile/QUA/GUID/UIN/sequence/limits。
5. 只有未尝试后端签名计算时才返回 `not_sent`；所有后端/发送后失败必须是 `unknown` `SIGNER_OUTCOME_UNKNOWN`。
6. native 状态串行；歧义时退役 worker generation；绝不重放请求/sequence。
7. 保持 `signature_validity = NOT_VERIFIED_WITH_QQ`（除非有 QQ 证据）；传播 pure scope 头。
8. 错误和日志中脱敏敏感信息/包体/native 详情。

### 11.2 客户端必须

1. 通过 `/gooq/v1/health` 发现并校验 protocol/interface/ready/profile/hash/limits。
2. 每次尝试生成新的唯一 `request_id` 与新 sequence；重试绝不复用。
3. 发送规范精确请求；本地非法输入在发包前拒绝。
4. 返回签名前校验完整成功信封、回显 request ID、profile 元数据、`signature_validity` 和 hex/长度。
5. 按 §5 分类；只对合法 `503` `not_sent` `retryable:true` 做有界退避自动重试，并作为新尝试。
6. 绝不自动重试 `SIGNER_OUTCOME_UNKNOWN`、超时、传输错误、重定向、非法响应、4xx（除调用方修复后显式新请求）。
7. 普通 Session 拒绝 bare-loader scope 响应。
8. 失败关闭；绝不回退 unsigned 或静默降级到 legacy。

### 11.3 最低一致性测试场景

1. Health 200 精确 schema；未就绪 503 `ready:false`；缺失/错误认证 401。
2. 正常签名 200 精确 schema，后端只调用一次，command/sequence/body 匹配。
3. 各类非法字段返回 400 `INVALID_REQUEST` `not_sent` 且不调用后端：未知/重复 key、大写 hex、null、profile 不匹配、QUA 不匹配、超限。
4. `SIGNER_BUSY` / `SIGNER_UNAVAILABLE` 返回 503 `not_sent`；客户端可用新 ID/新 sequence 重试。
5. 后端普通失败/worker 歧义 → 500 `SIGNER_OUTCOME_UNKNOWN` `unknown`；客户端绝不自动重试且 generation 退役。
6. 传输断开/超时/重定向/非法响应 → 客户端判定 unknown 且不重放。
7. Pure 后端响应带 scope 头；普通客户端拒绝。
8. 重启/worker 未就绪不得宣告 ready；关闭不能留下未分类的在途请求。

## 12. Legacy 兼容说明

旧版 V2（`/api/sign/sec-sign`）、legacy（`/`）和旧 `/health` 与 v1 共享经过加固的 backend/worker 隔离，但**不属于** GOOQ Signer Protocol 1.0：

- 它们没有 v1 的 `request_id`、严格精确 key、`delivery/retryable` 结果分类。
- 新集成必须使用 `/gooq/v1/*`；迁移只是客户端配置变化，不改变签名 backend 语义。
- 不得把 legacy 响应重新解释为 v1 结果。
