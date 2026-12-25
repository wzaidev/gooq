package snowluma

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/wzaidev/gooq/protocol/ext"
	"github.com/wzaidev/gooq/wire"
)

const (
	PrivateVideoCommandID            = 1001
	PrivateVideoThumbCommandID       = 1002
	GroupVideoCommandID              = 1005
	GroupVideoThumbCommandID         = 1006
	MaxVideoSize               int64 = 1536 * 1024 * 1024
)

// Thumbnail is a real cover and its own dimensions, which need not match the
// main video's dimensions (for example, a downscaled 1080p cover for 4K video).
type Thumbnail struct {
	Bytes   []byte
	MD5     []byte
	SHA1    []byte
	MD5Hex  string
	SHA1Hex string
	Width   uint32
	Height  uint32
}

// VideoMetadata is returned by an optional pure-protocol caller/probe. Cover is
// an encoded image, not raw pixels.
type VideoMetadata struct {
	Width    uint32
	Height   uint32
	Duration uint32
	Cover    []byte
}

type VideoProbe interface {
	ProbeVideo(context.Context, string) (VideoMetadata, error)
}

// VideoInput accepts either real bytes (Source/FileID) or a fingerprint-only
// fast upload. Native video probing is optional; without it, supplied metadata
// and a real fallback cover are used.
type VideoInput struct {
	Source         string
	FileID         string
	FileName       string
	FileSize       int64
	FileHash       string
	MD5Hex         string
	SHA1Hex        string
	Width          uint32
	Height         uint32
	Duration       uint32
	VideoFormat    uint32
	NoByteFallback bool
	ThumbSource    string
	Cover          []byte
}

// FileFallbackMetadata preserves the fields needed by the ordinary file
// pipeline when a video exceeds MaxVideoSize.
type FileFallbackMetadata struct {
	Source   string
	FileID   string
	FileName string
	FileSize int64
	FileHash string
	MD5Hex   string
	SHA1Hex  string
}

// VideoTooLargeError is a routing signal, not a fake upload result. Metadata is
// ready for the caller's file-upload path and Cause retains the transport/size
// failure when the oversize was discovered while staging a remote source.
type VideoTooLargeError struct {
	Size     int64
	Metadata FileFallbackMetadata
	Cause    error
}

func (e *VideoTooLargeError) Error() string {
	if e.Size > 0 {
		return fmt.Sprintf("snowluma media: video size %d exceeds %d; fallback to file upload", e.Size, MaxVideoSize)
	}
	return fmt.Sprintf("snowluma media: video exceeds %d; fallback to file upload", MaxVideoSize)
}
func (e *VideoTooLargeError) Unwrap() error { return e.Cause }

// FallbackFileMetadata builds SnowLuma's video->file element metadata. A
// fingerprint alone is insufficient because the file pipeline still needs a
// readable source or an existing file ID.
func (input VideoInput) FallbackFileMetadata() (FileFallbackMetadata, error) {
	if input.Source == "" && input.FileID == "" {
		return FileFallbackMetadata{}, errors.New("snowluma media: oversized video fallback requires a file/url source; a fingerprint alone cannot enter the file upload pipeline")
	}
	name := input.FileName
	if name == "" {
		name = "video.mp4"
	}
	return FileFallbackMetadata{
		Source: input.Source, FileID: input.FileID, FileName: name, FileSize: input.FileSize,
		FileHash: input.FileHash, MD5Hex: input.MD5Hex, SHA1Hex: input.SHA1Hex,
	}, nil
}

// VideoSourceSize prefers an explicitly cached positive size, then checks a
// local source. Remote and inline sources with no cached size return known=false.
func VideoSourceSize(input VideoInput) (size int64, known bool) {
	if input.FileSize > 0 {
		return input.FileSize, true
	}
	source := input.Source
	if source == "" {
		source = input.FileID
	}
	if source == "" {
		return 0, false
	}
	kind, err := ClassifySource(source)
	if err != nil || kind == SourceHTTP || kind == SourceBase64 {
		return 0, false
	}
	path, err := ResolveLocalFilePath(source)
	if err != nil {
		return 0, false
	}
	stat, err := os.Stat(path)
	if err != nil || !stat.Mode().IsRegular() {
		return 0, false
	}
	return stat.Size(), true
}

func VideoNeedsFileFallback(input VideoInput, sizeError bool) bool {
	if size, known := VideoSourceSize(input); known {
		return size > MaxVideoSize
	}
	return sizeError
}

// PreparedVideo owns an optional staged file. Cleanup must be called after the
// strict uploader has drained all reads.
type PreparedVideo struct {
	Body        MediaBody
	Hashes      MediaHashes
	FileName    string
	FileSize    int64
	Width       uint32
	Height      uint32
	Duration    uint32
	VideoFormat uint32
	Thumb       Thumbnail
	FastOnly    bool
	Concurrency int
	Warnings    []error

	staged *StagedSource
	guard  *videoFileGuard
}

func (p *PreparedVideo) Cleanup() {
	if p != nil && p.staged != nil {
		p.staged.Cleanup()
	}
}

type videoFileGuard struct {
	size    int64
	modTime time.Time
}

type VideoService struct {
	Pipeline    Pipeline
	Stager      *Stager
	Probe       VideoProbe
	Concurrency int
}

// Prepare stages and stream-hashes real video bytes, or validates a cached
// fingerprint. It never silently routes oversize input to a fake video result.
func (s VideoService) Prepare(ctx context.Context, input VideoInput) (*PreparedVideo, error) {
	if size, known := VideoSourceSize(input); known && size > MaxVideoSize {
		metadata, err := input.FallbackFileMetadata()
		if err != nil {
			return nil, err
		}
		metadata.FileSize = size
		return nil, &VideoTooLargeError{Size: size, Metadata: metadata}
	}
	if input.NoByteFallback {
		return prepareVideoFingerprint(input)
	}
	source := input.Source
	if source == "" {
		source = input.FileID
	}
	if source == "" {
		return nil, errors.New("snowluma media: video source is empty")
	}
	stager := s.Stager
	if stager == nil {
		stager = NewStager("")
	}
	staged, err := stager.Stage(ctx, source, MaxVideoSize)
	if err != nil {
		var tooLarge *SourceTooLargeError
		if errors.As(err, &tooLarge) {
			metadata, metadataErr := input.FallbackFileMetadata()
			if metadataErr != nil {
				return nil, errors.Join(err, metadataErr)
			}
			if tooLarge.Size > 0 {
				metadata.FileSize = tooLarge.Size
			}
			return nil, &VideoTooLargeError{Size: tooLarge.Size, Metadata: metadata, Cause: err}
		}
		return nil, err
	}
	prepared := &PreparedVideo{staged: staged, Concurrency: s.Concurrency}
	fail := func(err error) (*PreparedVideo, error) {
		staged.Cleanup()
		return nil, err
	}
	if staged.FileSize == 0 {
		return fail(errors.New("snowluma media: video file is empty"))
	}
	stat, err := os.Stat(staged.FilePath)
	if err != nil {
		return fail(err)
	}
	prepared.guard = &videoFileGuard{size: stat.Size(), modTime: stat.ModTime()}
	hashes, err := HashVideoFile(staged.FilePath)
	if err != nil {
		return fail(err)
	}
	prepared.Body = FileBody(staged.FilePath, staged.FileSize)
	prepared.Hashes = hashes
	prepared.FileSize = staged.FileSize
	prepared.FileName = input.FileName
	if prepared.FileName == "" {
		prepared.FileName = staged.FileName
	}
	if prepared.FileName == "" {
		prepared.FileName = hashes.MD5Hex + ".mp4"
	}
	prepared.Width, prepared.Height, prepared.Duration = input.Width, input.Height, input.Duration

	var probed VideoMetadata
	if s.Probe != nil {
		probed, err = s.Probe.ProbeVideo(ctx, staged.FilePath)
		if err != nil {
			prepared.Warnings = append(prepared.Warnings, fmt.Errorf("video probe failed: %w", err))
		} else {
			if prepared.Width == 0 {
				prepared.Width = probed.Width
			}
			if prepared.Height == 0 {
				prepared.Height = probed.Height
			}
			if prepared.Duration == 0 {
				prepared.Duration = probed.Duration
			}
		}
	}
	cover := input.Cover
	if len(cover) == 0 && input.ThumbSource != "" {
		loaded, loadErr := stager.Downloader.Load(ctx, input.ThumbSource, "video thumbnail", ProcessDownloadSettings().MaxBytes)
		if loadErr != nil {
			prepared.Warnings = append(prepared.Warnings, loadErr)
		} else {
			cover = loaded.Bytes
		}
	}
	if len(cover) == 0 && len(probed.Cover) != 0 {
		cover = probed.Cover
	}
	if len(cover) == 0 {
		cover = FallbackCover()
	}
	format := DetectImageFormat(cover)
	if prepared.Width == 0 {
		prepared.Width = format.Width
	}
	if prepared.Height == 0 {
		prepared.Height = format.Height
	}
	if prepared.Width == 0 {
		prepared.Width = 1
	}
	if prepared.Height == 0 {
		prepared.Height = 1
	}
	if prepared.Duration == 0 {
		prepared.Duration = 1
	}
	thumbWidth, thumbHeight := format.Width, format.Height
	if thumbWidth == 0 {
		thumbWidth = prepared.Width
	}
	if thumbHeight == 0 {
		thumbHeight = prepared.Height
	}
	prepared.Thumb = makeThumbnail(cover, thumbWidth, thumbHeight)
	return prepared, nil
}

func prepareVideoFingerprint(input VideoInput) (*PreparedVideo, error) {
	if input.MD5Hex == "" || input.SHA1Hex == "" {
		return nil, errors.New("snowluma media: video fast-upload requires md5Hex + sha1Hex")
	}
	md5Sum, err := HexToBytes(input.MD5Hex)
	if err != nil {
		return nil, err
	}
	sha1Sum, err := HexToBytes(input.SHA1Hex)
	if err != nil {
		return nil, err
	}
	width, height, duration := input.Width, input.Height, input.Duration
	if width == 0 {
		width = FallbackCoverWidth
	}
	if height == 0 {
		height = FallbackCoverHeight
	}
	if duration == 0 {
		duration = 1
	}
	name := input.FileName
	if name == "" {
		name = input.MD5Hex + ".mp4"
	}
	return &PreparedVideo{
		Body: MediaBody{}, Hashes: MediaHashes{MD5: md5Sum, SHA1: sha1Sum, MD5Hex: input.MD5Hex, SHA1Hex: input.SHA1Hex, SHA1Blocks: [][]byte{}},
		FileName: name, FileSize: input.FileSize, Width: width, Height: height, Duration: duration,
		VideoFormat: input.VideoFormat, Thumb: makeThumbnail(FallbackCover(), FallbackCoverWidth, FallbackCoverHeight), FastOnly: true,
	}, nil
}

func makeThumbnail(data []byte, width, height uint32) Thumbnail {
	hashes := ComputeMediaHashes(data)
	return Thumbnail{
		Bytes: append([]byte(nil), data...), MD5: hashes.MD5, SHA1: hashes.SHA1,
		MD5Hex: hashes.MD5Hex, SHA1Hex: hashes.SHA1Hex, Width: width, Height: height,
	}
}

// BuildVideoUpload constructs the exact SnowLuma two-sub-file request. The
// thumbnail reads subFileInfos[0] but uses Highway subFileInfoIdx=1; these two
// indices are deliberately not conflated.
func BuildVideoUpload(video *PreparedVideo, isGroup bool, target any) (ext.Ntv2UploadRequestParams, []MediaSubFileUpload, error) {
	if video == nil || video.Thumb.Bytes == nil || video.FileSize < 0 || video.FileSize > MaxVideoSize {
		return ext.Ntv2UploadRequestParams{}, nil, errors.New("snowluma media: invalid prepared video")
	}
	concurrency := video.Concurrency
	if concurrency == 0 {
		concurrency = GetVideoUploadConcurrency()
	}
	if _, err := ValidateUploadConcurrency(concurrency); err != nil {
		return ext.Ntv2UploadRequestParams{}, nil, err
	}
	mainCommand, thumbCommand, oidbCommand := int32(PrivateVideoCommandID), int32(PrivateVideoThumbCommandID), int32(0x11e9)
	if isGroup {
		mainCommand, thumbCommand, oidbCommand = GroupVideoCommandID, GroupVideoThumbCommandID, 0x11ea
	}
	width, height := uint32(0), uint32(0)
	if isGroup {
		width, height = video.Width, video.Height
	}
	uploadInfo := []wire.Message{
		videoFileInfo(video.FileSize, video.Hashes.MD5Hex, video.Hashes.SHA1Hex, "nya.mp4", 2, 0, video.VideoFormat, 0, width, height, video.Duration, 0, 0),
		videoFileInfo(int64(len(video.Thumb.Bytes)), video.Thumb.MD5Hex, video.Thumb.SHA1Hex, "nya.jpg", 1, 0, 0, 0, video.Thumb.Width, video.Thumb.Height, 0, 0, 100),
	}
	params := ext.Ntv2UploadRequestParams{
		OIDBCmd: oidbCommand, IsGroup: isGroup, TargetIDOrUID: target, RequestID: 3, BusinessType: 2,
		UploadInfo: uploadInfo, CompatQmsgSceneType: 2,
		ExtBizInfo: wire.Message{
			"pic":   wire.Message{"bizType": uint32(0), "textSummary": "Nya~"},
			"video": wire.Message{"bytesPbReserve": []byte{0x80, 0x01, 0x00}},
			"ptt":   wire.Message{"bytesPbReserve": []byte{}, "bytesReserve": []byte{}, "bytesGeneralFlags": []byte{}},
		},
	}
	thumbSource := 0
	uploads := []MediaSubFileUpload{
		{CommandID: mainCommand, Body: video.Body, MD5: video.Hashes.MD5, SHA1Blocks: video.Hashes.SHA1Blocks, SubFileInfoIndex: 0, FastOnlyError: "video fast-upload not available (server requires bytes)", Concurrency: concurrency},
		{SubFileInfoSource: &thumbSource, CommandID: thumbCommand, Body: MemoryBody(video.Thumb.Bytes), MD5: video.Thumb.MD5, SHA1Blocks: [][]byte{video.Thumb.SHA1}, SubFileInfoIndex: 1},
	}
	return params, uploads, nil
}

func videoFileInfo(size int64, md5Hex, sha1Hex, name string, kind, picFormat, videoFormat, voiceFormat, width, height, duration, original, subFileType uint32) wire.Message {
	return wire.Message{
		"fileInfo": wire.Message{
			"fileSize": uint32(size), "fileHash": md5Hex, "fileSha1": sha1Hex, "fileName": name,
			"type":  wire.Message{"type": kind, "picFormat": picFormat, "videoFormat": videoFormat, "voiceFormat": voiceFormat},
			"width": width, "height": height, "time": duration, "original": original,
		},
		"subFileType": subFileType,
	}
}

func (s VideoService) Upload(ctx context.Context, isGroup bool, target any, input VideoInput) (UploadResult, error) {
	video, err := s.Prepare(ctx, input)
	if err != nil {
		return UploadResult{}, err
	}
	defer video.Cleanup()
	if video.guard != nil {
		stat, err := os.Stat(video.Body.FilePath)
		if err != nil {
			return UploadResult{}, err
		}
		if stat.Size() != video.guard.size || !stat.ModTime().Equal(video.guard.modTime) {
			return UploadResult{}, errors.New("snowluma media: video source changed during send (mutated between hashing and upload)")
		}
	}
	video.Concurrency = s.Concurrency
	params, uploads, err := BuildVideoUpload(video, isGroup, target)
	if err != nil {
		return UploadResult{}, err
	}
	upload, err := s.Pipeline.Run(ctx, params, uploads)
	if err != nil {
		return UploadResult{}, err
	}
	encoded, err := FinalizeMediaMsgInfo(upload)
	if err != nil {
		return UploadResult{}, err
	}
	return newUploadResult(encoded, upload, video.Hashes.MD5Hex, video.Hashes.SHA1Hex, "nya.mp4", video.FileSize, video.Width, video.Height, video.Duration, 0, video.Warnings), nil
}
