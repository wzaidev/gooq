# Security Policy

## Reporting a vulnerability

Please report vulnerabilities privately through GitHub Security Advisories on `wzaidev/gooq` rather than opening a public issue. Include affected version/commit, impact, reproduction details and whether secrets or QQ sessions may be exposed. Do not attach real session files, tokens, passwords or private messages.

## Hard security rules

- Do not inject into, hook, or inspect a running QQ process.
- Do not commit tokens, credentials, session files or official QQ module binaries.
- Signer HTTP defaults to authenticated loopback only. TLS or trusted loopback is required.
- Native module and dependencies must be hash-verified before `dlopen`.
- Signing failures must remain fail-closed; never add implicit unsigned fallback for live clients.
- After a request may have reached a signer worker/native call, crashes, timeouts and disconnects are ambiguous and must never be automatically replayed.
- Pure/bare-loader signing has been removed. Only a verified pinned native module (in-process or isolated worker) may produce signatures; any alternative or unsigned backend must be rejected.

## Supported versions

Security fixes target the `main` branch. Older commits and custom forks may contain historical signing or lifecycle defects; cherry-pick fixes rather than assuming an old snapshot is supported.

## Known boundaries

Offline tests, health checks, module hashes and 48-byte signature shapes do not prove QQ server acceptance or host sandbox effectiveness. Production deployments need dedicated accounts, loopback-only transport, a dedicated OS account, core/swap/ptrace protection and current runtime verification.
