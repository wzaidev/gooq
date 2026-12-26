# GOOQ Signer 接口格式 1.0

GOOQ 签名服务器标准由**两件独立但配套的事**组成：

1. **接口格式**（本页）：新 HTTP/JSON 接口 `gooq-signer-http/1`，定义 URL、字段、类型、头、限制和错误信封。
2. **[协议](signer-protocol.md)**：行为协议 `gooq-signer/1.0`，定义请求生命周期、预发送/歧义结果、重试禁令、worker generation、并发、取消、就绪和一致性要求。

本页定义的新接口是 **`/gooq/v1/*`**，不是 旧版 V2 或 legacy 接口的包装。`POST /api/sign/sec-sign`、`POST /`、`GET /health` 只是兼容适配器。

> 规范原文：[`spec/signer/gooq-signer-interface-v1.md`](https://github.com/wzaidev/gooq/blob/main/spec/signer/gooq-signer-interface-v1.md)

## 1. 设计原则

- **独立的新接口**：只依赖 HTTP + JSON，不依赖 旧版 V2 请求/响应字段。
- **严格模式**：对象 key 大小写敏感且必须完全匹配；拒绝未知字段、重复字段、`null` 必填字段、错误类型、非小写 hex、奇数长度 hex。
- **双重版本**：路径 `/gooq/v1/`、JSON `"protocol":"gooq-signer/1.0"`、health 里 `"interface":"gooq-signer-http/1"`。
- **明确结果分类**：错误信封包含 `code/category/retryable/delivery`，其中 `delivery` 明确区分 `not_sent`（确定未送到签名后端）和 `unknown`（可能已执行签名）。
- **不泄露敏感信息**：错误信封不包含 token、原始包体、签名 bytes、native 错误文本或堆栈。

## 2. 传输、认证与请求头

### 2.1 传输

- 服务端只能监听 TLS，或仅在受信任 loopback（`127.0.0.1` / `::1`）上使用明文 HTTP。
- 客户端必须拒绝非 loopback 的明文 HTTP；HTTPS 建议 TLS 1.2+。
- 双方都不能跟随 `3xx` 重定向。
- `/gooq/v1/*` 不允许 query string 或 fragment。
- 签名请求拒绝 `Transfer-Encoding` 和 `Content-Encoding`，必须使用有界的 `Content-Length`。

### 2.2 认证

每个 `/gooq/v1/*` 请求必须且只能包含一个头：

```http
Authorization: Bearer <token>
```

- 缺失、重复或错误 token 返回 `401 UNAUTHORIZED` 的 GOOQ 错误信封。
- 参考服务端 token 格式为 **64 位小写十六进制**（32 字节随机数）。
- token 不得出现在 URL、日志、命令行参数或 Git 仓库中。
- 服务端必须先认证、再解析业务 JSON；token 比较必须常量时间。

### 2.3 请求/响应头

签名请求必须发送：

```http
Content-Type: application/json
Authorization: Bearer <token>
```

响应固定包含：

```http
Content-Type: application/json
Cache-Control: no-store
X-Content-Type-Options: nosniff
```

如果使用 `pure`/bare-loader 研究后端，所有响应会带：

```http
X-Gooq-Bare-Loader-Only: true
```

普通 Session 客户端必须拒绝带该头的响应；只有显式构造的研究 provider 可以要求该头。

## 3. `GET /gooq/v1/health` —— 就绪与发现

Health 同样需要认证。它只检查就绪/元数据，**不能调用签名后端**。

- 就绪：`200 OK`
- 未就绪：`503 Service Unavailable`
- 两种状态使用同一响应结构：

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

| 字段 | 类型 | 含义 |
|---|---|---|
| `protocol` | string | 固定 `gooq-signer/1.0` |
| `interface` | string | 固定 `gooq-signer-http/1` |
| `ready` | bool | 仅当 profile、模块哈希/依赖和后端可接受新签名尝试时为 `true` |
| `profile.version` | string | 当前锁定 profile，例如 `3.2.35-54395` |
| `profile.module_sha256` | string | 已验证官方模块的 64 位小写 hex SHA-256 |
| `profile.signature_validity` | string | 无独立 QQ 验收证据时必须为 `NOT_VERIFIED_WITH_QQ` |
| `limits.max_packet_bytes` | int | 最大 decoded packet 字节数，`1048576` |
| `limits.max_request_bytes` | int | 最大 JSON 请求体字节数，`2101248` |
| `capabilities.sign` | bool | `/gooq/v1/sign` 是否可用 |

> Health `ready:true` 只代表可尝试签名，**绝不代表 QQ 会接受签名**。`signature_validity` 必须保持 `NOT_VERIFIED_WITH_QQ`，除非针对该 profile 发布了真实 QQ 验收证据。

## 4. `POST /gooq/v1/sign` —— 签名接口

### 4.1 请求结构

顶层 key 必须完全等于：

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

顶层字段：

| 字段 | 类型 | 约束 |
|---|---|---|
| `protocol` | string | 必须为 `gooq-signer/1.0` |
| `request_id` | string | `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`；每次尝试唯一；只用于关联，不是幂等键 |
| `profile` | string | 必须等于服务端当前 profile，且等于 `client.qua` 编码的版本 |
| `client` | object | key 必须精确为 `uin`、`guid`、`qua` |
| `packet` | object | key 必须精确为 `command`、`sequence`、`body_hex` |

`client`：

| 字段 | 类型 | 约束 |
|---|---|---|
| `uin` | int64 | `>= 0` |
| `guid` | string | 恰好 32 位小写 hex：`^[0-9a-f]{32}$` |
| `qua` | string | PC QUA，并且版本必须匹配 `profile`，当前参考服务支持 `V1_LNX_NQ_<version>_<build>_GW_B` |

`packet`：

| 字段 | 类型 | 约束 |
|---|---|---|
| `command` | string | 长度 `1..256`，只允许 `[A-Za-z0-9_.-]` |
| `sequence` | int32 | `-2147483648..2147483647`；每次签名尝试必须使用新 sequence，禁止重放旧 sequence |
| `body_hex` | string | 小写、偶数长度 hex；`len(body_hex) <= 2*1048576`，decoded `<= 1048576`；空字符串合法，表示空包体 |

### 4.2 成功响应 `200 OK`

顶层 key 必须完全等于：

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
    "sign_hex": "aa",
    "token_hex": "",
    "extra_hex": "10"
  }
}
```

| 字段 | 规则 |
|---|---|
| `protocol` | `gooq-signer/1.0` |
| `request_id` | 必须原样回显请求的 `request_id` |
| `status` | 固定 `signed` |
| `profile.version` | 当前 profile，且必须等于请求 profile |
| `profile.module_sha256` | 64 位小写 hex |
| `profile.signature_validity` | `NOT_VERIFIED_WITH_QQ`，除非该 profile 有独立 QQ 验收证据 |
| `signature.sign_hex` | 小写 hex；解码后非空且 `<= 255` 字节 |
| `signature.token_hex` | 小写 hex；解码后 `0..255` 字节；空字符串必须显式存在 |
| `signature.extra_hex` | 小写 hex；解码后 `0..255` 字节；空字符串必须显式存在 |

没有其他成功状态。`200` 但 `status`、字段、hex、`request_id` 任一不合法都属于非法响应，协议要求客户端按 **结果未知** 处理。

### 4.3 错误响应

除 health 未就绪外，所有非 2xx 的 `/gooq/v1/*` 响应必须使用精确错误信封：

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

| 字段 | 规则 |
|---|---|
| `protocol` | `gooq-signer/1.0` |
| `request_id` | 能解析出合法 ID 时原样回显；否则为 `""` |
| `status` | 固定 `error` |
| `error.code` | 下表符号错误码 |
| `error.category` | `client` / `authentication` / `routing` / `transport` / `admission` / `backend` / `lifecycle` |
| `error.retryable` | 仅当 `delivery=="not_sent"` 时才可能为 `true`，表示允许调用方在退避后发起**新请求**（新 ID、新 sequence） |
| `error.delivery` | `not_sent` 或 `unknown` |

### 4.4 错误码表

| HTTP | `code` | `category` | `retryable` | `delivery` | 含义 |
|---:|---|---|---|---|---|
| 400 | `INVALID_REQUEST` | `client` | `false` | `not_sent` | schema/字段/profile/QUA/hex/限制/Content-Type/Content-Length 错误；未调用后端 |
| 401 | `UNAUTHORIZED` | `authentication` | `false` | `not_sent` | 缺失、重复或错误 Bearer token |
| 404 | `NOT_FOUND` | `routing` | `false` | `not_sent` | 路径/方法错误或带 query |
| 408 | `REQUEST_ABORTED` | `transport` | `false` | `not_sent` | 后端调用前上下文被取消/超时，或后端明确报告 pre-send 取消 |
| 500 | `SIGNER_OUTCOME_UNKNOWN` | `backend` | `false` | `unknown` | 后端已调用且失败/崩溃/返回非法签名形状，可能已签名；禁止自动重试 |
| 503 | `SIGNER_BUSY` | `admission` | `true` | `not_sent` | 明确 pre-send 队列/容量拒绝；可用新请求退避重试 |
| 503 | `SIGNER_UNAVAILABLE` | `lifecycle` | `true` | `not_sent` | 明确 pre-send 关闭/不可用/worker 启动失败；可用新请求退避重试 |

`retryable:true` **绝不表示重放同一个请求**。任何新尝试必须重新生成 `request_id` 和新的 `sequence`。

## 5. 资源限制

| 限制 | 值 | 作用范围 |
|---|---:|---|
| `max_packet_bytes` | `1048576`（1 MiB） | `packet.body_hex` 解码后 |
| `max_request_bytes` | `2101248`（`2*1048576+4096`） | 原始 JSON 请求体 |
| `request_id` | 1–128 字符 | 请求/响应/错误信封 |
| `sign_hex` 解码后 | 1–255 字节 | 成功响应 |
| `token_hex` 解码后 | 0–255 字节 | 成功响应 |
| `extra_hex` 解码后 | 0–255 字节 | 成功响应 |
| `command` 长度 | 1–256 字符 | 请求 |

## 6. 示例

### 6.1 健康检查

```bash
curl -sS \
  -H "Authorization: Bearer $GOOQ_SIGNER_TOKEN" \
  http://127.0.0.1:8080/gooq/v1/health
```

### 6.2 发起签名

```bash
curl -sS \
  -H "Authorization: Bearer $GOOQ_SIGNER_TOKEN" \
  -H "Content-Type: application/json" \
  --data '{
    "protocol":"gooq-signer/1.0",
    "request_id":"req-1",
    "profile":"3.2.35-54395",
    "client":{
      "uin":10001,
      "guid":"00112233445566778899aabbccddeeff",
      "qua":"V1_LNX_NQ_3.2.35_54395_GW_B"
    },
    "packet":{
      "command":"wtlogin.login",
      "sequence":1,
      "body_hex":"00ff10"
    }
  }' \
  http://127.0.0.1:8080/gooq/v1/sign
```

### 6.3 Go 客户端

```go
provider, err := sign.NewGooqSignerProvider(
    "http://127.0.0.1:8080",
    token,
    uin,
    guid, // 32 位小写 hex
    "V1_LNX_NQ_3.2.35_54395_GW_B",
)
if err != nil {
    return err
}
result, err := provider.Sign(ctx, "wtlogin.login", seq, body)
```

CLI 使用新接口：

```bash
go run ./cmd/gooq \
  -app linux-54395 \
  -session ./session.json \
  -sign-url http://127.0.0.1:8080 \
  -sign-format gooq-v1 \
  -sign-token-file /protected/signer.token
```

## 7. 版本与兼容性

- `/gooq/v1/` 与 `"protocol":"gooq-signer/1.0"` 同时版本化。
- v1 请求中的 `protocol` 不匹配返回 `400 INVALID_REQUEST`。
- v1 对象 key 必须严格匹配，不允许额外字段；新增不兼容字段必须走 `/gooq/v2/` 和新 protocol 值。
- 客户端不得从 `/gooq/v1/*` 静默降级到 `/api/sign/sec-sign` 或 `/`。

兼容适配器：

| 端点 | 用途 | 状态 |
|---|---|---|
| `GET /health` | 旧版 health | 兼容适配器，不是 GOOQ Interface 1.0 |
| `POST /api/sign/sec-sign` | 旧版 V2 | 兼容适配器 |
| `POST /` | 旧版 legacy v1 | 兼容适配器，已弃用 |

## 8. 接口一致性清单

**服务端必须：**

1. 提供 `/gooq/v1/health` 和 `/gooq/v1/sign` 精确 schema。
2. 所有 `/gooq/v1/*` 请求只接受一个有效 `Authorization: Bearer`。
3. 在调用后端前拒绝未知/重复字段、null、错误类型、非小写/奇数 hex、query、编码和超限请求。
4. 校验 `protocol/profile/client.qua/guid/uin/sequence/limits`。
5. 在响应和错误中回显合法 `request_id`。
6. 返回带 `code/category/retryable/delivery` 的结构化错误。
7. 在无独立 QQ 验收前保持 `signature_validity = NOT_VERIFIED_WITH_QQ`。
8. 设置 `Cache-Control: no-store` 与 `X-Content-Type-Options: nosniff`。
9. 研究后端必须传播 `X-Gooq-Bare-Loader-Only`。

**客户端必须：**

1. 实现 `/gooq/v1/*`，不静默降级到 legacy。
2. 发送规范小写 hex、精确请求 key 和唯一 `request_id`。
3. 严格校验响应 key、回显 `request_id`、`protocol`、profile version/module hash、`signature_validity` 与 hex/长度。
4. 除非显式研究 provider，否则拒绝带 scope 标记的响应。
5. 把非法响应/重定向/传输失败按协议归类为 `unknown`。
