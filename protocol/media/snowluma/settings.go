package snowluma

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultHTTPDownloadTimeout bounds one HTTP attempt, not the Referer retry.
	DefaultHTTPDownloadTimeout = 60 * time.Second
	// DefaultMaxBinaryDownloadBytes is SnowLuma's buffered-load default (1 GiB).
	DefaultMaxBinaryDownloadBytes int64 = 1024 * 1024 * 1024
	// MaxBinaryDownloadBytes is the accepted environment override ceiling (4 GiB).
	MaxBinaryDownloadBytes int64 = 4 * 1024 * 1024 * 1024
	maxTimerMilliseconds         = int64(2147483647)
)

var positiveDecimal = regexp.MustCompile(`^[1-9][0-9]*$`)

// DownloadSettings contains the two process-wide SnowLuma download knobs.
type DownloadSettings struct {
	Timeout  time.Duration
	MaxBytes int64
}

// DefaultDownloadSettings returns the settings used when the environment has no
// usable SNOWLUMA_HTTP_DOWNLOAD_TIMEOUT_MS or
// SNOWLUMA_MAX_BINARY_DOWNLOAD_BYTES value.
func DefaultDownloadSettings() DownloadSettings {
	return DownloadSettings{Timeout: DefaultHTTPDownloadTimeout, MaxBytes: DefaultMaxBinaryDownloadBytes}
}

// DownloadSettingsFromEnv parses SnowLuma's positive-decimal environment
// settings. Blank, zero, negative, fractional, overflowing and over-ceiling
// values deliberately fall back instead of disabling a limit.
func DownloadSettingsFromEnv(env map[string]string) DownloadSettings {
	settings := DefaultDownloadSettings()
	if value, ok := positiveEnv(env, "SNOWLUMA_HTTP_DOWNLOAD_TIMEOUT_MS", maxTimerMilliseconds); ok {
		settings.Timeout = time.Duration(value) * time.Millisecond
	}
	if value, ok := positiveEnv(env, "SNOWLUMA_MAX_BINARY_DOWNLOAD_BYTES", MaxBinaryDownloadBytes); ok {
		settings.MaxBytes = value
	}
	return settings
}

// ProcessDownloadSettings reads the real process environment.
func ProcessDownloadSettings() DownloadSettings {
	return DownloadSettingsFromEnv(map[string]string{
		"SNOWLUMA_HTTP_DOWNLOAD_TIMEOUT_MS":  os.Getenv("SNOWLUMA_HTTP_DOWNLOAD_TIMEOUT_MS"),
		"SNOWLUMA_MAX_BINARY_DOWNLOAD_BYTES": os.Getenv("SNOWLUMA_MAX_BINARY_DOWNLOAD_BYTES"),
	})
}

func positiveEnv(env map[string]string, name string, ceiling int64) (int64, bool) {
	raw := strings.TrimSpace(env[name])
	if !positiveDecimal.MatchString(raw) {
		return 0, false
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 1 || value > ceiling {
		return 0, false
	}
	return value, true
}
