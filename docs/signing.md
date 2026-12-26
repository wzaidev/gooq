# 签名失败策略与 HTTP 签名服务

## 默认失败关闭

`protocol/service.Dispatcher` 默认采用 `SigningFailClosed`：

- 缺少 provider、provider 返回错误、空签名或畸形 `SsoSecureInfo` 都会在 `SendPacket` 之前返回错误。
- 非关键命令与关键命令使用相同的失败关闭规则，不再只保护 `wtlogin.login`、`wtlogin.trans_emp` 和 `MessageSvc.PbSendMsg`。
- 请求超时从签名之前开始计算，签名与发送共享同一个 deadline；签名期间到期不会调用 `SendPacket`。
- 一个**非 nil signer 明确返回 `(nil, nil)`** 表示“经策略审核，此命令无需签名”，仍允许无签名发送。它与缺少 provider 或 provider 错误不同。
- 原始 `Dispatcher.SendPacket` 同样失败关闭。

需要逐字保留 Acidify 的非关键命令无签名回退时，库调用方必须显式选择兼容策略：

```go
dispatcher := service.NewDispatcher(
    sender,
    sign.DispatcherSigner(provider),
    service.WithAllowUnsignedCompatibility(),
)
```

`client.PCOptions` 和 `androidlogin.Options` 也提供 `AllowUnsignedCompatibility: true`。该选项恢复 Acidify 的 `Call` 回退以及关键命令的 `UrlSignException` 特判；原始调用的实际 provider 错误仍然返回。它是有意的兼容逃生口，不应作为 live CLI 的默认配置。两个 CLI 都使用零值，即失败关闭。

## PC CLI

`-sign-url` 配置签名服务。两个 live CLI 都会在启动网络前拒绝缺失的 provider；正常登录需要签名的命令不会静默发送无签名包。PC 的 `-sign-format` 支持：

- `gooq-v1`（默认）：向 `$URL/gooq/v1/health` 与 `$URL/gooq/v1/sign` 发送 GOOQ Signer 标准 1.0 请求；详细接口与协议见 `spec/signer/`。
- `compat-v2`：向 `$URL/api/sign/sec-sign` 发送兼容 V2 请求（`command/seq/body/uin/guid/qua`）。
- `legacy`：向**完整** `-sign-url` 发送 NeoLuna 兼容的 `{cmd,seq,src}`；不会拼接额外路径。

`pure` 签名已移除：没有内置 pure provider、bare-loader scope 头、research fixture 构建标签或 `-sign-format pure`。所有 live CLI 都必须配置 HTTP 签名服务；默认生产后端是固定 native 模块（进程内或 `--worker-isolation` 隔离 worker）。参考 `GooqSignerProvider` 与所有 provider 复用原有 service/dispatcher 的 command、sequence、完整 body、白名单和 `SsoSecureInfo` 顺序；失败默认关闭，不回退 unsigned。

Bearer secret 只能来自环境变量或文件，不再提供 `-sign-token` 命令行参数：

- `-sign-token-env`：环境变量名，默认 `GOOQ_SIGN_TOKEN`。
- `-sign-token-file`：包含 token 的文件，最多 4096 字节，首尾空白会去除。文件与环境变量不能同时配置。

NeoLuna 本机 legacy signer 示例（token 文件路径仅作示例，不输出其内容）：

```powershell
go run ./cmd/gooq `
  -app linux `
  -session .\gooq-session.json `
  -sign-format legacy `
  -sign-url http://127.0.0.1:8080/ `
  -sign-token-file .\private\signer.token
```

旧版 V2 使用环境变量的示例：

```powershell
$env:GOOQ_SIGN_TOKEN = Read-Host 'Signer token'
go run ./cmd/gooq `
  -app linux `
  -sign-url https://signer.example.internal `
  -sign-format compat-v2
```

`legacy` 必须提供非空 token。V2 的 token 可以按服务要求省略。不要把 token 写进 URL、命令行、脚本仓库或日志。

仓库内的 `cmd/gooq-signer` 同时实现 GOOQ v1 标准接口、authenticated legacy 与 旧版 V2 兼容接口，并要求 64 个小写十六进制字符的 Bearer token、匹配 loaded profile 的 Linux QUA 和回环监听。构建、固定模块哈希、启动方式及 native 安全限制见 `local-signer.md`，标准与一致性测试见 `spec/signer/`。

## HTTP 契约与限制

### Authenticated legacy

请求为 JSON，字节使用小写十六进制：

```json
{"cmd":"wtlogin.login","seq":5,"src":"00ff"}
```

成功响应必须包含匹配当前 AppInfo 的 `version`，以及 `value.sign/token/extra` 三个十六进制字符串：

```json
{"version":"3.2.19-39038","value":{"sign":"01ff","token":"","extra":"a0"}}
```

`sign` 必须非空；`token` 和 `extra` 可以为空。非零 `code`、缺失/错误版本、错误字段大小写、null、非法十六进制、空签名及畸形 JSON 都会失败。legacy 响应上限为 64 KiB，签名输入上限为 1 MiB。

### 旧版 V2

GUID 必须是 32 个十六进制字符（16 字节），QUA 必须非空且不含控制字符。CLI 从当前 AppInfo 和 session 生成它们。响应若声明 `version`，必须与 PC QUA 对应的协议版本一致；服务端 `message`、响应体和底层 URL 错误不会原样进入公开错误，避免泄漏 token、GUID、QUA 或私有响应内容。

### 共同传输规则

- 远程服务必须使用 HTTPS，默认及标准 `http.Transport` 最低 TLS 1.2。
- 明文 HTTP 只允许 `localhost` 或字面 loopback IP；拒绝非 loopback 明文地址。
- 拒绝 URL userinfo 和 fragment。既有 Android legacy 库的 challenge/response Basic Auth 例外仍保留其显式上游兼容行为，但不会把 URL 凭据放入错误。
- 不跟随任何重定向，避免把签名包或 Bearer token 转发到另一个地址。
- 未提供 HTTP client timeout 时默认 5 秒；dispatcher 的默认总请求期限仍为 10 秒。自定义 client 会被复制，provider 不会修改调用方原对象的 redirect/timeout 配置。
- 所有响应都有大小上限。网络错误会脱敏；超时仍可用 `errors.Is(err, context.DeadlineExceeded)` 判断。

这些检查只证明本地签名契约和失败策略，不证明签名会被 QQ 接受。真实版本、账号登录与消息收发仍需独立线上验收。
