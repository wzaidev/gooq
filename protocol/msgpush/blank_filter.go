package msgpush

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

// MessageSurvival is QQ NT's post-decode bubble decision.
type MessageSurvival string

const (
	DropControl   MessageSurvival = "drop-control"
	DropReceipt   MessageSurvival = "drop-receipt"
	DropBlank     MessageSurvival = "drop-blank"
	KeepUndecoded MessageSurvival = "keep-undecoded"
	Keep          MessageSurvival = "keep"
)

var c2cControlCommands = map[uint32]struct{}{
	1: {}, 73: {}, 75: {}, 129: {}, 131: {}, 133: {}, 135: {}, 192: {},
}

// IsC2CControlPush reports whether QQ NT routes this exact (msgType,c2cCmd)
// pair through OnRecvSysMsg instead of displaying a chat bubble.
func IsC2CControlPush(head Head) bool {
	if head.MsgType != 141 && head.MsgType != 166 && head.MsgType != 167 {
		return false
	}
	_, ok := c2cControlCommands[head.C2CCmd]
	return ok
}

// HasDecodableContent checks presence, not decode success. Unknown elements
// and malformed non-empty msgContent therefore keep a zero-element message
// eligible for keep-undecoded rather than drop-blank.
func HasDecodableContent(body *Body) bool {
	if body == nil {
		return false
	}
	if body.RichText != nil {
		rt := body.RichText
		if len(rt.Elems) != 0 || rt.PTT != nil || rt.NotOnlineFile != nil {
			return true
		}
	}
	return len(body.MsgContent) != 0
}

// IsBlankMessage reports a genuine empty decode. decodedElements is the
// number of output elements, allowing callers to use any element model.
func IsBlankMessage(decodedElements int, body *Body) bool {
	return decodedElements == 0 && !HasDecodableContent(body)
}

// IsOfflineFileReceiptMetadata identifies a download acknowledgement rather
// than a new file. Either wire convention is sufficient.
func IsOfflineFileReceiptMetadata(file *NotOnlineFile) bool {
	return file != nil && (file.DownloadFlag == 2 || (file.FileType == 1 && file.SubCmd == 2))
}

// IsOfflineFileReceipt detects receipts in either richText.notOnlineFile or a
// serialized FileExtra in msgContent. Malformed msgContent is not a receipt.
func IsOfflineFileReceipt(body *Body) bool {
	if body == nil {
		return false
	}
	if body.RichText != nil && IsOfflineFileReceiptMetadata(body.RichText.NotOnlineFile) {
		return true
	}
	if len(body.MsgContent) == 0 {
		return false
	}
	extra, err := wire.Unmarshal(schemas.MessageFileExtraSchema, body.MsgContent)
	if err != nil {
		return false
	}
	file, ok := childMessage(extra, "file")
	return ok && IsOfflineFileReceiptMetadata(notOnlineFileFromWire(file))
}

// ClassifyMessageSurvival applies control and receipt suppression before
// looking at decoded elements. This prevents an offline-file receipt from
// being emitted as both a receipt-side drop and a new file event.
func ClassifyMessageSurvival(head Head, decodedElements int, body *Body) MessageSurvival {
	if IsC2CControlPush(head) {
		return DropControl
	}
	if IsOfflineFileReceipt(body) {
		return DropReceipt
	}
	if decodedElements != 0 {
		return Keep
	}
	if HasDecodableContent(body) {
		return KeepUndecoded
	}
	return DropBlank
}

// UndecodedMessageInfo describes a message that carried content but produced
// no elements. Body is retained for diagnostic formatting.
type UndecodedMessageInfo struct {
	Kind    string
	Head    Head
	FromUIN uint32
	Body    *Body
}

// DescribeUndecodedBody summarizes the unconverted wire content. Binary
// previews are lower-case hex and capped at 256 bytes, as in SnowLuma.
func DescribeUndecodedBody(body *Body) string {
	var elems []wire.Message
	var richText *RichText
	if body != nil {
		richText = body.RichText
	}
	if richText != nil {
		elems = richText.Elems
	}

	parts := make([]string, 0, len(elems))
	for _, elem := range elems {
		if common, ok := childMessage(elem, "commonElem"); ok {
			pbElem := bytesField(common, "pbElem")
			preview := ""
			if len(pbElem) != 0 {
				preview = " pbElem=" + hexPreview(pbElem, 256)
			}
			parts = append(parts, fmt.Sprintf("commonElem(svc=%d,biz=%d)%s",
				int32(uint64Field(common, "serviceType")), uint32Field(common, "businessType"), preview))
			continue
		}

		keys := make([]string, 0, len(elem))
		for key, value := range elem {
			if key != wire.UnknownKey && value != nil {
				keys = append(keys, key)
			}
		}
		// JavaScript objects retain insertion order. A Go map does not, so sort
		// the fallback keys to keep diagnostics deterministic.
		sort.Strings(keys)
		if len(keys) == 0 {
			parts = append(parts, "(empty)")
		} else {
			parts = append(parts, strings.Join(keys, "+"))
		}
	}

	extras := make([]string, 0, 3)
	if richText != nil {
		if richText.PTT != nil {
			extras = append(extras, "ptt")
		}
		if richText.NotOnlineFile != nil {
			extras = append(extras, "notOnlineFile")
		}
	}
	if body != nil && len(body.MsgContent) != 0 {
		extras = append(extras, "msgContent="+hexPreview(body.MsgContent, 256))
	}

	result := "elems=[" + strings.Join(parts, "; ") + "]"
	if len(extras) != 0 {
		result += " " + strings.Join(extras, " ")
	}
	return result
}

// UndecodedWarning formats SnowLuma's missing-decoder warning without writing
// to a process-global logger.
func UndecodedWarning(info UndecodedMessageInfo) string {
	return fmt.Sprintf(
		"message had content but decoded to 0 elements — missing decoder? (kind=%s seq=%d from=%d msgType=%d/%d): %s",
		info.Kind, info.Head.Sequence, info.FromUIN, info.Head.MsgType, info.Head.SubType,
		DescribeUndecodedBody(info.Body),
	)
}

// WarnUndecodedMessage delivers the warning to warn when warn is non-nil.
func WarnUndecodedMessage(info UndecodedMessageInfo, warn func(string)) {
	if warn != nil {
		warn(UndecodedWarning(info))
	}
}

// KeepDecodedMessage is the boolean integration helper for friend/group/temp
// decoders. An optional warning callback receives keep-undecoded diagnostics;
// omitting it disables logging without changing the keep decision.
func KeepDecodedMessage(
	head Head,
	decodedElements int,
	body *Body,
	kind string,
	fromUIN uint32,
	warn ...func(string),
) bool {
	survival := ClassifyMessageSurvival(head, decodedElements, body)
	if survival == DropControl || survival == DropReceipt || survival == DropBlank {
		return false
	}
	if survival == KeepUndecoded && len(warn) != 0 {
		WarnUndecodedMessage(UndecodedMessageInfo{
			Kind: kind, Head: head, FromUIN: fromUIN, Body: body,
		}, warn[0])
	}
	return true
}

func hexPreview(data []byte, maxBytes int) string {
	limit := min(max(maxBytes, 0), len(data))
	preview := hex.EncodeToString(data[:limit])
	if len(data) > limit {
		preview += "..."
	}
	return preview
}
