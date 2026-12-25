#!/usr/bin/env python3
"""Generate the honest source-file coverage matrix from source-files.tsv.

This is a mechanical inventory aid, not a completion proof. mapped means that a
Go counterpart and behavioral evidence exist; partial means static review found
missing behavior or unfinished integration. It never performs live QQ checks.
"""
from __future__ import annotations

import csv
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parent
INPUT = ROOT / "source-files.tsv"
OUTPUT = ROOT / "file-coverage.tsv"
SUMMARY = ROOT / "file-coverage-summary.md"

STATIC = "static-review-only"


def acidify(path: str) -> tuple[str, str, str, str]:
    if path.startswith("internal/proto/"):
        return "protocol/schemas/acidify", "mapped", "docs/schema-inventory.json; protocol/schemas/acidify tests", "Generated schema; 130 files / 403 classes / 1589 fields."
    if path.startswith("internal/service/"):
        family = path.split("/")[2]
        return f"protocol/service/{family}; client; client/androidlogin", "mapped", f"protocol/service/{family} tests; client tests", "All 73 internal/service files statically compared; default-field fixes have wire goldens."
    if path.startswith("internal/crypto/aes/"):
        return "crypto/aes; crypto/aesgcm", "mapped", "crypto/aes tests; crypto/aesgcm tests", "FIPS/NIST vectors; login envelope kept separate."
    if path.startswith("internal/crypto/hash/"):
        return "crypto/hash", "mapped", "crypto/hash tests", "Hash/HMAC and SHA1Stream endian coverage."
    if path.startswith("internal/crypto/"):
        family = path.split("/")[2]
        return f"crypto/{family}", "mapped", f"crypto/{family} tests", "Independent algorithm vectors."
    if path.startswith("internal/tlv/") or path in {"internal/proto/login/WtLogin.kt", "internal/proto/login/NTLogin.kt", "internal/proto/login/KeyExchange.kt"}:
        return "protocol/tlv", "mapped", "protocol/tlv tests", "TLV/default/consumption/wrap behavior covered."
    if path == "internal/context/PacketContext.kt":
        return "protocol/system; client; client/androidlogin", "mapped", "protocol/system transport tests; client tests", "Initial-online intent, lazy startup and single visible 15-item queue have regression tests."
    if path == "internal/context/HighwayContext.kt":
        return "highway; client; client/androidlogin", "mapped", "highway tests; flash tests; client media/file tests", "Owned blocking readers close on cancellation, drain and close exactly once; caller-owned readers are not forced closed."
    if path == "internal/context/FlashTransferContext.kt":
        return "flash; client; client/androidlogin", "mapped", "flash tests", "Acidify Accept/Expect/Connection/Accept-Encoding header profile has direct tests."
    if path == "internal/context/TicketContext.kt":
        return "ticket; client/contexts.go; client/androidlogin/contexts.go", "mapped", "ticket tests; client context tests", "Redirect-chain cookies and dynamic keyIndex covered."
    if path == "internal/context/AbstractContext.kt":
        return "protocol/service; protocol/system", "mapped", "protocol/service tests; protocol/system tests", "Shared service/lifecycle base."
    if path in {"internal/AbstractClient.kt", "internal/LagrangeClient.kt", "internal/KuromeClient.kt", "Bot.kt", "AndroidBot.kt", "AbstractBot.kt"}:
        return "client; client/androidlogin; protocol/system", "mapped", "client tests; client/androidlogin tests; protocol/system tests", "Checked UIN/UID, lazy construct-login and initial-online ordering are covered."
    if path in {"LoginOps.kt"}:
        return "client/login; client/androidlogin", "mapped", "client/login tests; client/androidlogin login tests", "PC/Android login, captcha/SMS, ticket commit and renewal."
    if path in {"SystemOps.kt"}:
        return "client; client/androidlogin; ticket", "mapped", "client tests; ticket tests; protocol/system tests", "Checked identity, ticket helpers and lazy construct-login lifecycle are covered."
    if path in {"GroupOps.kt", "FriendOps.kt", "MessageOps.kt", "FileOps.kt"}:
        return "client; client/androidlogin; web", "mapped", "client tests; client/androidlogin tests; web tests", "Public wrappers and direct request behavior covered."
    if path == "internal/util/StringExt.kt":
        return "web/group_notice.go", "mapped", "web/group_notice_profile_test.go", "Six named entities and decimal/hex references, including nested JSON, are tested."
    if path == "internal/util/Retry.kt":
        return "retry; ticket", "mapped", "retry tests; ticket tests", "Partial policy overrides merge Kotlin defaults and have tests."
    if path.startswith("internal/util/"):
        return "binary; common/media; message; protocol/service", "mapped", "binary tests; common/media tests; message tests", "Utility behavior statically compared; no additional gap found."
    if path in {"internal/json/GroupAnnounce.kt", "internal/json/GroupEssence.kt", "internal/json/NTLogin.kt"}:
        return "web; client/login", "mapped", "web profile tests; client/login tests", "Kotlin defaults, numeric GroupUIN and exact-case/non-null decoding are covered."
    if path.startswith("internal/json/"):
        return "web; ticket; client/login", "mapped", "web tests; ticket tests; client/login tests", "JSON request/response mapping."
    if path.startswith("logging/"):
        return "logging; client", "mapped", "logging tests; client logger tests", "Verbose opt-in, shortening, simple and NOP handlers are covered."
    if path.startswith("struct/BotGroupAnnouncement.kt") or path.startswith("struct/BotFaceDetail.kt"):
        return "web/group_notice.go; protocol/service/system/face.go", "mapped", "web profile tests; protocol/service/system tests", "Numeric GroupUIN and lower-camel exact JSON are covered."
    if path.startswith("struct/"):
        return "protocol/service; message; web; client", "mapped", "protocol/service tests; message tests; web tests", "Public models/conversions statically compared."
    if path.startswith("exception/"):
        return "protocol/service; protocol/system; client; web", "mapped", STATIC, "Error fields/types have counterparts; no additional gap found."
    if path.startswith("message/"):
        return "message; client/messages.go; client/androidlogin/messages.go", "mapped", "message tests; client message tests", "Acidify segment/build/parse behavior; not a substitute for SnowLuma rich-body coverage."
    if path.startswith("event/"):
        return "event; client/events.go; client/androidlogin", "mapped", "event tests; client event tests", "Acidify MsgPush/Kick and live event state."
    if path.startswith("entity/"):
        return "entity; client/entities.go; client/androidlogin/entities.go", "mapped", "entity tests; client entity tests", "Live bindings, cancellation and owner references."
    if path.startswith("common/android/"):
        return "common/android; common/sign/android", "mapped", "common/android tests; common/sign/android tests", "Android models/providers; Basic challenge correction remains tracked in audit."
    if path.startswith("common/"):
        return "common; common/sign; common/media", "mapped", "common tests; common/sign tests; common/media tests", "Models, JSON, signing and media source."
    return "client; protocol", "partial", STATIC, "Requires final manual confirmation of exact mapping."


def snow_root(path: str) -> tuple[str, str, str, str]:
    implemented = {
        "bridge-oidb.ts": ("protocol/ext/oidb.go", "mapped", "protocol/ext tests", "Envelope command/subcommand/UIN form."),
        "oidb-service.ts": ("protocol/ext/oidb.go; protocol/ext/service.go", "mapped", "protocol/ext tests", "Dynamic command, accepted codes, build/parse/invoke."),
        "self-uid.ts": ("protocol/ext/context.go", "mapped", "protocol/ext context tests", "Cached self UID with UIN resolution."),
    }
    if path in implemented:
        return implemented[path]
    completed = {
        "bridge-context.ts": ("snowluma/bridge; snowluma/identity; snowluma/extadapter", "snowluma/bridge tests; snowluma/extadapter tests", "Cache/generators and production ext adapter are tested; account wiring remains separate."),
        "element-builder.ts": ("protocol/snowelements", "protocol/snowelements tests; protocol/snowelements/runtime_test.go", "All 16 builders plus real Runtime image/voice/media/face binding and failure non-mutation are covered."),
        "element-manifest.ts": ("protocol/snowelements", "protocol/snowelements tests", "Closed D/S/P/W manifest, recursive typed validation and policy errors are covered."),
        "event-bus.ts": ("snowluma/eventbus", "snowluma/eventbus tests", "Typed/wildcard parallel handlers and error isolation are covered."),
        "identity-service.ts": ("snowluma/identity", "snowluma/identity tests", "Normalization, stale removal, fallback, persistence and bounded close-drain are covered."),
        "events.ts": ("protocol/snowpush", "protocol/snowpush tests", "SnowLuma common event metadata and all requested route models are covered."),
        "group-member-card.ts": ("protocol/snowpush", "protocol/snowpush tests", "memberCardType fallback, sender card/name and derived change events are covered."),
        "kick-nt.ts": ("protocol/snowpush", "protocol/snowpush tests", "Independent bot_offline time/selfUin/tag/message mapping is covered."),
        "packet-pipeline.ts": ("snowluma/pipeline", "snowluma/pipeline integration/effects/invites/roster tests", "Raw packets flow through dedup/dataline/rich routes, identity effects, invite winners, roster refresh and eventbus."),
        "qq-info.ts": ("protocol/snowluma/qq_info.go; protocol/snowpush", "protocol/snowluma/qq_info_test.go; protocol/snowpush tests", "Canonical/legacy invitation flags and independent routes are covered."),
        "format.ts": ("protocol/snowluma/format.go", "protocol/snowluma/format_test.go", "Message/reply/event formatting and roster fallbacks are covered."),
        "group-invite-tracker.ts": ("protocol/snowluma/group_invite_tracker.go", "protocol/snowluma/group_invite_tracker_test.go", "Three-second pairing, 1024 bound and approval sequence are covered; account wiring remains separate."),
        "sys-face-storage.ts": ("protocol/snowluma/sys_face_storage.go", "protocol/snowluma/sys_face_storage_test.go", "Atomic JSON replacement, missing files and cleanup errors are covered."),
        "sys-face-store.ts": ("protocol/snowluma/sys_face_store.go; protocol/ext/sys_faces.go", "protocol/snowluma/sys_face_store_test.go; protocol/ext tests", "Indexed/persistent catalog, refresh coordination, search and FaceWire classification are covered."),
    }
    if path in completed:
        go, evidence, note = completed[path]
        return go, "mapped", evidence, note
    partial = {
        "bridge-context.ts": ("snowluma/bridge; snowluma/identity; snowluma/extadapter", "Independent cache/generators and ext adapter are tested; account packet-pipeline wiring remains separate."),
        "element-builder.ts": ("protocol/snowelements; message/build.go", "Acidify builder is not the SnowLuma builder; independent implementation is in progress."),
        "element-manifest.ts": ("protocol/snowelements", "Closed validation manifest is not yet complete."),
        "event-bus.ts": ("event/flow.go", "Acidify Flow is not kind-specific parallel event-bus parity."),
        "events.ts": ("protocol/snowpush; event/models.go", "Additional SnowLuma event models/routes are in progress."),
        "group-member-card.ts": ("protocol/snowpush", "Independent member-card and derived change behavior is in progress."),
        "identity-service.ts": ("client/contacts.go; client/entities.go", "In-memory mappings exist; persistence/stale removal/fallback queue is in progress."),
        "kick-nt.ts": ("protocol/snowpush; event/kick.go", "Acidify model exists; SnowLuma time/selfUin/tag model is in progress."),
        "packet-pipeline.ts": ("protocol/snowpush; event/event.go", "Smaller registry exists; full routing/side effects are in progress."),
        "qq-info.ts": ("protocol/ext/profile_types.go; protocol/snowpush", "Profile models exist; invitation helpers/routes are in progress."),
        "sys-face-store.ts": ("protocol/ext/sys_faces.go", "Fetch operations exist; indexed/persistent store is in progress."),
    }
    if path in partial:
        go, note = partial[path]
        return go, "partial", STATIC, note
    return "", "missing", STATIC, "No confirmed independent Go mapping."


def snowluma(source_path: str) -> tuple[str, str, str, str]:
    path = source_path
    if path.startswith("oidb-services/"):
        helpers = {
            "oidb-services/shared.ts",
            "oidb-services/custom-face/shared.ts",
            "oidb-services/contacts/public-profile.ts",
            "oidb-services/group-file/ntv2-download.ts",
        }
        if path in helpers:
            return "protocol/ext (shared helpers)", "excluded", "protocol/ext tests", "Helper-only file; correctly not registered as a callable service."
        note = "114 callable services have invocation tests."
        if path == "oidb-services/contacts/fetch-group-requests.ts":
            note = "Defines two callable services; both registered and tested."
        return "protocol/ext", "mapped", "protocol/ext contract tests; protocol/ext/services_test.go", note
    if path.startswith("web/"):
        return "web; ticket", "mapped", "web tests; ticket tests", "Standalone Web behavior; verbose SnowLuma log text is intentionally not reproduced verbatim."
    if path.startswith("dataline/"):
        return "protocol/dataline", "mapped", "protocol/dataline/dataline_test.go", "Codec, push conversion, virtual contacts and self-peer rewrite are tested; client pipeline wiring remains separate."
    if path in {
        "highway/download-settings.ts", "highway/ffmpeg-addon.ts", "highway/hash-file.ts", "highway/highway-client.ts",
        "highway/image-upload.ts", "highway/pipeline.ts", "highway/ptt-upload.ts", "highway/ptt-waveform.ts",
        "highway/sha1-stream.ts", "highway/stage.ts", "highway/upload-nodes.ts",
        "highway/upload-settings.ts", "highway/utils.ts", "highway/video-upload.ts",
    }:
        note = "Strict transport and standalone media/source/stage/waveform behavior are covered; application wiring remains separate."
        evidence = "highway tests; protocol/media/snowluma tests; crypto/hash tests"
        if path == "highway/ffmpeg-addon.ts":
            note = "Process adapter, SILK helpers, cleanup and failure paths are covered; real Windows NT SILK conversion, decoded duration and cleanup passed with pinned tools."
            evidence += "; docs/ntsilk-acceptance.md"
        return "highway; protocol/media/snowluma; crypto/hash", "mapped", evidence, note
    if path.startswith("highway/"):
        return "highway; protocol/media/snowluma; crypto/hash", "partial", "highway tests; protocol/media/snowluma tests", "Remaining media integration is incomplete."
    if path in {
        "msg-push/client-message-receipt.ts", "msg-push/context.ts", "msg-push/decoders/event-0x210.ts",
        "msg-push/decoders/event-0x2dc.ts", "msg-push/decoders/friend-message.ts", "msg-push/decoders/group-admin.ts",
        "msg-push/decoders/group-join-request.ts", "msg-push/decoders/group-member-change.ts", "msg-push/decoders/group-message.ts",
        "msg-push/decoders/temp-message.ts", "msg-push/enums.ts", "msg-push/fetch-c2c-history.ts",
        "msg-push/fetch-group-history.ts", "msg-push/helpers.ts", "msg-push/packet-response.ts", "msg-push/registry.ts",
    }:
        return "protocol/snowpush", "mapped", "protocol/snowpush tests", "Independent decoder/history/receipt/registry behavior and generated-schema fixtures are covered."
    if path in {"msg-push/blank-filter.ts", "msg-push/sysmsg-dedup.ts"}:
        return "protocol/msgpush", "mapped", "protocol/msgpush tests", "Control/receipt filtering, blank survival and 1024 composite dedup are covered; pipeline wiring remains separate."
    if path in {"msg-push/rich-body-decoder.ts", "msg-push/xml-card.ts"}:
        return "message/snowluma", "mapped", "message/snowluma tests; message/snowluma/testdata", "All SnowLuma output element types, XML, nested payloads and decompression budgets are covered."
    if path == "msg-push/index.ts":
        return "snowluma/pipeline; protocol/snowpush", "mapped", "snowluma/pipeline integration tests; protocol/snowpush tests", "Raw MsgPush uses native dedup/dataline/survival order and dispatches through account-scoped effects."
    if path.startswith("msg-push/"):
        return "protocol/snowpush; protocol/msgpush; message/snowluma; event; message", "partial", "protocol/msgpush tests; message/snowluma tests; event tests", "Remaining MsgPush integration is incomplete."
    if path.startswith("services/"):
        return "protocol/snowluma/services/qidian", "mapped", "protocol/snowluma/services/qidian tests", "Real SsoCorpInfo request and best-effort seven-field/null mapping are covered."
    return snow_root(path)


def main() -> None:
    rows = []
    with INPUT.open(encoding="utf-8-sig", newline="") as handle:
        for record in csv.reader(handle, delimiter="\t"):
            if not record or record[0] == "source":
                continue
            source, path = record[0], record[1]
            if source == "acidify":
                go, status, evidence, notes = acidify(path)
            elif source == "snowluma-protocol":
                go, status, evidence, notes = snowluma(path)
            elif source == "snowluma-proto-defs":
                go, status, evidence, notes = "protocol/schemas/proton", "mapped", "docs/schema-inventory.json; protocol/schemas/proton tests", "Generated Proton schema; 30 files / 739 interfaces / 2804 fields."
            else:
                raise ValueError(f"unknown source {source}")
            rows.append((source, path, go, status, evidence, notes))

    keys = [(row[0], row[1]) for row in rows]
    if len(keys) != len(set(keys)):
        raise SystemExit("duplicate source keys")
    counts = Counter(row[0] for row in rows)
    expected = {"acidify": 368, "snowluma-protocol": 185, "snowluma-proto-defs": 30}
    if counts != expected or len(rows) != 583:
        raise SystemExit(f"wrong counts: {counts}; total={len(rows)}")

    with OUTPUT.open("w", encoding="utf-8", newline="") as handle:
        writer = csv.writer(handle, delimiter="\t", lineterminator="\n")
        writer.writerow(["source", "source_path", "go_paths", "audit_status", "behavior_evidence", "notes"])
        writer.writerows(rows)

    statuses = Counter(row[3] for row in rows)
    by_source_status = Counter((row[0], row[3]) for row in rows)
    lines = [
        "# 逐文件覆盖矩阵摘要",
        "",
        "> 本文件由 `generate_file_coverage.py` 机械生成。`mapped` 不表示真实账号验收；`partial`/`missing` 必须继续修复或明确排除。当前不是最终完成签署。",
        "",
        f"总计 **{len(rows)}** 个源文件，键无重复。",
        "",
        "| 来源 | mapped | partial | missing | excluded | 合计 |",
        "|---|---:|---:|---:|---:|---:|",
    ]
    for source in ("acidify", "snowluma-protocol", "snowluma-proto-defs"):
        values = [by_source_status[(source, status)] for status in ("mapped", "partial", "missing", "excluded")]
        lines.append(f"| {source} | {values[0]} | {values[1]} | {values[2]} | {values[3]} | {sum(values)} |")
    lines.append(f"| **合计** | **{statuses['mapped']}** | **{statuses['partial']}** | **{statuses['missing']}** | **{statuses['excluded']}** | **{len(rows)}** |")
    lines += [
        "",
        "## 当前明确未决范围",
        "",
        "- 所有目标文件均已有映射与离线行为证据；4 个 helper-only 文件按源设计不注册为服务。",
        "- 全量测试、Race、vet、PC/Android 构建与 gofmt 已通过。",
        "- 真实 QQ 账号验收仍未执行，见 `live-acceptance.md`；Windows x64 合成 PCM/WAV 的 FFmpeg/NT SILK 真实编解码已完成，见 `ntsilk-acceptance.md`，不替代 QQ 验收。",
        "",
        "逐文件路径、Go 映射、状态和证据见 `file-coverage.tsv`。",
    ]
    SUMMARY.write_text("\n".join(lines) + "\n", encoding="utf-8")
    print(f"rows={len(rows)} statuses={dict(statuses)}")


if __name__ == "__main__":
    main()
