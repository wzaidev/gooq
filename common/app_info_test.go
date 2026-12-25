package common

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestBundledAppInfoProfiles(t *testing.T) {
	linux39038 := AppInfo{
		OS: "Linux", Kernel: "Linux", VendorOS: "linux", CurrentVersion: "3.2.19-39038",
		MiscBitmap: 32764, PTVersion: "2.0.0", SSOVersion: 19, PackageName: "com.tencent.qq",
		WTLoginSDK: "nt.wtlogin.0.0.1", AppID: 1600001615, SubAppID: 537313942,
		AppClientVersion: 39038, MainSigMap: 169742560, SubSigMap: 0, NTLoginType: 1,
	}
	linux46494 := linux39038
	linux46494.CurrentVersion = "3.2.26-46494"
	linux46494.SubAppID = 537345891
	linux46494.AppClientVersion = 46494
	linux54395 := linux39038
	linux54395.CurrentVersion = "3.2.35-54395"
	linux54395.SubAppID = 537391511
	linux54395.AppClientVersion = 54395

	mac52194 := AppInfo{
		OS: "Mac", Kernel: "Darwin", VendorOS: "macos", CurrentVersion: "7.0.0-52194",
		MiscBitmap: 32764, PTVersion: "2.0.0", SSOVersion: 23, PackageName: "com.tencent.qq",
		WTLoginSDK: "nt.wtlogin.0.0.1", AppID: 1600001602, SubAppID: 537379435,
		AppClientVersion: 52194, MainSigMap: 169742560, SubSigMap: 0, NTLoginType: 5,
	}
	mac52892 := mac52194
	mac52892.CurrentVersion = "7.0.1-52892"
	mac52892.SubAppID = 537382843
	mac52892.AppClientVersion = 52892

	tests := []struct {
		name string
		got  AppInfo
		want AppInfo
	}{
		{name: "Linux_39038", got: AppInfoLinux39038, want: linux39038},
		{name: "Linux_46494", got: AppInfoLinux46494, want: linux46494},
		{name: "Linux_54395", got: AppInfoLinux54395, want: linux54395},
		{name: "Mac_52194", got: AppInfoMac52194, want: mac52194},
		{name: "Mac_52892", got: AppInfoMac52892, want: mac52892},
		{name: "Linux alias", got: AppInfoLinux, want: linux39038},
		{name: "Mac alias", got: AppInfoMac, want: mac52892},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if !reflect.DeepEqual(test.got, test.want) {
				t.Fatalf("profile mismatch\n got: %#v\nwant: %#v", test.got, test.want)
			}
		})
	}
}

func TestAppInfoJSONRoundTripAndUnknownKeys(t *testing.T) {
	const want = `{"Os":"Mac","Kernel":"Darwin","VendorOs":"macos","CurrentVersion":"7.0.1-52892","MiscBitmap":32764,"PtVersion":"2.0.0","SsoVersion":23,"PackageName":"com.tencent.qq","WtLoginSdk":"nt.wtlogin.0.0.1","AppId":1600001602,"SubAppId":537382843,"AppClientVersion":52892,"MainSigMap":169742560,"SubSigMap":0,"NTLoginType":5}`

	encoded, err := AppInfoMac52892.ToJSON()
	if err != nil {
		t.Fatalf("ToJSON: %v", err)
	}
	if encoded != want {
		t.Fatalf("JSON mismatch\n got: %s\nwant: %s", encoded, want)
	}
	standard, err := json.Marshal(AppInfoMac52892)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if string(standard) != want {
		t.Fatalf("standard JSON mismatch\n got: %s\nwant: %s", standard, want)
	}

	withUnknown := strings.Replace(want, `{"Os":`, `{"FutureField":{"nested":[true,null,1]},"os":"ignored","Os":`, 1)
	decoded, err := AppInfoFromJSON(withUnknown)
	if err != nil {
		t.Fatalf("AppInfoFromJSON with unknown keys: %v", err)
	}
	if !reflect.DeepEqual(decoded, AppInfoMac52892) {
		t.Fatalf("round trip mismatch\n got: %#v\nwant: %#v", decoded, AppInfoMac52892)
	}
}

func TestAppInfoJSONRequiresExactNonNullFields(t *testing.T) {
	encoded, err := AppInfoLinux39038.ToJSON()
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
			input, err := json.Marshal(copyFields)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := AppInfoFromJSON(string(input)); err == nil {
				t.Fatalf("expected missing field %q to fail", name)
			}
		})
	}

	wrongCase := strings.Replace(encoded, `"Os":`, `"os":`, 1)
	if _, err := AppInfoFromJSON(wrongCase); err == nil {
		t.Fatal("expected a lower-case os key not to satisfy the required Os field")
	}
	nullField := strings.Replace(encoded, `"Kernel":"Linux"`, `"Kernel":null`, 1)
	if _, err := AppInfoFromJSON(nullField); err == nil {
		t.Fatal("expected null Kernel to fail")
	}
	overflow := strings.Replace(encoded, `"AppId":1600001615`, `"AppId":2147483648`, 1)
	if _, err := AppInfoFromJSON(overflow); err == nil {
		t.Fatal("expected an Int overflow to fail")
	}
}

func TestLinux54395MatchesSourceVerificationJSON(t *testing.T) {
	// Copied from NeoLuna/docs/verification/appinfo-linux-54395.json. Keeping the
	// complete source document here makes every field part of the regression.
	const source = `{"Os":"Linux","Kernel":"Linux","VendorOs":"linux","CurrentVersion":"3.2.35-54395","MiscBitmap":32764,"PtVersion":"2.0.0","SsoVersion":19,"PackageName":"com.tencent.qq","WtLoginSdk":"nt.wtlogin.0.0.1","AppId":1600001615,"SubAppId":537391511,"AppClientVersion":54395,"MainSigMap":169742560,"SubSigMap":0,"NTLoginType":1}`
	decoded, err := AppInfoFromJSON(source)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, AppInfoLinux54395) {
		t.Fatalf("54395 profile differs from source\n got: %#v\nwant: %#v", AppInfoLinux54395, decoded)
	}
}

func TestValidateAppInfoBinding(t *testing.T) {
	bound := AppInfoLinux39038
	if err := ValidateAppInfoBinding(nil, AppInfoLinux54395); err != nil {
		t.Fatalf("unbound legacy session: %v", err)
	}
	if err := ValidateAppInfoBinding(&bound, AppInfoLinux54395); !errors.Is(err, ErrAppInfoProfileMismatch) {
		t.Fatalf("profile mismatch = %v", err)
	}
	bound = AppInfoLinux54395
	if err := ValidateAppInfoBinding(&bound, AppInfoLinux54395); err != nil {
		t.Fatalf("matching profile: %v", err)
	}
}

func copyRawFields(fields map[string]json.RawMessage) map[string]json.RawMessage {
	clone := make(map[string]json.RawMessage, len(fields))
	for name, value := range fields {
		clone[name] = value
	}
	return clone
}
