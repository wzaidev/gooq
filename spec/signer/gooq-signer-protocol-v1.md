# GOOQ Signer Protocol 1.0

Status: **Normative new protocol standard (v1.0)**.

This document defines the **GOOQ Signer Protocol 1.0** (`gooq-signer/1.0`): the behavioral protocol between a gooq client and a signing service. It is separate from the wire format in [GOOQ Signer Interface Format 1.0](gooq-signer-interface-v1.md) (`gooq-signer-http/1`).

- The **interface format** answers *what bytes are exchanged*: routes, JSON objects, fields, hex constraints, headers, limits and error envelopes.
- This **protocol** answers *how the exchange behaves*: lifecycle, request identity, pre-send vs ambiguous outcomes, retry prohibition, worker generations, cancellation, readiness, shutdown and conformance.

A compliant implementation needs both documents. Neither document alone is a complete standard.

Normative key words **MUST**, **MUST NOT**, **SHOULD**, **MAY** are used as defined in RFC 2119/8174.

---

## 1. Scope and non-goals

### 1.1 In scope

- Authenticated loopback/TLS signing service lifecycle.
- Client prepare/send/classify/retry rules.
- Definite pre-send failure vs ambiguous backend outcome.
- Relationship between HTTP frontend, native/pure backend and isolated worker generations.
- Readiness/discovery semantics and the QQ-acceptance boundary.
- Secret hygiene, redaction, shutdown/drain and deployment/security requirements.
- Client/server conformance levels.

### 1.2 Out of scope

- The exact packet command semantics or QQ server acceptance. A valid signature is not proof that QQ will accept a login, message, media upload or renewal.
- A specific native module loader implementation beyond the pinned profile/identity rules.
- General-purpose load balancing or multi-tenant identity management. The reference service is a single-profile loopback service.
- Making signature bytes secret from a compromised client.
- Replacing TLS, OS account isolation, process sandboxing, module file permissions or QQ server policy verification.

### 1.3 Relationship to legacy endpoints

The reference server also hosts legacy V2 (`POST /api/sign/sec-sign`), legacy v1 (`POST /`) and legacy health (`GET /health`). They are compatibility adapters, not part of GOOQ Signer Protocol 1.0. A GOOQ v1 client MUST use `/gooq/v1/health` and `/gooq/v1/sign` and MUST NOT silently downgrade when those endpoints are unavailable.

---

## 2. Roles and trust boundaries

```text
+-------------------+        HTTPS / loopback HTTP         +-------------------------+
| gooq client / SDK |  Authorization + JSON v1 interface  | GOOQ signer HTTP parent |
|                   | <---------------------------------> | auth + validation       |
+-------------------+                                     +------------+------------+
                                                                       |
                                                         admission / queue / lifecycle
                                                                       |
                                                   +-------------------+-------------------+
                                                   |                                       |
                                        in-process native backend             isolated worker backend
                                        (process-global module)               (child process, dedicated IPC)
```

- **Client**: chooses profile/QUA, creates a fresh `request_id` and fresh `sequence`, sends the exact v1 request, validates the response and classifies the outcome.
- **HTTP parent**: performs authentication, exact JSON validation, forwarding and response shaping. It never invents signatures.
- **Backend**: either an in-process native backend (serialized access to process-global module state), an isolated worker backend, or an explicitly scoped research backend. Only a verified official module may produce signatures for real sessions.
- **Worker**: a child process that opens the verified native module and executes one signing computation at a time over dedicated IPC descriptors. The worker has no bearer token and no HTTP listener.
- **QQ server**: external acceptance boundary; readiness and synthetic tests do not prove acceptance.

---

## 3. Lifecycle model

### 3.1 Server lifecycle

```text
STARTING ──profile/module verification──> READY ──admission/busy──> READY (busy errors)
    │                                      │
    │ verification/startup failure         ├──draining/close──> DRAINING ──> CLOSED
    └──────────────> FAILED/CLOSED         └──worker lost──────> READY (next admitted request
                                                                 starts fresh generation)
```

Requirements:

1. Before listening/readiness, the server MUST verify the selected pinned profile, module SHA-256 and dependency manifest hashes. Unverified or mismatched profile/module MUST NOT become ready.
2. The default profile is the pinned `native` profile. The reference profiles are `3.2.19-39038`, `3.2.35-54395`, and `3.2.36-55123`; selection is explicit, never auto-detected from an unknown offset in production.
3. `GET /gooq/v1/health` MUST report `ready:true` only when the service and backend can attempt a new signing request; a not-ready service MUST return HTTP 503 with `ready:false` and MUST NOT invite signing traffic.
4. `ready:true` is readiness, not QQ acceptance. `profile.signature_validity` MUST remain `NOT_VERIFIED_WITH_QQ` unless independent QQ acceptance evidence is published for that exact profile.
5. While draining/closed, the server MUST reject new requests before backend delivery with `503 SIGNER_UNAVAILABLE` (`delivery:"not_sent"`, `retryable:true`) or close the listener. In-flight requests MUST finish or be classified per §5/§6; forced termination is ambiguous.
6. A server MUST NOT report a different profile than the one whose module was hash-verified.

### 3.2 Client lifecycle

```text
DISCOVER ──health ready/profile matches──> READY
   │                                           │
   │ health 503/not ready                      │ build fresh attempt
   │ or profile mismatch                       ▼
   └──────────────> FAIL_CLOSED             SIGNING ──200 signed──> VALIDATED -> success
                                                │
                                                ├──error delivery=not_sent──> DEFINITE_REJECTION
                                                │        (retry only if retryable=true, as NEW attempt)
                                                │
                                                ├──error delivery=unknown───> OUTCOME_UNKNOWN
                                                │        (fail closed; never auto-retry)
                                                │
                                                └──transport/timeout/redirect/malformed──> OUTCOME_UNKNOWN
```

1. **DISCOVER**: call `GET /gooq/v1/health` with the configured token. Validate `protocol`, `interface`, `ready`, `profile.version`, `profile.module_sha256`, `signature_validity`, limits and capabilities.
2. A not-ready health response or profile/hash mismatch MUST fail closed; the client MUST NOT send `/gooq/v1/sign` based on a mismatched or not-ready service. A caller may retry discovery later as a new operation.
3. **READY → SIGNING**: generate a new unique `request_id` (for example a random UUIDv4) and use a fresh QQ packet sequence for the attempt. Build the exact interface request.
4. **VALIDATED**: on `200 signed`, validate every response field strictly (interface §4.1). Return the signature to the caller only after all checks pass.
5. **DEFINITE_REJECTION**: `delivery:"not_sent"` errors mean no backend computation was attempted. The caller may correct input/configuration and create a new attempt; only `retryable:true` allows automatic bounded retry as a **new** attempt.
6. **OUTCOME_UNKNOWN**: any `delivery:"unknown"` error, transport error, timeout, disconnect, redirect or malformed/contradictory response means the request may have reached the signer backend. Fail closed and never replay automatically.

---

## 4. Request identity, sequences and profile binding

### 4.1 Request ID

- `request_id` is a **correlation identifier**, not an idempotency key. The server does not cache results by it and does not guarantee duplicate detection.
- Each new signing attempt MUST use a new `request_id`. Reusing a `request_id` for a retry or replay is forbidden.
- The server MUST echo a syntactically valid `request_id` in the signing response and in error envelopes when it could be parsed. When no valid ID could be parsed, the error envelope uses `""`.
- The client MUST verify that a success response echoes its exact `request_id`. A mismatch is an invalid response → outcome unknown.
- Request IDs MUST match `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`.

### 4.2 Sequence

- `packet.sequence` is a signed 32-bit QQ/SSO sequence value.
- A client MUST allocate a fresh sequence for every new signing attempt (including retries allowed after `503 SIGNER_BUSY` / `SIGNER_UNAVAILABLE` and after any new request following a definite rejection).
- The server MUST NOT replay, re-sign or retry an old sequence or body. Each accepted request invokes the backend once.
- `sequence` is part of the signer input; callers MUST NOT reuse an old contract body with a new signature or vice versa.

### 4.3 Profile/QUA binding

- `profile` MUST equal the active server profile version and the version encoded in `client.qua`.
- The server MUST validate both before calling the backend. A mismatch is `400 INVALID_REQUEST` (`not_sent`).
- The reference implementation supports pinned Linux PC QUAs and rejects QUAs whose version does not match the active profile.
- A client MUST validate the response profile version and module hash match its expected profile (module hash from health / configured pin) before accepting a signature.

---

## 5. Outcome model and classification

Every signing attempt has exactly one of three outcome classes.

### 5.1 Signed

- HTTP `200`, `status:"signed"`, valid exact success envelope.
- All response fields, request ID echo, profile metadata, `signature_validity` and signature/token/extra hex constraints validated.
- Outcome: **signed**. The signature may still be rejected by QQ; acceptance is external.

### 5.2 Definite rejection / not sent

- Valid GOOQ error envelope with `delivery:"not_sent"`.
- Guaranteed by the server that the request was rejected before backend signing execution (authentication, validation, routing, pre-send cancellation, admission busy, closed/unavailable backend).
- Outcome: **not sent**. It is safe to report failure without ambiguity.
- Automatic retry is allowed ONLY when `retryable:true` (`SIGNER_BUSY`, `SIGNER_UNAVAILABLE`) and only as a brand-new attempt with a new `request_id` and fresh sequence, bounded by caller policy.

### 5.3 Outcome unknown / ambiguous

- Valid error envelope with `delivery:"unknown"` and `code:"SIGNER_OUTCOME_UNKNOWN"`; or
- Any transport error, connection reset, timeout, cancellation after request bytes may have left the client, redirect, malformed/non-JSON response, schema/request-ID mismatch, invalid signature shape, missing error envelope on non-2xx, or unexpected HTTP status.
- Outcome: **unknown**. The backend may have produced or partially produced a signature.
- The caller MUST fail closed and MUST NOT automatically replay the request. If the caller chooses to start a new signing operation, it MUST be a distinct operation with a new `request_id` and fresh sequence, and any higher-level protocol state must account for the ambiguous first attempt.

### 5.4 Mapping table

| Observation | Delivery | Automatic retry? |
|---|---|---|
| `200 signed` fully validated | signed | No (success) |
| `400 INVALID_REQUEST`, `401 UNAUTHORIZED`, `404 NOT_FOUND`, `408 REQUEST_ABORTED` | `not_sent` | No automatic retry; fix input/config or explicit new attempt |
| `503 SIGNER_BUSY` / `SIGNER_UNAVAILABLE` valid error envelope | `not_sent` | MAY retry as new attempt after bounded backoff |
| `500 SIGNER_OUTCOME_UNKNOWN` valid error envelope | `unknown` | NEVER |
| `3xx` redirect / no follow | unknown | NEVER |
| Network failure / timeout / disconnect | unknown | NEVER |
| Malformed response or invalid error envelope | unknown | NEVER |
| Backend returns invalid/empty signature shape | unknown | NEVER |
| Health `503 ready:false` | not sent (no sign attempted) | Discovery retry later as new operation |

### 5.5 Retry policy for SDKs

If a conforming SDK offers built-in retry for `SIGNER_BUSY`/`SIGNER_UNAVAILABLE`:

- Retry only when the valid error envelope has `delivery:"not_sent"` and `retryable:true`.
- Use bounded attempts (for example at most 2 retries) with exponential backoff and jitter; never tight-loop.
- Every retry MUST generate a new `request_id` and a fresh sequence; the retry is a new signing attempt, not a replay.
- Never retry `SIGNER_OUTCOME_UNKNOWN`, transport failures, redirects, malformed responses, `400`, `401`, `404` or `408` automatically.
- The SDK MUST preserve the fail-closed error to the caller when retries are exhausted.

---

## 6. Backend execution and ambiguity

### 6.1 Pre-send phases (definite not sent)

The server MUST complete these before invoking backend signing:

1. Transport/header checks and exactly-one Bearer authentication.
2. Exact JSON object/key/type/null/duplicate/geometry validation.
3. Protocol, request ID, profile, QUA, GUID, UIN, command, sequence and body hex/limits validation.
4. Readiness/profile identity check.
5. Admission into the backend (bounded queue/worker availability).
6. Pre-send cancellation check (`REQUEST_ABORTED`).

Failures in phases 1–3 map to `400/401/404` or `408` as appropriate with `delivery:"not_sent"`. Admission busy maps to `503 SIGNER_BUSY` (`not_sent`, retryable). Closed/unavailable backend before send maps to `503 SIGNER_UNAVAILABLE` (`not_sent`, retryable).

### 6.2 Post-send boundary (ambiguous)

The **post-send boundary** starts when request bytes may be delivered to the backend:

- In-process native backend: when control enters the native signing call. Native global state is non-interruptible; any failure or unverifiable output is ambiguous.
- Worker backend: when the request frame write to the worker starts. Once bytes may leave the parent, any cancellation/timeout/worker crash/protocol mismatch is ambiguous.
- Any backend failure after this boundary MUST be reported as `500 SIGNER_OUTCOME_UNKNOWN` with `delivery:"unknown"` and MUST NOT be automatically retried by the server or replayed against a new worker.

### 6.3 Worker isolation and generations

For `native --worker-isolation` (recommended for production):

1. The parent verifies module/profile/dependency hashes before spawning the worker; the worker verifies again before opening the module.
2. The worker is the **same executable** invoked with the hidden internal-worker mode. It receives no bearer token and no HTTP listener. Its stdout/stderr are isolated from IPC.
3. Dedicated inherited IPC descriptors (fd3 request, fd4 response on Linux) carry framed requests/responses with request ID, generation and sequence binding. Native debug output never shares IPC streams.
4. One request is in flight per worker. Admission is bounded (reference default capacity 2: one active plus one queued; 1–64 configurable). Full admission is definite pre-send `SIGNER_BUSY`.
5. The parent waits for a READY frame bound to expected version/module hash/PID/generation before marking the worker ready. Identity mismatch or startup failure is pre-send `SIGNER_UNAVAILABLE`.
6. After a post-send worker error/timeout/crash/OOM, the parent MUST retire that generation. A later **new** request may start a fresh generation; the retired request itself is never replayed.
7. A queued request canceled while waiting for the gate is pre-send `REQUEST_ABORTED`; once sent it becomes ambiguous if interrupted.
8. Worker idle death detected before a new request is sent is handled as pre-send generation replacement for the next new request.

### 6.4 In-process native backend

- Process-global native module state MUST be serialized one-at-a-time per process.
- The native module gets one initialization attempt per process; a failed or partially initialized attempt MUST latch failure for that process rather than retrying with another profile/offset.
- The native backend MUST verify module/dependency manifest hashes and pinned entry offset before first open; production MUST NOT auto-detect an unverified offset.
- In-process native cancellation is not promised; callers must treat a native-timeout/cancel that may have reached the native call as ambiguous.

### 6.5 Pure / bare-loader research scope

- `pure` is an explicitly experimental research scope, not a general production session backend.
- The server MUST mark all responses from a pure backend with `X-Gooq-Bare-Loader-Only: true` (v1 and legacy endpoints).
- A normal session client/provider MUST reject marked responses (`ErrPureSessionUnsupported`); only an explicitly constructed research provider may require the marker.
- Clients MUST NOT use a pure response as a real QQ session signature or claim QQ acceptance.

---

## 7. Cancellation, timeout and concurrency semantics

### 7.1 Cancellation

- Cancellation before backend admission/delivery is definite pre-send (`REQUEST_ABORTED`, `not_sent`).
- Cancellation after the post-send boundary is ambiguous; the server mapping in v1 is `SIGNER_OUTCOME_UNKNOWN` (`delivery:"unknown"`). The reference worker backend wraps post-send interruptions as ambiguous and retires the worker generation.
- Client-side timeout is not proof of non-delivery. If the client has sent bytes or cannot prove the request never left the process, it MUST treat timeout as unknown and never auto-replay.

### 7.2 Server timeouts and queueing

- Authentication/body parsing and admission MUST bound memory (`max_request_bytes`) and queue depth.
- Queue waiting before backend send MUST be cancellable and classed `not_sent`.
- Health readiness checks SHOULD be bounded (reference: 2 seconds).
- Once a request is admitted and sent, the server MUST NOT start a second backend computation for the same request.

### 7.3 Concurrency

- Single native module: serialize calls; multiple concurrent callers use bounded admission, with excess rejected `SIGNER_BUSY` rather than unbounded goroutine/queue growth.
- Multi-worker scaling is out of scope for v1 unless independent pinned/acceptance evidence exists; the v1 reference service uses one active native backend/worker generation.
- Bounded DROP_OLDEST queues are appropriate for event flows, not signing: signing MUST reject excess load explicitly as `SIGNER_BUSY`.

---

## 8. Health, shutdown and observability

### 8.1 Health/readiness protocol

- Client SHOULD call `/gooq/v1/health` before first signing and after reconnect/restart; a cached readiness value MUST NOT override a later signing response.
- Health `503 ready:false` means do not send signing traffic; back off and retry health later.
- Health checks MUST NOT invoke the signing operation.
- Readiness MUST NOT claim QQ acceptance; `signature_validity` remains the boundary marker.
- A client MUST reject a health profile version/module hash that differs from its expected pinned profile.

### 8.2 Graceful shutdown and drain

- On graceful shutdown, the server MUST stop admitting new requests and either finish admitted work or clearly classify unsent work as `SIGNER_UNAVAILABLE` (`not_sent`).
- A forced shutdown/kill while a worker request is in flight leaves that request outcome unknown; clients must classify transport failure as unknown and never replay automatically.
- A new process must re-verify module/profile hashes and worker READY identity before advertising readiness.

### 8.3 Logging and secret hygiene

The server and client MUST NOT log, persist in error envelopes, or expose in diagnostics:

- bearer tokens or token files,
- raw packet bodies or command contents beyond sanitized operational counters,
- signature/token/extra bytes (except the successful response itself),
- raw native error text, stack traces, environment or file paths.

Allowed operational telemetry includes request counters, admitted/busy/rejected counts, worker generation/PID/last outcome category, latency and readiness state. Error responses contain only symbolic `code/category/retryable/delivery` and echoed `request_id`.

---

## 9. Security and deployment requirements

1. **Loopback/TLS only**: default listener `127.0.0.1:8080`; no wildcard/public binding without an explicit authenticated reverse proxy boundary. Validate literal loopback address.
2. **Dedicated OS account and file permissions**: module files read-only/root-owned; token file `0600` or protected secret store; session files protected; never pass tokens on command lines or URLs.
3. **Token strength**: at least 32 random bytes; reference uses 64 lowercase hex. Constant-time comparison; exactly one Authorization header.
4. **Module pinning**: profile version + module SHA-256 + dependency hashes + entry offset must match; unknown files/hashes fail closed; do not auto-detect production offsets.
5. **Worker isolation hardening**: no token in worker; stdout/stderr isolated; bounded IPC; one in-flight call; retire generation on ambiguous failure; host policy SHOULD add `MemorySwapMax=0`, `LimitCORE=0`, no network for workers and minimal filesystem permissions where supported.
6. **No fake signatures/unsigned fallback**: unsupported platform/profile/backend/worker errors MUST fail closed; `SignProvider` never invents a signature or silently returns unsigned.
7. **Header hygiene**: responses `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`; no redirects; reject query strings and unsupported transfer encodings.
8. **Scope boundary**: pure/bare-loader research endpoints must be explicitly scoped and rejected by production session clients.

---

## 10. Threat model

The protocol assumes:

- The local client host and signer service are trusted to the extent configured; the bearer token protects the loopback listener from other local processes without the token.
- An attacker with local memory read access to the signer/native worker may obtain signatures or token material; OS isolation/secret hygiene are required.
- A compromised client can always send signatures and ignore client-side replay rules. The server-side no-replay/one-call-per-request and worker generation fencing limit accidental duplication; they cannot force a malicious client to obey protocol.
- Signature bytes are not secret once returned; the protocol protects token/body confidentiality in transit and in errors, not against the intended client.
- No protocol can guarantee QQ server acceptance or prevent QQ policy enforcement. Real acceptance requires dedicated account and recipient-side evidence.

---

## 11. Conformance requirements

### 11.1 Server conformance (GOOQ v1)

A conforming server MUST:

1. Implement the exact v1 interface in [`gooq-signer-interface-v1.md`](gooq-signer-interface-v1.md).
2. Enforce authentication before body parsing; constant-time token compare; one Bearer header.
3. Reject unknown/duplicate keys, nulls, wrong types, non-lowercase/odd hex, query/encodings/oversize bodies before backend call.
4. Validate protocol/profile/QUA/GUID/UIN/sequence/limits.
5. Return `not_sent` only when no backend signing computation was attempted; all backend/post-send failures must be `unknown` `SIGNER_OUTCOME_UNKNOWN`.
6. Serialize native state; isolate worker on ambiguity; retire generation; never replay a request/sequence.
7. Keep `signature_validity = NOT_VERIFIED_WITH_QQ` unless QQ evidence exists; propagate pure scope header.
8. Redact secrets/body/native details from errors and logs.

### 11.2 Client conformance (GOOQ v1)

A conforming client/SDK MUST:

1. Discover via `/gooq/v1/health`, validate protocol/interface/ready/profile/hash/limits.
2. Generate a fresh unique `request_id` and fresh sequence for every attempt; never reuse either for retries.
3. Send exact canonical request; reject malformed local inputs before network.
4. Validate exact success envelope, echoed request_id, profile metadata, `signature_validity` and all hex/length constraints before returning.
5. Classify responses per §5; permit automatic retry only for valid `503` `not_sent` `retryable:true`, bounded/backoff, as a new attempt.
6. Never auto-retry `SIGNER_OUTCOME_UNKNOWN`, timeout, transport error, redirect, malformed response, 4xx (except explicit caller-driven new attempt after fixing input).
7. Reject bare-loader scope responses for normal sessions.
8. Fail closed; never fall back to unsigned or silently downgrade to legacy endpoints.

### 11.3 Minimum conformance test scenarios

1. Health ready 200 exact schema; health not-ready 503 `ready:false`; auth missing/wrong 401.
2. Valid sign 200 exact schema, backend called once, request body/command/sequence/body bytes match.
3. Every invalid field class rejected 400 `INVALID_REQUEST` `not_sent` before backend call, including unknown/duplicate keys, uppercase hex, nulls, profile mismatch, wrong QUA, oversize.
4. `SIGNER_BUSY` / `SIGNER_UNAVAILABLE` 503 `not_sent`; client may retry as new request with new ID/sequence.
5. Backend generic failure/worker ambiguous → 500 `SIGNER_OUTCOME_UNKNOWN` `unknown`; client never auto-retries and generation retires.
6. Transport disconnect/timeout/redirect/malformed response → client outcome unknown; no replay.
7. Pure backend responses carry scope header; normal client rejects them.
8. Restart/worker not-ready cannot advertise ready until identity verified; shutdown does not leave unclassified admitted work silent.

---

## 12. Legacy compatibility note

The legacy V2 endpoint (`/api/sign/sec-sign`) returns `code/message/version/value` and uses `sec_sign/sec_token/sec_extra`; the legacy endpoint (`/`) returns `version/value`; legacy `/health` returns `ready/version/module_sha256/signature_validity`. These formats do **not** carry the v1 request ID, exact-key, delivery or retry metadata contract.

Legacy adapters may share the same hardened backend and worker isolation, but they are not GOOQ Signer Protocol 1.0. New integrations MUST use `/gooq/v1/*`; migration is a client configuration change only, not a change to the signing backend semantics.