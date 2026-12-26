# Changelog

## [Unreleased]

### Added

- Unified project identity `github.com/wzaidev/gooq`; PC and Android remain in one module and repository.
- Top-level `gooq` facade for PC and Android constructors.
- Pinned native profile `3.2.36-55123` for official `wrapper.node`.
- GOOQ Signer Protocol 1.0 specification in `spec/signer/`.
- VitePress documentation site and GitHub Pages workflow.
- GOOQ Signer Interface Format 1.0 (`/gooq/v1/health`, `/gooq/v1/sign`) and GOOQ Signer Protocol 1.0 semantics (lifecycle, delivery/retry classification, worker generations, conformance), with `GooqSignerProvider` and `cmd/gooq -sign-format gooq-v1`.
- CI workflow, contributing, security, conduct, notices and issue templates.
- Isolated native worker mode (`--worker-isolation`) with dedicated IPC descriptors, bounded admission, crash/OOM/timeout isolation and no replay of ambiguous requests.

### Changed

- Module imports and command names migrated from upstream legacy naming to gooq naming.
- Default native profile remains `3.2.19-39038`; pure compatibility remains scoped to `3.2.35-54395`.

### Security

- Native worker protocol uses Linux inherited fd3/fd4; native stdout/stderr are isolated from IPC.
- Sanitizer/fault/backpressure and real Linux worker recovery evidence retained in project handoff.
