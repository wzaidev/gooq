package ext

import (
	"context"
	"fmt"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

// UploadPrivateFileRequestParams contains the c2c upload preflight metadata.
// MD510MCheckSum is the MD5 of the first ten mebibytes supplied by the caller.
type UploadPrivateFileRequestParams struct {
	SenderUID      string
	ReceiverUID    string
	FileName       string
	FileSize       uint32
	FileSHA1       []byte
	FileMD5        []byte
	MD510MCheckSum []byte
}

var UploadPrivateFileRequest = NewExtensionService(NewOidbCallSpec(0xe37, 1700,
	proton.OidbActionsMediaOidbPrivateFileUploadReqSchema, proton.OidbActionsMediaOidbPrivateFileUploadRespSchema,
	func(_ context.Context, _ *Context, p UploadPrivateFileRequestParams) (wire.Message, error) {
		return wire.Message{
			"command": uint32(1700), "seq": int32(0),
			"upload": wire.Message{
				"senderUid": p.SenderUID, "receiverUid": p.ReceiverUID, "fileSize": p.FileSize,
				"fileName": p.FileName, "md510MCheckSum": p.MD510MCheckSum, "sha1CheckSum": p.FileSHA1,
				"localPath": "/", "md5CheckSum": p.FileMD5, "sha3CheckSum": []byte{},
			},
			"businessId": int32(3), "clientType": int32(1), "flagSupportMediaPlatform": int32(1),
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (wire.Message, error) {
		upload := Message(body, "upload")
		if upload == nil {
			return nil, fmt.Errorf("private file upload response missing")
		}
		return upload, nil
	}))

// FinalizeOfflineFileParams identifies the c2c file whose download routing is
// finalized after its Highway upload.
type FinalizeOfflineFileParams struct {
	SenderUID   string
	ReceiverUID string
	FileUUID    string
	FileHash    string
}

var FinalizeOfflineFile = NewExtensionService(NewOidbCallSpec(0xe37, 800,
	proton.OidbActionsMediaOidbOfflineFileFinalizeReqSchema, proton.OidbActionsMediaOidbOfflineFileFinalizeRespSchema,
	func(_ context.Context, _ *Context, p FinalizeOfflineFileParams) (wire.Message, error) {
		return wire.Message{
			"subCommand": uint32(800), "field2": int32(0),
			"body": wire.Message{
				"senderUid": p.SenderUID, "receiverUid": p.ReceiverUID,
				"fileUuid": p.FileUUID, "fileHash": p.FileHash,
			},
			"field101": int32(3), "field102": int32(1), "field200": int32(1),
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (wire.Message, error) {
		metadata := Message(Message(body, "body"), "metadata")
		if metadata == nil {
			metadata = wire.Message{}
		}
		return metadata, nil
	}))

// GetPrivateFileUrlParams identifies a c2c offline file download.
type GetPrivateFileUrlParams struct {
	SelfUID  string
	FileID   string
	FileHash string
}

const PrivateFileUrlTimeout = 5 * time.Second

var GetPrivateFileUrl = func() *ExtensionService[*Context, GetPrivateFileUrlParams, string] {
	service := NewExtensionService(NewOidbCallSpec(0xe37, 1200,
		proton.OidbActionsMediaOidbPrivateFileDownloadReqSchema, proton.OidbActionsMediaOidbPrivateFileDownloadRespSchema,
		func(_ context.Context, _ *Context, p GetPrivateFileUrlParams) (wire.Message, error) {
			return wire.Message{
				"subCommand": uint32(1200), "field2": uint32(1),
				"body": wire.Message{
					"receiverUid": p.SelfUID, "fileUuid": p.FileID, "type": uint32(2),
					"fileHash": p.FileHash, "t2": uint32(0),
				},
				"field101": uint32(3), "field102": uint32(103), "field200": uint32(1),
				"field99999": []byte{0xc0, 0x85, 0x2c, 0x01},
			}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (string, error) {
			result := Message(Message(body, "body"), "result")
			if result == nil {
				return "", fmt.Errorf("private file url response invalid")
			}
			server, port, url := String(result, "server"), Uint32(result, "port"), String(result, "url")
			if server == "" || port == 0 || url == "" {
				return "", fmt.Errorf("private file url response invalid")
			}
			return fmt.Sprintf("http://%s:%d%s&isthumb=0", server, port, url), nil
		}))
	service.InvokeFunc = func(ctx context.Context, deps *Context, p GetPrivateFileUrlParams, timeout ...time.Duration) (string, error) {
		if len(timeout) == 0 {
			timeout = []time.Duration{PrivateFileUrlTimeout}
		}
		return InvokeOidb(ctx, deps, service.Spec, p, timeout...)
	}
	return service
}()

// NtMediaType is the format block nested in NtMediaInfo.
type NtMediaType struct {
	Type        uint32
	PicFormat   uint32
	VideoFormat uint32
	VoiceFormat uint32
}

// NtMediaInfo contains the metadata normalized into an NTV2 download node.
type NtMediaInfo struct {
	FileSize uint32
	FileHash string
	FileSHA1 string
	FileName string
	Type     *NtMediaType
	Width    uint32
	Height   uint32
	Time     uint32
	Original uint32
}

// NtMediaIndex is the MediaIndexNode-shaped input shared by all four NTV2
// rich-media download services.
type NtMediaIndex struct {
	Info       *NtMediaInfo
	FileUUID   string
	StoreID    uint32
	UploadTime uint32
	TTL        uint32
	SubType    uint32
}

// NormalizeMediaNode converts a MediaIndexNode-shaped value to the exact
// generated-Proton NTV2IndexNode body. FileUUID is required before any send.
func NormalizeMediaNode(node NtMediaIndex) (wire.Message, error) {
	if node.FileUUID == "" {
		return nil, fmt.Errorf("media node fileUuid is required")
	}
	info := NtMediaInfo{}
	if node.Info != nil {
		info = *node.Info
	}
	mediaType := NtMediaType{}
	if info.Type != nil {
		mediaType = *info.Type
	}
	return wire.Message{
		"info": wire.Message{
			"fileSize": info.FileSize, "fileHash": info.FileHash, "fileSha1": info.FileSHA1,
			"fileName": info.FileName,
			"type": wire.Message{
				"type": mediaType.Type, "picFormat": mediaType.PicFormat,
				"videoFormat": mediaType.VideoFormat, "voiceFormat": mediaType.VoiceFormat,
			},
			"width": info.Width, "height": info.Height, "time": info.Time, "original": info.Original,
		},
		"fileUuid": node.FileUUID, "storeId": node.StoreID, "uploadTime": node.UploadTime,
		"ttl": node.TTL, "subType": node.SubType,
	}, nil
}

// ParseNtv2DownloadUrl checks the shared NTV2 response head and composes the
// domain, path, and optional rKey parameter without rewriting any component.
func ParseNtv2DownloadUrl(body wire.Message) (string, error) {
	head := Message(body, "respHead")
	if err := EnsureRetCodeZero("ntv2 download", int64(Uint32(head, "retCode")), String(head, "message"), ""); err != nil {
		return "", err
	}
	download := Message(body, "download")
	info := Message(download, "info")
	domain, path := String(info, "domain"), String(info, "urlPath")
	if domain == "" || path == "" {
		return "", fmt.Errorf("ntv2 download response invalid")
	}
	return "https://" + domain + path + String(download, "rKeyParam"), nil
}

// GetGroupPttUrlParams selects a group-scope voice node.
type GetGroupPttUrlParams struct {
	GroupID uint32
	Node    NtMediaIndex
}

// GetPrivatePttUrlParams selects a c2c-scope voice node.
type GetPrivatePttUrlParams struct {
	SelfUID string
	Node    NtMediaIndex
}

// GetGroupVideoUrlParams selects a group-scope video node.
type GetGroupVideoUrlParams struct {
	GroupID uint32
	Node    NtMediaIndex
}

// GetPrivateVideoUrlParams selects a c2c-scope video node.
type GetPrivateVideoUrlParams struct {
	SelfUID string
	Node    NtMediaIndex
}

func ntv2DownloadBody(node NtMediaIndex, requestID, requestType, businessType, sceneType uint32, target any) (wire.Message, error) {
	normalized, err := NormalizeMediaNode(node)
	if err != nil {
		return nil, err
	}
	scene := wire.Message{"requestType": requestType, "businessType": businessType, "sceneType": sceneType}
	switch value := target.(type) {
	case uint32:
		scene["group"] = wire.Message{"groupUin": value}
	case string:
		scene["c2c"] = wire.Message{"accountType": uint32(2), "targetUid": value}
	default:
		return nil, fmt.Errorf("ntv2 download target invalid")
	}
	return wire.Message{
		"reqHead": wire.Message{
			"common": wire.Message{"requestId": requestID, "command": uint32(200)},
			"scene":  scene, "client": wire.Message{"agentType": uint32(2)},
		},
		"download": wire.Message{
			"node":     normalized,
			"download": wire.Message{"video": wire.Message{"busiType": uint32(0), "sceneType": uint32(0)}},
		},
	}, nil
}

var GetGroupPttUrl = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x126e, 200,
	proton.OidbActionsMediaNTV2RichMediaReqSchema, proton.OidbActionsMediaNTV2RichMediaRespSchema,
	func(_ context.Context, _ *Context, p GetGroupPttUrlParams) (wire.Message, error) {
		return ntv2DownloadBody(p.Node, 4, 1, 3, 2, p.GroupID)
	},
	func(_ context.Context, _ *Context, body wire.Message) (string, error) {
		return ParseNtv2DownloadUrl(body)
	})))

var GetPrivatePttUrl = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x126d, 200,
	proton.OidbActionsMediaNTV2RichMediaReqSchema, proton.OidbActionsMediaNTV2RichMediaRespSchema,
	func(_ context.Context, _ *Context, p GetPrivatePttUrlParams) (wire.Message, error) {
		return ntv2DownloadBody(p.Node, 1, 1, 3, 1, p.SelfUID)
	},
	func(_ context.Context, _ *Context, body wire.Message) (string, error) {
		return ParseNtv2DownloadUrl(body)
	})))

var GetGroupVideoUrl = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x11ea, 200,
	proton.OidbActionsMediaNTV2RichMediaReqSchema, proton.OidbActionsMediaNTV2RichMediaRespSchema,
	func(_ context.Context, _ *Context, p GetGroupVideoUrlParams) (wire.Message, error) {
		return ntv2DownloadBody(p.Node, 1, 2, 2, 2, p.GroupID)
	},
	func(_ context.Context, _ *Context, body wire.Message) (string, error) {
		return ParseNtv2DownloadUrl(body)
	})))

var GetPrivateVideoUrl = groupFileUINFormService(NewExtensionService(NewOidbCallSpec(0x11e9, 200,
	proton.OidbActionsMediaNTV2RichMediaReqSchema, proton.OidbActionsMediaNTV2RichMediaRespSchema,
	func(_ context.Context, _ *Context, p GetPrivateVideoUrlParams) (wire.Message, error) {
		return ntv2DownloadBody(p.Node, 1, 2, 2, 1, p.SelfUID)
	},
	func(_ context.Context, _ *Context, body wire.Message) (string, error) {
		return ParseNtv2DownloadUrl(body)
	})))
