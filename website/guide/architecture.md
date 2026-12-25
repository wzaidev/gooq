# 统一架构

```text
github.com/wzaidev/gooq  （单一 Go module / 单一 Git 仓库）
├── gooq (根包)        PC 与 Android 易用入口
├── client/            PC 协议客户端
├── client/androidlogin/ Android 协议客户端（适配层）
├── common/            共享模型、会话与签名
├── protocol/          SSO/服务/Schema
├── crypto/            TEA/ECDH/AES/哈希
├── signer/            固定官方模块校验与隔离调用
├── cmd/gooq           PC CLI
├── cmd/gooq-android   Android CLI
├── cmd/gooq-signer    签名服务
└── website/           VitePress 文档
```

## 为什么 PC/Android 不拆分

两者在登录流程、票据和部分服务字段上不同，但共享签名规则、密码学、错误策略、发布节奏和用户边界。拆分仓库会导致版本漂移、重复安全修复和签名兼容分叉。gooq 用包边界隔离差异，而不是用仓库边界。

## 安全边界

- 不发现、不注入、不 Hook QQ 进程，不操作 QQ 内存。
- 会话文件与签名 token 永不提交；示例必须脱敏。
- 签名服务必须失败关闭；不能隐式回退 unsigned。