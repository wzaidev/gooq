# GOOQ Signer Protocol 1.0

Status: **Recommended standard (v1.0)**. This document specifies the wire contract between gooq clients and a signing service. The checked-in `cmd/gooq-signer` Lagrange V2 endpoint is the reference deployment; optional metadata fields below are forward-compatible additions.

## 1. Goals

A compliant signer MUST:

1. Produce signatures only from an authorized, hash-verified official signer module or explicitly scoped research backend; never synthesize fake signatures.
2. Keep client credentials, packet bodies, signatures and signer tokens out of logs.
3. Fail closed on missing/ambiguous input, version mismatch and backend errors; never silently fall back to unsigned.
4. Serialize access to process-global native state and isolate crashes from the HTTP frontend where supported.
5. Distinguish definite pre-send rejection from a request that may have reached the signer backend. Automatic replay of an ambiguous signing computation is forbidden.
6. Report `/health` as readiness only; health NEVER proves QQ server acceptance.

## 2. Transport and authentication

- Transport MUST be TLS, or plain HTTP only on a trusted loopback address (`127.0.0.1`, `::1`).
- All endpoints require exactly one `Authorization: Bearer <token>` header. Tokens MUST be at least 32 random bytes (64 lowercase hex in the reference server), kept in `0600` files or an environment secret, never command-line arguments or URLs.
- Redirects MUST NOT be followed. Unknown paths/queries and transfer/content encodings are rejected.
- The server MUST bind loopback by default and MUST NOT expose a public listener without an explicit reverse proxy/authentication boundary.

## 3. Endpoints

### 3.1 `GET /health`

Returns `200` when ready and `503` when not ready:

```json
{"ready":true,"version":"3.2.35-54395","module_sha256":"<64 hex>","signature_validity":"NOT_VERIFIED_WITH_QQ"}
```

The body MUST include `signature_validity: "NOT_VERIFIED_WITH_QQ"` unless independent QQ acceptance evidence is published for that exact profile. For non-Linux/research/worker backends, failure must be `503` with `ready:false`.

### 3.2 `POST /api/sign/sec-sign` — Lagrange V2

Request (exact keys; lowercase hex body; bounded to 1 MiB decoded):

```json
{"command":"wtlogin.login","seq":1,"body":"00ff10","uin":10001,"guid":"<32 hex>","qua":"V1_LNX_NQ_3.2.35_54395_GW_B"}
```

Success (`200`):

```json
{"code":0,"message":"ok","version":"3.2.35-54395","value":{"sec_sign":"<hex>","sec_token":"<hex>","sec_extra":"<hex>"}}
```

Rules:

- `version` in the response MUST exactly match the QUA-encoded profile and server profile.
- `sec_sign` MUST be non-empty; `sec_token` and `sec_extra` MUST be present strings (empty is explicit, not absent).
- Dependency/module hashes MUST be verified before the process opens the native module; the service MUST NOT auto-detect an unverified entry offset in production.

### 3.3 `POST /` — Lagrange Legacy v1

Request `{"cmd":"...","seq":1,"src":"<hex>"}`; response `{"version":"...","value":{"sign":"...","token":"...","extra":"..."}}`. Use only for legacy clients; new integrations SHOULD use V2.

### 3.4 Optional discovery metadata

Signer implementations SHOULD expose a `GET /api/sign/metadata` (or advertise via `/health`) with:

```json
{"protocol":"gooq-signer/1.0","profiles":[{"version":"3.2.35-54395","module_sha256":"...","scope":"native-worker","signature_validity":"NOT_VERIFIED_WITH_QQ"}],"retry":{"busy":"new-request-only","ambiguous":"never"}}
```

This endpoint is optional and informative; clients MUST still validate the actual signing response.

## 4. Error model

All errors return JSON with a symbolic `error` and no request bytes, native error text, stack traces or secrets.

| HTTP | symbolic code | meaning | client action |
|---:|---|---|---|
| 400 | `SIGNING_REQUEST_REJECTED` | invalid request, backend failure, or post-send ambiguity | do not auto-retry; surface fail-closed error |
| 401 | `UNAUTHORIZED` | missing/duplicate/wrong Bearer token | fix credentials |
| 404 | `NOT_FOUND` | wrong route/query | fix configuration |
| 503 | `SIGNER_BUSY` | definite pre-send admission rejection | optional bounded retry by caller as a **new** request |
| 503 | `SIGNER_UNAVAILABLE` | definite pre-send startup/closed state | recover service; optional new request |
| 503 | `ready:false` (health) | not ready | do not send signing traffic |

Clients MUST NOT retry a timeout, disconnect or 400 after request bytes may have left the client. Each retry MUST allocate a fresh sequence/request ID; replaying a previous signing request is prohibited.

## 5. Backends and scope

- Production default MUST be `native` with pinned SHA-256/offset/dependency manifest. Existing profiles: `3.2.19-39038`, `3.2.35-54395`, `3.2.36-55123`.
- `native --worker-isolation` is recommended: parent handles HTTP/auth; child runs only the verified native module with dedicated IPC descriptors and bounded queue. One in-flight call per worker; worker crash/timeout retires that generation without replay.
- `pure` is explicit experimental bare-loader research scope only. Its responses MUST carry a scope marker (`X-Acidify-Bare-Loader-Only` in current server) and clients MUST reject it for real QQ sessions.
- Signing must remain one-at-a-time per process unless a multi-worker profile has independent QQ acceptance evidence.

## 6. Client integration checklist

1. Load token from protected file/env, never logs/URLs.
2. Validate profile/QUA, status, JSON shape, lengths and explicit empty fields.
3. Enforce bounded retry only for definite pre-send 503, using fresh sequence.
4. Treat signature validity as unknown until dedicated QQ acceptance; never use health/48-byte length as acceptance.
5. Run signer loopback-only, under a dedicated account, with module files read-only and `MemorySwapMax=0`, `LimitCORE=0`, no network for workers where host policy supports it.

## 7. Threat model and non-goals

The protocol does not make signature bytes secret or prevent a compromised client from sending them. It does not replace TLS, OS account isolation, process sandboxing, secret hygiene, or QQ server policy verification. No standard can guarantee that an untrusted client honors no-retry rules; compliant SDKs implement those rules in code.
