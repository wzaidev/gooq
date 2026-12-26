# GOOQ Signer Standard 1.0

GOOQ Signer Standard 1.0 is **one standard made of two normative parts that are always used together**:

| Part | Identifier | Normative document | Scope |
|---|---|---|---|
| **Interface Format 1.0** | `gooq-signer-http/1` | [`gooq-signer-interface-v1.md`](gooq-signer-interface-v1.md) | The new HTTP/JSON wire format: `/gooq/v1/health`, `/gooq/v1/sign`, exact objects, types, field constraints, headers, limits, status codes, error envelope registry, compatibility adapters, interface conformance and test vectors. |
| **Protocol 1.0** | `gooq-signer/1.0` | [`gooq-signer-protocol-v1.md`](gooq-signer-protocol-v1.md) | Behavior: server/client/worker lifecycle, operation/attempt model, request identity and fresh sequence, pre-send vs post-send boundary, outcome classification, retry prohibition, worker generations, cancellation/timeouts, readiness, shutdown, security, threat model, protocol conformance and test matrix. |

A server or client cannot claim GOOQ Signer Standard 1.0 support by implementing only one document. The interface defines what is exchanged; the protocol defines how it behaves, fails, retries and is fenced.

The website renders the same material in Chinese:

- [标准总览 / Standard overview](../../website/reference/signer-standard.md)
- [接口格式 1.0](../../website/reference/signer-interface.md)
- [协议 1.0](../../website/reference/signer-protocol.md)
- [致谢 / Acknowledgements](../../website/reference/acknowledgements.md)

---

## 1. What is new

- **New routes**: only `/gooq/v1/health` and `/gooq/v1/sign` belong to the standard. Legacy `/health`, `/api/sign/sec-sign` and `/` remain compatibility adapters and are not part of the standard.
- **New exact wire format**: every v1 object has a closed key set; duplicate/unknown keys, `null` required fields, wrong JSON types, uppercase/odd-length hex, trailing JSON data, query strings, chunked bodies and oversize bodies are rejected before signing.
- **New outcome classification**: every signing error envelope has `code`, `category`, `retryable` and `delivery`. `delivery:"not_sent"` is a server guarantee that no backend signing computation was attempted; `delivery:"unknown"` is ambiguous and MUST NOT be auto-replayed.
- **New attempt identity**: `request_id` is correlation only (never an idempotency key); every attempt and every retry uses a fresh ID and fresh packet sequence.
- **Explicit post-send boundary**: worker cancellation/timeout/crash/OOM after a request frame write is ambiguous (`500 SIGNER_OUTCOME_UNKNOWN/unknown`), retires the worker generation and is never replayed.
- **No pure/bare-loader signing**: the research pure backend, providers, CLI formats, fixture build tag, HTTP scope header and live-plan kind were removed. Only a pinned, hash-verified native module (in-process or isolated native worker) may sign.
- **QQ acceptance boundary**: `signature_validity` remains `NOT_VERIFIED_WITH_QQ` until independent evidence for the exact profile exists; health `ready:true` is local capability only.

---

## 2. Endpoint summary

| Method | Path | Auth | Result |
|---|---|---|---|
| `GET` | `/gooq/v1/health` | exactly one `Authorization: Bearer <token>` | `200` health doc `ready:true`; `503` health doc `ready:false`; `401/404` v1 error envelope |
| `POST` | `/gooq/v1/sign` | exactly one `Authorization: Bearer <token>` | `200 signed`; `400 INVALID_REQUEST`; `401 UNAUTHORIZED`; `404 NOT_FOUND`; `408 REQUEST_ABORTED`; `500 SIGNER_OUTCOME_UNKNOWN`; `503 SIGNER_BUSY`; `503 SIGNER_UNAVAILABLE` |

Limits: `max_packet_bytes = 1048576`, `max_request_bytes = 2101248`, request ID 1–128 chars, command 1–256 ASCII bytes, signature `1..255` bytes, token/extra `0..255` bytes, reference client response body bound 1 MiB.

---

## 3. Reading order

1. **New integrator** → protocol §1–§7 (definitions, lifecycle, client state machine, outcome/retry), then interface §4–§6 (headers, strict JSON, endpoint schemas), then protocol §8–§9 (handlers/workers/cancellation), then interface §13 and protocol §15 (conformance vectors).
2. **Server operator** → protocol §4, §10, §11, §13, §14 (lifecycle, readiness, shutdown, deployment/security, threat model), interface §7–§9, §11 (limits, pipeline, legacy boundaries), plus `website/guide/signing.md`.
3. **SDK implementer** → interface §4.5, §6, §10, §13.2 and protocol §5–§7, §9, §15.2–§15.3.
4. **Reviewer/auditor** → interface §13.1, protocol §15.1–§15.3, reference map interface §14 and protocol §17, then tests listed in protocol §15.4.

---

## 4. Version and capability matrix

| Identifier | Value | Carried in |
|---|---|---|
| Protocol version | `gooq-signer/1.0` | Request/response/error bodies, health `protocol` |
| Interface version | `gooq-signer-http/1` | Health `interface` |
| API major path | `/gooq/v1/` | `/gooq/v1/health`, `/gooq/v1/sign` |
| Request ID syntax | `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$` | `request_id` |
| Delivery classes | `not_sent`, `unknown` | signing error envelope |
| Retryable | boolean; `true` only with `not_sent` | signing error envelope |
| Error categories | `client`, `authentication`, `routing`, `transport`, `admission`, `backend`, `lifecycle` | signing error envelope |

V1 objects are closed sets: any new field/route/status requires `/gooq/v2/` and new identifiers. Clients MUST NOT silently downgrade to legacy endpoints.

---

## 5. Outcome summary

| Observation | Class | Automatic retry |
|---|---|---|
| `200 signed` exact schema validated | signed | n/a |
| Valid error envelope `delivery:"not_sent"` at `400/401/404/408` | definite rejection | No |
| Valid `503 SIGNER_BUSY`/`SIGNER_UNAVAILABLE` `not_sent retryable:true` | definite pre-send rejection | MAY retry ONLY as new attempt (new `request_id`, fresh sequence), bounded backoff+jitter |
| Valid `500 SIGNER_OUTCOME_UNKNOWN` `delivery:"unknown"` | unknown | NEVER |
| Redirect / transport / timeout / disconnect / malformed or contradictory response / invalid error envelope | unknown | NEVER |

`retryable:true` NEVER means replay the same request.

---

## 6. Implementation map

- **Server**: `signer.NewHandler` serves `/gooq/v1/*` plus legacy adapters; `cmd/gooq-signer` runs pinned native backend, optional `--worker-isolation`.
- **Client**: `sign.NewGooqSignerProvider` returns `*sign.GooqSignerError`; `errors.Is(err, sign.ErrOutcomeUnknown)` identifies ambiguous outcomes. `cmd/gooq -sign-format gooq-v1` (default) uses it with token from `-sign-token-file` or `GOOQ_SIGN_TOKEN`.
- **Specs/tests**: `signer/handler_v1_test.go`, `common/sign/gooq_signer_provider_test.go`, `signer/worker_*_test.go`, `cmd/gooq*/main_test.go`, `internal/livetest/*_test.go`.

---

## 7. Relationship to upstream projects

The standard is authored for gooq, but the repository's protocol research, native signing integration and deployment lessons build on prior community projects. See [`ACKNOWLEDGEMENTS.md`](../../ACKNOWLEDGEMENTS.md) and [`NOTICE.md`](../../NOTICE.md) for project acknowledgements and license notices. Acknowledgements do not imply endorsement and do not modify license obligations.
