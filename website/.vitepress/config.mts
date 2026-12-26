import { defineConfig } from 'vitepress'

export default defineConfig({
  lang: 'zh-CN',
  title: 'gooq',
  description: '纯协议、PC 与 Android 统一的 Go QQ 客户端库',
  base: '/gooq/',
  cleanUrls: true,
  lastUpdated: true,
  themeConfig: {
    nav: [
      { text: '指南', link: '/guide/getting-started' },
      { text: '库 API', link: '/guide/library' },
      { text: '签名标准', items: [
        { text: '标准 1.0 总览', link: '/reference/signer-standard' },
        { text: '接口格式 1.0', link: '/reference/signer-interface' },
        { text: '协议 1.0', link: '/reference/signer-protocol' },
        { text: '致谢', link: '/reference/acknowledgements' }
      ] },
      { text: '命令', link: '/reference/commands' }
    ],
    sidebar: {
      '/guide/': [
        { text: '开始', items: [
          { text: '快速开始', link: '/guide/getting-started' },
          { text: '统一架构', link: '/guide/architecture' },
          { text: 'PC 与 Android', link: '/guide/android-pc' }
        ]},
        { text: '进阶', items: [
          { text: 'Go 库装配', link: '/guide/library' },
          { text: '签名与安全', link: '/guide/signing' }
        ]}
      ],
      '/reference/': [
        { text: 'GOOQ Signer 标准 1.0', items: [
          { text: '标准总览', link: '/reference/signer-standard' },
          { text: '接口格式 1.0', link: '/reference/signer-interface' },
          { text: '协议 1.0', link: '/reference/signer-protocol' }
        ]},
        { text: '参考与致谢', items: [
          { text: '命令行', link: '/reference/commands' },
          { text: '致谢相关项目', link: '/reference/acknowledgements' }
        ]}
      ]
    },
    socialLinks: [{ icon: 'github', link: 'https://github.com/wzaidev/gooq' }],
    footer: {
      message: 'AGPL-3.0-only · 离线测试不等于 QQ 服务端验收',
      copyright: 'Copyright © 2026 gooq contributors'
    },
    search: { provider: 'local' }
  }
})
