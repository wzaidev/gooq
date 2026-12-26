# gooq

**gooq** is a pure-protocol Go library for QQ PC and Android clients. It never injects into, hooks, or inspects a running QQ process. PC and Android keep separate protocol adapters where required, but live in one module, one release, one documentation site and one signing standard.

[![Go](https://img.shields.io/badge/Go-1.25%2B-00ADD8?logo=go)](go.mod)
[![License](https://img.shields.io/badge/License-AGPL--3.0--only-blue.svg)](LICENSE)
[![Docs](https://img.shields.io/badge/docs-VitePress-green)](website/)

> Offline tests and protocol implementation are not proof that QQ accepts a login, message, media upload or signature. Real acceptance requires dedicated accounts and manual verification.

## Why gooq

- **PC + Android together** — differing wire behavior is isolated in adapters, not split into separate projects.
- **Pure network protocol** — no QQ process discovery, DLL injection, hooks or memory access.
- **Fail-closed signing** — authenticated signer service, pinned module hashes and explicit profile selection.
- **Operationally mature** — isolated native worker mode, bounded queues, sanitizer/fault tests and sanitized evidence.
- **Easy facade** — import `github.com/wzaidev/gooq` for the common PC/Android constructors, or use subpackages directly.

## Install

```bash
go get github.com/wzaidev/gooq
```

Requires Go 1.25 or newer. The library uses only the Go standard library.

## Quick start

```go
package main

import (
    "context"

    "github.com/wzaidev/gooq"
    "github.com/wzaidev/gooq/common"
    "github.com/wzaidev/gooq/common/sign"
)

func main() {
    session, _ := common.EmptySessionStore()
    provider, _ := sign.NewLagrangeUrlSignProvider(
        "http://127.0.0.1:8080", "<token>", 10001, "<32-hex-guid>",
        "V1_LNX_NQ_3.2.35_54395_GW_B",
    )
    bot, err := gooq.NewPC(context.Background(), common.AppInfoLinux54395, session, provider, gooq.PCOptions{})
    if err != nil {
        panic(err)
    }
    defer bot.Offline(context.Background())
    _ = bot // Start/Login/Dispatcher/messages are on PCClient; see docs.
}
```

Android uses the same module:

```go
bot, err := gooq.NewAndroidBot(ctx, android.AppInfoAndroidPhone, session, provider, gooq.AndroidOptions{})
```

See the documentation site for full login, event, messaging, media and acceptance guides.

## Commands

```bash
go run ./cmd/gooq -app linux-54395 -session session.json -sign-url http://127.0.0.1:8080 -sign-format lagrange-v2
go run ./cmd/gooq-android -app phone -uin 10001 -session android-session.json -sign-url http://127.0.0.1:8080
go run ./cmd/gooq-signer -directory /path/to/module -version 3.2.35-54395 -token-file signer.token --listen 127.0.0.1:8080
go run ./cmd/gooq-acceptance -plan plan.json
```

`gooq-signer` supports pinned native profiles `3.2.19-39038`, `3.2.35-54395`, `3.2.36-55123`. An isolated child worker is available with `--worker-isolation`.

## Signer standard

Read [`spec/signer/gooq-signer-protocol-v1.md`](spec/signer/gooq-signer-protocol-v1.md). It defines authentication, profile validation, error semantics, retry rules and the recommended isolated-worker deployment. The checked-in `cmd/gooq-signer` implements the secured Lagrange V2 profile; research/bare-loader modes are scope-marked and rejected for real sessions.

## Documentation

- Source: [`docs/`](docs/)
- VitePress site: [`website/`](website/)
- Build locally: `cd website && npm ci && npm run docs:build`
- GitHub Pages workflow: `.github/workflows/pages.yml`

## Releases

Pushing a version tag such as `v0.1.0` runs the release workflow: it verifies formatting, tests, Race and vet, builds `gooq`, `gooq-android`, `gooq-signer` and `gooq-acceptance` for Linux, Windows and macOS, and publishes the archives with SHA-256 files on the GitHub Release.

```bash
git tag -a v0.1.0 -m "v0.1.0"
git push origin v0.1.0
```

Tags with a prerelease suffix such as `v0.1.0-beta.1` are published as prereleases. Linux amd64 `gooq-signer` keeps the cgo native backend available; other platform archives use fail-closed cgo-disabled builds.

## Development

```bash
go test ./...
go test -race ./...
go vet ./...
cd website && npm ci && npm run docs:build
```

See [`CONTRIBUTING.md`](CONTRIBUTING.md), [`SECURITY.md`](SECURITY.md), [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md), and [`CHANGELOG.md`](CHANGELOG.md).

## License

AGPL-3.0-only. Upstream notices (Acidify GPL-3.0, native shim AGPL-3.0-only, SnowLuma-derived interfaces) are recorded in [`NOTICE.md`](NOTICE.md). The maintainers' separate, non-binding request concerning excluded AI laboratories is in [`AI-USE-NOTICE.md`](AI-USE-NOTICE.md); it is not an extra license condition.
