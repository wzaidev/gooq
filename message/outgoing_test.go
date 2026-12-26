package message

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestBuildTextAndMentionWire(t *testing.T) {
	uin := int64(10086)
	var resolvedUIN int64
	segments, err := BuildElements(context.Background(), []OutgoingSegment{
		OutgoingText{Text: "hello"}, OutgoingMention{Name: "全体成员"}, OutgoingMention{UIN: &uin, Name: "Alice"},
	}, BuildOptions{
		Scene: MessageSceneGroup,
		UIDResolver: UIDResolverFunc(func(_ context.Context, uin int64) (string, error) {
			resolvedUIN = uin
			return "uid-alice", nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) != 3 || resolvedUIN != uin {
		t.Fatalf("built = %#v, resolved = %d", segments, resolvedUIN)
	}
	for index, want := range []string{
		"0a0f0a0568656c6c6f1a0022005a006200",
		"0a190a0d40e585a8e4bd93e68890e591981a0022005a0062021801",
	} {
		encoded, err := MarshalElement(segments[index])
		if err != nil {
			t.Fatal(err)
		}
		if got := hex.EncodeToString(encoded); got != want {
			t.Fatalf("element %d wire = %s, want %s", index, got, want)
		}
	}
	if got := stringField(childMessage(roundTripElement(t, segments[0]), "text"), "textMsg"); got != "hello" {
		t.Fatalf("text = %q", got)
	}
	for index, want := range []struct {
		text   string
		atType int32
		uin    int64
		uid    string
	}{
		{"@全体成员", 1, 0, ""}, {"@Alice", 2, uin, "uid-alice"},
	} {
		text := childMessage(roundTripElement(t, segments[index+1]), "text")
		reserve, err := wire.Unmarshal(schemas.MessageExtraTextResvAttrSchema, bytesField(text, "pbReserve"))
		if err != nil {
			t.Fatal(err)
		}
		if stringField(text, "textMsg") != want.text || int32Field(reserve, "atType") != want.atType ||
			int64Field(reserve, "atMemberUin") != want.uin || stringField(reserve, "atMemberUid") != want.uid {
			t.Fatalf("mention %d text=%+v reserve=%+v", index, text, reserve)
		}
	}
	_, err = BuildElements(context.Background(), []OutgoingSegment{OutgoingMention{UIN: &uin, Name: "Alice"}}, BuildOptions{})
	if !errors.Is(err, ErrUIDResolverRequired) || !IsDependencyError(err) {
		t.Fatalf("missing UID resolver error = %v", err)
	}
}

func TestBuildFaceVariants(t *testing.T) {
	details := map[string]BotFaceDetail{
		"5":   {QDes: "/big", AniStickerType: 2, AniStickerPackId: 11, AniStickerId: 12},
		"260": {QDes: "/small", AniStickerType: 3},
	}
	segments, err := BuildElements(context.Background(), []OutgoingSegment{
		OutgoingFace{FaceID: 14}, OutgoingFace{FaceID: 260}, OutgoingFace{FaceID: 5, IsLarge: true},
	}, BuildOptions{Scene: MessageSceneGroup, FaceDetails: details})
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) != 3 || int32Field(childMessage(roundTripElement(t, segments[0]), "face"), "index") != 14 {
		t.Fatalf("normal face = %#v", segments)
	}
	smallCommon := childMessage(roundTripElement(t, segments[1]), "commonElem")
	if int32Field(smallCommon, "serviceType") != 33 || int32Field(smallCommon, "businessType") != 3 {
		t.Fatalf("small common = %+v", smallCommon)
	}
	small, err := wire.Unmarshal(schemas.MessageExtraQSmallFaceExtraSchema, bytesField(smallCommon, "pbElem"))
	if err != nil || int32Field(small, "faceId") != 260 || stringField(small, "text") != "/small" {
		t.Fatalf("small payload = %+v, %v", small, err)
	}
	bigCommon := childMessage(roundTripElement(t, segments[2]), "commonElem")
	big, err := wire.Unmarshal(schemas.MessageExtraQBigFaceExtraSchema, bytesField(bigCommon, "pbElem"))
	if err != nil || int32Field(bigCommon, "serviceType") != 37 || int32Field(big, "faceId") != 5 ||
		stringField(big, "aniStickerPackId") != "11" || stringField(big, "aniStickerId") != "12" || stringField(big, "preview") != "/big" {
		t.Fatalf("big payload = %+v, %v", big, err)
	}
	_, err = BuildElements(context.Background(), []OutgoingSegment{OutgoingFace{FaceID: 260}}, BuildOptions{})
	if err == nil || !strings.Contains(err.Error(), "260") {
		t.Fatalf("missing face detail error = %v", err)
	}
}

func TestBuildReplyFriendAndGroup(t *testing.T) {
	raw := commonMessageWithElements(pushMsgGroupMessage,
		wire.Message{"text": wire.Message{"textMsg": "original"}},
		wire.Message{"srcMsg": wire.Message{"senderUin": int64(1)}},
		wire.Message{"commonElem": wire.Message{"serviceType": int32(38), "pbElem": []byte{1}}},
	)
	replied := &BotIncomingMessage{
		Sequence: 99, ClientSequence: 77, Timestamp: 1234, SenderUIN: 10086, SenderUID: "uid-sender",
		MessageUID: 999999999999, raw: raw,
	}
	resolver := ReplyResolverFunc(func(_ context.Context, request ReplyRequest) (*BotIncomingMessage, error) {
		if request.Sequence != 99 {
			t.Fatalf("reply request = %+v", request)
		}
		return replied, nil
	})
	friend, err := BuildElements(context.Background(), []OutgoingSegment{OutgoingReply{Sequence: 99}}, BuildOptions{
		Scene: MessageSceneFriend, ReplyResolver: resolver,
	})
	if err != nil || len(friend) != 1 {
		t.Fatalf("friend reply = %#v, %v", friend, err)
	}
	friendSource := childMessage(roundTripElement(t, friend[0]), "srcMsg")
	if got := int64Values(friendSource, "origSeqs"); !reflect.DeepEqual(got, []int64{77}) {
		t.Fatalf("friend origSeqs = %v", got)
	}
	if len(childMessages(friendSource, "elems")) != 1 || int64Field(friendSource, "senderUin") != 10086 {
		t.Fatalf("friend source = %+v", friendSource)
	}
	reserve, err := wire.Unmarshal(schemas.MessageExtraSourceMsgResvAttrSchema, bytesField(friendSource, "pbReserve"))
	if err != nil || int64Field(reserve, "sourceMsgId") != 999999999999 || stringField(reserve, "senderUid") != "uid-sender" {
		t.Fatalf("reply reserve = %+v, %v", reserve, err)
	}

	group, err := BuildElements(context.Background(), []OutgoingSegment{OutgoingReply{Sequence: 99}}, BuildOptions{
		Scene: MessageSceneGroup, ReplyResolver: resolver,
	})
	if err != nil || len(group) != 3 {
		t.Fatalf("group reply = %#v, %v", group, err)
	}
	if got := int64Values(childMessage(group[0], "srcMsg"), "origSeqs"); !reflect.DeepEqual(got, []int64{99}) {
		t.Fatalf("group origSeqs = %v", got)
	}
	if stringField(childMessage(group[1], "text"), "textMsg") != "@10086" || stringField(childMessage(group[2], "text"), "textMsg") != " " {
		t.Fatalf("group reply compatibility = %#v", group)
	}
	_, err = BuildElements(context.Background(), []OutgoingSegment{OutgoingReply{Sequence: 99}}, BuildOptions{})
	if !errors.Is(err, ErrReplyResolverRequired) {
		t.Fatalf("missing reply resolver = %v", err)
	}
	withoutTarget, err := BuildElements(context.Background(), []OutgoingSegment{
		OutgoingText{Text: "before"}, OutgoingReply{Sequence: 404}, OutgoingText{Text: "after"},
	}, BuildOptions{
		Scene: MessageSceneGroup, ReplyResolver: ReplyResolverFunc(func(context.Context, ReplyRequest) (*BotIncomingMessage, error) {
			return nil, nil
		}),
	})
	if err != nil || len(withoutTarget) != 2 ||
		stringField(childMessage(withoutTarget[0], "text"), "textMsg") != "before" ||
		stringField(childMessage(withoutTarget[1], "text"), "textMsg") != "after" {
		t.Fatalf("missing reply target should omit only the reply: %#v, %v", withoutTarget, err)
	}
	lookupFailure := errors.New("history lookup failed")
	withoutTarget, err = BuildElements(context.Background(), []OutgoingSegment{
		OutgoingText{Text: "before"}, OutgoingReply{Sequence: 404}, OutgoingText{Text: "after"},
	}, BuildOptions{
		Scene: MessageSceneGroup, ReplyResolver: ReplyResolverFunc(func(context.Context, ReplyRequest) (*BotIncomingMessage, error) {
			return nil, lookupFailure
		}),
	})
	if !errors.Is(err, lookupFailure) || withoutTarget != nil {
		t.Fatalf("reply resolver failure = %#v, %v", withoutTarget, err)
	}
}

func TestBuildReplySourceEmptyBytesGoldenWire(t *testing.T) {
	elems, err := BuildElements(context.Background(), []OutgoingSegment{OutgoingReply{Sequence: 9}}, BuildOptions{
		Scene: MessageSceneFriend,
		ReplyResolver: ReplyResolverFunc(func(context.Context, ReplyRequest) (*BotIncomingMessage, error) {
			return &BotIncomingMessage{
				ClientSequence: 3, SenderUIN: 1, Timestamp: 2, MessageUID: 4,
				raw: wire.Message{"messageBody": wire.Message{"richText": wire.Message{}}},
			}, nil
		}),
	})
	if err != nil || len(elems) != 1 {
		t.Fatalf("reply = %#v, %v", elems, err)
	}
	encoded, err := MarshalElement(elems[0])
	if err != nil {
		t.Fatal(err)
	}
	const want = "ea02110a0103100118023a004204080210045a00"
	if got := hex.EncodeToString(encoded); got != want {
		t.Fatalf("reply source wire = %s, want %s", got, want)
	}
}

type fakeMediaUploader struct {
	imageRequest  ImageUploadRequest
	recordRequest RecordUploadRequest
	videoRequest  VideoUploadRequest
	result        MediaUploadResult
	err           error
}

func (f *fakeMediaUploader) UploadImage(_ context.Context, request ImageUploadRequest) (MediaUploadResult, error) {
	f.imageRequest = request
	return f.result, f.err
}
func (f *fakeMediaUploader) UploadRecord(_ context.Context, request RecordUploadRequest) (MediaUploadResult, error) {
	f.recordRequest = request
	return f.result, f.err
}
func (f *fakeMediaUploader) UploadVideo(_ context.Context, request VideoUploadRequest) (MediaUploadResult, error) {
	f.videoRequest = request
	return f.result, f.err
}

func TestBuildImageRecordAndVideoThroughUploader(t *testing.T) {
	uploader := &fakeMediaUploader{result: MediaUploadResult{MsgInfoBuf: []byte{0x0a, 0}, CompatQMsg: []byte{9, 8, 7}}}
	image, err := BuildElements(context.Background(), []OutgoingSegment{OutgoingImage{
		Raw: NewBytesMediaSource([]byte("abc")), Format: ImageFormatPNG, Width: 11, Height: 22,
		SubType: ImageSubTypeSticker, Summary: "[动画表情]",
	}}, BuildOptions{Scene: MessageSceneGroup, PeerUIN: 30003, MediaUploader: uploader})
	if err != nil || len(image) != 2 {
		t.Fatalf("image = %#v, %v", image, err)
	}
	request := uploader.imageRequest
	md5Sum := md5.Sum([]byte("abc"))
	if request.ImageSize != 3 || request.ImageMD5 != hex.EncodeToString(md5Sum[:]) || request.ImageSHA1 == "" ||
		request.ImageExt != ".png" || request.PicFormat != 1001 || request.SubType != 1 || request.GroupUIN == nil ||
		*request.GroupUIN != 30003 || request.Width != 11 || request.Height != 22 {
		t.Fatalf("image upload request = %+v", request)
	}
	if _, ok := image[0]["customFace"]; !ok || int32Field(childMessage(image[1], "commonElem"), "businessType") != 20 {
		t.Fatalf("group image elems = %#v", image)
	}
	roundTripElement(t, image[0])
	roundTripElement(t, image[1])

	uploader.result = MediaUploadResult{MsgInfoBuf: []byte{0x0a, 0}}
	record, err := BuildElements(context.Background(), []OutgoingSegment{
		OutgoingRecord{RawSilk: NewBytesMediaSource([]byte("silk")), Duration: 12},
	}, BuildOptions{Scene: MessageSceneFriend, MediaUploader: uploader})
	if err != nil || len(record) != 1 || int32Field(childMessage(roundTripElement(t, record[0]), "commonElem"), "businessType") != 12 {
		t.Fatalf("record = %#v, %v", record, err)
	}
	if uploader.recordRequest.AudioDuration != 12 || uploader.recordRequest.GroupUIN != nil || uploader.recordRequest.AudioMD5 == "" {
		t.Fatalf("record request = %+v", uploader.recordRequest)
	}

	uploader.result = MediaUploadResult{MsgInfoBuf: []byte{0x0a, 0}}
	video, err := BuildElements(context.Background(), []OutgoingSegment{OutgoingVideo{
		Raw: NewBytesMediaSource([]byte("video")), Width: 640, Height: 360, Duration: 8,
		Thumb: NewBytesMediaSource([]byte("thumb")), ThumbFormat: ImageFormatJPEG,
	}}, BuildOptions{Scene: MessageSceneGroup, PeerUIN: 30003, MediaUploader: uploader})
	if err != nil || len(video) != 1 || int32Field(childMessage(roundTripElement(t, video[0]), "commonElem"), "businessType") != 21 {
		t.Fatalf("video = %#v, %v", video, err)
	}
	if uploader.videoRequest.VideoDuration != 8 || uploader.videoRequest.ThumbnailExt != "jpg" ||
		uploader.videoRequest.ThumbnailPicFormat != 1000 || uploader.videoRequest.ThumbnailMD5 == uploader.videoRequest.VideoMD5 {
		t.Fatalf("video request = %+v", uploader.videoRequest)
	}
}

func TestBuildMediaRequiresRealUploaderAndPropagatesFailure(t *testing.T) {
	segment := OutgoingRecord{RawSilk: NewBytesMediaSource([]byte("silk")), Duration: 1}
	_, err := BuildElements(context.Background(), []OutgoingSegment{segment}, BuildOptions{Scene: MessageSceneFriend})
	if !errors.Is(err, ErrMediaUploaderRequired) {
		t.Fatalf("nil media uploader = %v", err)
	}
	uploadFailure := errors.New("highway failed")
	uploader := &fakeMediaUploader{err: uploadFailure}
	elems, err := BuildElements(context.Background(), []OutgoingSegment{segment}, BuildOptions{
		Scene: MessageSceneFriend, MediaUploader: uploader,
	})
	if !errors.Is(err, uploadFailure) || elems != nil {
		t.Fatalf("upload failure = %#v, %v", elems, err)
	}
	_, err = BuildElements(context.Background(), []OutgoingSegment{segment}, BuildOptions{
		Scene: MessageSceneTemp, MediaUploader: uploader,
	})
	if !errors.Is(err, ErrUnsupportedScene) {
		t.Fatalf("temp media = %v", err)
	}
}

func TestBuildLightAppAndElementCollections(t *testing.T) {
	payload := `{"app":"demo","html":"<>&"}`
	elems, err := BuildElements(context.Background(), []OutgoingSegment{OutgoingLightApp{JSONPayload: payload}}, BuildOptions{})
	if err != nil || len(elems) != 1 {
		t.Fatalf("light app = %#v, %v", elems, err)
	}
	decoded := roundTripElement(t, elems[0])
	json, err := decompressLightApp(bytesField(childMessage(decoded, "lightAppElem"), "bytesData"))
	if err != nil || json != payload {
		t.Fatalf("light app payload = %q, %v", json, err)
	}
	richText, err := MarshalElements(elems)
	if err != nil {
		t.Fatal(err)
	}
	decodedElems, err := UnmarshalElements(richText)
	if err != nil || len(decodedElems) != 1 {
		t.Fatalf("RichText roundtrip = %#v, %v", decodedElems, err)
	}

	emptyPayload, err := BuildElements(context.Background(), []OutgoingSegment{
		OutgoingLightApp{JSONPayload: ""},
	}, BuildOptions{})
	if err != nil || len(emptyPayload) != 1 {
		t.Fatalf("empty light app = %#v, %v", emptyPayload, err)
	}
	encoded, err := MarshalElement(emptyPayload[0])
	if err != nil {
		t.Fatal(err)
	}
	// zlib's compressed representation of an empty payload varies between Go
	// releases (stored vs fixed block), so assert round-trip semantics rather
	// than a particular compressor byte sequence.
	decodedEmpty, err := UnmarshalElement(encoded)
	if err != nil {
		t.Fatal(err)
	}
	emptyElement := childMessage(decodedEmpty, "lightAppElem")
	compressedData := bytesField(emptyElement, "bytesData")
	if len(compressedData) < 2 || compressedData[0] != 1 {
		t.Fatalf("empty light app bytesData = %x", compressedData)
	}
	decodedPayload, err := decompressLightApp(compressedData)
	if err != nil || decodedPayload != "" {
		t.Fatalf("empty light app payload = %q, %v", decodedPayload, err)
	}
	if residual, present := emptyElement["bytesMsgResid"]; !present {
		t.Fatalf("empty light app missing bytesMsgResid: %#v", emptyElement)
	} else if bytesFieldValue, ok := residual.([]byte); !ok || len(bytesFieldValue) != 0 {
		t.Fatalf("empty light app bytesMsgResid = %#v", residual)
	}
}
