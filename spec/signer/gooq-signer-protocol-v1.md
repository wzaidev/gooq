# GOOQ Signer Protocol 1.0

Status: **Normative new protocol (v1.0)**.

This document and [GOOQ Signer Interface Format 1.0](gooq-signer-interface-v1.md) together define **one standard**: the GOOQ Signer Standard 1.0. They are two halves of the same contract and MUST be read together:

| Part | Identifier | Document | Question |
|---|---|---|---|
| **Interface Format 1.0** | `gooq-signer-http/1` | [`gooq-signer-interface-v1.md`](gooq-signer-interface-v1.md) | *What bytes are exchanged?* Routes, exact JSON shapes, field constraints, headers, limits, error registry. |
| **Protocol 1.0** | `gooq-signer/1.0` | this document | *How does the exchange behave?* Lifecycle, request identity, pre-send vs ambiguous outcomes, retry prohibition, worker generations, cancellation, readiness, shutdown, security and conformance. |

A conforming implementation needs both. Neither document alone is a complete standard.

Normative key words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT**, **MAY** are used as defined in RFC 2119 and RFC 8174.

Pure/bare-loader signing is not part of this protocol. The reference implementation removed it; only a verified pinned native module (in-process or isolated worker) may produce signatures.

---

## 1. Scope, non-goals and definitions

### 1.1 In scope

- Authenticated loopback/TLS signing service lifecycle.
- Client request preparation, response validation, outcome classification and retry rules.
- Definite pre-send failure vs ambiguous backend outcome and the post-send boundary.
- Relationship between HTTP frontend, pinned native backend and isolated worker generations.
- Readiness/discovery semantics and the QQ-acceptance boundary.
- Secret hygiene, redaction, shutdown/drain, deployment/security and conformance requirements.

### 1.2 Out of scope

- Meaning of individual QQ packet commands or QQ server acceptance. A signature that passes all local checks is not proof that QQ will accept a login, message, media upload or renewal.
- Native module loader implementation details beyond pinned profile/module/dependency hashes and entry offsets.
- General-purpose load balancing, multi-tenancy or multi-worker scaling. Reference v1 is a single-profile, single-active-backend loopback service.
- Protecting signature bytes from a compromised client that legitimately receives them.
- Replacing TLS, OS account isolation, process sandboxing, module file permissions or QQ policy verification.

### 1.3 Definitions

| Term | Definition |
|---|---|
| **Standard** | GOOQ Signer Standard 1.0 = Interface Format 1.0 + Protocol 1.0. |
| **Attempt** | One `POST /gooq/v1/sign` request with a unique `request_id` and one fresh packet `sequence`. |
| **Operation** | A caller-level signing intent. One operation may produce at most one attempt if it reaches `unknown`; it may produce new attempts only after a valid `not_sent` rejection (bounded retries or caller correction). |
| **Profile** | Pinned build identity: version string, official module SHA-256, dependency hashes and pinned entry offset. |
| **Admission** | Bounded pre-send acceptance of an attempt by the backend (queue slot + serialization gate). |
| **Pre-send** | Everything before request bytes may reach signing computation/worker IPC. Failures here can be proven `not_sent`. |
| **Post-send boundary** | The point where control enters native signing state or the request frame write to a worker begins. Any failure/cancel/timeout from here is ambiguous. |
| **Delivery** | `not_sent` = server guarantees no backend signing computation was attempted; `unknown` = cannot prove non-delivery. |
| **Ambiguous outcome** | An attempt whose result may be a produced or partially produced signature; client MUST fail closed and MUST NOT automatically replay. |
| **Generation** | Monotonic counter identifying one isolated worker process incarnation. A post-send failure retires the generation; a later new request may start a fresh generation. |
| **Retire** | Permanently mark a worker generation unusable after ambiguity, crash, timeout or protocol mismatch; never reuse it. |
| **Stale readiness** | A cached health result that does not override a later actual signing response. |

### 1.4 Relationship to legacy adapters

The reference server also hosts legacy `/health`, `POST /api/sign/sec-sign` and `POST /`. They are compatibility adapters, not part of GOOQ Signer Protocol 1.0. A v1 client MUST use `/gooq/v1/health` and `/gooq/v1/sign` and MUST NOT silently downgrade if those are absent or fail. Legacy adapters may share the same hardened pinned-native backend and worker isolation but do not carry v1 request identities, structured `delivery`/`retryable` classes or exact-key validation guarantees.

---

## 2. Protocol principles

1. **Fail closed.** Missing provider, unverified module, profile/QUA mismatch, unsupported platform, backend error, worker ambiguity, malformed response and timeout all produce failure or unknown—never unsigned success, fake signature or silent fallback.
2. **Fresh identity for every attempt.** `request_id` is unique per attempt; `sequence` is fresh per attempt. Retrying is creating a new attempt, not replaying an old one.
3. **Truthful delivery classification.** `not_sent` is a server guarantee made only before signing execution. Everything after the post-send boundary is `unknown`.
4. **Never auto-replay unknown outcomes.** Transport errors, timeouts, redirects, malformed responses, `SIGNER_OUTCOME_UNKNOWN` and post-send cancellation are ambiguous by definition.
5. **Bounded concurrency.** Local native state is serialized; admission is bounded; overload is rejected explicitly (`SIGNER_BUSY`) rather than queued without limit or dropped silently.
6. **One request, one backend computation.** An accepted GET/health never signs; an accepted sign request invokes the backend once and never re-executes.
7. **Readiness is not acceptance.** `ready:true` and `signature_validity:"NOT_VERIFIED_WITH_QQ"` reflect local capability only.
8. **Observed ambiguity is fenced.** Once a worker request is written, any interruption retires that worker generation; only a later brand-new request may start a new generation.
9. **No secret leakage.** Tokens, packet bodies, signature bytes, native diagnostics, paths and environment details never enter errors or logs.
10. **Legacy never leaks into v1.** No silent downgrade, no payload mixing, no reinterpretation of legacy errors.

---

## 3. Roles, deployment topology and trust boundaries

```text
+--------------------------+        TLS or loopback HTTP + Bearer token        +------------------------------+
| gooq client / SDK / CLI  |  exact /gooq/v1/health and /gooq/v1/sign JSON    | GOOQ signer HTTP parent      |
| builds attempt, validates| <-----------------------------------------------> | auth + strict schema check   |
| response, classifies     |                                                  | admission + classification   |
+--------------------------+                                                  +--------------+---------------+
                                                                                             |
                                                                      serialized backend + lifecycle
                                                                                             |
                                                                +----------------------------+----------------------------+
                                                                |                                                         |
                                                   in-process pinned native backend                 isolated worker backend
                                                   (process-global module, cgo)                     (same binary, child IPC fd3/fd4)
                                                                                                                         |
                                                                                                  worker process: verified module only,
                                                                                                  no token, no HTTP listener, stdout/stderr isolated
                                                                                                                         |
                                                                                                          official QQ wrapper.node
                                                                                                                         |
                                                                                                             pinned profile/hash/offset
                                                                                                                         |
                                                                                                          QQ servers (external boundary)
```

- **Client**: chooses pinned profile/QUA, constructs provider with token/UIN/GUID/QUA, generates a fresh `request_id` and fresh sequence per attempt, validates responses strictly, classifies outcomes and enforces retry policy. The reference provider may be preceded by an optional health probe; it validates response profile/hash on every signing attempt and never downgrades.
- **HTTP parent**: authenticates, validates transport/JSON, enforces limits and readiness, performs bounded admission, calls the backend once and shapes exact v1 responses. It never fabricates signatures or retries ambiguous attempts.
- **In-process native backend**: process-global native module state guarded by a serialization gate; one initialization attempt per process; pinned module/dependency hash verification before open. It does not provide interruptible cancellation.
- **Isolated worker backend** (`--worker-isolation`, recommended production mode): same executable re-executed in internal worker mode; receives no bearer token and no HTTP listener; opens verified module after its own hash check; handles one in-flight frame at a time over dedicated inherited IPC descriptors (Linux fd3 request, fd4 response); emits a READY frame bound to version, module hash, PID and generation before parent marks it ready.
- **QQ servers**: external acceptance boundary. Neither health nor synthetic tests nor protocol conformance establish QQ acceptance.

---

## 4. Server lifecycle and readiness state machine

```text
                +-------------------------------------------------------+
                |                                                       |
            STARTING --profile/module/dependency verification--> READY --admission busy--> READY
                |                                               |  (503 SIGNER_BUSY, not_sent)
                | verification/startup failure                  |
                v                                               +--isolated worker lost/retired
            FAILED (no listener/readiness)                      v
                                                            READY (next NEW request may start
                                                                   a fresh worker generation)
                                                               |
                                                               +--graceful shutdown/drain--> DRAINING --> CLOSED
                                                                                               (new sign rejected
                                                                                                503 SIGNER_UNAVAILABLE, not_sent)
```

Requirements:

1. Before listening and before announcing readiness (`signer_ready` JSON event and health `ready:true`), the server MUST verify the selected pinned profile, official module SHA-256, dependency manifest hashes and entry offset. Verification failure MUST NOT open the listener or report ready.
2. Profiles are explicit pinned identities: reference profiles are `3.2.19-39038` (`0x5ADE220`), `3.2.35-54395` (`0x6856284`) and `3.2.36-55123` (`0x69225AC`). Production MUST NOT auto-detect offsets from unknown bytes. Default profile remains `3.2.19-39038`; deploy explicit `-version`/QUA matching.
3. The reference server is native-only. `--worker-isolation` runs native signing in an isolated child; omitting it uses the serialized in-process native backend. There is no pure/bare-loader backend.
4. `GET /gooq/v1/health` MUST NOT invoke signing or mutate signing state. It reports `ready:true` (HTTP 200) only when profile verification passed and the backend can attempt a new signing request. Isolated worker readiness may acquire the admission/call gate, start/verify a missing idle worker (READY identity handshake) or apply bounded readiness checks; failure reports HTTP 503 with `ready:false`.
5. While `DRAINING`/`CLOSED`, new sign requests MUST be rejected pre-send with `503 SIGNER_UNAVAILABLE` (`not_sent`, `retryable:true`) or refused at listener shutdown. Admitted in-flight work must either finish or be classified by the backend/HTTP layer; forced process termination leaves unknown to the client.
6. A new process MUST repeat profile/module/dependency verification and worker READY identity checking before advertising readiness.
7. Server MUST never advertise a profile version or module hash different from the one actually verified and active.

---

## 5. Client lifecycle and attempt processing

```text
CONFIGURE --validate URL/token/UIN/GUID/QUA/profile pin--> CONFIGURED
   |                                                          |
   | invalid (non-loopback HTTP, fragment/userinfo,          |
   | malformed token/GUID/QUA, negative UIN)                 v
   v                                                     BUILD ATTEMPT
FAIL CLOSED (local error)                                 (new request_id + fresh sequence)
                                                              |
                                                              | optional: GET /gooq/v1/health
                                                              |  200 ready + matching profile/hash/interface/limits -> proceed
                                                              |  503 not ready / mismatch / 401 / malformed -> FAIL CLOSED
                                                              v
                                                         POST /gooq/v1/sign
                                                              |
                +---------------------------------------------+---------------------------------------------+
                |                                             |                                             |
                v                                             v                                             v
        200 signed (validated)                   valid error delivery=not_sent              delivery=unknown OR transport error OR
        exact keys, protocol, echoed ID,         (400/401/404/408/503 BUSY/UNAVAILABLE)      timeout/cancel/redirect/malformed response/
        profile version+hash+marker,             no backend signing computation             invalid error envelope/request-ID mismatch/
        canonical hex/length bounds                         |                              invalid signature shape/500 UNKNOWN
                |                                             |                                             |
                v                                             v                                             v
             SIGNED                                  DEFINITE REJECTION                            OUTCOME UNKNOWN
        (QQ acceptance external)              retryable=true only: bounded retry            fail closed, NEVER auto-replay
                                             as NEW attempt (new ID + fresh sequence)
```

### 5.1 CONFIGURE (local validation)

The reference `NewGooqSignerProvider` and CLI validate locally before any network use:

- URL absolute HTTP(S), no userinfo/fragment; plain HTTP only for `localhost` or literal loopback IP.
- Token non-empty and valid for deployment policy; reference server expects 64 lowercase hex, provider accepts valid bearer token characters and never logs it.
- UIN `>= 0`; GUID exactly 32 lowercase hex characters; QUA non-empty, trimmed, no control characters, and a PC QUA containing a parseable version.
- PC command whitelist: reference providers for Linux/Mac QUAs return `(nil, nil)` for non-whitelisted commands without network (caller treats missing signature per fail-closed policy); v1 provider derives profile from QUA and sends `client.qua`/`profile`.
- Reference provider HTTP client: default timeout 5 seconds if caller client has zero timeout; redirects disabled; TLS >= 1.2 for default transport; optionally callers supply a custom `*http.Client`.
- Caller may supply context; `nil` context is rejected.

### 5.2 Optional discovery

Health is the discovery/readiness endpoint. Clients that support preflight discovery SHOULD call `GET /gooq/v1/health` before first use, after reconnect/restart or when diagnosing failures, validate the exact schema, protocol/interface, `ready`, profile version/hash, limits and `capabilities.sign`, and fail closed if not ready or mismatched. The reference `GooqSignerProvider` does not make a mandatory health call on every `Sign`; it relies on local configuration validation, server-side pre-send validation and strict response validation on every attempt. Implementations MUST NOT treat a cached/previous `ready:true` as overriding a later signing error.

### 5.3 Build attempt

For every attempt (initial, corrected or retryable-rejected retry):

1. Generate a new unique `request_id` (reference: random UUIDv4 from `crypto/rand`, e.g. `9f04d5b8-8c4e-4a45-a4b8-5a9d3a42b111`). ID failure is a local failure; no request is sent.
2. Allocate a fresh packet sequence for the attempt. Reusing an old sequence is forbidden.
3. Build exact v1 request keys with canonical lowercase hex (reference: lowercase hex of packet bytes), profile equals QUA version, `client` from UIN/GUID/QUA, packet command/sequence/body.
4. Set `Content-Type: application/json` and `Authorization: Bearer <token>`; send with `POST` to the sign base URL + `/gooq/v1/sign`.
5. Local input violations (nil context, invalid command, body > 1 MiB) fail closed before network.

### 5.4 Validate response and classify

- On network/transport error (including context cancellation/timeout at HTTP layer): return error wrapping `ErrOutcomeUnknown` and `ErrNetwork`; outcome unknown; never auto-replay.
- On redirect `3xx`: `GooqSignerError{Code:"REDIRECT_NOT_ALLOWED", Category:"transport", Delivery:"unknown"}`; never follow.
- On non-200 response: require exact error envelope (§6 of interface). Any malformed/incomplete/contradictory envelope (wrong protocol/status/keys, invalid delivery, retryable with unknown, request ID neither empty nor exact sent ID) becomes client `INVALID_RESPONSE`, delivery `unknown`. A valid envelope returns `GooqSignerError` with server code/category/retryable/delivery/HTTP status.
- On 200 response: require exact signed envelope; all keys/types, protocol, exact echoed request ID, profile version == expected QUA version, module SHA-256 64 lowercase hex, `signature_validity == "NOT_VERIFIED_WITH_QQ"`, signature hex canonical and bounds (`1..255` sign; `0..255` token/extra). Any violation → `INVALID_RESPONSE`, delivery `unknown`, even though HTTP was 200.
- On valid 200 signed: return `SignResult{Sign, Token, Extra}`; outcome signed. The signature may still be rejected by QQ.

Response body is bounded to 1 MiB by the reference provider; larger/unreadable body → `INVALID_RESPONSE`, outcome unknown.

### 5.5 Operation vs attempt semantics

An **operation** is one caller intent. If an attempt returns a valid `not_sent` rejection, the operation may be retried within policy (new attempt). If an attempt returns `unknown`, the operation has an ambiguous result: caller MUST surface/fail closed and MUST NOT automatically replay it. If a higher-level caller chooses to begin a new operation, it MUST treat it as distinct (new ID, fresh sequence) and account for the first ambiguous attempt in its state machine; it MUST NOT present the new attempt as a transparent retry of the ambiguous one.

---

## 6. Request identity, sequence and profile binding

### 6.1 `request_id`

- Correlation identifier only; the server does not cache results by it and provides no idempotency/deduplication guarantee.
- Syntax `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`.
- Every new attempt MUST have a new ID. Reusing an ID for retries or replay is forbidden.
- Server echoes a syntactically valid ID in signed responses and in all signing error envelopes after ID parsing; `""` when none could be parsed. The reference client checks success echo equality exactly and accepts `""` or exact sent ID on error envelopes.
- Success response with missing/mismatched ID is invalid → outcome unknown.

### 6.2 `packet.sequence`

- Signed 32-bit QQ/SSO sequence (`-2147483648..2147483647`), part of the signing input.
- Fresh per attempt, including retries after `503 SIGNER_BUSY`/`SIGNER_UNAVAILABLE` and any new attempt after definite rejection. Replaying an old sequence/body is forbidden.
- Server invokes backend at most once per accepted request and NEVER re-signs/replays an old sequence or body.
- Callers MUST NOT reuse an old body with a new signature or vice versa.

### 6.3 Profile/QUA binding

- Request `profile` MUST equal server active backend version AND the `<version>-<build>` encoded in `client.qua`.
- Reference server accepts Linux QUA `^V1_LNX_NQ_([0-9]+(?:\.[0-9]+)*)_([0-9]+)_GW_B$`; other platform QUAs fail closed with `400 INVALID_REQUEST`.
- Client MUST verify success response `profile.version` and `profile.module_sha256` (64 lowercase hex) and marker before accepting. The reference provider checks version equality and hash shape; operators/health consumers should pin/compare the expected module hash.
- A profile/QUA mismatch never reaches backend (`not_sent`).

---

## 7. Outcome model and classification

Every signing attempt has exactly one of three outcomes.

### 7.1 Signed

Valid HTTP 200 exact success envelope passing all interface checks. Signature bytes may be used; QQ acceptance remains external.

### 7.2 Definite rejection (`not_sent`)

Valid error envelope with `delivery:"not_sent"`: server guarantees the request was rejected before any backend signing computation:
- authentication/validation/routing/framing failures (`400 INVALID_REQUEST`, `401 UNAUTHORIZED`, `404 NOT_FOUND`);
- pre-send context cancel/timeout (`408 REQUEST_ABORTED`);
- pre-send admission/queue full (`503 SIGNER_BUSY`) or closed/unavailable/startup failure (`503 SIGNER_UNAVAILABLE`).

Hostile or malformed error envelopes are NOT definite rejections; they become outcome unknown.

### 7.3 Outcome unknown (`unknown`)

- Valid error envelope `SIGNER_OUTCOME_UNKNOWN` with `delivery:"unknown"`.
- Any transport/network failure, timeout, context cancellation/disconnect at HTTP layer, redirect, non-JSON/truncated/oversized response, malformed/contradictory success or error envelope, request-ID mismatch, invalid profile metadata or invalid signature shape.
- Any post-send backend interruption/wrap (`WorkerAmbiguousError`), even when the cause is `context.Canceled` or `context.DeadlineExceeded`.

Caller MUST fail closed and MUST NOT automatically replay. A new operation may be started only by explicit caller decision with new ID/fresh sequence and awareness of ambiguity.

### 7.4 Complete observation classification table

| Observation | Delivery | Automatic retry? |
|---|---|---|
| `200 signed`, all exact checks pass | signed | No (success) |
| `400 INVALID_REQUEST` valid envelope | `not_sent` | No automatic; fix input/config or explicit new attempt |
| `401 UNAUTHORIZED` valid envelope | `not_sent` | No; fix token/config |
| `404 NOT_FOUND` valid envelope | `not_sent` | No; fix URL/route |
| `408 REQUEST_ABORTED` valid envelope | `not_sent` | No automatic; pre-send timeout/cancel may be retried only by caller as new attempt |
| `503 SIGNER_BUSY` valid envelope | `not_sent` | Yes, MAY retry as new attempt after bounded backoff |
| `503 SIGNER_UNAVAILABLE` valid envelope | `not_sent` | Yes, MAY retry as new attempt after bounded backoff |
| `500 SIGNER_OUTCOME_UNKNOWN` valid envelope | `unknown` | NEVER |
| Any valid envelope with `retryable:true` and `delivery:"unknown"` | invalid envelope | NEVER (treat as unknown) |
| `3xx` redirect | unknown | NEVER |
| Transport error / connection reset / DNS / TLS failure | unknown | NEVER |
| HTTP timeout / context cancellation at HTTP layer | unknown | NEVER |
| Non-JSON / truncated / response > 1 MiB | unknown | NEVER |
| Missing/unknown/wrong-typed fields, wrong protocol/status | unknown | NEVER |
| Request-ID mismatch or malformed profile/signature | unknown | NEVER |
| Invalid error envelope on non-200 | unknown | NEVER |
| Backend returns empty/invalid signature shape | unknown (server returns 500 UNKNOWN) | NEVER |
| Health `503 ready:false` or health mismatch | no signing attempted | Do not send signing traffic; later new discovery |
| Health `401/404` or malformed health | no signing attempted | Fix config/auth/route |

### 7.5 SDK retry policy (if built-in retries are offered)

Automatic retry is permitted ONLY when ALL are true:

1. the attempt failed before sending or received the exact sent request ID / valid envelope,
2. `delivery == "not_sent"`,
3. `retryable == true`,
4. the error code is a valid admission/lifecycle retryable code (server registry: `SIGNER_BUSY`, `SIGNER_UNAVAILABLE`).

Reference algorithm:

```text
attempt = 0
while true:
    attempt += 1
    result = send NEW attempt with NEW request_id and NEW sequence
    if result is valid signed: return result
    if result is NOT a valid envelope: return OUTCOME_UNKNOWN (no retry)
    if result.delivery == "unknown": return OUTCOME_UNKNOWN (no retry)
    if result.delivery != "not_sent": return fail closed (no retry)
    if not result.retryable or result.code not in {SIGNER_BUSY, SIGNER_UNAVAILABLE}:
        return DEFINITE_REJECTION (no automatic retry)
    if attempt > max_retries (reference policy suggestion: 2 retries, i.e. 3 total attempts):
        return last DEFINITE_REJECTION
    sleep bounded exponential backoff with jitter (never tight loop)
```

- Each retry creates a new attempt: new `request_id` and fresh `sequence`. Never resend the previous HTTP body/ID/sequence.
- Never retry `SIGNER_OUTCOME_UNKNOWN`, `INVALID_RESPONSE`, `REDIRECT_NOT_ALLOWED`, transport/timeout/cancel, redirects, malformed responses, `400`, `401`, `404`, `408` automatically.
- On retry exhaustion or any unknown/fail-closed path, preserve and return the typed error to the caller; never downgrade to unsigned or switch to legacy endpoints.
- Server does not currently emit `Retry-After` in v1; clients MUST NOT depend on it. If added in a future version it must remain an optional hint and not change delivery semantics.

---

## 8. Backend execution, ambiguity boundary and worker generations

### 8.1 Pre-send phases (definite `not_sent`)

The server MUST complete before invoking backend signing:

1. transport/header validation and exactly-one Bearer authentication;
2. routing/query/method check;
3. body framing/size validation;
4. strict JSON exact-object/key/type/null/duplicate/trailing validation;
5. protocol/request-id/profile/QUA/GUID/UIN/command/sequence/body hex/limit validation;
6. pre-send request context check;
7. backend admission gate/queue slot acquisition and backend availability/readiness check.

Failures in 1–5 map to `400/401/404`; step 6 maps `408 REQUEST_ABORTED`; step 7 admission full maps `503 SIGNER_BUSY`; closed/unavailable/startup failure maps `503 SIGNER_UNAVAILABLE`. All have `delivery:"not_sent"`. Only `503` codes are `retryable:true`.

### 8.2 Post-send boundary

The boundary is crossed when:

- **in-process native backend**: control enters the native signing call. Native process-global state is non-interruptible; any failure, timeout, cancel or unverifiable output is ambiguous.
- **isolated worker backend**: the request frame write to the worker begins. Once bytes may leave the parent, any write error, read error, cancellation, timeout, worker crash, OOM, exit, frame mismatch or protocol error is ambiguous.
- **any backend**: after the boundary no failure may be returned as `not_sent`; server returns `500 SIGNER_OUTCOME_UNKNOWN` with `delivery:"unknown"`.

Reference classification precedence in the v1 handler:

1. `errors.Is(err, ErrWorkerAmbiguous)` → `500 SIGNER_OUTCOME_UNKNOWN/unknown` FIRST. `WorkerAmbiguousError.Unwrap()` includes `context.Canceled`/`context.DeadlineExceeded` and `ErrSignatureUnavailable`, so checking context errors first would misclassify post-send cancellation as pre-send `408`. This precedence is normative for the reference behavior.
2. `ErrWorkerBusy` → `503 SIGNER_BUSY/not_sent/retryable:true`.
3. `ErrWorkerClosed`/`ErrWorkerUnavailable` → `503 SIGNER_UNAVAILABLE/not_sent/retryable:true`.
4. bare `context.Canceled`/`context.DeadlineExceeded` from a `ContextBackend` → `408 REQUEST_ABORTED/not_sent`. Backend implementations MUST return bare context errors only for definite pre-send cancellation and MUST wrap post-send interruptions in `WorkerAmbiguousError` (or another non-pre-send error).
5. any other error, or backend success with empty sign / sign >255 bytes / token >255 / extra >255 → `500 SIGNER_OUTCOME_UNKNOWN/unknown`.

### 8.3 Isolated worker backend (`--worker-isolation`)

1. Parent verifies module/profile/dependency hashes before spawning; worker verifies again before opening module.
2. Worker is the same executable in hidden `--internal-worker` mode. It receives no bearer token, binds no listener, requires `-directory`, rejects client token/listen/fixture options and has stdout/stderr isolated from IPC (debug output never shares IPC streams).
3. Dedicated inherited IPC descriptors (Linux fd3 request, fd4 response) carry framed requests/responses bound to request ID, generation and sequence.
4. Admission is bounded: reference default capacity 2 (one active + one queued; configurable 1–64). Queue full is definite pre-send `SIGNER_BUSY`. No unbounded goroutine/queue growth.
5. Parent waits for READY frame bound to expected version, module hash, PID and generation before marking worker ready. Identity/startup/timeout failure is pre-send `SIGNER_UNAVAILABLE` and retires the failed generation.
6. One request in flight per worker. After post-send error/timeout/cancel/crash/OOM/protocol mismatch, parent MUST retire that generation and wrap error in `WorkerAmbiguousError`; the interrupted request is never replayed on any worker.
7. A later NEW request may create a fresh generation (new PID, incremented generation). Idle worker death observed before a new request is sent is replaced pre-send for that new request; that new request has not crossed the boundary yet.
8. Cancellation while waiting on admission/gate before worker exchange is pre-send `REQUEST_ABORTED`; cancellation after request frame write begins is ambiguous (`WorkerAmbiguousError`) and retires the generation.
9. On graceful Close, parent stops admission, retires/closes worker and rejects pending pre-send waiters; in-flight exchange errors are ambiguous.

### 8.4 In-process native backend

- Process-global native module state MUST be serialized one call at a time per process. Concurrent callers pass through bounded admission; excess rejected `SIGNER_BUSY`.
- One initialization attempt per process. Failed/partial initialization latches failure for that process; do not retry with another profile/offset or fall back to unsigned/other backend.
- Before first open, verify module SHA-256, dependency manifest and pinned entry offset. Production MUST NOT auto-detect offsets.
- Native cancellation is not promised; timeout/cancel that may have entered native call is ambiguous.
- Native backend processes are cgo Linux x86-64 builds in the reference release; non-cgo targets build fail-closed signer surfaces without native signing.

### 8.5 Removed pure signing

Pure/bare-loader research signing was removed from the codebase, CLI, HTTP handler, providers and tests. There is no `-backend pure`, no `pure` sign-format, no `-tags purefixtures`, no live-plan `pure` signer kind and no response scope header. Servers MUST NOT expose any alternative non-native signing mode under v1 or legacy endpoints.

---

## 9. Cancellation, timeout and concurrency semantics

| Where cancellation/timeout occurs | Classification | Action |
|---|---|---|
| Local validation before HTTP send | definite local failure | No network; caller may fix input |
| Context already canceled before backend invocation (request context check) | `408 REQUEST_ABORTED`, `not_sent` | No backend call |
| Canceled waiting for worker admission/gate (before frame write) | `408 REQUEST_ABORTED`, `not_sent` | No frame written |
| Canceled during worker frame write/read (after boundary) | `WorkerAmbiguousError` → `500 SIGNER_OUTCOME_UNKNOWN`, `unknown` | Retire generation; never replay |
| Worker exits/crashes/OOM after frame write | `WorkerAmbiguousError` → `500 SIGNER_OUTCOME_UNKNOWN`, `unknown` | Retire generation; never replay |
| In-process native timeout/cancel entering native call | `500 SIGNER_OUTCOME_UNKNOWN`, `unknown` | No rollback claim; never replay |
| Client HTTP timeout/cancel/disconnect | outcome unknown (provider wraps `ErrOutcomeUnknown`+`ErrNetwork`) | Never auto-replay |
| Graceful server shutdown while request queued pre-send | `503 SIGNER_UNAVAILABLE`, `not_sent` or shutdown refusal | Client may retry as new attempt |
| Forced process kill while request in flight | client sees transport failure → unknown | Never auto-replay |

Requirements:

- Authentication/parsing/admission must be bounded (`max_request_bytes`, header limits, bounded queue).
- Queue waiting before send MUST be cancellable and classed `not_sent`.
- Health readiness check SHOULD be bounded (reference worker CheckReady uses request context + startup timeout; handler adds 2s timeout for CheckReady call).
- Once sent/admitted, the server MUST NOT start a second backend computation for the same request.
- Concurrency model: single active native module/worker serialized; bounded admission rejects excess immediately (`SIGNER_BUSY`) rather than using drop-oldest/drop-newest semantics. Signing queues MUST NOT silently drop requests as if they were telemetry events.
- Multi-worker horizontal scaling is out of scope for v1; reference uses one active backend/worker generation. Any future multi-worker design must preserve per-request fencing and same delivery semantics.

---

## 10. Health, readiness and QQ acceptance boundary

- Health `GET /gooq/v1/health` is authenticated, bounded, non-signing. `200`+`ready:true` means the service can attempt a new signing request; `503`+`ready:false` means do not send signing traffic.
- Health `ready` reflects local capability only. `signature_validity` MUST stay `NOT_VERIFIED_WITH_QQ` unless authoritative acceptance evidence for that exact profile is published. Neither health, module hash, 48-byte signature, local KAT nor synthetic HTTP tests prove QQ login/message/upload/recipient acceptance.
- Clients supporting discovery SHOULD check health before first signing/after reconnect/restart and verify `protocol`, `interface`, `ready`, `profile.version`, `profile.module_sha256`, `limits`, `capabilities.sign`. A mismatched profile/hash or missing capabilities MUST fail closed; clients MUST NOT silently fall back to legacy endpoints or unsigned mode.
- A cached readiness result MUST NOT override a later signing response; a `503 SIGNER_UNAVAILABLE`/other signing error after previously ready health is handled as a signing outcome, not ignored.
- Health `503` is a health document with `ready:false`; it is not a signing attempt and is not `SIGNER_OUTCOME_UNKNOWN`.
- Readiness must not leak secrets or backend diagnostics.

---

## 11. Graceful shutdown, drain and restart

1. On graceful shutdown (`SIGINT`/`SIGTERM` in reference server), stop accepting new connections/admissions; reject unsent queued work as `503 SIGNER_UNAVAILABLE` (`not_sent`, retryable) or close listener so clients see definite/unavailable behavior if response was sent; admitted in-flight requests finish within shutdown deadline or are cut off.
2. Reference server shuts down HTTP with a 5-second timeout; if deadline expires it closes the server and returns error (process exits). Forced termination while a worker/native request is in flight leaves that attempt outcome unknown to the client; clients MUST treat transport failure as unknown and never auto-replay.
3. Worker backend close stops new exchanges, rejects queue waiters pre-send, and retires/terminates active worker; any post-send interruption is ambiguous and never replayed.
4. A restarted process MUST re-verify module/profile/dependencies and worker READY identity before advertising ready/health 200.
5. Server shutdown MUST NOT write signatures, tokens or packet bodies to logs or readiness events. Reference startup readiness event only includes `event:"signer_ready"`, `version`, `module_sha256`.

---

## 12. Observability, logging and secret hygiene

Forbidden in logs, error envelopes, metrics labels and diagnostics:

- Bearer token or token file contents;
- raw packet bodies or full command payload contents (operational command counters may be sanitized/aggregated);
- signature/token/extra bytes, except the successful signed response itself;
- raw native error strings, stack traces, file paths, environment dumps or request URLs with credentials.

Allowed telemetry:

- request/admitted/busy/rejected counters;
- worker generation, PID, last outcome category (`OK`, `SIGN_FAILED`, `TIMEOUT`, `CANCELED`, `WORKER_LOST`, `STARTUP_FAILED`, etc.);
- latency and readiness state;
- symbolic error `code/category/retryable/delivery` and echoed `request_id`.

Reference hardening:

- HTTP server `ErrorLog` discards net/http logs; handler writes only fixed JSON envelopes.
- `GooqSignerError.Error()` formats only code/category/delivery/HTTP status; does not include response bodies or causes. Network errors are collapsed to `ErrNetwork` without URL/token leakage.
- Readiness output prints only event/version/module SHA-256.

---

## 13. Security and deployment requirements

1. **Loopback/TLS only.** Default listener `127.0.0.1:8080`; listener validation accepts literal loopback IP and port only. No wildcard/public binding without a separately authenticated, hardened reverse proxy and explicit threat review. Plain HTTP accepted only on loopback; remote must use TLS 1.2+.
2. **Dedicated OS account and permissions.** Module directory files root-owned read-only; token file `0400`/`0600` or protected secret store; session files protected; never pass tokens on command lines or URLs. Reference CLI reads token from `-token-file` (64 lowercase hex, bounded file size) or PC CLI from `-sign-token-file`/`GOOQ_SIGN_TOKEN` (never both).
3. **Token strength and compare.** Reference server requires exactly 64 lowercase hex (32 random bytes); constant-time comparison; exactly one Authorization header; auth before parsing/routing body.
4. **Module pinning and verification.** Profile version + wrapper.node SHA-256 + dependency hashes (libbugly.so/libcrbase.so) + pinned entry offset must match `module.json` and built-in profile table; unverified/unknown files/offsets fail closed. Do not disable package/TLS verification when installing OS packages/module.
5. **Worker isolation hardening.** Worker gets no client token, no HTTP listener, stdout/stderr isolated from IPC, bounded IPC and one in-flight call; post-send ambiguity retires generation. Host policy SHOULD add memory/swap/core limits (`MemorySwapMax=0`, `LimitCORE=0` where supported), no network for workers and minimal filesystem permissions.
6. **No fake signatures/unsigned fallback.** Unsupported platforms/profiles/backends, verification failure, backend errors, worker errors and malformed responses MUST fail closed. `SignProvider` never invents signatures or silently returns unsigned; `AllowUnsignedCompatibility` is a deliberate legacy compatibility option outside default live CLI and is not part of GOOQ Signer Standard 1.0.
7. **HTTP response hygiene.** `Content-Type: application/json`, `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, explicit `Content-Length`; reject query strings/unsupported transfer/content encodings; no redirect following; bounded headers/body/timeouts.
8. **Exact-key parsing and bounded resources.** Reject unknown/duplicate keys, `null`, wrong types, overflow, non-canonical hex and trailing JSON; bound body/command/IDs/signature lengths.
9. **No alternative signing backends.** No pure/bare-loader mode, debug fixture hooks, or test entropy/time injection in production binaries. Deterministic fixtures that expose signing state must not ship; pure-fixture build tag was removed with pure signing.
10. **Acknowledgement/licensing hygiene.** Preserve upstream license/notice files (`LICENSE`, `NOTICE.md`, `signer/native/LICENSE`); acknowledgements do not alter license obligations.

---

## 14. Threat model

### 14.1 Assets

- Bearer token and token file contents.
- Official module integrity and pinned profile/offset trust.
- Signature bytes/token/extra and packet contents in transit.
- Availability/correctness of signing for legitimate local clients.
- Integrity of worker generation/request binding.

### 14.2 Adversaries and assumptions

- **Local unauthenticated process**: assumed able to connect to loopback; bearer token + auth-before-parse + constant-time compare prevent use without token. Token secrecy relies on file permissions/OS account isolation.
- **Network attacker on remote TLS**: assumed defeated by TLS 1.2+ validation; plain HTTP only permitted on loopback. Redirects disabled prevents token forwarding.
- **Malformed/malicious authenticated request**: bounded by auth, strict exact schemas, body/header limits, pre-send validation and bounded admission; cannot invoke native signing before validation.
- **Compromised/crashy worker**: parent treats post-send errors as ambiguous, retires generation, never replays request on new worker; READY identity binding prevents substituted module/PID/version being accepted.
- **Local memory reader/root attacker**: can read signer/worker memory and token; OS isolation/sandboxing is required outside protocol; signature bytes/token returned are not protected from such attacker.
- **Compromised client**: can ignore replay/no-retry rules and send arbitrary requests; server-side one-call-per-request and generation fencing limit accidental duplicate computations but cannot force a malicious client to obey protocol.
- **Host/environment manipulation**: unverified module bytes/offsets or dependency substitution must be rejected by hash verification; deployment must keep module files/dependencies read-only and root-owned.

### 14.3 Residual risks

- No protocol can guarantee QQ server acceptance; real login/message/recipient acceptance needs a dedicated account, recipient evidence and human authorization.
- Local native module is third-party executable code loaded into the signer/worker process; memory safety/behavior of the official module is outside protocol control. Worker isolation contains crashes/ambiguity, not arbitrary code compromise.
- Token leaks via OS-level inspection, weak file permissions or side channels are outside HTTP protocol guarantees.
- Forced shutdown/kill or network partition after post-send boundary always leaves ambiguity; protocol mitigates by forbidding replay and surfacing unknown, not by pretending rollback.
- Reference loopback HTTP does not encrypt traffic; loopback trusted-environment assumption is required unless TLS is configured/terminated appropriately.

---

## 15. Conformance requirements and test matrix

### 15.1 Server conformance (GOOQ Signer Protocol 1.0)

A conforming server MUST:

1. Implement the exact v1 interface in [`gooq-signer-interface-v1.md`](gooq-signer-interface-v1.md), including auth-before-parse, exact schemas, limits and exact error registry.
2. Verify pinned profile/module/dependency hashes before readiness/listening; fail closed otherwise.
3. Enforce `not_sent` only for pre-send failures; classify all post-send/ambiguous/backend failures as `SIGNER_OUTCOME_UNKNOWN/unknown`, including worker cancel/timeout wrapped in `WorkerAmbiguousError`.
4. Serialize native module state; use bounded admission; reject excess with `SIGNER_BUSY`; never silently drop/replay.
5. Isolate worker when configured; verify READY identity bound to version/hash/PID/generation; retire generation on post-send failure; never replay interrupted attempts.
6. Invoke backend at most once per accepted request; never re-sign old sequence/body; request IDs are correlation only.
7. Keep `signature_validity:"NOT_VERIFIED_WITH_QQ"` unless authoritative evidence exists; health never signs.
8. Redact tokens/bodies/signatures/native details from errors/logs; set no-store/nosniff/JSON headers.
9. Expose no pure/bare-loader signing endpoint/mode/scope header; only verified pinned native backend/in-process or isolated worker.
10. Implement graceful drain/shutdown behavior without claiming known outcome for interrupted in-flight work.

### 15.2 Client/SDK conformance

A conforming client/SDK MUST:

1. Construct only valid config (loopback/TLS URL rules, token, UIN, GUID, QUA, profile pin); fail local invalid inputs before network.
2. Support optional health discovery with exact schema/profile/hash/limits/capability validation; never silently downgrade or fall back to legacy/unsigned.
3. Use fresh unique `request_id` and fresh sequence per attempt; never reuse either on retry; never send legacy payloads to v1 routes.
4. Validate exact success envelope, echoed ID, profile version/module hash/marker, canonical hex and decoded bounds; validate exact error envelope and `retryable => not_sent` invariant; reject >1 MiB responses.
5. Classify outcomes per §7; expose typed error with delivery/unknown status (`GooqSignerError`, `ErrOutcomeUnknown` in reference).
6. Auto-retry ONLY valid `not_sent` + `retryable:true` (`SIGNER_BUSY`/`SIGNER_UNAVAILABLE`), bounded backoff+jitter, new attempt each time; never auto-retry unknown/transport/timeout/redirect/malformed/4xx.
7. Fail closed, never fake/unsigned fallback, never treat health/signature as QQ acceptance.
8. If bare-loader scope header from an old server is encountered, no longer expected; client has no research scope support and rejects invalid responses as unknown.

### 15.3 Minimum protocol conformance test scenarios

| # | Scenario | Expected |
|---|---|---|
| 1 | Health ready with exact schema | `200`, `ready:true`, `interface:gooq-signer-http/1`, limits/capabilities, zero backend signing calls |
| 2 | Health not ready (worker startup/closed gate/failed identity) | `503`, same schema `ready:false`, no signing side effect |
| 3 | Health missing/wrong auth or query/unknown method | `401 UNAUTHORIZED` / `404 NOT_FOUND` v1 error envelope, no backend call |
| 4 | Valid v1 sign request | `200 signed` exact schema; backend called once with command/sequence/body; ID echoed |
| 5 | Every invalid schema/domain/framing class | `400 INVALID_REQUEST not_sent` echoed ID rules; zero backend calls |
| 6 | Worker admission full (`ErrWorkerBusy`) | `503 SIGNER_BUSY not_sent retryable:true`; new attempt with new ID/sequence can succeed |
| 7 | Worker closed/unavailable/startup failure before send | `503 SIGNER_UNAVAILABLE not_sent retryable:true` |
| 8 | Pre-send context cancel/bare ContextBackend cancel | `408 REQUEST_ABORTED not_sent retryable:false` |
| 9 | Ambiguous worker cancel/timeout/sign failure/crash (`WorkerAmbiguousError` wrapping context errors/ErrSignatureUnavailable) | `500 SIGNER_OUTCOME_UNKNOWN unknown retryable:false`; generation retired; no replay |
| 10 | Backend empty/oversized signature shape | `500 SIGNER_OUTCOME_UNKNOWN unknown` |
| 11 | Client receives redirect/transport error/timeout/disconnect/malformed/invalid envelope/request-ID mismatch | typed outcome unknown; zero automatic replay |
| 12 | Client receives valid 503 BUSY/UNAVAILABLE then retry | new request_id and fresh sequence on retry, bounded; backend never sees same ID/sequence twice |
| 13 | Worker idle death before new request | next new request starts fresh generation pre-send; succeeds without replay |
| 14 | Graceful shutdown with queued/in-flight work | queued rejected pre-send unavailable/closed; in-flight finishes or ambiguous; no known `not_sent` fabricated after boundary |
| 15 | Restart/verify failure/module hash mismatch | no listener/readiness until verification passes; unknown profile fails closed |
| 16 | Pure sign-format/backend/tags/scope header absent | CLI rejects `pure`; no such HTTP backend; no scope header emitted |

### 15.4 Reference test locations (informative)

- `signer/handler_v1_test.go`: v1 health/success, readiness 503, auth/routing, validation table, backend classification (including ambiguous worker cancellation/timeout), pre-send abort, bare-loader scope removed.
- `signer/handler_test.go`: legacy transport/auth/schema bounds and generic error behavior.
- `common/sign/gooq_signer_provider_test.go`: v1 request bytes/headers/request ID, structured errors, malformed envelopes, transport/redirect, validation/whitelist.
- `cmd/gooq/main_test.go`, `cmd/gooq-signer/main_test.go`: provider format selection, config validation, worker boundary, native-only server.
- `signer/worker_backend_test.go`, `signer/worker_protocol_test.go`: worker state machine, IPC/generation fencing, ambiguity/close/timeout tests (Linux worker execution where supported).
- `internal/livetest/*_test.go`: live plan validation; `pure` signer kind rejected.

---

## 16. Versioning, evolution and interoperability

- Standard version `1.0` consists of interface `gooq-signer-http/1` and protocol `gooq-signer/1.0`, both carried/versioned in URLs and JSON. Health advertises both plus limits/capabilities.
- V1 wire objects are exact-key and closed. Any new field/status/route changes wire behavior and requires `/gooq/v2/` + new protocol/interface identifiers.
- New server error codes may be added within existing categories/classification rules only if old clients can safely classify by `delivery`/`retryable`; reference clients return unknown codes with their envelope fields and apply retry only to valid `not_sent`+`retryable`.
- New profile versions must be added as explicit pinned identities with verified module/dependency hashes and entry offsets; selection is never auto-detected.
- Clients MUST fails closed on unknown `interface`, protocol mismatch, missing capabilities, unknown response keys or unexpected `signature_validity`; they MUST NOT guess, downgrade or fall back.
- Interoperability matrix:

| Server endpoint | v1 client | Legacy client |
|---|---|---|
| `/gooq/v1/*` | Full standard | Not applicable |
| `/api/sign/sec-sign` (legacy V2 adapter) | MUST NOT use/downgrade | Compatibility adapter only |
| `/` (legacy v1 adapter) | MUST NOT use/downgrade | Deprecated adapter |
| `/health` (legacy health) | MUST NOT use as v1 discovery | Compatibility adapter |
| pure/bare-loader | Removed | Removed |

- Migration from legacy V2/legacy to v1 is a client-side provider/config change (`-sign-format gooq-v1`, `GooqSignerProvider`); backend native signing semantics and security invariants remain the same.

---

## 17. Reference implementation map (informative)

| Layer | Symbols / files |
|---|---|
| HTTP auth/routing/framing | `signer/handler.go` (`ServeHTTP`, `authenticated`, `readStrictJSONPayload`) |
| Strict JSON | `signer/json.go` (`decodeJSONObject`, `requiredJSONField`), `signer/handler_v1.go` (`v1ExactKeys`, etc.) |
| v1 health/sign/error classification | `signer/handler_v1.go` (`healthV1`, `signV1`, `writeV1Error`), constants in `signer/handler_v1.go` |
| Backend interfaces/errors | `signer/backend.go`, `signer/worker_protocol.go` (`ErrWorkerBusy`, `ErrWorkerClosed`, `ErrWorkerUnavailable`, `ErrWorkerAmbiguous`, `WorkerAmbiguousError`, `ErrSignatureUnavailable`) |
| Worker backend/generation | `signer/worker_backend.go`, `signer/worker_protocol.go`, `signer/worker_ipc_linux.go` / platform IPC files |
| Native backend/module verification | `signer/native*.go`, `signer/module.go`, `signer/profile*.go`, `signer/native/native.c` |
| Provider/client classification | `common/sign/gooq_signer_provider.go` (`GooqSignerProvider`, `GooqSignerError`, `ErrOutcomeUnknown`, `NewGooqSignerProvider`) |
| Provider HTTP helper | `common/sign/http.go` (`httpClient`, `parseSignURL`, redirect disable, TLS min 1.2, response bounds) |
| Server CLI | `cmd/gooq-signer/main.go`, `cmd/gooq-signer/worker_mode.go` (`-directory`, `-token-file`, `-version`, `-listen`, `-worker-isolation`, hidden `-internal-worker`) |
| PC CLI | `cmd/gooq/main.go` (`-sign-format gooq-v1|compat-v2|legacy`, `-sign-token-file`, `GOOQ_SIGN_TOKEN`) |
| Live acceptance plan | `internal/livetest/plan.go`, `internal/livetest/pc_factory.go` (legacy/v2 signer kinds; `pure` rejected) |

---

## 18. Acknowledgements and change control

Related upstream projects and contributions are acknowledged in [`ACKNOWLEDGEMENTS.md`](../../ACKNOWLEDGEMENTS.md), [`NOTICE.md`](../../NOTICE.md) and the documentation site acknowledgements page. Acknowledgements are informational and preserve the separate license notices; they do not imply endorsement.

This protocol document is versioned together with [GOOQ Signer Interface Format 1.0](gooq-signer-interface-v1.md) and the standard overview [`README.md`](README.md). Any behavioral/wire change requires a new version and updated conformance vectors.
