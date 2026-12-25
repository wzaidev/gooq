# 快速开始

## 安装

需要 Go 1.25 或更新版本。gooq 只依赖 Go 标准库。

```bash
go get github.com/wzaidev/gooq
```

## PC 客户端

```go
session, _ := common.EmptySessionStore()
provider, _ := sign.NewLagrangeUrlSignProvider(
    "http://127.0.0.1:8080", token, 10001, guid,
    "V1_LNX_NQ_3.2.35_54395_GW_B",
)
bot, err := gooq.NewPC(ctx, common.AppInfoLinux54395, session, provider, gooq.PCOptions{})
```

随后按 `PCClient` 的 `Start`、`Login`、`Dispatcher` 和事件订阅 API 使用。完整生命周期示例见仓库 `README.md` 与 `docs/`。

## Android 客户端

Android 仍在同一个 `github.com/wzaidev/gooq` 模块里，使用 `gooq.NewAndroidBot` 和 Android 专用 sign provider。PC/Android 协议差异不导致仓库拆分。

## 本地检查

```bash
go test ./...
go vet ./...
cd website && npm ci && npm run docs:build
```

> 这些测试证明离线编解码、状态机与集成边界，不证明 QQ 服务端接受真实登录或消息。