package snowluma

import "github.com/wzaidev/gooq/wire"

// UploadResult retains encoded commonElem data, legacy playback data and the
// successful upload metadata needed for self-sent history or forwarding.
type UploadResult struct {
	MsgInfo     []byte
	CompatQMsg  []byte
	MD5Hex      string
	SHA1Hex     string
	FileName    string
	FileSize    int64
	Width       uint32
	Height      uint32
	Duration    uint32
	VoiceFormat uint32
	FileID      string
	MediaNode   wire.Message
	Warnings    []error

	// ImageURL is validated from the image upload receipt. PicFormat, SubType
	// and Summary retain the presentation needed by self-sent history.
	ImageURL  string
	PicFormat uint32
	SubType   uint32
	Summary   string
}

func newUploadResult(encoded []byte, upload wire.Message, md5Hex, sha1Hex, name string, size int64, width, height, duration, voiceFormat uint32, warnings []error) UploadResult {
	var node wire.Message
	if bodies := messagesField(messageField(upload, "msgInfo"), "msgInfoBody"); len(bodies) != 0 {
		node = messageField(bodies[0], "index")
	}
	return UploadResult{
		MsgInfo: encoded, CompatQMsg: append([]byte(nil), bytesField(upload, "compatQMsg")...),
		MD5Hex: md5Hex, SHA1Hex: sha1Hex, FileName: name, FileSize: size,
		Width: width, Height: height, Duration: duration, VoiceFormat: voiceFormat,
		FileID: stringField(node, "fileUuid"), MediaNode: node, Warnings: append([]error(nil), warnings...),
	}
}
