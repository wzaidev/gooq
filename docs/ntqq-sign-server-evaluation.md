# ntqq-sign-server evaluation and signing optimizations

Reference repository: <https://github.com/Micuks/ntqq-sign-server> (cloned locally for analysis; commit `588d7f4`, AGPL-3.0).

## What the project does

- Self-hosted native signer that loads official `wrapper.node` and calls its internal signing function with the same `(cmd, src, len, seq, out[0x300])` ABI used by gooq's Neoluna/SignServer shim.
- Serializes native calls because the module has process-global VM/PRNG state.
- Provides a compatibility HTTP surface (legacy v1, V2 `sec-sign`, health/appinfo/stats) and a startup self-test.
- Offers an optional `--hybrid`/`pure-sign-server` optimization that caches recovered cipher state per `(cmd, MD5(src))` and computes later counter variations in pure Python.

## What was evaluated and not adopted

1. **Hybrid/pure cipher caching** — its `pure_cipher.py` implements the legacy 32-byte signature format (QQ 3.2.27/3.2.19 era). The project explicitly bypasses caching when the module emits 48-byte signatures, which is what the current pinned `3.2.35-54395` and `3.2.36-55123` profiles produce in our acceptance evidence. Caching signatures or replaying inputs across attempts would also contradict the GOOQ Signer Protocol 1.0 fresh-attempt/no-replay and fail-closed worker-generation semantics.
2. **Offset pattern auto-detection** — gooq deliberately requires a manifest-pinned entry offset, module SHA-256 and dependency hashes. Production never auto-detects an unverified offset from binary patterns.
3. **Startup signing self-test** — gooq health/readiness is non-signing by protocol; startup only verifies module/profile/dependency hashes and worker READY identity. A signing self-test would consume native state and blur the `NOT_VERIFIED_WITH_QQ` acceptance boundary.
4. **Pure/non-native signing** — removed from gooq and not reintroduced.

## Optimizations adopted in gooq

`signer/native_linux.go` now reuses per-backend C-call buffers (`commandBuf`, `bodyBuf`, `outputBuf`) while holding the existing serialization mutex. Previously every native call performed three C heap allocations (`C.CString`, `C.malloc` body, `C.malloc` output) plus frees. The reused buffers are separate byte-only Go allocations (no Go pointers inside) and C never retains them after `neoluna_sign` returns, so cgo pointer rules are preserved.

Output extraction is in `signer/native_output.go` (`decodeNativeOutput`) and copies all non-empty fields into one Go allocation, preserving `nil` for empty token/extra. Unit tests in `signer/native_output_test.go` cover bounds, 255-byte maximums, empty signature rejection and nil empty fields.

These changes are call-layer optimizations only; they do not cache or replay native results and do not change the GOOQ Signer Standard 1.0 wire or protocol behavior.

## Verification boundary

The buffer-reuse path is Linux amd64 + cgo only, so it is compiled and tested by Linux CI; real-module throughput requires a verified `wrapper.node` on a Linux host. Local Windows runs cover `decodeNativeOutput` unit tests. No QQ acceptance claim is made.