// Package android contains the Android client profile and login session models
// used by Acidify.
package android

import (
	"encoding/json"
	"fmt"
)

// WLogin signature bits used by AndroidAppInfo.SDKInfo.MainSigMap.
const (
	WLoginA5       int64 = 1 << 1
	WLoginReserved int64 = 1 << 4
	WLoginSTWeb    int64 = 1 << 5
	WLoginA2       int64 = 1 << 6
	WLoginST       int64 = 1 << 7
	WLoginLSKey    int64 = 1 << 9
	WLoginSKey     int64 = 1 << 12
	WLoginSig64    int64 = 1 << 13
	WLoginOpenKey  int64 = 1 << 14
	WLoginToken    int64 = 1 << 15
	WLoginVKey     int64 = 1 << 17
	WLoginD2       int64 = 1 << 18
	WLoginSID      int64 = 1 << 19
	WLoginPSKey    int64 = 1 << 20
	WLoginAQSig    int64 = 1 << 21
	WLoginLHSig    int64 = 1 << 22
	WLoginPayToken int64 = 1 << 23
	WLoginPF       int64 = 1 << 24
	WLoginDA2      int64 = 1 << 25
	WLoginQRPush   int64 = 1 << 26
	WLoginPT4Token int64 = 1 << 27
)

const bundledMainSigMap = WLoginA5 | WLoginReserved | WLoginSTWeb | WLoginA2 |
	WLoginST | WLoginLSKey | WLoginSKey | WLoginSig64 | WLoginVKey | WLoginD2 |
	WLoginSID | WLoginPSKey | WLoginAQSig | WLoginLHSig | WLoginPayToken | 1<<16

// WTLoginSDKInfo describes the Android WtLogin SDK bundled with a client.
type WTLoginSDKInfo struct {
	SDKBuildTime int64  `json:"SdkBuildTime"`
	SDKVersion   string `json:"SdkVersion"`
	MiscBitmap   int64  `json:"MiscBitMap"`
	SubSigMap    int64  `json:"SubSigMap"`
	MainSigMap   int64  `json:"MainSigMap"`
}

// UnmarshalJSON requires every SDK field with its exact serialized name.
func (s *WTLoginSDKInfo) UnmarshalJSON(data []byte) error {
	fields, err := decodeJSONObject(data)
	if err != nil {
		return fmt.Errorf("android: decode WtLoginSdkInfo: %w", err)
	}
	buildTime, err := requiredJSONField[int64](fields, "SdkBuildTime")
	if err != nil {
		return sdkInfoFieldError(err)
	}
	version, err := requiredJSONField[string](fields, "SdkVersion")
	if err != nil {
		return sdkInfoFieldError(err)
	}
	miscBitmap, err := requiredJSONField[int64](fields, "MiscBitMap")
	if err != nil {
		return sdkInfoFieldError(err)
	}
	subSigMap, err := requiredJSONField[int64](fields, "SubSigMap")
	if err != nil {
		return sdkInfoFieldError(err)
	}
	mainSigMap, err := requiredJSONField[int64](fields, "MainSigMap")
	if err != nil {
		return sdkInfoFieldError(err)
	}
	*s = WTLoginSDKInfo{
		SDKBuildTime: buildTime,
		SDKVersion:   version,
		MiscBitmap:   miscBitmap,
		SubSigMap:    subSigMap,
		MainSigMap:   mainSigMap,
	}
	return nil
}

func sdkInfoFieldError(err error) error {
	return fmt.Errorf("android: decode WtLoginSdkInfo: %w", err)
}

// AppInfo describes the Android QQ client emulated during login. JSON field
// names intentionally match Acidify's Kotlin serializer.
type AppInfo struct {
	OS               string         `json:"Os"`
	Kernel           string         `json:"Kernel,omitempty"`
	VendorOS         string         `json:"VendorOs"`
	QUA              string         `json:"Qua"`
	CurrentVersion   string         `json:"CurrentVersion"`
	PTVersion        string         `json:"PtVersion"`
	SSOVersion       int32          `json:"SsoVersion"`
	PackageName      string         `json:"PackageName"`
	APKSignatureMD5  []byte         `json:"ApkSignatureMd5"`
	SDKInfo          WTLoginSDKInfo `json:"SdkInfo"`
	AppID            int32          `json:"AppId"`
	SubAppID         int32          `json:"SubAppId"`
	AppClientVersion int32          `json:"AppClientVersion"`
}

// Bundled Android AppInfo profiles. Treat these package-level values and their
// byte slices as immutable templates. AppInfoAndroidPhone, AppInfoAndroidPad,
// and AppInfoHarmony reproduce Acidify's default aliases.
var (
	AppInfoAndroidPhone9160 = newAndroidProfile(
		"Android", "V1_AND_SQ_9.1.60_9388_YYB_D", "9.1.60.045f5d19", "9.1.60",
		1740483688, "6.0.0.2568", 537275636,
	)
	AppInfoAndroidPad9160 = newAndroidProfile(
		"ANDROID", "V1_AND_SQ_9.1.60_9388_YYB_D", "9.1.60.045f5d19", "9.1.60",
		1740483688, "6.0.0.2568", 537275675,
	)
	AppInfoAndroidPhone9170 = newAndroidProfile(
		"Android", "V1_AND_SQ_9.1.70_9898_YYB_D", "9.1.70.88c475c0", "9.1.70",
		1745224715, "6.0.0.2574", 537285947,
	)
	AppInfoAndroidPad9170 = newAndroidProfile(
		"ANDROID", "V1_AND_SQ_9.1.70_9898_YYB_D", "9.1.70.88c475c0", "9.1.70",
		1745224715, "6.0.0.2574", 537285986,
	)
	AppInfoAndroidPhone920 = newAndroidProfile(
		"Android", "V1_AND_SQ_9.2.0_10970_YYB_D", "9.2.0.0a244d9a", "9.2.0",
		1751448568, "6.0.0.2584", 537303052,
	)
	AppInfoAndroidPad920 = newAndroidProfile(
		"ANDROID", "V1_AND_SQ_9.2.0_10970_YYB_D", "9.2.0.0a244d9a", "9.2.0",
		1751448568, "6.0.0.2584", 537303091,
	)
	AppInfoAndroidPhone9220 = newAndroidProfile(
		"Android", "V1_AND_SQ_9.2.20_11650_YYB_D", "9.2.20.777b5929", "9.2.20",
		1757058014, "6.0.0.2589", 537315786,
	)
	AppInfoAndroidPad9220 = newAndroidProfile(
		"ANDROID", "V1_AND_SQ_9.2.20_11650_YYB_D", "9.2.20.777b5929", "9.2.20",
		1757058014, "6.0.0.2589", 537315825,
	)
	AppInfoAndroidPhone9280 = newAndroidProfile(
		"Android", "V1_AND_SQ_9.2.80_13690_YYB_D", "9.2.80.90316290", "9.2.80",
		1757058014, "6.0.0.2589", 537348293,
	)
	AppInfoAndroidPad9280 = newAndroidProfile(
		"ANDROID", "V1_AND_SQ_9.2.80_13690_YYB_D", "9.2.80.90316290", "9.2.80",
		1757058014, "6.0.0.2589", 537348332,
	)
	AppInfoHarmony9271 = AppInfo{
		OS:               "Harmony",
		VendorOS:         "HarmonyOS",
		CurrentVersion:   "9.2.71",
		PTVersion:        "9.2.71",
		SSOVersion:       22,
		PackageName:      "com.tencent.mqq",
		APKSignatureMD5:  make([]byte, 0),
		SDKInfo:          newSDKInfo(1757058014, "6.0.0.2589"),
		AppID:            16,
		SubAppID:         537390531,
		AppClientVersion: 0,
	}

	AppInfoAndroidPhone = AppInfoAndroidPhone9280
	AppInfoAndroidPad   = AppInfoAndroidPad9280
	AppInfoHarmony      = AppInfoHarmony9271
)

// BundledAppInfo is the registry used by Yogurt, keyed by protocol and QQ
// version. The returned values should be treated as immutable templates.
var BundledAppInfo = map[string]AppInfo{
	"AndroidPhone/9.1.60": AppInfoAndroidPhone9160,
	"AndroidPad/9.1.60":   AppInfoAndroidPad9160,
	"AndroidPhone/9.1.70": AppInfoAndroidPhone9170,
	"AndroidPad/9.1.70":   AppInfoAndroidPad9170,
	"AndroidPhone/9.2.0":  AppInfoAndroidPhone920,
	"AndroidPad/9.2.0":    AppInfoAndroidPad920,
	"AndroidPhone/9.2.20": AppInfoAndroidPhone9220,
	"AndroidPad/9.2.20":   AppInfoAndroidPad9220,
	"AndroidPhone/9.2.80": AppInfoAndroidPhone9280,
	"AndroidPad/9.2.80":   AppInfoAndroidPad9280,
	"Harmony/9.2.71":      AppInfoHarmony9271,
}

func newAndroidProfile(osName, qua, currentVersion, ptVersion string, sdkBuildTime int64, sdkVersion string, subAppID int32) AppInfo {
	return AppInfo{
		OS:             osName,
		VendorOS:       "android",
		QUA:            qua,
		CurrentVersion: currentVersion,
		PTVersion:      ptVersion,
		SSOVersion:     22,
		PackageName:    "com.tencent.mobileqq",
		APKSignatureMD5: []byte{
			0xa6, 0xb7, 0x45, 0xbf, 0x24, 0xa2, 0xc2, 0x77,
			0x52, 0x77, 0x16, 0xf6, 0xf3, 0x6e, 0xb6, 0x8d,
		},
		SDKInfo:          newSDKInfo(sdkBuildTime, sdkVersion),
		AppID:            16,
		SubAppID:         subAppID,
		AppClientVersion: 0,
	}
}

func newSDKInfo(buildTime int64, version string) WTLoginSDKInfo {
	return WTLoginSDKInfo{
		SDKBuildTime: buildTime,
		SDKVersion:   version,
		MiscBitmap:   150470524,
		SubSigMap:    66560,
		MainSigMap:   bundledMainSigMap,
	}
}

// AppInfoFromJSON decodes an Acidify AndroidAppInfo JSON object. Unknown keys
// are ignored, matching Json { ignoreUnknownKeys = true }. Every declared field
// except Kernel is required; an omitted Kernel defaults to an empty string.
func AppInfoFromJSON(input string) (AppInfo, error) {
	var info AppInfo
	if err := json.Unmarshal([]byte(input), &info); err != nil {
		return AppInfo{}, err
	}
	return info, nil
}

// ToJSON returns the compact JSON representation used by Acidify. The default
// empty Kernel is omitted, as are default values in kotlinx.serialization.
func (a AppInfo) ToJSON() (string, error) {
	encoded, err := marshalJSON(a)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// MarshalJSON encodes APKSignatureMD5 as signed JSON bytes instead of base64.
func (a AppInfo) MarshalJSON() ([]byte, error) {
	return marshalJSON(appInfoJSON{
		OS:               a.OS,
		Kernel:           a.Kernel,
		VendorOS:         a.VendorOS,
		QUA:              a.QUA,
		CurrentVersion:   a.CurrentVersion,
		PTVersion:        a.PTVersion,
		SSOVersion:       a.SSOVersion,
		PackageName:      a.PackageName,
		APKSignatureMD5:  signedByteArray(a.APKSignatureMD5),
		SDKInfo:          a.SDKInfo,
		AppID:            a.AppID,
		SubAppID:         a.SubAppID,
		AppClientVersion: a.AppClientVersion,
	})
}

// UnmarshalJSON preserves exact, case-sensitive field names while ignoring
// unknown keys, and validates the complete object before replacing the value.
func (a *AppInfo) UnmarshalJSON(data []byte) error {
	fields, err := decodeJSONObject(data)
	if err != nil {
		return fmt.Errorf("android: decode AppInfo: %w", err)
	}
	osName, err := requiredJSONField[string](fields, "Os")
	if err != nil {
		return appInfoFieldError(err)
	}
	kernel := ""
	if raw, ok := fields["Kernel"]; ok {
		if isJSONNull(raw) {
			return appInfoFieldError(fmt.Errorf("field %q must not be null", "Kernel"))
		}
		if err := json.Unmarshal(raw, &kernel); err != nil {
			return appInfoFieldError(fmt.Errorf("decode field %q: %w", "Kernel", err))
		}
	}
	vendorOS, err := requiredJSONField[string](fields, "VendorOs")
	if err != nil {
		return appInfoFieldError(err)
	}
	qua, err := requiredJSONField[string](fields, "Qua")
	if err != nil {
		return appInfoFieldError(err)
	}
	currentVersion, err := requiredJSONField[string](fields, "CurrentVersion")
	if err != nil {
		return appInfoFieldError(err)
	}
	ptVersion, err := requiredJSONField[string](fields, "PtVersion")
	if err != nil {
		return appInfoFieldError(err)
	}
	ssoVersion, err := requiredJSONField[int32](fields, "SsoVersion")
	if err != nil {
		return appInfoFieldError(err)
	}
	packageName, err := requiredJSONField[string](fields, "PackageName")
	if err != nil {
		return appInfoFieldError(err)
	}
	signature, err := requiredJSONField[signedByteArray](fields, "ApkSignatureMd5")
	if err != nil {
		return appInfoFieldError(err)
	}
	sdkInfo, err := requiredJSONField[WTLoginSDKInfo](fields, "SdkInfo")
	if err != nil {
		return appInfoFieldError(err)
	}
	appID, err := requiredJSONField[int32](fields, "AppId")
	if err != nil {
		return appInfoFieldError(err)
	}
	subAppID, err := requiredJSONField[int32](fields, "SubAppId")
	if err != nil {
		return appInfoFieldError(err)
	}
	appClientVersion, err := requiredJSONField[int32](fields, "AppClientVersion")
	if err != nil {
		return appInfoFieldError(err)
	}

	*a = AppInfo{
		OS:               osName,
		Kernel:           kernel,
		VendorOS:         vendorOS,
		QUA:              qua,
		CurrentVersion:   currentVersion,
		PTVersion:        ptVersion,
		SSOVersion:       ssoVersion,
		PackageName:      packageName,
		APKSignatureMD5:  []byte(signature),
		SDKInfo:          sdkInfo,
		AppID:            appID,
		SubAppID:         subAppID,
		AppClientVersion: appClientVersion,
	}
	return nil
}

func appInfoFieldError(err error) error {
	return fmt.Errorf("android: decode AppInfo: %w", err)
}

type appInfoJSON struct {
	OS               string          `json:"Os"`
	Kernel           string          `json:"Kernel,omitempty"`
	VendorOS         string          `json:"VendorOs"`
	QUA              string          `json:"Qua"`
	CurrentVersion   string          `json:"CurrentVersion"`
	PTVersion        string          `json:"PtVersion"`
	SSOVersion       int32           `json:"SsoVersion"`
	PackageName      string          `json:"PackageName"`
	APKSignatureMD5  signedByteArray `json:"ApkSignatureMd5"`
	SDKInfo          WTLoginSDKInfo  `json:"SdkInfo"`
	AppID            int32           `json:"AppId"`
	SubAppID         int32           `json:"SubAppId"`
	AppClientVersion int32           `json:"AppClientVersion"`
}
