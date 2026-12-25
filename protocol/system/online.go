package system

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

const (
	CommandBotOnline       = "trpc.qq_new_tech.status_svc.StatusService.Register"
	CommandBotOffline      = "trpc.qq_new_tech.status_svc.StatusService.UnRegister"
	CommandAndroidInfoSync = "trpc.msg.register_proxy.RegisterProxy.SsoInfoSync"
)

type PCProfile struct {
	DeviceName     string
	Kernel         string
	OS             string
	VendorOS       string
	CurrentVersion string
	Guid           []byte
}

type BotOnlineError struct{ SystemMsg string }

func (e *BotOnlineError) Error() string { return "Bot online failed: " + e.SystemMsg }

func GeneratePCDeviceInfo(profile PCProfile) wire.Message {
	osVersion := ""
	switch profile.OS {
	case "Windows":
		osVersion = "Windows 10.0.19042"
	case "Mac":
		osVersion = "macOS 14.4.1"
	case "Linux":
		osVersion = "Ubuntu 22.04.4 LTS"
	}
	return wire.Message{
		"devName": profile.DeviceName, "devType": profile.Kernel, "osVer": osVersion, "vendorOsName": profile.VendorOS,
	}
}

func GenerateKuromeDeviceInfo(deviceName, kernel, vendorOS string) wire.Message {
	return wire.Message{
		"devName": deviceName, "devType": kernel, "osVer": "Android 12.0", "vendorOsName": vendorOS,
	}
}

func BuildBotOnline(profile PCProfile) ([]byte, error) {
	return wire.Marshal(acidifyschemas.SystemRegisterInfoSchema, wire.Message{
		"guid": hex.EncodeToString(profile.Guid), "currentVersion": profile.CurrentVersion,
		"device":       GeneratePCDeviceInfo(profile),
		"businessInfo": wire.Message{"notifySwitch": int32(1), "bindUinNotifySwitch": int32(1)},
	})
}

func BuildBotOffline(device wire.Message) ([]byte, error) {
	return BuildBotOfflineWithTrigger(device, true)
}

// BuildBotOfflineWithTrigger encodes UnRegisterInfo. Acidify 2.0 uses
// triggerType=0 for a user-triggered offline and triggerType=1 for the passive
// UnRegister sent after KickNT; regType is always explicit zero.
func BuildBotOfflineWithTrigger(device wire.Message, userTrigger bool) ([]byte, error) {
	triggerType := int32(0)
	if !userTrigger {
		triggerType = 1
	}
	return wire.Marshal(acidifyschemas.SystemUnRegisterInfoSchema, wire.Message{
		"regType": int32(0), "device": device, "triggerType": triggerType,
	})
}

func ParseRegisterInfoResponse(payload []byte) (string, error) {
	message, err := wire.Unmarshal(acidifyschemas.SystemRegisterInfoResponseSchema, payload)
	if err != nil {
		return "", err
	}
	text, _ := message["message"].(string)
	return text, nil
}

func RequireRegisterSuccess(payload []byte) error {
	message, err := ParseRegisterInfoResponse(payload)
	if err != nil {
		return err
	}
	if message != "register success" {
		return &BotOnlineError{SystemMsg: message}
	}
	return nil
}

func BuildAlive() []byte { return []byte{0, 0, 0, 4} }

func BuildHeartbeat() ([]byte, error) {
	return wire.Marshal(acidifyschemas.SystemSsoHeartBeatSchema, wire.Message{"type": int32(1)})
}

type AndroidProfile struct {
	DeviceName     string
	CurrentVersion string
	Guid           []byte
}

func NewRequestRandom() (int32, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, fmt.Errorf("sso: generate request random: %w", err)
	}
	return int32(binary.BigEndian.Uint32(b[:])), nil
}

func BuildAndroidInfoSync(profile AndroidProfile, requestRandom int32) ([]byte, error) {
	mapEntry := func(key, value int32) wire.Message {
		return wire.Message{"key": key, "value": value}
	}
	emptyCookie := func() wire.Message { return wire.Message{"c2cLastMsgTime": int64(0)} }
	return wire.Marshal(acidifyschemas.SystemSsoInfoSyncReqSchema, wire.Message{
		"syncFlag": int32(735), "reqRandom": requestRandom, "curActiveStatus": int32(2), "groupLastMsgTime": int64(0),
		"c2cSyncInfo": wire.Message{
			"c2cMsgCookie": emptyCookie(), "c2cLastMsgTime": int64(0), "lastC2CMsgCookie": emptyCookie(),
		},
		"normalConfig": wire.Message{"intCfg": []wire.Message{mapEntry(46, 0), mapEntry(283, 0)}},
		"registerInfo": wire.Message{
			"guid": hex.EncodeToString(profile.Guid), "kickPc": false, "currentVersion": profile.CurrentVersion,
			"isFirstRegisterProxyOnline": false, "localeId": int32(2052),
			"device": wire.Message{
				"devName": profile.DeviceName, "devType": "alioth", "osVer": "13", "brand": "MIUI", "vendorOsName": "V816",
			},
			"setMute": int32(0), "registerVendorType": int32(6), "regType": int32(1),
			"businessInfo":  wire.Message{"notifySwitch": int32(1), "bindUinNotifySwitch": int32(1)},
			"batteryStatus": int32(0),
		},
		"unknown":  []wire.Message{mapEntry(0, 1)},
		"appState": wire.Message{"isDelayRequest": int32(0), "appStatus": int32(1), "silenceStatus": int32(0)},
	})
}

func RequireAndroidInfoSyncSuccess(payload []byte) error {
	message, err := wire.Unmarshal(acidifyschemas.SystemSsoInfoSyncRespSchema, payload)
	if err != nil {
		return err
	}
	register, ok := message["registerInfoResponse"].(wire.Message)
	if !ok {
		return fmt.Errorf("sso: missing registerInfoResponse")
	}
	text, _ := register["message"].(string)
	if text != "register success" {
		return &BotOnlineError{SystemMsg: text}
	}
	return nil
}
