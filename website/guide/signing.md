# 签名服务器与安全

gooq 的签名服务器标准是 **GOOQ Signer 标准 1.0**——一个标准、两件必须配套使用的事：

| 组成 | 内容 | 规范原文 | 本站页面 |
|---|---|---|---|
| **标准总览** | 两部分如何共同组成完整标准、生命周期/结果/一致性入口 | `spec/signer/README.md` | [GOOQ Signer 标准 1.0 总览](../reference/signer-standard.md) |
| **接口格式 1.0** | HTTP/JSON 端点、精确字段、类型、限制、错误信封与错误码表 | `spec/signer/gooq-signer-interface-v1.md` | [GOOQ Signer 接口格式 1.0](../reference/signer-interface.md) |
| **协议 1.0** | 生命周期、请求身份、发送前/发送后边界、结果分类、重试规则、worker generation、安全、威胁模型 | `spec/signer/gooq-signer-protocol-v1.md` | [GOOQ Signer 协议 1.0](../reference/signer-protocol.md) |

新接口路径是 **`/gooq/v1/health`** 和 **`/gooq/v1/sign`**。旧的 `/health`、`/api/sign/sec-sign`、`/` 仅保留为旧版兼容适配器，不属于 GOOQ Signer 标准 1.0。相关上游项目见[致谢](../reference/acknowledgements.md)。

## 1. 推荐部署拓扑

```text
QQ 客户端 / gooq SDK
        │  loopback HTTP 或 TLS + Bearer token + /gooq/v1 JSON
        ▼
gooq-signer（HTTP 父进程，127.0.0.1:8080）
        │  有界准入、预发送/歧义分类、无 token IPC
        ▼
隔离 worker 子进程
        │  已校验的官方 wrapper.node
        ▼
固定 profile：3.2.19-39038 / 3.2.35-54395 / 3.2.36-55123
```

- 只监听 `127.0.0.1` 或 `::1`；默认 `127.0.0.1:8080`。
- 使用专用系统账号运行；官方模块目录只读；token 文件 `0600` 或密钥库。
- 生产推荐 `--worker-isolation`：父进程处理 HTTP/token/认证，worker 只加载已校验模块并通过专用 fd3/fd4 IPC 执行签名。
- worker 的 stdout/stderr 不进入 IPC；worker 不接收客户端 token、不监听端口。
- 生产禁止注入、Hook、读取 QQ 进程内存，禁止假签名或静默 unsigned fallback。

## 2. 启动前准备

### 2.1 固定官方模块

把官方模块目录放在只读位置，并保持 `module.json`、模块文件、依赖文件以及哈希完整。服务启动前会验证：

- profile 版本与 entry offset
- 官方模块 SHA-256
- 依赖清单哈希

未验证的文件、未知 offset 或 profile 不匹配都会失败关闭，不会加载猜测的模块。

### 2.2 自动下载并提取模块（可选）

仓库提供脚本 `scripts/fetch-qq-module.sh`，在 Linux 上自动下载固定版本官方 QQ 包、校验包 SHA-256、提取模块文件、校验每个成员哈希并生成 `module.json`：

```bash
bash scripts/fetch-qq-module.sh \
  --profile 3.2.35-54395 \
  --output /opt/gooq-signer/module
```

支持自动准备的固定 profile：

| profile | 包格式 | 包 SHA-256 |
|---|---|---|
| `3.2.35-54395` | RPM | `dfd8d3dd6b699e5f1ad6855e4f3e5a6a76683d4cfeaf0052f5514c26e6aa5077` |
| `3.2.36-55123` | DEB | `92336673431dee3a06f5bb5143bac0127617515c10383e712791106ad3314a9f` |

- 脚本只把下载包当作传输载体：先校验包 SHA-256，再校验 `wrapper.node`、`libbugly.so`、`libcrbase.so` 的固定哈希，任一不匹配立即失败，不写入输出目录。
- 需要 `curl` 或 `wget`、`sha256sum`（或 `shasum`）；DEB 需要 `dpkg-deb` 或 `bsdtar`，RPM 需要 `bsdtar` 或 `rpm2cpio`+`cpio`。
- 已缓存/离线包可通过 `--package ./QQ-3.2.35-54395-amd64.rpm` 传入，仍会校验固定哈希。
- 输出目录默认拒绝覆盖已有模块文件；确认覆盖需加 `--force`。
- `3.2.19-39038` 目前没有固定包下载源与包哈希，脚本会明确拒绝；请手动准备该 profile，或使用上面的 `3.2.35-54395` / `3.2.36-55123`。
- 官方 QQ 模块文件不会提交进仓库；脚本也不会修改任何系统目录，请把输出目录放到受保护的部署路径。

### 2.3 生成 token

参考服务端要求 64 位小写十六进制 token（32 字节随机）：

```bash
umask 077
python3 -c 'import secrets; print(secrets.token_hex(32))' > /protected/signer.token
chmod 600 /protected/signer.token
```

不要把 token 写进命令行、URL、日志或 Git；客户端从环境变量或受保护文件读取。

## 3. 启动签名服务

```bash
go run ./cmd/gooq-signer \
  -directory /path/to/module \
  -version 3.2.35-54395 \
  -token-file /protected/signer.token \
  -listen 127.0.0.1:8080 \
  --worker-isolation
```

可选参数：

- `-directory`：包含 `module.json`、`wrapper.node` 与依赖文件的目录（必需）。
- `-version`：显式固定 profile 版本；省略时由 `module.json` 声明，必须与固定 profile/hash 匹配。
- `-token-file`：恰好 64 位小写十六进制 token 文件（必需）。
- `--worker-isolation`：父进程不 `dlopen`，通过专用 IPC 在隔离 worker 中执行 native 签名（推荐生产）。
- `-listen`：只接受字面 loopback IP + 端口（默认 `127.0.0.1:8080`）。
- 服务端只有 native 后端；pure/bare-loader 签名已移除，不再有 `-backend pure`、`pure` sign-format、research fixture 构建标签或 scope 响应头。

发布 `v*` tag 时，Release 除了全平台归档，还会额外生成独立的 **`gooq-signer-<tag>-linux-amd64.tar.gz`**（含 `.sha256`），归档内包含：

```text
gooq-signer-<tag>-linux-amd64/
  gooq-signer
  scripts/fetch-qq-module.sh
  LICENSE
  NOTICE.md
  ACKNOWLEDGEMENTS.md
```

只有 Linux amd64 归档包含可用的 native signer；其他平台的 `gooq-signer` 是 fail-closed stub，不提供 native 后端。

## 4. 先检查健康状态

```bash
curl -sS \
  -H "Authorization: Bearer $GOOQ_SIGNER_TOKEN" \
  http://127.0.0.1:8080/gooq/v1/health
```

示例响应：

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

> `ready:true` 只说明服务可以尝试签名；`signature_validity:"NOT_VERIFIED_WITH_QQ"` 表示健康检查和合成测试都不是 QQ 真号验收。

## 5. 使用新接口签名

### 5.1 直接 HTTP 调用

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

成功响应：

```json
{
  "protocol": "gooq-signer/1.0",
  "request_id": "req-1",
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

### 5.2 Go SDK

```go
provider, err := sign.NewGooqSignerProvider(
    "http://127.0.0.1:8080",
    token, // 从受保护文件/环境读取
    uin,
    guid, // 32 位小写 hex
    "V1_LNX_NQ_3.2.35_54395_GW_B",
)
if err != nil {
    return err
}
result, err := provider.Sign(ctx, "wtlogin.login", seq, body)
```

### 5.3 CLI

```bash
go run ./cmd/gooq \
  -app linux-54395 \
  -session ./session.json \
  -sign-url http://127.0.0.1:8080 \
  -sign-format gooq-v1 \
  -sign-token-file /protected/signer.token
```

token 也可以放在默认 `GOOQ_SIGN_TOKEN` 指向的环境变量中；不要写进命令行参数、URL 或仓库。

`-sign-format` 支持：

- `gooq-v1`：新的 GOOQ Signer 接口格式/协议 1.0（默认、推荐）
- `compat-v2`：旧版 V2 兼容 adapter
- `legacy`：旧兼容 adapter

`pure` 已移除；任何尝试选择 `pure` 的配置都会被拒绝。

## 6. 结果分类与重试规则

新协议把每次签名尝试分成三类：

| 结果 | 依据 | 客户端动作 |
|---|---|---|
| **Signed** | `200 signed` 且全部严格校验通过 | 可使用签名；QQ 是否接受仍需真实验收 |
| **Definitely not sent** | 合法错误信封 `delivery:"not_sent"` | 明确失败；仅 `retryable:true`（503 BUSY/UNAVAILABLE）可用**新请求**退避重试 |
| **Outcome unknown** | `SIGNER_OUTCOME_UNKNOWN`、超时、断连、重定向、非法响应 | fail-closed，**绝不自动重放** |

关键规则：

1. 每次尝试必须生成新的 `request_id` 和新的 `sequence`；重试也必须是新请求，不能重放旧请求。
2. 只有 `503 SIGNER_BUSY` / `SIGNER_UNAVAILABLE` 且 `delivery:"not_sent"` 且 `retryable:true` 才允许自动重试，并要有界退避。
3. `500 SIGNER_OUTCOME_UNKNOWN`（`delivery:"unknown"`）绝不自动重试。
4. 传输超时、断连、3xx、非法响应 envelope、request ID 不一致都按 unknown 处理。
5. SDK 重试耗尽或遇到 fail-closed 错误必须返回失败，绝不能回退 unsigned。
6. 服务端每次请求最多调用一次 backend；worker 发送后崩溃/超时会退役当前 generation，新请求才可启动新 generation。

详细状态图和分类见 [GOOQ Signer 协议 1.0](../reference/signer-protocol.md)。

## 7. 支持的 pinned native profiles

| 版本 | entry offset | wrapper.node SHA-256 |
|---|---|---|
| `3.2.19-39038` | `0x5ADE220` | `129a5f92575a3ca86e00e03359df48abb40357234f67813bf5cfb1113022068b` |
| `3.2.35-54395` | `0x6856284` | `dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328` |
| `3.2.36-55123` | `0x69225AC` | `9587c669adbfc5e785bdc4c5eed063ff4c19833dad2558afac88410f84d3a973` |

默认 profile 保持 `3.2.19-39038`；所有 profile 都必须显式固定并校验模块/依赖哈希与入口偏移，生产禁止自动探测未知偏移。

## 8. 禁止事项

- 禁止注入、Hook、读取 QQ 进程内存。
- 禁止假签名、绕过登录、接受未验证的 URL/MsgInfo。
- 禁止把 `/gooq/v1/health`、旧 `/health`、48 字节签名或合成测试当作 QQ 真号验收。
- 禁止把 token、session 或原始包体写进日志、Git 或 URL。
- 禁止自动重放任何结果未知的签名请求。
- 禁止引入/使用任何非 native 的未校验签名后端（pure/bare-loader 已移除）。

## 9. Legacy 兼容接口

如果需要兼容旧客户端，参考服务端仍提供：

- `GET /health`
- `POST /api/sign/sec-sign`（旧版 V2）
- `POST /`（旧版 legacy，已弃用）

它们不属于 GOOQ Signer 标准 1.0，不携带 v1 的 `request_id`、精确 key 校验与 `delivery/retryable` 结果分类。新集成必须直接使用 `/gooq/v1/*`，不得依赖这些兼容接口，也不得从 v1 静默降级到它们。

## 10. 标准文档与致谢

- [GOOQ Signer 标准 1.0 总览](../reference/signer-standard.md)
- [接口格式 1.0](../reference/signer-interface.md)（wire format、严格 JSON、错误码表、一致性向量）
- [协议 1.0](../reference/signer-protocol.md)（生命周期、结果分类、重试、worker generation、安全、威胁模型、一致性测试）
- [命令参考](../reference/commands.md)
- [致谢：相关项目与贡献](../reference/acknowledgements.md) · 仓库 [`NOTICE.md`](https://github.com/wzaidev/gooq/blob/main/NOTICE.md)
