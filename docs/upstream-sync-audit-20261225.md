# Upstream Acidify sync audit — 2026-12-25

## Snapshots

- Local original `acidify` snapshot: `35d417e627b221411a9dc026ce6093915e3b87af` (2026-12-04, v1.8.3).
- Upstream `LagrangeDev/acidify` `main`: `74b6196c3ad03f63df94605f89f73d134e4b6b0f` (2026-12-24).
- Upstream tarball SHA-256: `67ca21bb6438154c12ddc0aeae680d11e896811f7cf21e764be133628a16b78c`.
- The local snapshot is **not an ancestor** of current upstream `main` (GitHub compare 404): on 2026-12-12 upstream rebuilt Acidify 2.0/Yogurt on a new history. A normal fast-forward is not possible.
- 54 commits exist on upstream `main` between 2026-12-12 and 2026-12-24.

## Feature comparison

### Missing in gooq

| Upstream feature | Evidence / gooq gap |
|---|---|
| Voice transcription request API/events | No `requestVoiceTranscription`/`TranscribeVoice`/`VoiceTranscription` counterpart in gooq Go packages. |
| Friend category management | gooq can assign a friend category (`SetFriendCategory`) and parse category names in friend pages, but lacks fetch/create/delete/reorder/rename category APIs. |
| Set friend do-not-disturb | gooq reads `IsDoNotDisturb` and emits `FriendDoNotDisturbChangeEvent`, but has no setter service. |
| Custom face description API | gooq has add/fetch/delete custom face; lacks fetch custom-face descriptions and modify desc(s). |
| Full Collection API | gooq `web.GetCollectionList` is read-only list; lacks contents/full items/custom groups/group mappings/user info/file download/create text/media/edit/delete write APIs. |
| Structured KickInfo / KickedType / passive UnRegister | gooq has a strong forced-offline state machine and KickNT transformer but only emits reason string `BotOfflineEvent`; no structured kick info/types or passive UnRegister parity. |
| Friend delete event | gooq has `DeleteFriend` protocol call, but no corresponding friend-deleted event model/transformer. |
| Special care / member special concern flags | Parsing absent in gooq contacts/member models (special title is distinct and already exists). |
| Market face packages/keys/tab API | gooq parses incoming market-face elements but lacks package/key fetch APIs and typed corrected market-face tab enum. |
| Group album read-only metadata API | gooq has older album list/upload QWeb operations; lacks Acidify 2.0 main-page counters, paged albums, album info, paged media list and rights APIs. |
| `fetchWholeMute` query | gooq has setter `SetGroupWholeMute` and whole-mute events, but no matching query API found. |
| Ptlogin cipher WebApi | gooq has ClientKeyInfo/PSKey/cookies; no ptlogin cipher method. |
| RawSsoPacket observation API | gooq has transport request disposition but no public raw SSO outgoing/response/push observation API matching `RawSsoPacket`. |
| Dataline typed event/parser/download API | gooq has `protocol/dataline` codec/decode helpers and push wiring, but no typed `DatalineMessage`/event/parser and `getDatalineFileDownloadUrl` API matching upstream. |

### Already covered or partially equivalent

| Upstream feature | gooq status |
|---|---|
| Highway parallel upload | gooq already has `highway.Uploader.UploadParallel` with worker concurrency; still compare upstream commit `fbf0035` for edge-case fixes. |
| Slice upload/media upload rewiring | gooq has `flash` slice/FlashTransfer and media upload paths; upstream `3620aa44` renamed/reimplemented semantics, so behavior parity needs dedicated diff. |
| Qzone feeds/details/comments/replies | gooq has `GetQzoneFeeds` and generic `GetQzoneFeedDetail/PublicComments/PublicReplies`; upstream added typed `QzoneApi` methods and FeedsReader. Functionality is largely present with a different API shape. |
| Friend do-not-disturb read/events | Implemented in gooq cache/events; only setter is missing. |
| ClientKeyInfo WebApi | gooq has `protocol/ext.ClientKeyInfo`/`ForceFetchClientKey`; ptlogin cipher remains missing. |
| Group whole mute setter/events | Implemented; only query API gap. |
| Unknown/old Acidify 1.x features | gooq retains broad legacy coverage from its original port (files, messages, media, web, login, lifecycle, signer), not all represented in upstream 2.0 yet. |

### Platform/architecture tools absent by design

- acidify-js / `@JsPlainObject` exports and KSP code generation.
- acidify-bot runtime classes and Acidify 2.0 aggregate `api` layer.
- acidify-milky-bridge and Yogurt HTTP/WebSocket runtime.
- Upstream Maven/npm/publish workflows.

These are Kotlin/JS/Yogurt ecosystem deliverables, not Go protocol features. If Milky compatibility is required, implement it as a separate Go package above the gooq client rather than mixing it into protocol adapters.

### Existing gooq advantages not in this audit scope

- Pinned native signer profiles (`3.2.19-39038`, `3.2.35-54395`, `3.2.36-55123`), worker isolation, bounded queue and sanitizer/fault tests.
- Unified PC/Android Go module and top-level facade.
- GOOQ Signer Protocol 1.0 proposal.
- Explicit transport request disposition and recipient correlation for acceptance tests.

## Recommended sync order

1. Voice transcription API/events.
2. Friend categories + set DND + friend delete event + special care flags.
3. Custom-face descriptions and Collection CRUD.
4. Market face package/key/tab APIs.
5. Structured KickInfo/passive UnRegister and RawSsoPacket observation.
6. Typed group album read-only APIs and fetchWholeMute, ptlogin cipher, Dataline typed APIs.
7. Audit Highway/slice upload behavior against upstream commits; keep gooq API names stable.

Every port requires wire/Schema evidence, unit tests and a clear distinction between offline validation and real QQ acceptance.

## Implementation progress (2026-12-25)

Completed and tested in `d594a7c` plus follow-up work:

- Voice transcription group/c2c services and PC helper.
- Friend categories fetch/create/delete/update; upstream `0x10eb_1` SetFriendCategory replaces old `0x1255_0` (zero backward-compat requirement).
- Set friend do-not-disturb `0x5d6_19`.
- Ptlogin cipher `0x773_0`.
- Market face packages/keys APIs and tab types.
- Friend delete/category/special-care events and structured `KickInfo`/`KickedType`.
- Friend do-not-disturb/special-care/ring-id flags and member special-concern parsing.
- Correction: custom-face descriptions were already implemented (`FetchCustomFaceDetail`/`ModifyCustomFace`); audit table above should treat them as covered.

Additional completed: `FetchGroupExtraInfoResult.IsWholeMuted` now requests/decodes `shutUpAllTimestamp` and computes whole-mute state (covers fetchWholeMute).

Collection API completed against Acidify 2.0's Weiyun Collector protocol (`internal/context/WeiyunCollectorTransport.kt`, `api/CollectionApi.kt`, `internal/proto/collection/*.kt`):

- Added full collection protobuf schemas in `protocol/schemas/acidify/collection_*.go` with request-field presence matching Kotlin's no-default fields (zero values are not elided).
- Replaced the old TS `web.GetCollectionList` implementation with upstream cmd 20000 framing: magic `0x20130329`, version 1, `WeiyunMsgHeadReq` (appId 1600001602, version 1552, loginType 27, major/minor 8/9), cookie `appid=1600001602`, and `WeiyunMsgBodyReq/Rsp`.
- Implemented `FetchCollectionItems`, `FetchCollectionContents`, `FetchCollectionFullItems`, `FetchCollectionCustomGroups`, `FetchCollectionGroupMappings`, `FetchCollectionUserInfo`, `ApplyCollectionFileDownload`, `CreateCollectionTextItem`, `CreateCollectionMediaItem` (reserved unsupported error matching Acidify), `EditCollectionItem`, and `DeleteCollectionItems` in `web/collection.go`, plus `PCClient` wrappers in `client/collection.go`.
- Added wire/mapping/error tests for every command, including unsigned custom-group timestamp conversion, rich-media parsing, hex attachment conversion, download URL/cookie/thumbnail suffix, Ktor-compatible query component encoding, HTML escaping, all summary/content request mappings, and exact zero-field presence.

Remaining: typed group-album read-only metadata API, RawSsoPacket public observation API, typed Dataline parser/events/download API, optional Milky/JS/Yogurt bridge decisions.
