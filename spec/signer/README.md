# GOOQ Signer standards

GOOQ Signer Protocol 1.0 is made of two separate, normative documents:

1. **[GOOQ Signer Interface Format 1.0](gooq-signer-interface-v1.md)**
   - The new HTTP/JSON interface format (`gooq-signer-http/1`).
   - Endpoints `/gooq/v1/health` and `/gooq/v1/sign`.
   - Exact JSON request/response/error schemas, field constraints, limits, headers and HTTP status mapping.
   - Implemented by `signer.NewHandler` / `cmd/gooq-signer` and `sign.NewGooqSignerProvider` / `cmd/gooq -sign-format gooq-v1`.

2. **[GOOQ Signer Protocol 1.0](gooq-signer-protocol-v1.md)**
   - The behavioral protocol (`gooq-signer/1.0`).
   - Client/server lifecycle, request identity, pre-send vs ambiguous outcomes, retry prohibition, worker generations, cancellation, readiness, shutdown, conformance and security requirements.

The legacy V2 endpoint (`POST /api/sign/sec-sign`) and legacy v1 endpoint (`POST /`) remain only as compatibility adapters and are not part of the new standard.

The rendered Chinese documentation site pages are:

- `website/reference/signer-interface.md`
- `website/reference/signer-protocol.md`
