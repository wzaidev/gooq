# Contributing to gooq

## Scope

gooq is one repository and one Go module for PC and Android protocols. Protocol adapters may live in separate packages, but new PC/Android functionality must not be split into separate repositories. Never add process discovery, injection, hooks, memory reading of QQ, fake signing, fake login or synthetic server-acceptance evidence.

## Development setup

- Go 1.25+ (CI and current development use Go 1.27.x)
- Node.js 22+ for the VitePress site
- Optional Linux x86-64 + GCC for native signer integration tests

```bash
go test ./...
go test -race ./...
go vet ./...
gofmt -l .
cd website && npm ci && npm run docs:build
```

Native module binaries, session JSON, signer tokens and `.exe` artifacts must never be committed.

## Pull requests

1. Keep changes focused and explain compatibility impact.
2. Add/adjust tests for behavior changes; security and failure paths require negative tests.
3. Update docs and `CHANGELOG.md` for user-visible changes.
4. Preserve upstream notices and AGPL-3.0-only licensing.
5. Sign-off commits (`git commit -s`) if you can.

## Signer/profile changes

A new official QQ profile requires:

- official package URL and SHA-256;
- `wrapper.node` SHA-256 and dependency SHA-256 values;
- independently verified entry offset;
- explicit profile constant without silently changing defaults;
- native/worker integration evidence or a clearly marked unverified profile.

Never fill unknown offsets/hashes from guesses. Do not relax fail-closed signing or add automatic unsigned fallback.

## Security reports

Do not open public issues for vulnerabilities. Follow [SECURITY.md](SECURITY.md).

## License

By contributing you agree your contribution is distributed under AGPL-3.0-only and you have the right to submit it. Existing upstream files remain under their original GPL/AGPL terms; see [NOTICE.md](NOTICE.md).
