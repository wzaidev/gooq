# 命令行

## `gooq`（PC）

```bash
go run ./cmd/gooq \
  -app linux-54395 \
  -session ./session.json \
  -sign-url http://127.0.0.1:8080 \
  -sign-format gooq-v1 \
  -sign-token-file /protected/signer.token
```

`-app` 支持 `linux`、`linux-46494`、`linux-54395`、`mac`、`mac-52194`。签名 token 从环境变量（默认 `GOOQ_SIGN_TOKEN`）或受保护文件读取，不接受命令行 token。

`-exit-mode` 控制正常退出（信号退出或 `-once`）：

| 值 | 行为 |
|---|---|
| `disconnect`（默认） | 停止本地任务并关闭连接，不发送 `UnRegister`，保留会话供下次启动恢复 |
| `offline` | 执行 `PreOffline` 并发送 `UnRegister`，明确下线 |

`-sign-format`：

| 值 | 说明 |
|---|---|
| `gooq-v1` | 新 GOOQ Signer 接口格式/协议 1.0，调用 `/gooq/v1/health` 与 `/gooq/v1/sign`（默认、推荐） |
| `compat-v2` | 旧版 V2 兼容 adapter |
| `legacy` | 旧版兼容 adapter，已弃用 |

使用 `gooq-v1` 时必须提供非空 Bearer token；`pure` 签名已移除并会被拒绝。

## `gooq-android`

```bash
go run ./cmd/gooq-android \
  -app phone -uin 10001 -session ./android-session.json \
  -sign-url http://127.0.0.1:8080
```

`-app` 支持 `phone`、`pad`、`harmony`；没有 session 时会交互式读取账号/密码。`-exit-mode` 同样支持 `disconnect`（默认，不发 `UnRegister`）和 `offline`（明确下线）。

## `gooq-signer`

```bash
go run ./cmd/gooq-signer \
  -directory /path/to/module \
  -version 3.2.35-54395 \
  -token-file /protected/signer.token \
  -listen 127.0.0.1:8080 \
  --worker-isolation
```

服务端提供：

| 端点 | 说明 |
|---|---|
| `GET /gooq/v1/health` | GOOQ v1 就绪/发现（需要 Bearer） |
| `POST /gooq/v1/sign` | GOOQ v1 新签名接口（需要 Bearer） |
| `GET /health` | 旧版 health 兼容 |
| `POST /api/sign/sec-sign` | 旧版 V2 兼容 |
| `POST /` | 旧版 legacy 兼容（已弃用） |

服务端只有 native 后端；`--worker-isolation` 是 native 的隔离 worker 模式（推荐生产）。详细字段与行为见[标准总览](../reference/signer-standard.md)、[接口格式](../reference/signer-interface.md)和[协议](../reference/signer-protocol.md)；相关项目见[致谢](../reference/acknowledgements.md)。

## `fetch-qq-module.sh`

```bash
bash scripts/fetch-qq-module.sh \
  --profile 3.2.35-54395 \
  --output /opt/gooq-signer/module
```

自动下载并校验固定 profile 的官方 Linux QQ 包，提取 `wrapper.node`、`libbugly.so`、`libcrbase.so` 并生成 `module.json`；支持 `3.2.35-54395` 与 `3.2.36-55123`，可用 `--package` 指定已下载的包，`--force` 覆盖已有四个模块文件。`3.2.19-39038` 没有固定下载源，需手动准备。独立发行包 `gooq-signer-<tag>-linux-amd64.tar.gz` 已内置此脚本。

## `gooq-acceptance`

```bash
go run ./cmd/gooq-acceptance -plan /protected/plan.json
```

真实账号验收必须显式授权，并使用脱敏计划/报告；合成测试不等同于接收端送达证据，仍需外部账号、接收端和管理员隔离条件。
