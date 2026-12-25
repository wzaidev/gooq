package snowluma

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type testSilkAddon struct {
	duration    float64
	durationErr error
	convert     func(string, string) error
	durationIn  []string
	convertIn   [][2]string
}

func (a *testSilkAddon) GetDuration(_ context.Context, path string) (float64, error) {
	a.durationIn = append(a.durationIn, path)
	return a.duration, a.durationErr
}

func (a *testSilkAddon) ConvertToNTSilkTCT(_ context.Context, input, output string) error {
	a.convertIn = append(a.convertIn, [2]string{input, output})
	if a.convert != nil {
		return a.convert(input, output)
	}
	return os.WriteFile(output, append([]byte{0x02}, []byte("#!SILK_V3payload")...), 0o600)
}

type audioConvertFunc func(context.Context, string, string, string) error

func (f audioConvertFunc) DecodeAudioToFmt(ctx context.Context, input, output, format string) error {
	return f(ctx, input, output, format)
}

func TestIsSilkFileHeaderAndErrors(t *testing.T) {
	root := t.TempDir()
	tests := []struct {
		name string
		data []byte
		want bool
	}{
		{name: "QQ", data: []byte("\x02#!SILK_V3payload"), want: true},
		{name: "QQ AI", data: []byte("\x03#!SILK_V3payload"), want: true},
		{name: "standard", data: []byte("#!SILK_V3payload"), want: true},
		{name: "other", data: []byte("RIFF....WAVE"), want: false},
		{name: "short", data: []byte("#!SI"), want: false},
		{name: "empty", data: nil, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(root, test.name)
			if err := os.WriteFile(path, test.data, 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := IsSilkFile(path)
			if err != nil || got != test.want {
				t.Fatalf("IsSilkFile() = %v, %v; want %v", got, err, test.want)
			}
			// In particular this also catches an unclosed handle on Windows.
			if err := os.Remove(path); err != nil {
				t.Fatalf("header inspection retained the file handle: %v", err)
			}
		})
	}
	if _, err := IsSilkFile(filepath.Join(root, "missing")); err == nil {
		t.Fatal("unreadable header was treated as a non-SILK file")
	}
}

func TestAudioOutFormatsAndQQAINormalization(t *testing.T) {
	wantFormats := []string{"mp3", "amr", "wma", "m4a", "spx", "ogg", "wav", "flac"}
	if !reflect.DeepEqual(AudioOutFormats, wantFormats) {
		t.Fatalf("AudioOutFormats = %q, want %q", AudioOutFormats, wantFormats)
	}
	for _, format := range wantFormats {
		if !IsAudioOutFormat(format) {
			t.Errorf("allowlisted format %q rejected", format)
		}
	}
	for _, format := range []string{"WAV", "opus", "", "../mp3"} {
		if IsAudioOutFormat(format) {
			t.Errorf("unsupported format %q accepted", format)
		}
	}

	input := append([]byte{0x03}, []byte("#!SILK_V3")...)
	input = append(input, 0x04, 0x00, 0x11, 0x22, 0x33, 0x44)
	original := append([]byte(nil), input...)
	normalized := NormalizeQQAISilkContainer(input)
	if !bytes.Equal(input, original) {
		t.Fatal("normalization mutated caller-owned bytes")
	}
	if normalized[0] != 0x02 || !bytes.Equal(normalized[1:], original[1:]) {
		t.Fatalf("normalized bytes = %x, want marker 02 and unchanged payload", normalized)
	}
	normalized[1] = 'X'
	if bytes.Equal(input, normalized) || !bytes.Equal(input, original) {
		t.Fatal("normalized result aliases and modifies the caller buffer")
	}
	for _, unchanged := range [][]byte{nil, {0x03}, append([]byte{0x02}, original[1:]...), append([]byte{0x03}, []byte("#!SILK_V2payload")...)} {
		copyBefore := append([]byte(nil), unchanged...)
		got := NormalizeQQAISilkContainer(unchanged)
		if !bytes.Equal(got, copyBefore) || !bytes.Equal(unchanged, copyBefore) {
			t.Fatalf("non-AI container changed: %x -> %x", copyBefore, got)
		}
	}
	if got := DefaultPTTTempDir(); got != filepath.Join(os.TempDir(), "audio-upload") {
		t.Fatalf("DefaultPTTTempDir = %q", got)
	}
}

func TestEncodeSilkNoCopyDurationAndProbeFailure(t *testing.T) {
	root := t.TempDir()
	input := filepath.Join(root, "voice.silk")
	if err := os.WriteFile(input, []byte("\x02#!SILK_V3payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	addon := &testSilkAddon{duration: 2.5}
	result, err := EncodeSilk(context.Background(), input, filepath.Join(root, "unused"), addon)
	if err != nil {
		t.Fatal(err)
	}
	if result.Path != input || result.Duration != 3 || result.Converted || len(addon.convertIn) != 0 {
		t.Fatalf("unexpected no-copy result %+v, conversion calls %v", result, addon.convertIn)
	}
	if _, err := os.Stat(filepath.Join(root, "unused")); !os.IsNotExist(err) {
		t.Fatalf("already-SILK path created a temporary directory: %v", err)
	}
	if err := result.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(input); err != nil {
		t.Fatalf("no-copy cleanup removed caller input: %v", err)
	}

	probeFailure := errors.New("truncated SILK packet")
	addon = &testSilkAddon{durationErr: probeFailure}
	if _, err := EncodeSilk(context.Background(), input, root, addon); !errors.Is(err, probeFailure) {
		t.Fatalf("duration error = %v, want original probe failure", err)
	}
	if len(addon.convertIn) != 0 {
		t.Fatal("conversion ran after duration probing failed")
	}
	for _, invalid := range []float64{math.NaN(), math.Inf(1), -1} {
		addon = &testSilkAddon{duration: invalid}
		if _, err := EncodeSilk(context.Background(), input, root, addon); err == nil {
			t.Fatalf("invalid measured duration %v was accepted", invalid)
		}
	}
}

func TestEncodeSilkConversionUniqueOutputAndCleanup(t *testing.T) {
	root := t.TempDir()
	input := filepath.Join(root, "voice.wav")
	if err := os.WriteFile(input, []byte("RIFF test input"), 0o600); err != nil {
		t.Fatal(err)
	}
	addon := &testSilkAddon{duration: 0.49}
	first, err := EncodeSilk(context.Background(), input, root, addon)
	if err != nil {
		t.Fatal(err)
	}
	second, err := EncodeSilk(context.Background(), input, root, addon)
	if err != nil {
		t.Fatal(err)
	}
	if first.Path == input || second.Path == input || first.Path == second.Path || !first.Converted || !second.Converted {
		t.Fatalf("conversion outputs are not unique temporaries: %+v %+v", first, second)
	}
	if first.Duration != 1 || second.Duration != 1 {
		t.Fatalf("duration floor not applied: %d, %d", first.Duration, second.Duration)
	}
	for _, result := range []EncodeSilkResult{first, second} {
		data, err := os.ReadFile(result.Path)
		if err != nil || !bytes.HasPrefix(data, []byte("\x02#!SILK_V3")) {
			t.Fatalf("converted output = %x, %v", data, err)
		}
		if err := result.Cleanup(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(result.Path); !os.IsNotExist(err) {
			t.Fatalf("converted output remains after cleanup: %v", err)
		}
	}
	if data, err := os.ReadFile(input); err != nil || string(data) != "RIFF test input" {
		t.Fatalf("source changed: %q, %v", data, err)
	}
}

func TestEncodeSilkFailureRemovesPartialAndCombinesCleanupError(t *testing.T) {
	t.Run("partial output", func(t *testing.T) {
		root := t.TempDir()
		input := filepath.Join(root, "voice.wav")
		if err := os.WriteFile(input, []byte("RIFF"), 0o600); err != nil {
			t.Fatal(err)
		}
		failure := errors.New("conversion interrupted")
		addon := &testSilkAddon{duration: 1, convert: func(_, output string) error {
			if err := os.WriteFile(output, []byte("partial"), 0o600); err != nil {
				return err
			}
			return failure
		}}
		if _, err := EncodeSilk(context.Background(), input, root, addon); !errors.Is(err, failure) {
			t.Fatalf("conversion error = %v", err)
		}
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 1 || entries[0].Name() != "voice.wav" {
			t.Fatalf("partial output was not cleaned: %v, %v", entries, err)
		}
	})

	t.Run("conversion and cleanup", func(t *testing.T) {
		root := t.TempDir()
		input := filepath.Join(root, "voice.wav")
		if err := os.WriteFile(input, []byte("RIFF"), 0o600); err != nil {
			t.Fatal(err)
		}
		failure := errors.New("native conversion failed")
		addon := &testSilkAddon{duration: 1, convert: func(_, output string) error {
			if err := os.Mkdir(output, 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(output, "child"), []byte("partial"), 0o600); err != nil {
				return err
			}
			return failure
		}}
		_, err := EncodeSilk(context.Background(), input, root, addon)
		if !errors.Is(err, failure) || !strings.Contains(err.Error(), "temporary file cleanup failed") {
			t.Fatalf("combined conversion/cleanup error = %v", err)
		}
	})

	t.Run("missing output", func(t *testing.T) {
		root := t.TempDir()
		input := filepath.Join(root, "voice.wav")
		if err := os.WriteFile(input, []byte("RIFF"), 0o600); err != nil {
			t.Fatal(err)
		}
		addon := &testSilkAddon{duration: 1, convert: func(_, _ string) error { return nil }}
		if _, err := EncodeSilk(context.Background(), input, root, addon); err == nil || !strings.Contains(err.Error(), "no output file") {
			t.Fatalf("zero-exit missing output error = %v", err)
		}
	})
}

func TestConvertAudioBytesBase64SizeNormalizationAndCleanup(t *testing.T) {
	root := t.TempDir()
	input := append([]byte{0x03}, []byte("#!SILK_V3")...)
	input = append(input, 4, 0, 0x11, 0x22)
	original := append([]byte(nil), input...)
	var staged, inPath, outPath []byte
	var inputName, outputName string
	addon := audioConvertFunc(func(_ context.Context, inputPath, outputPath, format string) error {
		if format != "mp3" {
			t.Fatalf("format = %q", format)
		}
		inputName, outputName = inputPath, outputPath
		var err error
		staged, err = os.ReadFile(inputPath)
		if err != nil {
			return err
		}
		// Deterministic stand-in output tests the wrapper only; production uses
		// ExecFFmpegAddon and never manufactures these bytes.
		return os.WriteFile(outputPath, []byte("MP3DATA"), 0o600)
	})
	result, err := ConvertAudioBytes(context.Background(), input, "mp3", AudioConvertOptions{Addon: addon, TempDir: root})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(result.Base64)
	if err != nil || string(decoded) != "MP3DATA" || result.Size != len(decoded) {
		t.Fatalf("result = %+v, decoded %q, %v", result, decoded, err)
	}
	if !bytes.Equal(input, original) || staged[0] != 0x02 || !bytes.Equal(staged[1:], original[1:]) {
		t.Fatalf("QQ AI normalization failed: caller %x staged %x", input, staged)
	}
	inPath, outPath = []byte(inputName), []byte(outputName)
	for _, path := range []string{string(inPath), string(outPath)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("temporary file %s remains: %v", path, err)
		}
	}
}

func TestConvertAudioBytesValidationFailuresAndBounds(t *testing.T) {
	t.Run("unsupported format before addon or filesystem", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "not-created")
		called := false
		addon := audioConvertFunc(func(context.Context, string, string, string) error {
			called = true
			return nil
		})
		_, err := ConvertAudioBytes(context.Background(), []byte{1}, "opus", AudioConvertOptions{Addon: addon, TempDir: root})
		if err == nil || !strings.Contains(err.Error(), "unsupported out_format") || called {
			t.Fatalf("validation error = %v, addon called %v", err, called)
		}
		if _, err := os.Stat(root); !os.IsNotExist(err) {
			t.Fatalf("invalid format created temp directory: %v", err)
		}
	})

	t.Run("native error cleans partial files", func(t *testing.T) {
		root := t.TempDir()
		failure := errors.New("native conversion failed")
		var paths [2]string
		addon := audioConvertFunc(func(_ context.Context, input, output, _ string) error {
			paths = [2]string{input, output}
			if err := os.WriteFile(output, []byte("partial"), 0o600); err != nil {
				return err
			}
			return failure
		})
		_, err := ConvertAudioBytes(context.Background(), []byte{9}, "mp3", AudioConvertOptions{Addon: addon, TempDir: root})
		if !errors.Is(err, failure) {
			t.Fatalf("conversion error = %v", err)
		}
		for _, path := range paths {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("partial temporary remains at %s: %v", path, err)
			}
		}
	})

	t.Run("bounded output", func(t *testing.T) {
		root := t.TempDir()
		addon := audioConvertFunc(func(_ context.Context, _, output, _ string) error {
			return os.WriteFile(output, []byte("12345"), 0o600)
		})
		_, err := ConvertAudioBytes(context.Background(), []byte{1}, "wav", AudioConvertOptions{Addon: addon, TempDir: root, MaxOutputBytes: 4})
		if err == nil || !strings.Contains(err.Error(), "converted audio too large: 5 > 4") {
			t.Fatalf("size error = %v", err)
		}
		entries, readErr := os.ReadDir(root)
		if readErr != nil || len(entries) != 0 {
			t.Fatalf("oversize temporaries not cleaned: %v, %v", entries, readErr)
		}
	})

	t.Run("missing output", func(t *testing.T) {
		_, err := ConvertAudioBytes(context.Background(), []byte{1}, "wav", AudioConvertOptions{
			TempDir: t.TempDir(), Addon: audioConvertFunc(func(context.Context, string, string, string) error { return nil }),
		})
		if err == nil || !strings.Contains(err.Error(), "no output file") {
			t.Fatalf("missing output error = %v", err)
		}
	})
}

func TestConvertAudioBytesCombinesConversionAndCleanupErrors(t *testing.T) {
	conversionFailure := errors.New("native conversion failed")
	cleanupFailure := errors.New("cleanup denied")
	addon := audioConvertFunc(func(context.Context, string, string, string) error { return conversionFailure })
	_, err := ConvertAudioBytes(context.Background(), []byte{7}, "mp3", AudioConvertOptions{
		Addon: addon, TempDir: t.TempDir(),
		remove: func(string) error { return cleanupFailure },
	})
	if !errors.Is(err, conversionFailure) || !errors.Is(err, cleanupFailure) ||
		!strings.Contains(err.Error(), "native conversion failed") || !strings.Contains(err.Error(), "cleanup denied") {
		t.Fatalf("combined error = %v", err)
	}

	successAddon := audioConvertFunc(func(_ context.Context, _, output, _ string) error {
		return os.WriteFile(output, []byte("wrapper test output"), 0o600)
	})
	_, err = ConvertAudioBytes(context.Background(), []byte{6}, "wav", AudioConvertOptions{
		Addon: successAddon, TempDir: t.TempDir(),
		remove: func(path string) error {
			if strings.HasSuffix(path, ".in") {
				return cleanupFailure
			}
			return removeAudioTempFile(path)
		},
	})
	if !errors.Is(err, cleanupFailure) || !strings.Contains(err.Error(), "temporary audio file cleanup failed") || errors.Is(err, conversionFailure) {
		t.Fatalf("cleanup-only error = %v", err)
	}
}

func TestPTTPrepareFileUsesEncodedAudioAndMeasuredDuration(t *testing.T) {
	root := t.TempDir()
	input := filepath.Join(root, "voice.wav")
	if err := os.WriteFile(input, []byte("RIFF source"), 0o600); err != nil {
		t.Fatal(err)
	}
	addon := &testSilkAddon{duration: 2.5}
	service := PTTService{}
	prepared, err := service.PrepareFile(context.Background(), input, PTTInput{Duration: 99, VoiceFormat: 7}, PTTFileOptions{Addon: addon, TempDir: root})
	if err != nil {
		t.Fatal(err)
	}
	wantAudio := []byte("\x02#!SILK_V3payload")
	if !bytes.Equal(prepared.Body.Bytes, wantAudio) || prepared.Duration != 3 || prepared.VoiceFormat != 1 {
		t.Fatalf("prepared PTT = %+v", prepared)
	}
	if len(addon.convertIn) != 1 {
		t.Fatalf("conversion calls = %v", addon.convertIn)
	}
	convertedPath := addon.convertIn[0][1]
	if _, err := os.Stat(convertedPath); !os.IsNotExist(err) {
		t.Fatalf("memory-backed preparation retained converted temporary: %v", err)
	}
	params, _, err := BuildPTTUpload(prepared, false, "target")
	if err != nil {
		t.Fatal(err)
	}
	info := messageField(params.UploadInfo[0], "fileInfo")
	if uint32Field(info, "time") != 3 || stringField(info, "fileHash") != prepared.Hashes.MD5Hex {
		t.Fatalf("upload metadata does not use prepared PTT: %#v", info)
	}
	if _, err := os.Stat(input); err != nil {
		t.Fatalf("caller source was removed: %v", err)
	}
}
