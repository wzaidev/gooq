// Package common contains the PC client profile and login session models used
// by Acidify.
package common

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// AppInfo describes the QQ PC client emulated during login. Its JSON field
// names intentionally match Acidify's Kotlin serializer rather than Go naming
// conventions.
type AppInfo struct {
	OS               string `json:"Os"`
	Kernel           string `json:"Kernel"`
	VendorOS         string `json:"VendorOs"`
	CurrentVersion   string `json:"CurrentVersion"`
	MiscBitmap       int32  `json:"MiscBitmap"`
	PTVersion        string `json:"PtVersion"`
	SSOVersion       int32  `json:"SsoVersion"`
	PackageName      string `json:"PackageName"`
	WTLoginSDK       string `json:"WtLoginSdk"`
	AppID            int32  `json:"AppId"`
	SubAppID         int32  `json:"SubAppId"`
	AppClientVersion int32  `json:"AppClientVersion"`
	MainSigMap       int32  `json:"MainSigMap"`
	SubSigMap        int32  `json:"SubSigMap"`
	NTLoginType      int32  `json:"NTLoginType"`
}

// ErrAppInfoProfileMismatch reports an attempt to use a session with a different
// protocol identity from the one to which it was bound.
var ErrAppInfoProfileMismatch = errors.New("common: session AppInfo profile mismatch")

// ValidateAppInfoBinding checks a binding loaded from separate session metadata.
// AppInfo is deliberately not added to SessionStore's Kotlin-compatible JSON.
// A nil binding represents an old session that has not been bound yet.
func ValidateAppInfoBinding(bound *AppInfo, requested AppInfo) error {
	if bound == nil || *bound == requested {
		return nil
	}
	return fmt.Errorf("%w: bound %s %s, requested %s %s",
		ErrAppInfoProfileMismatch, bound.OS, bound.CurrentVersion, requested.OS, requested.CurrentVersion)
}

// Bundled PC AppInfo profiles. Treat these package-level values as immutable
// templates. AppInfoLinux and AppInfoMac reproduce Acidify's default aliases.
var (
	AppInfoLinux39038 = AppInfo{
		OS:               "Linux",
		Kernel:           "Linux",
		VendorOS:         "linux",
		CurrentVersion:   "3.2.19-39038",
		MiscBitmap:       32764,
		PTVersion:        "2.0.0",
		SSOVersion:       19,
		PackageName:      "com.tencent.qq",
		WTLoginSDK:       "nt.wtlogin.0.0.1",
		AppID:            1600001615,
		SubAppID:         537313942,
		AppClientVersion: 39038,
		MainSigMap:       169742560,
		SubSigMap:        0,
		NTLoginType:      1,
	}
	AppInfoLinux46494 = AppInfo{
		OS:               "Linux",
		Kernel:           "Linux",
		VendorOS:         "linux",
		CurrentVersion:   "3.2.26-46494",
		MiscBitmap:       32764,
		PTVersion:        "2.0.0",
		SSOVersion:       19,
		PackageName:      "com.tencent.qq",
		WTLoginSDK:       "nt.wtlogin.0.0.1",
		AppID:            1600001615,
		SubAppID:         537345891,
		AppClientVersion: 46494,
		MainSigMap:       169742560,
		SubSigMap:        0,
		NTLoginType:      1,
	}
	// AppInfoLinux54395 is the identity extracted from the official
	// QQ_3.2.35_261103_x86_64_01.rpm. NeoLuna's
	// docs/verification/appinfo-linux-54395.json records the source-backed values,
	// including SubAppID from resources/app/appid.linux.
	AppInfoLinux54395 = AppInfo{
		OS:               "Linux",
		Kernel:           "Linux",
		VendorOS:         "linux",
		CurrentVersion:   "3.2.35-54395",
		MiscBitmap:       32764,
		PTVersion:        "2.0.0",
		SSOVersion:       19,
		PackageName:      "com.tencent.qq",
		WTLoginSDK:       "nt.wtlogin.0.0.1",
		AppID:            1600001615,
		SubAppID:         537391511,
		AppClientVersion: 54395,
		MainSigMap:       169742560,
		SubSigMap:        0,
		NTLoginType:      1,
	}
	AppInfoMac52194 = AppInfo{
		OS:               "Mac",
		Kernel:           "Darwin",
		VendorOS:         "macos",
		CurrentVersion:   "7.0.0-52194",
		MiscBitmap:       32764,
		PTVersion:        "2.0.0",
		SSOVersion:       23,
		PackageName:      "com.tencent.qq",
		WTLoginSDK:       "nt.wtlogin.0.0.1",
		AppID:            1600001602,
		SubAppID:         537379435,
		AppClientVersion: 52194,
		MainSigMap:       169742560,
		SubSigMap:        0,
		NTLoginType:      5,
	}
	AppInfoMac52892 = AppInfo{
		OS:               "Mac",
		Kernel:           "Darwin",
		VendorOS:         "macos",
		CurrentVersion:   "7.0.1-52892",
		MiscBitmap:       32764,
		PTVersion:        "2.0.0",
		SSOVersion:       23,
		PackageName:      "com.tencent.qq",
		WTLoginSDK:       "nt.wtlogin.0.0.1",
		AppID:            1600001602,
		SubAppID:         537382843,
		AppClientVersion: 52892,
		MainSigMap:       169742560,
		SubSigMap:        0,
		NTLoginType:      5,
	}

	// Keep the historical aliases stable: selecting 54395 must be explicit so an
	// existing session is never silently switched to a new protocol identity.
	AppInfoLinux = AppInfoLinux39038
	AppInfoMac   = AppInfoMac52892
)

// AppInfoFromJSON decodes an Acidify AppInfo JSON object. Unknown keys are
// ignored, matching the Json { ignoreUnknownKeys = true } configuration used by
// AppInfo.kt. All fifteen declared fields remain required.
func AppInfoFromJSON(input string) (AppInfo, error) {
	var info AppInfo
	if err := json.Unmarshal([]byte(input), &info); err != nil {
		return AppInfo{}, err
	}
	return info, nil
}

// ToJSON returns the compact JSON representation used by Acidify.
func (a AppInfo) ToJSON() (string, error) {
	encoded, err := marshalJSON(a)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// UnmarshalJSON preserves kotlinx.serialization's exact, case-sensitive field
// names. encoding/json's normal case-insensitive struct matching would not.
func (a *AppInfo) UnmarshalJSON(data []byte) error {
	fields, err := decodeJSONObject(data)
	if err != nil {
		return fmt.Errorf("common: decode AppInfo: %w", err)
	}

	osName, err := requiredJSONField[string](fields, "Os")
	if err != nil {
		return appInfoFieldError(err)
	}
	kernel, err := requiredJSONField[string](fields, "Kernel")
	if err != nil {
		return appInfoFieldError(err)
	}
	vendorOS, err := requiredJSONField[string](fields, "VendorOs")
	if err != nil {
		return appInfoFieldError(err)
	}
	currentVersion, err := requiredJSONField[string](fields, "CurrentVersion")
	if err != nil {
		return appInfoFieldError(err)
	}
	miscBitmap, err := requiredJSONField[int32](fields, "MiscBitmap")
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
	wtLoginSDK, err := requiredJSONField[string](fields, "WtLoginSdk")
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
	mainSigMap, err := requiredJSONField[int32](fields, "MainSigMap")
	if err != nil {
		return appInfoFieldError(err)
	}
	subSigMap, err := requiredJSONField[int32](fields, "SubSigMap")
	if err != nil {
		return appInfoFieldError(err)
	}
	ntLoginType, err := requiredJSONField[int32](fields, "NTLoginType")
	if err != nil {
		return appInfoFieldError(err)
	}

	*a = AppInfo{
		OS:               osName,
		Kernel:           kernel,
		VendorOS:         vendorOS,
		CurrentVersion:   currentVersion,
		MiscBitmap:       miscBitmap,
		PTVersion:        ptVersion,
		SSOVersion:       ssoVersion,
		PackageName:      packageName,
		WTLoginSDK:       wtLoginSDK,
		AppID:            appID,
		SubAppID:         subAppID,
		AppClientVersion: appClientVersion,
		MainSigMap:       mainSigMap,
		SubSigMap:        subSigMap,
		NTLoginType:      ntLoginType,
	}
	return nil
}

func appInfoFieldError(err error) error {
	return fmt.Errorf("common: decode AppInfo: %w", err)
}

func decodeJSONObject(data []byte) (map[string]json.RawMessage, error) {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil, fmt.Errorf("expected JSON object, got null")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, fmt.Errorf("expected JSON object")
	}
	return fields, nil
}

func requiredJSONField[T any](fields map[string]json.RawMessage, name string) (T, error) {
	var zero T
	raw, ok := fields[name]
	if !ok {
		return zero, fmt.Errorf("missing required field %q", name)
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return zero, fmt.Errorf("field %q must not be null", name)
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return zero, fmt.Errorf("decode field %q: %w", name, err)
	}
	return value, nil
}
