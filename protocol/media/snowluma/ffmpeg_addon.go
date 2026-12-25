package snowluma

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultMaxAudioOutputBytes bounds decompressed audio before it is read for
	// base64 encoding. A zero AudioConvertOptions.MaxOutputBytes selects it.
	DefaultMaxAudioOutputBytes int64 = 256 * 1024 * 1024
	// DefaultFFmpegCommandTimeout applies independently to each ffprobe/ffmpeg
	// process. Callers can impose a shorter deadline through the context.
	DefaultFFmpegCommandTimeout = 2 * time.Minute
	defaultNTSilkCodec          = "ntsilk"
	defaultNTSilkMuxer          = "silk"
)

var (
	audioOutFormatList = [...]string{"mp3", "amr", "wma", "m4a", "spx", "ogg", "wav", "flac"}
	// AudioOutFormats is the case-sensitive out_format allowlist. Validation uses
	// a private copy so accidental mutation of this diagnostic slice cannot add
	// an unsupported format.
	AudioOutFormats = append([]string(nil), audioOutFormatList[:]...)
	silkV3Signature = []byte("#!SILK_V3")
)

// SilkAddon is the native-codec boundary needed by EncodeSilk. GetDuration
// must measure the supplied file; implementations must not infer a duration
// from compressed size or return a placeholder when probing fails.
type SilkAddon interface {
	GetDuration(context.Context, string) (float64, error)
	ConvertToNTSilkTCT(context.Context, string, string) error
}

// AudioConvertAddon is the file-based audio decoding boundary used by
// ConvertAudioBytes. An implementation returns nil only after a real conversion
// has completed; codec and process errors must remain observable.
type AudioConvertAddon interface {
	DecodeAudioToFmt(context.Context, string, string, string) error
}

// FFmpegAddon combines the production audio operations. The narrower interfaces
// above let tests and embedders inject only the operation they actually use.
type FFmpegAddon interface {
	SilkAddon
	AudioConvertAddon
}

// FFmpegCommandRunner executes one ffprobe/ffmpeg command and returns stdout.
// It is injectable so command arguments, timeouts and failures can be tested
// without claiming that a host has any particular codec installed.
type FFmpegCommandRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

// ExecFFmpegCommandRunner runs real operating-system processes. Output uses
// exec.Cmd.Output, which also retains stderr on exec.ExitError for diagnostics.
type ExecFFmpegCommandRunner struct{}

func (ExecFFmpegCommandRunner) Run(ctx context.Context, executable string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, executable, args...).Output()
}

// ExecFFmpegAddon is the production os/exec adapter. Empty executable paths
// mean "ffmpeg" and "ffprobe". NT SILK encoding deliberately requires an
// ffmpeg build with the ntsilk encoder and silk muxer; an ordinary ffmpeg build
// may decode/encode other formats but will return an observable missing-codec
// error for ConvertToNTSilkTCT. There is no fallback encoder.
//
// NTSilkCodec and NTSilkMuxer default to "ntsilk" and "silk" and are exposed
// for compatible custom builds that use different registered names. Timeout
// zero selects DefaultFFmpegCommandTimeout; negative timeouts are invalid.
type ExecFFmpegAddon struct {
	FFmpegPath  string
	FFprobePath string
	Runner      FFmpegCommandRunner
	Timeout     time.Duration
	NTSilkCodec string
	NTSilkMuxer string
}

// GetDuration probes the real container duration. Raw NT SILK commonly has no
// container duration (and an ordinary ffprobe may not recognize it), so an
// ffprobe failure or N/A falls back to a full ffmpeg decode with strict error
// handling. The fallback measures decoded frames; it never infers duration from
// compressed size. Empty, non-finite and negative values remain errors.
func (a ExecFFmpegAddon) GetDuration(ctx context.Context, filePath string) (float64, error) {
	output, probeErr := a.run(ctx, a.ffprobePath(), "ffprobe duration probe", []string{
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		"-i", filePath,
	})
	text := strings.TrimSpace(string(output))
	if probeErr == nil && text != "N/A" {
		duration, parseErr := strconv.ParseFloat(text, 64)
		if parseErr != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration < 0 {
			if parseErr == nil {
				parseErr = errors.New("duration must be finite and non-negative")
			}
			return 0, fmt.Errorf("snowluma media: invalid ffprobe duration %q: %w", text, parseErr)
		}
		return duration, nil
	}
	// Do not start a second process after cancellation. A nil context likewise
	// retains the original, descriptive ffprobe error.
	if ctx == nil || errors.Is(probeErr, context.Canceled) || errors.Is(probeErr, context.DeadlineExceeded) {
		return 0, probeErr
	}
	duration, decodeErr := a.getDecodedDuration(ctx, filePath)
	if decodeErr == nil {
		return duration, nil
	}
	if probeErr != nil {
		return 0, errors.Join(probeErr, decodeErr)
	}
	_, parseErr := strconv.ParseFloat(text, 64)
	return 0, errors.Join(
		fmt.Errorf("snowluma media: invalid ffprobe duration %q: %w", text, parseErr),
		decodeErr,
	)
}

// getDecodedDuration measures a raw stream by decoding it to the null muxer.
// NTSilk's minimal userland build supports file progress output but not pipe:,
// so use a uniquely named temporary progress file and remove it on every path.
func (a ExecFFmpegAddon) getDecodedDuration(ctx context.Context, filePath string) (float64, error) {
	progress, err := os.CreateTemp("", "acidify-go-ffmpeg-duration-*.txt")
	if err != nil {
		return 0, fmt.Errorf("snowluma media: create ffmpeg duration progress: %w", err)
	}
	progressPath := progress.Name()
	if err := progress.Close(); err != nil {
		return 0, errors.Join(
			fmt.Errorf("snowluma media: close ffmpeg duration progress: %w", err),
			removeAudioTempFile(progressPath),
		)
	}

	_, runErr := a.run(ctx, a.ffmpegPath(), "ffmpeg decoded duration probe", []string{
		"-v", "error", "-xerror", "-nostats", "-y",
		"-i", filePath,
		"-map", "0:a:0", "-vn",
		"-progress", progressPath,
		"-f", "null", "-",
	})
	progressData, readErr := os.ReadFile(progressPath)
	removeErr := removeAudioTempFile(progressPath)
	if readErr != nil {
		readErr = fmt.Errorf("snowluma media: read ffmpeg duration progress: %w", readErr)
	}
	if removeErr != nil {
		removeErr = fmt.Errorf("snowluma media: cleanup ffmpeg duration progress: %w", removeErr)
	}
	if err := errors.Join(runErr, readErr, removeErr); err != nil {
		return 0, err
	}
	return parseFFmpegDecodedDuration(progressData)
}

func parseFFmpegDecodedDuration(progress []byte) (float64, error) {
	var microseconds int64
	haveDuration := false
	ended := false
	for _, line := range strings.Split(string(progress), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case "out_time_us":
			parsed, err := strconv.ParseInt(value, 10, 64)
			if err != nil || parsed < 0 {
				return 0, fmt.Errorf("snowluma media: invalid ffmpeg decoded duration %q", value)
			}
			microseconds = parsed
			haveDuration = true
		case "progress":
			ended = ended || value == "end"
		}
	}
	if !ended || !haveDuration {
		return 0, fmt.Errorf("snowluma media: incomplete ffmpeg decoded duration progress (duration=%t, end=%t)", haveDuration, ended)
	}
	return float64(microseconds) / 1_000_000, nil
}

// ConvertToNTSilkTCT invokes the explicitly selected NT SILK codec and muxer.
// A zero exit status is insufficient: the output must be a non-empty regular
// file with a SILK header. No bytes are synthesized by this adapter.
func (a ExecFFmpegAddon) ConvertToNTSilkTCT(ctx context.Context, inputPath, outputPath string) error {
	codec := a.NTSilkCodec
	if codec == "" {
		codec = defaultNTSilkCodec
	}
	muxer := a.NTSilkMuxer
	if muxer == "" {
		muxer = defaultNTSilkMuxer
	}
	_, err := a.run(ctx, a.ffmpegPath(), "ffmpeg NT SILK conversion", []string{
		"-v", "error", "-xerror", "-y",
		"-i", inputPath,
		"-map", "0:a:0", "-vn",
		"-ac", "1", "-ar", "24000",
		"-c:a", codec,
		"-f", muxer,
		outputPath,
	})
	if err != nil {
		return err
	}
	if err := validateAudioOutputFile(outputPath, "ffmpeg NT SILK conversion"); err != nil {
		return err
	}
	silk, err := IsSilkFile(outputPath)
	if err != nil {
		return err
	}
	if !silk {
		return errors.New("snowluma media: ffmpeg NT SILK conversion produced a non-SILK output; an ffmpeg build with NT SILK support is required")
	}
	return nil
}

// DecodeAudioToFmt performs a real file-based transcode. Container names match
// the native addon's mappings (wma/asf, m4a/ipod and spx/ogg). SPX explicitly
// selects the speex codec so an ogg/vorbis file cannot be mislabeled as SPX.
func (a ExecFFmpegAddon) DecodeAudioToFmt(ctx context.Context, inputPath, outputPath, format string) error {
	muxer, codec, err := ffmpegAudioOutputFormat(format)
	if err != nil {
		return err
	}
	args := []string{"-v", "error", "-xerror", "-y", "-i", inputPath, "-map", "0:a:0", "-vn"}
	if codec != "" {
		args = append(args, "-c:a", codec)
	}
	args = append(args, "-f", muxer, outputPath)
	if _, err := a.run(ctx, a.ffmpegPath(), "ffmpeg audio conversion to "+format, args); err != nil {
		return err
	}
	return validateAudioOutputFile(outputPath, "ffmpeg audio conversion to "+format)
}

func (a ExecFFmpegAddon) ffmpegPath() string {
	if a.FFmpegPath != "" {
		return a.FFmpegPath
	}
	return "ffmpeg"
}

func (a ExecFFmpegAddon) ffprobePath() string {
	if a.FFprobePath != "" {
		return a.FFprobePath
	}
	return "ffprobe"
}

func (a ExecFFmpegAddon) run(parent context.Context, executable, operation string, args []string) ([]byte, error) {
	if parent == nil {
		return nil, errors.New("snowluma media: nil ffmpeg context")
	}
	if a.Timeout < 0 {
		return nil, errors.New("snowluma media: negative ffmpeg command timeout")
	}
	timeout := a.Timeout
	if timeout == 0 {
		timeout = DefaultFFmpegCommandTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	runner := a.Runner
	if runner == nil {
		runner = ExecFFmpegCommandRunner{}
	}
	output, err := runner.Run(ctx, executable, args...)
	if ctxErr := ctx.Err(); ctxErr != nil {
		if err == nil {
			err = ctxErr
		} else if !errors.Is(err, ctxErr) {
			err = errors.Join(err, ctxErr)
		}
	}
	if err != nil {
		return output, ffmpegCommandError(operation, output, err)
	}
	return output, nil
}

func ffmpegCommandError(operation string, output []byte, err error) error {
	detail := strings.TrimSpace(string(output))
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(exitErr.Stderr) != 0 {
		stderr := strings.TrimSpace(string(exitErr.Stderr))
		if detail == "" {
			detail = stderr
		} else if stderr != "" {
			detail += "; " + stderr
		}
	}
	if detail != "" {
		return fmt.Errorf("snowluma media: %s: %w: %s", operation, err, detail)
	}
	return fmt.Errorf("snowluma media: %s: %w", operation, err)
}

func ffmpegAudioOutputFormat(format string) (muxer, codec string, err error) {
	if !IsAudioOutFormat(format) {
		return "", "", unsupportedAudioOutFormat(format)
	}
	switch format {
	case "wma":
		return "asf", "", nil
	case "m4a":
		return "ipod", "", nil
	case "spx":
		return "ogg", "libspeex", nil
	default:
		return format, "", nil
	}
}

func validateAudioOutputFile(path, operation string) error {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("snowluma media: %s produced no output file", operation)
		}
		return fmt.Errorf("snowluma media: stat %s output: %w", operation, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("snowluma media: %s output is not a regular file", operation)
	}
	if info.Size() == 0 {
		return fmt.Errorf("snowluma media: %s produced an empty output file", operation)
	}
	return nil
}

// IsSilkFile reads at most the ten-byte QQ SILK header and always closes the
// file. Short files simply are not SILK; open, read and close failures remain
// visible instead of being interpreted as another audio format.
func IsSilkFile(filePath string) (bool, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return false, err
	}
	header := make([]byte, len(silkV3Signature)+1)
	n, readErr := io.ReadFull(file, header)
	if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
		readErr = nil
	}
	silk := bytes.Contains(header[:n], []byte("#!SILK"))
	closeErr := file.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return false, fmt.Errorf("snowluma media: inspect SILK header: %w", err)
	}
	return silk, nil
}

// EncodeSilkResult identifies the SILK file and its real, rounded whole-second
// duration. Converted outputs are caller-owned and should be released with
// Cleanup after preparation/upload has drained all reads.
type EncodeSilkResult struct {
	Path      string
	Duration  uint32
	Converted bool
}

// Cleanup removes only a converted output. It never removes the caller's
// already-SILK input and treats an already-removed output as cleaned.
func (r EncodeSilkResult) Cleanup() error {
	if !r.Converted || r.Path == "" {
		return nil
	}
	return removeAudioTempFile(r.Path)
}

// EncodeSilk probes duration first, reuses an existing SILK input without
// copying it, and otherwise creates a unique extensionless temporary output.
// At most one addon may be injected; the default is ExecFFmpegAddon.
func EncodeSilk(ctx context.Context, inputFile, tempDir string, addons ...SilkAddon) (EncodeSilkResult, error) {
	if ctx == nil {
		return EncodeSilkResult{}, errors.New("snowluma media: nil SILK conversion context")
	}
	if len(addons) > 1 {
		return EncodeSilkResult{}, errors.New("snowluma media: multiple SILK addons")
	}
	var addon SilkAddon = ExecFFmpegAddon{}
	if len(addons) == 1 {
		if addons[0] == nil {
			return EncodeSilkResult{}, errors.New("snowluma media: nil SILK addon")
		}
		addon = addons[0]
	}
	seconds, err := addon.GetDuration(ctx, inputFile)
	if err != nil {
		return EncodeSilkResult{}, err
	}
	duration, err := roundedPTTDuration(seconds)
	if err != nil {
		return EncodeSilkResult{}, err
	}
	silk, err := IsSilkFile(inputFile)
	if err != nil {
		return EncodeSilkResult{}, err
	}
	if silk {
		return EncodeSilkResult{Path: inputFile, Duration: duration, Converted: false}, nil
	}
	if tempDir == "" {
		tempDir = DefaultPTTTempDir()
	}
	if err := os.MkdirAll(tempDir, 0o700); err != nil {
		return EncodeSilkResult{}, err
	}
	outPath := filepath.Join(tempDir, randomUUID())
	conversionErr := addon.ConvertToNTSilkTCT(ctx, inputFile, outPath)
	if conversionErr == nil {
		conversionErr = validateAudioOutputFile(outPath, "convertToNTSilkTCT")
	}
	if conversionErr != nil {
		cleanupErr := removeAudioTempFile(outPath)
		if cleanupErr != nil {
			return EncodeSilkResult{}, fmt.Errorf(
				"snowluma media: SILK conversion failed: %w; temporary file cleanup failed: %w",
				conversionErr, cleanupErr,
			)
		}
		return EncodeSilkResult{}, conversionErr
	}
	return EncodeSilkResult{Path: outPath, Duration: duration, Converted: true}, nil
}

func roundedPTTDuration(seconds float64) (uint32, error) {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		return 0, fmt.Errorf("snowluma media: invalid audio duration %v", seconds)
	}
	rounded := math.Round(seconds)
	if rounded < 1 {
		return 1, nil
	}
	if rounded > math.MaxUint32 {
		return 0, fmt.Errorf("snowluma media: audio duration %v exceeds uint32", seconds)
	}
	return uint32(rounded), nil
}

// DefaultPTTTempDir is SnowLuma's default location for temporary SILK files.
func DefaultPTTTempDir() string {
	return filepath.Join(os.TempDir(), "audio-upload")
}

// IsAudioOutFormat accepts exactly NapCat's case-sensitive out_format list.
func IsAudioOutFormat(format string) bool {
	for _, allowed := range audioOutFormatList {
		if format == allowed {
			return true
		}
	}
	return false
}

func unsupportedAudioOutFormat(format string) error {
	return fmt.Errorf("snowluma media: unsupported out_format: %s (expected one of %s)", format, strings.Join(audioOutFormatList[:], ", "))
}

// NormalizeQQAISilkContainer rewrites only the observed QQ AI 0x03 +
// #!SILK_V3 container marker to the decoder-compatible 0x02 marker. The input
// is never mutated; a matching input is copied before its first byte changes.
func NormalizeQQAISilkContainer(data []byte) []byte {
	if len(data) < len(silkV3Signature)+1 || data[0] != 0x03 || !bytes.Equal(data[1:len(silkV3Signature)+1], silkV3Signature) {
		return data
	}
	normalized := append([]byte(nil), data...)
	normalized[0] = 0x02
	return normalized
}

// AudioConversionResult contains exactly the bytes produced by the addon.
type AudioConversionResult struct {
	Base64 string
	Size   int
}

// AudioConvertOptions injects the addon and temporary-file policy. Zero
// MaxOutputBytes selects DefaultMaxAudioOutputBytes; negative values are
// invalid. remove is a package-test seam for deterministic cleanup failures.
type AudioConvertOptions struct {
	Addon          AudioConvertAddon
	TempDir        string
	MaxOutputBytes int64
	remove         func(string) error
}

// ConvertAudioBytes stages input and output files, transcodes through the
// injected addon (ExecFFmpegAddon by default), and returns bounded output as
// base64 plus its decoded byte size. Both files are removed on every outcome.
// Conversion and cleanup errors are combined without losing either cause.
func ConvertAudioBytes(ctx context.Context, data []byte, format string, options ...AudioConvertOptions) (AudioConversionResult, error) {
	if !IsAudioOutFormat(format) {
		return AudioConversionResult{}, unsupportedAudioOutFormat(format)
	}
	if len(options) > 1 {
		return AudioConversionResult{}, errors.New("snowluma media: multiple audio conversion options")
	}
	var option AudioConvertOptions
	if len(options) == 1 {
		option = options[0]
	}
	if ctx == nil {
		return AudioConversionResult{}, errors.New("snowluma media: nil audio conversion context")
	}
	maxOutput := option.MaxOutputBytes
	if maxOutput < 0 {
		return AudioConversionResult{}, errors.New("snowluma media: negative converted audio size limit")
	}
	if maxOutput == 0 {
		maxOutput = DefaultMaxAudioOutputBytes
	}
	addon := option.Addon
	if addon == nil {
		addon = ExecFFmpegAddon{}
	}
	dir := option.TempDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "audio-transcode")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return AudioConversionResult{}, err
	}
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return AudioConversionResult{}, fmt.Errorf("snowluma media: create audio temporary identifier: %w", err)
	}
	name := hex.EncodeToString(id[:])
	inPath := filepath.Join(dir, name+".in")
	outPath := filepath.Join(dir, name+"."+format)

	result, conversionErr := func() (AudioConversionResult, error) {
		if err := os.WriteFile(inPath, NormalizeQQAISilkContainer(data), 0o600); err != nil {
			return AudioConversionResult{}, err
		}
		if err := addon.DecodeAudioToFmt(ctx, inPath, outPath, format); err != nil {
			return AudioConversionResult{}, err
		}
		if err := validateAudioOutputFile(outPath, "audio conversion"); err != nil {
			return AudioConversionResult{}, err
		}
		out, err := readBoundedAudioOutput(outPath, maxOutput)
		if err != nil {
			return AudioConversionResult{}, err
		}
		return AudioConversionResult{Base64: base64.StdEncoding.EncodeToString(out), Size: len(out)}, nil
	}()

	remove := option.remove
	if remove == nil {
		remove = removeAudioTempFile
	}
	cleanupErrors := make([]error, 0, 2)
	for _, path := range []string{inPath, outPath} {
		if err := remove(path); err != nil && !os.IsNotExist(err) {
			cleanupErrors = append(cleanupErrors, err)
		}
	}
	cleanupErr := errors.Join(cleanupErrors...)
	if conversionErr != nil && cleanupErr != nil {
		return AudioConversionResult{}, fmt.Errorf(
			"snowluma media: audio conversion failed: %w; temporary audio file cleanup failed: %w",
			conversionErr, cleanupErr,
		)
	}
	if cleanupErr != nil {
		return AudioConversionResult{}, fmt.Errorf("snowluma media: temporary audio file cleanup failed: %w", cleanupErr)
	}
	if conversionErr != nil {
		return AudioConversionResult{}, conversionErr
	}
	return result, nil
}

func readBoundedAudioOutput(path string, maxOutput int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, statErr := file.Stat()
	if statErr != nil || !info.Mode().IsRegular() || info.Size() > maxOutput {
		var boundedErr error
		switch {
		case statErr != nil:
			boundedErr = statErr
		case !info.Mode().IsRegular():
			boundedErr = errors.New("snowluma media: converted audio output is not a regular file")
		default:
			boundedErr = fmt.Errorf("snowluma media: converted audio too large: %d > %d", info.Size(), maxOutput)
		}
		return nil, errors.Join(boundedErr, file.Close())
	}
	out, readErr := io.ReadAll(io.LimitReader(file, maxOutput+1))
	closeErr := file.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, err
	}
	if int64(len(out)) > maxOutput {
		return nil, fmt.Errorf("snowluma media: converted audio too large: %d > %d", len(out), maxOutput)
	}
	if len(out) == 0 {
		return nil, errors.New("snowluma media: audio conversion produced an empty output file")
	}
	return out, nil
}

func removeAudioTempFile(path string) error {
	if path == "" {
		return nil
	}
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
