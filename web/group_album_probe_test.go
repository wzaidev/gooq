package web

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type groupAlbumCommandCall struct {
	executable string
	args       []string
}

type recordingGroupAlbumCommandRunner struct {
	calls        []groupAlbumCommandCall
	duration     string
	cover        []byte
	writeCover   bool
	ffprobeErr   error
	ffmpegErr    error
	ffmpegOutput []byte
}

func (r *recordingGroupAlbumCommandRunner) Run(_ context.Context, executable string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, groupAlbumCommandCall{executable: executable, args: append([]string(nil), args...)})
	if len(r.calls) == 1 {
		return []byte(r.duration), r.ffprobeErr
	}
	if r.writeCover {
		if len(args) == 0 {
			return nil, errors.New("ffmpeg command has no cover output argument")
		}
		if err := os.WriteFile(args[len(args)-1], r.cover, 0o600); err != nil {
			return nil, err
		}
	}
	return r.ffmpegOutput, r.ffmpegErr
}

func TestGroupAlbumFFmpegProbeArgumentsAndCleanup(t *testing.T) {
	root := t.TempDir()
	videoPath := filepath.Join(root, "video input.mp4")
	if err := os.WriteFile(videoPath, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	cover := []byte{0xff, 0xd8, 0xff, 0xd9}
	runner := &recordingGroupAlbumCommandRunner{duration: "6.077\n", cover: cover, writeCover: true}
	probeRoot := filepath.Join(root, "probe temporaries")
	probe, err := (GroupAlbumFFmpegProbe{
		FFprobePath:   "custom ffprobe",
		FFmpegPath:    "custom ffmpeg",
		Runner:        runner,
		TempDir:       probeRoot,
		MaxCoverBytes: 1024,
	}).Probe(context.Background(), videoPath)
	if err != nil {
		t.Fatal(err)
	}
	if probe.Duration != 6.077 || !reflect.DeepEqual(probe.Cover, cover) {
		t.Fatalf("probe = %+v, want duration 6.077 and cover %x", probe, cover)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("command count = %d, want 2", len(runner.calls))
	}
	wantProbeArgs := []string{
		"-v", "error", "-select_streams", "v:0", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", "-i", videoPath,
	}
	if runner.calls[0].executable != "custom ffprobe" || !reflect.DeepEqual(runner.calls[0].args, wantProbeArgs) {
		t.Fatalf("ffprobe call = %+v, want executable %q args %q", runner.calls[0], "custom ffprobe", wantProbeArgs)
	}
	coverCall := runner.calls[1]
	coverPath := coverCall.args[len(coverCall.args)-1]
	wantCoverArgs := []string{
		"-v", "error", "-y", "-i", videoPath, "-map", "0:v:0", "-frames:v", "1",
		"-c:v", "mjpeg", "-f", "image2", coverPath,
	}
	if coverCall.executable != "custom ffmpeg" || !reflect.DeepEqual(coverCall.args, wantCoverArgs) {
		t.Fatalf("ffmpeg call = %+v, want executable %q args %q", coverCall, "custom ffmpeg", wantCoverArgs)
	}
	if _, err := os.Stat(coverPath); !os.IsNotExist(err) {
		t.Fatalf("temporary cover still exists or stat failed unexpectedly: %v", err)
	}
	assertGroupAlbumDirEmpty(t, probeRoot)
	if _, err := os.Stat(videoPath); err != nil {
		t.Fatalf("probe removed caller's video: %v", err)
	}
}

func TestGroupAlbumFFmpegProbeRejectsFalseCoverSuccess(t *testing.T) {
	tests := []struct {
		name         string
		runner       *recordingGroupAlbumCommandRunner
		maxCoverSize int64
		wantError    string
	}{
		{
			name:      "missing output after zero exit",
			runner:    &recordingGroupAlbumCommandRunner{duration: "1", writeCover: false},
			wantError: "无法从视频提取封面",
		},
		{
			name:      "empty output",
			runner:    &recordingGroupAlbumCommandRunner{duration: "1", writeCover: true},
			wantError: "无法从视频提取封面",
		},
		{
			name: "partial output and command failure",
			runner: &recordingGroupAlbumCommandRunner{
				duration: "1", cover: []byte("partial"), writeCover: true,
				ffmpegErr: errors.New("exit status 1"), ffmpegOutput: []byte("codec failed"),
			},
			wantError: "codec failed",
		},
		{
			name:         "oversized output",
			runner:       &recordingGroupAlbumCommandRunner{duration: "1", cover: []byte("12345"), writeCover: true},
			maxCoverSize: 4,
			wantError:    "too large",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			_, err := (GroupAlbumFFmpegProbe{
				FFprobePath: "ffprobe", FFmpegPath: "ffmpeg", Runner: test.runner,
				TempDir: root, MaxCoverBytes: test.maxCoverSize,
			}).Probe(context.Background(), "input.mp4")
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("error = %v, want substring %q", err, test.wantError)
			}
			assertGroupAlbumDirEmpty(t, root)
		})
	}
}

func TestGroupAlbumFFmpegProbeRejectsInvalidDurationBeforeCover(t *testing.T) {
	root := t.TempDir()
	runner := &recordingGroupAlbumCommandRunner{duration: "N/A", cover: []byte("cover"), writeCover: true}
	_, err := (GroupAlbumFFmpegProbe{Runner: runner, TempDir: root}).Probe(context.Background(), "input.mp4")
	if err == nil || !strings.Contains(err.Error(), "invalid ffprobe duration") {
		t.Fatalf("error = %v", err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("commands = %d, ffmpeg should not run after an invalid duration", len(runner.calls))
	}
	assertGroupAlbumDirEmpty(t, root)
}

func assertGroupAlbumDirEmpty(t *testing.T, path string) {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatalf("read temporary parent %s: %v", path, err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("temporary parent %s was not cleaned: %v", path, names)
	}
}
