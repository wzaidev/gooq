package snowluma

import (
	"fmt"
	"sync/atomic"

	"github.com/wzaidev/gooq/highway"
)

// HighwayUploadTimeouts aliases the production uploader's per-file snapshot so
// media callers and the transport cannot drift to different parsing rules.
type HighwayUploadTimeouts = highway.UploadTimeouts

func HighwayUploadTimeoutsFromEnv(env map[string]string) (HighwayUploadTimeouts, error) {
	return highway.HighwayUploadTimeoutsFromEnv(env)
}

func ProcessHighwayUploadTimeouts() (HighwayUploadTimeouts, error) {
	return highway.ProcessHighwayUploadTimeouts()
}

var videoUploadConcurrency atomic.Int32

func init() { videoUploadConcurrency.Store(1) }

func ValidateUploadConcurrency(value int) (int, error) {
	if value < 1 || value > 4 {
		return 0, fmt.Errorf("videoUploadConcurrency must be an integer from 1 to 4")
	}
	return value, nil
}

func SetVideoUploadConcurrency(value int) error {
	validated, err := ValidateUploadConcurrency(value)
	if err != nil {
		return err
	}
	videoUploadConcurrency.Store(int32(validated))
	return nil
}

func GetVideoUploadConcurrency() int { return int(videoUploadConcurrency.Load()) }
