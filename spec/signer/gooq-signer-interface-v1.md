# GOOQ Signer Interface Format 1.0

Status: **Normative new interface standard (v1.0)**.

This document defines the **GOOQ Signer Interface Format 1.0** (`gooq-signer-http/1`), the wire-level HTTP/JSON format used by the new GOOQ signing service under `/gooq/v1/*`. It is intentionally independent of legacy V2 and legacy v1 payloads. Those older payloads are documented only as compatibility adapters in [Compatibility](#9-compatibility-adapters).

This document is one of two complementary standards:

1. **GOOQ Signer Interface Format 1.0** (this document): endpoints, JSON shapes, field constraints, headers, limits and error envelopes.
2. **GOOQ Signer Protocol 1.0** ([`gooq-signer-protocol-v1.md`](gooq-signer-protocol-v1.md)): request lifecycle, outcome classes, retry rules, worker isolation, concurrency, readiness and conformance.

Normative key words **MUST**, **MUST NOT**, **SHOULD**, **MAY** are used as defined in RFC 2119/8174.

---

## 1. Design goals

The interface format is designed to be:

- **Independent of transport libraries and upstream clients.** A client only needs JSON over HTTP.
- **Self-describing and strict.** Every object has an exact, case-sensitive key set. Unknown keys, duplicate keys, `null` required fields, wrong types and non-canonical hex are rejected.
- **Versioned at both the path and body level.** The path carries `/v1`; JSON carries `"protocol":"gooq-signer/1.0"` and the health document carries `"interface":"gooq-signer-http/1"`.
- **Fail-closed and outcome-classifying.** Errors expose a symbolic code, a category, a retryability hint and whether the request was definitely not delivered (`not_sent`) or may have reached the signer backend (`unknown`).
- **Safe for secrets.** Requests and responses never include bearer tokens, raw native errors, stack traces or backend diagnostics in error envelopes. Signature bytes are returned only in a successful response.

---

## 2. Transport, framing and headers

### 2.1 Transport

- A server MUST listen only on TLS or plain HTTP bound to a trusted loopback address (`127.0.0.1` or `::1`).
- Plain HTTP on a non-loopback address MUST be rejected by clients. HTTPS SHOULD use TLS 1.2 or newer.
- Redirects (`3xx`) MUST NOT be followed by either side. Clients MUST treat any redirect as an invalid/unknown response.
- A server MUST reject a request with a query string or fragment (`?`/`#`) on `/gooq/v1/*`.
- A server MUST reject `Transfer-Encoding` and `Content-Encoding` on signing requests. Requests use a bounded `Content-Length` body.

### 2.2 Authentication

- Every `/gooq/v1/*` request requires exactly one header:

  ```http
  Authorization: Bearer <token>
  ```

- Missing, duplicated or non-matching headers return `401 UNAUTHORIZED` using the GOOQ error envelope (except when the route itself is unknown; authentication is checked first).
- The reference server token format is **64 lowercase hexadecimal characters** (32 random bytes). Tokens MUST NOT appear in URLs, logs, command-line arguments or Git.
- Token comparison MUST be constant-time and independent of request body parsing.

### 2.3 Request and response headers

Signing requests MUST send:

```http
Content-Type: application/json
Authorization: Bearer <token>
```

The `/gooq/v1/sign` request body MUST be a complete JSON object with a known `Content-Length` in `[1, max_request_bytes]`. Responses use:

```http
Content-Type: application/json
Cache-Control: no-store
X-Content-Type-Options: nosniff
```

If the backend is an explicitly scoped `pure`/bare-loader research backend, the server MUST add:

```http
X-Gooq-Bare-Loader-Only: true
```

A normal session client MUST reject responses carrying that header. Only an explicitly constructed research provider may require it.

### 2.4 JSON canonical rules

- JSON field names are case-sensitive and encoded as UTF-8.
- Required fields MUST be present and MUST NOT be `null`.
- Objects have an exact key set; unknown fields and duplicate keys are rejected with `400 INVALID_REQUEST` (or `INVALID_RESPONSE` on the client side).
- Hex strings in the new interface are canonical **lowercase** hexadecimal with an even number of characters unless a field explicitly states otherwise.
- Integers are JSON numbers and MUST fit the declared range; floats, strings and overflow are rejected.

---

## 3. Endpoint discovery and health

### 3.1 `GET /gooq/v1/health`

Health is authenticated. It is a **readiness and discovery** endpoint and MUST NOT invoke the signing backend's `Sign` operation.

`200 OK` when ready, `503 Service Unavailable` when not ready. Both use the same schema:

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

Field rules:

| Field | Type | Meaning |
|---|---|---|
| `protocol` | string | Always `gooq-signer/1.0` for this major version. |
| `interface` | string | Always `gooq-signer-http/1` for this interface format. |
| `ready` | boolean | `true` only when the signing profile, module hashes/dependencies and backend are ready enough to accept a new signing attempt. Readiness never proves QQ acceptance. |
| `profile.version` | string | Exact active profile version, e.g. `3.2.35-54395`. |
| `profile.module_sha256` | string | 64 lowercase hex characters of the verified official module. |
| `profile.signature_validity` | string | MUST be `NOT_VERIFIED_WITH_QQ` unless independent QQ acceptance evidence exists for that exact profile. |
| `limits.max_packet_bytes` | integer | Maximum decoded signing packet body bytes (`1048576`). |
| `limits.max_request_bytes` | integer | Maximum JSON request body bytes (`2101248`). |
| `capabilities.sign` | boolean | Whether `/gooq/v1/sign` is available. |

A `503` health response still has this schema with `"ready":false`; it does not use the error envelope.

---

## 4. Signing endpoint

### 4.1 `POST /gooq/v1/sign`

#### Request schema

Exact top-level keys:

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

Top-level fields:

| Field | Type | Required constraints |
|---|---|---|
| `protocol` | string | Exact value `gooq-signer/1.0`. |
| `request_id` | string | `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`. Unique per client attempt; correlation only, not a server-side idempotency key. |
| `profile` | string | MUST equal the active backend profile version and the version encoded in `client.qua`. |
| `client` | object | Exact keys `uin`, `guid`, `qua`. |
| `packet` | object | Exact keys `command`, `sequence`, `body_hex`. |

`client` fields:

| Field | Type | Required constraints |
|---|---|---|
| `uin` | signed 64-bit integer | `>= 0`; account UIN associated with the request. |
| `guid` | string | Exactly 32 lowercase hex characters (`^[0-9a-f]{32}$`). |
| `qua` | string | A PC QUA matching the profile, currently `V1_LNX_NQ_<version>_<build>_GW_B`; its `<version>_<build>` MUST equal `profile`. |

`packet` fields:

| Field | Type | Required constraints |
|---|---|---|
| `command` | string | Non-empty, length `<= 256`, only `[A-Za-z0-9_.-]`. |
| `sequence` | signed 32-bit integer | Range `-2147483648..2147483647`. Callers MUST use a fresh sequence for every new signing attempt; replaying an old sequence is forbidden by the protocol. |
| `body_hex` | string | Lowercase even-length hex, `len(body_hex) <= 2 * 1048576`; decoded bytes `<= 1048576`. Empty string is valid and represents an empty packet body. |

#### Success response

`200 OK`, exact top-level keys:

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
    "sign_hex": "aa",
    "token_hex": "",
    "extra_hex": "10"
  }
}
```

| Field | Rule |
|---|---|
| `protocol` | Exact `gooq-signer/1.0`. |
| `request_id` | MUST exactly echo the request's `request_id`. |
| `status` | Exact `signed`. |
| `profile.version` | Exact active profile and request profile. |
| `profile.module_sha256` | 64 lowercase hex characters of the verified module. |
| `profile.signature_validity` | `NOT_VERIFIED_WITH_QQ` unless QQ acceptance evidence is published for that exact profile. |
| `signature.sign_hex` | Lowercase hex; decoded non-empty and `<= 255` bytes. |
| `signature.token_hex` | Lowercase hex; decoded `0..255` bytes; an explicit empty string means empty token, not absence. |
| `signature.extra_hex` | Lowercase hex; decoded `0..255` bytes; an explicit empty string means empty extra. |

There are no other success statuses. A `200` response with any other `status`, missing field, non-canonical hex or wrong `request_id` is an **invalid response** and the protocol requires the client to treat the outcome as unknown.

#### Error response

All non-2xx `/gooq/v1/*` responses except health-readiness use this exact envelope:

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

| Field | Rule |
|---|---|
| `protocol` | Exact `gooq-signer/1.0`. |
| `request_id` | Echo the syntactically valid request ID when it was parsed; `""` when no valid ID could be parsed (e.g. auth failure, malformed JSON, unknown route). |
| `status` | Exact `error`. |
| `error.code` | Symbolic code from the table below. |
| `error.category` | One of `client`, `authentication`, `routing`, `transport`, `admission`, `backend`, `lifecycle`. |
| `error.retryable` | Boolean; `true` ONLY when `delivery == "not_sent"` and a caller MAY make a **new** request (new ID and new sequence) after backoff. |
| `error.delivery` | `not_sent` or `unknown` as defined in the protocol document. |

### 4.2 Error code table

| HTTP | `code` | `category` | `retryable` | `delivery` | Meaning |
|---:|---|---|---|---|---|
| 400 | `INVALID_REQUEST` | `client` | `false` | `not_sent` | Any schema/field/profile/QUA/hex/limit/content-type/Content-Length error. No backend call was made. |
| 401 | `UNAUTHORIZED` | `authentication` | `false` | `not_sent` | Missing, duplicated or wrong bearer token. |
| 404 | `NOT_FOUND` | `routing` | `false` | `not_sent` | Unknown path, method or disallowed query. |
| 408 | `REQUEST_ABORTED` | `transport` | `false` | `not_sent` | Request context was canceled/timed out before the backend could be invoked, or a context backend reported a definite pre-send abort. |
| 500 | `SIGNER_OUTCOME_UNKNOWN` | `backend` | `false` | `unknown` | The backend was invoked and failed, crashed, returned an invalid signature shape, or otherwise may have signed. Never retry automatically. |
| 503 | `SIGNER_BUSY` | `admission` | `true` | `not_sent` | Definite pre-send admission/queue rejection. A caller may retry as a brand-new request after backoff. |
| 503 | `SIGNER_UNAVAILABLE` | `lifecycle` | `true` | `not_sent` | Definite pre-send closed/unavailable backend or worker startup failure. A caller may retry as a brand-new request after backoff. |

`retryable: true` NEVER means "replay the same request". The protocol requires a fresh `request_id` and fresh `sequence` for every new attempt.

---

## 5. Limits and resource bounds

| Limit | Value | Applies to |
|---|---:|---|
| `max_packet_bytes` | `1048576` (1 MiB) | Decoded `packet.body_hex`. |
| `max_request_bytes` | `2101248` (`2 * 1048576 + 4096`) | Raw JSON request body. |
| `request_id` | 1–128 chars | Request and response envelopes. |
| `profile.version` | server-defined pinned string | Must match QUA and backend. |
| `sign_hex` decoded | 1–255 bytes | Success response. |
| `token_hex` decoded | 0–255 bytes | Success response. |
| `extra_hex` decoded | 0–255 bytes | Success response. |
| `command` length | 1–256 chars | Request. |

Servers MUST enforce these limits before decoding/calling the backend. Clients MUST reject responses exceeding the response body bound (1 MiB in the reference client) and invalid lengths.

---

## 6. Health-readiness response vs error envelope

`GET /gooq/v1/health` is the only endpoint that returns `503` without the error envelope: it returns the health document with `ready:false`. All other non-2xx `/gooq/v1/*` responses use the error envelope.

Health is not a signing acceptance proof:

- `ready:true` only means the service can attempt a signing call.
- `signature_validity` MUST remain `NOT_VERIFIED_WITH_QQ` unless separately published QQ acceptance evidence exists.
- A 48-byte signature, health response or synthetic KAT does not prove QQ server acceptance.

---

## 7. Versioning

- The URL major segment `/gooq/v1/` and the JSON `protocol` string are both versioned.
- A v1 server MUST reject a request whose `protocol` is not exactly `gooq-signer/1.0` with `400 INVALID_REQUEST`.
- New optional fields are **not** allowed inside v1 objects; all v1 objects have exact key sets. Incompatible or additional fields require `/gooq/v2/` and a new `protocol` value.
- Health advertises `interface` and `capabilities` so clients can discover whether the new interface is present. Clients MUST NOT silently downgrade from `/gooq/v1/*` to legacy `/api/sign/sec-sign` or `/`.

---

## 8. Examples

### 8.1 Health

```bash
curl -sS \
  -H "Authorization: Bearer $GOOQ_SIGNER_TOKEN" \
  http://127.0.0.1:8080/gooq/v1/health
```

### 8.2 Sign

```bash
curl -sS \
  -H "Authorization: Bearer $GOOQ_SIGNER_TOKEN" \
  -H "Content-Type: application/json" \
  --data '{"protocol":"gooq-signer/1.0","request_id":"req-1","profile":"3.2.35-54395","client":{"uin":10001,"guid":"00112233445566778899aabbccddeeff","qua":"V1_LNX_NQ_3.2.35_54395_GW_B"},"packet":{"command":"wtlogin.login","sequence":1,"body_hex":"00ff10"}}' \
  http://127.0.0.1:8080/gooq/v1/sign
```

### 8.3 Error

```json
{
  "protocol": "gooq-signer/1.0",
  "request_id": "req-1",
  "status": "error",
  "error": {
    "code": "INVALID_REQUEST",
    "category": "client",
    "retryable": false,
    "delivery": "not_sent"
  }
}
```

---

## 9. Compatibility adapters

The reference `cmd/gooq-signer` also serves older endpoints for existing clients:

| Endpoint | Purpose | Status |
|---|---|---|
| `GET /health` | legacy readiness (`ready/version/module_sha256/signature_validity`) | Compatibility adapter; not part of GOOQ Interface 1.0. |
| `POST /api/sign/sec-sign` | legacy V2 Sign API | Compatibility adapter; not the GOOQ standard. |
| `POST /` | legacy v1 API | Compatibility adapter; deprecated. |

New clients MUST use `/gooq/v1/health` and `/gooq/v1/sign`. The compatibility endpoints do not carry GOOQ v1 request IDs, structured delivery/retry metadata or strict exact-key semantics; do not mix their payloads with GOOQ v1 payloads.

---

## 10. Server and client conformance checklist for the interface

A conforming server MUST:

1. Serve `/gooq/v1/health` and `/gooq/v1/sign` with the exact schemas above.
2. Require exactly one `Authorization: Bearer <token>` header on every `/gooq/v1/*` request.
3. Reject unknown/duplicate keys, null required fields, wrong types, uppercase/non-even hex, query strings, unsupported encodings and oversize requests before backend invocation.
4. Validate `protocol`, `profile`, `client.qua`, GUID format and limits.
5. Echo valid `request_id` in signing responses/errors.
6. Return structured error envelopes with `code/category/retryable/delivery`.
7. Return `signature_validity = NOT_VERIFIED_WITH_QQ` until independent QQ acceptance is published.
8. Set `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`.
9. Propagate the `X-Gooq-Bare-Loader-Only` scope header for research backends.

A conforming client MUST:

1. Implement `/gooq/v1/*` without silently falling back to legacy endpoints.
2. Send canonical lowercase hex, exact request keys and a unique `request_id`.
3. Validate exact response keys, echoed `request_id`, `protocol`, profile version/module hash, signature validity marker and hex/length constraints.
4. Reject responses with unexpected scope marker unless explicitly constructed as a scoped research client.
5. Treat malformed/redirect/transport failures as outcome-unknown under the protocol document.