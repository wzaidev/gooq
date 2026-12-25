package snowluma

import "github.com/wzaidev/gooq/wire"

// MakeImageURL applies SnowLuma's legacy/NT image-path host selection. Query
// fragments without a path are rejected rather than glued onto a host.
func MakeImageURL(original string) string { return makeImageURL(original) }

// ImageURLFromMD5 reconstructs the classic group-picture URL for a valid MD5.
func ImageURLFromMD5(md5Hex string) string { return imageURLFromMD5(md5Hex) }

// NTImageURLFromFileID reconstructs an NT multimedia URL when urlPath is absent.
func NTImageURLFromFileID(fileID string, isGroup bool) string {
	return ntImageURLFromFileID(fileID, isGroup)
}

// NTImageURLFromMsgInfo uses picture.urlPath when present, otherwise fileUuid.
func NTImageURLFromMsgInfo(body wire.Message, isGroup bool) string {
	return ntImageURLFromMsgInfo(body, isGroup)
}

// DecompressDataResult reports either decoded UTF-8 text or a stable reason.
// OutputBytes counts original bytes, before UTF-8 replacement, for budget charge.
type DecompressDataResult struct {
	Text        string
	OutputBytes int
	Reason      string
}

// OK reports whether decompression produced nonempty payload data.
func (result DecompressDataResult) OK() bool { return result.Reason == "" }

// DecompressData decodes QQ's 0x00 plain / 0x01 zlib card envelope. The default
// output limit is MaxRichCardOutputBytes; at most one explicit limit is accepted.
// As with the TypeScript helper, a nonpositive limit is a programmer error and
// panics rather than silently decoding without a budget.
func DecompressData(data []byte, outputLimit ...int) DecompressDataResult {
	if len(outputLimit) > 1 {
		panic("DecompressData accepts at most one output limit")
	}
	limit := MaxRichCardOutputBytes
	if len(outputLimit) == 1 {
		limit = outputLimit[0]
	}
	decoded := decompressData(data, limit)
	return DecompressDataResult{Text: decoded.text, OutputBytes: decoded.outputBytes, Reason: decoded.reason}
}
