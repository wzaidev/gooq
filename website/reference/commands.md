# 命令行

## `gooq`（PC）

```bash
go run ./cmd/gooq \
  -app linux-54395 \
  -session ./session.json \
  -sign-url http://127.0.0.1:8080 \
  -sign-format lagrange-v2
```

`-app` 支持 `linux`、`linux-46494`、`linux-54395`、`mac`、`mac-52194`。签名参数从环境变量（默认 `ACIDIFY_SIGN_TOKEN`）或受保护文件读取，命令行不再接受明文 token。

## `gooq-android`

```bash
go run ./cmd/gooq-android \
  -app phone -uin 10001 -session ./android-session.json \
  -sign-url http://127.0.0.1:8080
```

`-app` 支持 `phone`、`pad`、`harmony`。密码与 session 均为敏感数据。

## `gooq-signer`

```bash
go run ./cmd/gooq-signer \
  -directory /path/to/module \
  -version 3.2.35-54395 \
  -token-file /protected/signer.token \
  -listen 127.0.0.1:8080 \
  --worker-isolation
```

`--worker-isolation` 是显式 native 实验/推荐隔离模式；默认 in-process `native` 不变。`pure` 仅用于离线研究。

## `gooq-acceptance`

```bash
go run ./cmd/gooq-acceptance -plan /protected/plan.json
```

真实网络需要显式授权环境变量；报告会脱敏，健康检查与发送响应不等于接收端送达。
