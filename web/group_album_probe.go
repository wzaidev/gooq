package web

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const defaultGroupAlbumVideoCoverMaxBytes = int64(32 * 1024 * 1024)

// GroupAlbumVideoProbe is the metadata required by the album video protocol.
// Duration is expressed in seconds and Cover contains the encoded cover image.
type GroupAlbumVideoProbe struct {
	Duration float64
	Cover    []byte
}

// GroupAlbumVideoProber obtains duration and a client-generated cover from a
// staged local video. Implementations must not retain the path after returning.
type GroupAlbumVideoProber interface {
	Probe(ctx context.Context, videoPath string) (GroupAlbumVideoProbe, error)
}

// GroupAlbumVideoProbeFunc adapts a function to GroupAlbumVideoProber.
type GroupAlbumVideoProbeFunc func(context.Context, string) (GroupAlbumVideoProbe, error)

// Probe calls f(ctx, videoPath).
func (f GroupAlbumVideoProbeFunc) Probe(ctx context.Context, videoPath string) (GroupAlbumVideoProbe, error) {
	return f(ctx, videoPath)
}

// GroupAlbumCommandRunner executes ffprobe/ffmpeg and returns standard output.
// It is injectable so callers can control process execution and tests can check
// the exact arguments without requiring installed codecs.
type GroupAlbumCommandRunner interface {
	Run(ctx context.Context, executable string, args ...string) ([]byte, error)
}

// GroupAlbumExecRunner runs commands with os/exec.CommandContext.
type GroupAlbumExecRunner struct{}

// Run executes one command and captures stdout. On an exit error, stderr is
// retained in exec.ExitError.Stderr for the prober's diagnostic wrapping.
func (GroupAlbumExecRunner) Run(ctx context.Context, executable string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, executable, args...).Output()
}

// GroupAlbumFFmpegProbe uses ffprobe for format duration and ffmpeg to extract
// the first video frame as an MJPEG cover. Empty executable paths default to
// "ffprobe" and "ffmpeg". A nil Runner uses GroupAlbumExecRunner. TempDir is an
// optional parent for the cover's short-lived directory; MaxCoverBytes defaults
// to 32 MiB and must not be negative.
type GroupAlbumFFmpegProbe struct {
	FFmpegPath    string
	FFprobePath   string
	Runner        GroupAlbumCommandRunner
	TempDir       string
	MaxCoverBytes int64
}

// Probe runs real ffprobe and ffmpeg command lines. A zero exit status alone is
// not treated as cover success: the output must be a non-empty bounded file.
// The temporary cover is read into the returned byte slice and always removed.
func (p GroupAlbumFFmpegProbe) Probe(ctx context.Context, videoPath string) (GroupAlbumVideoProbe, error) {
	if ctx == nil {
		return GroupAlbumVideoProbe{}, errors.New("web: nil context")
	}
	if p.MaxCoverBytes < 0 {
		return GroupAlbumVideoProbe{}, errors.New("web: group album cover limit must not be negative")
	}
	maxCoverBytes := p.MaxCoverBytes
	if maxCoverBytes == 0 {
		maxCoverBytes = defaultGroupAlbumVideoCoverMaxBytes
	}
	ffprobePath := p.FFprobePath
	if ffprobePath == "" {
		ffprobePath = "ffprobe"
	}
	ffmpegPath := p.FFmpegPath
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	runner := p.Runner
	if runner == nil {
		runner = GroupAlbumExecRunner{}
	}

	probeArgs := []string{
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		"-i", videoPath,
	}
	output, err := runner.Run(ctx, ffprobePath, probeArgs...)
	if err != nil {
		return GroupAlbumVideoProbe{}, groupAlbumCommandError("ffprobe duration probe", output, err)
	}
	durationText := strings.TrimSpace(string(output))
	duration, err := strconv.ParseFloat(durationText, 64)
	if err != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration < 0 {
		if err == nil {
			err = errors.New("duration must be finite and non-negative")
		}
		return GroupAlbumVideoProbe{}, fmt.Errorf("web: invalid ffprobe duration %q: %w", durationText, err)
	}

	parent := p.TempDir
	if parent == "" {
		parent = os.TempDir()
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return GroupAlbumVideoProbe{}, fmt.Errorf("web: create group album cover parent: %w", err)
	}
	dir, err := os.MkdirTemp(parent, "acidify-group-album-cover-")
	if err != nil {
		return GroupAlbumVideoProbe{}, fmt.Errorf("web: create group album cover directory: %w", err)
	}
	defer os.RemoveAll(dir)
	coverPath := filepath.Join(dir, "cover.jpg")
	coverArgs := []string{
		"-v", "error",
		"-y",
		"-i", videoPath,
		"-map", "0:v:0",
		"-frames:v", "1",
		"-c:v", "mjpeg",
		"-f", "image2",
		coverPath,
	}
	output, err = runner.Run(ctx, ffmpegPath, coverArgs...)
	if err != nil {
		return GroupAlbumVideoProbe{}, groupAlbumCommandError("ffmpeg cover extraction", output, err)
	}
	info, err := os.Stat(coverPath)
	if err != nil {
		if os.IsNotExist(err) {
			return GroupAlbumVideoProbe{}, errors.New("无法从视频提取封面")
		}
		return GroupAlbumVideoProbe{}, fmt.Errorf("web: stat extracted group album cover: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return GroupAlbumVideoProbe{}, errors.New("无法从视频提取封面")
	}
	if info.Size() > maxCoverBytes {
		return GroupAlbumVideoProbe{}, &groupAlbumSourceSizeError{resource: "album video cover", size: info.Size(), max: maxCoverBytes}
	}
	cover, err := readGroupAlbumStagedFile(coverPath, info.Size(), maxCoverBytes, "album video cover")
	if err != nil {
		return GroupAlbumVideoProbe{}, err
	}
	if len(cover) == 0 {
		return GroupAlbumVideoProbe{}, errors.New("无法从视频提取封面")
	}
	return GroupAlbumVideoProbe{Duration: duration, Cover: cover}, nil
}

func groupAlbumCommandError(operation string, output []byte, err error) error {
	detail := strings.TrimSpace(string(output))
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
		stderr := strings.TrimSpace(string(exitErr.Stderr))
		if detail == "" {
			detail = stderr
		} else if stderr != "" {
			detail += "; " + stderr
		}
	}
	if detail != "" {
		return fmt.Errorf("web: %s: %w: %s", operation, err, detail)
	}
	return fmt.Errorf("web: %s: %w", operation, err)
}
