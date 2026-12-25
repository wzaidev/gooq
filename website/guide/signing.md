# 签名与安全

## 推荐部署

- 只监听 `127.0.0.1`，使用独立系统账号。
- 官方 `wrapper.node` 与依赖放入只读目录，并在 `dlopen` 前逐文件 SHA-256 校验。
- 使用 `cmd/gooq-signer --worker-isolation`：父进程负责 HTTP/token/限流；子进程只加载模块并通过专用 IPC 管道响应。
- worker 的 stdout/stderr 不进入 IPC；队列有界，超限返回 `SIGNER_BUSY`。
- worker 崩溃、OOM、超时、断开后的已发送请求是歧义结果，禁止自动重放；下一次全新请求才可启动新 generation。

## 支持的 pinned native profiles

| 版本 | 入口 | wrapper.node SHA-256 |
|---|---|---|
| `3.2.19-39038` | `0x5ADE220` | `129a5f92575a3ca86e00e03359df48abb40357234f67813bf5cfb1113022068b` |
| `3.2.35-54395` | `0x6856284` | `dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328` |
| `3.2.36-55123` | `0x69225AC` | `9587c669adbfc5e785bdc4c5eed063ff4c19833dad2558afac88410f84d3a973` |

默认 profile 不会静默切换。`pure` 是仅离线研究后端，真实 Session 会被 `gooq` 组合边界拒绝。

## 禁止事项

- 不注入、不 Hook、不读取 QQ 进程内存。
- 不造假签名、假登录、假 URL/MsgInfo 或未经验证的线上接受。
- 不把 `/health` 或 48 字节签名长度当作 QQ 验收。
- 不把秘密、session 或 token 写日志、提交 Git 或放入 URL。
