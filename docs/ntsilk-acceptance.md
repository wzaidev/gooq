# NT SILK 本地真实转码验收

日期：2026-12-16。范围仅限 Windows x64 本机、合成 PCM/WAV 和最长 2.5 秒的极短音频。没有连接 QQ、创建登录 Session、调用上传管线或生成/伪造 MsgInfo。

## 固定工具与校验值

工具只解压/下载到用户临时目录，并通过 `ACIDIFY_TEST_*` 环境变量显式注入测试；未修改 PATH 中的生产配置，未把二进制加入仓库，也未修改生产 codec/muxer 默认值。

| 工具 | 固定来源/版本 | SHA-256 |
|---|---|---|
| NTSilk Userland ffmpeg | `ntsilk-win32-x64.exe` v1.0.3，FFmpeg `git-2024-08-24-40dda881d6`；补丁源 `ntsilk/ntsilk@5ba46c72acd13699a93f7561f3c172ba6e18f096`，二进制仓 `ntsilk-userland/binaries@e413aef9c78c0a4be6443411fbb3e08ce17afa92` | 文件 `1abf94cb61cc8669814281e16e772867e6f0294c46826b0477df2ad84f0b3848` |
| ffprobe | `@ffprobe-installer/win32-x64@5.1.0`，Gyan `2023-02-13-git-2296078397-essentials_build` | tgz `97992b5e3b651c7df625831fd369eecc5ec0e9532ac98921138b1c4fbc8de96e`；`ffprobe.exe` `f28c4751e7367205267025aaf0fcfc921e34d9b7edaa46bd9c8abaf367fc9051` |
| SnowLuma 原生 addon（独立对照） | 工作区 `SnowLuma@f2ea3354f8bbe8672cbb4ae6a2b4e1fbeff44faf` 的 `ffmpegAddon.win32.x64.node` | `80a4dfbb170f093f4a64fe241b8583fb630c58219100cad7a3cad798f71864db` |

NTSilk 下载页：`https://ntsilk.ilharper.com/guide/direct`。ffprobe 包：`https://registry.npmjs.org/@ffprobe-installer/win32-x64/-/win32-x64-5.1.0.tgz`。以上 hash 是本次实际执行文件的 SHA-256，不是把 Git blob SHA-1 当作文件 hash。

## 实际发现与小修复

修复前，真实测试同时复现了两个问题：

1. 有效 NT SILK 能被 NTSilk ffmpeg 解码，但容器信息显示 `Duration: N/A`；普通 ffprobe 返回 `Invalid data found when processing input`。旧 `GetDuration` 因只读取 `format=duration` 而拒绝有效 SILK。
2. 截断 SILK 会打印 `Error decoding frame` / `Invalid argument`，但 ffmpeg 默认仍可能以 0 退出并留下部分 WAV。旧包装层会把该部分输出误报为成功。

`protocol/media/snowluma/ffmpeg_addon.go` 的针对性修复：

- ffprobe 失败或返回 `N/A` 时，使用 ffmpeg 完整解码到 null muxer，从 `out_time_us` 和 `progress=end` 计算真实时长；不按压缩大小猜测。ffprobe 的其他无效输出仍直接报错。
- 解码计时、NT SILK 编码和音频解码均加 `-xerror`，使解码错误成为可见失败，而不是接受部分输出。
- 计时 progress 文件使用唯一临时文件，并在成功、失败和取消路径清理；ffprobe/ffmpeg 双方错误均保留。
- 默认 `ntsilk` / `silk` 名称未改。本次 Userland 构建注册的是 `ntsilk_s16le`，只通过已有 `NTSilkCodec` / `NTSilkMuxer` 显式覆盖用于测试。

## 实测证据

手工对照使用确定性的 1.25 秒、16 kHz、双声道、16-bit PCM 正弦波 WAV：

| 项目 | 实测结果 |
|---|---|
| 源 WAV | 80,044 bytes；ffprobe：`pcm_s16le`、16,000 Hz、2 channels、1.250000 s |
| NT SILK | 2,870 bytes；以 `02 23 21 53 49 4c 4b 5f 56 33`（`0x02 + #!SILK_V3`）开头 |
| 解码 WAV | 60,558 bytes；ffprobe：`pcm_s16le`、24,000 Hz、1 channel、1.260000 s |
| 源 WAV SHA-256 | `c07c1e6c98c9eced54aab4ce3c50dc2b239dde2b52889f07167aa54c1bf9e6e7` |
| NT SILK SHA-256 | `2d488b2d709646f3075c6792d6b1ea8fdc2f42f159b7b5670db855aaa22a8550` |
| 解码 WAV SHA-256 | `3ba3c7ca13e6109a314a0edfbcf08904f9f8653fa745c08024621a65eca32872` |

Go 真实进程测试进一步覆盖：

- `EncodeSilk` 实际编码、真实 SILK 的解码时长、already-SILK 无复制复用及 `Cleanup`。
- `DecodeAudioToFmt` / `ConvertAudioBytes` 的 SILK→WAV 实际转码、Base64 解码后 RIFF/WAVE 检查和暂存文件清理。
- `PTTService.PrepareFile` 的真实 SILK bytes、实测秒数、voice format 和临时文件清理；没有执行上传或 MsgInfo 组装。
- 同一批真实 SILK bytes 经 `common/media.ScanMetadata`，其 size、MD5、SHA1 与 SnowLuma PTT 哈希一致。
- 零字节输入、截断 SILK、未知 encoder、预先取消以及真实 ffmpeg `-re` 运行中取消；失败结果不返回成功，暂存目录无残留。
- SnowLuma 原生 addon 的既有 `test:native`：15 个测试通过，包括 0.02/1/2.5 秒时长、standard/NT/extensionless SILK、截断输入、MP3 转码和 QQ AI 容器变体。

## 复跑命令

在 `acidify-go` 目录设置本次固定工具的绝对路径后运行：

```powershell
$env:ACIDIFY_TEST_FFMPEG = "$env:LOCALAPPDATA\Temp\opencode\ntsilk-acceptance\ntsilk-v1.0.3-win32-x64.exe"
$env:ACIDIFY_TEST_FFPROBE = "$env:LOCALAPPDATA\Temp\opencode\ffprobe-5.1.0\package\ffprobe.exe"
$env:ACIDIFY_TEST_NTSILK_CODEC = 'ntsilk_s16le'
$env:ACIDIFY_TEST_NTSILK_MUXER = 'ntsilk_s16le'
go test -count=1 -run 'Real' -v ./protocol/media/snowluma

go test -count=1 ./protocol/media/snowluma ./common/media ./message
go test ./...
go vet ./...
```

未设置前两个工具路径时，真实媒体测试明确 skip，普通 `go test ./...` 不依赖外部二进制，也不会把 skip 当作真实转码证据。

SnowLuma 对照测试在其仓库根目录运行：

```powershell
pnpm --filter @snowluma/protocol test:native
```

## 限制

- 仅验证 Windows x64、WAV/PCM 和上述固定工具。未验证 Linux/macOS、其他输出编码、长音频、真实 QQ 语音或接收端播放。
- 本次使用普通 ffprobe 加 NTSilk ffmpeg 的解码计时回退；没有取得独立的 NTSilk ffprobe 二进制。原始 SILK 时长需要完整解码，长文件的成本由既有每进程 timeout/context 约束。
- 没有取得注册默认 `ntsilk` / `silk` 名称的 CLI 构建，因此真实测试使用 `ntsilk_s16le` 显式覆盖；不能据此宣称所有自定义 FFmpeg 构建或默认名称均已验收。
- 本地转码、时长、采样率、通道和哈希证据不证明 QQ 服务端接受、上传成功、MsgInfo 有效或接收端可播放；这些仍需独立授权的真实账号验收。
