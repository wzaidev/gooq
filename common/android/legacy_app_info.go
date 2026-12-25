package android

// LegacyAppInfo contains the additional version strings required by the legacy
// Android sign API.
type LegacyAppInfo struct {
	FullVersion       string
	FEKitVersion      string
	WTLoginSDKVersion string
}

// Bundled legacy Android versions.
var (
	LegacyAppInfo9160 = LegacyAppInfo{
		FullVersion:       "9.1.60.24370",
		FEKitVersion:      "8.400.807",
		WTLoginSDKVersion: "6.0.0.2568",
	}
	LegacyAppInfo9170 = LegacyAppInfo{
		FullVersion:       "9.1.70.25645",
		FEKitVersion:      "8.401.830",
		WTLoginSDKVersion: "6.0.0.2574",
	}
	LegacyAppInfo920 = LegacyAppInfo{
		FullVersion:       "9.2.0.28325",
		FEKitVersion:      "8.405.873",
		WTLoginSDKVersion: "6.0.0.2584",
	}
	LegacyAppInfo9220 = LegacyAppInfo{
		FullVersion:       "9.2.20.30025",
		FEKitVersion:      "8.409.903",
		WTLoginSDKVersion: "6.0.0.2589",
	}
	LegacyAppInfo9280 = LegacyAppInfo{
		FullVersion:       "9.2.80.35125",
		FEKitVersion:      "8.509.1016",
		WTLoginSDKVersion: "6.0.0.2591",
	}
	LegacyAppInfoCurrent = LegacyAppInfo9280
)

// BundledLegacyAppInfo is Yogurt's legacy-version registry.
var BundledLegacyAppInfo = map[string]LegacyAppInfo{
	"9.1.60": LegacyAppInfo9160,
	"9.1.70": LegacyAppInfo9170,
	"9.2.0":  LegacyAppInfo920,
	"9.2.20": LegacyAppInfo9220,
	"9.2.80": LegacyAppInfo9280,
}
