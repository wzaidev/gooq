// Package dataline implements SnowLuma's pure QQ my-device message codec and
// stable virtual PC, phone, and Pad contacts. It is independent of Acidify's
// event and message models.
package dataline

const (
	// SelfTerType identifies the logged-in QQ terminal in a dataline header.
	SelfTerType uint32 = 1

	TerPC    uint32 = 1
	TerPhone uint32 = 2
	TerPad   uint32 = 3
)

// Stable OneBot user_ids reserved for the three official device peers.
const (
	UINPC    uint32 = 0x7e000001
	UINPhone uint32 = 0x7e000002
	UINPad   uint32 = 0x7e000003
)

// DeviceContact is an official "my computer / my phone / my Pad" peer.
type DeviceContact struct {
	TerType uint32
	UID     string
	Name    string
	UIN     uint32
}

var deviceContacts = [...]DeviceContact{
	{TerType: TerPC, UID: "u_rK7NMsbv2ZjEGPdCuOiCfw", Name: "我的电脑", UIN: UINPC},
	{TerType: TerPhone, UID: "u_Wcc5rknRRqRO8y5gxMD6sA", Name: "我的手机", UIN: UINPhone},
	{TerType: TerPad, UID: "u_l7jpPIZxQo0mzJwoEt-SKw", Name: "我的Pad", UIN: UINPad},
}

// Devices returns a copy in PC, phone, Pad order.
func Devices() []DeviceContact {
	result := make([]DeviceContact, len(deviceContacts))
	copy(result, deviceContacts[:])
	return result
}

// FindDeviceByUIN finds a stable virtual contact by its reserved user_id.
func FindDeviceByUIN(uin uint32) (DeviceContact, bool) {
	for _, device := range deviceContacts {
		if device.UIN == uin {
			return device, true
		}
	}
	return DeviceContact{}, false
}

// FindDeviceByTerType finds a virtual contact by its terminal type.
func FindDeviceByTerType(terType uint32) (DeviceContact, bool) {
	for _, device := range deviceContacts {
		if device.TerType == terType {
			return device, true
		}
	}
	return DeviceContact{}, false
}

// FriendEntry is the OneBot-shaped representation of a virtual device contact.
type FriendEntry struct {
	UserID   uint32 `json:"user_id"`
	Nickname string `json:"nickname"`
	Remark   string `json:"remark"`
}

// FriendListEntries returns fresh entries suitable for appending to a friend
// list. Mutating the result cannot alter the stable contact registry.
func FriendListEntries() []FriendEntry {
	entries := make([]FriendEntry, 0, len(deviceContacts))
	for _, device := range deviceContacts {
		entries = append(entries, FriendEntry{
			UserID: device.UIN, Nickname: device.Name, Remark: device.Name,
		})
	}
	return entries
}

// AppIDForTerType mirrors the official terminal routing IDs: PC is 1 and all
// other terminal types use 1001.
func AppIDForTerType(terType uint32) uint32 {
	if terType == TerPC {
		return 1
	}
	return 1001
}
