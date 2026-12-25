package snowelements

import (
	"context"
	"errors"
	"fmt"
	"sort"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/snowluma/bridge"
	"github.com/wzaidev/gooq/snowluma/identity"
	"github.com/wzaidev/gooq/wire"
)

// OutboundMessageScene is selected before resolving identity or uploading media.
type OutboundMessageScene string

const (
	SceneDirectPrivate OutboundMessageScene = "direct-private"
	SceneGroup         OutboundMessageScene = "group"
	SceneGroupTemp     OutboundMessageScene = "group-temp"
	SceneForward       OutboundMessageScene = "forward"
)

// ErrUnsupportedBehavior marks a source behavior whose required external
// capability was not supplied. It is never converted into a fake empty result.
var ErrUnsupportedBehavior = errors.New("snowelements: unsupported source behavior without injected capability")

// UnsupportedBehaviorError identifies the exact capability that is missing.
type UnsupportedBehaviorError struct {
	Behavior string
}

func (e *UnsupportedBehaviorError) Error() string {
	return fmt.Sprintf("%s: %s", ErrUnsupportedBehavior, e.Behavior)
}

func (e *UnsupportedBehaviorError) Unwrap() error { return ErrUnsupportedBehavior }

func unsupported(behavior string) error {
	return &UnsupportedBehaviorError{Behavior: behavior}
}

// MediaUploadRequest contains the already validated source element and the
// exact routing metadata supplied to SnowLuma's highway uploaders.
type MediaUploadRequest struct {
	Element     Element
	GroupID     *uint64
	UserUID     string
	TempGroupID *uint64
}

func (r MediaUploadRequest) IsGroup() bool { return r.GroupID != nil }

type ImageUploadFunc func(context.Context, MediaUploadRequest) (msgInfo []byte, err error)
type VideoUploadFunc func(context.Context, MediaUploadRequest) (msgInfo []byte, err error)

// VoiceUploadResult retains both the modern NTV2 MsgInfo and the server's
// legacy RichText.ptt playback payload. Compatibility bytes are not re-encoded.
type VoiceUploadResult struct {
	MsgInfo    []byte
	CompatQMsg []byte
}

type VoiceUploadFunc func(context.Context, MediaUploadRequest) (VoiceUploadResult, error)

// FaceWireKind identifies the three QQ system-face wire representations.
type FaceWireKind string

const (
	FaceWireClassic FaceWireKind = "classic"
	FaceWireSmall   FaceWireKind = "small"
	FaceWireSuper   FaceWireKind = "super"
)

// FaceWire is the authoritative catalog resolution needed by large faces.
type FaceWire struct {
	Kind        FaceWireKind
	PackID      string
	StickerID   string
	StickerType int64
}

type FaceResolveFunc func(context.Context, int64) (FaceWire, error)

// IdentityResolver matches identity.Service and supplies roster display names
// plus the UID needed by group reply compatibility mentions.
type IdentityResolver interface {
	FindGroupMember(groupID, uin uint64) (identity.GroupMember, bool)
	FindFriend(uin uint64) (identity.Friend, bool)
	ResolveUID(ctx context.Context, uin uint64, groupHint ...uint64) (string, error)
}

// UploadedFileMeta aliases the shared per-account bridge cache representation.
type UploadedFileMeta = bridge.UploadedFileMeta

// UploadedFileCache is implemented by bridge.Context. File IDs are account
// scoped by the cache owner; the builder never maintains a global file cache.
type UploadedFileCache interface {
	RecallUploadedFile(fileID string) (UploadedFileMeta, bool)
}

// SendContext contains capabilities, not a concrete Bridge or QQ process.
type SendContext struct {
	GroupID *uint64
	UserUID string

	// TempGroupID is the source group of an authorized passive temporary-session
	// reply. It is passed only to image uploads in SceneGroupTemp.
	TempGroupID *uint64
	Scene       OutboundMessageScene

	// ForwardFake selects receive-side storage shapes for long-msg upload. Live
	// file segments are rejected because QQ rejects transElem(24) in PbSendMsg.
	ForwardFake bool

	UploadImage ImageUploadFunc
	UploadVideo VideoUploadFunc
	UploadVoice VoiceUploadFunc
	ResolveFace FaceResolveFunc
	Identity    IdentityResolver
	Files       UploadedFileCache

	// NewUUID is primarily useful for deterministic protocol tests. Nil uses
	// crypto/rand UUIDv4 generation.
	NewUUID func() (string, error)

	// OnPreviewNormalized observes fields whose unsupported XML preview runes
	// were replaced with U+FFFD. The original element is never mutated.
	OnPreviewNormalized func(field string)
}

// SendContent is the complete builder result. PrivateForwardFiles are not
// silently encoded as Elem values: the outer private forward builder must write
// their RichText.notOnlineFile/msgContent separately, as in SnowLuma.
type SendContent struct {
	Elems               []wire.Message
	VoiceCompatibility  []byte
	PrivateForwardFiles []Element
}

// AssertVideoSendPolicy rejects hidden siblings and duplicate video elements.
func AssertVideoSendPolicy(videoCount, effectiveSegmentCount int) error {
	if videoCount == 0 {
		return nil
	}
	if videoCount != 1 {
		return validationError(
			ValidationUnsendableType, `message element "video" may appear only once in a message`, ElementVideo, "",
		)
	}
	if effectiveSegmentCount != 1 {
		return validationError(
			ValidationUnsendableType, `message element "video" must be the only segment in a message`, ElementVideo, "",
		)
	}
	return nil
}

// AssertWindowShakeSendPolicy permits exactly one poke in an ordinary direct
// private chat. Group, temporary-session, forward, and mixed sends are rejected.
func AssertWindowShakeSendPolicy(windowShakeCount, segmentCount int, scene OutboundMessageScene) error {
	if windowShakeCount == 0 {
		return nil
	}
	if scene != SceneDirectPrivate {
		return validationError(
			ValidationUnsendableType, `message element "poke" can only be sent in a direct private chat`, ElementPoke, "",
		)
	}
	if windowShakeCount != 1 || segmentCount != 1 {
		return validationError(
			ValidationUnsendableType,
			`message element "poke" must be the only segment in a private window-shake request`, ElementPoke, "",
		)
	}
	return nil
}

type buildState struct {
	hasUserAt           bool
	singlePrivateVoice  bool
	voiceCompatibility  []byte
	privateForwardFiles []Element
}

type outboundBuildFunc func(context.Context, Element, *SendContext, *buildState) ([]wire.Message, error)

// outboundBuilders is the concrete W dispatcher reconciled against the closed
// manifest. Adding a case elsewhere cannot bypass this table.
var outboundBuilders = map[ElementType]outboundBuildFunc{
	ElementText:       buildText,
	ElementFace:       buildFace,
	ElementPoke:       buildPoke,
	ElementMarketFace: buildMarketFace,
	ElementAt:         buildAt,
	ElementReply:      buildReply,
	ElementJSON:       buildJSON,
	ElementXML:        buildXML,
	ElementMarkdown:   buildMarkdown,
	ElementImage:      buildImage,
	ElementForward:    buildForward,
	ElementRecord:     buildRecord,
	ElementVideo:      buildVideo,
	ElementFile:       buildFile,
}

// WireBuilderTypes returns the actual registered W dispatcher keys.
func WireBuilderTypes() []ElementType {
	result := make([]ElementType, 0, len(outboundBuilders))
	for elementType := range outboundBuilders {
		result = append(result, elementType)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func normalizeElements[T any](values []T) ([]Element, error) {
	elements := make([]Element, len(values))
	for i, value := range values {
		element, err := ValidateMessageElement(value, W)
		if err != nil {
			return nil, err
		}
		elements[i] = element
	}
	return elements, nil
}

// BuildSendContent validates the entire message before any upload or resolver
// side effect, then dispatches through the manifest-reconciled W registry.
func BuildSendContent[T any](ctx context.Context, values []T, send *SendContext) (SendContent, error) {
	if ctx == nil {
		return SendContent{}, errors.New("snowelements: nil context")
	}
	elements, err := normalizeElements(values)
	if err != nil {
		return SendContent{}, err
	}
	videoCount, pokeCount, recordCount := 0, 0, 0
	hasUserAt := false
	for _, element := range elements {
		switch ElementType(element["type"].(string)) {
		case ElementVideo:
			videoCount++
		case ElementPoke:
			pokeCount++
		case ElementRecord:
			recordCount++
		case ElementAt:
			hasUserAt = true
		}
	}
	if err := AssertVideoSendPolicy(videoCount, len(elements)); err != nil {
		return SendContent{}, err
	}
	var scene OutboundMessageScene
	if send != nil {
		scene = send.Scene
	}
	if err := AssertWindowShakeSendPolicy(pokeCount, len(elements), scene); err != nil {
		return SendContent{}, err
	}

	// Capability and target preflight is deliberately message-wide too: an
	// unsendable later media segment must not follow an earlier upload.
	for _, element := range elements {
		elementType := ElementType(element["type"].(string))
		switch elementType {
		case ElementImage, ElementRecord, ElementVideo:
			if send == nil {
				return SendContent{}, validationError(
					ValidationMissingField,
					fmt.Sprintf("message element %q requires SendContext", elementType), elementType, "",
				)
			}
			if err := preflightMedia(elementType, send); err != nil {
				return SendContent{}, err
			}
		case ElementFile:
			if send == nil || !send.ForwardFake {
				return SendContent{}, validationError(
					ValidationUnsendableType,
					`message element "file" must use the group/private file upload pipeline`, elementType, "",
				)
			}
			if send.GroupID != nil && stringValue(element["fileId"]) == "" {
				return SendContent{}, validationError(ValidationMissingField, "file element missing fileId", elementType, "fileId")
			}
		case ElementFace:
			large := true
			if value, present := element["large"]; present {
				large = value.(bool)
			}
			if send != nil && large && send.ResolveFace == nil {
				return SendContent{}, unsupported("authoritative large-face catalog resolution (SendContext.ResolveFace)")
			}
		case ElementReply:
			sender, present := integerValue(element, "replySenderUin")
			if hasUserAt && send != nil && send.GroupID != nil && present && sender != 0 && send.Identity == nil {
				return SendContent{}, unsupported("group reply/@ compatibility mention (SendContext.Identity)")
			}
		}
	}

	state := buildState{
		hasUserAt:          hasUserAt,
		singlePrivateVoice: scene == SceneDirectPrivate && recordCount == 1,
	}
	result := SendContent{Elems: make([]wire.Message, 0, len(elements))}
	for _, element := range elements {
		elementType := ElementType(element["type"].(string))
		builder := outboundBuilders[elementType]
		if builder == nil {
			return SendContent{}, fmt.Errorf("snowelements: W dispatch/manifest drift for %q", elementType)
		}
		built, err := builder(ctx, element, send, &state)
		if err != nil {
			return SendContent{}, err
		}
		result.Elems = append(result.Elems, built...)
	}
	result.VoiceCompatibility = append([]byte(nil), state.voiceCompatibility...)
	result.PrivateForwardFiles = append([]Element(nil), state.privateForwardFiles...)
	return result, nil
}

// BuildSendElems returns only Elem values, mirroring SnowLuma's buildSendElems.
// Use BuildSendContent when private forward files or voice compatibility matter.
func BuildSendElems[T any](ctx context.Context, values []T, send *SendContext) ([]wire.Message, error) {
	content, err := BuildSendContent(ctx, values, send)
	if err != nil {
		return nil, err
	}
	return content.Elems, nil
}

var privateVoiceCompatibilitySchema = wire.NewSchema(
	"PrivateVoiceCompatibility",
	wire.F("ptt", 4, wire.Bytes),
)

// EncodePrivateRichText appends one legacy voice playback payload to the modern
// SendRichText encoding only for a direct-private message containing one record.
// Multiple modern voices are all retained and no ambiguous legacy slot is added.
func EncodePrivateRichText[T any](ctx context.Context, values []T, send *SendContext) ([]byte, error) {
	content, err := BuildSendContent(ctx, values, send)
	if err != nil {
		return nil, err
	}
	modern, err := wire.Marshal(proton.ActionSendRichTextSchema, wire.Message{"elems": content.Elems})
	if err != nil {
		return nil, fmt.Errorf("snowelements: encode SendRichText: %w", err)
	}
	if len(content.VoiceCompatibility) == 0 {
		return modern, nil
	}
	// The source deliberately decodes field 4 as opaque bytes, not as the
	// receive-side Ptt schema. Playback extensions (and even payloads this build
	// does not understand) must pass through verbatim; only presence is checked.
	compatibility, err := wire.Unmarshal(privateVoiceCompatibilitySchema, content.VoiceCompatibility)
	if err != nil {
		return nil, fmt.Errorf("snowelements: private voice upload returned incomplete playback information: %w", err)
	}
	playback, ok := compatibility["ptt"].([]byte)
	if !ok || len(playback) == 0 {
		return nil, errors.New("snowelements: private voice upload returned incomplete playback information")
	}
	combined := make([]byte, 0, len(modern)+len(content.VoiceCompatibility))
	combined = append(combined, modern...)
	combined = append(combined, content.VoiceCompatibility...)
	return combined, nil
}

func preflightMedia(elementType ElementType, send *SendContext) error {
	if send.GroupID == nil && send.UserUID == "" {
		return validationError(
			ValidationMissingField,
			fmt.Sprintf("private %s target uid is missing", mediaTargetName(elementType)), elementType, "userUid",
		)
	}
	if elementType == ElementImage && send.Scene == SceneGroupTemp && send.TempGroupID == nil {
		return validationError(
			ValidationMissingField, "temp-session image source group is missing", elementType, "tempGroupId",
		)
	}
	switch elementType {
	case ElementImage:
		if send.UploadImage == nil {
			return unsupported("image highway upload (SendContext.UploadImage)")
		}
	case ElementRecord:
		if send.UploadVoice == nil {
			return unsupported("voice highway upload (SendContext.UploadVoice)")
		}
	case ElementVideo:
		if send.UploadVideo == nil {
			return unsupported("video highway upload (SendContext.UploadVideo)")
		}
	}
	return nil
}

func mediaTargetName(elementType ElementType) string {
	switch elementType {
	case ElementRecord:
		return "record"
	case ElementVideo:
		return "video"
	default:
		return "image"
	}
}

func mediaRequest(element Element, send *SendContext) MediaUploadRequest {
	return MediaUploadRequest{Element: element, GroupID: send.GroupID, UserUID: send.UserUID}
}

func imageMediaRequest(element Element, send *SendContext) MediaUploadRequest {
	request := mediaRequest(element, send)
	if send.Scene == SceneGroupTemp {
		request.TempGroupID = send.TempGroupID
	}
	return request
}

func single(element wire.Message, err error) ([]wire.Message, error) {
	if err != nil {
		return nil, err
	}
	return []wire.Message{element}, nil
}
