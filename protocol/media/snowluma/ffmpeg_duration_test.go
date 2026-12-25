package snowluma

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func ffmpegProgressPath(args []string) string {
	for index, arg := range args {
		if arg == "-progress" && index+1 < len(args) {
			return args[index+1]
		}
	}
	return ""
}

func TestExecFFmpegAddonDecodedDurationFallback(t *testing.T) {
	for _, test := range []struct {
		name       string
		probeOut   string
		probeError error
	}{
		{name: "N/A", probeOut: "N/A\n"},
		{name: "ffprobe lacks SILK demuxer", probeError: errors.New("unknown input format")},
	} {
		t.Run(test.name, func(t *testing.T) {
			progressPath := ""
			runner := &recordingFFmpegCommandRunner{}
			runner.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if slicesContain(args, "-show_entries") {
					return []byte(test.probeOut), test.probeError
				}
				if !slicesContain(args, "-xerror") {
					t.Error("decoded duration must turn decoder errors into process failures")
				}
				progressPath = ffmpegProgressPath(args)
				if progressPath == "" {
					t.Fatal("ffmpeg decoded-duration call has no progress file")
				}
				return nil, os.WriteFile(progressPath, []byte("out_time_us=1260000\nprogress=end\n"), 0o600)
			}
			duration, err := (ExecFFmpegAddon{Runner: runner}).GetDuration(context.Background(), "input.ntsilk")
			if err != nil || duration != 1.26 {
				t.Fatalf("decoded duration = %v, %v; want 1.26", duration, err)
			}
			if len(runner.calls) != 2 {
				t.Fatalf("duration calls = %d, want ffprobe plus ffmpeg", len(runner.calls))
			}
			if _, err := os.Stat(progressPath); !os.IsNotExist(err) {
				t.Fatalf("ffmpeg progress file remains: %v", err)
			}
		})
	}
}

func TestExecFFmpegAddonDecodedDurationFailureAndCleanup(t *testing.T) {
	probeFailure := errors.New("ffprobe has no NT SILK support")
	decodeFailure := errors.New("truncated SILK packet")
	progressPath := ""
	runner := &recordingFFmpegCommandRunner{}
	runner.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if slicesContain(args, "-show_entries") {
			return nil, probeFailure
		}
		progressPath = ffmpegProgressPath(args)
		if err := os.WriteFile(progressPath, []byte("out_time_us=1000000\n"), 0o600); err != nil {
			return nil, err
		}
		return []byte("Invalid argument"), decodeFailure
	}
	_, err := (ExecFFmpegAddon{Runner: runner}).GetDuration(context.Background(), "truncated.ntsilk")
	if !errors.Is(err, probeFailure) || !errors.Is(err, decodeFailure) || !strings.Contains(err.Error(), "Invalid argument") {
		t.Fatalf("combined duration error = %v", err)
	}
	if _, err := os.Stat(progressPath); !os.IsNotExist(err) {
		t.Fatalf("failed ffmpeg progress file remains: %v", err)
	}
}

func TestExecFFmpegAddonDecodedDurationCancellationAndCleanup(t *testing.T) {
	progressPath := ""
	runner := &recordingFFmpegCommandRunner{}
	runner.run = func(ctx context.Context, _ string, args ...string) ([]byte, error) {
		if slicesContain(args, "-show_entries") {
			return []byte("N/A\n"), nil
		}
		progressPath = ffmpegProgressPath(args)
		if err := os.WriteFile(progressPath, []byte("out_time_us=1000000\n"), 0o600); err != nil {
			return nil, err
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	_, err := (ExecFFmpegAddon{Runner: runner, Timeout: 5 * time.Millisecond}).GetDuration(context.Background(), "input.ntsilk")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("decoded duration cancellation = %v", err)
	}
	if _, err := os.Stat(progressPath); !os.IsNotExist(err) {
		t.Fatalf("canceled ffmpeg progress file remains: %v", err)
	}
}
