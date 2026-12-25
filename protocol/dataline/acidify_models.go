package dataline

import "github.com/wzaidev/gooq/message"

// DatalineDeviceType is the own-account device category used by QQ Dataline
// (0x211_0x7, chat_type = 8).
type DatalineDeviceType int32

const (
	DatalineDeviceTypeUnknown DatalineDeviceType = iota
	DatalineDeviceTypePC
	DatalineDeviceTypePhone
	DatalineDeviceTypePad
)

func (t DatalineDeviceType) TerminalType() int32 {
	switch t {
	case DatalineDeviceTypePC:
		return 1
	case DatalineDeviceTypePhone:
		return 2
	case DatalineDeviceTypePad:
		return 3
	default:
		return 0
	}
}

func (t DatalineDeviceType) VirtualUID() string {
	switch t {
	case DatalineDeviceTypePC:
		return "u_rK7NMsbv2ZjEGPdCuOiCfw"
	case DatalineDeviceTypePhone:
		return "u_Wcc5rknRRqRO8y5gxMD6sA"
	case DatalineDeviceTypePad:
		return "u_l7jpPIZxQo0mzJwoEt-SKw"
	default:
		return ""
	}
}

func DatalineDeviceTypeFromTerminalType(terminalType int32) DatalineDeviceType {
	switch terminalType {
	case 1:
		return DatalineDeviceTypePC
	case 2:
		return DatalineDeviceTypePhone
	case 3:
		return DatalineDeviceTypePad
	default:
		return DatalineDeviceTypeUnknown
	}
}

func DatalineDeviceTypeFromClientType(clientType int32) DatalineDeviceType {
	switch clientType {
	case 1, 5, 15:
		return DatalineDeviceTypePC
	case 2, 3, 4, 6, 7, 12:
		return DatalineDeviceTypePhone
	case 8, 9, 10, 11, 13:
		return DatalineDeviceTypePad
	default:
		return DatalineDeviceTypeUnknown
	}
}

func DatalineDeviceTypeFromAppID(appID int32) DatalineDeviceType {
	switch appID {
	case 1:
		return DatalineDeviceTypePC
	case 1001:
		return DatalineDeviceTypePhone
	default:
		return DatalineDeviceTypeUnknown
	}
}

func DatalineDeviceTypeFromVirtualUID(uid string) DatalineDeviceType {
	if uid == "" {
		return DatalineDeviceTypeUnknown
	}
	for _, device := range []DatalineDeviceType{
		DatalineDeviceTypePC, DatalineDeviceTypePhone, DatalineDeviceTypePad,
	} {
		if device.VirtualUID() == uid {
			return device
		}
	}
	return DatalineDeviceTypeUnknown
}

// DatalineActionInfo is optional service action metadata attached to a Dataline
// FTN/NFC file notification.
type DatalineActionInfo struct {
	ServiceName string `json:"serviceName"`
	PayloadHex  string `json:"payloadHex"`
}

// DatalineFileDownloadInfo is download endpoint metadata resolved via
// OfflineFilleHandleSvr.pb_ftn_CMD_REQ_APPLY_DOWNLOAD-1200 (cmd 0x346).
type DatalineFileDownloadInfo struct {
	URL             string   `json:"url"`
	DownloadIP      string   `json:"downloadIp"`
	DownloadDomain  string   `json:"downloadDomain"`
	Port            int32    `json:"port"`
	DownloadURLPath string   `json:"downloadUrlPath"`
	HTTPSDomain     string   `json:"httpsDomain"`
	HTTPSPort       int32    `json:"httpsPort"`
	DownloadDNS     string   `json:"downloadDns"`
	Cookie          string   `json:"cookie"`
	DownloadKeyHex  string   `json:"downloadKeyHex"`
	IPList          []string `json:"ipList"`
}

// DatalineFtnFile is an FTN (cloud/offline relay) file notification carried by
// 0x211_0x7 (sub_cmd = 1 or 9).
type DatalineFtnFile struct {
	SessionID  int64               `json:"sessionId"`
	FileName   string              `json:"fileName"`
	FileID     string              `json:"fileId"`
	FileSize   int64               `json:"fileSize"`
	FileMD5    string              `json:"fileMd5"`
	FileKey    string              `json:"fileKey"`
	IsThumb    bool                `json:"isThumb"`
	GroupID    int32               `json:"groupId"`
	GroupSize  int32               `json:"groupSize"`
	GroupIndex int32               `json:"groupIndex"`
	BatchID    int32               `json:"batchId"`
	GroupFlag  int32               `json:"groupFlag"`
	ActionInfo *DatalineActionInfo `json:"actionInfo"`
}

// DatalineNfcFile is an NFC (LAN direct-connect) file notification carried by
// 0x211_0x7 (sub_cmd = 2 or 10).
type DatalineNfcFile struct {
	SessionID  int64               `json:"sessionId"`
	FileName   string              `json:"fileName"`
	FileSize   int64               `json:"fileSize"`
	FileMD5    string              `json:"fileMd5"`
	IP         string              `json:"ip"`
	Port       int32               `json:"port"`
	URLNotify  string              `json:"urlNotify"`
	TokenKey   string              `json:"tokenKey"`
	IsThumb    bool                `json:"isThumb"`
	GroupID    int32               `json:"groupId"`
	GroupSize  int32               `json:"groupSize"`
	GroupIndex int32               `json:"groupIndex"`
	ActionInfo *DatalineActionInfo `json:"actionInfo"`
}

// DatalineHeader is the routing header embedded inside a 0x211_0x7 Dataline
// payload (MsgHeader).
type DatalineHeader struct {
	SrcAppID        int32              `json:"srcAppId"`
	SrcInstID       int32              `json:"srcInstId"`
	DstAppID        int32              `json:"dstAppId"`
	DstInstID       int32              `json:"dstInstId"`
	SrcTerminalType int32              `json:"srcTerminalType"`
	DstTerminalType int32              `json:"dstTerminalType"`
	SrcDevice       DatalineDeviceType `json:"srcDevice"`
	DstDevice       DatalineDeviceType `json:"dstDevice"`
}

// DatalineMessage is a decoded cross-device message from another logged-in
// device of the current account (e.g. "我的手机", "我的Pad", "我的电脑"),
// carried over 0x211_0x7 (type = 529, c2c_cmd = 7).
type DatalineMessage struct {
	PeerDevice     DatalineDeviceType        `json:"peerDevice"`
	PeerUID        string                    `json:"peerUid"`
	IsSelfSend     bool                      `json:"isSelfSend"`
	SubCmd         int32                     `json:"subCmd"`
	Header         DatalineHeader            `json:"header"`
	Sequence       int64                     `json:"sequence"`
	ClientSequence int64                     `json:"clientSequence"`
	Timestamp      int64                     `json:"timestamp"`
	Random         int32                     `json:"random"`
	MessageUID     int64                     `json:"messageUid"`
	SessionID      int64                     `json:"sessionId"`
	Segments       []message.IncomingSegment `json:"segments"`
	FtnFiles       []DatalineFtnFile         `json:"ftnFiles"`
	NfcFiles       []DatalineNfcFile         `json:"nfcFiles"`
	IsThumb        bool                      `json:"isThumb"`
}

// OnlineDevice is the subset of sync online-device state used to resolve
// Dataline instanceId -> clientType fallback terminal metadata.
type OnlineDevice struct {
	InstanceID    int32  `json:"instanceId"`
	ClientType    int32  `json:"clientType"`
	NewClientType int32  `json:"newClientType"`
	PlatformID    int32  `json:"platformId"`
	State         int32  `json:"state"`
	LockStatus    int32  `json:"lockStatus"`
	DeviceName    string `json:"deviceName"`
	SubInfo       string `json:"subInfo"`
}
