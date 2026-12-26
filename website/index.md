---
layout: home
hero:
  name: gooq
  text: 统一的 Go QQ 协议库
  tagline: PC 与 Android 同仓库、同模块、同签名标准；纯网络协议，不注入 QQ 进程
  actions:
    - theme: brand
      text: 快速开始
      link: /guide/getting-started
    - theme: alt
      text: 签名接口与协议标准
      link: /reference/signer-interface
features:
  - title: PC + Android 不拆分
    details: 协议差异保留在适配层，两个平台共享公共模型、加密、签名与发布。
  - title: 失败关闭的签名
    details: 固定模块哈希、显式 profile、认证 loopback、隔离 worker、写后歧义绝不重放。
  - title: 成熟工程配置
    details: Go 测试与 Race CI、VitePress Pages、版本记录、贡献与安全策略。
---