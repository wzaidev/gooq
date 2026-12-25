package message

import (
	"crypto/md5"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"reflect"
	"testing"
	"time"
)

func TestImageFormatsAndSubTypes(t *testing.T) {
	formats := []struct {
		format     ImageFormat
		ext        string
		underlying int32
	}{
		{ImageFormatPNG, "png", 1001}, {ImageFormatGIF, "gif", 2000},
		{ImageFormatJPEG, "jpg", 1000}, {ImageFormatBMP, "bmp", 1005},
		{ImageFormatWEBP, "webp", 1002}, {ImageFormatTIFF, "tiff", 1006},
	}
	for _, test := range formats {
		if !test.format.Valid() || test.format.Extension() != test.ext || test.format.Underlying() != test.underlying {
			t.Fatalf("format %v metadata mismatch", test.format)
		}
		fromExt, ok := ImageFormatFromExtension(string(test.format.String()))
		if test.format == ImageFormatJPEG {
			fromExt, ok = ImageFormatFromExtension("JpG")
		}
		if !ok || fromExt != test.format {
			t.Fatalf("extension lookup for %v = %v, %v", test.format, fromExt, ok)
		}
		fromUnderlying, ok := ImageFormatFromUnderlying(test.underlying)
		if !ok || fromUnderlying != test.format {
			t.Fatalf("underlying lookup for %d = %v, %v", test.underlying, fromUnderlying, ok)
		}
	}
	if _, ok := ImageFormatFromExtension(".png"); ok {
		t.Fatal("leading dot must not be accepted")
	}
	if _, ok := ImageFormatFromUnderlying(-1); ok {
		t.Fatal("unknown underlying value accepted")
	}
	invalid := ImageFormat(255)
	if invalid.Valid() || invalid.Extension() != "" || invalid.Underlying() != 0 {
		t.Fatal("invalid format did not have zero metadata")
	}
	if ImageSubTypeNormal.Underlying() != 0 || ImageSubTypeSticker.Underlying() != 1 {
		t.Fatal("image subtype values changed")
	}
	if MessageSceneFriend.String() != "FRIEND" || MessageSceneGroup.String() != "GROUP" || MessageSceneTemp.String() != "TEMP" {
		t.Fatal("message scene names changed")
	}
}

func TestOutgoingAndIncomingStringModels(t *testing.T) {
	uin := int64(42)
	uid := "u-42"
	now := time.Now().Unix()
	node := NewOutgoingForwardNode(42, "Alice", []OutgoingSegment{OutgoingText{Text: "hello"}, OutgoingFace{FaceID: 1}})
	if node.Timestamp < now || node.SenderUIN != 42 || node.SenderName != "Alice" {
		t.Fatalf("forward node defaults incorrect: %+v", node)
	}
	forward := NewOutgoingForward([]OutgoingForwardNode{node})
	if forward.Title != "群聊的聊天记录" || forward.Summary != "查看1条转发消息" || forward.Prompt != "[聊天记录]" {
		t.Fatalf("forward defaults incorrect: %+v", forward)
	}
	if !reflect.DeepEqual(forward.Preview, []string{"Alice: hello[表情]"}) || forward.String() != "[聊天记录]" {
		t.Fatalf("forward preview incorrect: %#v", forward.Preview)
	}
	custom := NewOutgoingForward(nil)
	custom.Preview = []string{}
	if custom.Preview == nil || len(custom.Preview) != 0 {
		t.Fatal("explicit empty preview was not preserved")
	}

	outgoing := []struct {
		segment OutgoingSegment
		text    string
	}{
		{OutgoingText{Text: "raw"}, "raw"},
		{OutgoingMention{UIN: &uin, Name: "@Alice"}, "@Alice"},
		{OutgoingFace{FaceID: 14, IsLarge: true}, "[表情]"},
		{OutgoingReply{Sequence: 99}, "[引用消息]"},
		{OutgoingImage{Summary: "[图片]"}, "[图片]"},
		{OutgoingRecord{Duration: 3}, "[语音 3s]"},
		{OutgoingVideo{Width: 640, Height: 480, Duration: 8}, "[视频 640x480 8s]"},
		{forward, "[聊天记录]"},
		{OutgoingLightApp{JSONPayload: "{}"}, "LightApp(jsonPayload={})"},
	}
	for _, test := range outgoing {
		if got := test.segment.String(); got != test.text {
			t.Errorf("%T.String() = %q, want %q", test.segment, got, test.text)
		}
	}
	incoming := []struct {
		segment IncomingSegment
		text    string
	}{
		{IncomingText{Text: "raw"}, "raw"},
		{IncomingMention{UIN: &uin, UID: &uid, Name: "@Alice"}, "@Alice"},
		{IncomingFace{Summary: "[微笑]"}, "[微笑]"},
		{IncomingReply{}, "[引用消息]"},
		{IncomingImage{Summary: "[图片]"}, "[图片]"},
		{IncomingRecord{Duration: 2}, "[语音 2s]"},
		{IncomingVideo{Width: 10, Height: 20, Duration: 3}, "[视频 10x20 3s]"},
		{IncomingFile{FileName: "a.txt"}, "[文件 a.txt]"},
		{IncomingForward{}, "[转发消息]"},
		{IncomingMarketFace{Summary: "[贴纸]"}, "[贴纸]"},
		{IncomingLightApp{AppName: "app"}, "[卡片消息 app]"},
		{IncomingMarkdown{Content: "**x**"}, "**x**"},
	}
	for _, test := range incoming {
		if got := test.segment.String(); got != test.text {
			t.Errorf("%T.String() = %q, want %q", test.segment, got, test.text)
		}
	}
	essence := []struct {
		segment EssenceSegment
		text    string
	}{
		{EssenceText{Text: "x"}, "x"}, {EssenceFace{FaceID: 3}, "[表情 3]"},
		{EssenceImage{}, "[图片]"}, {EssenceVideo{}, "[视频]"},
	}
	for _, test := range essence {
		if test.segment.String() != test.text {
			t.Errorf("%T.String() = %q, want %q", test.segment, test.segment.String(), test.text)
		}
	}
}

func TestOutgoingBuilderAndOptionalFields(t *testing.T) {
	uin := int64(123)
	builder := NewBotOutgoingMessageBuilder()
	builder.Text("one").Mention(nil, "全体成员").Mention(&uin, "Alice").Face(14).Reply(9)
	builder.ImageDefault(NewBytesMediaSource([]byte("image")), ImageFormatPNG, 10, 20)
	builder.Record(NewBytesMediaSource([]byte("silk")), 4)
	builder.Video(
		NewBytesMediaSource([]byte("video")), 640, 360, 5,
		NewBytesMediaSource([]byte("thumb")), ImageFormatJPEG,
	)
	builder.ForwardFunc(func(forward *ForwardBuilder) {
		forward.Node(123, "Alice", func(message *OutgoingMessageBuilder) { message.Text("nested") }, 77)
	})
	if err := builder.LightAppJSON(map[string]any{"html": "<b>&</b>"}); err != nil {
		t.Fatal(err)
	}
	if len(builder.Segments) != 10 {
		t.Fatalf("builder produced %d segments, want 10", len(builder.Segments))
	}
	all, ok := builder.Segments[1].(OutgoingMention)
	if !ok || all.UIN != nil {
		t.Fatalf("mention-all optional UIN not preserved: %#v", builder.Segments[1])
	}
	user := builder.Segments[2].(OutgoingMention)
	if user.UIN == nil || *user.UIN != 123 {
		t.Fatalf("user mention UIN not preserved: %#v", user)
	}
	image := builder.Segments[5].(OutgoingImage)
	if image.SubType != ImageSubTypeNormal || image.Summary != "[图片]" {
		t.Fatalf("image defaults lost: %+v", image)
	}
	forward := builder.Segments[8].(OutgoingForward)
	if len(forward.Nodes) != 1 || forward.Nodes[0].Timestamp != 77 {
		t.Fatalf("forward explicit timestamp lost: %+v", forward.Nodes)
	}
	lightApp := builder.Segments[9].(OutgoingLightApp)
	if lightApp.JSONPayload != `{"html":"<b>&</b>"}` {
		t.Fatalf("LightAppJSON escaped or reordered unexpectedly: %s", lightApp.JSONPayload)
	}
	if err := builder.LightAppJSON(make(chan int)); err == nil {
		t.Fatal("unsupported JSON value did not fail")
	}
}

func TestBytesMediaSourceAndMetadata(t *testing.T) {
	source := NewBytesMediaSource([]byte("abc"))
	if source.Size() != 3 || source.String() != "ByteArrayMediaSource(size=3)" {
		t.Fatalf("byte source metadata mismatch: %v", source)
	}
	first, err := source.ReadBytes()
	if err != nil || string(first) != "abc" {
		t.Fatalf("ReadBytes = %q, %v", first, err)
	}
	if err := source.Dispose(); err != nil {
		t.Fatal(err)
	}
	metadata, err := ReadMediaMetadata(source)
	if err != nil {
		t.Fatal(err)
	}
	md5Sum := md5.Sum([]byte("abc"))
	sha1Sum := sha1.Sum([]byte("abc"))
	if metadata.Size != 3 || !reflect.DeepEqual(metadata.MD5, md5Sum[:]) || !reflect.DeepEqual(metadata.SHA1, sha1Sum[:]) ||
		!reflect.DeepEqual(metadata.MD510M, md5Sum[:]) {
		t.Fatalf("small media hashes incorrect: %+v", metadata)
	}
	triInput := append([]byte("abc"), make([]byte, 8)...)
	binary.LittleEndian.PutUint64(triInput[3:], 3)
	triSum := sha1.Sum(triInput)
	if !reflect.DeepEqual(metadata.TriSHA1, triSum[:]) {
		t.Fatalf("TriSHA1 = %s, want %s", hex.EncodeToString(metadata.TriSHA1), hex.EncodeToString(triSum[:]))
	}
	reader, err := source.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	var nilSource *BytesMediaSource
	if _, err := ReadMediaMetadata(nilSource); err == nil {
		t.Fatal("typed nil media source was accepted")
	}
}

func TestReadMediaMetadataLargeTriSHA1MiddleSlice(t *testing.T) {
	const size = int64(31*1024*1024 + 257)
	data := make([]byte, int(size))
	for i := range data {
		data[i] = byte(i*31 + i/257 + 17)
	}
	triSHA1 := func(middleStart int64) []byte {
		hash := sha1.New()
		_, _ = hash.Write(data[:triSHA1SliceSize])
		_, _ = hash.Write(data[middleStart : middleStart+triSHA1SliceSize])
		_, _ = hash.Write(data[int64(len(data))-triSHA1SliceSize:])
		var encodedSize [8]byte
		binary.LittleEndian.PutUint64(encodedSize[:], uint64(size))
		_, _ = hash.Write(encodedSize[:])
		return hash.Sum(nil)
	}
	want := triSHA1(size/2 - triSHA1SliceSize/2)
	legacy := triSHA1(size/2 - triSHA1SliceSize)
	if reflect.DeepEqual(want, legacy) {
		t.Fatal("deterministic media data does not distinguish the middle-slice formulas")
	}
	metadata, err := ReadMediaMetadata(NewBytesMediaSource(data))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(metadata.TriSHA1, want) {
		t.Fatalf("large TriSHA1 = %s, want %s", hex.EncodeToString(metadata.TriSHA1), hex.EncodeToString(want))
	}
	if reflect.DeepEqual(metadata.TriSHA1, legacy) {
		t.Fatal("large TriSHA1 still uses the legacy size/2-10MiB middle slice")
	}
}
