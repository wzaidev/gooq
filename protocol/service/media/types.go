// Package media implements Acidify's NTV2 rich-media upload and download OIDB
// services for private/group images, records and videos.
package media

import (
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

// FileType describes the media encoding in an IndexNode or upload FileInfo.
type FileType struct {
	Type        int32
	PicFormat   int32
	VideoFormat int32
	VoiceFormat int32
}

// FileInfo is the generated Acidify FileInfo message in typed form.
type FileInfo struct {
	FileSize int64
	FileHash string
	FileSHA1 string
	FileName string
	Type     FileType
	Width    int32
	Height   int32
	Time     int32
	Original int32
}

// IndexNode identifies an already stored rich-media resource.
type IndexNode struct {
	Info       FileInfo
	FileUUID   string
	StoreID    int32
	UploadTime int32
	TTL        int32
	SubType    int32
	AppID      int32
}

// DownloadRequest supplies the client identity that Acidify obtains from its
// AbstractClient together with the resource node. SelfUID is used only by
// private variants; group variants deliberately leave the group scene empty,
// just as RichMediaDownload.kt does.
type DownloadRequest struct {
	SelfUID string
	Node    IndexNode
}

// RichMediaDownloadRequest is an explicit alias for DownloadRequest.
type RichMediaDownloadRequest = DownloadRequest

// IPv4 is one server-supplied upload address.
type IPv4 struct {
	OutIP   int32
	OutPort int32
	InIP    int32
	InPort  int32
	IPType  int32
}

// IPv6 is one server-supplied upload address.
type IPv6 struct {
	OutIP   []byte
	OutPort int32
	InIP    []byte
	InPort  int32
	IPType  int32
}

// RichMediaStorageTransInfo is additional upload transport information.
type RichMediaStorageTransInfo struct {
	SubType  int32
	ExtType  int32
	ExtValue []byte
}

// SubFileInfo contains upload credentials for a video thumbnail or another
// subordinate file.
type SubFileInfo struct {
	SubType       int32
	UKey          string
	UKeyTTLSecond int32
	IPv4s         []IPv4
	IPv6s         []IPv6
}

// UploadResponse preserves every field in Acidify's UploadResp message.
type UploadResponse struct {
	UKey          string
	UKeyTTLSecond int32
	IPv4s         []IPv4
	IPv6s         []IPv6
	MsgSeq        int64
	MsgInfoBuf    []byte
	Ext           []RichMediaStorageTransInfo
	CompatQMsg    []byte
	SubFileInfos  []SubFileInfo
}

// UploadResp is an Acidify-named alias for UploadResponse.
type UploadResp = UploadResponse

func fileTypeMessage(value FileType) wire.Message {
	return wire.Message{
		"type":        value.Type,
		"picFormat":   value.PicFormat,
		"videoFormat": value.VideoFormat,
		"voiceFormat": value.VoiceFormat,
	}
}

func fileInfoMessage(value FileInfo) wire.Message {
	message := wire.Message{
		"fileSize": value.FileSize,
		"fileHash": value.FileHash,
		"fileSha1": value.FileSHA1,
		"fileName": value.FileName,
		"width":    value.Width,
		"height":   value.Height,
		"time":     value.Time,
		"original": value.Original,
	}
	if value.Type != (FileType{}) {
		message["type"] = fileTypeMessage(value.Type)
	}
	return message
}

func indexNodeMessage(value IndexNode) wire.Message {
	message := wire.Message{
		"fileUuid":   value.FileUUID,
		"storeId":    value.StoreID,
		"uploadTime": value.UploadTime,
		"ttl":        value.TTL,
		"subType":    value.SubType,
		"appId":      value.AppID,
	}
	if value.Info != (FileInfo{}) {
		message["info"] = fileInfoMessage(value.Info)
	}
	return message
}

func uploadInfoMessage(info FileInfo, subFileType int32) wire.Message {
	return wire.Message{
		"fileInfo":    fileInfoMessage(info),
		"subFileType": subFileType,
	}
}

func parseIPv4(message wire.Message) IPv4 {
	return IPv4{
		OutIP:   int32Value(message, "outIP"),
		OutPort: int32Value(message, "outPort"),
		InIP:    int32Value(message, "inIP"),
		InPort:  int32Value(message, "inPort"),
		IPType:  int32Value(message, "iPType"),
	}
}

func parseIPv6(message wire.Message) IPv6 {
	return IPv6{
		OutIP:   bytesValue(message, "outIP"),
		OutPort: int32Value(message, "outPort"),
		InIP:    bytesValue(message, "inIP"),
		InPort:  int32Value(message, "inPort"),
		IPType:  int32Value(message, "iPType"),
	}
}

func parseIPv4List(message wire.Message, name string) []IPv4 {
	raw := messageList(message, name)
	result := make([]IPv4, 0, len(raw))
	for _, item := range raw {
		result = append(result, parseIPv4(item))
	}
	return result
}

func parseIPv6List(message wire.Message, name string) []IPv6 {
	raw := messageList(message, name)
	result := make([]IPv6, 0, len(raw))
	for _, item := range raw {
		result = append(result, parseIPv6(item))
	}
	return result
}

func parseUploadResponse(payload []byte) (UploadResponse, error) {
	message, err := wire.Unmarshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, payload)
	if err != nil {
		return UploadResponse{}, err
	}
	upload := childMessage(message, "upload")
	response := UploadResponse{
		UKey:          stringValue(upload, "uKey"),
		UKeyTTLSecond: int32Value(upload, "uKeyTtlSecond"),
		IPv4s:         parseIPv4List(upload, "iPv4s"),
		IPv6s:         parseIPv6List(upload, "iPv6s"),
		MsgSeq:        int64Value(upload, "msgSeq"),
		MsgInfoBuf:    bytesValue(upload, "msgInfoBuf"),
		CompatQMsg:    bytesValue(upload, "compatQMsg"),
		Ext:           make([]RichMediaStorageTransInfo, 0),
		SubFileInfos:  make([]SubFileInfo, 0),
	}
	for _, item := range messageList(upload, "ext") {
		response.Ext = append(response.Ext, RichMediaStorageTransInfo{
			SubType:  int32Value(item, "subType"),
			ExtType:  int32Value(item, "extType"),
			ExtValue: bytesValue(item, "extValue"),
		})
	}
	for _, item := range messageList(upload, "subFileInfos") {
		response.SubFileInfos = append(response.SubFileInfos, SubFileInfo{
			SubType:       int32Value(item, "subType"),
			UKey:          stringValue(item, "uKey"),
			UKeyTTLSecond: int32Value(item, "uKeyTtlSecond"),
			IPv4s:         parseIPv4List(item, "iPv4s"),
			IPv6s:         parseIPv6List(item, "iPv6s"),
		})
	}
	return response, nil
}

func childMessage(message wire.Message, name string) wire.Message {
	child, _ := message[name].(wire.Message)
	if child == nil {
		return wire.Message{}
	}
	return child
}

func messageList(message wire.Message, name string) []wire.Message {
	items, _ := message[name].([]wire.Message)
	return items
}

func stringValue(message wire.Message, name string) string {
	value, _ := message[name].(string)
	return value
}

func bytesValue(message wire.Message, name string) []byte {
	value, _ := message[name].([]byte)
	return value
}

func int32Value(message wire.Message, name string) int32 {
	value, _ := message[name].(int32)
	return value
}

func int64Value(message wire.Message, name string) int64 {
	value, _ := message[name].(int64)
	return value
}
