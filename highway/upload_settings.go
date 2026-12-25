package highway

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// UploadTimeouts is one file's response-idle and whole-file budget snapshot.
type UploadTimeouts struct {
	Idle  time.Duration
	Total time.Duration
}

var uploadPositiveDecimal = regexp.MustCompile(`^[1-9][0-9]*$`)

func HighwayUploadTimeoutsFromEnv(env map[string]string) (UploadTimeouts, error) {
	idle, err := strictUploadMilliseconds(env, "SNOWLUMA_HIGHWAY_UPLOAD_IDLE_TIMEOUT_MS", int64(DefaultResponseTimeout/time.Millisecond))
	if err != nil {
		return UploadTimeouts{}, err
	}
	total, err := strictUploadMilliseconds(env, "SNOWLUMA_HIGHWAY_UPLOAD_TIMEOUT_MS", int64(DefaultUploadTimeout/time.Millisecond))
	if err != nil {
		return UploadTimeouts{}, err
	}
	return UploadTimeouts{Idle: time.Duration(idle) * time.Millisecond, Total: time.Duration(total) * time.Millisecond}, nil
}

func ProcessHighwayUploadTimeouts() (UploadTimeouts, error) {
	env := make(map[string]string, 2)
	for _, name := range []string{"SNOWLUMA_HIGHWAY_UPLOAD_IDLE_TIMEOUT_MS", "SNOWLUMA_HIGHWAY_UPLOAD_TIMEOUT_MS"} {
		if value, present := os.LookupEnv(name); present {
			env[name] = value
		}
	}
	return HighwayUploadTimeoutsFromEnv(env)
}

func strictUploadMilliseconds(env map[string]string, name string, defaultValue int64) (int64, error) {
	raw, present := env[name]
	if !present {
		return defaultValue, nil
	}
	value := strings.TrimSpace(raw)
	if !uploadPositiveDecimal.MatchString(value) {
		return 0, fmt.Errorf("%s must be an integer from 1 to 2147483647 milliseconds", name)
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed < 1 || parsed > 2147483647 {
		return 0, fmt.Errorf("%s must be an integer from 1 to 2147483647 milliseconds", name)
	}
	return parsed, nil
}
