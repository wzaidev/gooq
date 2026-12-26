# PC 与 Android

gooq 是一个 Go module，不在仓库层面拆分 PC 和 Android。

| 方面 | PC | Android |
|---|---|---|
| 客户端 | `client.PCClient` / `gooq.NewPC` | `client/androidlogin.AndroidBot` / `gooq.NewAndroidBot` |
| 会话 | `common.SessionStore`，A2/D2/D2Key | `common/android.SessionStore`，含 device/password 等字段 |
| 登录 | 扫码/已有会话/ticket，续期协调 | 已有 A2 → 密码登录，验证码/短信回调 |
| 签名 | PC QUA + GOOQ v1 / 旧版兼容 adapter | Android provider / URL provider |
| CLI | `cmd/gooq` | `cmd/gooq-android` |

差异由适配包和明确配置保留；两者共享错误语义、签名标准、安全文档与发布版本。Android 密码和 Session 属于敏感数据，必须保护文件权限且不得提交。

不要将二维码 PNG、密码、A1/A2/D2、token 或私聊内容发到 issue。
