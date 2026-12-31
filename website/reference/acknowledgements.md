# 致谢

gooq 以及 GOOQ 签名服务器标准 1.0 建立在一批开源项目和社区工作的基础之上。感谢所有上游作者、维护者与贡献者。

本页仅为致谢与背景说明，不改变任何许可证条款。具有法律约束的声明与许可证全文位于仓库的 [`NOTICE.md`](https://github.com/wzaidev/gooq/blob/main/NOTICE.md)、`LICENSE`、`AI-USE-NOTICE.md` 与 `signer/native/LICENSE`。项目名称与商标归各自所有者；致谢不代表背书、合作或隶属关系。

## 协议与接口基础

### Acidify

- **贡献**：协议与 API 结构、PC/Android 协议模型、签名流程、Packet/TLV/结构体模型，以及 system / friend / group / message / file / media / Web / Highway / Dataline 等服务清单、实体、事件与客户端行为设计。
- **许可**：GPL-3.0。GPL 源码继续遵循其原许可；gooq 组合分发按 AGPL-3.0 第 13 节以 AGPL-3.0-only 发布。详见 `NOTICE.md`。

### SnowLuma

- **贡献**：扩展服务接口（包括 OIDB helper 接口）、Web/Highway/Dataline/消息扩展模型、身份/事件总线/pipeline 结构、协议 fixtures 以及媒体集成工作。
- **许可与声明**：由 SnowLuma 衍生的扩展接口保留其原始声明与许可，记录在 `NOTICE.md`。

### NeoLuna

- **贡献**：原生签名桥接（native shim）设计、固定原生模块校验与加载方案、legacy 签名契约、本地部署与主机加固实践，以及隔离 worker 方向。`signer/native/native.c` 取自 NeoLuna 的 native signer 实现，并按 `signer/native/LICENSE` 以 AGPL-3.0-only 保留。
- **许可**：该 native shim 文件使用 AGPL-3.0-only。

### SignServer（Moew72）

- **贡献**：`signer/native/native.c` 的原始基础——通过 C 桥接在 Go signer/worker 自己的进程中调用官方 QQ 模块的签名入口，不向正在运行的 QQ 进程注入、不 Hook、不读取其内存。
- **许可**：AGPL-3.0-only，详见 `signer/native/LICENSE`。

## 官方模块与验证来源

### 腾讯 QQ 官方客户端模块

- gooq 会按固定 SHA-256 与入口偏移校验未修改的官方 `wrapper.node` 与依赖文件，目前锁定 `3.2.19-39038`、`3.2.35-54395`、`3.2.36-55123` 三个 profile。
- gooq 不注入 QQ 进程、不 Hook、不读取 QQ 进程内存，也不重新分发 QQ 客户端；部署者应从自己合法持有的官方客户端安装中取得模块文件。

### QQ-Linux 社区打包（soloxiaoye2022）

- 本地验收与哈希核对阶段使用了社区打包的官方 Linux QQ RPM 发行物来复现 `3.2.35-54395` profile。验证记录见仓库 `docs/local-signer-acceptance.md`。

## 其他签名实现参考

### ntqq-sign-server（Micuks）

- **贡献**：自托管 native 签名服务器实现；作为调用层签名性能、原生命名调用串行化与兼容 HTTP 接口的参考。其旧版 32 字节 hybrid/pure-cipher 缓存经过评估后未采用；评估记录见仓库 `docs/ntqq-sign-server-evaluation.md`。
- **许可**：AGPL-3.0。

## 其他协议实现参考

### waylay-qq-bridge（Micuks）

- **贡献**：纯 JS NTQQ 协议栈；作为 TCP 接收缓冲、重连 push 去重和持久化 `msgId ↔ sequence` 元数据索引的参考。评估结论促成 gooq 协议解压上限与传输加固，其消息元数据索引设计被适配为 `message.MetaStore`；详见仓库 `docs/waylay-qq-bridge-evaluation.md`。
- **许可**：Apache-2.0。

## 工具与生态

- **Go 标准库与工具链**：实现与测试仅依赖 Go 标准库（Linux native shim 使用 cgo）。
- **VitePress / Vue / Node.js**：构建 `website/` 文档站。
- **GitHub Actions / GitHub Pages / GitHub CLI**：CI、Pages 部署、Issues/Release 自动化。
- **FFmpeg / ffprobe / NTSilk 与 SnowLuma 媒体工作**：用于媒体编解码/转码接入与验收记录；相关组件遵循各自许可，不作为 Go 模块依赖打包。

## 协议研究与社区

- 感谢所有上游协议研究者、文档作者、测试 fixture 贡献者与 issue 报告者——公开的协议工作让纯协议 Go 实现与失败关闭的签名标准成为可能。
- 感谢 gooq 的贡献者与使用者：你们对安全边界、失败路径的审查，以及对“不把离线测试冒充 QQ 验收”的坚持，是这套标准可信的基础。

## 如何补充致谢

如果你认为某个项目或贡献者应被致谢，欢迎提交聚焦的 Pull Request 或 Issue，说明项目名称、贡献领域与许可/声明信息。不要在仓库中添加第三方二进制、会话文件或密钥。
