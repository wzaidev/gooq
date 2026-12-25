# 逐文件覆盖矩阵摘要

> 本文件由 `generate_file_coverage.py` 机械生成。`mapped` 不表示真实账号验收；`partial`/`missing` 必须继续修复或明确排除。当前不是最终完成签署。

总计 **583** 个源文件，键无重复。

| 来源 | mapped | partial | missing | excluded | 合计 |
|---|---:|---:|---:|---:|---:|
| acidify | 368 | 0 | 0 | 0 | 368 |
| snowluma-protocol | 181 | 0 | 0 | 4 | 185 |
| snowluma-proto-defs | 30 | 0 | 0 | 0 | 30 |
| **合计** | **579** | **0** | **0** | **4** | **583** |

## 当前明确未决范围

- 所有目标文件均已有映射与离线行为证据；4 个 helper-only 文件按源设计不注册为服务。
- 全量测试、Race、vet、PC/Android 构建与 gofmt 已通过。
- 真实 QQ 账号验收仍未执行，见 `live-acceptance.md`；Windows x64 合成 PCM/WAV 的 FFmpeg/NT SILK 真实编解码已完成，见 `ntsilk-acceptance.md`，不替代 QQ 验收。

逐文件路径、Go 映射、状态和证据见 `file-coverage.tsv`。
