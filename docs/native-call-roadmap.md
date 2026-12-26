# 官方 `wrapper.node` 调用路线：高效、安全、稳定

日期：2026-12-21

## 0. 路线决定与冻结边界

签名算法反演、pure Go 推导和 O3/DeviceInfo 研究已经形成可复核归档；它们作为离线基线保留，不再作为当前主要开发方向。后续工作集中到**独立进程中调用官方 `wrapper.node` 的工程可靠性**：减少不必要的调用层开销，限制故障半径，使单次失败可判定，并让后续新请求可恢复。

本路线不改变以下硬约束：

- 只调用经逐文件 SHA-256 验证的固定官方模块；`3.2.35-54395` 入口 `0x6856284`，SHA-256 `dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328`。
- 只支持 `native` 后端；不自动回退到其他后端或 unsigned。
- pure/bare-loader 签名已移除，不再提供 pure 后端、provider、CLI 格式或 scope 响应头。
- 不注入、不 Hook、不读写 QQ 进程内存；不伪造签名、登录、URL、MsgInfo 或线上接受。
- 不把 `/health`、固定 48 字节输出、离线一致或接收端假数据当作 QQ 验收。
- 不假设 native 中途失败后的 counter/entropy 一定未推进；请求一旦可能写入/开始 native 计算，失败后不得自动重试。
- 原研究目录与 `archive/signature-20261221/` 存档均不修改；本路线不回写历史“通过”结论。

## 1. 当前调用链基线

```text
调用方（CLI / 协议客户端）
  → loopback authenticated HTTP（legacy 或 Lagrange V2）
  → cmd/acidify-signer 严格 JSON/hex、认证与尺寸检查
  → signer.nativeBackend
       - 进程启动时 VerifyModule 逐文件校验
       - dlopen 官方模块到 signer 自己的进程
       - 单进程一次初始化、固定 profile
       - Mutex 串行化调用（模块全局状态）
       - 每次调用 C.CString + C.malloc body/output + native entry + 拷贝结果
  → 0x300 输出区按固定偏移复制 sign/token/extra
```

已具备的安全性质：模块在 `dlopen` 前校验；严格 Bearer token；请求体、command、响应均有边界；不向日志输出请求/签名；HTTP 默认失败关闭；Transport/Runner 已能区分 pre-write `NOT_WRITTEN`、写后 `UNKNOWN` 与 `RESPONSE_DECODED`，且不自动重放。

当前工程缺口：

1. 官方模块与 HTTP 服务在同一进程；native 崩溃或超时会终止整个 signer。systemd 可以重启服务，但不能为已开始的请求证明 native 是否推进，也不能保留可审计的逐请求 disposition。
2. native 调用不可中断；取消只能停止等待，不能停止正在执行的 native 计算。
3. 每次调用有 C 堆分配/复制；HTTP/JSON/hex 与 cgo 边界开销尚未用真实 native 基线量化。
4. 单 worker 串行；提高并发若采用多进程，需要单独证明各进程独立状态对 QQ 的有效性，不能先假设。
5. systemd 的 IP/Proc/ptrace/swap 完整隔离仍依赖系统管理员；它属于上线门槛，不能由 Go 单测代替。
6. native 中途失败原子性仍为 UNKNOWN，禁止将“重启 worker”实现为透明重试。

## 2. 目标架构（先验证，后启用）

```text
客户端 → 本地认证入口（父进程）
           - token 校验、HTTP/JSON 边界、限流、审计、错误映射
           - 不加载 wrapper.node
           └─ 固定长度二进制 IPC ─→ 独立 worker 子进程
                                      - 启动时再次 VerifyModule
                                      - 只加载一个固定 profile 的官方模块
                                      - 无网络、无客户端 token、最小权限
                                      - 一次只处理一个固定请求；预热后复用
```

关键设计：

- **效率**：worker 预热后复用，不在每次请求重复 `dlopen` 或哈希验证；父子只传已校验的紧凑二进制帧，worker 不运行 HTTP/JSON 栈。默认先保持 1 个 worker。是否可安全扩展到 N 个 worker 必须经独立进程状态与 QQ 验收，不能只按 CPU 核心数并发。
- **安全**：父进程不加载第三方 native 代码；worker 不接收客户端 Bearer token，不监听网络，不保留请求日志；模块路径、入口和允许版本由父进程固定并校验，不接受客户端参数。IPC 采用有版本、长度上限和严格状态的 binary framing。
- **稳定**：父进程记录 worker generation 与每次请求的精确状态。只有“确实尚未把请求交给 worker/native”的发送前失败可返回确定失败；已发送后 worker 崩溃、超时或 IPC 断开的请求统一返回歧义/`UNKNOWN`，不重试。后续**新**请求可创建新 generation worker，旧请求永不迁移。
- **失败关闭**：协议不匹配、模块/依赖哈希失败、环境门禁失败、队列溢出、畸形响应、短写/截断均失败关闭；不得回退到其他签名后端或 unsigned。

## 3. 分阶段实施与门槛

### M0 归档与基线（当前）

- [x] 建立 `archive/signature-20261221/`、ZIP 与 SHA-256。
- [x] 新增 Go 调用层基准 `signer/call_layer_benchmark_test.go`。
- [x] 明确现有调用链的缺口与不变量。

### M1 调用层基准（Linux 真实 native 已测，单次结果）

先运行现有 stub 基准，固定环境、Go 版本、CPU 和参数，作为 HTTP/JSON/hex 层开销参考。2026-12-21 本机 Windows amd64（Intel i5-6400）`-benchtime=1s -count=3 -benchmem`：

| 基准 | 时间范围 | 分配 |
|---|---:|---:|
| Legacy，512 字节输入 | 14.2–15.0 µs/op | 13,208–13,211 B/op，69 allocs/op |
| Lagrange V2，512 字节输入 | 17.5–18.5 µs/op | 13,893–13,897 B/op，87 allocs/op |
| Legacy，4 字节输入 | 10.6–10.8 µs/op | 9,111–9,114 B/op，61 allocs/op |
| 被拒绝的非法请求 | 10.0–10.1 µs/op | 8,563–8,566 B/op，57 allocs/op |

父/worker binary IPC 的 Windows fake 子进程基准（预分配 stub 响应，复用同一预热 worker，不含 HTTP 与真实 native 计算）`-benchtime=2s -count=5`：98.6–102.5 µs/op，882 B/op，13 allocs/op。它量的是监督器锁/通道、帧编解码、两条匿名管道与子进程调度；Linux 真实进程开销和 native 计算时间必须另测。

2026-12-23 在隔离 Debian VM（Go 1.27.5 linux/amd64、GCC 14、固定模块 SHA-256 复核）对真实 native 的单次 `-benchtime=1s -count=1` 结果：

| body | direct native | parent/worker native | worker alloc |
|---:|---:|---:|---:|
| 4 B | 1.940 ms/op | 3.715 ms/op | 730 B/op，10 allocs/op |
| 256 B | 1.822 ms/op | 1.987 ms/op | 1,000 B/op，10 allocs/op |
| 65,536 B | 2.647 ms/op | 3.010 ms/op | 74,388 B/op，10 allocs/op |

同一 VM 的前一版 worker 在 64 KiB 为 6.674 ms/op、148,218 B/op、13 allocs/op；改为单次分配填帧后为 3.010 ms/op、74,388 B/op、10 allocs/op。单次结果受进程调度/模块调试输出/内部随机工作影响，尤其 4 B 有波动，不应当作稳定吞吐 SLA。它证明调用与优化链路可测且真实 native 可运行，不是 QQ 接受或生产性能批准。

以上 Windows stub 基准仅测 HTTP/JSON/hex 等调用层，不含真实 `wrapper.node` 算力；与 Linux VM 结果分开归因。

M1 后续必须：

1. 在隔离 Linux VM 使用官方模块运行 native 基准（合成输入，不连接 QQ），记录 p50/p95/p99、CPU、RSS、吞吐、每请求分配与交叉进程开销。
2. 将“父 HTTP + IPC + worker”与“单进程直调”对比；保留失败/拒绝路径基准。
3. 任何优化（持久 C 缓冲、去掉重复复制、减少 JSON 分配）必须先有基线、正确性差分和 Race/ASan/UBSan 证据；不得以牺牲长度检查、清零或错误语义换性能。

### M2 父/worker 监督与 IPC（离线原型已进入）

2026-12-22 已增加显式 `cmd/acidify-signer --worker-isolation`、同可执行文件隐藏 `--internal-worker`、`signer/worker_protocol.go` 与 `signer/worker_backend.go`。Windows fake 子进程测试覆盖成功复用、严格 HTTP handler、崩溃不重放、超时/失败/关闭产生歧义并换 generation、错身份拒绝启动、启动崩溃、排队取消 pre-send。当前仅离线协议/监督证据；尚未在 Linux 真实 native 上运行，也未启用默认或生产。

1. [x] 离线原型定义版本化 48 字节固定头部和尺寸上限；请求包含 request/generation/sequence/command/body；响应包含状态和 sign/token/extra，无 JSON/日志透传。
2. 父进程显式建模 `pre-send`、`sent-to-worker`、`worker-complete`、`worker-lost`、`response-decoded`，与现有 Transport disposition 语义对齐。
3. [x] 离线：worker 主动退出/崩溃/超时/IPC EOF：已发送请求不重试；清理并增加 generation 后为后续新请求启动新 worker。
4. [x] 离线：单 worker 串行，默认 admission 上限 2（1 活跃 + 1 等待，可配置 1–64），超限立即 `ErrWorkerBusy` 且不发送；等待 gate 可被上下文或 Close 中断并属于 pre-send；发送后取消/超时报告 `WorkerAmbiguousError` 并隔离 generation。真实 HTTP 负载/背压仍需在 Linux 压测。
5. [x] Windows fake worker/子进程测试状态机与崩溃；[x] 2026-12-23 Linux VM 真实模块验证 `--worker-isolation`：CGO1 构建与测试、空闲 SIGKILL 新 generation 恢复、80/80 临时 loopback HTTP 请求、子进程参数/token 隔离、fd3/fd4 IPC 与 `/dev/null` stdout/stderr。首轮失败的 stdout IPC（request_id 64 被 native 调试十六进制输出破坏）作为反例保留。
6. [x] 2026-12-23 真实 VM 故障矩阵：normal 3 轮、Go ASan 2 轮、C-shim UBSan 2 轮；每轮空闲 SIGKILL、空闲 SIGTERM、SIGSTOP 后在途超时、独立 cgroup `memory.oom.group=1` OOM（`oom_kill`/`oom_group_kill` 核对）后均由新 generation 成功恢复，sanitizer 日志为空。normal/ASan/UBSan 各 240 并发请求只出现 200 或 503 `SIGNER_BUSY`，随后 5/5 顺序请求恢复且 worker PID 不变。
7. [ ] 仍需完整 systemd/系统管理员主机隔离、QQ 接受、生产部署与更长时噪声压测；临时 VM 的故障/背压结果不等于这些外部验收。

### M3 主机隔离与真实 native 稳定性

- 父进程和 worker 均在专用账号下；worker 不监听网络；systemd 使用独立 unit/scope、`MemorySwapMax=0`、`LimitCORE=0`、只读模块与二进制、独立临时目录。
- 网络/Proc/ptrace/seccomp/cgroup 的实际效果必须由管理员验证；单元文件文本不是执行证据。
- 观察 native 真实崩溃、OOM、超时、SIGTERM、重启恢复；每类请求保留精确 disposition 和清理记录。

### M4 QQ 与生产验收

- 在专用账号、系统管理员隔离和官方接收端下执行冻结的 `L4_PREREGISTRATION.md`。
- 只有真实 QQ 接受、接收端确认、续期/重启/取消与系统隔离全部通过后才考虑生产切换；默认单 worker 是保守起点，多 worker 单独验收。

## 4. 非目标与禁止捷径

- 不通过 Node.js/Electron 宿主绕过已验证的 Linux cgo 调用边界；除非先给出独立 ABI/安全/稳定性证据并重新冻结设计。
- 不把 native 调用放到 HTTP 请求 goroutine 中无界并发，不调用未验证的模块内部全局对象，不猜测新版本入口/字段。
- 不以重试掩盖崩溃；不把 worker 重启成功等同于原请求成功。
- 不把本次 stub 基准视为生产性能、QQ 接受或“完全可靠”结论。
