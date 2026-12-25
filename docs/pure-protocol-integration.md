# Pure 后端协议集成离线证据（2026-12-15）

## 范围与结论边界

仓库内测试使用 `httptest` 的临时 loopback HTTP 服务和内存 SSO sender；扩展复差使用隔离 VM 中的临时 native/pure loopback 进程及同一内存 sender。没有连接 QQ、QQ SSO 地址或生产签名端口，也没有把 `/health` 或 48 字节签名长度当作互通证明。

实际执行的链路是：

```text
service.Build 的完整 payload
  → NewBareLoaderAuthenticatedLegacySignProvider / NewBareLoaderLagrangeUrlSignProvider
  → signer.NewHandler + signer.OpenPureWithClock（真实 pure backend，响应带 bare-loader scope）
  → sign.DispatcherSigner
  → protocol/service.Dispatcher.Call
  → system.Encode
  → QQ TEA（D2Key）/ SSO protocol 12 与 13
  → 测试独立解密、长度前缀解析及 Protobuf 字段扫描
```

另一个用例直接调用真实的 `group.NewFetchGroupExtraInfoService`，所以验证不只覆盖一个伪造 signer 或固定签名返回器。`native` 仍是生产默认 backend；本次没有修改 backend 选择、失败策略、listener、QUA 或 QQ 网络默认。

2026-12-17 的 scope 加固不改变上述历史观测值：pure handler 新增 `X-Acidify-Bare-Loader-Only: true`，默认三种 HTTP provider 遇到该标记会拒绝。当前复现测试使用显式 `NewBareLoader...` 构造函数继续离线差分；这些 provider 要求标记、禁止 unsigned 降级并被 `client.NewPC` 拒绝。因此这里的 provider→dispatcher→SSO 证据仍只用于离线研究，不是可恢复 QQ Session 的通用接入方式。

这是 **L2 observed-state-controlled differential evidence**。仓库内 Go 测试的 native 对照值来自此前真实 native backend 的观测记录；测试重放观测 C，而不是预测 native 时间。下文另记录了本次在隔离 Linux VM 中重新执行的真实 native↔pure 四组全链路复差。它们都不证明 QQ 当前接受签名，也不替代真实账号验收。

## 一键复现

在 `acidify-go` 目录执行：

```powershell
go test ./common/sign -run 'TestPureHTTP|TestSecureInfoNilEmpty' -count=1 -v
go test ./wire -run TestClonePreservesNilAndPresentEmptyBytes -count=1 -v
go test -race ./common/sign ./protocol/system ./wire
go test ./...
go vet ./...
```

核心测试和辅助解码器分别位于：

- `common/sign/pure_protocol_integration_test.go`
- `common/sign/pure_protocol_test_helpers_test.go`
- `wire/wire_test.go` 的 `TestClonePreservesNilAndPresentEmptyBytes`

测试不需要 native module、CGO、外部 HTTP 服务、临时证据目录或任何账号凭据。native golden 已作为小型常量嵌入测试，来源如下。

## Native 观测 C golden

来源记录：`pure-backend-validation-20261215/pure-http-diff-run7-observed-20261215/records.json` 的 `observed-0`。此前验收记录给出的 differential report 和完整 record set SHA-256 分别为：

```text
31a81c2e644785579d34bf6f4d6af95bf0b89ed9537df9a7be3db771dfa49789
5e1489f6501ca9d93a5173cdb832a8d3ae0f10922c6d508bb067760d51932fad
```

本用例使用记录中的以下值：

| 项目 | 值 |
|---|---|
| command | `wtlogin.trans_emp` |
| 完整 service payload | `01020304` |
| observed C | `0004122f`（266799 µs） |
| 固定 entropy | `0b30557a9fc4e90e33587da2c7ec1136` |
| native sign | `c733b00975b8bb560953a7d2becafa6800ec3b129407ed75998fb833a269310697fc33994e8b02c0ff19cc63697486cf` |
| native token / extra | 均为空；原 differential 脚本强制检查为空 |
| QUA / version | `V1_LNX_NQ_3.2.35_54395_GW_B` / `3.2.35-54395` |

因此，native `SsoSecureInfo` 的完整 Protobuf value 不是只有签名，而是 **54 字节**：

```text
0a30
c733b00975b8bb560953a7d2becafa6800ec3b129407ed75998fb833a269310697fc33994e8b02c0ff19cc63697486cf
1200
1a00
```

去掉便于阅读的白空间后，测试逐字节比较的 golden 为：

```text
0a30c733b00975b8bb560953a7d2becafa6800ec3b129407ed75998fb833a269310697fc33994e8b02c0ff19cc63697486cf12001a00
```

其中 `0a30` 是 field 1 / 48 字节 sign，`1200` 和 `1a00` 分别是**必须存在但为空**的 field 2 token 和 field 3 extra。field 24 的 value 必须与上述全部字节一致；只比较 sign hex 会通过一个缺少 `12001a00` 的错误实现。

## 实际观测结果

### 0. 本次真实 native↔pure 全链路复差（4/4）

除仓库内 golden 测试外，本次还在授权的 Debian amd64 研究 VM 上重新运行了真实 native backend。隔离方式为新的 user/mount/network namespace；`namespace-loopback.log` 只有 `lo 127.0.0.1/8 ::1/128`，没有 QQ 或 LAN 路由。固定 entropy 只 bind-mount 到该私有 mount namespace 的 `/dev/urandom`，没有改变宿主机挂载或生产服务。

- native HTTP 仅监听 `127.0.0.1:18082`，pure HTTP 仅监听 `127.0.0.1:18083`；生产 8080 未使用。
- native 与 pure 都经过相同真实 provider、`DispatcherSigner`、固定 sequence=1 的 dispatcher、完整 service payload 和 D2Key TEA/SSO。
- 每组先执行 native 探针，从 native 签名解出 C，并验证该 C 的微秒桶位于 native 实际 HTTP 请求开始/结束窗口内，再用这个观测 C 设置 pure 的测试 time-file。
- authenticated-legacy 与 Lagrange V2 各执行 protocol 12、13，共四组。每组的 sign、field 24、整个 reserved、整个解密 SSO 明文均逐字节相同，C、entropy、flags、command field/class 也一致。
- 四组的 reserved 字段顺序均为 15/16/21/24/26，secureInfo 均为 1/2/3；native 和 pure 的 token/extra 都是显式空字段。
- `/health` 仅用于等待进程启动；PASS 判定完全不依赖 health 或 48 字节长度。

| provider / SSO | observed C | secureInfo SHA-256 | 解密 SSO SHA-256 |
|---|---|---|---|
| legacy / 12 | `0005d124` | `05b5af6d8a1e36244786dffc2483cf5a6f98cc9aa45a797ea98fb3e9c65546b6` | `9df5e2ff1073e79bf35b65d82f4a2e0afd329bc8af4356572f39be772e91fa7a` |
| legacy / 13 | `00069fec` | `cb11835d3b7e95c235d141608adb6b510fc4b3c71e88b60e8b0a45efab24070e` | `8e0185d52a7cee1f5b35811da944615e75b49105f7d73d2b24e3d9e65ef37e03` |
| Lagrange / 12 | `0007071f` | `9a16f437777992ce2c0518e508453d86d8be76c1cd3ce0e04b550e6c19e0b797` | `e8e74355247fbc750f7a9c9ec6e8301a77362a1e9b9f0823085768e8c8ec0bf3` |
| Lagrange / 13 | `00077b54` | `1faadf6581c4ea74b10602319463d422fd09582ff728296db4f10b41805cc461` | `ea543f30e7ce7578149e4b91998287134530a95439379248daa59307046e928f` |

证据目录：

```text
C:\Users\y68\AppData\Local\Temp\opencode\pure-protocol-native-20261215-r2\
  evidence\report.json
  evidence\records.json
  evidence\cleanup.json
  evidence\postcleanup.json（独立 SSH 再查无进程/监听）
  evidence\independent-recheck.json（独立 JSON 字节比较 4/4）
  evidence\namespace-loopback.log
  evidence\*-native.json / *-pure.json（逐组完整明文字节）
  observed_endpoint_probe_test.go
  run_observed_native_pure.py
  build_and_run.sh
  raw_twofish.py
```

VM 上的对应目录为 `/home/y68/pure-protocol-native-20261215-r2`。复现入口是 `build_and_run.sh`：它解包源码、仅向一次性源码副本注入 probe、构建 signer/probe，再在隔离 namespace 中执行 Python differential。该 harness 使用独立固定测试 token，不读取生产 signer token。

关键完整性值：

```text
source tar  57f6b266a8cc5ea3024697c139de1a17c1a2b18e19e30fb640f0df386bb307a7
signer      7bef274731814f147020b4c5366ae7ca2c62374283a918ce2bab1fe484f5bd89
probe       044115960a9e9c3cedd12a33df66fd45ff940bac8d43e3f59a820fbd1f573ea9
report      86775948b120f515c422eda6f5d368b8f6876199034a1acb77082384a697d730
records     0af991cd0e932ce5b8dc06f417de624be4e913a57f131f70de3b4cd29fabf313
```

`cleanup.json` 记录两个进程 returncode=0、均已 reap 且 `/proc` 不存在，18082/18083 均可重新 bind。该复差仍然是 observed-C L2 证据，不是 native 时间预测或 QQ 验收。

### 1. TEA / SSO / 字段号和顺序

`TestPureHTTPDispatcherNativeSecureInfoTEA` 对两种 provider 分别验证 protocol 12 和 13：

- D2Key TEA 能成功解密，外层长度、内层 head/body 长度均无尾随字节。
- command、sequence、完整 payload、UIN 与输入一致；protocol 12 的 D2、GUID、SubAppID、CurrentVersion 也与输入一致。
- `SsoReserved` 字段严格按以下顺序各出现一次：`15(trace) → 16(uid) → 21(msgType=32) → 24(secureInfo) → 26(ntCoreVersion=54395)`。
- field 24 内字段严格为 `1(sign) → 2(token) → 3(extra)`，field 2/3 都是 wire type 2 的显式零长度值。
- 两种 provider 解出的 field 24 都与 native 54 字节 golden 完全相同。

本次 verbose 运行得到的可重复摘要为：

| 项目 | SHA-256 |
|---|---|
| service payload | `9f64a747e1b97f131fabb6b447296c9b6f0201e79fb3c5356e6c77e89b6a806a` |
| field 24 secureInfo | `67fbf121976b9cca5d51f4f65ca5d741ea1a4c8dc7fac13356b51eb921ec3bfa` |
| SsoReserved（两种协议相同） | `f448c8ca0eab40f68221301d96023a3da00b9b75fa353d7818112aac1a8f8cad` |
| protocol 12 解密后 SSO | `ac39f2ed41346785482b2cd4f17a130e006378c351d87e1a488ca9e8eea3f6b7` |
| protocol 13 解密后 SSO | `76ec9ab8fab174f899d2845fea34219f868d35cc2c414d7997f4c38db932506c` |

TEA 加密 padding 使用随机数，因此证据比较的是**解密后**字节及摘要，不把整帧密文固定为 golden。

### 2. 真实 OIDB service payload

`TestPureHTTPRealOIDBServicePayload` 使用真实 `FetchGroupExtraInfo`：

- command 为 `OidbSvcTrpcTcp.0x88d_0`，固定 sequence 为 73。
- 解码并检查 OIDB envelope 的 command/subcommand、内部 `groupUin=98765`。
- HTTP signer 收到的 body 与 `service.Build` 的完整 payload 逐字节一致，也与 TEA 解密后的 SSO body 一致。
- 两种 provider 都签名完整 OIDB payload；日志记录每次实际长度，随机 internal `random` 字段仍由真实 service 构造，长度不作为固定 golden。
- Lagrange 请求额外逐字检查 UIN、GUID 和 QUA。

### 3. 94 命令白名单

`TestPureHTTPLinux94CommandWhitelist` 对每种 provider 独立执行：

- Linux map 大小必须为 94；排序后的 94 条命令全部实际经过 loopback pure HTTP、dispatcher 和 TEA/SSO 编码。
- 94 条均有非空 sign、显式空 token/extra，HTTP 数正好为 94。
- `local.synthetic`、大小写反例 `WTLOGIN.LOGIN`、近似命令 `OidbSvcTrpcTcp.0x88d_00` 均不产生 HTTP 请求，按明确 unsigned-by-policy 发送，且 reserved 不含 field 24。
- 每种 provider 总计 97 个本地 SSO 请求：94 个签名，3 个白名单外反例。

### 4. 重试、取消、版本和错误关闭

- `TestPureHTTPRetryUsesFreshSequence`：第一次 signer HTTP 返回 503 时 SSO 数为 0；显式 `retry.Do` 第二次成功。两次签名的 sequence 为 700、701，最终 SSO 使用 701，payload 不变，最终 SSO 数为 1。dispatcher/provider 没有暗中重用旧 sequence 或做无签名回退。
- `TestPureHTTPCancellationStopsRetryAndSend`：签名 HTTP 在后端前阻塞，取消后返回 `context.Canceled`；两种 provider 都是 attempts=1、HTTP=1、SSO=0，没有进入下一次重试。
- `TestPureHTTPVersionAndQUAFailClosed`：legacy 响应版本不匹配返回 `ErrVersionMismatch`；Lagrange 使用 39038 QUA 请求 54395 pure 服务时被 HTTP 400 拒绝。两者 SSO 数都为 0。
- 默认 `SigningFailClosed` 未改，测试没有启用 `AllowUnsignedCompatibility`。

## 反例与修正

### 反例 A：直接组合 native 空值会漏掉 field 2/3

旧实现中：

```go
wire.Marshal(system.SecureInfo, system.Secure(nativeSign, nil, nil))
```

只得到：

```text
0a30<48-byte-native-sign>
```

而真实 native HTTP 形状要求尾部还有 `12001a00`。`system.Secure` 现在把 nil 规范化为非 nil 空字节，保持源 Kotlin Schema 的三个 non-null ByteArray 语义；空 sign 仍由 dispatcher 拒绝。`TestSecureInfoNilEmptyFieldsMatchNativeHTTPShape` 固定该反例。

### 反例 B：克隆不能把显式空值变成 absent

旧 `wire.Clone` 的 `[]byte` 分支把 `[]byte{}` 复制为 nil。对 `ON("token", 2)` 而言，克隆前编码为 `1200`，克隆后却变成空消息。`TestClonePreservesNilAndPresentEmptyBytes` 固定该反例，同时检查 nil 仍为 nil、非空数据仍深拷贝。`wire.Clone` 现在保留 nil 与 present-empty 的区别。

这两个修正只恢复已有 Schema 的字段存在性，不改变 pure/native 选择、签名算法、白名单、失败策略或任何生产网络默认。

## 最终回归状态

本次最终工作区实际执行并通过：

- `go test ./...`
- `go test -race ./...`
- `go vet ./...`
- 新增及相关文件的 `gofmt` 检查
- 上述 Linux VM 的 `go test ./common/sign ./protocol/system ./wire`、CGO signer/probe 构建和 4/4 全链路复差

## 验证边界

通过上述测试只能证明：在固定观测状态下，pure 与 native（历史 golden 及本次四组实际全链路复差）的完整 secureInfo、reserved 和解密 SSO 字节一致，并且 acidify-go 的真实 HTTP provider、dispatcher、OIDB service、TEA/SSO 编码及错误路径在 loopback 下按断言工作。它仍然**不是 QQ 互通或上线验收证据**；`signature_validity=NOT_VERIFIED_WITH_QQ` 的结论不变。
