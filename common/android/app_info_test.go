package android

import (
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestBundledAppInfoProfilesAndRegistry(t *testing.T) {
	tests := []struct {
		key            string
		info           AppInfo
		os             string
		qua            string
		currentVersion string
		ptVersion      string
		sdkBuildTime   int64
		sdkVersion     string
		subAppID       int32
	}{
		{"AndroidPhone/9.1.60", AppInfoAndroidPhone9160, "Android", "V1_AND_SQ_9.1.60_9388_YYB_D", "9.1.60.045f5d19", "9.1.60", 1740483688, "6.0.0.2568", 537275636},
		{"AndroidPad/9.1.60", AppInfoAndroidPad9160, "ANDROID", "V1_AND_SQ_9.1.60_9388_YYB_D", "9.1.60.045f5d19", "9.1.60", 1740483688, "6.0.0.2568", 537275675},
		{"AndroidPhone/9.1.70", AppInfoAndroidPhone9170, "Android", "V1_AND_SQ_9.1.70_9898_YYB_D", "9.1.70.88c475c0", "9.1.70", 1745224715, "6.0.0.2574", 537285947},
		{"AndroidPad/9.1.70", AppInfoAndroidPad9170, "ANDROID", "V1_AND_SQ_9.1.70_9898_YYB_D", "9.1.70.88c475c0", "9.1.70", 1745224715, "6.0.0.2574", 537285986},
		{"AndroidPhone/9.2.0", AppInfoAndroidPhone920, "Android", "V1_AND_SQ_9.2.0_10970_YYB_D", "9.2.0.0a244d9a", "9.2.0", 1751448568, "6.0.0.2584", 537303052},
		{"AndroidPad/9.2.0", AppInfoAndroidPad920, "ANDROID", "V1_AND_SQ_9.2.0_10970_YYB_D", "9.2.0.0a244d9a", "9.2.0", 1751448568, "6.0.0.2584", 537303091},
		{"AndroidPhone/9.2.20", AppInfoAndroidPhone9220, "Android", "V1_AND_SQ_9.2.20_11650_YYB_D", "9.2.20.777b5929", "9.2.20", 1757058014, "6.0.0.2589", 537315786},
		{"AndroidPad/9.2.20", AppInfoAndroidPad9220, "ANDROID", "V1_AND_SQ_9.2.20_11650_YYB_D", "9.2.20.777b5929", "9.2.20", 1757058014, "6.0.0.2589", 537315825},
		{"AndroidPhone/9.2.80", AppInfoAndroidPhone9280, "Android", "V1_AND_SQ_9.2.80_13690_YYB_D", "9.2.80.90316290", "9.2.80", 1757058014, "6.0.0.2589", 537348293},
		{"AndroidPad/9.2.80", AppInfoAndroidPad9280, "ANDROID", "V1_AND_SQ_9.2.80_13690_YYB_D", "9.2.80.90316290", "9.2.80", 1757058014, "6.0.0.2589", 537348332},
	}
	if len(BundledAppInfo) != 11 {
		t.Fatalf("BundledAppInfo contains %d entries, want 11", len(BundledAppInfo))
	}
	wantSignature, _ := hex.DecodeString("a6b745bf24a2c277527716f6f36eb68d")
	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			registered, ok := BundledAppInfo[test.key]
			if !ok || !reflect.DeepEqual(registered, test.info) {
				t.Fatalf("registry value mismatch: %#v", registered)
			}
			info := test.info
			if info.OS != test.os || info.VendorOS != "android" || info.Kernel != "" {
				t.Errorf("OS fields = %q %q %q", info.OS, info.VendorOS, info.Kernel)
			}
			if info.QUA != test.qua || info.CurrentVersion != test.currentVersion || info.PTVersion != test.ptVersion {
				t.Errorf("version fields = %q %q %q", info.QUA, info.CurrentVersion, info.PTVersion)
			}
			if info.SSOVersion != 22 || info.PackageName != "com.tencent.mobileqq" || info.AppID != 16 || info.SubAppID != test.subAppID || info.AppClientVersion != 0 {
				t.Errorf("application fields = %#v", info)
			}
			if !reflect.DeepEqual(info.APKSignatureMD5, wantSignature) {
				t.Errorf("signature = %x, want %x", info.APKSignatureMD5, wantSignature)
			}
			wantSDK := WTLoginSDKInfo{SDKBuildTime: test.sdkBuildTime, SDKVersion: test.sdkVersion, MiscBitmap: 150470524, SubSigMap: 66560, MainSigMap: 16724722}
			if info.SDKInfo != wantSDK {
				t.Errorf("SDK info = %#v, want %#v", info.SDKInfo, wantSDK)
			}
		})
	}

	harmony := AppInfoHarmony9271
	if got := BundledAppInfo["Harmony/9.2.71"]; !reflect.DeepEqual(got, harmony) {
		t.Fatal("Harmony registry entry mismatch")
	}
	if harmony.OS != "Harmony" || harmony.VendorOS != "HarmonyOS" || harmony.QUA != "" || harmony.CurrentVersion != "9.2.71" || harmony.PTVersion != "9.2.71" || harmony.PackageName != "com.tencent.mqq" || harmony.SubAppID != 537390531 || harmony.APKSignatureMD5 == nil || len(harmony.APKSignatureMD5) != 0 {
		t.Fatalf("Harmony profile mismatch: %#v", harmony)
	}
	if !reflect.DeepEqual(AppInfoAndroidPhone, AppInfoAndroidPhone9280) || !reflect.DeepEqual(AppInfoAndroidPad, AppInfoAndroidPad9280) || !reflect.DeepEqual(AppInfoHarmony, AppInfoHarmony9271) {
		t.Fatal("default profile aliases do not point to 9.2.80/9.2.71")
	}
}

func TestWLoginSigConstants(t *testing.T) {
	constants := []struct {
		name  string
		value int64
		bit   uint
	}{
		{"A5", WLoginA5, 1}, {"Reserved", WLoginReserved, 4}, {"STWeb", WLoginSTWeb, 5},
		{"A2", WLoginA2, 6}, {"ST", WLoginST, 7}, {"LSKey", WLoginLSKey, 9},
		{"SKey", WLoginSKey, 12}, {"Sig64", WLoginSig64, 13}, {"OpenKey", WLoginOpenKey, 14},
		{"Token", WLoginToken, 15}, {"VKey", WLoginVKey, 17}, {"D2", WLoginD2, 18},
		{"SID", WLoginSID, 19}, {"PSKey", WLoginPSKey, 20}, {"AQSig", WLoginAQSig, 21},
		{"LHSig", WLoginLHSig, 22}, {"PayToken", WLoginPayToken, 23}, {"PF", WLoginPF, 24},
		{"DA2", WLoginDA2, 25}, {"QRPush", WLoginQRPush, 26}, {"PT4Token", WLoginPT4Token, 27},
	}
	for _, constant := range constants {
		if constant.value != int64(1)<<constant.bit {
			t.Errorf("%s = %d, want 1 << %d", constant.name, constant.value, constant.bit)
		}
	}
}

func TestAppInfoJSONRoundTripAndDefaults(t *testing.T) {
	const want = `{"Os":"Android","VendorOs":"android","Qua":"V1_AND_SQ_9.2.80_13690_YYB_D","CurrentVersion":"9.2.80.90316290","PtVersion":"9.2.80","SsoVersion":22,"PackageName":"com.tencent.mobileqq","ApkSignatureMd5":[-90,-73,69,-65,36,-94,-62,119,82,119,22,-10,-13,110,-74,-115],"SdkInfo":{"SdkBuildTime":1757058014,"SdkVersion":"6.0.0.2589","MiscBitMap":150470524,"SubSigMap":66560,"MainSigMap":16724722},"AppId":16,"SubAppId":537348293,"AppClientVersion":0}`
	encoded, err := AppInfoAndroidPhone9280.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	if encoded != want {
		t.Fatalf("JSON mismatch\n got: %s\nwant: %s", encoded, want)
	}
	standard, err := json.Marshal(AppInfoAndroidPhone9280)
	if err != nil || string(standard) != want {
		t.Fatalf("json.Marshal = %s, %v", standard, err)
	}
	decoded, err := AppInfoFromJSON(want)
	if err != nil || !reflect.DeepEqual(decoded, AppInfoAndroidPhone9280) {
		t.Fatalf("round trip = %#v, %v", decoded, err)
	}

	withUnknown := strings.Replace(want, `{"Os":`, `{"Future":true,"os":"ignored","Os":`, 1)
	withUnknown = strings.Replace(withUnknown, `"SdkInfo":{`, `"SdkInfo":{"NestedFuture":1,`, 1)
	if _, err := AppInfoFromJSON(withUnknown); err != nil {
		t.Fatalf("unknown keys were not ignored: %v", err)
	}
	withKernel := strings.Replace(want, `"VendorOs":`, `"Kernel":"Linux","VendorOs":`, 1)
	decoded, err = AppInfoFromJSON(withKernel)
	if err != nil || decoded.Kernel != "Linux" {
		t.Fatalf("explicit Kernel = %q, %v", decoded.Kernel, err)
	}
	encoded, err = decoded.ToJSON()
	if err != nil || !strings.Contains(encoded, `"Os":"Android","Kernel":"Linux","VendorOs"`) {
		t.Fatalf("non-default Kernel was not encoded in order: %s, %v", encoded, err)
	}
}

func TestAppInfoJSONRequiresExactFields(t *testing.T) {
	encoded, err := AppInfoAndroidPhone9280.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(encoded), &fields); err != nil {
		t.Fatal(err)
	}
	for name := range fields {
		t.Run("missing "+name, func(t *testing.T) {
			copyFields := copyRawFields(fields)
			delete(copyFields, name)
			input, _ := json.Marshal(copyFields)
			if _, err := AppInfoFromJSON(string(input)); err == nil {
				t.Fatalf("expected missing field %q to fail", name)
			}
		})
	}
	for _, name := range []string{"Os", "VendorOs", "Qua", "ApkSignatureMd5", "SdkInfo", "AppId"} {
		nullFields := copyRawFields(fields)
		nullFields[name] = json.RawMessage("null")
		input, _ := json.Marshal(nullFields)
		if _, err := AppInfoFromJSON(string(input)); err == nil {
			t.Errorf("expected null %s to fail", name)
		}
	}
	if _, err := AppInfoFromJSON(strings.Replace(encoded, `"Os":`, `"os":`, 1)); err == nil {
		t.Fatal("lower-case os satisfied Os")
	}
	if _, err := AppInfoFromJSON(strings.Replace(encoded, `"AppId":16`, `"AppId":2147483648`, 1)); err == nil {
		t.Fatal("Int overflow was accepted")
	}
	for _, invalid := range []string{`[128]`, `[-129]`, `[1.5]`, `"AH+A/w=="`, `null`, `{}`} {
		invalidFields := copyRawFields(fields)
		invalidFields["ApkSignatureMd5"] = json.RawMessage(invalid)
		input, _ := json.Marshal(invalidFields)
		if _, err := AppInfoFromJSON(string(input)); err == nil {
			t.Errorf("invalid byte array %s was accepted", invalid)
		}
	}

	var sdkFields map[string]json.RawMessage
	if err := json.Unmarshal(fields["SdkInfo"], &sdkFields); err != nil {
		t.Fatal(err)
	}
	for name := range sdkFields {
		invalidSDK := copyRawFields(sdkFields)
		delete(invalidSDK, name)
		rawSDK, _ := json.Marshal(invalidSDK)
		invalidFields := copyRawFields(fields)
		invalidFields["SdkInfo"] = rawSDK
		input, _ := json.Marshal(invalidFields)
		if _, err := AppInfoFromJSON(string(input)); err == nil {
			t.Errorf("expected missing SDK field %q to fail", name)
		}
	}
}

func TestBundledLegacyAppInfo(t *testing.T) {
	tests := map[string]LegacyAppInfo{
		"9.1.60": {FullVersion: "9.1.60.24370", FEKitVersion: "8.400.807", WTLoginSDKVersion: "6.0.0.2568"},
		"9.1.70": {FullVersion: "9.1.70.25645", FEKitVersion: "8.401.830", WTLoginSDKVersion: "6.0.0.2574"},
		"9.2.0":  {FullVersion: "9.2.0.28325", FEKitVersion: "8.405.873", WTLoginSDKVersion: "6.0.0.2584"},
		"9.2.20": {FullVersion: "9.2.20.30025", FEKitVersion: "8.409.903", WTLoginSDKVersion: "6.0.0.2589"},
		"9.2.80": {FullVersion: "9.2.80.35125", FEKitVersion: "8.509.1016", WTLoginSDKVersion: "6.0.0.2591"},
	}
	if !reflect.DeepEqual(BundledLegacyAppInfo, tests) {
		t.Fatalf("legacy registry = %#v", BundledLegacyAppInfo)
	}
	if LegacyAppInfoCurrent != LegacyAppInfo9280 {
		t.Fatal("legacy current alias is not 9.2.80")
	}
}

func copyRawFields(fields map[string]json.RawMessage) map[string]json.RawMessage {
	clone := make(map[string]json.RawMessage, len(fields))
	for name, value := range fields {
		clone[name] = value
	}
	return clone
}
