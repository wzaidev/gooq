# Safe live acceptance harness

`internal/livetest` is an executable Go harness for a **single, explicitly authorized PC resumed-session acceptance arm**. It is not a checklist and it is not a unit-test substitute for QQ behavior. The package constructs the real `client.PCClient`, calls its protocol/web methods, subscribes to its event flow, attempts clean unregister, and emits a redacted JSON report.

No live network was used while developing or testing this package. Its tests use fake factories, fake PC backends, and counting fake network transports.

## Safety contract

- **No network by default.** `Runner` does not call its factory unless `ACIDIFY_LIVE_ACCEPTANCE=I_ACCEPT_LIVE_QQ_NETWORK` is present. `PCFactory` independently checks the same gate. Its TCP dialer and every HTTP client also check the gate immediately before transport use.
- **Separate mutation authorization.** One private text send additionally requires `ACIDIFY_LIVE_PRIVATE_SEND=I_AUTHORIZE_ONE_PRIVATE_TEXT`. A group text send additionally requires `ACIDIFY_LIVE_GROUP_SEND=I_AUTHORIZE_ONE_GROUP_TEXT`. Without these flags, baseline login and reads may run while the corresponding mutation is reported `SKIPPED`.
- **Resumed session only.** The adapter calls `PCClient.Online`, not `Login` or `QRCodeLogin`. It cannot clear credentials, fall back to QR login, print a QR URL, or wait in an unattended CAPTCHA flow.
- **Expected identity before dial.** The protected session's UIN must equal `expected_uin`. The post-login account read must return the same UIN. UID is checked for presence but never reported.
- **Allowlisted operations only.** Private, group, and QZone UINs are fixed by the validated plan. The adapter checks the UIN, operation, and exact outgoing text again before calling `PCClient`. The private target must appear in the fetched friend list; a group operation target must appear in the fetched group list.
- **One attempt, never replayed.** Login, private text, and group text each have a single-attempt guard. A send attempt is consumed before UID resolution, message construction, or network I/O. Any send error closes the adapter's mutation barrier. Transport errors/offline events after login also close it. A reconnect, timeout, cancellation, or unknown private outcome prevents a later group mutation.
- **No inferred delivery.** `SendFriendMessage` success is only `protocol.private_text=PASSED`. It is not recipient delivery. Sender echoes do not count as recipient evidence or matching inbound events from the recipient.
- **Bounded cleanup.** Event subscriptions are closed before intentional offline. After confirmed online, cleanup separately runs `Transport.PreOffline`, the real `BotOffline` service, and `PCClient.Close`. A pre-offline failure skips `BotOffline`, but `Close` still runs. Cleanup uses `context.WithoutCancel` plus the configured cleanup timeout.
- **Fail closed for missing support.** `IntegrationError` contains a symbolic code and precise dependency. The harness never converts an unavailable lifecycle capability into success.

## Plan

Parsing is strict JSON and performs no session, signer, file, or network access. Unknown top-level/target/signer fields, trailing JSON values, plans over 1 MiB, invalid targets, unsupported operations, and multi-variable experiments are rejected. `app_info` uses the existing complete `common.AppInfo` representation.

The signer URL and bearer token are **environment variable names**, not plan values. Unsigned compatibility fallback is always disabled. `legacy` selects NeoLuna's authenticated `{cmd,seq,src}` + matching-version provider and requires `token_env`; it does not select the older unauthenticated URL provider. A pure HTTP service emits `X-Acidify-Bare-Loader-Only`; ordinary live legacy/Lagrange providers reject that scope, and explicit BareLoader research providers are not selectable by a live plan and are rejected by `client.NewPC`.

Example with placeholder account numbers and paths (replace them locally; do not commit a real plan or session):

```json
{
  "version": 1,
  "expected_uin": 10000000001,
  "session": {
    "path": "/secure/acidify-acceptance/session.json"
  },
  "app_info": {
    "Os": "Linux",
    "Kernel": "Linux",
    "VendorOs": "linux",
    "CurrentVersion": "3.2.26-46494",
    "MiscBitmap": 32764,
    "PtVersion": "2.0.0",
    "SsoVersion": 19,
    "PackageName": "com.tencent.qq",
    "WtLoginSdk": "nt.wtlogin.0.0.1",
    "AppId": 1600001615,
    "SubAppId": 537345891,
    "AppClientVersion": 46494,
    "MainSigMap": 169742560,
    "SubSigMap": 0,
    "NTLoginType": 1
  },
  "signer": {
    "kind": "lagrange_v2",
    "url_env": "ACIDIFY_ACCEPTANCE_SIGN_URL",
    "token_env": "ACIDIFY_ACCEPTANCE_SIGN_TOKEN"
  },
  "targets": {
    "private": {
      "uin": 10000000002,
      "text": "acceptance probe: replace with a locally generated run identifier"
    },
    "group": {
      "uin": 10000000003,
      "operation": "fetch_info"
    },
    "qzone": {
      "uin": 10000000004,
      "operation": "home_feeds"
    }
  },
  "timeouts": {
    "login_ms": 60000,
    "operation_ms": 20000,
    "event_wait_ms": 5000,
    "cleanup_ms": 20000
  },
  "experiment": {
    "name": "lagrange-v2-candidate",
    "changes": [
      {
        "variable": "signer.kind",
        "baseline": "legacy",
        "candidate": "lagrange_v2"
      }
    ]
  }
}
```

### Targets and operations

| Target | Required | Supported operation | Effect |
| --- | --- | --- | --- |
| `private` | Yes | Exactly one plain `OutgoingText` segment | Requires friend-list membership and the private-send gate |
| `group` | No | `fetch_info` | Calls `FetchGroupExtraInfo`; no message mutation |
| `group` | No | `send_text` with non-empty `text` | Sends exactly one plain text segment with the group-send gate |
| `qzone` | No | `home_feeds` | Calls `GetQzoneHomeFeeds`; retains only the feed count |

Text must be non-empty valid UTF-8, at most 1024 bytes, and must not contain NUL. The private recipient must differ from the expected account. Group and QZone sections are optional; absent sections are `NOT_TESTED`/`NOT_CONFIGURED`.

Timeout values are milliseconds from 0 through 120000. Zero selects defaults: login 60 seconds, operation 20 seconds, inbound observation 3 seconds, and cleanup 20 seconds.

### One-variable experiments

An optional experiment must contain exactly one change. The plan is the **effective candidate arm**, so `candidate` must equal the corresponding effective plan value. Allowed variables are:

- `signer.kind` (`lagrange_v2`, `legacy`, or experimental `pure`; `pure` requires no `url_env`/`token_env`, uses the embedded guarded Linux 54395 backend, is rejected for real/resumed QQ Sessions with `ErrPureSessionUnsupported`, and is not an L4 or production-validity claim)
- `app_info.currentVersion`
- `group.operation`
- `qzone.uin`

The runner deliberately does not execute baseline and candidate sequentially. Use separate validated plan files and separate explicit invocations to compare arms. This prevents an experiment runner from replaying a mutation after an unknown first-arm outcome. Baseline/candidate values are not included in reports; their presence is an experiment declaration, not evidence that the other arm ran.

## Protected session input

`LoadProtectedSession` accepts only an absolute path to a bounded (1 MiB maximum), regular, non-symlink file. It checks `Lstat`/open-file identity and decodes with `common.SessionStoreFromJSON`.

On Unix, the file must be owned by the current user and grant no group/other permissions (normally `0600` or `0400`). The session must contain:

- the expected UIN and a non-empty UID/device name;
- non-empty A2 and D2 credentials;
- a 16-byte D2 key and 16-byte GUID.

On Windows, Go permission bits do not prove NTFS ACL protection. The default loader verifies the real DACL with bounded PowerShell queries: regular non-reparse-point file, current-user owner, and only current-user/SYSTEM/Administrators with `FullControl`. Broad or extra allow principals, incomplete rights, failed inspection, and files owned by another user fail closed. `PCFactory.SessionLoader` remains an integration point, not a bypass: only supply a loader after equivalent external protection verification. Do not replace it with an unverified `os.ReadFile` plus JSON decode.

Never commit the session, its JSON, A1/A2/D2/D2Key, QRSig, cookies, QR PNG, or a copied report containing those values.

## Invocation

Set the signer URL/token in the process environment, outside the repository. Then deliberately choose the gates. For a read-only baseline, set only the first variable:

```text
ACIDIFY_LIVE_ACCEPTANCE=I_ACCEPT_LIVE_QQ_NETWORK
ACIDIFY_LIVE_PRIVATE_SEND=I_AUTHORIZE_ONE_PRIVATE_TEXT
ACIDIFY_LIVE_GROUP_SEND=I_AUTHORIZE_ONE_GROUP_TEXT
```

The latter two are independent and optional. Setting an environment variable to `1` is intentionally insufficient.

Run the included entrypoint, which parses the plan, executes one arm, and prints only the redacted report:

```powershell
go run ./cmd/acidify-acceptance -plan C:\secure\acceptance\plan.json
```

Embedders can also call it from a Go entrypoint inside the parent module (Go's `internal` import rule applies):

```go
plan, err := livetest.ParsePlan(planBytes)
if err != nil {
    // Handle a local validation error; no network was opened.
}
report, runErr := (livetest.Runner{}).Run(ctx, plan)
redacted, err := livetest.RedactedJSON(report)
if err != nil {
    // Handle local encoding failure.
}
// Write redacted to the acceptance artifact. Do not serialize Plan, Session,
// client events, PC responses, or raw errors alongside it.
_ = runErr // ErrNetworkDisabled or a local validation error, when non-nil.
_ = redacted
```

A zero `Runner` uses `NewPCFactory`. Tests and embedders can instead supply `Runner.Factory`. Operational failures are represented in the report rather than returned with raw server/network details. `network_enabled=true` means the explicit gate was present; it does not mean login or any request succeeded.

## Execution and outcome model

A normal arm runs in this order:

1. Create the guarded real PC adapter and subscribe to lifecycle/inbound events.
2. Perform one resumed-session `Online` attempt.
3. Read account info and verify expected UIN; fetch friend and group lists.
4. Run optional QZone homepage read and optional `group=fetch_info`.
5. If authorized and all prerequisites hold, attempt the designated private text once.
6. If still safe, run the optional group operation once.
7. Query an injected recipient observer, if present; observe inbound events for the configured window.
8. Close subscriptions; separately attempt pre-offline, unregister, and close.

The report keeps these outcomes independent:

| Field | Meaning of `PASSED` |
| --- | --- |
| `login` | Resumed-session online completed with the expected connected/logged-in state |
| `protocol.account` | Account protocol response matched expected UIN |
| `protocol.friend_list`, `protocol.group_list` | List responses completed; counts only are retained |
| `protocol.private_text` | The private send protocol response was accepted; **not delivery** |
| `protocol.group` | The configured group read/send protocol call completed |
| `protocol.qzone` | Homepage response completed; count only is retained |
| `inbound_event` | A non-self message event from the designated private recipient, or a non-self event in the designated group, was observed |
| `recipient_confirmation` | An injected observer returned actual recipient-side evidence with `evidence=recipient_observer` |
| `unregister` | `BotOffline` was attempted and returned a successful protocol response |
| `close` | Local client close completed |

`NOT_TESTED` means evidence was not obtained; it is not failure or success. `SKIPPED` means a gate/prerequisite/barrier prevented the operation. `FAILED` is a definite local/protocol failure. `UNKNOWN` is used where a request may have reached the server but its outcome cannot be established; unknown sends are never retried.

With no `RecipientObserver`, recipient confirmation stays `NOT_TESTED` even after a successful send and matching sender-side events. An observer receives sender/recipient UINs, returned sequence/send time, and the exact `clientSequence`/`random` serialized in the send request—never the message body. If either exact correlation value is unavailable, the runner does not call the observer and reports `RECIPIENT_CORRELATION_UNAVAILABLE`. Implementations must inspect a real recipient session/event/history. A plan boolean, sender echo, manual assertion, or send response cannot mark this outcome passed.

`HistoryRecipientObserver` is the bounded history implementation. It accepts a caller-supplied, separately authorized online recipient `PCClient`, verifies that its UIN is the designated recipient, and makes one latest-30 friend-history query. Confirmation requires exactly one friend record matching sender UIN, recipient-side peer direction, request `clientSequence`, request `random`, and send time. A sender-side self echo, near match, or duplicate match cannot confirm delivery. A miss remains `NOT_TESTED`, not proof of non-delivery; lookup errors and ambiguity remain `UNKNOWN`. The observer does not create/login a recipient session, resend, compare message bodies, or synthesize URLs/`MsgInfo`, and it is not installed by default.

`TransportAuditor` exposes a separate sanitized `TransportAuditSnapshot`: the current connection generation and request records with `RequestID`, sequence, generation, write/response milestones, outcome and symbolic reason. `SendPacketWithDisposition` and `Session.RequestWithDisposition` provide the same evidence to direct callers, while legacy dispatcher calls automatically enter the journal. Only a request that never entered its first socket `Write` can be `NOT_WRITTEN`; partial/zero-count write errors, post-write cancellation/timeout, response loss, Close and reconnect are `UNKNOWN`. A decoded response wins later cancellation/close, including when its result publication races a write error. Completed history is bounded to 256 after audited callers take their return values; active and not-yet-returned records are retained. The snapshot is not included in `Report` and is never used to repair a missing mutation association.

PC message mutations use `service.CallWithDisposition` through the forced-offline wrapper and `Transport.SendPacketWithDisposition`, returning the exact same socket request's metadata through `MessageSendOptions.Disposition` and `ProtocolResult.TransportDisposition`. Runner validates nonzero `RequestID`, exact dispatcher sequence and coherent generation/write/response states; it never correlates from the latest history record, business sequence or message `clientSequence/random`. `NOT_WRITTEN` becomes `NOT_TESTED` without an automatic retry and does not block an independent group mutation. Post-write `UNKNOWN` becomes `OUTCOME_UNKNOWN_NO_REPLAY` and closes the later-mutation barrier. `RESPONSE_DECODED` permits normal business success/error classification only; success is `PROTOCOL_RESPONSE_ONLY`, not delivery. Missing, stale, duplicate or ambiguous metadata is `TRANSPORT_DISPOSITION_UNAVAILABLE` and closes the barrier. Local pre-mutation guards retain their original `SKIPPED/FAILED` codes, while a joined correlation failure cannot be hidden by a guard error.

## Redacted JSON

Always use `RedactedJSON`, not `json.Marshal(report)` on a modified report and never serialize the plan/session/client directly. The report contains:

- schema version and RFC 3339 timestamps;
- symbolic outcomes, counts, and integration codes;
- UINs masked to `****` plus at most the final four digits;
- numeric app client version, signer kind, target operation, and experiment name/variable.

It excludes session paths, full UINs, message bodies, QZone content, URLs, QR data, cookies, tickets, signatures, UIDs, nicknames, raw protocol payloads, and raw error strings. A final sanitizer constrains symbolic fields and changes an unsupported recipient `PASSED` back to `NOT_TESTED`.

## Remaining P0 integration dependencies

These are explicit follow-up items, not silently mocked capabilities:

1. **Windows protected-file verification — `WINDOWS_SESSION_DACL_VERIFIER_REQUIRED`.** Add a real NTFS DACL verifier that permits only the intended current user and required system principals, then wire it to `verifySessionFileProtection`. Until then, the default Windows file loader refuses live use.
2. **Live validation of connection generation and request disposition.** The transport/session state machine, exact audited dispatcher→PC→Runner association, outcome/barrier matrix and stale/duplicate defenses are implemented offline. Remaining work is real QQ validation of server processing, reconnect behavior and recipient outcomes. Current behavior remains one attempt with transport-error barriers and `UNKNOWN` rather than replay; decoded transport responses are not business or delivery proof.
3. **Recipient live-session integration and acceptance.** Exact request correlation and the bounded `HistoryRecipientObserver` are implemented with offline fakes. Remaining work is explicit construction/lifecycle management of a separately authorized online recipient session and real QQ validation of the history field mapping and observation window. No default observer is installed, and no offline test is recipient-delivery evidence.
4. **Optional reconnect suppression for acceptance mutations.** Existing transport reconnect behavior is preserved. A P0 lifecycle option that suspends automatic reconnect during a designated mutation would reduce conservative barriers; it must still abandon rather than replay pending requests.

Unit tests, fake factories, fake sender responses, and redacted reports are supporting evidence only. A real acceptance claim requires the corresponding live outcome and, for delivery, actual recipient-side evidence.
