package snowluma

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/protocol/ext"
	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type requesterFunc func(context.Context, ext.Ntv2UploadRequestParams) (wire.Message, error)

func (f requesterFunc) RequestUpload(ctx context.Context, params ext.Ntv2UploadRequestParams) (wire.Message, error) {
	return f(ctx, params)
}

type recordingHighway struct {
	requests []StrictHighwayRequest
	err      error
}

func (u *recordingHighway) UploadHighway(_ context.Context, request StrictHighwayRequest) error {
	u.requests = append(u.requests, request)
	return u.err
}

func TestBuildVideoUploadCommandsDimensionsAndThumbnailIndices(t *testing.T) {
	video, err := prepareVideoFingerprint(VideoInput{
		MD5Hex: strings.Repeat("aa", 16), SHA1Hex: strings.Repeat("bb", 20), FileSize: 4096,
		Width: 320, Height: 240, Duration: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		group                 bool
		mainCmd, thumbCmd     int32
		oidb                  int32
		mainWidth, mainHeight uint32
	}{
		{group: true, mainCmd: GroupVideoCommandID, thumbCmd: GroupVideoThumbCommandID, oidb: 0x11ea, mainWidth: 320, mainHeight: 240},
		{group: false, mainCmd: PrivateVideoCommandID, thumbCmd: PrivateVideoThumbCommandID, oidb: 0x11e9, mainWidth: 0, mainHeight: 0},
	} {
		params, uploads, err := BuildVideoUpload(video, test.group, 12345)
		if err != nil {
			t.Fatal(err)
		}
		if params.OIDBCmd != test.oidb || uploads[0].CommandID != test.mainCmd || uploads[1].CommandID != test.thumbCmd {
			t.Fatalf("wrong commands: params=%#v uploads=%#v", params, uploads)
		}
		mainInfo := messageField(params.UploadInfo[0], "fileInfo")
		thumbInfo := messageField(params.UploadInfo[1], "fileInfo")
		if uint32Field(mainInfo, "width") != test.mainWidth || uint32Field(mainInfo, "height") != test.mainHeight {
			t.Fatalf("main dimensions %dx%d", uint32Field(mainInfo, "width"), uint32Field(mainInfo, "height"))
		}
		if uint32Field(thumbInfo, "width") != FallbackCoverWidth || uint32Field(thumbInfo, "height") != FallbackCoverHeight {
			t.Fatal("cover did not retain its independent fallback dimensions")
		}
		if uploads[0].SubFileInfoSource != nil || uploads[1].SubFileInfoSource == nil || *uploads[1].SubFileInfoSource != 0 || uploads[1].SubFileInfoIndex != 1 {
			t.Fatal("thumbnail must read subFileInfos[0] and use subFileInfoIdx=1")
		}
	}
}

func TestVideoFallbackDimensionsAndIndependentCustomCover(t *testing.T) {
	noDimensions, err := prepareVideoFingerprint(VideoInput{MD5Hex: "aa", SHA1Hex: "bb"})
	if err != nil {
		t.Fatal(err)
	}
	if noDimensions.Width != FallbackCoverWidth || noDimensions.Height != FallbackCoverHeight || noDimensions.Duration != 1 {
		t.Fatalf("bad fingerprint fallbacks: %#v", noDimensions)
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewNRGBA(image.Rect(0, 0, 17, 9))); err != nil {
		t.Fatal(err)
	}
	cover := makeThumbnail(encoded.Bytes(), 17, 9)
	noDimensions.Thumb = cover
	params, _, err := BuildVideoUpload(noDimensions, true, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := uint32Field(messageField(params.UploadInfo[1], "fileInfo"), "width"); got != 17 {
		t.Fatalf("cover width %d, want 17 (not video width %d)", got, noDimensions.Width)
	}
	format := DetectImageFormat(FallbackCover())
	if format.Width != FallbackCoverWidth || format.Height != FallbackCoverHeight {
		t.Fatalf("fallback cover content is %dx%d", format.Width, format.Height)
	}
}

func TestVideoPipelineUsesBlockStatesAndStrictUploader(t *testing.T) {
	data := deterministicBytes(VideoSHA1BlockSize)
	hashes := ComputeMediaHashes(data)
	video := &PreparedVideo{
		Body: MemoryBody(data), Hashes: hashes, FileSize: int64(len(data)), Width: 16, Height: 9, Duration: 2,
		Thumb: makeThumbnail(FallbackCover(), FallbackCoverWidth, FallbackCoverHeight),
	}
	params, uploads, err := BuildVideoUpload(video, true, 42)
	if err != nil {
		t.Fatal(err)
	}
	response := wire.Message{
		"uKey": "main-key", "ipv4s": []wire.Message{{"outIp": uint32(0x0100007f), "outPort": uint32(8080)}},
		"subFileInfos": []wire.Message{{"uKey": "cover-key"}},
		"msgInfo": wire.Message{"msgInfoBody": []wire.Message{
			{"index": wire.Message{"fileUuid": "main-uuid"}},
			{"index": wire.Message{"fileUuid": "cover-uuid"}},
		}},
	}
	highway := &recordingHighway{}
	pipeline := Pipeline{Requester: requesterFunc(func(context.Context, ext.Ntv2UploadRequestParams) (wire.Message, error) {
		return response, nil
	}), Highway: highway, RandomID: func() uint64 { return 7 }}
	if _, err := pipeline.Run(context.Background(), params, uploads); err != nil {
		t.Fatal(err)
	}
	if len(highway.requests) != 2 || highway.requests[0].CommandID != GroupVideoCommandID || highway.requests[1].CommandID != GroupVideoThumbCommandID {
		t.Fatalf("unexpected Highway calls: %#v", highway.requests)
	}
	mainExtend, err := wire.Unmarshal(proton.HighwayNTV2RichMediaHighwayExtSchema, highway.requests[0].ExtendInfo)
	if err != nil {
		t.Fatal(err)
	}
	hash := messageField(mainExtend, "hash")
	rawStates, ok := hash["fileSha1"].([][]byte)
	if !ok || len(rawStates) != 2 || !bytes.Equal(rawStates[0], hashes.SHA1Blocks[0]) || !bytes.Equal(rawStates[1], hashes.SHA1) {
		t.Fatalf("main extend SHA1 states are wrong: %#v", hash["fileSha1"])
	}
	coverExtend, err := wire.Unmarshal(proton.HighwayNTV2RichMediaHighwayExtSchema, highway.requests[1].ExtendInfo)
	if err != nil {
		t.Fatal(err)
	}
	if got := stringField(coverExtend, "fileUuid"); got != "cover-uuid" {
		t.Fatalf("cover extend UUID %q", got)
	}
}

func TestVideoPipelineNeverFakesMissingBytesOrFailedHighway(t *testing.T) {
	fingerprint, err := prepareVideoFingerprint(VideoInput{MD5Hex: "aa", SHA1Hex: "bb", FileSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	params, uploads, err := BuildVideoUpload(fingerprint, false, "uid")
	if err != nil {
		t.Fatal(err)
	}
	response := wire.Message{"uKey": "required", "msgInfo": wire.Message{"msgInfoBody": []wire.Message{{"index": wire.Message{}}}}}
	pipeline := Pipeline{Requester: requesterFunc(func(context.Context, ext.Ntv2UploadRequestParams) (wire.Message, error) {
		return response, nil
	}), Highway: &recordingHighway{}}
	if _, err := pipeline.Run(context.Background(), params, uploads); err == nil || !strings.Contains(err.Error(), "server requires bytes") {
		t.Fatalf("fast-only missing bytes became success: %v", err)
	}

	fingerprint.Body = MemoryBody([]byte{1})
	highway := &recordingHighway{err: errors.New("ACK mismatch")}
	pipeline.Highway = highway
	params, uploads, _ = BuildVideoUpload(fingerprint, false, "uid")
	if _, err := pipeline.Run(context.Background(), params, uploads); err == nil || !strings.Contains(err.Error(), "ACK mismatch") {
		t.Fatalf("Highway failure became success: %v", err)
	}
}

func TestVideoOversizeFallbackMetadata(t *testing.T) {
	input := VideoInput{Source: "video.mp4", FileSize: MaxVideoSize + 1, MD5Hex: "md5", SHA1Hex: "sha1"}
	service := VideoService{}
	_, err := service.Prepare(context.Background(), input)
	var tooLarge *VideoTooLargeError
	if !errors.As(err, &tooLarge) {
		t.Fatalf("got %v, want VideoTooLargeError", err)
	}
	if tooLarge.Metadata.FileName != "video.mp4" || tooLarge.Metadata.FileSize != MaxVideoSize+1 || tooLarge.Metadata.MD5Hex != "md5" {
		t.Fatalf("bad file fallback metadata: %#v", tooLarge.Metadata)
	}
	if _, err := (VideoInput{FileSize: MaxVideoSize + 1}).FallbackFileMetadata(); err == nil {
		t.Fatal("fingerprint-only oversize fallback must not pretend to have a source")
	}
}
