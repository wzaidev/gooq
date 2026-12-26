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
- CI workflow, contributing, security, conduct, notices and issue templates.
- Isolated native worker mode (`--worker-isolation`) with dedicated IPC descriptors, bounded admission, crash/OOM/timeout isolation and no replay of ambiguous requests.

### Changed

- Module imports and command names migrated from upstream legacy naming to gooq naming.
- Default native profile remains `3.2.19-39038`; only the pinned native backend is supported.
- Removed pure/bare-loader signing: pure backend, providers, CLI `pure` format/backend, fixture build tag, HTTP scope header, live-plan kind and related tests/docs.

### Security

- Native worker protocol uses Linux inherited fd3/fd4; native stdout/stderr are isolated from IPC.
- Sanitizer/fault/backpressure and real Linux worker recovery evidence retained in project handoff.
