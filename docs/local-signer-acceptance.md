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

## Pure signing removal (2026-12-26)

The pure/bare-loader signing backend, providers, CLI formats, fixture build tag, HTTP scope header and live-plan kind described in earlier revisions of this document were removed. The repository now supports only the pinned native backend (in-process or `--worker-isolation`). Earlier pure differential evidence is historical and no longer corresponds to any shipped code path.
