package snowluma

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/wzaidev/gooq/protocol/ext"
	"github.com/wzaidev/gooq/wire"
)

const (
	PrivatePTTCommandID = 1007
	GroupPTTCommandID   = 1008
)

// WaveformDecoder is an optional native-codec boundary. It must decode the
// exact audio bytes being uploaded into a RIFF PCM WAV. File-based SILK encoding
// is separately available through PrepareFile and its injected SilkAddon.
type WaveformDecoder interface {
	DecodeWAV(context.Context, []byte) ([]byte, error)
}

type PTTInput struct {
	Audio          []byte // already QQ-encoded audio (normally SILK)
	Source         string
	FileID         string
	FileName       string
	FileSize       int64
	MD5Hex         string
	SHA1Hex        string
	Duration       uint32
	VoiceFormat    uint32
	NoByteFallback bool
}

type PreparedPTT struct {
	Body        MediaBody
	Hashes      MediaHashes
	FileName    string
	FileSize    int64
	Duration    uint32
	VoiceFormat uint32
	Waveform    []byte
	FastOnly    bool
}

type PTTService struct {
	Pipeline Pipeline
	Loader   Downloader
	Decoder  WaveformDecoder
	MaxBytes int64
}

func (s PTTService) Prepare(ctx context.Context, input PTTInput) (*PreparedPTT, error) {
	if input.NoByteFallback {
		if input.MD5Hex == "" || input.SHA1Hex == "" {
			return nil, errors.New("snowluma media: record fast-upload requires md5Hex + sha1Hex")
		}
		md5Sum, err := HexToBytes(input.MD5Hex)
		if err != nil {
			return nil, err
		}
		sha1Sum, err := HexToBytes(input.SHA1Hex)
		if err != nil {
			return nil, err
		}
		format := input.VoiceFormat
		if format == 0 {
			format = 1
		}
		name := input.FileName
		if name == "" {
			name = input.MD5Hex + ".amr"
		}
		return &PreparedPTT{
			Body: MediaBody{}, Hashes: MediaHashes{MD5: md5Sum, SHA1: sha1Sum, MD5Hex: input.MD5Hex, SHA1Hex: input.SHA1Hex},
			FileName: name, FileSize: input.FileSize, Duration: input.Duration, VoiceFormat: format, FastOnly: true,
		}, nil
	}
	audio := input.Audio
	if len(audio) == 0 {
		source := input.Source
		if source == "" {
			source = input.FileID
		}
		if source == "" {
			return nil, errors.New("snowluma media: record source is empty")
		}
		maxBytes := s.MaxBytes
		if maxBytes == 0 {
			maxBytes = ProcessDownloadSettings().MaxBytes
		}
		loaded, err := s.Loader.Load(ctx, source, "record", maxBytes)
		if err != nil {
			return nil, err
		}
		audio = loaded.Bytes
	}
	if len(audio) == 0 {
		return nil, errors.New("snowluma media: silk file is empty after conversion")
	}
	hashes := ComputeMediaHashes(audio)
	duration := input.Duration
	if duration == 0 {
		duration = 1
	}
	format := input.VoiceFormat
	if format == 0 {
		format = 1
	}
	prepared := &PreparedPTT{
		Body: MemoryBody(audio), Hashes: hashes, FileName: hashes.MD5Hex + ".amr", FileSize: int64(len(audio)),
		Duration: duration, VoiceFormat: format,
	}
	if s.Decoder != nil {
		wav, err := s.Decoder.DecodeWAV(ctx, append([]byte(nil), audio...))
		if err != nil {
			return nil, err
		}
		prepared.Waveform, err = WaveformFromWAV(wav)
		if err != nil {
			return nil, err
		}
	}
	return prepared, nil
}

// PTTFileOptions controls the additive file-preparation path without changing
// PTTService's existing fields or Prepare's already-encoded-byte contract.
type PTTFileOptions struct {
	Addon   SilkAddon
	TempDir string
}

// PrepareFile converts a local audio file to NT SILK when necessary and then
// uses the ordinary prepared-PTT path for hashing, metadata and waveform work.
// The returned duration always comes from ffprobe/the injected addon, not from
// file size. Since PreparedPTT owns memory bytes, its converted temporary is
// removed before this method returns; preparation and cleanup errors are joined.
func (s PTTService) PrepareFile(ctx context.Context, inputFile string, input PTTInput, options ...PTTFileOptions) (prepared *PreparedPTT, err error) {
	if len(options) > 1 {
		return nil, errors.New("snowluma media: multiple PTT file options")
	}
	var option PTTFileOptions
	if len(options) == 1 {
		option = options[0]
	}
	tempDir := option.TempDir
	if tempDir == "" {
		tempDir = DefaultPTTTempDir()
	}
	var encoded EncodeSilkResult
	if option.Addon == nil {
		encoded, err = EncodeSilk(ctx, inputFile, tempDir)
	} else {
		encoded, err = EncodeSilk(ctx, inputFile, tempDir, option.Addon)
	}
	if err != nil {
		return nil, err
	}
	defer func() {
		if cleanupErr := encoded.Cleanup(); cleanupErr != nil {
			prepared = nil
			err = errors.Join(err, fmt.Errorf("snowluma media: PTT temporary SILK cleanup: %w", cleanupErr))
		}
	}()
	audio, err := os.ReadFile(encoded.Path)
	if err != nil {
		return nil, err
	}
	input.Audio = audio
	input.Source = ""
	input.FileID = ""
	input.NoByteFallback = false
	input.Duration = encoded.Duration
	input.VoiceFormat = 1
	return s.Prepare(ctx, input)
}

func BuildPTTUpload(ptt *PreparedPTT, isGroup bool, target any) (ext.Ntv2UploadRequestParams, []MediaSubFileUpload, error) {
	if ptt == nil || ptt.FileSize < 0 {
		return ext.Ntv2UploadRequestParams{}, nil, errors.New("snowluma media: invalid prepared PTT")
	}
	command, oidbCommand, requestID, scene := int32(PrivatePTTCommandID), int32(0x126d), uint32(4), uint32(1)
	if isGroup {
		command, oidbCommand, requestID, scene = GroupPTTCommandID, 0x126e, 1, 2
	}
	pttExt := wire.Message{"bytesReserve": []byte{0x08, 0x00, 0x38, 0x00}, "bytesPbReserve": []byte{}}
	if isGroup {
		pttExt["bytesGeneralFlags"] = []byte{0x9a, 0x01, 0x07, 0xaa, 0x03, 0x04, 0x08, 0x08, 0x12, 0x00}
	}
	// Private bytesGeneralFlags must be absent, not present-but-empty: its
	// presence suppresses the receiver's waveform/progress rendering.
	if len(ptt.Waveform) != 0 {
		pttExt["waveform"] = ptt.Waveform
	}
	params := ext.Ntv2UploadRequestParams{
		OIDBCmd: oidbCommand, IsGroup: isGroup, TargetIDOrUID: target, RequestID: requestID, BusinessType: 3,
		UploadInfo:          []wire.Message{videoFileInfo(ptt.FileSize, ptt.Hashes.MD5Hex, ptt.Hashes.SHA1Hex, ptt.FileName, 3, 0, 0, ptt.VoiceFormat, 0, 0, ptt.Duration, 0, 0)},
		CompatQmsgSceneType: scene,
		ExtBizInfo: wire.Message{
			"pic": wire.Message{"textSummary": "Nya~"}, "video": wire.Message{"bytesPbReserve": []byte{}}, "ptt": pttExt,
		},
	}
	uploads := []MediaSubFileUpload{{
		CommandID: command, Body: ptt.Body, MD5: ptt.Hashes.MD5, SHA1Blocks: [][]byte{ptt.Hashes.SHA1},
		FastOnlyError: "record fast-upload not available (server requires bytes)",
	}}
	return params, uploads, nil
}

func (s PTTService) Upload(ctx context.Context, isGroup bool, target any, input PTTInput) (UploadResult, error) {
	ptt, err := s.Prepare(ctx, input)
	if err != nil {
		return UploadResult{}, err
	}
	return s.uploadPrepared(ctx, isGroup, target, ptt)
}

// UploadFile is the file-based counterpart of Upload. It adds real SILK
// conversion and measured duration without changing Upload's existing API.
func (s PTTService) UploadFile(ctx context.Context, isGroup bool, target any, inputFile string, input PTTInput, options ...PTTFileOptions) (UploadResult, error) {
	ptt, err := s.PrepareFile(ctx, inputFile, input, options...)
	if err != nil {
		return UploadResult{}, err
	}
	return s.uploadPrepared(ctx, isGroup, target, ptt)
}

func (s PTTService) uploadPrepared(ctx context.Context, isGroup bool, target any, ptt *PreparedPTT) (UploadResult, error) {
	params, uploads, err := BuildPTTUpload(ptt, isGroup, target)
	if err != nil {
		return UploadResult{}, err
	}
	upload, err := s.Pipeline.Run(ctx, params, uploads)
	if err != nil {
		return UploadResult{}, err
	}
	MergePTTWaveform(upload, ptt.Waveform)
	encoded, err := FinalizeMediaMsgInfo(upload)
	if err != nil {
		return UploadResult{}, err
	}
	return newUploadResult(encoded, upload, ptt.Hashes.MD5Hex, ptt.Hashes.SHA1Hex, ptt.FileName, ptt.FileSize, 0, 0, ptt.Duration, ptt.VoiceFormat, nil), nil
}
