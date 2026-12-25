package snowluma

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/wzaidev/gooq/protocol/ext"
	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const HighwayBlockSize = 1024 * 1024

// RichMediaRequester performs the NTV2 OIDB exchange. ExtensionRequester is the
// production adapter for protocol/ext; tests and other transports can inject a
// narrower implementation.
type RichMediaRequester interface {
	RequestUpload(context.Context, ext.Ntv2UploadRequestParams) (wire.Message, error)
}

type ExtensionRequester struct{ Context *ext.Context }

func (r ExtensionRequester) RequestUpload(ctx context.Context, params ext.Ntv2UploadRequestParams) (wire.Message, error) {
	if r.Context == nil {
		return nil, errors.New("snowluma media: nil extension context")
	}
	return ext.Ntv2UploadRequest.Invoke(ctx, r.Context, params)
}

// MediaBody is either a disk-backed file or an in-memory sub-file. Size is
// authoritative, allowing an empty Bytes slice to distinguish fast-only input.
type MediaBody struct {
	FilePath string
	Bytes    []byte
	Size     int64
}

func MemoryBody(data []byte) MediaBody { return MediaBody{Bytes: data, Size: int64(len(data))} }
func FileBody(path string, size int64) MediaBody {
	return MediaBody{FilePath: path, Size: size}
}

// Open is provided for strict-uploader adapters. Callers own the returned
// reader and must close it after the upload finishes.
func (b MediaBody) Open() (io.ReadCloser, error) {
	if b.Size < 0 {
		return nil, errors.New("snowluma media: negative upload body size")
	}
	if b.FilePath != "" {
		file, err := os.Open(b.FilePath)
		if err != nil {
			return nil, err
		}
		return file, nil
	}
	if int64(len(b.Bytes)) != b.Size {
		return nil, fmt.Errorf("snowluma media: memory body size %d does not match %d bytes", b.Size, len(b.Bytes))
	}
	return io.NopCloser(bytes.NewReader(b.Bytes)), nil
}

// StrictHighwayRequest contains everything the injected transport needs. The
// implementation must return nil only after validating every required Highway
// acknowledgement; an HTTP response alone is not upload success.
type StrictHighwayRequest struct {
	CommandID   int32
	Body        MediaBody
	MD5         []byte
	ExtendInfo  []byte
	Concurrency int // only main video bodies may set a value greater than one
}

type StrictHighwayUploader interface {
	UploadHighway(context.Context, StrictHighwayRequest) error
}

// MediaSubFileUpload describes one possible PUT. A nil SubFileInfoSource reads
// uKey/IPv4s from the top-level response; otherwise it selects subFileInfos[N].
// SubFileInfoIndex is the independent Highway extend file index (video cover=1).
type MediaSubFileUpload struct {
	SubFileInfoSource *int
	CommandID         int32
	Body              MediaBody
	MD5               []byte
	SHA1Blocks        [][]byte
	SubFileInfoIndex  int
	FastOnlyError     string
	Concurrency       int
}

// Pipeline executes one OIDB request and only the PUTs for which QQ returned a
// uKey. A missing strict uploader is an error whenever bytes are required.
type Pipeline struct {
	Requester RichMediaRequester
	Highway   StrictHighwayUploader
	RandomID  func() uint64
}

func (p Pipeline) Run(ctx context.Context, params ext.Ntv2UploadRequestParams, uploads []MediaSubFileUpload) (wire.Message, error) {
	if ctx == nil {
		return nil, errors.New("snowluma media: nil upload context")
	}
	if p.Requester == nil {
		return nil, errors.New("snowluma media: nil rich-media requester")
	}
	params.TryFast = true
	if params.ClientRandomID == 0 {
		if p.RandomID != nil {
			params.ClientRandomID = p.RandomID()
		} else {
			params.ClientRandomID = randomClientID()
		}
	}
	upload, err := p.Requester.RequestUpload(ctx, params)
	if err != nil {
		return nil, err
	}
	if upload == nil || messageField(upload, "msgInfo") == nil {
		return nil, errors.New("snowluma media: upload response missing msgInfo")
	}
	msgInfo := messageField(upload, "msgInfo")
	for _, sub := range uploads {
		target := upload
		if sub.SubFileInfoSource != nil {
			infos := messagesField(upload, "subFileInfos")
			index := *sub.SubFileInfoSource
			if index < 0 || index >= len(infos) {
				continue // no target means no server-issued uKey, matching the fast path
			}
			target = infos[index]
		}
		uKey := stringField(target, "uKey")
		if uKey == "" {
			continue
		}
		if sub.Body.Size == 0 {
			if sub.FastOnlyError != "" {
				return nil, errors.New(sub.FastOnlyError)
			}
			continue
		}
		if p.Highway == nil {
			return nil, errors.New("snowluma media: server requires Highway bytes but no strict uploader is configured")
		}
		extend, err := BuildHighwayExtend(uKey, msgInfo, messagesField(target, "ipv4s"), sub.SHA1Blocks, sub.SubFileInfoIndex)
		if err != nil {
			return nil, err
		}
		if err := p.Highway.UploadHighway(ctx, StrictHighwayRequest{
			CommandID: sub.CommandID, Body: sub.Body, MD5: append([]byte(nil), sub.MD5...),
			ExtendInfo: extend, Concurrency: sub.Concurrency,
		}); err != nil {
			return nil, fmt.Errorf("snowluma media: Highway command %d: %w", sub.CommandID, err)
		}
	}
	return upload, nil
}

// BuildHighwayExtend serializes the actual Proton NTV2RichMediaHighwayExt
// schema, including per-1MiB video SHA1 states and cover file-index selection.
func BuildHighwayExtend(uKey string, msgInfo wire.Message, ipv4s []wire.Message, sha1Blocks [][]byte, fileIndex int) ([]byte, error) {
	bodies := messagesField(msgInfo, "msgInfoBody")
	if len(bodies) == 0 {
		return nil, errors.New("snowluma media: upload response missing msg_info body")
	}
	selected := bodies[0]
	if fileIndex >= 0 && fileIndex < len(bodies) {
		selected = bodies[fileIndex]
	}
	addresses := make([]wire.Message, 0, len(ipv4s))
	for _, value := range ipv4s {
		ip := uint32Field(value, "outIp")
		port := uint32Field(value, "outPort")
		if ip == 0 || port == 0 {
			continue
		}
		addresses = append(addresses, wire.Message{
			"domain": wire.Message{"isEnable": true, "ip": fmt.Sprintf("%d.%d.%d.%d", byte(ip), byte(ip>>8), byte(ip>>16), byte(ip>>24))},
			"port":   port,
		})
	}
	return wire.Marshal(proton.HighwayNTV2RichMediaHighwayExtSchema, wire.Message{
		"fileUuid": stringField(messageField(selected, "index"), "fileUuid"), "uKey": uKey,
		"network": wire.Message{"ipv4s": addresses}, "msgInfoBody": bodies,
		"blockSize": uint32(HighwayBlockSize), "hash": wire.Message{"fileSha1": sha1Blocks},
	})
}

// FinalizeMediaMsgInfo produces the bytes carried by commonElem.serviceType=48.
// Resource metadata comes from QQ's response; optional requestedPic reapplies
// this send's image presentation. PTT waveform should first be restored with
// MergePTTWaveform because upload responses can omit request-only extensions.
func FinalizeMediaMsgInfo(upload wire.Message, requestedPic ...wire.Message) ([]byte, error) {
	if len(requestedPic) > 1 {
		return nil, errors.New("snowluma media: multiple requested picture extensions")
	}
	msgInfo := messageField(upload, "msgInfo")
	if msgInfo == nil {
		return nil, errors.New("snowluma media: upload response missing msgInfo")
	}
	responseExt := messageField(msgInfo, "extBizInfo")
	extInfo := wire.Message{}
	if responseExt != nil {
		for _, name := range []string{"pic", "video", "ptt", "busiType"} {
			if value, ok := responseExt[name]; ok {
				extInfo[name] = value
			}
		}
	}
	if len(requestedPic) == 1 && requestedPic[0] != nil {
		merged := wire.Message{}
		if current := messageField(responseExt, "pic"); current != nil {
			for key, value := range current {
				merged[key] = value
			}
		}
		for key, value := range requestedPic[0] {
			merged[key] = value
		}
		extInfo["pic"] = merged
	}
	responseBodies := messagesField(msgInfo, "msgInfoBody")
	bodies := make([]wire.Message, 0, len(responseBodies))
	for _, body := range responseBodies {
		// EncodableMediaMsgInfo is the modern send-side projection, not the
		// upload response object verbatim. Keep only its four resource fields.
		projected := wire.Message{}
		for _, name := range []string{"index", "picture", "fileExist", "hashSum"} {
			if value, ok := body[name]; ok {
				projected[name] = value
			}
		}
		bodies = append(bodies, projected)
	}
	return wire.Marshal(proton.HighwayEncodableMediaMsgInfoSchema, wire.Message{
		"msgInfoBody": bodies, "extBizInfo": extInfo,
	})
}

func VideoCommonElement(isGroup bool, msgInfo []byte) wire.Message {
	businessType := uint32(11)
	if isGroup {
		businessType = 21
	}
	return wire.Message{"commonElem": wire.Message{"serviceType": int32(48), "pbElem": msgInfo, "businessType": businessType}}
}

func PTTCommonElement(isGroup bool, msgInfo []byte) wire.Message {
	businessType := uint32(12)
	if isGroup {
		businessType = 22
	}
	return wire.Message{"commonElem": wire.Message{"serviceType": int32(48), "pbElem": msgInfo, "businessType": businessType}}
}

var playbackCompatibilitySchema = wire.NewSchema("PrivateVoicePlaybackCompatibility", wire.F("ptt", 4, wire.Bytes))

// AppendPrivateVoiceCompatibility appends QQ's legacy playback fields to the
// modern RichText encoding. Incomplete compatibility data is an error, never a
// successfully returned voice message without playable legacy metadata.
func AppendPrivateVoiceCompatibility(modern, compatibility []byte) ([]byte, error) {
	if len(compatibility) == 0 {
		return append([]byte(nil), modern...), nil
	}
	decoded, err := wire.Unmarshal(playbackCompatibilitySchema, compatibility)
	if err != nil {
		return nil, fmt.Errorf("snowluma media: decode private voice compatibility: %w", err)
	}
	if len(bytesField(decoded, "ptt")) == 0 {
		return nil, errors.New("snowluma media: private voice upload returned incomplete playback information")
	}
	combined := make([]byte, 0, len(modern)+len(compatibility))
	combined = append(combined, modern...)
	combined = append(combined, compatibility...)
	return combined, nil
}

func randomClientID() uint64 {
	var value [8]byte
	if _, err := rand.Read(value[:]); err != nil {
		return 1
	}
	return binary.BigEndian.Uint64(value[:]) & 0x7fffffffffffffff
}

func messageField(message wire.Message, name string) wire.Message {
	if message == nil {
		return nil
	}
	value, _ := message[name].(wire.Message)
	return value
}

func messagesField(message wire.Message, name string) []wire.Message {
	if message == nil {
		return nil
	}
	value, _ := message[name].([]wire.Message)
	return value
}

func stringField(message wire.Message, name string) string {
	if message == nil {
		return ""
	}
	value, _ := message[name].(string)
	return value
}

func bytesField(message wire.Message, name string) []byte {
	if message == nil {
		return nil
	}
	value, _ := message[name].([]byte)
	return value
}

func uint32Field(message wire.Message, name string) uint32 {
	if message == nil {
		return 0
	}
	switch value := message[name].(type) {
	case uint32:
		return value
	case int32:
		return uint32(value)
	case uint64:
		return uint32(value)
	case int64:
		return uint32(value)
	case int:
		return uint32(value)
	default:
		return 0
	}
}
