package system

import (
	"bytes"
	"errors"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestAliveAndHeartbeatBytes(t *testing.T) {
	if got := BuildAlive(); !bytes.Equal(got, []byte{0, 0, 0, 4}) {
		t.Fatalf("Alive = %x", got)
	}
	heartbeat, err := BuildHeartbeat()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(heartbeat, []byte{0x08, 0x01}) {
		t.Fatalf("Heartbeat = %x", heartbeat)
	}
}

func TestPCDeviceAndOnlinePackets(t *testing.T) {
	versions := map[string]string{
		"Windows": "Windows 10.0.19042", "Mac": "macOS 14.4.1", "Linux": "Ubuntu 22.04.4 LTS", "Other": "",
	}
	for os, want := range versions {
		device := GeneratePCDeviceInfo(PCProfile{OS: os})
		if got := device["osVer"]; got != want {
			t.Fatalf("%s osVer = %q, want %q", os, got, want)
		}
	}
	profile := PCProfile{
		DeviceName: "Lagrange-abcdef", Kernel: "Linux", OS: "Linux", VendorOS: "linux",
		CurrentVersion: "3.2.26-46494", Guid: []byte{0xab, 0xcd},
	}
	packet, err := BuildBotOnline(profile)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := wire.Unmarshal(acidifyschemas.SystemRegisterInfoSchema, packet)
	if err != nil {
		t.Fatal(err)
	}
	if decoded["guid"] != "abcd" || decoded["currentVersion"] != profile.CurrentVersion {
		t.Fatalf("register fields = %#v", decoded)
	}
	device := decoded["device"].(wire.Message)
	if device["devName"] != profile.DeviceName || device["devType"] != "Linux" || device["osVer"] != versions["Linux"] || device["vendorOsName"] != "linux" {
		t.Fatalf("device = %#v", device)
	}
	business := decoded["businessInfo"].(wire.Message)
	if business["notifySwitch"] != int32(1) || business["bindUinNotifySwitch"] != int32(1) {
		t.Fatalf("business = %#v", business)
	}
	offline, err := BuildBotOffline(device)
	if err != nil {
		t.Fatal(err)
	}
	offlineMessage, err := wire.Unmarshal(acidifyschemas.SystemUnRegisterInfoSchema, offline)
	if err != nil {
		t.Fatal(err)
	}
	if offlineMessage["device"].(wire.Message)["devName"] != profile.DeviceName {
		t.Fatalf("offline = %#v", offlineMessage)
	}
	if offlineMessage["regType"] != int32(0) || offlineMessage["triggerType"] != int32(0) {
		t.Fatalf("user-triggered offline trigger fields = %#v", offlineMessage)
	}
	passive, err := BuildBotOfflineWithTrigger(device, false)
	if err != nil {
		t.Fatal(err)
	}
	passiveMessage, err := wire.Unmarshal(acidifyschemas.SystemUnRegisterInfoSchema, passive)
	if err != nil {
		t.Fatal(err)
	}
	if passiveMessage["regType"] != int32(0) || passiveMessage["triggerType"] != int32(1) ||
		passiveMessage["device"].(wire.Message)["devName"] != profile.DeviceName {
		t.Fatalf("passive offline = %#v", passiveMessage)
	}
}

func TestRegisterSuccessAndFailure(t *testing.T) {
	success := append([]byte{0x12, 0x10}, []byte("register success")...)
	if err := RequireRegisterSuccess(success); err != nil {
		t.Fatal(err)
	}
	message, err := ParseRegisterInfoResponse(success)
	if err != nil || message != "register success" {
		t.Fatalf("message=%q err=%v", message, err)
	}
	failure := append([]byte{0x12, 0x06}, []byte("denied")...)
	if err := RequireRegisterSuccess(failure); err == nil {
		t.Fatal("accepted failed registration")
	} else {
		var onlineError *BotOnlineError
		if !errors.As(err, &onlineError) || onlineError.SystemMsg != "denied" {
			t.Fatalf("error = %v", err)
		}
	}
}

func TestAndroidInfoSyncFields(t *testing.T) {
	packet, err := BuildAndroidInfoSync(AndroidProfile{
		DeviceName: "Lagrange-android", CurrentVersion: "9.0.0", Guid: []byte{1, 2},
	}, int32(0x01020304))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := wire.Unmarshal(acidifyschemas.SystemSsoInfoSyncReqSchema, packet)
	if err != nil {
		t.Fatal(err)
	}
	if decoded["syncFlag"] != int32(735) || decoded["reqRandom"] != int32(0x01020304) || decoded["curActiveStatus"] != int32(2) {
		t.Fatalf("sync header = %#v", decoded)
	}
	normal := decoded["normalConfig"].(wire.Message)
	entries := normal["intCfg"].([]wire.Message)
	if len(entries) != 2 || entries[0]["key"] != int32(46) || entries[1]["key"] != int32(283) {
		t.Fatalf("intCfg = %#v", entries)
	}
	register := decoded["registerInfo"].(wire.Message)
	if value, ok := register["kickPc"]; !ok || value != false {
		t.Fatalf("explicit kickPc was lost: %#v", register)
	}
	if register["localeId"] != int32(2052) || register["registerVendorType"] != int32(6) || register["batteryStatus"] != int32(0) {
		t.Fatalf("register = %#v", register)
	}
	device := register["device"].(wire.Message)
	if device["devType"] != "alioth" || device["osVer"] != "13" || device["brand"] != "MIUI" || device["vendorOsName"] != "V816" {
		t.Fatalf("Android device = %#v", device)
	}
	appState := decoded["appState"].(wire.Message)
	if appState["appStatus"] != int32(1) {
		t.Fatalf("appState = %#v", appState)
	}
	response, err := wire.Marshal(acidifyschemas.SystemSsoInfoSyncRespSchema, wire.Message{
		"registerInfoResponse": wire.Message{"message": "register success"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := RequireAndroidInfoSyncSuccess(response); err != nil {
		t.Fatal(err)
	}
}

func TestRequestRandom(t *testing.T) {
	if _, err := NewRequestRandom(); err != nil {
		t.Fatal(err)
	}
}
