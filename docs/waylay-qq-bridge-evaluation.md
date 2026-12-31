# waylay-qq-bridge protocol review and gooq hardening

Reference repository: <https://github.com/Micuks/waylay-qq-bridge> (commit `5890df0`, Apache-2.0).

## Review summary

Waylay is a pure-JavaScript NTQQ protocol stack (plus OneBot v11 / Milky / OneBot v12 bridges). Its protocol layer has optimization and hardening opportunities, primarily in the JS implementation rather than the QQ wire protocol itself:

- `src/protocol/transport.js`: `Buffer.concat` on every incoming TCP chunk, push dedup state not reset on reconnect, no single-flight `connect()`, and unbounded pending requests.
- `src/protocol/sso.js`: `zlib.inflateSync(payload)` without an output limit (decompression bomb / event-loop blocking risk).
- `src/protocol/client.js`: non-critical signing failures are logged and then sent without `secureInfo` (fail-open), unlike gooq's fail-closed default.
- `src/protocol/binary.js` / `pb.js`: per-primitive Buffer allocations and BigInt-heavy varint paths.
- `src/protocol/highway.js`: sequential block upload without retry/ACK validation; gooq's `highway/` already supports bounded concurrency, retry/backoff and ACK validation.
- `src/protocol/session-store.js` / `msg-store.js`: synchronous full-file JSON writes on session updates/flushes.

## Changes made in gooq

The review identified one concrete gap shared by both implementations: unbounded decompression of peer-controlled compressed payloads. gooq now enforces limits in:

- `protocol/system/sso.go`: `MaxInflatedPayload = 32 MiB`, `ErrPayloadTooLarge`, bounded `inflatePayload`.
- `message/forward.go`: 4 MiB limit for decompressed light-app/forward payloads.
- `protocol/service/message/gzip.go`: `MaxLongMessageBytes = 32 MiB` for long-message gzip payloads.

`message/snowluma` already had output budgets (`MaxRichCardOutputBytes`, `MaxRichCardMessageOutputBytes`). Tests cover each limit with compressed payloads larger than the allowed output.

gooq's protocol transport already has stronger request disposition tracking, per-session push history, configurable frame bounds, bounded retry/backoff, parallel Highway upload with ACK validation, and fail-closed signing; those were not changed.

## Follow-up: borrowed message metadata index

Waylay's protocol-layer `msg-store.js` was the main remaining piece worth borrowing. gooq now provides `message.MetaStore` (`message/meta_store.go`):

- stores `MessageMeta` (`msgId`, chat type, group/peer identifiers, message/client sequence, random, timestamp) with a `DefaultMetaStoreMaxEntries = 5000` bound;
- maintains a reverse `(chatType, peerKey, msgSeq) -> msgId` index with ownership protection when entries are updated/evicted;
- optional `Retain` pruning handles both Unix seconds and millisecond timestamps;
- optional debounced background flush (`DefaultMetaStoreFlushDebounce`) writes schema v1 JSON atomically via a same-directory temp file + rename with `0600` permissions, reloads on `OpenMetaStore`, and returns errors for corrupt/unsupported files;
- `SyntheticMessageID` and `RecordIncomingMessage` mirror Waylay's synthetic ID / incoming metadata mapping;
- `PCOptions.MessageMetaStore` and Android `Options.MessageMetaStore` optionally auto-record parsed `MessageReceiveEvent` metadata. The caller owns flush/close lifecycle.

Waylay's QQ频道 implementation remains kernel-mode only (`GuildService` not present in `WAYLAY_MODE=protocol`), so there is no protocol-level guild code to port; gooq still has no QQ Guild/Channel protocol service.
