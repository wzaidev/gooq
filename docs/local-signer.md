# Local signer (`cmd/gooq-signer`)

`gooq-signer` is an independent loopback HTTP service. It has one backend, `native`: it loads an unchanged, hash-checked `wrapper.node` **in its own process** (or in an isolated native worker with `--worker-isolation`) through the NeoLuna native shim. It does not attach to, inject into, or inspect a running QQ process. Pure/bare-loader signing has been removed; there is no alternative signing mode or fallback.

The backend cannot prove that QQ will accept the returned bytes. Health therefore always reports:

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

`3.2.36-55123` was added from the official `linuxqq_3.2.36-55123_amd64.deb` (package SHA-256 `92336673431dee3a06f5bb5143bac0127617515c10383e712791106ad3314a9f`). The module entry was independently found by the pattern detector and the reference table at `0x69225AC`. The default version remains `3.2.19-39038`; existing sessions must explicitly select another pinned profile.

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

`signer.VerifyModule` performs manifest parsing and streaming SHA-256 verification in Go. Profile selection comes from the manifest, or from an explicit matching `--version`; it is never inferred from module bytes. The version, exact offset string, declared hashes, actual module hash, dependency declarations, and actual dependency hashes must all match. Verification finishes before the first `dlopen`.

For Linux deployments of profiles `3.2.35-54395` and `3.2.36-55123`, `scripts/fetch-qq-module.sh` automates downloading a pinned package, verifying its package SHA-256 and member hashes, extracting the three native files, and writing `module.json`:

```sh
bash scripts/fetch-qq-module.sh --profile 3.2.35-54395 --output /opt/gooq-signer/module
```

The script accepts `--package` for an already downloaded package (still hash-checked) and requires `--force` to overwrite existing module files. `3.2.19-39038` has no pinned package URL/hash and must be prepared manually. Tagged releases also publish a standalone `gooq-signer-<tag>-linux-amd64.tar.gz` containing the signer, this script, and license/notice files.

## Build prerequisites

Native signing requires **Linux x86-64, cgo, a C compiler, and the runtime libraries needed by the module**. The copied shim directly uses `libdl` and `libgnutls.so.30`. On Debian 12, the NeoLuna reference deployment installs GCC, libc development headers, `libgnutls30`, and the module's other runtime libraries. On Debian 13, the corresponding verified package names include `libgnutls30t64` and `libvips42t64`. Use the operating system's signed packages; do not disable package or TLS verification.

Build on the Linux x86-64 target:

```sh
CGO_ENABLED=1 go build -trimpath -o acidify-signer ./cmd/gooq-signer
```

Cross-compiling the native variant also requires a Linux x86-64 C cross-toolchain (setting only `GOOS=linux` is not sufficient). Non-Linux, non-x86-64, and `CGO_ENABLED=0` builds retain the strict HTTP/stub-test code but `signer.OpenNative` returns `*signer.UnsupportedError`, matching `signer.ErrUnsupported`. They never return a synthetic signature.

Only the native backend exists. On targets where `signer.OpenNative` is unsupported, startup fails closed; it never returns a synthetic signature or changes the HTTP result.

### Isolated worker for native

`--worker-isolation` is an explicit opt-in for the native backend; it is not the default. The parent verifies module/dependencies without `dlopen`, then re-executes the **same executable** with hidden `--internal-worker` so process identity/environment stay as close as possible to the verified native environment. Only the child opens the official module. The child receives no client token and no listener. On Linux it uses dedicated inherited pipes (child fd3 request, fd4 response); the official module writes hexadecimal debug data to stdout, so child stdout/stderr are sent to `/dev/null` and are never part of IPC. Client HTTP/JSON and authentication remain in the parent. Non-Linux offline fake tests use standard pipes only within the test process boundary.

Calls remain one-at-a-time because the pinned module has process-global state. Admission is bounded (default 2 = one active plus one queued, configurable `MaxPending` 1–64); excess callers fail immediately with `ErrWorkerBusy` without sending. A request queued and canceled/closed before send is a definite pre-start failure. Once frame writing begins, any worker crash, protocol loss, signing failure, timeout or cancellation returns `WorkerAmbiguousError` (also matching `ErrSignatureUnavailable`) and retires that worker generation. It is never retried. Only later, new calls may start a fresh generation. `Close` kills/reaps the current worker. `WorkerStats` exposes only bounded counters and symbolic outcomes, never commands, bodies, signatures or raw backend errors.

On `/gooq/v1/sign`, definite pre-send worker states map to retryable `503` (`SIGNER_BUSY` for full admission, `SIGNER_UNAVAILABLE` for closed/unavailable startup) while post-send worker ambiguity (`WorkerAmbiguousError`, including wrapped cancellation/timeout) maps to `500 SIGNER_OUTCOME_UNKNOWN` with `delivery:"unknown"`, never pre-send `408`. Legacy routes keep their generic rejection contract and do not advertise v1 retry semantics. Worker-mode child rejects `-token-file` and listener options.

Windows subprocess-fake tests cover warm reuse, strict HTTP integration, crash without replay, timeout, backend failure, bad READY identity, startup crash, canceled queue, bounded busy rejection, queued/active Close, Close during a call, idle-death detection and HTTP 503/generic-400 mapping.

2026-12-23 real Debian Go 1.27.5/GCC 14 VM evidence: CGO1 build and `go test ./signer ./cmd/gooq-signer` passed; real native worker idle SIGKILL was detected before the next request and generation 2 succeeded; direct and isolated temporary HTTP signers returned 48-byte signatures; isolated mode completed 80/80 consecutive requests; child cmdline had no token-file, same executable/comm as parent, fd1/fd2 `/dev/null`, fd3/fd4 pipes; killing the child led to a new PID for the next request. Failed first run is retained: stdout IPC was corrupted at request_id 64 by native debug output, motivating dedicated FDs.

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

`--version` can be omitted to select the version declared by `module.json`; `--directory` is always required. The checked-in `docs/acidify-signer.service` runs this native-only service. Pure/bare-loader backend, fixture flags, `-tags purefixtures` and scope headers have been removed.

The default listener is `127.0.0.1:8080`. `--listen` may select another port or a literal IPv6 loopback address such as `[::1]:8080`; hostnames, wildcard addresses, LAN addresses, and public addresses are rejected.

Startup prints only a JSON readiness event, profile version, and module hash. Startup does not print the token, listen credentials, native packets, or signature values. A verification/initialization failure prevents the listener and readiness event from being established; there is no fallback to another backend.

One process has one native initialization attempt and one profile. A failed initialization or a profile change requires a new process. Calls are serialized. Isolated worker mode adds bounded admission and generation fencing; native third-party calls remain non-interruptible.

## Client configuration

The new v1 client is `sign.NewGooqSignerProvider` (CLI `-sign-format gooq-v1`, the default). Legacy adapters remain available only for older clients. All providers use the same native backend; no research/bare-loader provider constructors or scope headers exist.

Authenticated legacy (`POST /`):

```powershell
go run ./cmd/gooq `
  -app linux `
  -session .\gooq-session.json `
  -sign-format legacy `
  -sign-url http://127.0.0.1:8080/ `
  -sign-token-file C:\private\signer.token
```

旧版 V2 (`POST /api/sign/sec-sign`) uses the same token file configuration with `-sign-format compat-v2` and the base URL `http://127.0.0.1:8080`. Select `-app linux-54395` when running the native `3.2.35-54395` profile with either API; the historical `-app linux` alias selects 39038 and does not match this module. The QUA must identify the loaded Linux profile; a V2 request for another version or a Windows/Mac QUA is rejected before backend code runs. GOOQ v1 clients use `/gooq/v1/health` and `/gooq/v1/sign`; see `spec/signer/` for the standard.

Authenticated legacy health check (`GET /gooq/v1/health` is the v1 health endpoint):

```http
GET /health
Authorization: Bearer <64-lowercase-hex-token>
```

A successful response has this shape:

```json
{"ready":true,"version":"3.2.19-39038","module_sha256":"129a5f92575a3ca86e00e03359df48abb40357234f67813bf5cfb1113022068b","signature_validity":"NOT_VERIFIED_WITH_QQ"}
```

Legacy `/health` reports readiness and module identity only. In isolated worker mode, readiness may start/verify an idle worker and is bounded; failure returns HTTP 503 with the same JSON shape and `"ready":false`. `/gooq/v1/health` adds `protocol`, `interface`, `limits`, and `capabilities` and is the discovery endpoint for the new standard. Neither response attests QQ acceptance or future readiness.

Do not place the bearer token in a URL, repository, service log, or persistent shell history. Keep the HTTP service on loopback. If another host needs it, use a separately secured SSH/VPN tunnel rather than changing the listener to a non-loopback address.

## HTTP contract and limits

All endpoints, including `/health`, require one exact `Authorization: Bearer <token>` header. Authentication precedes route parsing, body reads, and backend calls.

| Endpoint | Exact request fields | Success value |
| --- | --- | --- |
| `POST /gooq/v1/sign` | `protocol`, `request_id`, `profile`, `client{uin,guid,qua}`, `packet{command,sequence,body_hex}` | v1 signed envelope; see `spec/signer/gooq-signer-interface-v1.md` |
| `GET /gooq/v1/health` | none | v1 health document with `protocol`, `interface`, `ready`, `profile`, `limits`, `capabilities` |
| `POST /` | `cmd`, `seq`, `src` | `version`, `value.sign/token/extra` |
| `POST /api/sign/sec-sign` | `command`, `seq`, `body`, `uin`, `guid`, `qua` | `code:0`, `message:"ok"`, `value.sec_sign/sec_token/sec_extra`, matching `version` |
| `GET /health` | none | legacy readiness and module identity, not QQ validation |

Both signing APIs enforce:

- `Content-Type: application/json` and a declared, nonempty content length.
- No transfer encoding, content encoding, duplicate JSON keys, unknown/missing fields, case-variant fields, trailing JSON values, or query parameters.
- Encoded JSON body at most `2*1 MiB + 4096 = 2,101,248` bytes; decoded `src`/`body` at most 1 MiB and encoded as even-length hexadecimal.
- `seq` as a JSON integer in the complete signed int32 range; booleans, strings, fractions, and exponent-form numbers are rejected.
- Command length 1–256 ASCII bytes, limited to letters, digits, `_`, `.`, and `-`.
- V2 `uin` as a nonnegative int64, `guid` as exactly 16 bytes of hexadecimal, and a Linux QUA whose version exactly matches the loaded profile.

The v1 endpoints return the structured GOOQ error envelope (`code/category/retryable/delivery`, with `SIGNER_OUTCOME_UNKNOWN` on post-send ambiguity). Legacy endpoints keep their generic JSON error without request or backend details:

```json
{"error":"SIGNING_REQUEST_REJECTED"}
```

Authentication and routing errors use `UNAUTHORIZED` and `NOT_FOUND` (as v1 envelopes on `/gooq/v1/*`). Error responses are JSON with `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`. Successful responses are also marked `no-store`. Request bytes and returned signature bytes are never logged.

The command limits request headers to 16 KiB, header reads to 5 seconds, request reads to 10 seconds, and keep-alive idle time to 30 seconds. Backend output fields are at most 255 bytes each and the signature must be nonempty.

## Security and validation boundaries

- The listener is deliberately plaintext HTTP and loopback-only. Bearer authentication is not a substitute for transport encryption on a network.
- Keep the module directory and `LD_LIBRARY_PATH` trusted and not writable by other users. Hashing and later dynamic loading are separate operations; an attacker who can replace files between them or control the loader can undermine deployment assumptions. Transitive system libraries are outside the three pinned file hashes.
- A pinned hash identifies bytes; it is not a security audit of those bytes. Native code can crash or hang the signer process. Go contexts and HTTP timeouts cannot safely interrupt an in-progress native call. Run under a dedicated account with filesystem, network, process, and memory sandboxing; do not run it as root.
- Native calls are serialized, so one stuck call blocks later signing requests. Shutdown cannot guarantee recovery from a stuck third-party module; supervisor intervention may be required. Native accepted-mid-computation failure/counter atomicity is UNKNOWN: never assume the counter did not advance and automatically retry after a native error, crash, or timeout. Consume native output only after a complete `0x300` buffer is returned normally; a crash or partial buffer is not a successful result.
- The HTTP tests use a strict stub backend and real Acidify legacy/兼容 V2 providers. They validate contracts, bounds, authentication, and failure behavior without pretending to execute backend code or obtain QQ acceptance.
- Actual native deployment requires the official files, a Linux x86-64 cgo build/run, and native initialization. It also requires independent QQ login/message acceptance tests. A successful stub test, synthetic local signature, or `/health` response is not evidence that QQ accepts a generated signature.
- Production uses only the native backend. There is no pure/experimental backend or unsigned fallback; do not configure a supervisor or proxy to turn a backend failure into an unsigned request.
- `/health` or `/gooq/v1/health` does not attest QQ acceptance. Do not use a signature as a collision-resistant body commitment, an anti-replay token, or proof of secret entropy.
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
