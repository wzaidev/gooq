package snowluma

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type recordingFFmpegCommandCall struct {
	executable  string
	args        []string
	hasDeadline bool
}

type recordingFFmpegCommandRunner struct {
	calls []recordingFFmpegCommandCall
	run   func(context.Context, string, ...string) ([]byte, error)
}

func (r *recordingFFmpegCommandRunner) Run(ctx context.Context, executable string, args ...string) ([]byte, error) {
	_, hasDeadline := ctx.Deadline()
	r.calls = append(r.calls, recordingFFmpegCommandCall{
		executable: executable, args: append([]string(nil), args...), hasDeadline: hasDeadline,
	})
	if r.run != nil {
		return r.run(ctx, executable, args...)
	}
	return nil, nil
}

func TestExecFFmpegAddonRecordsDurationArgumentsAndDeadline(t *testing.T) {
	runner := &recordingFFmpegCommandRunner{run: func(context.Context, string, ...string) ([]byte, error) {
		return []byte("6.077\n"), nil
	}}
	input := filepath.Join(t.TempDir(), "voice input.silk")
	duration, err := (ExecFFmpegAddon{
		FFprobePath: "custom ffprobe", FFmpegPath: "custom ffmpeg", Runner: runner,
	}).GetDuration(context.Background(), input)
	if err != nil || duration != 6.077 {
		t.Fatalf("duration = %v, %v", duration, err)
	}
	wantArgs := []string{
		"-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", "-i", input,
	}
	if len(runner.calls) != 1 || runner.calls[0].executable != "custom ffprobe" ||
		!reflect.DeepEqual(runner.calls[0].args, wantArgs) || !runner.calls[0].hasDeadline {
		t.Fatalf("ffprobe call = %+v, want executable and args %q with deadline", runner.calls, wantArgs)
	}
}

func TestExecFFmpegAddonRejectsInvalidMeasuredDurations(t *testing.T) {
	for _, output := range []string{"", "N/A", "NaN", "+Inf", "-1", "not-a-number"} {
		t.Run(fmt.Sprintf("duration_%q", output), func(t *testing.T) {
			runner := &recordingFFmpegCommandRunner{run: func(context.Context, string, ...string) ([]byte, error) {
				return []byte(output), nil
			}}
			_, err := (ExecFFmpegAddon{Runner: runner}).GetDuration(context.Background(), "input.silk")
			if err == nil || !strings.Contains(err.Error(), "invalid ffprobe duration") {
				t.Fatalf("duration output %q error = %v", output, err)
			}
		})
	}
}

func TestExecFFmpegAddonRecordsConversionArguments(t *testing.T) {
	root := t.TempDir()
	input := filepath.Join(root, "input audio.wav")
	runner := &recordingFFmpegCommandRunner{}
	runner.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		output := args[len(args)-1]
		if slicesContain(args, "ntsilk") {
			return nil, os.WriteFile(output, []byte("\x02#!SILK_V3encoded"), 0o600)
		}
		return nil, os.WriteFile(output, []byte("actual runner output"), 0o600)
	}
	addon := ExecFFmpegAddon{FFmpegPath: "custom ffmpeg", Runner: runner}
	silkOutput := filepath.Join(root, "voice output")
	if err := addon.ConvertToNTSilkTCT(context.Background(), input, silkOutput); err != nil {
		t.Fatal(err)
	}
	wantSilkArgs := []string{
		"-v", "error", "-xerror", "-y", "-i", input, "-map", "0:a:0", "-vn",
		"-ac", "1", "-ar", "24000", "-c:a", "ntsilk", "-f", "silk", silkOutput,
	}
	if len(runner.calls) != 1 || runner.calls[0].executable != "custom ffmpeg" ||
		!reflect.DeepEqual(runner.calls[0].args, wantSilkArgs) || !runner.calls[0].hasDeadline {
		t.Fatalf("SILK call = %+v, want %q", runner.calls, wantSilkArgs)
	}

	wavOutput := filepath.Join(root, "voice output.wav")
	if err := addon.DecodeAudioToFmt(context.Background(), silkOutput, wavOutput, "wav"); err != nil {
		t.Fatal(err)
	}
	wantWAVArgs := []string{
		"-v", "error", "-xerror", "-y", "-i", silkOutput, "-map", "0:a:0", "-vn", "-f", "wav", wavOutput,
	}
	if len(runner.calls) != 2 || !reflect.DeepEqual(runner.calls[1].args, wantWAVArgs) {
		t.Fatalf("WAV call = %+v, want %q", runner.calls[1], wantWAVArgs)
	}

	for _, test := range []struct {
		format string
		muxer  string
		codec  string
	}{{"wma", "asf", ""}, {"m4a", "ipod", ""}, {"spx", "ogg", "libspeex"}} {
		output := filepath.Join(root, "output."+test.format)
		before := len(runner.calls)
		if err := addon.DecodeAudioToFmt(context.Background(), input, output, test.format); err != nil {
			t.Fatal(err)
		}
		call := runner.calls[before]
		wantTail := []string{"-f", test.muxer, output}
		if test.codec != "" {
			wantTail = []string{"-c:a", test.codec, "-f", test.muxer, output}
		}
		if !reflect.DeepEqual(call.args[len(call.args)-len(wantTail):], wantTail) {
			t.Errorf("%s arguments = %q, want tail %q", test.format, call.args, wantTail)
		}
	}
}

func TestExecFFmpegAddonPropagatesMissingCodecAndFalseSuccess(t *testing.T) {
	processFailure := errors.New("exit status 1")
	runner := &recordingFFmpegCommandRunner{run: func(context.Context, string, ...string) ([]byte, error) {
		return []byte("Unknown encoder 'ntsilk'"), processFailure
	}}
	_, err := (ExecFFmpegAddon{Runner: runner}).GetDuration(context.Background(), "input.silk")
	if !errors.Is(err, processFailure) || !strings.Contains(err.Error(), "Unknown encoder") {
		t.Fatalf("process failure = %v", err)
	}
	if err := (ExecFFmpegAddon{Runner: runner}).ConvertToNTSilkTCT(context.Background(), "input.wav", filepath.Join(t.TempDir(), "out")); !errors.Is(err, processFailure) || !strings.Contains(err.Error(), "Unknown encoder") {
		t.Fatalf("missing NT SILK codec failure = %v", err)
	}

	for _, operation := range []string{"silk", "wav"} {
		t.Run(operation+" missing output", func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "missing-output")
			addon := ExecFFmpegAddon{Runner: &recordingFFmpegCommandRunner{}}
			var err error
			if operation == "silk" {
				err = addon.ConvertToNTSilkTCT(context.Background(), "input.wav", output)
			} else {
				err = addon.DecodeAudioToFmt(context.Background(), "input.silk", output, "wav")
			}
			if err == nil || !strings.Contains(err.Error(), "no output file") {
				t.Fatalf("zero-exit/no-output was accepted: %v", err)
			}
		})
	}

	t.Run("non SILK success output", func(t *testing.T) {
		runner := &recordingFFmpegCommandRunner{run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			return nil, os.WriteFile(args[len(args)-1], []byte("not silk"), 0o600)
		}}
		err := (ExecFFmpegAddon{Runner: runner}).ConvertToNTSilkTCT(context.Background(), "input.wav", filepath.Join(t.TempDir(), "out"))
		if err == nil || !strings.Contains(err.Error(), "non-SILK output") {
			t.Fatalf("non-SILK output error = %v", err)
		}
	})
}

func TestExecFFmpegAddonCommandTimeout(t *testing.T) {
	runner := &recordingFFmpegCommandRunner{run: func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	_, err := (ExecFFmpegAddon{Runner: runner, Timeout: 5 * time.Millisecond}).GetDuration(context.Background(), "input.silk")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error = %v, want context deadline", err)
	}
	if len(runner.calls) != 1 || !runner.calls[0].hasDeadline {
		t.Fatalf("command did not receive a timeout: %+v", runner.calls)
	}
}

// TestFFmpegExecHelperProcess is re-executed by the real os/exec runner test.
// It is not a codec fake: it verifies operating-system exit/stderr propagation.
func TestFFmpegExecHelperProcess(t *testing.T) {
	for _, arg := range os.Args {
		if arg == "--ffmpeg-exec-helper-fail" {
			_, _ = fmt.Fprint(os.Stderr, "helper codec unavailable")
			os.Exit(23)
		}
	}
}

func TestExecFFmpegCommandRunnerUsesRealProcessAndCapturesFailure(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	_, err = (ExecFFmpegCommandRunner{}).Run(
		context.Background(), executable, "-test.run=^TestFFmpegExecHelperProcess$", "--", "--ffmpeg-exec-helper-fail",
	)
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 23 || !strings.Contains(string(exitErr.Stderr), "helper codec unavailable") {
		t.Fatalf("real process error = %#v, stderr %q", err, exitErrStderr(exitErr))
	}
}

func exitErrStderr(err *exec.ExitError) string {
	if err == nil {
		return ""
	}
	return string(err.Stderr)
}

func slicesContain(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
