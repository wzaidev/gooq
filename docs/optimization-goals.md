# Go 项目优化目标（NeoLuna 对照后）

> 目标来源：NeoLuna `658eeb1` 的实现与验证记录，以及当前 Go 代码的直接复核。NeoLuna 只提供运营语义参考，不替代 Go 的协议实现。不要把其风控参数当作腾讯规则或防踢保证。
>
> 当前官方 `wrapper.node` 的高效、安全、稳定调用路线与分阶段门槛见 `native-call-roadmap.md`。

## P0：先消除实现自身造成的危险行为

- [x] **签名失败关闭。** 每个需签名命令在 provider 缺失、网络/超时、空签名、版本不符、重定向、非法响应时均不得发包。显式兼容模式之外，不允许“出错后无签名继续”。支持 NeoLuna 的 legacy `{cmd,seq,src}` + version 契约，签名计入总请求期限。
- [x] **强制离线终态。** KickNT/心跳拒绝只触发一次：停止上线意图和心跳、关闭 Transport、拒绝后续操作、保留已确认结果、其余待定操作不得重放，迟到上线不得复活；两端 CLI 会安全清理并退出。
- [x] **冷会话身份。** 支持 Linux 3.2.35-54395；签名身份随当前 UIN/GUID 更新；扫码确认后立即核对预期账号；QR 取消/重启不更换 GUID/设备/AppInfo，不允许 UIN=0 进入签名；CLI 与 sidecar 已接入。
- [ ] **生产资源上限。** 默认限制畸形 SSO 帧、签名响应、Web 响应、分页和预加载；每页不能重新获得一份无限期总预算。

## Signer server 交付补充

- [x] `cmd/acidify-signer`：authenticated legacy 与 Lagrange V2 loopback API、模块/依赖哈希校验、64-hex token、严格 JSON 限制、健康检查和 Linux cgo 后端。
- [x] 原生桥使用 `--export-dynamic` 保留 `qq_magic_napi_register`，不需要 Node.js。真实签名仍要求 Linux x86-64 官方模块及运行时库。

## P1：可安全运行和验证

- [x] **可执行实号验收工具（含 Windows DACL 与 authenticated legacy）。** 显式环境开关、目标白名单、受保护 Session、脱敏 JSON，区分登录、协议响应、真实入站、接收方确认和 UnRegister。未知结果或重连后不重放；无真实观察者时确认保持 NOT_TESTED。
- [x] **续期与挑战协调（显式 opt-in）。** 按票据签发时间安排，先 drain 活跃操作并拒绝新请求，再 reconnect/renew；设置 drain/续期/挑战期限，失败停止，禁止到期自动 QR 循环；CLI 提供 `-session-renewal` 及期限参数。
- [x] **分页/读放大边界（核心与缓存透传完成）。** 重复 cookie/UIN、永久 IsEnd=false、无进展和总超时返回明确错误；保留合法空 cookie 首页续页与去重语义，分页错误会传给全部合并等待者。真实请求/缓存指标仍可继续补充。
- [ ] **协议实验逐变量进行。** `SsoNTLoginRefreshTicket`、PC `RegisterProxy.SsoInfoSync`、心跳和 `trpc.o3.*` 必须先取得权威 Schema/抓包，不能按命令名猜包。NeoLuna 的 `OFFICIAL_ENGINE_LIST` 不作默认规则。

## 当前执行分工

- `common/sign`、`protocol/service`：签名失败关闭与 legacy provider。
- `client`、`event`、`protocol/system`：强制离线状态机。
- `common`、`client/login`：54395、动态身份和初次持久化。
- `internal/livetest`：真实 PC 验收适配与计划/报告测试。
- `protocol/service/{friend,group,file}`：分页进展与总期限。

## 验收纪律

每项仍需 golden、fake sender、`httptest`/`net.Pipe`、Race 和构建证据。真实 QQ 的登录、收发、媒体、续期、挑战和 Web 结果只能来自指定测试账号及人工流程，不能以 NeoLuna 的历史记录或本地测试替代。
