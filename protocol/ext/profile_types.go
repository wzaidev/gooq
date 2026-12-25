package ext

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"time"
	"unicode/utf8"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type ProfilePrivilege struct {
	Type          *int32
	Level         *int32
	Flag          *int32
	IsBig         *int32
	JumpURL       *string
	IconURL       *string
	DeluxeIconURL *string
}

type PrivilegeIcons struct {
	JumpURL *string
	Open    []ProfilePrivilege
	Closed  []ProfilePrivilege
}

type PublicProfileFields struct {
	Sign           *string
	Sex            *string
	Age            *uint32
	Level          *uint32
	BirthdayYear   *uint32
	BirthdayMonth  *uint32
	BirthdayDay    *uint32
	PhoneNum       *string
	Email          *string
	Country        *string
	Province       *string
	City           *string
	College        *string
	VIPFlag        *bool
	SVIPFlag       *bool
	YearVIPFlag    *bool
	VIPLevel       *uint32
	PrivilegeIcons *PrivilegeIcons
}

func (p PublicProfileFields) Empty() bool {
	return p.Sign == nil && p.Sex == nil && p.Age == nil && p.Level == nil &&
		p.BirthdayYear == nil && p.BirthdayMonth == nil && p.BirthdayDay == nil &&
		p.PhoneNum == nil && p.Email == nil && p.Country == nil && p.Province == nil &&
		p.City == nil && p.College == nil && p.VIPFlag == nil && p.SVIPFlag == nil &&
		p.YearVIPFlag == nil && p.VIPLevel == nil && p.PrivilegeIcons == nil
}

type UserCustomStatus struct {
	FaceID  uint32
	Wording string
}

type UserProfileInfo struct {
	UIN              uint32
	UID              string
	Nickname         string
	Remark           string
	QID              string
	Sex              string
	Age              uint32
	Sign             string
	Avatar           string
	Level            uint32
	Profile          *PublicProfileFields
	RegTime          *uint32
	BirthdayYear     *uint32
	BirthdayMonth    *uint32
	BirthdayDay      *uint32
	VIPFlag          *bool
	YearVIPFlag      *bool
	SVIPFlag         *bool
	VIPLevel         *uint32
	Status           *uint32
	ExtStatus        *uint32
	BatteryStatus    *uint32
	CustomStatus     *UserCustomStatus
	CustomStatusDesc *string
	QidianMasterFlag uint32
	QidianCrewFlag   uint32
	QidianCrewFlag2  uint32
}

type FriendInfo struct {
	UIN               uint32
	UID               string
	Nickname          string
	Remark            string
	CategoryID        uint32
	IsDoNotDisturb    bool
	IsSpecialCare     bool
	IsSpecialCareZone bool
	SpecialCareRingID string
	Profile           *PublicProfileFields
}

type GroupMemberInfo struct {
	UIN                uint32
	UID                string
	Nickname           string
	Card               string
	IsRobot            bool
	Role               string
	Level              uint32
	Title              string
	JoinTime           uint32
	LastSentTime       uint32
	ShutUpTime         uint32
	IsSpecialConcerned bool
}

func profileText(raw []byte, code uint32) (string, error) {
	if !utf8.Valid(raw) {
		return "", fmt.Errorf("invalid UTF-8 in profile property %d", code)
	}
	return string(raw), nil
}

func DecodeBirthday(raw []byte) (year, month, day *uint32, err error) {
	return decodeBirthday(raw, true)
}

func decodeBirthday(raw []byte, enforcePublicYearLimit bool) (year, month, day *uint32, err error) {
	if len(raw) != 4 {
		return nil, nil, nil, fmt.Errorf("invalid birthday length in profile property 20031")
	}
	y := uint32(binary.BigEndian.Uint16(raw[:2]))
	m, d := uint32(raw[2]), uint32(raw[3])
	if enforcePublicYearLimit && y > 9999 {
		return nil, nil, nil, fmt.Errorf("invalid date in profile property 20031")
	}
	if m == 0 && d == 0 {
		return nil, nil, nil, nil
	}
	// Go's time.Date normalization gives the same calendar validation as the
	// TypeScript UTC Date round-trip. Year zero uses leap year 2000.
	calendarYear := int(y)
	if calendarYear == 0 {
		calendarYear = 2000
	}
	if m == 0 || m > 12 || d == 0 || d > 31 {
		return nil, nil, nil, fmt.Errorf("invalid date in profile property 20031")
	}
	date := time.Date(calendarYear, time.Month(m), int(d), 0, 0, 0, 0, time.UTC)
	if int(date.Month()) != int(m) || date.Day() != int(d) {
		return nil, nil, nil, fmt.Errorf("invalid date in profile property 20031")
	}
	if y > 0 {
		year = &y
	}
	return year, &m, &d, nil
}

type membershipFields struct {
	vipFlag, yearVIPFlag, svipFlag *bool
	vipLevel                       *uint32
}

func decodeMembership(numbers map[uint32]uint32) membershipFields {
	var result membershipFields
	flags, hasFlags := numbers[41756]
	if hasFlags {
		vip, year, svip := flags&1 != 0, flags&2 != 0, flags&0x100 != 0
		result.vipFlag, result.yearVIPFlag, result.svipFlag = &vip, &year, &svip
	}
	if level, ok := numbers[41757]; ok {
		mask := level & 0xfff
		if mask != 0 {
			// QQ stores the highest VIP level as a zero-based bit position.
			// SnowLuma uses 33-clz32(mask), i.e. one greater than bits.Len32.
			decoded := uint32(bits.Len32(mask) + 1)
			result.vipLevel = &decoded
		} else if (result.vipFlag != nil && *result.vipFlag) || (result.yearVIPFlag != nil && *result.yearVIPFlag) || (result.svipFlag != nil && *result.svipFlag) || numbers[42241] == 1 {
			decoded := uint32(1)
			result.vipLevel = &decoded
		} else if _, has42241 := numbers[42241]; hasFlags && has42241 {
			decoded := uint32(0)
			result.vipLevel = &decoded
		}
	}
	return result
}

func checkUnknownTags(message wire.Message, tags ...int) error {
	for _, unknown := range wire.Unknown(message) {
		for _, tag := range tags {
			if unknown.Number == tag {
				return fmt.Errorf("unexpected wire type for privilege field %d", tag)
			}
		}
	}
	return nil
}

func decodePrivilege(entry wire.Message) (ProfilePrivilege, error) {
	if err := checkUnknownTags(entry, 1, 4, 5, 6, 7, 8, 9); err != nil {
		return ProfilePrivilege{}, err
	}
	result := ProfilePrivilege{
		Type: optionalInt32(entry, "type"), Level: optionalInt32(entry, "level"),
		Flag: optionalInt32(entry, "flag"), IsBig: optionalInt32(entry, "isBig"),
	}
	for _, item := range []struct {
		key    string
		target **string
	}{{"jumpUrl", &result.JumpURL}, {"iconUrl", &result.IconURL}, {"deluxeIconUrl", &result.DeluxeIconURL}} {
		if Has(entry, item.key) {
			text, err := profileText(Bytes(entry, item.key), 107)
			if err != nil {
				return ProfilePrivilege{}, err
			}
			*item.target = &text
		}
	}
	return result, nil
}

func DecodePublicProfile(bytesMap map[uint32][]byte, numbers map[uint32]uint32) (PublicProfileFields, error) {
	var result PublicProfileFields
	for _, item := range []struct {
		code   uint32
		target **string
	}{{102, &result.Sign}, {20011, &result.Email}, {20016, &result.PhoneNum}, {20003, &result.Country}, {20004, &result.Province}, {20020, &result.City}, {20021, &result.College}} {
		if raw, ok := bytesMap[item.code]; ok {
			text, err := profileText(raw, item.code)
			if err != nil {
				return result, err
			}
			*item.target = &text
		}
	}
	if value, ok := numbers[20037]; ok {
		result.Age = Ptr(value)
	}
	if value, ok := numbers[105]; ok {
		result.Level = Ptr(value)
	}
	if sex, ok := numbers[20009]; ok {
		value := "unknown"
		if sex == 1 {
			value = "male"
		} else if sex == 2 {
			value = "female"
		}
		result.Sex = &value
	}
	if raw, ok := bytesMap[20031]; ok && len(raw) > 0 {
		// Public-profile birthday errors are deliberately non-fatal.
		year, month, day, err := DecodeBirthday(raw)
		if err == nil {
			result.BirthdayYear, result.BirthdayMonth, result.BirthdayDay = year, month, day
		}
	}
	membership := decodeMembership(numbers)
	result.VIPFlag, result.YearVIPFlag, result.SVIPFlag, result.VIPLevel = membership.vipFlag, membership.yearVIPFlag, membership.svipFlag, membership.vipLevel
	if raw, ok := bytesMap[107]; ok {
		decoded, err := wire.Unmarshal(proton.OidbActionsBaseOidbProfilePrivilegesSchema, raw)
		if err != nil {
			return result, fmt.Errorf("invalid privilege data in profile property 107: %w", err)
		}
		if err := checkUnknownTags(decoded, 3); err != nil {
			return result, fmt.Errorf("invalid privilege data in profile property 107: %w", err)
		}
		lists := Message(decoded, "lists")
		if lists == nil {
			return result, nil
		}
		if err := checkUnknownTags(lists, 2, 3, 4); err != nil {
			return result, fmt.Errorf("invalid privilege data in profile property 107: %w", err)
		}
		icons := &PrivilegeIcons{Open: []ProfilePrivilege{}, Closed: []ProfilePrivilege{}}
		if Has(lists, "jumpUrl") {
			text, err := profileText(Bytes(lists, "jumpUrl"), 107)
			if err != nil {
				return result, fmt.Errorf("invalid privilege data in profile property 107: %w", err)
			}
			icons.JumpURL = &text
		}
		for _, rawPrivilege := range Messages(lists, "open") {
			privilege, err := decodePrivilege(rawPrivilege)
			if err != nil {
				return result, fmt.Errorf("invalid privilege data in profile property 107: %w", err)
			}
			icons.Open = append(icons.Open, privilege)
		}
		for _, rawPrivilege := range Messages(lists, "closed") {
			privilege, err := decodePrivilege(rawPrivilege)
			if err != nil {
				return result, fmt.Errorf("invalid privilege data in profile property 107: %w", err)
			}
			icons.Closed = append(icons.Closed, privilege)
		}
		result.PrivilegeIcons = icons
	}
	return result, nil
}

func applyOnlineStatus(info *UserProfileInfo, bytesMap map[uint32][]byte, numbers map[uint32]uint32) error {
	if raw, ok := numbers[27372]; ok {
		status := UnpackStatusWord(uint64(raw))
		info.Status, info.ExtStatus, info.BatteryStatus = &status.Status, &status.ExtStatus, Ptr(uint32(0))
	}
	if raw, ok := bytesMap[27406]; ok && len(raw) > 0 {
		custom, err := wire.Unmarshal(proton.OidbActionsBaseOidbCustomStatusSchema, raw)
		if err != nil {
			return err
		}
		info.CustomStatus = &UserCustomStatus{FaceID: Uint32(custom, "faceId"), Wording: String(custom, "msg")}
		info.CustomStatusDesc = Ptr(String(custom, "msg"))
	}
	return nil
}

func applyProfileDetails(info *UserProfileInfo, numbers map[uint32]uint32) {
	if registered := numbers[20026]; registered > 0 {
		info.RegTime = Ptr(registered)
	}
	membership := decodeMembership(numbers)
	info.VIPFlag, info.YearVIPFlag, info.SVIPFlag, info.VIPLevel = membership.vipFlag, membership.yearVIPFlag, membership.svipFlag, membership.vipLevel
}

func applyBirthday(info *UserProfileInfo, bytesMap map[uint32][]byte) {
	raw, ok := bytesMap[20031]
	if !ok || len(raw) != 4 {
		return
	}
	year, month, day, err := decodeBirthday(raw, false)
	if err == nil {
		info.BirthdayYear, info.BirthdayMonth, info.BirthdayDay = year, month, day
	}
}
