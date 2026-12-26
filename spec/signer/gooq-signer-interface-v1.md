# GOOQ Signer Interface Format 1.0

Status: **Normative new interface format (v1.0)**.

This document and [GOOQ Signer Protocol 1.0](gooq-signer-protocol-v1.md) together define **one standard**: the GOOQ Signer Standard 1.0. The standard has two inseparable halves:

| Part | Identifier | Document | Question it answers |
|---|---|---|---|
| **Interface Format 1.0** | `gooq-signer-http/1` | this document | *What bytes are exchanged?* Routes, JSON objects, field constraints, headers, limits and error envelopes. |
| **Protocol 1.0** | `gooq-signer/1.0` | [`gooq-signer-protocol-v1.md`](gooq-signer-protocol-v1.md) | *How does the exchange behave?* Lifecycle, request identity, delivery classes, retry prohibition, worker generations, cancellation, readiness, shutdown and conformance. |

Neither half is a complete standard on its own. An implementation claiming GOOQ Signer Standard 1.0 support MUST implement both this wire format and the behavioral rules in the protocol document.

Normative key words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT**, **MAY** are used as defined in RFC 2119 and RFC 8174.

The new interface lives under `/gooq/v1/*`. It is intentionally independent of legacy V2 and legacy v1 payloads; those payloads are documented only as compatibility adapters in §11. Pure/bare-loader signing is not part of the standard and is not implemented by the reference server.

---

## 1. Terminology

| Term | Meaning in this document |
|---|---|
| **Client** | Any process that calls `/gooq/v1/*`, including the reference `GooqSignerProvider` and CLI. |
| **Signer** | The authenticated HTTP service exposing `/gooq/v1/*`. |
| **Backend** | The component that performs the native/QT signing operation: pinned in-process native module or an isolated native worker. |
| **Profile** | The pinned client build identity: `version`, verified `module_sha256`, and pinned entry offset/dependency hashes. |
| **Signing attempt** | One HTTP request to `POST /gooq/v1/sign`, identified by one `request_id` and one packet `sequence`. |
| **Delivery** | Whether the signer can prove the request was not yet passed to signing execution (`not_sent`) or cannot prove that (`unknown`). |
| **Exact object** | A JSON object whose key set is exactly the required key set; no unknown or duplicate keys, no missing keys, no `null` values. |
| **Canonical lowercase hex** | An even-length string of characters `[0-9a-f]*` representing bytes, with the empty string accepted only where explicitly allowed. |
| **Reference implementation** | The checked-in Go implementation in `signer/`, `common/sign/` and `cmd/gooq-signer`; informative, not a replacement for this normative text. |

Terms such as "pre-send", "post-send", "outcome unknown", "worker generation", "admission" and "retire" are defined in the protocol document.

---

## 2. Design goals

1. **Independent wire contract.** The new interface is plain HTTP + JSON. It does not reuse legacy payload keys, error strings, or implicit defaults from Lagrange V2/legacy APIs.
2. **Strict by construction.** Every object has an exact key set. Unknown keys, duplicate keys, `null` required values, wrong JSON types, overflowed integers, uppercase/odd-length hex and trailing JSON data are rejected.
3. **Two-level versioning.** The URL carries `/v1/`; request/response/signing-error bodies carry `"protocol":"gooq-signer/1.0"`; the health document additionally carries `"interface":"gooq-signer-http/1"`.
4. **Outcome classification in every signing error.** Every signing error envelope contains `code`, `category`, `retryable` and `delivery`. `delivery:"not_sent"` is a server guarantee of no backend signing attempt; `delivery:"unknown"` forbids automatic replay.
5. **No secret leakage.** Error envelopes never contain bearer tokens, raw packet bodies, signature bytes, native error strings, file paths, environment variables or stack traces.
6. **No pure/bare-loader signing surface.** Only a verified pinned native module (in-process or isolated worker) may sign. No endpoint advertises or implements a research signing backend.

---

## 3. Endpoints at a glance

| Method | Path | Auth | Success status | Purpose |
|---|---|---|---|---|
| `GET` | `/gooq/v1/health` | Required | `200` ready, `503` not ready | Readiness and capability discovery. Never invokes signing execution. |
| `POST` | `/gooq/v1/sign` | Required | `200` signed | Perform exactly one signing attempt. |

Everything else under `/gooq/v1/` (unknown path, wrong method, query string at any route, redirect target) is routed as `404 NOT_FOUND` after authentication. Legacy endpoints are listed in §11 and are not part of this interface.

---

## 4. Transport, authentication and HTTP framing

### 4.1 Transport rules

- A signer MUST listen on TLS, or on plain HTTP bound to a literal loopback address (`127.0.0.1`, `::1`) or `localhost` resolved to loopback. Plain HTTP on a non-loopback host is forbidden by the reference client and reference listener.
- HTTPS SHOULD require TLS 1.2 or newer. The reference client raises the minimum TLS version to 1.2 for the default `*http.Transport` and leaves custom transports under their own responsibility.
- Neither side follows `3xx` redirects. The reference client disables redirects with `http.ErrUseLastResponse` and classifies `3xx` as `REDIRECT_NOT_ALLOWED` / outcome unknown.
- A base URL MAY contain a path prefix. The reference client appends `/gooq/v1/health` and `/gooq/v1/sign` below the configured base path without dropping an existing prefix.
- A base URL MUST NOT contain userinfo (`user:pass@host`) or a fragment (`#...`).
- Requests to `/gooq/v1/*` MUST NOT contain a query string or fragment. A query string (`?...` or a bare trailing `?`) is rejected with `404 NOT_FOUND` (`not_sent`). A fragment is not transmitted by HTTP clients, so clients MUST NOT construct one.
- Signing requests MUST NOT use `Transfer-Encoding` or `Content-Encoding`. A server MUST reject either with `400 INVALID_REQUEST` before reading the body.
- A known, positive `Content-Length` within the request bound is required for `POST /gooq/v1/sign`. Chunked bodies, unknown length (`Content-Length < 0`), zero length and duplicate `Content-Length` headers are rejected.

### 4.2 Authentication

Every `/gooq/v1/*` request, including health, MUST carry exactly one header:

```http
Authorization: Bearer <token>
```

Authentication rules:

1. **Exactly one `Authorization` header value.** Missing, duplicate, lowercase `bearer`, double spaces, trailing spaces, or any scheme other than exact `Bearer <token>` is rejected with `401 UNAUTHORIZED`.
2. **Authentication precedes routing and body parsing.** For any path starting with `/gooq/v1/`, missing/wrong authentication returns `401 UNAUTHORIZED` even if the route is unknown, the method is wrong or a query string is present. The error body is the GOOQ error envelope with `request_id:""`.
3. **Constant-time comparison.** The reference signer compares the whole expected `Bearer <token>` string with `crypto/subtle.ConstantTimeCompare`; authentication result does not depend on request body parsing.
4. **Token strength.** The reference server constructor requires the token to be exactly 64 lowercase hexadecimal characters (32 random bytes). Clients accept any non-empty printable, whitespace-free bearer token consistent with deployment policy and MUST NOT log or persist it in URLs, error strings or diagnostics.
5. **No authentication on legacy endpoints differs only in error shape.** Legacy routes use the legacy error object, not the GOOQ error envelope; `/gooq/v1/*` always uses the GOOQ envelope.

### 4.3 Request headers for `POST /gooq/v1/sign`

| Header | Rule |
|---|---|
| `Authorization` | Exactly one `Bearer <token>` (see §4.2). |
| `Content-Type` | Exactly one header. Media type MUST be `application/json`; reference currently accepts optional MIME parameters such as `; charset=utf-8`. Missing, duplicate or other media types are `400 INVALID_REQUEST`. |
| `Content-Length` | Known decimal byte length in `[1, 2101248]`; MUST equal the number of body bytes actually read; duplicate header rejected. |
| `Transfer-Encoding` | MUST NOT be present. |
| `Content-Encoding` | MUST NOT be present. |

`GET /gooq/v1/health` has no request body rules; body/headers irrelevant to health are ignored, authentication still applies.

### 4.4 Response headers

Every response from `/gooq/v1/*` (success, error and health 200/503) MUST carry:

```http
Content-Type: application/json
Cache-Control: no-store
X-Content-Type-Options: nosniff
Content-Length: <decimal byte count>
```

Responses are single JSON documents encoded as UTF-8. Signing responses and error envelopes MUST NOT be cached or transformed by intermediaries. There is no success status other than `200`, and no redirect status.

### 4.5 JSON parsing rules (normative)

The following rules apply to every `/gooq/v1/*` request and to client-side validation of `/gooq/v1/*` responses:

1. The top-level value MUST be a single JSON object (`{...}`), not `null`, an array, a string, a number or a boolean.
2. Keys are case-sensitive UTF-8 strings. `Protocol` and `protocol` are different keys; canonical names are lowercase as specified.
3. Duplicate keys in the same object MUST be rejected. This includes nested `client`, `packet`, `profile`, `signature` and `error` objects. The GOOQ client rejects duplicates before schema validation.
4. Objects have an **exact key set**. Missing required keys and unknown extra keys are both invalid. No optional fields exist in any v1 object.
5. A required field MUST be present and MUST NOT be JSON `null`. `null` is not a default, not "empty", and not equivalent to `""` or `false`.
6. JSON types are exact: strings must be JSON strings, integers must be JSON numbers without fractional/exponent form, booleans must be JSON booleans. Strings like `"1"` for integers, numbers like `1.0`/`1e0`, booleans for integers and mixed types are rejected.
7. Integers must fit the declared signed range; overflow is invalid.
8. Only one JSON value is allowed in the body. Whitespace before or after the object is allowed; trailing tokens (`{...} {}`) or trailing garbage are invalid.
9. There is no BOM allowance in the reference parser; clients SHOULD send plain UTF-8 JSON without a BOM.
10. Canonical hex fields MUST be lowercase and even-length (`^[0-9a-f]*$`). Uppercase letters (`A-F`) and odd lengths are rejected. Empty hex is valid only where explicitly stated.
11. Hex strings are length-checked before decoding; decoded body length is separately checked against `max_packet_bytes`.

---

## 5. `GET /gooq/v1/health`

### 5.1 Semantics

Health is authenticated and read-only. It reports:

- the protocol and interface identifiers,
- whether the signer can attempt a new signing request,
- the pinned active profile and verified module digest,
- the interface limits,
- the signing capability flag.

Health **MUST NOT** invoke the backend signing operation, consume signing clock/entropy/counters or issue a signature. The reference handler optionally calls `ReadinessBackend.CheckReady(ctx)` with a 2-second timeout; native worker readiness may start/verify an idle worker, which is pre-send and side-effect-free with respect to signing state.

Health readiness is **not** proof of QQ acceptance. `profile.signature_validity` MUST remain `NOT_VERIFIED_WITH_QQ` unless independent QQ acceptance evidence is published for that exact profile. A 48-byte signature, local KAT or successful health check is not QQ acceptance evidence.

### 5.2 Status codes

| Status | Meaning | Body |
|---|---|---|
| `200 OK` | Signer ready to attempt a new signing request | Health document with `"ready":true` |
| `503 Service Unavailable` | Signer not ready; signing traffic MUST NOT be sent | Health document with `"ready":false` |
| `401 Unauthorized` | Authentication failed | GOOQ error envelope (`UNAUTHORIZED`) |
| `404 Not Found` | Wrong method/path or query present | GOOQ error envelope (`NOT_FOUND`) |

Unlike signing errors, a `503` health response **does not** use the error envelope: it is the same health document with `"ready":false`. All other health non-2xx responses use the error envelope.

### 5.3 Ready response schema (200)

Exact top-level keys: `protocol`, `interface`, `ready`, `profile`, `limits`, `capabilities`.

```json
{
  "protocol": "gooq-signer/1.0",
  "interface": "gooq-signer-http/1",
  "ready": true,
  "profile": {
    "version": "3.2.35-54395",
    "module_sha256": "dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328",
    "signature_validity": "NOT_VERIFIED_WITH_QQ"
  },
  "limits": {
    "max_packet_bytes": 1048576,
    "max_request_bytes": 2101248
  },
  "capabilities": {
    "sign": true
  }
}
```

| Field | Type | Exact rule |
|---|---|---|
| `protocol` | string | MUST be `gooq-signer/1.0`. |
| `interface` | string | MUST be `gooq-signer-http/1`. |
| `ready` | boolean | `true` only when profile, module hash/dependencies and backend can accept a new attempt. |
| `profile` | object | Exact keys `version`, `module_sha256`, `signature_validity`. |
| `profile.version` | string | Exact active pinned profile, e.g. `3.2.19-39038`, `3.2.35-54395`, `3.2.36-55123`. |
| `profile.module_sha256` | string | 64 lowercase hex characters of the verified official `wrapper.node`. |
| `profile.signature_validity` | string | `NOT_VERIFIED_WITH_QQ` unless authoritative QQ acceptance exists for this exact profile. The reference client accepts only this exact marker. |
| `limits` | object | Exact keys `max_packet_bytes`, `max_request_bytes`. |
| `limits.max_packet_bytes` | integer | `1048576` (1 MiB) decoded packet bytes. |
| `limits.max_request_bytes` | integer | `2101248` (`2*1048576 + 4096`) raw JSON request bytes. |
| `capabilities` | object | Exact keys `sign`. |
| `capabilities.sign` | boolean | `true` when `POST /gooq/v1/sign` is available. |

### 5.4 Not-ready response schema (503)

Same exact schema; only `"ready"` is `false`. Example:

```json
{
  "protocol": "gooq-signer/1.0",
  "interface": "gooq-signer-http/1",
  "ready": false,
  "profile": {
    "version": "3.2.19-39038",
    "module_sha256": "129a5f92575a3ca86e00e03359df48abb40357234f67813bf5cfb1113022068b",
    "signature_validity": "NOT_VERIFIED_WITH_QQ"
  },
  "limits": {
    "max_packet_bytes": 1048576,
    "max_request_bytes": 2101248
  },
  "capabilities": {
    "sign": true
  }
}
```

A client that consumes health MUST treat `503`/`ready:false` as fail-closed for sending signing traffic, verify `protocol`, `interface`, `profile.version`, `profile.module_sha256` and `limits`, and reject an unexpected `signature_validity` or mismatched pinned profile. The reference signing provider validates its own configured QUA/profile and validates every signing response; an optional health probe should be performed before first use by operators or callers that need discovery.

### 5.5 Health errors (envelope)

Authentication failure:

```json
{
  "protocol": "gooq-signer/1.0",
  "request_id": "",
  "status": "error",
  "error": {
    "code": "UNAUTHORIZED",
    "category": "authentication",
    "retryable": false,
    "delivery": "not_sent"
  }
}
```

Health never returns `INVALID_REQUEST`, `REQUEST_ABORTED`, `SIGNER_BUSY`, `SIGNER_UNAVAILABLE` or `SIGNER_OUTCOME_UNKNOWN`: not-ready is represented by the `503` health document, and health never reaches signing execution.

---

## 6. `POST /gooq/v1/sign`

### 6.1 Request object

Exact top-level keys: `protocol`, `request_id`, `profile`, `client`, `packet`.

```json
{
  "protocol": "gooq-signer/1.0",
  "request_id": "9f04d5b8-8c4e-4a45-a4b8-5a9d3a42b111",
  "profile": "3.2.35-54395",
  "client": {
    "uin": 10001,
    "guid": "00112233445566778899aabbccddeeff",
    "qua": "V1_LNX_NQ_3.2.35_54395_GW_B"
  },
  "packet": {
    "command": "wtlogin.login",
    "sequence": 1,
    "body_hex": "00ff10"
  }
}
```

| Field | Type | Required constraints |
|---|---|---|
| `protocol` | string | Exactly `gooq-signer/1.0`. Any other value is `400 INVALID_REQUEST`. |
| `request_id` | string | Matches `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$` (1–128 chars). Correlation identifier, not a server-side idempotency key. |
| `profile` | string | MUST equal the server's active backend profile version and the version encoded in `client.qua`. |
| `client` | object | Exact keys `uin`, `guid`, `qua`. |
| `packet` | object | Exact keys `command`, `sequence`, `body_hex`. |

`client`:

| Field | Type | Required constraints |
|---|---|---|
| `uin` | signed 64-bit integer | `>= 0`. |
| `guid` | string | Exactly 32 lowercase hex characters (`^[0-9a-f]{32}$`). |
| `qua` | string | MUST match `^V1_LNX_NQ_([0-9]+(?:\.[0-9]+)*)_([0-9]+)_GW_B$` and the captured `<version>-<build>` MUST equal `profile` and the active backend profile. The reference server accepts Linux PC QUA only; other platforms fail closed. |

`packet`:

| Field | Type | Required constraints |
|---|---|---|
| `command` | string | Length `1..256`, bytes limited to `[A-Za-z0-9_.-]`. Non-ASCII, spaces and control characters rejected. |
| `sequence` | signed 32-bit integer | `-2147483648..2147483647`. Callers MUST allocate a fresh sequence for every new signing attempt; reusing a sequence for retries/replays is forbidden by the protocol. |
| `body_hex` | string | Canonical lowercase even-length hex; decoded body `0..1048576` bytes. Empty string `""` is valid and means a zero-byte packet body. |

Validation order inside the reference server (after authentication/routing/transport checks):

1. decode top-level JSON object;
2. extract and syntax-validate `request_id` (for error correlation; invalid/missing → `request_id:""`);
3. exact top-level key set;
4. `protocol`;
5. `profile` equals active backend version;
6. exact `client` key set and each field (`uin`, `guid`, `qua`);
7. exact `packet` key set and each field (`command`, `sequence`, `body_hex`);
8. request context cancellation check (`408 REQUEST_ABORTED`, `not_sent`);
9. backend admission/signing.

Any failure in steps 1–8 makes zero backend signing calls and returns `400` (or `408` for step 8) with `delivery:"not_sent"`. For step 1–2 failures, `request_id` is `""`; once a syntactically valid `request_id` exists it is echoed in all later `400` errors for that request.

### 6.2 Success response (200)

Exact top-level keys: `protocol`, `request_id`, `status`, `profile`, `signature`.

```json
{
  "protocol": "gooq-signer/1.0",
  "request_id": "9f04d5b8-8c4e-4a45-a4b8-5a9d3a42b111",
  "status": "signed",
  "profile": {
    "version": "3.2.35-54395",
    "module_sha256": "dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328",
    "signature_validity": "NOT_VERIFIED_WITH_QQ"
  },
  "signature": {
    "sign_hex": "aaff",
    "token_hex": "",
    "extra_hex": "10"
  }
}
```

| Field | Type | Rule |
|---|---|---|
| `protocol` | string | Exactly `gooq-signer/1.0`. |
| `request_id` | string | MUST exactly echo the request's `request_id`. |
| `status` | string | Exactly `signed`. There is no other success status. |
| `profile` | object | Exact keys `version`, `module_sha256`, `signature_validity`. |
| `profile.version` | string | MUST equal the request `profile` and active profile. |
| `profile.module_sha256` | string | 64 lowercase hex characters of the verified module. |
| `profile.signature_validity` | string | `NOT_VERIFIED_WITH_QQ` unless authoritative acceptance evidence for this exact profile exists. Reference client requires exactly `NOT_VERIFIED_WITH_QQ`. |
| `signature` | object | Exact keys `sign_hex`, `token_hex`, `extra_hex`. |
| `signature.sign_hex` | string | Canonical lowercase even-length hex; decoded length `1..255` bytes. Empty signature is forbidden. |
| `signature.token_hex` | string | Canonical lowercase even-length hex; decoded length `0..255` bytes. `""` is explicit empty token, not absence. |
| `signature.extra_hex` | string | Canonical lowercase even-length hex; decoded length `0..255` bytes. `""` is explicit empty extra, not absence. |

A `200` response is accepted as signed **only** after the client checks every rule above: exact keys, protocol, echoed request ID, profile version and module hash, signature-validity marker, canonical hex and decoded length bounds. Any failure classifies the attempt as outcome unknown (protocol §5.4).

### 6.3 Error envelope (non-2xx signing responses)

Except health `503`, every non-2xx `/gooq/v1/*` response has exact top-level keys `protocol`, `request_id`, `status`, `error`.

```json
{
  "protocol": "gooq-signer/1.0",
  "request_id": "9f04d5b8-8c4e-4a45-a4b8-5a9d3a42b111",
  "status": "error",
  "error": {
    "code": "SIGNER_BUSY",
    "category": "admission",
    "retryable": true,
    "delivery": "not_sent"
  }
}
```

| Field | Type | Rule |
|---|---|---|
| `protocol` | string | Exactly `gooq-signer/1.0`. |
| `request_id` | string | Echo a syntactically valid `request_id` when it was parsed; `""` when no valid ID was parsed (authentication failure, routing/query failure, malformed/trailing JSON, invalid/missing/duplicate `request_id`). |
| `status` | string | Exactly `error`. |
| `error` | object | Exact keys `code`, `category`, `retryable`, `delivery`. |
| `error.code` | string | Non-empty symbolic code from the server registry in §6.4. |
| `error.category` | string | One of the seven categories in §6.4. |
| `error.retryable` | boolean | `true` ONLY when `delivery:"not_sent"` and a caller MAY make a **new** request (new `request_id`, new `sequence`) after backoff. `retryable:true` with `delivery:"unknown"` is invalid. |
| `error.delivery` | string | Exactly `not_sent` or `unknown`. |

Client validation of a non-200 response MUST reject any envelope missing fields, unknown fields, wrong types, wrong protocol, `status != "error"`, `request_id` other than `""` or the exact sent ID, malformed `code`/`category`, invalid `delivery`, or `retryable:true` with `delivery:"unknown"`. A rejected/invalid error envelope is outcome unknown.

### 6.4 Server error code registry

| HTTP | `code` | `category` | `retryable` | `delivery` | Exact meaning |
|---:|---|---|---|---|---|
| `400` | `INVALID_REQUEST` | `client` | `false` | `not_sent` | Any transport framing, JSON shape, duplicate/unknown key, type, null, range, profile/QUA, GUID/UIN, command, sequence, hex or size violation. No backend signing call was attempted. |
| `401` | `UNAUTHORIZED` | `authentication` | `false` | `not_sent` | Missing, duplicated or non-matching `Authorization` header. Checked before routing/body parsing. |
| `404` | `NOT_FOUND` | `routing` | `false` | `not_sent` | Unknown path, wrong method or query string present. Checked after authentication. |
| `408` | `REQUEST_ABORTED` | `transport` | `false` | `not_sent` | Request context was already canceled/timed out before backend invocation, or a backend reported a definite pre-send cancel/timeout. Never used for a post-send interruption. |
| `500` | `SIGNER_OUTCOME_UNKNOWN` | `backend` | `false` | `unknown` | Backend was invoked (or may have been; post-send boundary crossed) and failed, crashed, timed out, was canceled, returned an invalid signature shape, or internal state cannot prove whether signing occurred. Never auto-retry. |
| `503` | `SIGNER_BUSY` | `admission` | `true` | `not_sent` | Definite pre-send admission/queue capacity rejection. Caller MAY retry as a brand-new attempt after backoff. |
| `503` | `SIGNER_UNAVAILABLE` | `lifecycle` | `true` | `not_sent` | Definite pre-send closed/draining/unavailable backend, or isolated worker startup/identity/readiness failure before send. Caller MAY retry as a brand-new attempt after backoff. |

Invariants enforced by the reference server:

- `400/401/404/408` are produced before any backend signing call.
- `503 SIGNER_BUSY` comes from `ErrWorkerBusy` admission rejection; `503 SIGNER_UNAVAILABLE` from `ErrWorkerClosed`/`ErrWorkerUnavailable` before send.
- Any `WorkerAmbiguousError` (including one wrapping `context.Canceled` or `context.DeadlineExceeded` after the request frame write began) is checked **before** context errors and maps to `500 SIGNER_OUTCOME_UNKNOWN` / `unknown`.
- Any other backend error, or a success backend result violating `1 <= len(sign) <= 255` / `len(token) <= 255` / `len(extra) <= 255`, maps to `500 SIGNER_OUTCOME_UNKNOWN` / `unknown`.
- `ContextBackend` implementations MUST return a definite sentinel for pre-send failures and MUST wrap post-send ambiguity as `WorkerAmbiguousError` (or another non-pre-send error); returning a bare `context.Canceled`/`DeadlineExceeded` after send violates the backend contract.

#### Example error bodies

`INVALID_REQUEST` (with a parsed valid request ID):

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","status":"error","error":{"code":"INVALID_REQUEST","category":"client","retryable":false,"delivery":"not_sent"}}
```

`UNAUTHORIZED`:

```json
{"protocol":"gooq-signer/1.0","request_id":"","status":"error","error":{"code":"UNAUTHORIZED","category":"authentication","retryable":false,"delivery":"not_sent"}}
```

`NOT_FOUND`:

```json
{"protocol":"gooq-signer/1.0","request_id":"","status":"error","error":{"code":"NOT_FOUND","category":"routing","retryable":false,"delivery":"not_sent"}}
```

`REQUEST_ABORTED` (valid request ID):

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","status":"error","error":{"code":"REQUEST_ABORTED","category":"transport","retryable":false,"delivery":"not_sent"}}
```

`SIGNER_BUSY`:

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","status":"error","error":{"code":"SIGNER_BUSY","category":"admission","retryable":true,"delivery":"not_sent"}}
```

`SIGNER_UNAVAILABLE`:

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","status":"error","error":{"code":"SIGNER_UNAVAILABLE","category":"lifecycle","retryable":true,"delivery":"not_sent"}}
```

`SIGNER_OUTCOME_UNKNOWN`:

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","status":"error","error":{"code":"SIGNER_OUTCOME_UNKNOWN","category":"backend","retryable":false,"delivery":"unknown"}}
```

### 6.5 Client-side synthetic error codes

The reference `GooqSignerProvider` returns `*GooqSignerError` for both server envelopes and client-detected failures. The following codes are **client-side only** and never sent by a conforming server; all have `delivery:"unknown"` and MUST NOT be auto-retried:

| Synthetic `code` | `category` | Typical cause |
|---|---|---|
| `REDIRECT_NOT_ALLOWED` | `transport` | `3xx` response (redirects disabled). |
| `INVALID_RESPONSE` | `transport` | Non-JSON, truncated/oversized (>1 MiB) body, wrong keys/types, protocol/status mismatch, request-ID mismatch, invalid profile metadata, invalid signature shape, or invalid error envelope. |

Client-side transport failures/timeouts return an error wrapping `ErrOutcomeUnknown` and `ErrNetwork` (no HTTP envelope). Context cancellation before the HTTP client sends bytes is still treated conservatively as outcome unknown by the provider because a Go error cannot prove the request never left the process; callers needing a known pre-send abort must do local validation before calling `Sign`.

---

## 7. HTTP routing, status and error precedence matrix

| Situation | Auth | Result | `request_id` in body |
|---|---|---|---|
| `/gooq/v1/*` any route, missing/duplicate/wrong token | fails | `401 UNAUTHORIZED` envelope | `""` |
| Authenticated `/gooq/v1/*` with query (`?x=1` or trailing `?`) | ok | `404 NOT_FOUND` envelope | `""` |
| `/gooq/v1/sign` with `GET`/`PUT`/etc. | ok | `404 NOT_FOUND` envelope | `""` |
| `/gooq/v1/health` with `POST` | ok | `404 NOT_FOUND` envelope | `""` |
| Unknown `/gooq/v1/anything` | ok | `404 NOT_FOUND` envelope | `""` |
| `/gooq/v1/sign` wrong `Content-Type`/encoding/length | ok | `400 INVALID_REQUEST` | `""` |
| Body not valid single JSON object / duplicate top-level key / trailing data / invalid or missing `request_id` | ok | `400 INVALID_REQUEST` | `""` |
| Valid `request_id`, other schema/domain violation | ok | `400 INVALID_REQUEST` | echoed ID |
| Request context already ended before backend call | ok | `408 REQUEST_ABORTED` | echoed ID |
| Backend pre-send busy | ok | `503 SIGNER_BUSY` | echoed ID |
| Backend pre-send closed/unavailable | ok | `503 SIGNER_UNAVAILABLE` | echoed ID |
| Backend post-send/ambiguous/failure/invalid shape | ok | `500 SIGNER_OUTCOME_UNKNOWN` | echoed ID |
| Backend success within signature bounds | ok | `200 signed` | echoed ID |

`/gooq/v1/health` ready/not-ready is handled by §5; its auth/routing failures follow the same precedence.

---

## 8. Limits and resource bounds

| Limit | Value | Applies to | Enforcement |
|---|---:|---|---|
| `max_packet_bytes` | `1048576` (1 MiB) | Decoded `packet.body_hex` | Server rejects oversized hex before decode and oversized decoded bytes after decode; client rejects oversized input before network. |
| `max_request_bytes` | `2101248` (`2 * 1048576 + 4096`) | Raw JSON request body | Server requires known `Content-Length` in `[1, max_request_bytes]`, reads at most `max_request_bytes+1`, rejects mismatch/oversize. |
| `min_request_bytes` | `1` | Raw JSON request body | Empty body/zero length rejected. |
| `request_id` | 1–128 characters matching the ID grammar | Request, success, error | Enforced on server requests and client response validation. |
| `command` | 1–256 ASCII bytes in `[A-Za-z0-9_.-]` | Request | Server and reference provider enforce. |
| `profile.version` | server-pinned string | Request, health, success | Must match active backend profile and QUA encoding. |
| `sign_hex` decoded | 1–255 bytes | Success response | Server constructs only valid shapes; client validates decoded bounds. |
| `token_hex` decoded | 0–255 bytes | Success response | Same. |
| `extra_hex` decoded | 0–255 bytes | Success response | Same. |
| client response body | 1 MiB (`maxResponseBodySize`) | Reference client HTTP read | Larger bodies yield `INVALID_RESPONSE` / outcome unknown. |
| HTTP header bound | reference server 16 KiB (`MaxHeaderBytes`), 5s read-header timeout | Reference listener | Transport hardening; not part of the JSON contract. |

The request bound leaves 4096 bytes for the envelope (`protocol`, `request_id`, `profile`, `client`, `packet`, JSON keys) around the worst-case 2× hex expansion of a 1 MiB packet. Servers MUST enforce body bounds before decoding/calling the backend. Clients MUST enforce response bounds before decoding.

---

## 9. Normative server processing pipeline

Order is observable and matters for error precedence and delivery classification:

1. **Listener accepts connection** (loopback/TLS only; 5s header timeout, 10s read timeout, 30s idle timeout in reference server; server error log discarded).
2. **Route prefix check** for `/gooq/v1/*` and **authentication** (exactly one Bearer header, constant-time compare). Failure → `401 UNAUTHORIZED` `not_sent`, `request_id:""`.
3. **Query check** (`RawQuery != ""` or `ForceQuery`). Failure → `404 NOT_FOUND` `not_sent`, `request_id:""`.
4. **Route/method dispatch**. Anything except exact `GET /gooq/v1/health` or `POST /gooq/v1/sign` → `404 NOT_FOUND` `not_sent`, `request_id:""`.
5. For health: readiness check (bounded 2s) and health document; never calls signing backend.
6. For sign: **transport framing validation** (`Transfer-Encoding`, `Content-Encoding`, exactly one `Content-Type`, known bounded `Content-Length`, body read matching length). Failure → `400 INVALID_REQUEST` `not_sent`, `request_id:""`.
7. **Strict JSON decode** (single object, no duplicate keys, exact top-level key set, no trailing data; `request_id` extracted for correlation). Failure before valid request ID → `400` `request_id:""`; failures after valid request ID echo it.
8. **Domain validation** (`protocol`, `profile`, `client` exact object/fields, `packet` exact object/fields, QUA/version match, command/sequence/body rules). Failure → `400 INVALID_REQUEST` `not_sent`, echoed `request_id`.
9. **Pre-send context check**: if `r.Context().Err() != nil` → `408 REQUEST_ABORTED` `not_sent`, echoed ID.
10. **Backend call** (exactly one signing attempt for the request): in-process native serialized call, or isolated worker exchange; never replayed or retried by the server.
11. **Backend result classification**:
    - `ErrWorkerAmbiguous` / any post-send ambiguity → `500 SIGNER_OUTCOME_UNKNOWN` `unknown`;
    - `ErrWorkerBusy` → `503 SIGNER_BUSY` `not_sent`, `retryable:true`;
    - `ErrWorkerClosed`/`ErrWorkerUnavailable` → `503 SIGNER_UNAVAILABLE` `not_sent`, `retryable:true`;
    - bare `context.Canceled`/`DeadlineExceeded` reported pre-send by the backend → `408 REQUEST_ABORTED` `not_sent`;
    - any other error or invalid signature shape → `500 SIGNER_OUTCOME_UNKNOWN` `unknown`.
12. **Success shaping**: lowercase hex encoding of signature bytes into exact success envelope, echoing ID and profile; `1..255` sign, `0..255` token/extra.

Steps 1–9 are the **pre-send** region for HTTP; step 10 crosses the **post-send boundary** (protocol §6). No response may imply `not_sent` once step 10 has started a signing computation or worker frame write.

---

## 10. Versioning and extensibility

- The URL major segment `/gooq/v1/` and the body `protocol` string `gooq-signer/1.0` are independently checked. Health also advertises `interface:"gooq-signer-http/1"` and `capabilities`.
- A v1 server MUST reject a request whose `protocol` is not exactly `gooq-signer/1.0` with `400 INVALID_REQUEST`.
- V1 objects have **exact key sets**. Adding fields inside v1 objects is forbidden; any incompatible or additional field requires `/gooq/v2/`, a new protocol identifier and a new interface identifier.
- Adding a new error `code` within an existing `category`/`delivery` semantics is a compatible registry extension only if clients can safely classify unknown codes by their `retryable`/`delivery` fields. Clients MUST treat unknown codes conservatively: retry only if the envelope is valid and `delivery:"not_sent"` and `retryable:true`; that combination is reserved for admission/lifecycle codes.
- Clients MUST NOT silently downgrade from `/gooq/v1/*` to legacy `/api/sign/sec-sign`, `/` or `/health`. If health lacks `interface:"gooq-signer-http/1"` or `capabilities.sign != true`, a v1-only client fails closed.
- The reference client rejects unknown response fields even on errors; future compatible response variants must bump the interface/version.

---

## 11. Compatibility adapters (not the new standard)

The reference `cmd/gooq-signer` shares its hardened pinned-native backend with older endpoints for existing clients. They are compatibility adapters, **not** part of GOOQ Signer Interface Format 1.0 or Protocol 1.0:

| Endpoint | Legacy body/response | Status |
|---|---|---|
| `GET /health` | `{"ready":bool,"version":string,"module_sha256":string,"signature_validity":"NOT_VERIFIED_WITH_QQ"}`; `503` with `"ready":false` when not ready | Compatibility adapter. No `protocol`/`interface`/`limits`/`capabilities`; not valid v1 health. |
| `POST /api/sign/sec-sign` | Request `{"command","seq","body","uin","guid","qua"}`; response `{"code":0,"message":"ok","value":{"sec_sign","sec_token","sec_extra"},"version":string}` | Legacy V2 compatibility adapter. No v1 request ID, exact-key error envelope, `delivery` or `retryable` metadata. |
| `POST /` | Request `{"cmd","seq","src"}`; response `{"version":string,"value":{"sign","token","extra"}}` | Legacy v1 compatibility adapter; deprecated. |

Notes:

- Legacy adapters use their own `{"error":"..."}` bodies for errors and do not guarantee v1 outcome classification. Ambiguous backend failures on legacy routes are returned as generic legacy rejection (`400 SIGNING_REQUEST_REJECTED`), not as v1 `SIGNER_OUTCOME_UNKNOWN`.
- Legacy GUID validation accepts any 32-hex-digit string (mixed case) on the legacy V2 endpoint; v1 is strict lowercase. Legacy queries/errors/limits share transport checks but not schemas.
- A v1 client or SDK MUST NOT mix legacy payloads with v1 routes or reinterpret legacy responses as v1.
- Pure/bare-loader research signing and its scope header have been removed. No legacy or v1 endpoint exposes a non-native signing backend.

---

## 12. Security considerations (interface-level)

1. **Bearer token**: 64 lowercase hex in the reference server, constant-time compare, exactly one header, never in URL/logs/errors/command line. The reference CLI reads tokens only from `-sign-token-file` or the `GOOQ_SIGN_TOKEN` environment variable (never both).
2. **No redirects**: neither server nor client follows redirects; redirects cannot leak tokens or signed bytes to another origin.
3. **Auth-before-parse**: unauthenticated local processes cannot trigger expensive JSON parsing or backend work. Unknown `/gooq/v1/*` routes without auth still return `401`.
4. **Bounded parsing**: body size, header count/size, Content-Length exactness, command/request ID/hex bounds and exact-key decoding limit resource abuse.
5. **Error redaction**: errors contain only symbolic metadata and IDs; backend/native error text is never echoed. HTTP server `ErrorLog` is discarded so malformed requests cannot leak bodies/tokens to logs.
6. **No caching**: `Cache-Control: no-store` and `X-Content-Type-Options: nosniff` on all responses.
7. **Fail-closed signatures**: every backend/network/schema failure returns an error or unknown; no unsigned success, synthetic fallback or pure signing path.
8. **QQ acceptance boundary**: health `ready:true`, module SHA-256 and synthetic tests prove local readiness only, never QQ server acceptance. `signature_validity` stays `NOT_VERIFIED_WITH_QQ` until real account/recipient evidence exists.

---

## 13. Interface conformance checklist

### 13.1 Server MUST

1. Serve exactly `GET /gooq/v1/health` and `POST /gooq/v1/sign` with the schemas above; return `404` for other `/gooq/v1/*` paths/methods/queries after auth.
2. Enforce the single exact `Authorization: Bearer <token>` header before routing/body parsing; use constant-time comparison.
3. Validate transport framing (`Content-Type`, `Content-Length`, no `Transfer-Encoding`/`Content-Encoding`) and body bound before JSON parse.
4. Reject duplicate/unknown/missing keys, `null` required fields, wrong JSON types, non-integer numbers, overflow, uppercase/odd hex, trailing JSON data, profile/QUA/version mismatch, invalid GUID/UIN/command/sequence, and oversize bodies **before backend invocation**.
5. Echo valid `request_id` on all signing errors/responses after it has been parsed; use `""` only when none could be parsed.
6. Use only `400/401/404/408/500/503` codes in §6.4 with exact `category`, `retryable`, `delivery`; never emit `retryable:true` unless `delivery:"not_sent"`.
7. Guarantee `not_sent` only before signing execution; map all post-send/ambiguous/backend failures to `500 SIGNER_OUTCOME_UNKNOWN` / `unknown`, including worker cancellation/timeout.
8. Invoke signing at most once per accepted request; never replay a request or sequence.
9. Return `NOT_VERIFIED_WITH_QQ` unless independent QQ acceptance evidence exists for the active profile.
10. Set `Content-Type: application/json`, `Cache-Control: no-store`, `X-Content-Type-Options: nosniff` on every `/gooq/v1/*` response.
11. Support only pinned verified native backends; expose no pure/bare-loader signing endpoint or scope header.

### 13.2 Client MUST

1. Implement `/gooq/v1/*` without silently falling back to legacy endpoints or sending legacy payloads.
2. Reject non-loopback plain HTTP, URL userinfo/fragments, redirects and invalid local inputs (bad token, GUID, UIN, QUA, command, oversized body) before/without network.
3. Send exact request keys, canonical lowercase hex, a new unique `request_id` and fresh sequence per attempt, and `Authorization: Bearer` + `Content-Type: application/json`.
4. Strictly validate response objects: exact keys, protocol, echoed request ID, status, profile version/module hash/marker, canonical hex and length bounds, and complete error envelopes (`status:"error"`, valid `delivery`, `retryable` invariant). Reject oversized responses (>1 MiB).
5. Classify valid errors by `delivery`/`retryable` per protocol; only valid `not_sent` + `retryable:true` may be retried automatically, bounded/backoff, as a **new** attempt with new ID and new sequence.
6. Treat redirects, transport failures, timeouts, malformed/inconsistent responses, invalid error envelopes, `SIGNER_OUTCOME_UNKNOWN` and all `delivery:"unknown"` as outcome unknown; never auto-replay.
7. Never treat health `ready:true` or a signature as proof of QQ acceptance.
8. Fail closed with typed outcome classification; never return an unsigned success or fake signature.

### 13.3 Minimum interface test vectors

Valid canonical request (with `profile`/`qua` adjusted to the active pinned profile):

```json
{"protocol":"gooq-signer/1.0","request_id":"req-1","profile":"3.2.35-54395","client":{"uin":10001,"guid":"00112233445566778899aabbccddeeff","qua":"V1_LNX_NQ_3.2.35_54395_GW_B"},"packet":{"command":"wtlogin.login","sequence":1,"body_hex":""}}
```

Each row below MUST return `400 INVALID_REQUEST`, `delivery:"not_sent"`, zero backend calls, and the shown `request_id` echo:

| Mutation | Expected echoed ID |
|---|---|
| unknown top-level key `"extra":1` | `"req-1"` |
| duplicate top-level `request_id` | `""` |
| wrong `protocol` `gooq-signer/2.0` | `"req-1"` |
| missing `profile` / mismatched `profile` | `"req-1"` |
| wrong-case/uppercase `guid` | `"req-1"` |
| uppercase/odd-length `body_hex` | `"req-1"` |
| decoded body > 1 MiB | `"req-1"` |
| command with space/non-ASCII/empty/>256 chars | `"req-1"` |
| `sequence` overflow (`2147483648`) or float (`1.0`) | `"req-1"` |
| `uin` negative/float/null | `"req-1"` |
| extra key inside `client` or `packet` | `"req-1"` |
| `Content-Type` missing/`text/plain` | `""` |
| query string `/gooq/v1/sign?x=1` | `""` with `404 NOT_FOUND` |

Additional classification vectors: `ErrWorkerBusy` → `503 SIGNER_BUSY/not_sent/retryable:true`; `ErrWorkerClosed`/`ErrWorkerUnavailable` → `503 SIGNER_UNAVAILABLE/not_sent/retryable:true`; bare pre-send `context.Canceled` → `408 REQUEST_ABORTED/not_sent`; `WorkerAmbiguousError{Cause: context.Canceled}` and `{Cause: context.DeadlineExceeded}` → `500 SIGNER_OUTCOME_UNKNOWN/unknown/retryable:false`; empty or >255-byte signature or >255-byte token/extra → `500 SIGNER_OUTCOME_UNKNOWN/unknown`.

---

## 14. Reference implementation map (informative)

| Concern | Reference location |
|---|---|
| v1 routes, auth, routing, legacy adapters, strict framing | `signer/handler.go`, `signer/json.go` |
| v1 health/sign/error schemas, validation and backend classification | `signer/handler_v1.go` |
| Protocol/interface constants | `signer.GooqSignerProtocolVersion`, `signer.GooqSignerInterfaceVersion`, paths `/gooq/v1/health`, `/gooq/v1/sign` |
| v1 client provider, response validation, outcome errors | `common/sign/gooq_signer_provider.go` (`GooqSignerProvider`, `GooqSignerError`, `ErrOutcomeUnknown`) |
| Pinned native backend and module verification | `signer/native*.go`, `signer/module.go`, `signer/profile*.go` |
| Isolated worker backend/IPC | `signer/worker_backend.go`, `signer/worker_protocol.go`, `cmd/gooq-signer/worker_mode.go` |
| Server CLI | `cmd/gooq-signer/main.go` (`-directory`, `-token-file`, `-version`, `-listen`, `-worker-isolation`) |
| PC CLI v1 format | `cmd/gooq/main.go` (`-sign-format gooq-v1`, default; token from `-sign-token-file` or `GOOQ_SIGN_TOKEN`) |

---

## 15. Acknowledgements and change control

Related upstream projects and their contributions are acknowledged in the repository [`ACKNOWLEDGEMENTS.md`](../../ACKNOWLEDGEMENTS.md), [`NOTICE.md`](../../NOTICE.md) and the rendered acknowledgements page. Upstream names do not imply endorsement of gooq.

This v1 document is versioned together with [GOOQ Signer Protocol 1.0](gooq-signer-protocol-v1.md) and the standard overview in [`README.md`](README.md). Any change to wire-visible behavior requires a new interface/protocol version and corresponding conformance vectors.
