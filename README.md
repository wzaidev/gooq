# gooq

纯协议 Go QQ 客户端库：PC 与 Android 同仓库、同模块、同签名服务器标准、同文档站。不注入、不 Hook、不读取 QQ 进程内存。

[![Go](https://img.shields.io/badge/Go-1.25%2B-00ADD8?logo=go)](go.mod)
[![License](https://img.shields.io/badge/License-AGPL--3.0--only-blue.svg)](LICENSE)
[![Docs](https://img.shields.io/badge/docs-VitePress-green)](https://wzaidev.github.io/gooq/)

> 离线测试不等于 QQ 服务端验收；真实登录、消息和接收端送达仍需专用账号与人工验证。

## 安装

```bash
go get github.com/wzaidev/gooq
```

Requires Go 1.25+；仅使用 Go 标准库。

## 快速开始

```go
session, _ := common.EmptySessionStore()
provider, _ := sign.NewGooqSignerProvider(
    "http://127.0.0.1:8080", token, 10001,
    "00112233445566778899aabbccddeeff",
    "V1_LNX_NQ_3.2.35_54395_GW_B",
)
bot, err := gooq.NewPC(ctx, common.AppInfoLinux54395, session, provider, gooq.PCOptions{})
```

Android 使用同一个模块：

```go
bot, err := gooq.NewAndroidBot(ctx, android.AppInfoAndroidPhone, session, provider, gooq.AndroidOptions{})
```

## 命令

```bash
go run ./cmd/gooq -app linux-54395 -session session.json -sign-url http://127.0.0.1:8080 -sign-token-file signer.token
go run ./cmd/gooq-android -app phone -uin 10001 -session android-session.json -sign-url http://127.0.0.1:8080
go run ./cmd/gooq-signer -directory /path/to/module -version 3.2.35-54395 -token-file signer.token --listen 127.0.0.1:8080 --worker-isolation
go run ./cmd/gooq-acceptance -plan plan.json
```

`gooq` 默认使用新的 `gooq-v1` 签名接口；`gooq-signer` 只有 native 后端，支持 pinned profiles `3.2.19-39038`、`3.2.35-54395`、`3.2.36-55123`，推荐 `--worker-isolation`。pure/bare-loader 签名已移除。Release 的 `v*` tag 会额外发布独立的 `gooq-signer-<tag>-linux-amd64.tar.gz`。

自动准备官方模块目录（Linux，`3.2.35-54395` / `3.2.36-55123`）：

```bash
bash scripts/fetch-qq-module.sh --profile 3.2.35-54395 --output /opt/gooq-signer/module
```

## 文档

- 文档站：https://wzaidev.github.io/gooq/
- GOOQ Signer 标准 1.0（接口格式 + 协议，两份配套规范）：[`spec/signer/README.md`](spec/signer/README.md)
- 接口格式 1.0：[`spec/signer/gooq-signer-interface-v1.md`](spec/signer/gooq-signer-interface-v1.md)
- 协议 1.0：[`spec/signer/gooq-signer-protocol-v1.md`](spec/signer/gooq-signer-protocol-v1.md)
- 致谢：[`ACKNOWLEDGEMENTS.md`](ACKNOWLEDGEMENTS.md) / [`NOTICE.md`](NOTICE.md)
- 源码文档：[`docs/`](docs/)、[`website/`](website/)

## 开发

```bash
go test ./...
go test -race ./...
go vet ./...
cd website && npm ci && npm run docs:build
```

提交请使用 Gitmoji，例如 `✨ feat(signer): ...`、`🐛 fix(protocol): ...`、`📝 docs: ...`；详见 [`CONTRIBUTING.md`](CONTRIBUTING.md)。

## 许可

AGPL-3.0-only。上游归属与声明见 [`NOTICE.md`](NOTICE.md)；非约束性维护者 AI 使用请求见 [`AI-USE-NOTICE.md`](AI-USE-NOTICE.md)，不构成额外许可条款。
