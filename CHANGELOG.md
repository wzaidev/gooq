# Changelog

## [Unreleased]

### Added

- Unified project identity `github.com/wzaidev/gooq`; PC and Android remain in one module and repository.
- Top-level `gooq` facade for PC and Android constructors.
- Pinned native profile `3.2.36-55123` for official `wrapper.node`.
- GOOQ Signer Protocol 1.0 specification in `spec/signer/`.
- VitePress documentation site and GitHub Pages workflow.
- GOOQ Signer Standard 1.0: detailed Interface Format 1.0 (`/gooq/v1/health`, `/gooq/v1/sign`) and Protocol 1.0 (lifecycle, delivery/retry classification, worker generations, conformance), with `GooqSignerProvider` and `cmd/gooq -sign-format gooq-v1`.
- Detailed signer documentation pages (standard overview, interface format, protocol, acknowledgements) and `ACKNOWLEDGEMENTS.md`.
- Fixed v1 post-send worker ambiguity classification: `WorkerAmbiguousError` wrapping cancellation/timeout now always maps to `500 SIGNER_OUTCOME_UNKNOWN` (`delivery:"unknown"`), never pre-send `408`.
- Optimized the native signing call layer: per-backend reuse of serialized command/body/output C buffers removes per-call C heap allocations, and output extraction uses a single Go allocation (`signer/native_linux.go`, `signer/native_output.go`).
- Hardened decompression paths with bounded inflation: SSO responses (`MaxInflatedPayload` 32 MiB), light-app/forward payloads (4 MiB), and long-message gzip archives (`MaxLongMessageBytes` 32 MiB) now reject decompression bombs instead of reading unbounded output.
- Added `message.MetaStore` (borrowed from waylay-qq-bridge's durable message metadata index): bounded `msgId ↔ sequence` metadata cache with reverse lookup, optional retention pruning, debounced atomic JSON persistence, 0600 permissions and corrupt-file rejection. `PCOptions.MessageMetaStore` / Android `Options.MessageMetaStore` optionally auto-record parsed incoming message events; the caller owns `Flush`/`Close`.
- Standalone Linux amd64 native signer release asset `gooq-signer-<tag>-linux-amd64.tar.gz` alongside the full platform archives, containing `gooq-signer`, `scripts/fetch-qq-module.sh`, `LICENSE`, `NOTICE.md` and `ACKNOWLEDGEMENTS.md`.
- `scripts/fetch-qq-module.sh`: downloads pinned official Linux QQ packages for `3.2.35-54395` / `3.2.36-55123`, verifies package and member SHA-256 hashes, extracts `wrapper.node`/`libbugly.so`/`libcrbase.so`, and writes `module.json`.
- CI workflow, contributing, security, conduct, notices and issue templates.
- Isolated native worker mode (`--worker-isolation`) with dedicated IPC descriptors, bounded admission, crash/OOM/timeout isolation and no replay of ambiguous requests.

- Added `PCClient.Disconnect` / `AndroidBot.Disconnect` (and `androidlogin.Client.Disconnect`): stop local background work and close the transport without `PreOffline`/`UnRegister`, preserving saved session credentials for `Login` to resume; CLI adds `-exit-mode disconnect|offline` with `disconnect` as the default normal exit.

### Changed

- Module imports and command names migrated from upstream legacy naming to gooq naming.
- Default native profile remains `3.2.19-39038`; only the pinned native backend is supported.
- Removed pure/bare-loader signing: pure backend, providers, CLI `pure` format/backend, fixture build tag, HTTP scope header, live-plan kind and related tests/docs.

### Security

- Native worker protocol uses Linux inherited fd3/fd4; native stdout/stderr are isolated from IPC.
- Sanitizer/fault/backpressure and real Linux worker recovery evidence retained in project handoff.
