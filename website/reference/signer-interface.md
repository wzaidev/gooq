# GOOQ Signer 接口格式 1.0

接口格式 1.0（`gooq-signer-http/1`）是 **GOOQ Signer 标准 1.0** 的 wire contract，定义“交换什么字节”。它必须与[协议 1.0](signer-protocol.md)一起使用；标准总览见 [GOOQ Signer 标准 1.0](signer-standard.md)。

- **接口格式 1.0（本页）**：端点、精确 JSON 对象、字段约束、HTTP 头、限制、错误信封与错误码注册表。
- **[协议 1.0](signer-protocol.md)**：生命周期、请求身份、预发送/发送后边界、结果分类、重试禁令、worker generation、取消、就绪、关闭、安全、威胁模型与一致性测试。

只实现本页不能声称符合 GOOQ Signer 标准 1.0。

> 规范原文：[`spec/signer/gooq-signer-interface-v1.md`](https://github.com/wzaidev/gooq/blob/main/spec/signer/gooq-signer-interface-v1.md)

接口路径是新的 `/gooq/v1/*`，不是旧 V2 或 legacy 接口的包装。`GET /health`、`POST /api/sign/sec-sign`、`POST /` 只是兼容适配器（§11）。pure/bare-loader 签名已移除，标准只允许校验通过的固定 native 模块在进程内或隔离 worker 中签名。

---

## 1. 术语

| 术语 | 含义 |
|---|---|
| **客户端** | 调用 `/gooq/v1/*` 的任意进程，包括参考 `GooqSignerProvider` 与 CLI |
| **签名服务 / Signer** | 提供认证 loopback/TLS `/gooq/v1/*` 的服务 |
| **后端 / Backend** | 执行签名计算的固定 native 模块：进程内 native 或隔离 native worker |
| **Profile** | 固定构建标识：`version`、已校验 `module_sha256`、依赖哈希与入口偏移 |
| **签名尝试 / Attempt** | 一次 `POST /gooq/v1/sign`，具有唯一 `request_id` 与一个 packet `sequence` |
| **Delivery** | 服务端能证明尚未尝试后端签名（`not_sent`）或无法证明（`unknown`） |
| **精确对象 / Exact object** | key 集合完全等于规定集合；无未知/重复/缺失 key、无 `null` 必填值 |
| **规范小写 hex** | 偶数长度、仅 `[0-9a-f]`，表示字节；空串仅在明确允许处有效 |
| **参考实现** | 仓库内 `signer/`、`common/sign/`、`cmd/gooq-signer` 的 Go 实现（信息性） |

“预发送 / post-send boundary / 歧义 / generation / 准入 / 退役”等术语定义在协议文档。

---

## 2. 设计目标

1. **独立 wire contract**：只依赖 HTTP + JSON，不复用 legacy payload key、错误字符串或隐式默认值。
2. **构造即严格**：对象 key 精确闭合；拒绝未知 key、重复 key、`null`、错误类型、浮点/null 溢出整数、大写/奇数 hex、尾随 JSON。
3. **双重版本化**：路径 `/gooq/v1/`；body `"protocol":"gooq-signer/1.0"`；health 额外带 `"interface":"gooq-signer-http/1"`。
4. **错误内置结果分类**：每个签名错误信封都含 `code/category/retryable/delivery`；`not_sent` 是服务端保证，`unknown` 禁止自动重放。
5. **不泄露秘密**：错误信封绝不含 Bearer token、原始包体、签名字节、native 错误、路径、环境变量或堆栈。
6. **无 pure/bare-loader 签名面**：只有校验通过的固定 native 模块可签名；不存在研究后端/scope 响应头。

---

## 3. 端点一览

| 方法 | 路径 | 认证 | 成功状态 | 用途 |
|---|---|---|---|---|
| `GET` | `/gooq/v1/health` | 必须 | `200` ready；`503` not ready | 就绪与能力发现；绝不调用签名执行 |
| `POST` | `/gooq/v1/sign` | 必须 | `200 signed` | 执行恰好一次签名尝试 |

`/gooq/v1/` 下其他路径、错误方法或带 query 的请求在认证后返回 `404 NOT_FOUND`。data 模型没有其他成功状态。

---

## 4. 传输、认证与 HTTP 框架

### 4.1 传输规则

- 服务端只能监听 TLS，或绑定到字面 loopback（`127.0.0.1`、`::1`）或解析到 loopback 的 `localhost` 上的明文 HTTP。参考客户端和参考监听器都拒绝非 loopback 的明文 HTTP。
- HTTPS 建议 TLS 1.2+；参考客户端对默认 `*http.Transport` 将最低 TLS 提升到 1.2，自定义 transport 自行负责。
- 双方都不跟随 `3xx` 重定向。参考客户端以 `http.ErrUseLastResponse` 禁用重定向，并把 `3xx` 归为 `REDIRECT_NOT_ALLOWED` / outcome unknown。
- base URL 可带路径前缀；参考客户端在保留已有前缀的前提下追加 `/gooq/v1/health`、`/gooq/v1/sign`。
- base URL 禁止 userinfo（`user:pass@host`）与 fragment（`#...`）。
- `/gooq/v1/*` 请求禁止 query string 或 fragment。带 `?`（含裸 `?`）在认证后返回 `404 NOT_FOUND`、`not_sent`。fragment 不会被 HTTP 发送，客户端不得构造。
- 签名请求禁止 `Transfer-Encoding` 与 `Content-Encoding`，任一出现都在读 body 前返回 `400 INVALID_REQUEST`。
- `POST /gooq/v1/sign` 必须有已知、正数且在限制内的 `Content-Length`。chunked、未知长度（`<0`）、零长度、重复 `Content-Length` 都被拒绝。

### 4.2 认证

每个 `/gooq/v1/*` 请求（包括 health）必须携带恰好一个头：

```http
Authorization: Bearer <token>
```

1. **恰好一个 `Authorization` 头值**。缺失、重复、小写 `bearer`、双空格、尾随空格或非精确 `Bearer <token>` 一律 `401 UNAUTHORIZED`。
2. **认证先于路由与 body 解析**。任何 `/gooq/v1/*` 路径缺失/错误认证都返回 `401 UNAUTHORIZED`，即使路径未知、方法错误或带 query。错误体是 GOOQ 错误信封，`request_id:""`。
3. **常量时间比较**。参考服务端用 `crypto/subtle.ConstantTimeCompare` 比较完整期望字符串，认证结果不依赖 body 解析。
4. **Token 强度**。参考服务端构造函数要求 token 恰好为 64 位小写十六进制（32 字节随机数）。客户端接受符合部署策略的非空可打印无空白 bearer token，但不得写入 URL、错误、日志或 Git。
5. **legacy 端点**认证规则相同但错误体为旧 `{"error":"..."}`，不是 v1 信封。

### 4.3 签名请求头

| 头 | 规则 |
|---|---|
| `Authorization` | 恰好一个 `Bearer <token>`（§4.2） |
| `Content-Type` | 恰好一个头；媒体类型必须是 `application/json`（参考实现接受 `; charset=utf-8` 等 MIME 参数）；缺失/重复/其他类型 → `400 INVALID_REQUEST` |
| `Content-Length` | 十进制字节长度，位于 `[1, 2101248]`，必须等于实际读取字节数；重复头拒绝 |
| `Transfer-Encoding` | 禁止出现 |
| `Content-Encoding` | 禁止出现 |

`GET /gooq/v1/health` 不读取请求体；认证仍必须满足。

### 4.4 响应头

每个 `/gooq/v1/*` 响应（成功、错误、health 200/503）都必须带：

```http
Content-Type: application/json
Cache-Control: no-store
X-Content-Type-Options: nosniff
Content-Length: <十进制字节数>
```

响应是单个 UTF-8 JSON 文档；不得被缓存或中间层变换；除 `200` 外没有其他成功状态，也没有重定向。

### 4.5 严格 JSON 规则（规范）

以下规则同时约束服务端解析请求与客户端校验响应：

1. 顶层值必须是单个 JSON 对象（`{...}`），不能是 `null`、数组、字符串、数字、布尔。
2. key 是大小写敏感的 UTF-8 字符串；`Protocol` 与 `protocol` 不同，规范名全小写。
3. 同一对象内重复 key 必须拒绝（包括嵌套 `client`、`packet`、`profile`、`signature`、`error`）。
4. 对象 key 集合**精确匹配**；缺失必填 key 与多余未知 key 都非法。v1 对象不存在“可选字段”。
5. 必填字段必须存在且不得为 JSON `null`；`null` 不是默认值、不是空值、不等价于 `""`/`false`。
6. JSON 类型精确：字符串必须是 JSON 字符串；整数必须是 JSON 数字且无小数/指数形式；布尔必须是 JSON 布尔。`"1"`、`1.0`、`1e0`、布尔代替整数等一律拒绝。
7. 整数必须落在声明的有符号范围内，溢出非法。
8. body 只允许一个 JSON 值；对象前后可有空白，但尾随 token（`{...} {}`）或垃圾数据非法。
9. 参考解析器不接受 BOM；客户端应发送无 BOM 的 UTF-8 JSON。
10. 规范 hex 字段必须小写、偶数长度（`^[0-9a-f]*$`）；大写 `A-F` 和奇数长度拒绝；空 hex 仅在明确允许处有效。
11. hex 先检查字符串长度，再解码并检查解码后的 packet 字节数（`max_packet_bytes`）。

---

## 5. `GET /gooq/v1/health`

### 5.1 语义

health 需要认证、只读，报告：协议与接口标识、是否可尝试新签名、当前固定 profile 与模块摘要、接口限制、签名能力标志。

- health **绝不调用签名执行**、不消耗签名时钟/熵/计数器、不产生签名。参考 handler 可选调用 `ReadinessBackend.CheckReady(ctx)`（2 秒超时）；native worker readiness 可能启动/验证空闲 worker，但这是预发送且不产生签名。
- `profile.signature_validity` 在没有该 profile 独立 QQ 验收证据时必须为 `NOT_VERIFIED_WITH_QQ`。health `ready:true`、48 字节签名、本地 KAT 或合成测试都不是 QQ 验收。

### 5.2 状态码

| 状态 | 含义 | 响应体 |
|---|---|---|
| `200 OK` | 可尝试新签名 | 健康文档 `"ready":true` |
| `503 Service Unavailable` | 未就绪；不得发送签名流量 | 同一健康文档 `"ready":false` |
| `401 Unauthorized` | 认证失败 | GOOQ 错误信封 `UNAUTHORIZED` |
| `404 Not Found` | 方法/路径错误或带 query | GOOQ 错误信封 `NOT_FOUND` |

health 的 `503` **不使用错误信封**，是 `"ready":false` 的健康文档；其他非 2xx 才使用错误信封。

### 5.3 Ready 响应（200）精确 schema

顶层 key 精确为 `protocol`、`interface`、`ready`、`profile`、`limits`、`capabilities`：

```json
{
  "protocol": "gooq-signer/1.0",
  "interface": "gooq-signer-http/1",
  "ready": true,
  "profile": {
    "version": "3.2.35-54395",
    "module_sha256": "dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328",
    "signature_validity": "NOT_VERIFIED_WITH_QQ"
  },
  "limits": {
    "max_packet_bytes": 1048576,
    "max_request_bytes": 2101248
  },
  "capabilities": {
    "sign": true
  }
}
```

| 字段 | 类型 | 精确规则 |
|---|---|---|
| `protocol` | string | 必须为 `gooq-signer/1.0` |
| `interface` | string | 必须为 `gooq-signer-http/1` |
| `ready` | boolean | 仅当 profile、模块哈希/依赖与后端可接受新尝试时为 `true` |
| `profile` | object | key 精确为 `version`、`module_sha256`、`signature_validity` |
| `profile.version` | string | 当前固定 profile，如 `3.2.19-39038`、`3.2.35-54395`、`3.2.36-55123` |
| `profile.module_sha256` | string | 已校验官方 `wrapper.node` 的 64 位小写 hex |
| `profile.signature_validity` | string | 无确切 profile 的权威 QQ 验收时为 `NOT_VERIFIED_WITH_QQ`；参考客户端只接受该精确值 |
| `limits` | object | key 精确为 `max_packet_bytes`、`max_request_bytes` |
| `limits.max_packet_bytes` | integer | `1048576`（1 MiB）decoded packet 字节 |
| `limits.max_request_bytes` | integer | `2101248`（`2*1048576 + 4096`）原始 JSON 请求体字节 |
| `capabilities` | object | key 精确为 `sign` |
| `capabilities.sign` | boolean | `true` 表示 `POST /gooq/v1/sign` 可用 |

### 5.4 Not-ready 响应（503）

结构完全相同，仅 `"ready":false`：

```json
{
  "protocol": "gooq-signer/1.0",
  "interface": "gooq-signer-http/1",
  "ready": false,
  "profile": {
    "version": "3.2.19-39038",
    "module_sha256": "129a5f92575a3ca86e00e03359df48abb40357234f67813bf5cfb1113022068b",
    "signature_validity": "NOT_VERIFIED_WITH_QQ"
  },
  "limits": {
    "max_packet_bytes": 1048576,
    "max_request_bytes": 2101248
  },
  "capabilities": {
    "sign": true
  }
}
```

消费 health 的客户端必须把 `503`/`ready:false` 当作不发送签名流量的失败关闭信号，并校验 `protocol`、`interface`、`profile.version`、`profile.module_sha256`、`limits`，拒绝意外 `signature_validity` 或与固定 profile 不匹配的响应。参考 `GooqSignerProvider` 依赖本地 QUA/profile 校验与每次签名响应校验；需要发现流程的操作者/调用方可在首次使用前可选探测 health。

### 5.5 Health 错误信封

认证失败：

```json
{
  "protocol": "gooq-signer/1.0",
  "request_id": "",
  "status": "error",
  "error": {
    "code": "UNAUTHORIZED",
    "category": "authentication",
    "retryable": false,
    "delivery": "not_sent"
  }
}
```

health 不返回 `INVALID_REQUEST`、`REQUEST_ABORTED`、`SIGNER_BUSY`、`SIGNER_UNAVAILABLE` 或 `SIGNER_OUTCOME_UNKNOWN`。

---

## 6. `POST /gooq/v1/sign`

### 6.1 请求对象

顶层 key 精确为 `protocol`、`request_id`、`profile`、`client`、`packet`：

```json
{
  "protocol": "gooq-signer/1.0",
  "request_id": "9f04d5b8-8c4e-4a45-a4b8-5a9d3a42b111",
  "profile": "3.2.35-54395",
  "client": {
    "uin": 10001,
    "guid": "00112233445566778899aabbccddeeff",
    "qua": "V1_LNX_NQ_3.2.35_54395_GW_B"
  },
  "packet": {
    "command": "wtlogin.login",
    "sequence": 1,
    "body_hex": "00ff10"
  }
}
```

| 字段 | 类型 | 约束 |
|---|---|---|
| `protocol` | string | 必须精确为 `gooq-signer/1.0` |
| `request_id` | string | `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`（1–128 字符）；只用于关联，不是服务端幂等键 |
| `profile` | string | 必须等于服务端 active backend profile，且等于 `client.qua` 编码的版本 |
| `client` | object | key 精确为 `uin`、`guid`、`qua` |
| `packet` | object | key 精确为 `command`、`sequence`、`body_hex` |

`client`：

| 字段 | 类型 | 约束 |
|---|---|---|
| `uin` | signed 64-bit integer | `>= 0` |
| `guid` | string | 恰好 32 位小写 hex：`^[0-9a-f]{32}$` |
| `qua` | string | 必须匹配 `^V1_LNX_NQ_([0-9]+(?:\.[0-9]+)*)_([0-9]+)_GW_B$`，捕获的 `<version>-<build>` 必须等于 `profile` 与服务端 active profile；参考服务端只接受 Linux PC QUA，其他平台失败关闭 |

`packet`：

| 字段 | 类型 | 约束 |
|---|---|---|
| `command` | string | 长度 `1..256`，字节仅 `[A-Za-z0-9_.-]`；拒绝非 ASCII、空格、控制字符 |
| `sequence` | signed 32-bit integer | `-2147483648..2147483647`；每次新签名尝试必须新分配；禁止重试复用旧 sequence |
| `body_hex` | string | 规范小写偶数长度 hex；解码后 `0..1048576` 字节；`""` 合法表示零字节 packet body |

参考服务端在认证/路由/传输检查后的校验顺序：

1. 解码顶层 JSON 对象；
2. 提取并语法校验 `request_id`（用于错误关联；非法/缺失 → `request_id:""`）；
3. 顶层精确 key 集合；
4. `protocol`；
5. `profile` 等于 active backend 版本；
6. `client` 精确 key 集合与各字段（`uin`、`guid`、`qua`）；
7. `packet` 精确 key 集合与各字段（`command`、`sequence`、`body_hex`）；
8. 请求 context 取消检查（`408 REQUEST_ABORTED`、`not_sent`）；
9. 后端准入与签名。

第 1–8 步任一失败都不会调用后端签名，返回 `400`（第 8 步为 `408`）且 `delivery:"not_sent"`。第 1–2 步失败 `request_id` 为 `""`；一旦解析出合法 `request_id`，后续 `400` 错误都会回显它。

### 6.2 成功响应（200）

顶层 key 精确为 `protocol`、`request_id`、`status`、`profile`、`signature`：

```json
{
  "protocol": "gooq-signer/1.0",
  "request_id": "9f04d5b8-8c4e-4a45-a4b8-5a9d3a42b111",
  "status": "signed",
  "profile": {
    "version": "3.2.35-54395",
    "module_sha256": "dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328",
    "signature_validity": "NOT_VERIFIED_WITH_QQ"
  },
  "signature": {
    "sign_hex": "aaff",
    "token_hex": "",
    "extra_hex": "10"
  }
}
```

| 字段 | 类型 | 规则 |
|---|---|---|
| `protocol` | string | 精确 `gooq-signer/1.0` |
| `request_id` | string | 必须原样回显请求 `request_id` |
| `status` | string | 精确 `signed`；没有其他成功状态 |
| `profile` | object | key 精确为 `version`、`module_sha256`、`signature_validity` |
| `profile.version` | string | 必须等于请求 `profile` 与 active profile |
| `profile.module_sha256` | string | 已校验模块的 64 位小写 hex |
| `profile.signature_validity` | string | 无确切 profile 权威验收时为 `NOT_VERIFIED_WITH_QQ`；参考客户端只接受此精确值 |
| `signature` | object | key 精确为 `sign_hex`、`token_hex`、`extra_hex` |
| `signature.sign_hex` | string | 规范小写偶数长度 hex；解码后 `1..255` 字节；空签名非法 |
| `signature.token_hex` | string | 规范小写偶数长度 hex；解码后 `0..255` 字节；`""` 是显式空 token，不是缺失 |
| `signature.extra_hex` | string | 规范小写偶数长度 hex；解码后 `0..255` 字节；`""` 是显式空 extra，不是缺失 |

只有客户端校验上述**全部**规则后，`200` 才能被接受为 signed：精确 key、protocol、回显 ID、profile version 与 module hash、marker、规范 hex 与解码长度界限。任一失败都归类为 outcome unknown。

### 6.3 错误信封

除 health `503` 外，所有非 2xx `/gooq/v1/*` 响应使用精确 key `protocol`、`request_id`、`status`、`error`：

```json
{
  "protocol": "gooq-signer/1.0",
  "request_id": "9f04d5b8-8c4e-4a45-a4b8-5a9d3a42b111",
  "status": "error",
  "error": {
    "code": "SIGNER_BUSY",
    "category": "admission",
    "retryable": true,
    "delivery": "not_sent"
  }
}
```

| 字段 | 类型 | 规则 |
|---|---|---|
| `protocol` | string | 精确 `gooq-signer/1.0` |
| `request_id` | string | 已解析出合法 ID 时回显；无合法 ID（认证失败、路由/query、畸形/尾随 JSON、非法/缺失/重复 `request_id`）时为 `""` |
| `status` | string | 精确 `error` |
| `error` | object | key 精确为 `code`、`category`、`retryable`、`delivery` |
| `error.code` | string | 非空符号码，来自 §6.4 注册表 |
| `error.category` | string | 七个分类之一：`client` / `authentication` / `routing` / `transport` / `admission` / `backend` / `lifecycle` |
| `error.retryable` | boolean | 仅当 `delivery:"not_sent"` 时可 `true`，表示可在退避后发起**新请求**（新 ID、新 sequence）；`unknown` 配 `true` 非法 |
| `error.delivery` | string | 精确 `not_sent` 或 `unknown` |

客户端校验非 200 响应时必须拒绝：缺失字段、未知字段、错误类型、错误 protocol、`status!="error"`、`request_id` 既非 `""` 又不等于已发送 ID、非法 `code`/`category`、非法 `delivery`、`retryable:true` 配 `unknown`。任何非法/被拒绝错误信封都按 outcome unknown 处理。

### 6.4 服务端错误码注册表

| HTTP | `code` | `category` | `retryable` | `delivery` | 精确含义 |
|---:|---|---|---|---|---|
| `400` | `INVALID_REQUEST` | `client` | `false` | `not_sent` | 传输框架、JSON 形状、重复/未知 key、类型、`null`、范围、profile/QUA、GUID/UIN、command/sequence、hex 或大小违规；未尝试后端签名 |
| `401` | `UNAUTHORIZED` | `authentication` | `false` | `not_sent` | 缺失、重复或不匹配 `Authorization`；先于路由/body 解析 |
| `404` | `NOT_FOUND` | `routing` | `false` | `not_sent` | 未知路径、错误方法或带 query；认证后检查 |
| `408` | `REQUEST_ABORTED` | `transport` | `false` | `not_sent` | 后端调用前请求 context 已取消/超时，或后端明确报告预发送取消/超时；绝不用于发送后中断 |
| `500` | `SIGNER_OUTCOME_UNKNOWN` | `backend` | `false` | `unknown` | 后端已调用（或可能已调用/越过发送后边界）且失败、崩溃、超时、取消、返回非法签名形状或无法证明是否已签名；禁止自动重试 |
| `503` | `SIGNER_BUSY` | `admission` | `true` | `not_sent` | 明确的预发送准入/队列容量拒绝；退避后可用新尝试重试 |
| `503` | `SIGNER_UNAVAILABLE` | `lifecycle` | `true` | `not_sent` | 明确的预发送关闭/drain/不可用或隔离 worker 启动/身份/就绪失败；退避后可用新尝试重试 |

参考服务端强制执行的不变量：

- `400/401/404/408` 均在任何后端签名调用之前产生。
- `503 SIGNER_BUSY` 来自 `ErrWorkerBusy` 准入拒绝；`503 SIGNER_UNAVAILABLE` 来自发送前 `ErrWorkerClosed`/`ErrWorkerUnavailable`。
- 任何 `WorkerAmbiguousError`（包括包装 `context.Canceled`/`context.DeadlineExceeded`）必须在 context 错误**之前**检查，并映射 `500 SIGNER_OUTCOME_UNKNOWN` / `unknown`。
- 其他后端错误，或后端成功但违反 `1 <= len(sign) <= 255`、`len(token) <= 255`、`len(extra) <= 255`，都映射 `500 SIGNER_OUTCOME_UNKNOWN` / `unknown`。
- `ContextBackend` 实现必须用明确 sentinel 表达预发送失败，发送后的歧义必须包装为 `WorkerAmbiguousError`（或其他非预发送错误）；发送后返回裸 `context.Canceled`/`DeadlineExceeded` 违反后端契约。

#### 错误体示例

`INVALID_REQUEST`（已解析合法 ID）：

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","status":"error","error":{"code":"INVALID_REQUEST","category":"client","retryable":false,"delivery":"not_sent"}}
```

`UNAUTHORIZED`：

```json
{"protocol":"gooq-signer/1.0","request_id":"","status":"error","error":{"code":"UNAUTHORIZED","category":"authentication","retryable":false,"delivery":"not_sent"}}
```

`NOT_FOUND`：

```json
{"protocol":"gooq-signer/1.0","request_id":"","status":"error","error":{"code":"NOT_FOUND","category":"routing","retryable":false,"delivery":"not_sent"}}
```

`REQUEST_ABORTED`：

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","status":"error","error":{"code":"REQUEST_ABORTED","category":"transport","retryable":false,"delivery":"not_sent"}}
```

`SIGNER_BUSY`：

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","status":"error","error":{"code":"SIGNER_BUSY","category":"admission","retryable":true,"delivery":"not_sent"}}
```

`SIGNER_UNAVAILABLE`：

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","status":"error","error":{"code":"SIGNER_UNAVAILABLE","category":"lifecycle","retryable":true,"delivery":"not_sent"}}
```

`SIGNER_OUTCOME_UNKNOWN`：

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","status":"error","error":{"code":"SIGNER_OUTCOME_UNKNOWN","category":"backend","retryable":false,"delivery":"unknown"}}
```

### 6.5 客户端合成错误码

参考 `GooqSignerProvider` 对服务端信封和客户端检测失败都返回 `*GooqSignerError`。以下错误码**只由客户端产生**，符合规范的服务端不会发送；全部 `delivery:"unknown"` 且禁止自动重试：

| 合成 `code` | `category` | 常见原因 |
|---|---|---|
| `REDIRECT_NOT_ALLOWED` | `transport` | `3xx` 响应（重定向已禁用） |
| `INVALID_RESPONSE` | `transport` | 非 JSON、截断/超限（>1 MiB）响应体、错误 key/类型、protocol/status 不匹配、request ID 不一致、profile 元数据非法、签名形状非法或错误信封非法 |

客户端传输失败/超时返回包装 `ErrOutcomeUnknown` 与 `ErrNetwork` 的错误（无 HTTP 信封）。即使 HTTP 客户端尚未发送字节，参考 provider 也对 Go 错误保守归类为 outcome unknown；需要确定预发送中止的调用方应在调用 `Sign` 前做本地校验。

---

## 7. HTTP 路由、状态与错误优先级矩阵

| 情况 | 认证 | 结果 | body 中 `request_id` |
|---|---|---|---|
| `/gooq/v1/*` 任意路由，缺失/重复/错误 token | 失败 | `401 UNAUTHORIZED` 信封 | `""` |
| 已认证 `/gooq/v1/*` 带 query（`?x=1` 或裸 `?`） | 成功 | `404 NOT_FOUND` 信封 | `""` |
| `/gooq/v1/sign` 使用 `GET`/`PUT` 等错误方法 | 成功 | `404 NOT_FOUND` 信封 | `""` |
| `/gooq/v1/health` 使用 `POST` | 成功 | `404 NOT_FOUND` 信封 | `""` |
| 未知 `/gooq/v1/anything` | 成功 | `404 NOT_FOUND` 信封 | `""` |
| `/gooq/v1/sign` 错误 `Content-Type`/编码/Content-Length | 成功 | `400 INVALID_REQUEST` | `""` |
| body 非单一 JSON 对象 / 顶层重复 key / 尾随数据 / `request_id` 非法或缺失 | 成功 | `400 INVALID_REQUEST` | `""` |
| 合法 `request_id`，其他 schema/域违规 | 成功 | `400 INVALID_REQUEST` | 回显 ID |
| 后端调用前请求 context 已结束 | 成功 | `408 REQUEST_ABORTED` | 回显 ID |
| 后端预发送 busy | 成功 | `503 SIGNER_BUSY` | 回显 ID |
| 后端预发送 closed/unavailable | 成功 | `503 SIGNER_UNAVAILABLE` | 回显 ID |
| 后端发送后/歧义/失败/非法签名形状 | 成功 | `500 SIGNER_OUTCOME_UNKNOWN` | 回显 ID |
| 后端成功且在签名界限内 | 成功 | `200 signed` | 回显 ID |

`/gooq/v1/health` 的 ready/not-ready 按 §5 处理；其认证/路由失败遵循同一优先级。

---

## 8. 限制与资源界限

| 限制 | 值 | 适用范围 | 强制执行 |
|---|---:|---|---|
| `max_packet_bytes` | `1048576`（1 MiB） | 解码后的 `packet.body_hex` | 服务端在解码前检查 hex 长度、解码后检查字节数；客户端在发包前拒绝超限输入 |
| `max_request_bytes` | `2101248`（`2*1048576 + 4096`） | 原始 JSON 请求体 | 服务端要求已知 `Content-Length` 位于 `[1, max_request_bytes]`，最多读取 `max_request_bytes+1`，拒绝不匹配/超限 |
| `min_request_bytes` | `1` | 原始 JSON 请求体 | 空 body/零长度拒绝 |
| `request_id` | 1–128 字符，符合语法 | 请求、成功、错误 | 服务端请求与客户端响应校验都强制 |
| `command` | 1–256 ASCII 字节，`[A-Za-z0-9_.-]` | 请求 | 服务端与参考 provider 强制 |
| `profile.version` | 服务端固定字符串 | 请求、health、成功 | 必须匹配 active backend 与 QUA 编码 |
| `sign_hex` 解码 | 1–255 字节 | 成功响应 | 服务端只构造合法形状；客户端校验解码界限 |
| `token_hex` 解码 | 0–255 字节 | 成功响应 | 同上 |
| `extra_hex` 解码 | 0–255 字节 | 成功响应 | 同上 |
| 客户端响应体 | 1 MiB（`maxResponseBodySize`） | 参考客户端 HTTP 读取 | 超出 → `INVALID_RESPONSE` / unknown |
| HTTP header 上限 | 参考服务 `MaxHeaderBytes=16 KiB`，5s 读头超时 | 参考监听器 | 传输加固，不属于 JSON 契约 |

请求上限在 worst-case 2× hex 展开的 1 MiB 包体外保留 4096 字节给 envelope（`protocol`、`request_id`、`profile`、`client`、`packet` 与 JSON key）。服务端必须在解码/调用后端前执行界限；客户端必须在解码前执行响应体界限。

---

## 9. 服务端规范处理管线

该顺序可被观测，决定错误优先级与 delivery 分类：

1. **监听器接受连接**（仅 loopback/TLS；参考服务 5s 读头、10s 读超时、30s idle、16 KiB header 上限、丢弃 ErrorLog）。
2. **`/gooq/v1/*` 前缀判断与认证**（恰好一个 Bearer 头，常量时间比较）。失败 → `401 UNAUTHORIZED`、`not_sent`、`request_id:""`。
3. **query 检查**（`RawQuery != ""` 或 `ForceQuery`）。失败 → `404 NOT_FOUND`、`not_sent`、`request_id:""`。
4. **路由/方法分发**。除精确 `GET /gooq/v1/health`、`POST /gooq/v1/sign` 外 → `404 NOT_FOUND`、`not_sent`、`request_id:""`。
5. health：有界 readiness 检查（2s 超时）并返回健康文档；从不调用签名后端。
6. sign：**传输框架校验**（拒绝 `Transfer-Encoding`/`Content-Encoding`，恰好一个 `Content-Type`，已知有界 `Content-Length`，读取长度匹配）。失败 → `400 INVALID_REQUEST`、`not_sent`、`request_id:""`。
7. **严格 JSON 解码**（单一对象、无重复 key、精确顶层 key、无尾随数据；提取 `request_id` 用于关联）。解析前/无合法 ID 时 → `400` 且 `request_id:""`；已有合法 ID 则后续错误回显。
8. **域校验**（`protocol`、`profile`、`client` 精确对象/字段、`packet` 精确对象/字段、QUA/版本匹配、command/sequence/body 规则）。失败 → `400 INVALID_REQUEST`、`not_sent`、回显 ID。
9. **预发送 context 检查**：`r.Context().Err() != nil` → `408 REQUEST_ABORTED`、`not_sent`、回显 ID。
10. **后端调用**（每个请求恰好一次签名尝试）：进程内 native 串行调用或隔离 worker 交换；服务端绝不重放或重试。
11. **后端结果分类**：
    - `ErrWorkerAmbiguous` / 发送后歧义 → `500 SIGNER_OUTCOME_UNKNOWN`、`unknown`；
    - `ErrWorkerBusy` → `503 SIGNER_BUSY`、`not_sent`、`retryable:true`；
    - `ErrWorkerClosed`/`ErrWorkerUnavailable` → `503 SIGNER_UNAVAILABLE`、`not_sent`、`retryable:true`；
    - 后端预发送报告的裸 `context.Canceled`/`DeadlineExceeded` → `408 REQUEST_ABORTED`、`not_sent`；
    - 其他错误或非法签名形状 → `500 SIGNER_OUTCOME_UNKNOWN`、`unknown`。
12. **成功整形**：小写 hex 编码签名字节为精确成功信封，回显 ID 与 profile；`sign 1..255`，`token/extra 0..255`。

第 1–9 步是 HTTP 的 **pre-send** 区域；第 10 步越过 **post-send boundary**。一旦第 10 步开始签名计算或 worker 帧写入，任何响应都不能声称 `not_sent`。

---

## 10. 版本化与扩展性

- URL `/gooq/v1/` 与 body `protocol:"gooq-signer/1.0"` 独立校验；health 另带 `interface:"gooq-signer-http/1"` 与 `capabilities`。
- v1 服务端必须拒绝 `protocol` 非精确 `gooq-signer/1.0` 的请求（`400 INVALID_REQUEST`）。
- v1 对象 key 精确闭合；禁止在 v1 对象内新增字段。任何不兼容/额外字段都必须走 `/gooq/v2/` 与新 protocol/interface 标识。
- 新错误 `code` 只能在既有 `category`/`delivery` 语义下兼容扩展，且客户端必须按 `retryable`/`delivery` 保守分类：只有合法信封且 `delivery:"not_sent"` + `retryable:true` 才可自动重试（保留给 admission/lifecycle 类错误）。
- 客户端不得从 `/gooq/v1/*` 静默降级到 legacy `/api/sign/sec-sign`、`/` 或 `/health`。若 health 缺少 `interface:"gooq-signer-http/1"` 或 `capabilities.sign != true`，v1-only 客户端必须失败关闭。
- 参考客户端在错误响应上也会拒绝未知字段；未来兼容响应变体必须升级 interface/version。

---

## 11. 兼容适配器（不属于新标准）

参考 `cmd/gooq-signer` 与旧端点共享同一加固 native 后端以兼容旧客户端；它们**不是**接口格式 1.0 或协议 1.0：

| 端点 | 旧 body/响应 | 状态 |
|---|---|---|
| `GET /health` | `{"ready":bool,"version":string,"module_sha256":string,"signature_validity":"NOT_VERIFIED_WITH_QQ"}`；未就绪 `503` + `"ready":false` | 兼容适配器；不含 `protocol`/`interface`/`limits`/`capabilities`，不是合法 v1 health |
| `POST /api/sign/sec-sign` | 请求 `{"command","seq","body","uin","guid","qua"}`；响应 `{"code":0,"message":"ok","value":{"sec_sign","sec_token","sec_extra"},"version":string}` | 旧 V2 兼容适配器；无 v1 request ID、精确 key 错误信封、`delivery`/`retryable` 元数据 |
| `POST /` | 请求 `{"cmd","seq","src"}`；响应 `{"version":string,"value":{"sign","token","extra"}}` | 旧 legacy v1 兼容适配器；已弃用 |

- legacy 错误体为旧 `{"error":"..."}`，不保证 v1 结果分类；legacy 路由上的歧义后端失败返回通用 legacy 拒绝 `400 SIGNING_REQUEST_REJECTED`，不是 v1 `SIGNER_OUTCOME_UNKNOWN`。
- legacy V2 的 GUID 校验接受任意 32 位 hex 字符（包含大小写）；v1 严格要求小写。三者在传输检查/大小限制上共享部分逻辑，但 schema 不共享。
- v1 客户端/SDK 不得把 legacy payload 混入 v1 路由，也不得把 legacy 响应解释为 v1 结果。
- pure/bare-loader 研究签名及其 scope 响应头已移除；legacy 与 v1 都不暴露非 native 后端。

---

## 12. 安全考虑（接口层）

1. **Bearer token**：参考服务端要求 64 位小写 hex，常量时间比较，恰好一个头，绝不进 URL/日志/错误/命令行。参考 PC CLI 只从 `-sign-token-file` 或 `GOOQ_SIGN_TOKEN` 环境变量读 token，且不允许同时配置。
2. **禁止重定向**：双方都不跟随重定向，避免 token 或签名字节泄露给其他 origin。
3. **认证先于解析**：未认证的本地进程无法触发昂贵 JSON 解析或后端工作；未知 `/gooq/v1/*` 路由在无认证时仍返回 `401`。
4. **有界解析**：body 大小、header 数量/大小、Content-Length 精确性、command/request ID/hex 界限与精确 key 解码共同限制资源滥用。
5. **错误脱敏**：错误只含符号元数据与 ID；绝不回显后端/native 文本。HTTP 服务端 `ErrorLog` 被丢弃，畸形请求无法把 body/token 写进日志。
6. **禁止缓存**：所有响应携带 `Cache-Control: no-store` 与 `X-Content-Type-Options: nosniff`。
7. **签名失败关闭**：任何后端/网络/schema 失败都返回错误或 unknown；没有 unsigned 成功、合成回退或 pure 签名路径。
8. **QQ 验收边界**：health `ready:true`、模块 SHA-256 与合成测试只证明本地就绪，绝不证明 QQ 服务器接受。`signature_validity` 在真实账号/接收端证据出现前保持 `NOT_VERIFIED_WITH_QQ`。

---

## 13. 接口一致性清单

### 13.1 服务端必须

1. 精确提供 `GET /gooq/v1/health` 与 `POST /gooq/v1/sign` 及上述 schema；其他 `/gooq/v1/*` 路径/方法/query 认证后返回 `404`。
2. 在路由/body 解析前强制唯一精确 `Authorization: Bearer <token>`；使用常量时间比较。
3. 在 JSON 解析前校验传输框架（`Content-Type`、`Content-Length`、无 `Transfer-Encoding`/`Content-Encoding`）与 body 上限。
4. 在后端调用前拒绝重复/未知/缺失 key、`null` 必填字段、错误 JSON 类型、非整数数字、溢出、大写/奇数 hex、尾随 JSON、profile/QUA/版本不匹配、非法 GUID/UIN/command/sequence 与超限 body。
5. 解析出合法 `request_id` 后在所有签名错误/响应中回显；只有无法解析时才用 `""`。
6. 只使用 §6.4 的 `400/401/404/408/500/503` 状态与精确 `category`、`retryable`、`delivery`；`retryable:true` 仅允许配 `not_sent`。
7. 只在签名执行前保证 `not_sent`；所有发送后/歧义/后端失败（包括 worker 取消/超时）映射 `500 SIGNER_OUTCOME_UNKNOWN` / `unknown`。
8. 每个已接受请求最多调用一次签名；绝不重放请求或 sequence。
9. 无该 profile 独立 QQ 验收证据时返回 `NOT_VERIFIED_WITH_QQ`。
10. 每个 `/gooq/v1/*` 响应设置 `Content-Type: application/json`、`Cache-Control: no-store`、`X-Content-Type-Options: nosniff`。
11. 只支持校验通过的固定 native 后端；不暴露 pure/bare-loader 端点或 scope 头。

### 13.2 客户端必须

1. 实现 `/gooq/v1/*`，不静默降级到 legacy，不向 v1 路由发送 legacy payload。
2. 在发包前/不发包的情况下拒绝非 loopback 明文 HTTP、URL userinfo/fragment、重定向与非法本地输入（错误 token、GUID、UIN、QUA、command、超限 body）。
3. 发送精确请求 key、规范小写 hex、每次尝试新的唯一 `request_id` 与新 sequence，以及 `Authorization: Bearer` + `Content-Type: application/json`。
4. 严格校验响应对象：精确 key、protocol、回显 ID、status、profile version/module hash/marker、规范 hex 与长度界限，以及完整错误信封（`status:"error"`、合法 `delivery`、`retryable` 不变量）。拒绝 >1 MiB 响应。
5. 按协议根据 `delivery`/`retryable` 分类；只有合法 `not_sent`+`retryable:true` 才可自动重试，且必须退避有界并作为**新尝试**（新 ID、新 sequence）。
6. 重定向、传输失败、超时、畸形/矛盾响应、非法错误信封、`SIGNER_OUTCOME_UNKNOWN` 与所有 `delivery:"unknown"` 都按 unknown 处理，绝不自动重放。
7. 不把 health `ready:true` 或签名当作 QQ 验收。
8. 失败关闭并带类型化结果分类；绝不返回 unsigned 成功或假签名。

### 13.3 最低接口测试向量

合法规范请求（`profile`/`qua` 按当前固定 profile 调整）：

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","profile":"3.2.35-54395","client":{"uin":10001,"guid":"00112233445566778899aabbccddeeff","qua":"V1_LNX_NQ_3.2.35_54395_GW_B"},"packet":{"command":"wtlogin.login","sequence":1,"body_hex":""}}
```

下表每一行都必须返回 `400 INVALID_REQUEST`、`delivery:"not_sent"`、零后端调用，并符合所示 `request_id` 回显：

| 变异 | 期望回显 ID |
|---|---|
| 顶层未知 key `"extra":1` | `"req-1"` |
| 顶层重复 `request_id` | `""` |
| `protocol` 错误 `gooq-signer/2.0` | `"req-1"` |
| 缺失 `profile` / `profile` 不匹配 | `"req-1"` |
| `guid` 大小写错误/大写 | `"req-1"` |
| `body_hex` 大写/奇数长度 | `"req-1"` |
| 解码后 body > 1 MiB | `"req-1"` |
| command 含空格/非 ASCII/空/>256 字符 | `"req-1"` |
| `sequence` 溢出（`2147483648`）或浮点（`1.0`） | `"req-1"` |
| `uin` 负数/浮点/`null` | `"req-1"` |
| `client` 或 `packet` 内额外 key | `"req-1"` |
| `Content-Type` 缺失/`text/plain` | `""` |
| query `/gooq/v1/sign?x=1` | `""` 且 `404 NOT_FOUND` |

额外分类向量：`ErrWorkerBusy` → `503 SIGNER_BUSY/not_sent/retryable:true`；`ErrWorkerClosed`/`ErrWorkerUnavailable` → `503 SIGNER_UNAVAILABLE/not_sent/retryable:true`；裸预发送 `context.Canceled` → `408 REQUEST_ABORTED/not_sent`；`WorkerAmbiguousError{Cause: context.Canceled}` 与 `{Cause: context.DeadlineExceeded}` → `500 SIGNER_OUTCOME_UNKNOWN/unknown/retryable:false`；空或 >255 字节签名、>255 字节 token/extra → `500 SIGNER_OUTCOME_UNKNOWN/unknown`。

---

## 14. 参考实现地图（信息性）

| 关注点 | 参考位置 |
|---|---|
| v1 路由、认证、路由、legacy 适配、严格框架 | `signer/handler.go`、`signer/json.go` |
| v1 health/sign/错误 schema、校验与后端分类 | `signer/handler_v1.go` |
| 协议/接口常量 | `signer.GooqSignerProtocolVersion`、`signer.GooqSignerInterfaceVersion`、`/gooq/v1/health`、`/gooq/v1/sign` |
| v1 客户端 provider、响应校验、结果错误 | `common/sign/gooq_signer_provider.go`（`GooqSignerProvider`、`GooqSignerError`、`ErrOutcomeUnknown`） |
| 固定 native 后端与模块校验 | `signer/native*.go`、`signer/module.go`、`signer/profile*.go` |
| 隔离 worker 后端/IPC | `signer/worker_backend.go`、`signer/worker_protocol.go`、`cmd/gooq-signer/worker_mode.go` |
| 服务端 CLI | `cmd/gooq-signer/main.go`（`-directory`、`-token-file`、`-version`、`-listen`、`-worker-isolation`） |
| PC CLI v1 格式 | `cmd/gooq/main.go`（`-sign-format gooq-v1` 默认；token 来自 `-sign-token-file` 或 `GOOQ_SIGN_TOKEN`） |

---

## 15. 致谢与变更控制

相关上游项目与贡献致谢见仓库 [`ACKNOWLEDGEMENTS.md`](https://github.com/wzaidev/gooq/blob/main/ACKNOWLEDGEMENTS.md)、[`NOTICE.md`](https://github.com/wzaidev/gooq/blob/main/NOTICE.md) 以及本站[致谢](acknowledgements.md)。上游名称不代表对 gooq 的背书。

本 v1 文档与[协议 1.0](signer-protocol.md)、[标准总览](signer-standard.md)一起版本化。任何 wire 可见行为变更都必须升级接口/协议版本并更新一致性向量。
