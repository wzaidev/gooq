# GOOQ Signer Protocol 1.0

完整规范位于仓库 [`spec/signer/gooq-signer-protocol-v1.md`](https://github.com/wzaidev/gooq/blob/main/spec/signer/gooq-signer-protocol-v1.md)。这里是推荐摘要。

## 推荐接口

- `GET /health`：只报告服务 readiness/version/module hash 与 `signature_validity:"NOT_VERIFIED_WITH_QQ"`，不证明 QQ 接受。
- `POST /api/sign/sec-sign`：Lagrange V2 签名，新客户端优先使用；校验 QUA 版本与响应版本一致，`sec_sign` 非空，token/extra 字段必须显式存在。
- `POST /`：仅兼容旧客户端的 legacy API。

## 错误与重试

| 状态 | 代码 | 客户端动作 |
|---|---|---|
| 400 | `SIGNING_REQUEST_REJECTED` | 失败关闭，不自动重试；可能写后歧义 |
| 401 | `UNAUTHORIZED` | 检查凭据 |
| 503 | `SIGNER_BUSY` | 确定 pre-send；调用方可用全新请求有限重试 |
| 503 | `SIGNER_UNAVAILABLE` | 确定 pre-send；恢复服务后新请求 |

超时、断连和 400 后禁止用旧 sequence 重放。每次重试必须使用新 sequence。

## 安全要求

TLS 或受信 loopback；所有接口需恰好一个 Bearer header；禁止重定向与日志泄露；模块与依赖加载前哈希校验；生产默认 native；worker 隔离推荐；pure 仅离线且需 scope 标记。

标准不替代操作系统隔离、TLS、秘密生命周期或 QQ 真实验收。
