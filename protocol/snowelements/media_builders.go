package snowelements

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/snowluma/bridge"
	"github.com/wzaidev/gooq/wire"
)

func commonMediaElement(msgInfo []byte, groupBusiness, privateBusiness uint32, group bool) wire.Message {
	business := privateBusiness
	if group {
		business = groupBusiness
	}
	return wire.Message{"commonElem": wire.Message{
		"serviceType": int32(48), "pbElem": msgInfo, "businessType": business,
	}}
}

func buildImage(ctx context.Context, element Element, send *SendContext, _ *buildState) ([]wire.Message, error) {
	msgInfo, err := send.UploadImage(ctx, imageMediaRequest(element, send))
	if err != nil {
		return nil, fmt.Errorf("snowelements: upload image: %w", err)
	}
	modern := commonMediaElement(msgInfo, 20, 10, send.GroupID != nil)
	result := []wire.Message{modern}
	if !send.ForwardFake {
		return result, nil
	}
	legacy, ok := makeLegacyForwardImageElement(send.GroupID != nil, msgInfo, element)
	if ok {
		result = append(result, legacy)
	}
	return result, nil
}

type imageFingerprints struct {
	md5Hex   string
	fileName string
	fileSize int64
	width    int64
	height   int64
}

func fingerprintsFromEncodedMsgInfo(encoded []byte) (imageFingerprints, bool) {
	message, err := wire.Unmarshal(proton.ElementMsgInfoSchema, encoded)
	if err != nil {
		return imageFingerprints{}, false
	}
	bodies, ok := message["msgInfoBody"].([]wire.Message)
	if !ok || len(bodies) == 0 {
		return imageFingerprints{}, false
	}
	index, ok := bodies[0]["index"].(wire.Message)
	if !ok {
		return imageFingerprints{}, false
	}
	info, ok := index["info"].(wire.Message)
	if !ok {
		return imageFingerprints{}, false
	}
	hash := stringValue(info["fileHash"])
	if !md5Pattern.MatchString(hash) {
		return imageFingerprints{}, false
	}
	fileName := stringValue(info["fileName"])
	if fileName == "" {
		fileName = strings.ToLower(hash) + ".png"
	}
	fileSize, _ := safeInteger(info["fileSize"])
	width, _ := safeInteger(info["width"])
	height, _ := safeInteger(info["height"])
	return imageFingerprints{md5Hex: hash, fileName: fileName, fileSize: fileSize, width: width, height: height}, true
}

func makeLegacyForwardImageElement(group bool, encodedMsgInfo []byte, element Element) (wire.Message, bool) {
	fromInfo, hasInfo := fingerprintsFromEncodedMsgInfo(encodedMsgInfo)
	md5Hex := stringValue(element["md5Hex"])
	if md5Hex == "" && hasInfo {
		md5Hex = fromInfo.md5Hex
	}
	if !md5Pattern.MatchString(md5Hex) {
		return nil, false
	}
	md5, err := hex.DecodeString(md5Hex)
	if err != nil || len(md5) != 16 {
		return nil, false
	}
	fileName := stringValue(element["fileName"])
	if fileName == "" && hasInfo {
		fileName = fromInfo.fileName
	}
	if fileName == "" {
		fileName = strings.ToLower(md5Hex) + ".png"
	}
	var fileSize, width, height int64
	if hasInfo {
		fileSize, width, height = fromInfo.fileSize, fromInfo.width, fromInfo.height
	}
	if value, present := integerValue(element, "fileSize"); present {
		fileSize = value
	}
	if value, present := integerValue(element, "width"); present {
		width = value
	}
	if value, present := integerValue(element, "height"); present {
		height = value
	}
	if group {
		return wire.Message{"customFace": wire.Message{
			"filePath": fileName, "md5": md5, "size": uint32(fileSize), "width": int32(width), "height": int32(height),
		}}, true
	}
	return wire.Message{"notOnlineImage": wire.Message{
		"filePath": fileName, "picMd5": md5, "fileLen": uint32(fileSize), "picWidth": uint32(width), "picHeight": uint32(height),
	}}, true
}

func buildRecord(ctx context.Context, element Element, send *SendContext, state *buildState) ([]wire.Message, error) {
	voice, err := send.UploadVoice(ctx, mediaRequest(element, send))
	if err != nil {
		return nil, fmt.Errorf("snowelements: upload voice: %w", err)
	}
	if state.singlePrivateVoice {
		state.voiceCompatibility = append([]byte(nil), voice.CompatQMsg...)
	}
	return []wire.Message{commonMediaElement(voice.MsgInfo, 22, 12, send.GroupID != nil)}, nil
}

func buildVideo(ctx context.Context, element Element, send *SendContext, _ *buildState) ([]wire.Message, error) {
	msgInfo, err := send.UploadVideo(ctx, mediaRequest(element, send))
	if err != nil {
		return nil, fmt.Errorf("snowelements: upload video: %w", err)
	}
	return []wire.Message{commonMediaElement(msgInfo, 21, 11, send.GroupID != nil)}, nil
}

// BuildForwardFakeGroupFile encodes receive-side transElem(24) storage for a
// group long-message upload. It refuses live-send and private routing explicitly.
func BuildForwardFakeGroupFile(value any, send *SendContext) (wire.Message, error) {
	element, err := ValidateMessageElement(value, W)
	if err != nil {
		return nil, err
	}
	if send == nil || !send.ForwardFake {
		return nil, validationError(
			ValidationUnsendableType, `message element "file" must use the group/private file upload pipeline`, ElementFile, "",
		)
	}
	if send.GroupID == nil {
		return nil, unsupported("private forward file msgContent encoding; use SendContent.PrivateForwardFiles in the outer forward builder")
	}
	return makeGroupFileElement(element, send)
}

func makeGroupFileElement(element Element, send *SendContext) (wire.Message, error) {
	fileID := stringValue(element["fileId"])
	if fileID == "" {
		return nil, validationError(ValidationMissingField, "file element missing fileId", ElementFile, "fileId")
	}
	var cached UploadedFileMeta
	hasCached := false
	if send.Files != nil {
		cached, hasCached = send.Files.RecallUploadedFile(fileID)
	}
	busID := uint32(102)
	if hasCached && cached.Scope == bridge.FileScopeGroup && send.GroupID != nil && cached.GroupID == *send.GroupID {
		if cached.BusID != 0 {
			busID = cached.BusID
		}
	}
	var fileSize int64
	var fileName string
	if hasCached {
		fileSize = int64(cached.FileSize)
		fileName = cached.FileName
	}
	if value, present := integerValue(element, "fileSize"); present {
		fileSize = value
	}
	if value, present := element["fileName"]; present {
		fileName = value.(string)
	}
	var md5, sha1 []byte
	if hasCached {
		md5 = append([]byte(nil), cached.FileMD5...)
		sha1 = append([]byte(nil), cached.FileSHA1...)
	}
	if value := stringValue(element["md5Hex"]); value != "" {
		md5, _ = hex.DecodeString(value)
	}
	if value := stringValue(element["sha1Hex"]); value != "" {
		sha1, _ = hex.DecodeString(value)
	}
	extra, err := marshal(proton.ElementGroupFileExtraSchema, wire.Message{
		"field1": uint32(6), "fileName": fileName,
		"inner": wire.Message{"info": wire.Message{
			"busId": busID, "fileId": fileID, "fileSize": uint64(fileSize), "fileName": fileName,
			"fileSha": sha1, "extInfoString": "", "fileMd5": md5,
		}},
	})
	if err != nil {
		return nil, err
	}
	if len(extra) > 0xffff {
		return nil, fmt.Errorf("snowelements: group file extra too large (%d > 65535)", len(extra))
	}
	elemValue := make([]byte, 3+len(extra))
	elemValue[0] = 1
	binary.BigEndian.PutUint16(elemValue[1:3], uint16(len(extra)))
	copy(elemValue[3:], extra)
	return wire.Message{"transElem": wire.Message{"elemType": int32(24), "elemValue": elemValue}}, nil
}

func buildFile(_ context.Context, element Element, send *SendContext, state *buildState) ([]wire.Message, error) {
	if send.GroupID != nil {
		return single(makeGroupFileElement(element, send))
	}
	// RichText.notOnlineFile and FileExtra live outside elems[]. Surface the
	// segment to the outer private forward builder instead of dropping it.
	state.privateForwardFiles = append(state.privateForwardFiles, element)
	return []wire.Message{}, nil
}
