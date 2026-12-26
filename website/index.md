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
      text: GOOQ Signer 标准 1.0
      link: /reference/signer-standard
features:
  - title: 一个标准，两件配套的事
    details: 新接口格式（精确 HTTP/JSON wire format）与新协议（生命周期、结果分类、重试与 worker 隔离）共同组成 GOOQ Signer 标准 1.0。
  - title: 失败关闭的签名
    details: 固定模块哈希、显式 profile、认证 loopback、隔离 worker、写后歧义绝不重放；pure/bare-loader 签名已移除。
  - title: 详细规范与致谢
    details: 完整接口格式、协议、部署指南与一致性向量；并单独致谢 Acidify、SnowLuma、NeoLuna、SignServer 等相关项目。
---