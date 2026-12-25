package file

import (
	"context"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const CommandGetDatalineFileDownloadInfo = "OfflineFilleHandleSvr.pb_ftn_CMD_REQ_APPLY_DOWNLOAD-1200"

const (
	datalineBusinessID int32 = 38
	datalineClientType int32 = 104
)

var datalineDownloadSequence atomic.Uint32

type GetDatalineFileDownloadInfoInput struct {
	Uin       int64
	FileUuid  string
	OwnerType int32
}

var GetDatalineFileDownloadInfo = NewGetDatalineFileDownloadInfoService()

func NewGetDatalineFileDownloadInfoService() *service.FuncService[GetDatalineFileDownloadInfoInput, datalinemodel.DatalineFileDownloadInfo] {
	return service.NewService(CommandGetDatalineFileDownloadInfo,
		func(input GetDatalineFileDownloadInfoInput) ([]byte, error) {
			uuid := []byte(input.FileUuid)
			if uuid == nil {
				uuid = []byte{}
			}
			return wire.Marshal(acidifyschemas.MiscCmd0x346ApplyDownloadReqSchema, wire.Message{
				"cmd": int32(1200), "seq": int32(datalineDownloadSequence.Add(1)),
				"applyDownloadReq": wire.Message{
					"uin": input.Uin, "uuid": uuid, "ownerType": input.OwnerType,
				},
				"businessId": datalineBusinessID, "clientType": datalineClientType,
			})
		},
		parseGetDatalineFileDownloadInfo,
	)
}

func CallGetDatalineFileDownloadInfo(
	ctx context.Context,
	dispatcher *service.Dispatcher,
	input GetDatalineFileDownloadInfoInput,
	timeout ...time.Duration,
) (datalinemodel.DatalineFileDownloadInfo, error) {
	return service.Call(ctx, dispatcher, GetDatalineFileDownloadInfo, input, timeout...)
}

func datalineStringList(message wire.Message, name string) []string {
	out := make([]string, 0)
	switch values := message[name].(type) {
	case []string:
		out = append(out, values...)
	case []any:
		for _, value := range values {
			if text, ok := value.(string); ok {
				out = append(out, text)
			}
		}
	}
	return out
}

func parseGetDatalineFileDownloadInfo(payload []byte) (datalinemodel.DatalineFileDownloadInfo, error) {
	var zero datalinemodel.DatalineFileDownloadInfo
	response, err := wire.Unmarshal(acidifyschemas.MiscCmd0x346ApplyDownloadRespSchema, payload)
	if err != nil {
		return zero, fmt.Errorf("file: decode GetDatalineFileDownloadInfo response: %w", err)
	}
	body := childMessage(response, "applyDownloadResp")
	if retCode := int32Value(body, "retCode"); retCode != 0 {
		return zero, &service.ServiceException{
			Cmd: CommandGetDatalineFileDownloadInfo, RetCode: retCode, Extra: stringValue(body, "retMsg"),
		}
	}
	info := childMessage(body, "downloadInfo")
	downloadKeyHex := hex.EncodeToString(bytesValue(info, "downloadKey"))
	rawPath := stringValue(info, "downloadUrl")
	if rawPath == "" && downloadKeyHex != "" {
		rawPath = "/?rkey=" + downloadKeyHex
	}
	path := rawPath
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	downloadIP := stringValue(info, "downloadIp")
	downloadDomain := stringValue(info, "downloadDomain")
	port := int32Value(info, "port")
	httpsDomain := stringValue(info, "httpsDomain")
	httpsPort := int32Value(info, "httpsPort")
	downloadDNS := stringValue(info, "downloadDns")
	ipList := datalineStringList(info, "downloadIpList")
	portSuffix := ""
	if port > 0 {
		portSuffix = ":" + strconv.FormatInt(int64(port), 10)
	}
	var url string
	switch {
	case path == "":
	case httpsDomain != "" && httpsPort > 0:
		url = "https://" + httpsDomain + ":" + strconv.FormatInt(int64(httpsPort), 10) + path
	case httpsDomain != "":
		url = "https://" + httpsDomain + path
	case downloadDomain != "":
		url = "http://" + downloadDomain + portSuffix + path
	case downloadDNS != "":
		url = "http://" + downloadDNS + portSuffix + path
	case downloadIP != "":
		url = "http://" + downloadIP + portSuffix + path
	case len(ipList) > 0:
		url = "http://" + ipList[0] + portSuffix + path
	}
	if url == "" {
		return zero, fmt.Errorf(
			"Empty download url info in Cmd0x346ApplyDownloadResp (httpsDomain=%s, downloadDomain=%s, downloadDns=%s, downloadIp=%s, hasDownloadUrl=%t, hasDownloadKey=%t)",
			httpsDomain, downloadDomain, downloadDNS, downloadIP, rawPath != "", downloadKeyHex != "",
		)
	}
	return datalinemodel.DatalineFileDownloadInfo{
		URL: url, DownloadIP: downloadIP, DownloadDomain: downloadDomain, Port: port,
		DownloadURLPath: path, HTTPSDomain: httpsDomain, HTTPSPort: httpsPort,
		DownloadDNS: downloadDNS, Cookie: stringValue(info, "cookie"),
		DownloadKeyHex: downloadKeyHex, IPList: ipList,
	}, nil
}
