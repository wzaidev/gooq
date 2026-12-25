# Local signer (`cmd/acidify-signer`)

`acidify-signer` is an independent loopback HTTP service. Its default and production backend is `native`: it loads an unchanged, hash-checked `wrapper.node` **in its own process** through the NeoLuna native shim. It does not attach to, inject into, or inspect a running QQ process. An opt-in `pure` backend uses the fixed-profile bare-loader described below; it is not the production default and is not an automatic fallback for native initialization.

Neither backend can prove that QQ will accept the returned bytes. `/health` therefore always reports:

```json
"signature_validity":"NOT_VERIFIED_WITH_QQ"
```

The official module and dependencies are not bundled in this repository. No native signing was emulated for the offline tests.

## Supported profiles and backends

The `native` backend supports three pinned module profiles:

| Version | Entry offset | `wrapper.node` SHA-256 |
| --- | --- | --- |
| `3.2.19-39038` | `0x5ADE220` | `129a5f92575a3ca86e00e03359df48abb40357234f67813bf5cfb1113022068b` |
| `3.2.35-54395` | `0x6856284` | `dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328` |
| `3.2.36-55123` | `0x69225AC` | `9587c669adbfc5e785bdc4c5eed063ff4c19833dad2558afac88410f84d3a973` |

`3.2.36-55123` was added from the official `linuxqq_3.2.36-55123_amd64.deb` (package SHA-256 `92336673431dee3a06f5bb5143bac0127617515c10383e712791106ad3314a9f`). The module entry was independently found by the pattern detector and the reference table at `0x69225AC`. The default version and the pure-only `3.2.35-54395` scope are unchanged; existing sessions must explicitly select the newer profile.

Both profiles require these exact dependency SHA-256 values:

| File | SHA-256 |
| --- | --- |
| `libbugly.so` | `b4c78ae60326e7c68b9f026d5c43a8db1ad19ab4069a11a3468a498b9ee8599d` |
| `libcrbase.so` | `5c4ef5b297291301eb40c4ae48d31083830132b146bac3c21a68e080ec71fc8e` |

A private module directory must contain:

```text
module.json
wrapper.node
libbugly.so
libcrbase.so
```

The required manifest declarations are shown below. Additional provenance fields such as `architecture`, `size`, and package hashes are allowed and retained as documentation, but are not substitutes for the required checks.

```json
{
  "version": "3.2.19-39038",
  "architecture": "linux-x86_64",
  "offset": "0x5ADE220",
  "sha256": "129a5f92575a3ca86e00e03359df48abb40357234f67813bf5cfb1113022068b",
  "dependencies": {
    "libbugly.so": "b4c78ae60326e7c68b9f026d5c43a8db1ad19ab4069a11a3468a498b9ee8599d",
    "libcrbase.so": "5c4ef5b297291301eb40c4ae48d31083830132b146bac3c21a68e080ec71fc8e"
  }
}
```

`signer.VerifyModule` performs manifest parsing and streaming SHA-256 verification in pure Go. Profile selection comes from the manifest, or from an explicit matching `--version`; it is never inferred from module bytes. The version, exact offset string, declared hashes, actual module hash, dependency declarations, and actual dependency hashes must all match. Verification finishes before the first `dlopen`.

### Pure bare-loader boundary

The opt-in `--backend pure` backend supports **only** `--version 3.2.35-54395`. The version is mandatory: an omitted version, `3.2.19-39038`, and every other value are rejected. Pure mode does not use `--directory`, `module.json`, `LD_LIBRARY_PATH`, or the native module initialization path.

The bare-loader returns the signature with **empty `token` and `extra` byte strings**. This applies to legacy `value.token`/`value.extra` and Lagrange V2 `value.sec_token`/`value.sec_extra`; empty fields are part of the result shape, not evidence that a response is missing or that QQ accepted it.

Pure support is fail-closed. If `signer.OpenPure` is unavailable or initialization fails, startup returns the error before readiness; it never retries through `native`, returns an unsigned value, or synthesizes a token/extra. There is no automatic fallback in either direction. The pure backend has not passed real QQ acceptance testing, remains `NOT_VERIFIED_WITH_QQ`, and must not replace the default `native` backend in production on the basis of offline tests alone.

## Build prerequisites

Native signing requires **Linux x86-64, cgo, a C compiler, and the runtime libraries needed by the module**. The copied shim directly uses `libdl` and `libgnutls.so.30`. On Debian 12, the NeoLuna reference deployment installs GCC, libc development headers, `libgnutls30`, and the module's other runtime libraries. On Debian 13, the corresponding verified package names include `libgnutls30t64` and `libvips42t64`. Use the operating system's signed packages; do not disable package or TLS verification.

Build on the Linux x86-64 target:

```sh
CGO_ENABLED=1 go build -trimpath -o acidify-signer ./cmd/acidify-signer
```

Cross-compiling the native variant also requires a Linux x86-64 C cross-toolchain (setting only `GOOS=linux` is not sufficient). Non-Linux, non-x86-64, and `CGO_ENABLED=0` builds retain the strict HTTP/stub-test code but `signer.OpenNative` returns `*signer.UnsupportedError`, matching `signer.ErrUnsupported`. They never return a synthetic signature.

Including pure backend support does not select it: `--backend native` remains the default. On a target where `signer.OpenPure` reports that the bare-loader is unsupported, startup fails closed; the command does not silently use native or change the HTTP result.

### Experimental isolated worker for native

`--worker-isolation` is an explicit opt-in for the `native` backend; it is not the default and is rejected with `pure`. The parent verifies module/dependencies without `dlopen`, then re-executes the **same executable** with hidden `--internal-worker` so process identity/environment stay as close as possible to the verified native environment. Only the child opens the official module. The child receives no client token and no listener. On Linux it uses dedicated inherited pipes (child fd3 request, fd4 response); the official module writes hexadecimal debug data to stdout, so child stdout/stderr are sent to `/dev/null` and are never part of IPC. Client HTTP/JSON and authentication remain in the parent. Non-Linux offline fake tests use standard pipes only within the test process boundary.

Calls remain one-at-a-time because the pinned module has process-global state. Admission is bounded (default 2 = one active plus one queued, configurable `MaxPending` 1–64); excess callers fail immediately with `ErrWorkerBusy` without sending. A request queued and canceled/closed before send is a definite pre-start failure. Once frame writing begins, any worker crash, protocol loss, signing failure, timeout or cancellation returns `WorkerAmbiguousError` (also matching `ErrSignatureUnavailable`) and retires that worker generation. It is never retried. Only later, new calls may start a fresh generation. `Close` kills/reaps the current worker. `WorkerStats` exposes only bounded counters and symbolic outcomes, never commands, bodies, signatures or raw backend errors.

HTTP maps definite pre-send worker states to retryable 503 (`SIGNER_BUSY` for full admission, `SIGNER_UNAVAILABLE` for closed/unavailable startup) while post-send worker ambiguity stays under the generic 400 `SIGNING_REQUEST_REJECTED`, so it is not advertised as safe automatic retry. Worker-mode child rejects `-token-file`, fixture flags, listener and pure backend.

Windows subprocess-fake tests cover warm reuse, strict HTTP integration, crash without replay, timeout, backend failure, bad READY identity, startup crash, canceled queue, bounded busy rejection, queued/active Close, Close during a call, idle-death detection and HTTP 503/generic-400 mapping.

2026-12-23 real Debian Go 1.27.5/GCC 14 VM evidence: CGO1 build and `go test ./signer ./cmd/acidify-signer` passed; real native worker idle SIGKILL was detected before the next request and generation 2 succeeded; direct and isolated temporary HTTP signers returned 48-byte signatures; isolated mode completed 80/80 consecutive requests; child cmdline had no token-file, same executable/comm as parent, fd1/fd2 `/dev/null`, fd3/fd4 pipes; killing the child led to a new PID for the next request. Failed first run is retained: stdout IPC was corrupted at request_id 64 by native debug output, motivating dedicated FDs.

The same VM fault matrix passed for normal (3 rounds), Go ASan (`-asan`, linked `libasan.so.8`, 2 rounds) and C-shim UBSan (`-fsanitize=undefined -fno-sanitize-recover=all`, linked `libubsan.so.1`, 2 rounds). Every round covered idle SIGKILL, idle SIGTERM, SIGSTOP then in-flight context timeout, and real cgroup v2 `memory.oom.group=1` OOM group kill with `memory.events.oom_kill`/`oom_group_kill` increments; each fault was followed by a fresh generation signing successfully. ASan/UBSan log paths produced no diagnostics. Concurrent HTTP backpressure (240 requests, 24 workers, for each normal/ASan/UBSan) produced only 200 or 503 `SIGNER_BUSY`, then 5/5 sequential recovery requests succeeded with unchanged worker PID. These are scoped loopback/native tests, not QQ acceptance, full systemd sandbox effectiveness or production rollout; default in-process native behavior is unchanged.

`signer/native/native.c` is an unchanged copy of NeoLuna `signer/native.c`; its AGPL-3.0-only license is copied to `signer/native/LICENSE`. The shim is compiled into the Go executable by cgo with `--export-dynamic`, keeping `qq_magic_napi_register` visible to the official module as it is under NeoLuna's `RTLD_GLOBAL` loader, so a separate `libneoluna-sign.so` build/install step is not needed.

## Token and startup

Generate 32 random bytes as 64 lowercase hexadecimal characters and protect the file. For example, on a trusted Linux administration shell:

```sh
umask 077
openssl rand -hex 32 > /etc/acidify-signer.token
chmod 0400 /etc/acidify-signer.token
chown acidify-signer:acidify-signer /etc/acidify-signer.token
```

The file is bounded to 128 bytes. Surrounding whitespace and a final newline are ignored; the remaining value must be exactly 64 characters from `0-9a-f`. The token is never accepted as a command-line value or printed by the service.

Run as an unprivileged, dedicated account. `LD_LIBRARY_PATH` must point at the verified directory so the native loader resolves the checked `libbugly.so` and `libcrbase.so` copies:

```sh
sudo -u acidify-signer env \
  LD_LIBRARY_PATH=/opt/acidify-signer/module \
  /opt/acidify-signer/acidify-signer \
    --directory /opt/acidify-signer/module \
    --token-file /etc/acidify-signer.token \
    --version 3.2.19-39038
```

For `native`, `--version` can be omitted to select the version declared by `module.json`; its `--directory` requirement is unchanged. Omitting `--backend` selects `native`, and the checked-in `docs/acidify-signer.service` deliberately retains this production default.

The fixed-profile pure bare-loader is explicitly opt-in and needs no module directory. It remains experimental and emulates only the fixed external-caller/NonQQ/zero-reserved environment state; it is not a general native replacement:

```sh
sudo -u acidify-signer \
  /opt/acidify-signer/acidify-signer \
    --backend pure \
    --version 3.2.35-54395 \
    --token-file /etc/acidify-signer.token \
    --listen 127.0.0.1:8080
```

Default pure construction is guarded to Linux, permits one initialization attempt per OS process, reads exactly 16 bytes once from `crypto/rand.Reader`, and calls `time.Now()` once per valid signing request. Known native environment contradictions fail closed before readiness and again before the clock/class transition: exact `qq` comm, a `wrapper.node` executable/caller path, known maps modifiers, a 12-digit hexadecimal hostname, and detected container markers/runtimes. Every failure is latched for the backend lifetime: unloading a DSO or restoring a benign hostname does not re-enable signing, because native workers can retain the modified flags/reserved. A fresh process is required. The maps needle is the observed `frida-agent`, not the broader `frida` substring that would incorrectly reject `friday.so`. Late introduction of a known modifier is also rejected and latched even when a particular native run happened to retain baseline output; this is an intentional availability tradeoff because future worker consumption is not closed, not a claim of dynamic native equivalence. This is a conservative guard over known R7/R7-followup cases, not a claim that every native environment worker, asynchronous transition, or future environment is equivalent. Other platforms must use explicitly virtual fixture constructors for offline research rather than silently skipping these checks.

Normal binaries do **not** register deterministic fixture flags. Build a separate research executable with `go build -tags purefixtures ./cmd/acidify-signer` to enable `--entropy-file /path/to/fixed.bin` and `--time-file /path/to/unix-ns.txt`. The entropy file is read exactly 16 bytes once and closed immediately after construction. The time file must be a regular file containing one nonnegative decimal Unix-nanosecond value, is read with a 65-byte hard cap on every signing call, and is never a native-time prediction. These fixture constructors represent independent virtual research processes and bypass the runtime environment guard; they must not be presented as default-process or environment-attestation evidence. Native always rejects fixture options.

Do not deploy this pure example as a production replacement or connect it to a real/resumed QQ Session. It is a bare-loader research service only. Backend selection is validated before token loading or backend initialization. Token-file validation, listener validation, and the loopback restriction are the same for both backends. The live CLI's ordinary legacy/Lagrange providers reject the pure scope marker; offline research must use the explicit bare-loader provider constructors described below, which `client.NewPC` also rejects.

The default listener is `127.0.0.1:8080`. `--listen` may select another port or a literal IPv6 loopback address such as `[::1]:8080`; hostnames, wildcard addresses, LAN addresses, and public addresses are rejected.

Startup prints only a JSON readiness event, profile version, and module hash. In pure mode, `version` and `module_sha256` identify the pinned algorithm profile; they do not claim that the corresponding module bytes were loaded or verified. Startup does not print the token, listen credentials, native packets, or signature values. A verification/initialization failure in either backend prevents the listener and readiness event from being established. An unsupported pure profile or failed pure initialization fails closed rather than falling back to native.

One process has one default backend initialization attempt and one profile. A failed initialization or a profile/backend change requires a new process. Calls through either default backend are serialized. Pure admits at most 32 active/queued calls, supports cancellation while waiting for its gate, and checks cancellation again after acquiring the gate but before reading the clock or advancing class. Cancellation after computation has begun does not fabricate a rollback or a known native outcome. Native third-party calls remain non-interruptible. This matches the shim's process-global entry point and output state without exposing independent default pure entropy/counter instances in one OS process.

## Client configuration

For the default native backend, the existing providers and response contract are unchanged. Pure HTTP responses additionally carry `X-Acidify-Bare-Loader-Only: true`. Default `UrlSignProvider`, `AuthenticatedLegacySignProvider` and `LagrangeUrlSignProvider` reject this marker with `ErrPureSessionUnsupported`. Offline differential tests must explicitly select `NewBareLoaderUrlSignProvider`, `NewBareLoaderAuthenticatedLegacySignProvider` or `NewBareLoaderLagrangeUrlSignProvider`: these constructors require the marker, make all signing/transport errors non-downgradable, and expose `BareLoaderOnly() = true`, so they cannot be composed into a real `PCClient`. The marker is not cryptographic attestation and cannot identify an unreachable arbitrary third-party endpoint or survive a marker-stripping intermediary; explicit backend selection, direct trusted loopback and strict live policy remain necessary.

Authenticated legacy (`POST /`):

```powershell
go run ./cmd/acidify-go `
  -app linux `
  -session .\acidify-session.json `
  -sign-format legacy `
  -sign-url http://127.0.0.1:8080/ `
  -sign-token-file C:\private\signer.token
```

Lagrange V2 (`POST /api/sign/sec-sign`) uses the same token file configuration with `-sign-format lagrange-v2` and the base URL `http://127.0.0.1:8080`. Select `-app linux-54395` when running the native `3.2.35-54395` profile with either API; the historical `-app linux` alias selects 39038 and does not match this module. The QUA must identify the loaded Linux profile; a V2 request for another version or a Windows/Mac QUA is rejected before backend code runs. These live CLI examples are native-only: pure scoped HTTP and live `PCClient` composition are deliberately incompatible.

For the pure bare-loader, empty token/extra values are expected and remain explicit empty hexadecimal strings in both API response shapes. Backend selection does not add a `backend` JSON field or change the readiness event, health/signing JSON shapes, or error bodies; it adds only the bare-loader response header described above. Pure `/health` performs an active bounded readiness check as described below; native retains its legacy health behavior and emits no scope header.

Authenticated health check:

```http
GET /health
Authorization: Bearer <64-lowercase-hex-token>
```

A successful response has this shape:

```json
{"ready":true,"version":"3.2.19-39038","module_sha256":"129a5f92575a3ca86e00e03359df48abb40357234f67813bf5cfb1113022068b","signature_validity":"NOT_VERIFIED_WITH_QQ"}
```

For pure, `/health` has a two-second bound, enters the same bounded gate used for signing, and rechecks the current environment and internal readiness without reading the signing clock, advancing class, or generating a signature. Overload, gate timeout, unsupported environment, or missing internal implementation returns HTTP 503 with the same JSON shape and `"ready":false`. Queue/time-file recovery can return it to HTTP 200; an environment failure remains latched until a fresh process even if the visible hostname/maps recover. A `purefixtures` time-file has a separate side-effect-free readiness callback, so deleting or corrupting it also produces 503 and restoring it produces 200 without consuming the observed signing-time sequence. Native retains the legacy health response because its third-party call cannot be interrupted safely. Neither response attests native authenticity, QQ acceptance, or future readiness.

Do not place the bearer token in a URL, repository, service log, or persistent shell history. Keep the HTTP service on loopback. If another host needs it, use a separately secured SSH/VPN tunnel rather than changing the listener to a non-loopback address.

## HTTP contract and limits

All endpoints, including `/health`, require one exact `Authorization: Bearer <token>` header. Authentication precedes route parsing, body reads, and backend calls.

| Endpoint | Exact request fields | Success value |
| --- | --- | --- |
| `POST /` | `cmd`, `seq`, `src` | `version`, `value.sign/token/extra` |
| `POST /api/sign/sec-sign` | `command`, `seq`, `body`, `uin`, `guid`, `qua` | `code:0`, `message:"ok"`, `value.sec_sign/sec_token/sec_extra`, matching `version` |
| `GET /health` | none | readiness and module identity, not QQ validation |

Both signing APIs enforce:

- `Content-Type: application/json` and a declared, nonempty content length.
- No transfer encoding, content encoding, duplicate JSON keys, unknown/missing fields, case-variant fields, trailing JSON values, or query parameters.
- Encoded JSON body at most `2*1 MiB + 4096 = 2,101,248` bytes; decoded `src`/`body` at most 1 MiB and encoded as even-length hexadecimal.
- `seq` as a JSON integer in the complete signed int32 range; booleans, strings, fractions, and exponent-form numbers are rejected.
- Command length 1–256 ASCII bytes, limited to letters, digits, `_`, `.`, and `-`.
- V2 `uin` as a nonnegative int64, `guid` as exactly 16 bytes of hexadecimal, and a Linux QUA whose version exactly matches the loaded profile.

Malformed requests, transport violations, version mismatches, canceled requests, and backend signing failures return a generic JSON error without request or backend details:

```json
{"error":"SIGNING_REQUEST_REJECTED"}
```

Authentication and routing errors use `UNAUTHORIZED` and `NOT_FOUND`. Error responses are JSON with `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`. Successful responses are also marked `no-store`. Request bytes and returned signature bytes are never logged.

The command limits request headers to 16 KiB, header reads to 5 seconds, request reads to 10 seconds, and keep-alive idle time to 30 seconds. Backend output fields are at most 255 bytes each and the signature must be nonempty.

## Security and validation boundaries

- The listener is deliberately plaintext HTTP and loopback-only. Bearer authentication is not a substitute for transport encryption on a network.
- Keep the module directory and `LD_LIBRARY_PATH` trusted and not writable by other users. Hashing and later dynamic loading are separate operations; an attacker who can replace files between them or control the loader can undermine deployment assumptions. Transitive system libraries are outside the three pinned file hashes.
- A pinned hash identifies bytes; it is not a security audit of those bytes. Native code can crash or hang the signer process. Go contexts and HTTP timeouts cannot safely interrupt an in-progress native call. Run under a dedicated account with filesystem, network, process, and memory sandboxing; do not run it as root.
- Native calls are serialized, so one stuck call blocks later signing requests. Shutdown cannot guarantee recovery from a stuck third-party module; supervisor intervention may be required. Native accepted-mid-computation failure/counter atomicity is UNKNOWN: never assume the counter did not advance and automatically retry after a native error, crash, or timeout. Consume native output only after a complete `0x300` buffer is returned normally; a crash or partial buffer is not a successful result.
- The HTTP tests use a strict stub backend and real Acidify legacy/Lagrange providers. They validate contracts, bounds, authentication, and failure behavior without pretending to execute backend code or obtain QQ acceptance.
- Actual native deployment still requires the official files, a Linux x86-64 cgo build/run, and native initialization. Pure deployment instead requires an explicitly supported `3.2.35-54395` bare-loader build. Both require independent QQ login/message acceptance tests. A successful stub test, bare-loader signature, or `/health` response is not evidence that QQ accepts a generated signature.
- Production remains on the default native backend. Selecting pure is a deliberate experimental deployment decision, never an error-recovery mechanism; do not configure a supervisor or proxy to turn a pure/native failure into an unsigned request.
- R7 native records contain deterministic pure counterexamples when comm, caller, maps, hostname, or container state differs. The default pure environment guard rejects the tested cases, but passing it is only a necessary scoped check, not a proof of all environment branches. `/health` still does not attest backend authenticity, entropy, clock, environment, or QQ acceptance.
- Pure's MD5 input, second-independent C, sequence independence, public fixed expanded key/IV, data-dependent RC4/Twofish/CRC tables, and Go memory lifetime are inherited or implementation-specific risks. Do not use a signature as a collision-resistant body commitment, an anti-replay token, or proof of secret entropy. Strict constant-time and secure erasure are not claimed.
- The checked-in systemd unit now includes `LimitCORE=0`, `MemorySwapMax=0`, localhost-only IP filtering, and `GOTRACEBACK=none`. `MemorySwapMax` requires cgroup v2. These text directives must be verified against the running service (`/proc/<pid>/limits`, `VmSwap`, cgroup `memory.swap.max`, actual egress and ptrace policy) after deployment; their presence is not runtime proof, and the historical deployed unit has not been changed by this repository edit.

## Verified Debian 13 deployment (2026-12-11)

The real `3.2.35-54395` RPM module was built and run on Debian 13 x86-64 with Go 1.27.5 and GCC 14.2. The installed service uses the checked-in `acidify-signer.service` unit, a dedicated unprivileged user, root-owned module files, a `0400` token file, and only `127.0.0.1:8080`.

Both real Go providers passed the synthetic `wtlogin.trans_emp` sample on the VM and from Windows through an SSH loopback tunnel: 48-byte signature, empty token, and empty extra. The package/member hashes, exported native symbol, installed permissions, sanitized result, and regression checks are recorded in `local-signer-acceptance.md`. This is native contract evidence only: `qq_login` remains `NOT_STARTED`, and no unsigned fallback was enabled.

For a separately secured tunnel, keep the remote service on loopback and forward a local loopback port instead:

```sh
ssh -i /secure/acidify-deployment-key -N \
  -L 127.0.0.1:18081:127.0.0.1:8080 \
  y68@172.22.35.199
```

Then use `http://127.0.0.1:18081` (plus `/` for the complete legacy URL) and the protected token file with `-app linux-54395`. Do not replace this with a LAN/public listener.
