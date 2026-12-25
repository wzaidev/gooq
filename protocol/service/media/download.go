package media

import (
	"errors"
	"fmt"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

// ErrInvalidDownloadResponse prevents a failed or incomplete negotiation from
// being returned as a fake HTTPS URL. Acidify concatenates these fields without
// validation; the Go public API deliberately keeps this safety difference.
var ErrInvalidDownloadResponse = errors.New("media: ntv2 download response invalid")

const (
	CommandPrivateImageDownload  = "OidbSvcTrpcTcp.0x11c5_200"
	CommandGroupImageDownload    = "OidbSvcTrpcTcp.0x11c4_200"
	CommandPrivateRecordDownload = "OidbSvcTrpcTcp.0x126d_200"
	CommandGroupRecordDownload   = "OidbSvcTrpcTcp.0x126e_200"
	CommandPrivateVideoDownload  = "OidbSvcTrpcTcp.0x11e9_200"
	CommandGroupVideoDownload    = "OidbSvcTrpcTcp.0x11ea_200"
)

type downloadSpec struct {
	name         string
	oidbCommand  int32
	requestType  int32
	businessType int32
	group        bool
}

var (
	privateImageDownloadSpec  = downloadSpec{name: "PrivateImage", oidbCommand: 0x11c5, requestType: 2, businessType: 1}
	groupImageDownloadSpec    = downloadSpec{name: "GroupImage", oidbCommand: 0x11c4, requestType: 2, businessType: 1, group: true}
	privateRecordDownloadSpec = downloadSpec{name: "PrivateRecord", oidbCommand: 0x126d, requestType: 1, businessType: 3}
	groupRecordDownloadSpec   = downloadSpec{name: "GroupRecord", oidbCommand: 0x126e, requestType: 1, businessType: 3, group: true}
	privateVideoDownloadSpec  = downloadSpec{name: "PrivateVideo", oidbCommand: 0x11e9, requestType: 2, businessType: 2}
	groupVideoDownloadSpec    = downloadSpec{name: "GroupVideo", oidbCommand: 0x11ea, requestType: 2, businessType: 2, group: true}
)

// RichMediaDownload contains all six Acidify download service variants. Every
// download uses OIDB subcommand 200 and reserved=false.
var RichMediaDownload = struct {
	PrivateImage  *service.FuncService[DownloadRequest, string]
	GroupImage    *service.FuncService[DownloadRequest, string]
	PrivateRecord *service.FuncService[DownloadRequest, string]
	GroupRecord   *service.FuncService[DownloadRequest, string]
	PrivateVideo  *service.FuncService[DownloadRequest, string]
	GroupVideo    *service.FuncService[DownloadRequest, string]
}{
	PrivateImage:  NewPrivateImageDownload(),
	GroupImage:    NewGroupImageDownload(),
	PrivateRecord: NewPrivateRecordDownload(),
	GroupRecord:   NewGroupRecordDownload(),
	PrivateVideo:  NewPrivateVideoDownload(),
	GroupVideo:    NewGroupVideoDownload(),
}

// Individual aliases are provided for callers that do not use the grouped API.
var (
	PrivateImageDownload  = RichMediaDownload.PrivateImage
	GroupImageDownload    = RichMediaDownload.GroupImage
	PrivateRecordDownload = RichMediaDownload.PrivateRecord
	GroupRecordDownload   = RichMediaDownload.GroupRecord
	PrivateVideoDownload  = RichMediaDownload.PrivateVideo
	GroupVideoDownload    = RichMediaDownload.GroupVideo
)

func NewPrivateImageDownload() *service.FuncService[DownloadRequest, string] {
	return newDownload(privateImageDownloadSpec)
}
func NewGroupImageDownload() *service.FuncService[DownloadRequest, string] {
	return newDownload(groupImageDownloadSpec)
}
func NewPrivateRecordDownload() *service.FuncService[DownloadRequest, string] {
	return newDownload(privateRecordDownloadSpec)
}
func NewGroupRecordDownload() *service.FuncService[DownloadRequest, string] {
	return newDownload(groupRecordDownloadSpec)
}
func NewPrivateVideoDownload() *service.FuncService[DownloadRequest, string] {
	return newDownload(privateVideoDownloadSpec)
}
func NewGroupVideoDownload() *service.FuncService[DownloadRequest, string] {
	return newDownload(groupVideoDownloadSpec)
}

// Acidify-named constructor aliases.
func NewRichMediaDownloadPrivateImage() *service.FuncService[DownloadRequest, string] {
	return NewPrivateImageDownload()
}
func NewRichMediaDownloadGroupImage() *service.FuncService[DownloadRequest, string] {
	return NewGroupImageDownload()
}
func NewRichMediaDownloadPrivateRecord() *service.FuncService[DownloadRequest, string] {
	return NewPrivateRecordDownload()
}
func NewRichMediaDownloadGroupRecord() *service.FuncService[DownloadRequest, string] {
	return NewGroupRecordDownload()
}
func NewRichMediaDownloadPrivateVideo() *service.FuncService[DownloadRequest, string] {
	return NewPrivateVideoDownload()
}
func NewRichMediaDownloadGroupVideo() *service.FuncService[DownloadRequest, string] {
	return NewGroupVideoDownload()
}

func newDownload(spec downloadSpec) *service.FuncService[DownloadRequest, string] {
	return service.NewOIDBService(spec.oidbCommand, 200, false, func(request DownloadRequest) ([]byte, error) {
		scene := wire.Message{
			"requestType":  spec.requestType,
			"businessType": spec.businessType,
		}
		if spec.group {
			scene["sceneType"] = int32(2)
		} else {
			scene["sceneType"] = int32(1)
			scene["c2C"] = wire.Message{"accountType": int32(2), "targetUid": request.SelfUID}
		}
		body, err := marshalRichMediaRequest(wire.Message{
			"reqHead": wire.Message{
				"common": wire.Message{"requestId": int32(1), "command": int32(200)},
				"scene":  scene,
				"client": wire.Message{"agentType": int32(2)},
			},
			"download": wire.Message{"node": indexNodeMessage(request.Node)},
		})
		if err != nil {
			return nil, fmt.Errorf("media: encode %s download: %w", spec.name, err)
		}
		return body, nil
	}, parseDownloadResponse)
}

func parseDownloadResponse(payload []byte) (string, error) {
	message, err := wire.Unmarshal(acidifyschemas.MessageMediaNTV2RichMediaRespSchema, payload)
	if err != nil {
		return "", fmt.Errorf("media: decode download response: %w", err)
	}
	head := childMessage(message, "respHead")
	if err := service.CheckRetCode("ntv2 download", int32Value(head, "retCode"), stringValue(head, "message")); err != nil {
		return "", err
	}
	download := childMessage(message, "download")
	info := childMessage(download, "info")
	domain := stringValue(info, "domain")
	path := stringValue(info, "urlPath")
	if domain == "" || path == "" {
		return "", fmt.Errorf("%w: domain and urlPath are required", ErrInvalidDownloadResponse)
	}
	return "https://" + domain + path + stringValue(download, "rKeyParam"), nil
}
