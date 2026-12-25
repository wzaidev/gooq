package snowluma

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	commonmedia "github.com/wzaidev/gooq/common/media"
)

// These tests are opt-in because they require a SILK-capable ffmpeg and an
// ffprobe. They use only generated, very short PCM/WAV files and never create
// an uploader, a session, MsgInfo, or a network connection.
func realNTSilkAddon(t *testing.T) ExecFFmpegAddon {
	t.Helper()
	ffmpegPath := os.Getenv("ACIDIFY_TEST_FFMPEG")
	ffprobePath := os.Getenv("ACIDIFY_TEST_FFPROBE")
	if ffmpegPath == "" || ffprobePath == "" {
		t.Skip("set ACIDIFY_TEST_FFMPEG and ACIDIFY_TEST_FFPROBE to run real NT SILK acceptance")
	}
	for _, path := range []string{ffmpegPath, ffprobePath} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			t.Fatalf("real media tool %q is not a readable regular file: %v", path, err)
		}
	}
	return ExecFFmpegAddon{
		FFmpegPath:  ffmpegPath,
		FFprobePath: ffprobePath,
		Timeout:     20 * time.Second,
		NTSilkCodec: os.Getenv("ACIDIFY_TEST_NTSILK_CODEC"),
		NTSilkMuxer: os.Getenv("ACIDIFY_TEST_NTSILK_MUXER"),
	}
}

func realNTSilkContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func writeSyntheticStereoWAV(t *testing.T, path string, sampleRate, frames int) {
	t.Helper()
	const channels = 2
	dataSize := frames * channels * 2
	data := make([]byte, 44+dataSize)
	copy(data[0:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], uint32(36+dataSize))
	copy(data[8:12], "WAVE")
	copy(data[12:16], "fmt ")
	binary.LittleEndian.PutUint32(data[16:20], 16)
	binary.LittleEndian.PutUint16(data[20:22], 1)
	binary.LittleEndian.PutUint16(data[22:24], channels)
	binary.LittleEndian.PutUint32(data[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(data[28:32], uint32(sampleRate*channels*2))
	binary.LittleEndian.PutUint16(data[32:34], channels*2)
	binary.LittleEndian.PutUint16(data[34:36], 16)
	copy(data[36:40], "data")
	binary.LittleEndian.PutUint32(data[40:44], uint32(dataSize))
	for frame := 0; frame < frames; frame++ {
		left := int16(math.Round(math.Sin(2*math.Pi*440*float64(frame)/float64(sampleRate)) * 10000))
		right := int16(math.Round(math.Sin(2*math.Pi*660*float64(frame)/float64(sampleRate)) * 6000))
		offset := 44 + frame*4
		binary.LittleEndian.PutUint16(data[offset:offset+2], uint16(left))
		binary.LittleEndian.PutUint16(data[offset+2:offset+4], uint16(right))
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

type realAudioProbe struct {
	codecName  string
	sampleRate int
	channels   int
	duration   float64
}

func probeRealAudio(t *testing.T, ctx context.Context, addon ExecFFmpegAddon, path string) realAudioProbe {
	t.Helper()
	command := exec.CommandContext(ctx, addon.FFprobePath,
		"-v", "error",
		"-show_entries", "stream=codec_name,sample_rate,channels,duration:format=duration",
		"-of", "json", path,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe %s: %v\n%s", path, err, output)
	}
	var decoded struct {
		Streams []struct {
			CodecName  string `json:"codec_name"`
			SampleRate string `json:"sample_rate"`
			Channels   int    `json:"channels"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(output, &decoded); err != nil {
		t.Fatalf("decode ffprobe JSON %q: %v", output, err)
	}
	if len(decoded.Streams) != 1 {
		t.Fatalf("ffprobe returned %d streams, want one: %s", len(decoded.Streams), output)
	}
	sampleRate, err := strconv.Atoi(decoded.Streams[0].SampleRate)
	if err != nil {
		t.Fatalf("invalid probed sample rate %q: %v", decoded.Streams[0].SampleRate, err)
	}
	duration, err := strconv.ParseFloat(decoded.Format.Duration, 64)
	if err != nil || math.IsNaN(duration) || math.IsInf(duration, 0) {
		t.Fatalf("invalid probed duration %q: %v", decoded.Format.Duration, err)
	}
	return realAudioProbe{
		codecName: decoded.Streams[0].CodecName, sampleRate: sampleRate,
		channels: decoded.Streams[0].Channels, duration: duration,
	}
}

func requireDirectoryEmpty(t *testing.T, path string) {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("temporary directory %s was not cleaned: %s", path, strings.Join(names, ", "))
	}
}

func checkRealSILKMetadata(t *testing.T, ctx context.Context, silk []byte, hashes MediaHashes) {
	t.Helper()
	metadata, err := commonmedia.ScanMetadata(ctx, commonmedia.NewByteArrayMediaSource(silk))
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Size != int64(len(silk)) || !bytes.Equal(metadata.MD5, hashes.MD5) || !bytes.Equal(metadata.SHA1, hashes.SHA1) {
		t.Fatalf("common/media metadata differs from the real SILK bytes: size=%d MD5=%x SHA1=%x", metadata.Size, metadata.MD5, metadata.SHA1)
	}
}

func TestExecFFmpegAddonRealNTSilkRoundTripAndCommonMedia(t *testing.T) {
	addon := realNTSilkAddon(t)
	ctx := realNTSilkContext(t)
	root := t.TempDir()
	source := filepath.Join(root, "synthetic-stereo-16k-1.25s.wav")
	writeSyntheticStereoWAV(t, source, 16_000, 20_000)

	sourceProbe := probeRealAudio(t, ctx, addon, source)
	if sourceProbe.codecName != "pcm_s16le" || sourceProbe.sampleRate != 16_000 || sourceProbe.channels != 2 || sourceProbe.duration != 1.25 {
		t.Fatalf("unexpected source probe: %+v", sourceProbe)
	}

	convertDir := filepath.Join(root, "convert")
	encoded, err := EncodeSilk(ctx, source, convertDir, addon)
	if err != nil {
		t.Fatal(err)
	}
	if !encoded.Converted || encoded.Path == source || encoded.Duration != 1 {
		t.Fatalf("unexpected encoded result: %+v", encoded)
	}
	silk, err := os.ReadFile(encoded.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(silk, []byte("\x02#!SILK_V3")) {
		t.Fatalf("real encoder output is not QQ NT SILK: %x", silk[:min(len(silk), 16)])
	}
	seconds, err := addon.GetDuration(ctx, encoded.Path)
	if err != nil {
		t.Fatalf("probe real NT SILK duration: %v", err)
	}
	if math.Abs(seconds-1.25) > 0.04 {
		t.Fatalf("decoded NT SILK duration = %.6f, want approximately 1.25", seconds)
	}

	// A real already-SILK input must also be reusable. In particular, a raw NT
	// SILK container may have no ffprobe format duration, so this exercises the
	// decoded-duration path rather than a size-derived placeholder.
	reused, err := EncodeSilk(ctx, encoded.Path, filepath.Join(root, "unused"), addon)
	if err != nil {
		t.Fatal(err)
	}
	if reused.Converted || reused.Path != encoded.Path || reused.Duration != 1 {
		t.Fatalf("already-SILK result = %+v", reused)
	}
	if _, err := os.Stat(filepath.Join(root, "unused")); !os.IsNotExist(err) {
		t.Fatalf("already-SILK path created a temporary directory: %v", err)
	}
	if err := reused.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(encoded.Path); err != nil {
		t.Fatalf("no-copy cleanup removed the converted source: %v", err)
	}
	checkRealSILKMetadata(t, ctx, silk, ComputeMediaHashes(silk))

	decodedPath := filepath.Join(root, "decoded.wav")
	if err := addon.DecodeAudioToFmt(ctx, encoded.Path, decodedPath, "wav"); err != nil {
		t.Fatal(err)
	}
	decodedProbe := probeRealAudio(t, ctx, addon, decodedPath)
	if decodedProbe.codecName != "pcm_s16le" || decodedProbe.sampleRate != 24_000 || decodedProbe.channels != 1 || math.Abs(decodedProbe.duration-1.25) > 0.04 {
		t.Fatalf("unexpected decoded WAV probe: %+v", decodedProbe)
	}

	transcodeDir := filepath.Join(root, "transcode")
	converted, err := ConvertAudioBytes(ctx, silk, "wav", AudioConvertOptions{Addon: addon, TempDir: transcodeDir})
	if err != nil {
		t.Fatal(err)
	}
	wavBytes, err := base64.StdEncoding.DecodeString(converted.Base64)
	if err != nil {
		t.Fatal(err)
	}
	if converted.Size != len(wavBytes) || !bytes.HasPrefix(wavBytes, []byte("RIFF")) || !bytes.Contains(wavBytes[:min(len(wavBytes), 64)], []byte("WAVE")) {
		t.Fatalf("invalid real WAV result: size=%d decoded=%d", converted.Size, len(wavBytes))
	}
	requireDirectoryEmpty(t, transcodeDir)

	prepareDir := filepath.Join(root, "prepare")
	prepared, err := (PTTService{}).PrepareFile(ctx, source, PTTInput{Duration: 99, VoiceFormat: 7}, PTTFileOptions{Addon: addon, TempDir: prepareDir})
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Duration != 1 || prepared.VoiceFormat != 1 || prepared.FileSize != int64(len(prepared.Body.Bytes)) || !bytes.HasPrefix(prepared.Body.Bytes, []byte("\x02#!SILK_V3")) {
		t.Fatalf("prepared PTT does not contain measured real SILK: %+v", prepared)
	}
	checkRealSILKMetadata(t, ctx, prepared.Body.Bytes, prepared.Hashes)
	requireDirectoryEmpty(t, prepareDir)

	if err := encoded.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(encoded.Path); !os.IsNotExist(err) {
		t.Fatalf("converted SILK remains after cleanup: %v", err)
	}
}

func TestExecFFmpegAddonRealNTSilkFailuresAndCleanup(t *testing.T) {
	addon := realNTSilkAddon(t)
	ctx := realNTSilkContext(t)
	root := t.TempDir()
	source := filepath.Join(root, "source.wav")
	writeSyntheticStereoWAV(t, source, 16_000, 20_000)
	validSILKPath := filepath.Join(root, "valid.ntsilk")
	if err := addon.ConvertToNTSilkTCT(ctx, source, validSILKPath); err != nil {
		t.Fatal(err)
	}
	validSILK, err := os.ReadFile(validSILKPath)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("empty input", func(t *testing.T) {
		emptyRoot := filepath.Join(root, "empty")
		if err := os.Mkdir(emptyRoot, 0o700); err != nil {
			t.Fatal(err)
		}
		emptyPath := filepath.Join(emptyRoot, "empty.wav")
		if err := os.WriteFile(emptyPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := EncodeSilk(ctx, emptyPath, emptyRoot, addon); err == nil {
			t.Fatal("zero-byte input was accepted as audio")
		}
		entries, err := os.ReadDir(emptyRoot)
		if err != nil || len(entries) != 1 || entries[0].Name() != "empty.wav" {
			t.Fatalf("empty-input conversion left temporary files: %v, %v", entries, err)
		}
		transcodeDir := filepath.Join(root, "empty-transcode")
		if _, err := ConvertAudioBytes(ctx, nil, "wav", AudioConvertOptions{Addon: addon, TempDir: transcodeDir}); err == nil {
			t.Fatal("zero-byte SILK input was accepted")
		}
		requireDirectoryEmpty(t, transcodeDir)
	})

	t.Run("truncated SILK", func(t *testing.T) {
		truncatedPath := filepath.Join(root, "truncated.ntsilk")
		// Removing one byte from this encoder's output leaves a truncated SILK
		// packet (not merely a missing optional container extension).
		if err := os.WriteFile(truncatedPath, validSILK[:len(validSILK)-1], 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := addon.GetDuration(ctx, truncatedPath); err == nil {
			t.Fatal("truncated SILK packet received a successful duration")
		}
		transcodeDir := filepath.Join(root, "truncated-transcode")
		if _, err := ConvertAudioBytes(ctx, validSILK[:len(validSILK)-1], "wav", AudioConvertOptions{Addon: addon, TempDir: transcodeDir}); err == nil {
			t.Fatal("truncated SILK packet was reported as a successful transcode")
		}
		requireDirectoryEmpty(t, transcodeDir)
	})

	t.Run("ffmpeg codec failure", func(t *testing.T) {
		badAddon := addon
		badAddon.NTSilkCodec = "definitely_missing_codec"
		convertDir := filepath.Join(root, "failed-convert")
		result, err := EncodeSilk(ctx, source, convertDir, badAddon)
		if err == nil || !strings.Contains(err.Error(), "definitely_missing_codec") {
			t.Fatalf("missing encoder error = %v, result %+v", err, result)
		}
		requireDirectoryEmpty(t, convertDir)
	})

	t.Run("canceled wrapper cleans staged files", func(t *testing.T) {
		canceled, cancel := context.WithCancel(context.Background())
		cancel()
		transcodeDir := filepath.Join(root, "canceled-transcode")
		_, err := ConvertAudioBytes(canceled, validSILK, "wav", AudioConvertOptions{Addon: addon, TempDir: transcodeDir})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled conversion error = %v", err)
		}
		requireDirectoryEmpty(t, transcodeDir)
	})
}

func TestExecFFmpegAddonRealProcessCancellation(t *testing.T) {
	addon := realNTSilkAddon(t)
	root := t.TempDir()
	source := filepath.Join(root, "paced.wav")
	writeSyntheticStereoWAV(t, source, 16_000, 20_000)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := addon.run(ctx, addon.FFmpegPath, "real ffmpeg cancellation", []string{
			"-v", "error", "-xerror", "-re", "-i", source,
			"-map", "0:a:0", "-vn", "-f", "null", "-",
		})
		done <- err
	}()
	select {
	case err := <-done:
		cancel()
		t.Fatalf("paced real ffmpeg completed before cancellation: %v", err)
	case <-time.After(100 * time.Millisecond):
		cancel()
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("real ffmpeg cancellation error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real ffmpeg did not exit after context cancellation")
	}
}
