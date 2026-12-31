# Go 库装配

## 顶层 facade

```go
import "github.com/wzaidev/gooq"

pc, err := gooq.NewPC(ctx, common.AppInfoLinux54395, session, pcSigner, gooq.PCOptions{})
androidBot, err := gooq.NewAndroidBot(ctx, android.AppInfoAndroidPhone, androidSession, androidSigner, gooq.AndroidOptions{})
```

顶层包重导出 `PCClient`、`AndroidBot`、选项与常用类型，同时保留子包供高级调用。

## 事件与生命周期

1. 在 `Start`/`Login` 前创建 `SubscribeEvents()`，每个订阅者有独立有界队列。
2. 按需注册 `OnEvent`；二维码事件包含展示所需的 URL/PNG，不要写入日志。
3. 退出语义：
   - `Offline`：执行 `PreOffline` 并发送 `StatusService.UnRegister`，是明确下线；
   - `Disconnect`：不运行 `PreOffline`、不发送 `UnRegister`，只停止本地后台任务并关闭连接，模拟网络中断；保存的会话凭据保留，下次 `Login` 会优先用已有 `A2` 执行 `Register` 恢复在线，失败时再用 `A1` 走 `EasyLogin` 续约，只有会话失效才回退二维码登录。
   - 强制离线后不得重放待定操作。
4. 续期默认关闭，显式启用后会 drain 活跃请求、拒绝新请求、失败停止而不自动循环。
5. 减少风控只能依赖正常会话行为、稳定设备信息和合规使用；`Disconnect`/会话恢复不能保证不被 QQ 风控。

## 消息元数据索引

桥接/适配层可以启用可选的持久化消息元数据索引（借鉴自 waylay-qq-bridge）：

```go
store, err := message.OpenMetaStore(message.MetaStoreOptions{
    FilePath: "msg-store.json",
    MaxEntries: 5000,
    Retain: 7 * 24 * time.Hour,
})
if err != nil { return err }
defer store.Close()

pc, err := gooq.NewPC(ctx, common.AppInfoLinux54395, session, signer, gooq.PCOptions{
    MessageMetaStore: store,
})
```

启用后，解析成功的 `MessageReceiveEvent` 会自动记录 `msgId ↔ (chatType, peer, msgSeq)` 及 `clientSeq/random/timestamp`；可用 `store.Get(msgId)`、`store.ResolveMsgIDBySeq(...)` 查询。存储是有界 LRU、可选过期清理、debounce 原子写盘（`0600`），调用方负责 `Flush`/`Close`。Android 的 `Options.MessageMetaStore` 同样支持。

## 错误策略

live 默认 `SigningFailClosed`。只有明确审核的离线兼容场景才能显式开启 `AllowUnsignedCompatibility`；它不是签名成功，也不应出现在生产 CLI 默认配置。
