# Native signer deployment and synthetic contract record

Date: 2026-12-11.

This record covers the real Linux native module, the Go HTTP service, and both Go signing clients. It is **not** the real-account QQ acceptance described in `live-acceptance.md`. No QQ login, QQ packet, account credential, message, media upload, or Web API request was used for this record.

## Verified source artifacts

The selected package was the RPM asset `QQ-3.2.35-54395-amd64.rpm`, not the differently hashed DEB asset. The download mirror was only a transport; the following independent package and member checks had to match before deployment:

| Artifact | Size | SHA-256 / SHA-512 |
| --- | ---: | --- |
| RPM | 189,962,568 bytes | SHA-256 `dfd8d3dd6b699e5f1ad6855e4f3e5a6a76683d4cfeaf0052f5514c26e6aa5077` |
| RPM | same file | SHA-512 `eee9a1b85f4fefbf32afac2a8cdf583d6a62c3e441ae70bb7d4879913fb810fa8abed1a92836009104eb3c0fd6d827bc2da927f62efd8a0d0c190ca51bc5d45c` |
| `wrapper.node` | 152,431,496 bytes | SHA-256 `dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328` |
| `libbugly.so` | 1,377,128 bytes | SHA-256 `b4c78ae60326e7c68b9f026d5c43a8db1ad19ab4069a11a3468a498b9ee8599d` |
| `libcrbase.so` | 2,543,712 bytes | SHA-256 `5c4ef5b297291301eb40c4ae48d31083830132b146bac3c21a68e080ec71fc8e` |

Only files beside one another under `opt/QQ/resources/app/` were used. The package's `package.json` declared `version=3.2.35-54395`, `buildVersion=54395`, `platform=linux`, `eleArch=x64`, and `appid.linux=537391511`. The manifest pinned entry offset `0x6856284`.

Release asset URL:

```text
https://github.com/soloxiaoye2022/QQ-Linux/releases/download/3.2.35-54395/QQ-3.2.35-54395-amd64.rpm
```

## Build and runtime environment

The target was a LAN-only test VM at `172.22.35.199`, running Debian 13 on x86-64. It had no pre-existing Acidify user, service, module directory, or listener on port 8080. The unrelated existing port 80 service was not changed.

- Go `1.27.5` linux-amd64 was downloaded from `go.dev`; its archive matched SHA-256 `174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91` from the official release metadata.
- GCC was Debian `14.2.0-19`. Debian 13's `libgnutls30t64` and `libvips42t64` package names were used. APT repository signatures and package hashes remained enabled.
- `CGO_ENABLED=0 go test -p 2 ./...` passed on the VM before native loading.
- `CGO_ENABLED=1 go test -p 2 ./signer ./cmd/acidify-signer` passed.
- `CGO_ENABLED=1 go build -trimpath -o acidify-signer ./cmd/acidify-signer` succeeded. The tested binary SHA-256 was `c8fcb0114ca0ed2d4e7aa1a5890b5235d326da8423859776dc42f3f3b4f8052c`.
- `nm -D` reported `T qq_magic_napi_register`, confirming that `--export-dynamic` retained the symbol required by the module.
- `ldd wrapper.node` resolved `libbugly.so` and `libcrbase.so` from the verified module directory and reported no missing dependency.

Node.js and Bun were not used to build or run this signer.

## Installed service

The originally deployed unit had SHA-256 `115bbdd3457856c02b9676ba12c88d1fc8b39fce242e12420ba4199f8fa78ab9`. The checked-in `acidify-signer.service` now contains the later 2026-12-16 hardening (SHA-256 `3e7c46c33123406e8b7e6e4ba0d4bc9577c46a188538f5f0ab84c614b3ec37dc`) and therefore no longer matches that historical installed unit; the hardened file was syntax-verified but not installed or used to restart the service. The temporary smoke listener was stopped after the installed service passed the same checks. Deployment staging files were then removed, the service was restarted, and both Windows providers passed the native sample again through the tunnel.

| Property | Deployed value |
| --- | --- |
| Unit | `/etc/systemd/system/acidify-signer.service` |
| Runtime user | dedicated system user/group `acidify-signer`, nologin shell |
| Binary | `/opt/acidify-signer/acidify-signer`, root:root `0755` |
| Module and manifest | `/opt/acidify-signer/module/`, root:root `0644` files |
| Token | `/etc/acidify-signer.token`, acidify-signer:acidify-signer `0400` |
| Writable home | `/var/lib/acidify-signer`, acidify-signer:acidify-signer `0700` |
| Listener | `127.0.0.1:8080` only |
| systemd state | enabled, active/running; readiness event present in the journal |

The unit enables `NoNewPrivileges`, private `/tmp` and devices, a read-only system filesystem except the dedicated writable home, empty capability sets, a limited address-family set (`AF_UNIX`/`AF_INET`/`AF_INET6`), and process/task/memory limits. The listener itself remains explicitly loopback-only, and the unit does not expose the bearer token.

For host-side client verification, OpenSSH forwarded `127.0.0.1:18081` on Windows to `127.0.0.1:8080` on the VM. The service did not listen on the LAN interface.

## Actual native contract results

The synthetic input was `command=wtlogin.trans_emp`, `seq=1`, and body `01020304`. These bytes were sent only to the local signer, never to QQ. The checks used the real `AuthenticatedLegacySignProvider` and `LagrangeUrlSignProvider`, not a stub backend.

All three deployment shapes passed:

1. temporary VM process on `127.0.0.1:18080`;
2. installed and sandboxed VM service on `127.0.0.1:8080`;
3. Windows Go providers through the SSH loopback tunnel.

For each shape, authenticated `/health` reported `ready=true`, version `3.2.35-54395`, the pinned module hash, and `signature_validity=NOT_VERIFIED_WITH_QQ`. The final probe also verified that unauthenticated `/health` returned HTTP 401.

Both clients returned the required sample shape in every tested shape:

| Client | Signature | Token | Extra |
| --- | ---: | ---: | ---: |
| authenticated legacy | 48 bytes | 0 bytes | 0 bytes |
| Lagrange V2 | 48 bytes | 0 bytes | 0 bytes |

Sanitized final probe result:

```json
{"result":"NATIVE_SIGNER_CONTRACT_PASSED","protocol_version":"3.2.35-54395","module_sha256":"dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328","command":"wtlogin.trans_emp","seq":1,"legacy":{"signature_bytes":48,"token_bytes":0,"extra_bytes":0},"lagrange_v2":{"signature_bytes":48,"token_bytes":0,"extra_bytes":0},"qq_login":"NOT_STARTED","signature_validity":"NOT_VERIFIED_WITH_QQ"}
```

No password, bearer token, private key, signature value, session ticket, UIN, or raw protocol payload is included in this record.

## Repository checks after deployment

- `go test ./...`: passed on Windows.
- `go test -race ./...`: passed on Windows with cgo and MinGW GCC.
- `go vet ./...`: passed on Windows.
- `go build ./cmd/...`: passed on Windows.
- `gofmt -l .`: no files reported.

## Remaining acceptance boundary

`qq_login` remains `NOT_STARTED`; native initialization, health, and a synthetic 48-byte return do not prove that QQ accepts any signature. Real QQ resumed-session login, messages, media, Web behavior, renewal, challenge handling, and recipient-side delivery evidence still require the separately authorized test account and procedures in `live-acceptance.md`. A failure in that later stage must not enable unsigned fallback. Actual NT SILK ffmpeg/ffprobe conversion also remains untested on this VM.

## Initial opt-in pure backend review (2026-12-15; historical scope)

The opt-in `pure` backend was added without changing the default `native` backend. It is limited to `3.2.35-54395` with the current bare-loader profile, empty context, and empty token/extra. DeviceToken/O3, other versions, other loaders, and other environment profiles are explicitly unsupported. `module_sha256` remains algorithm-profile metadata and does not claim that the module was loaded or verified.

Implementation and review gates passed:

- `signer.OpenPure` uses standard-library-only Go, reads exactly 16 bytes once from `crypto/rand.Reader` by default, and calls `time.Now()` once per valid signing request. Full operations are serialized and no expected-output table, JSON interpreter, native module, CGO, or temporary-directory dependency is used.
- `-backend pure` requires `--version 3.2.35-54395` and rejects all other profiles. Native keeps its existing directory/version logic. Invalid backends and native-only fixture flags fail closed before readiness.
- Test-only `--entropy-file` and `--time-file` options support observed-state differential testing without hooks or syscall interception. Production defaults remain `crypto/rand.Reader` and `time.Now()`.
- `go test ./...`, `go test -race ./...`, `go vet ./...`, `go build ./cmd/...`, `CGO_ENABLED=0 go test ./...`, and `gofmt -l .` all passed. Linux amd64 `CGO_ENABLED=0` build also passed.

The actual production HTTP backend was then built for Linux amd64 and started on temporary loopback port `18083`, alongside the real native module on `18082`. Both processes used the same fixed entropy, token file, command order, and observed C values. All **15/15** records had identical 48-byte signatures, C, entropy, flags, command field, and class/counter state. The sequence covered ordinary commands, Oidb/local, reverse counted-login order and repeats, and `Login/login/LoGiN/LOGIN` comm controls; final class was 5. Both processes were reaped and both ports were released. Production port 8080 and QQ were not contacted.

Evidence:

- Linux pure binary: `ed073774c8f33c1e79727c5e0dbf545b2a245c839636d0e030424316141aa572`.
- Differential report: `31a81c2e644785579d34bf6f4d6af95bf0b89ed9537df9a7be3db771dfa49789`.
- Full record set: `5e1489f6501ca9d93a5173cdb832a8d3ae0f10922c6d508bb067760d51932fad`.
- Research evidence root: `C:\Users\y68\AppData\Local\Temp\opencode\pure-backend-validation-20261215\pure-http-diff-run7-observed-20261215` and `pure-backend-validation-20261215` for prior 47/47 and fresh 15/15 algorithm-package replays.

This is **L2 observed-state-controlled differential evidence**, not request-independent prediction, strict constant-time, secure erasure, or QQ acceptance. The default production backend remains native, and this opt-in path is not an automatic fallback or a production rollout approval.

The follow-up real-provider/service/dispatcher/TEA integration matrix, native `SsoSecureInfo` byte comparison, 94-command checks, retry/cancellation evidence, and nil-versus-empty counterexamples are reproducible in [pure-protocol-integration.md](pure-protocol-integration.md). No QQ connection or production-default change is used by that matrix.

## Adversarial follow-up and current status (2026-12-16)

**Current status: `EXPERIMENTAL_SCOPED_NOT_ROLLOUT_APPROVED`.** The earlier `PASS_SCOPED_L2` wording was too easy to read as a deployment endorsement. The default backend remains native, no running service was replaced, and QQ acceptance remains `NOT_STARTED`/`NOT_VERIFIED_WITH_QQ`.

### New non-circular and default-state evidence

- A new overlapping real-time HTTP experiment fixed only entropy, never supplied a time file, materialized its full delay/command/body plan before startup, and decoded C only after both responses. R1 retained 3,204 attempts with no collision. R2 retained 16,020 attempts with eight natural same-C records; all eight had identical complete 48-byte signatures and zero same-C divergence. The eight actual request intervals overlap and cover counted login, Oidb, and comm case controls. This is **L3 natural-synchronized evidence for those records only**, not arbitrary-time prediction or general L3. R2 report SHA-256 `47c5bf6748590c69f2bddd5897ed110a9957fd11715c9d069eae9c7a9431ce3a`; records `f1ed87aa687b1d760c632624939cf2db36a2c1be4aa71f08cc0000516727d61c`; independent audit `e084f44dd015796f4a0b8ce677947074b643de5b58ee2e30916db490db74a125`.
- Three fresh-process rounds exercised native and pure with their real entropy and clocks: 72/72 signatures passed independent decrypt/re-encrypt/CRC/layout/class/flags/C-window checks. All six process entropy values were distinct and stable within each process. This was structural validation, not native/pure equality or QQ acceptance. Evidence root `pure-default-state-validation-20261216`; archive SHA-256 `f07359927a0b2bf854de59cf02c3424780a5593f690c8799bf96f97e90b2cf30`.
- A longer real-default batch completed 70,000 valid requests plus 12 expected rejections per backend. All 70,000 native/pure pairs had identical class/flags/command-field/reserved, both reached and retained saturated class 65,535, and an independent second pass rechecked all 140,000 signatures. Non-test runtime build inputs match the active-health baseline before fixture-clock-readiness and sticky-environment fixes; the long run had no environment transitions and its default signing path is unchanged by those later fixes, while documentation/test-only drift is separately recorded. Main evidence archive SHA-256 `5215fb209a65a09de6b384c5fd5a2af2298b6e045b08820213586c7903e64937`; independent recheck `accb23fc03dff0e706be60552a5e30d43582d30174f7da509ded0d08e85677d9`; an additional local third-pass recheck also passed with SHA-256 `6f826f8cf7442f02e56da325b8b0b96b6277ec54248d8518f6826d8b9ffeaceb`. This is structural/state evidence, not signature equality or QQ acceptance.
- The final production Go package and independent C++17 implementation matched byte-for-byte over every C in `0..999999` (1,000,000 records) and every class in `0..65535` (65,536 records), with fixed body/entropy/profile. A historical native anchor matched and a deliberate byte-flip was rejected. These are L0 cross-implementation state-domain sweeps, not one million native samples. Final report `pure-exhaustive-20261215/report.json`, SHA-256 `93b9a1419683f62ada0751177de76ef31e72746aac3c2678f5453fc14d13d4fd`.
- Linux GCC 14 ASan+UBSan ran 6,679 KAT/checks and both exhaustive streams successfully. Separate ASan-only and UBSan-only deliberate-error controls produced the required diagnostics. Report SHA-256 `2fa22f4ba86e9efd5b36a2f08246b60f4d73518c15076f394a732d4a8842ca1e`; evidence archive `0580a58892539c54f3cb1f788d9a7a06fd3b23379181cc33f1abdfca67982150`.

### Confirmed counterexamples and fixes

Five native R7 environment cases were replayed through the current pure package. A baseline matched exactly, while comm=qq, caller=wrapper.node, maps modifiers, hexadecimal hostname, and container reserved cases all diverged in the predicted fields and full signature. This proves that the compact formula is not environment-general. Report `pure-exhaustive-20261215/environment-counterexamples.json`, SHA-256 `57bfd37ba9ed046015a74ea859639013411a33e791bbdb26ddd547ea279e6ed1`.

R7-followup then added two missed detections and three over-rejections: hostname restoration and frida unload exposed native sticky state, while late hostname/frida introduction and `friday.so` exposed the old guard's false positives. Nineteen native processes/55 signatures and 57/57 replay checks are preserved in `r7-followup-environment-20261216`; archive SHA-256 `1ae8114fb8879f29b6b5d028e72d50ecc44767b1b97e1b9a6cc4758de70ad81a`. Lifetime latching closes the two restoration/unload misses, and the exact `frida-agent` needle closes the `friday.so` false positive. Late introduction remains a deliberate fail-closed availability loss rather than native-equivalent behavior, because future worker consumption is unknown; this is not proof that all asynchronous environments are closed.

The implementation was changed without altering the recovered algorithm bytes:

- Default `OpenPure` now has native-like one-initialization-attempt process scope rather than independent per-object entropy/counter lifecycles. Fixture constructors explicitly represent independent virtual research processes.
- Default pure is Linux-guarded and fails before readiness and before the clock/class transition for the tested comm/caller/maps/hostname/container contradictions. The live baseline passed, all five negative cases failed before readiness, and the normal binary exposed no fixture flags. Passing this conservative guard is not a proof of every native environment branch. Guarded binary SHA-256 `500d7a78258ef9e7a5eba2d097bad6073065c7a0c33ae56add016e5994a0d174`; evidence archive `6db58a6fc469d3fada74ea0a490c8e5f2211444a7342c2bb58b894f46d5449ef`.
- Pure now bounds active/queued work at 32, supports cancellation while waiting, and rechecks cancellation after gate acquisition before clock/class effects. The previous canceled-request-then-successful-sign behavior is covered by regression tests. Native remains non-interruptible and uses its original `Sign` path.
- Pure `/health` performs a two-second bounded gate/environment/internal readiness check and returns 503 with `ready=false` when unavailable, without signing or advancing class. After R7-followup exposed sticky native environment state, every pure environment failure is latched until a fresh process. In the final live UTS test, the hexadecimal hostname produced health 503 and signing HTTP 400; restoring the visible hostname still left health 503 and signing rejected; only a fresh process returned 200 with class 1 and new entropy. Final binary SHA-256 `feb9d1cc622697d5dac15474e232dc90218c1e530c47205b9e6490ad57e011ac`; report SHA-256 `f9aad41577d79c5e7d8fbcbe3363fc16609e840c7e64e5b3a164b69fb0ca8ee4`. The maps needle was narrowed to `frida-agent`, fixing the `friday.so` false positive. Native health behavior is unchanged. A separate side-effect-free fixture readiness callback also makes a deleted/corrupt time-file produce 503 and a valid file restore 200 without consuming the signing-time sequence.
- Fault review added HTTP and pure fuzzing (144,675 and 122,164 executions), 100 iterations of the 32-slot cancellation/replacement test, output/return-body isolation, and fixture shutdown stress. Pure synthetic post-transition failures return no signature and do not roll back class; native mid-computation counter atomicity remains UNKNOWN. `Backend.Sign` now explicitly requires callers to keep body bytes unchanged until return. An entrance clone was not used to disguise unsynchronized concurrent writes or silently change queue semantics.
- **Client secret remediation candidate, still under adversarial review:** selected Store backing arrays are overwritten, parameters/events use private snapshots, Ticket Manager.Clear prevents stale in-flight PSKey recache, ECDH/codec Clear fails closed afterward, and session files use private temporary files, mode 0600, sync/close/rename. Full test/fixture/CGO0/Race/vet/gofmt passes. This is best-effort residue reduction, not complete erasure or QQ compatibility acceptance; Android selective Clear, external copies, strings and GC/runtime temporaries remain limitations. Independent adversarial review subsequently confirmed three regressions now being repaired: stale SKey/PSKey can recache through post-Clear cookie fallback, OnSessionUpdated→Close can self-deadlock, and aliased GUID/A2Key/preserved fields can be zeroed. The first three counterexamples have passing regressions, but the second adversarial review rejected the candidate again: synchronous post-commit Clear can wait on old network operations and block update/online, real RenewSession→Close can self-wait for loopDone, and codecs can lazy-register while Close waits. A structural redesign landed, but independent concurrency modeling then found more lifecycle failures: non-prepare online/offline/error and heartbeat callbacks can self-wait, completeOnline can resurrect loggedIn/events/face after Close, online intent has a Close TOCTOU, renewal cancellation has undefined completion races, and Bot/event callbacks have faceDone/eventDone self-waits. The unified lifecycle contract has now been implemented with general callbackDepth, Transport.Done, commitOnlineIntent, Client lifecycleMu, a context-aware restart gate, deterministic renewal outcome-unknown semantics, and face/event completion handling. Full test/fixture/CGO0/Race/vet/gofmt passes. The fourth review confirmed most lifecycle repairs but rejected the candidate again with three remaining races: GoOnline can still execute PostOnline and return success after Close, a custom Transformer.Parse can wait for its own eventDone, and a reentrant Dial can return nil connection plus nil error and panic. Those paths now use admitOnlineCallback and validateOnlineSession for online completion, Registry RunWithCallback for Parse/emit/error coverage, and explicit ErrNilConnection handling. Full test/fixture/CGO0/Race/vet/gofmt passes, but the candidate remains unaccepted. The fifth review accepted online admission, event callbacks and nil-Dial handling, but found that caller cancellation inside SendOnline still permitted intent, PostOnline and nil success. The caller-cancellation contract is now implemented: pre-intent cancellation has no online effect, later cancellation returns cancellation plus outcome-unknown, and a success linearized before cancellation is retained. Full test/fixture/CGO0/Race/vet/gofmt passes, but the sixth review accepted the four primary cancellation boundaries and found two remaining error-path bugs: SendOnline's early cancellation check can hide a concurrent Close/session error, and a PostOnline error return bypasses session validation and loses outcome-unknown after intent. Those error branches now validate Transport/session before cancellation and use goOnlinePostError to capture original state before session.Close, preserving hook errors and outcome-unknown after submitted intent. Full test/fixture/CGO0/Race/vet/gofmt passes, but the seventh review accepted goOnlinePostError and found two adjacent exits: validateGoOnlineSession can drop cancellation/outcome-unknown when state errors exist, and SendOnline's own error return can hide the original Transport/session error. All post-intent final exits and the pre-intent SendOnline error path now share goOnlinePreError/goOnlinePostError composition: original state, hook error, caller cancellation, then outcome-unknown only after intent. Full test/fixture/CGO0/Race/vet/gofmt passes, but the eighth review accepted every GoOnline error exit and found that awaitSession can nondeterministically choose between Close/session errors and caller cancellation when both are ready. That pre-intent wait now rechecks state under the transport lock on both ready and cancellation branches, so visible Close/session errors take priority without adding outcome-unknown. Full test/fixture/CGO0/Race/vet/gofmt passes, but the ninth review accepted GoOnline and awaitSession and found restart-gate/preflight can still randomly return cancellation or Close, while waitForConnectionLoop can randomly return completion or its caller's cancellation. Restart-gate/preflight now deterministically prioritizes Close before caller cancellation without adding outcome-unknown, and waitForConnectionLoop rechecks loopDone on its cancellation branch so completed reaping wins. Full test/fixture/CGO0/Race/vet/gofmt passes, but the tenth review accepted the gate and connection-loop semantics and found that the request-enqueue ctx.Done branch can still hide TransportClosed when send, caller cancellation and Close are simultaneously ready. That branch now rechecks t.ctx.Err() before completing the request, so preflight, gate acquisition and enqueue all prioritize Close without adding outcome-unknown. Full test/fixture/CGO0/Race/vet/gofmt passes, The eleventh review accepted the unified lifecycle as an **offline candidate**: all previously reported lifecycle regressions were closed, including deterministic request-enqueue Close priority, GoOnline cancellation/error composition, restart gates, Transport.Done, Transformer callbacks, selective Clear and codec terminal state. Full test/fixture/CGO0/Race/vet/gofmt also passes. This acceptance is limited to the reviewed offline source and does not establish QQ acceptance, production rollout approval, secure erasure, or long-running reliability.
- Deterministic CLI fixtures require a separate `-tags purefixtures` build. Normal binaries do not register `--entropy-file` or `--time-file`; fixture entropy files close immediately, and time files must be regular and are capped at 65 bytes per read. The repository-root `acidify-signer.exe` was independently confirmed to contain `-tags=purefixtures` and was removed to prevent accidental deployment (former SHA-256 `cf505c237f8ac29c04f7fe086169b08fff1cabbc96b06f0fa95a879b41f2ba77`).
- All eight counted commands now have production-package counter-sensitive tests. The earlier six uncovered commands can no longer be deleted from the switch without failing these tests.
- `system.Secure` now preserves present-empty token/extra fields, and `wire.Clone` no longer converts `[]byte{}` to nil. The real-provider matrix passed 4/4 complete decrypted SSO comparisons, both providers' 94/94 whitelist paths, retry/cancellation/version gates, and the two counterexample regressions. See `pure-protocol-integration.md`.
- The old observed-state 15/15 report is unchanged, with `metadata-correction.json` recording that it was native-first/oracle-fed L2 and that the old `pure-first/never selected from native C` metadata was wrong.

### Embedded pure provider integration

`common/sign.PureSignProvider` exposes the scoped pure backend directly through the existing PC `SignProvider` API, without HTTP. `cmd/acidify-go -sign-format pure` and `internal/livetest` `signer.kind=pure` are explicit opt-ins only; they do not require or read a signer URL or bearer token. The default native backend and legacy/Lagrange behavior for unscoped/native responses remain unchanged. The provider is limited to guarded Linux 54395 bare-loader, empty context and empty token/extra, with the same whitelist, command/sequence/body, cancellation and secureInfo behavior as the HTTP backend. Tests include native observed KAT, result isolation, whitelist/invalid/cancel paths, mismatched QUA, dispatcher secureInfo, CLI/plan selection and typed-nil-on-error handling.

Because A2/D2 cannot prove DeviceToken state and extra can be nonempty, the provider is **not a general QQ Session provider**. `client.NewPC` now rejects bare-loader-only providers with `ErrPureSessionUnsupported` for all real/resumed sessions (including sessions with A2/D2 present or absent). `SessionUnsupportedError.NoUnsignedFallback()` also prevents environment/cancellation/invalid-request/context/empty-signature failures from being downgraded into unsigned packets; both typed `Call` and raw `SendPacket` are covered by fail-closed regressions. Offline bare-loader provider/dispatcher use and KAT remain supported; real Session/L4 use is blocked pending verified DeviceToken/O3 and extra lifecycle semantics.

The HTTP path now preserves the same scope. Pure `signer.NewHandler` responses carry `X-Acidify-Bare-Loader-Only: true` without changing their JSON bodies; default legacy, authenticated-legacy and Lagrange providers reject that marker with `ErrPureSessionUnsupported`. Explicit `NewBareLoaderUrlSignProvider`, `NewBareLoaderAuthenticatedLegacySignProvider` and `NewBareLoaderLagrangeUrlSignProvider` constructors are available only for offline research: they require the marker, wrap transport/HTTP/context failures as non-downgradable and expose `BareLoaderOnly() = true`, so `client.NewPC` rejects them before network startup. Native responses remain unmarked and native default provider behavior is unchanged. A response header is not cryptographic attestation and cannot identify an unreachable arbitrary third-party service or survive a marker-stripping intermediary; direct trusted loopback and explicit live backend selection therefore remain configuration requirements, not a remote sandbox guarantee.

### Verification and remaining hard boundaries

Final Windows checks passed: `go test ./...`, `go test -race ./...`, `go vet ./...`, `go build ./cmd/...`, `CGO_ENABLED=0 go test ./...`, fixture build/test/Race/vet, and `gofmt -l .`. Linux signer/cmd tests, Race and vet also passed. The separate native-default regression passed 19/19 requests and both real provider shapes without changing response layouts. The final-current-source r4 rerun used native binary `df33229d03bdd6c1077416a3c1e78af7e22b42d00e050a4a068d56184198340b`; its downloaded, verified evidence archive is `native-default-regression-20261216-r4/native-default-regression-evidence.tar.gz` with SHA-256 `16cc391539046c676fa3306caec8b797d5e31b13778ca021a014272951213c47`. An r3 run was cleaned before download and is not cited as retained evidence. `systemd-analyze verify` accepted the hardened unit (SHA-256 `3e7c46c33123406e8b7e6e4ba0d4bc9577c46a188538f5f0ab84c614b3ec37dc`) without installing or starting it.

Still open: QQ login/session/messages/media/Web/renewal/challenge acceptance; DeviceToken/O3 target protocol/online frame, descriptor, post-A2 key lifecycle and persistence (R12I has pre-callback plus old PacketModule layout/TEA/writer evidence, not server acceptance); nonempty token/context and other profiles; all native environment branches; native mid-computation failure atomicity (40 cases/326 checks found no recoverable same-process retry; archive `459ce6d56198f9b4f69e0221898e76dc8b009b1dc53a7c76c5713a7c15927217`); strict constant-time and secure erasure; NT SILK on other FFmpeg builds/platforms and QQ recipient playback (Windows x64 local conversion is now covered in `ntsilk-acceptance.md`, including decoded-duration fallback, `-xerror`, cancellation and cleanup). Runtime isolation is **BLOCKED_SYSTEM_MANAGER_REQUIRED**: user transient tests confirmed partial hardening but also non-loopback/ProtectProc counterexamples and successful same-UID ptrace; the old production instance first showed `VmSwap=444 kB` and later `MemorySwapCurrent=978944` bytes, without proving which pages were swapped. Bearer/body/session markers also remained after clearing, GC, churn and reference release; core/swap/ptrace controls confirmed exposure paths. Runtime evidence bundle SHA-256 `91d914167b89a758e24552a8b022e9f0b8fc6cadd9ba719ac583083d2e737677`; secret-lifecycle bundle `bd1f51d99166553f8f08ad0b21971f9f23e880e431229256833544275d218f14`. Neither native nor pure is a fully reliable production deployment until these host and client-secret gates are resolved. Signatures are not collision-resistant body commitments or independent anti-replay tokens. Health, exhaustive implementation agreement, and natural collisions do not remove these boundaries.
