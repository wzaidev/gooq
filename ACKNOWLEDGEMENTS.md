# Acknowledgements

gooq and the GOOQ Signer Standard 1.0 build on the work of several open-source and community projects. Thank you to their authors, maintainers and contributors.

This page is informational. It does not alter any license terms. Legally binding notices and license texts are in [`NOTICE.md`](NOTICE.md), [`LICENSE`](LICENSE), [`AI-USE-NOTICE.md`](AI-USE-NOTICE.md) and [`signer/native/LICENSE`](signer/native/LICENSE). Project names and trademarks belong to their respective owners; acknowledgement does not imply endorsement or affiliation.

## Core protocol and API foundations

### Acidify

- **Contribution**: Protocol and API structure, PC/Android protocol models, signing flows, packet/TLV/struct model, service inventory across system/friend/group/message/file/media/Web/Highway/Dataline domains, entities, events and client behavior.
- **License**: GPL-3.0. GPL source remains under its original terms; the combined gooq distribution is AGPL-3.0-only as permitted by AGPL-3.0 section 13. See `NOTICE.md`.

### SnowLuma

- **Contribution**: Extension service interfaces (including OIDB helper interfaces), Web/Highway/Dataline/message extension models, identity/event-bus/pipeline structures, protocol fixtures and media integration work.
- **License/notices**: SnowLuma-derived extension interfaces retain their original notices and licenses as recorded in `NOTICE.md`.

### NeoLuna

- **Contribution**: Native signing bridge/shim design, pinned native module verification and loading approach, legacy signer contract, local deployment and host-hardening practice, and isolated worker direction. `signer/native/native.c` is taken from NeoLuna's native signer implementation and carries AGPL-3.0-only in `signer/native/LICENSE`.
- **License**: AGPL-3.0-only for that native shim file.

### SignServer by Moew72

- **Contribution**: Original basis for `signer/native/native.c`, the C bridge that lets the official QQ module's signing entry point be called from the Go signer/worker process without attaching to or injecting into a running QQ process.
- **License**: AGPL-3.0-only as preserved in `signer/native/LICENSE`.

## Official module and verification references

### Tencent QQ official client module

- gooq verifies and loads the unmodified official `wrapper.node` and its companion dependencies against pinned SHA-256 hashes and entry offsets for profiles `3.2.19-39038`, `3.2.35-54395` and `3.2.36-55123`.
- gooq does not inject into, hook, read memory from or redistribute the QQ client process. Users must obtain the official module from their own licensed client installation.

### QQ-Linux community package (soloxiaoye2022)

- The community-packaged official Linux QQ RPM release was used to reproduce the `3.2.35-54395` module profile during local acceptance and hash verification. See `docs/local-signer-acceptance.md` for recorded evidence.

## Additional signing implementation reference

### ntqq-sign-server (Micuks)

- **Contribution**: Self-hosted native signer implementation used as a reference for evaluating call-layer signing performance, native-call serialization and compatibility HTTP endpoints. Its legacy 32-byte hybrid/pure-cipher cache was evaluated and intentionally not adopted; see `docs/ntqq-sign-server-evaluation.md`.
- **License**: AGPL-3.0.

## Additional protocol implementation reference

### waylay-qq-bridge (Micuks)

- **Contribution**: Pure-JS NTQQ protocol stack used as a reference for transport receive buffering, reconnect push-dedup handling and durable `msgId ↔ sequence` metadata indexing; the decompression and transport hardening findings fed the GOOQ signer/transport review, and the metadata index design was adapted as `message.MetaStore`. See `docs/waylay-qq-bridge-evaluation.md`.
- **License**: Apache-2.0.

## Tooling and ecosystem

- **Go standard library and toolchain** — the implementation and tests use pure Go dependencies only (plus cgo for the Linux native shim).
- **VitePress / Vue / Node.js** — the documentation site in `website/`.
- **GitHub Actions / GitHub Pages / GitHub CLI** — CI, Pages deployment, release automation and repository operations.
- **FFmpeg / ffprobe / NTSilk and SnowLuma media work** — referenced in media codec/transcoding integration and acceptance notes; those components remain under their own licenses and are not bundled as Go module dependencies.

## Protocol research and community

- Thanks to all upstream protocol researchers, documentation authors, test-fixture contributors and issue reporters whose public work made a pure-protocol Go implementation and a fail-closed signing standard possible.
- Thanks to the gooq contributors and users who review security boundaries, test failure paths and keep the QQ-acceptance claims honest.

## How to add an acknowledgement

If you believe a project or contributor should be acknowledged, please open a focused pull request or issue with the project name, contribution area and license/notice information. Do not add third-party binaries, session files or secrets to the repository.
