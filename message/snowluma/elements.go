// Package snowluma decodes QQ rich-message bodies using SnowLuma's receive-side
// compatibility rules. It is intentionally independent of Acidify's incoming
// segment factories: malformed recognized payloads fail open per element and are
// reported as diagnostics instead of rejecting an otherwise readable message.
package snowluma

import "github.com/wzaidev/gooq/wire"

// ElementType is SnowLuma's closed receive-side message-element vocabulary.
type ElementType string

const (
	ElementText           ElementType = "text"
	ElementAt             ElementType = "at"
	ElementFace           ElementType = "face"
	ElementReply          ElementType = "reply"
	ElementJSON           ElementType = "json"
	ElementXML            ElementType = "xml"
	ElementMarkdown       ElementType = "markdown"
	ElementInlineKeyboard ElementType = "inline_keyboard"
	ElementForward        ElementType = "forward"
	ElementImage          ElementType = "image"
	ElementRecord         ElementType = "record"
	ElementVideo          ElementType = "video"
	ElementMarketFace     ElementType = "mface"
	ElementFile           ElementType = "file"
	ElementPoke           ElementType = "poke"
	ElementFlashFile      ElementType = "flash_file"
)

// Element is a decoded SnowLuma message element. The unexported marker keeps the
// vocabulary closed; unsupported wire fields are diagnostics, never fake segments.
type Element interface {
	Type() ElementType
	snowlumaElement()
}

type TextElement struct {
	Text string `json:"text"`
}

func (*TextElement) Type() ElementType { return ElementText }
func (*TextElement) snowlumaElement()  {}

type AtElement struct {
	TargetUIN uint32 `json:"targetUin"`
	UID       string `json:"uid,omitempty"`
	Text      string `json:"text,omitempty"`
}

func (*AtElement) Type() ElementType { return ElementAt }
func (*AtElement) snowlumaElement()  {}

type FaceElement struct {
	FaceID   int64  `json:"faceId"`
	Large    bool   `json:"large,omitempty"`
	ResultID string `json:"resultId,omitempty"`
}

func (*FaceElement) Type() ElementType { return ElementFace }
func (*FaceElement) snowlumaElement()  {}

type ReplyElement struct {
	ReplySeq       uint32    `json:"replySeq"`
	ReplyMessageID int32     `json:"replyMessageId,omitempty"`
	ReplySenderUIN uint64    `json:"replySenderUin,omitempty"`
	ReplyTime      int32     `json:"replyTime,omitempty"`
	ReplyRandom    int32     `json:"replyRandom,omitempty"`
	ReplyElements  []Element `json:"replyElements,omitempty"`
}

func (*ReplyElement) Type() ElementType { return ElementReply }
func (*ReplyElement) snowlumaElement()  {}

type JSONElement struct {
	Text string `json:"text"`
}

func (*JSONElement) Type() ElementType { return ElementJSON }
func (*JSONElement) snowlumaElement()  {}

type XMLElement struct {
	Text    string `json:"text"`
	SubType int32  `json:"subType"`
}

func (*XMLElement) Type() ElementType { return ElementXML }
func (*XMLElement) snowlumaElement()  {}

type MarkdownElement struct {
	Text string `json:"text"`
}

func (*MarkdownElement) Type() ElementType { return ElementMarkdown }
func (*MarkdownElement) snowlumaElement()  {}

type InlineKeyboardButton struct {
	ID                   string   `json:"id"`
	Label                string   `json:"label"`
	VisitedLabel         string   `json:"visitedLabel"`
	Style                uint32   `json:"style"`
	Type                 uint32   `json:"type"`
	ClickLimit           uint32   `json:"clickLimit"`
	UnsupportedTips      string   `json:"unsupportedTips"`
	Data                 string   `json:"data"`
	AtBotShowChannelList bool     `json:"atBotShowChannelList"`
	PermissionType       uint32   `json:"permissionType"`
	SpecifyRoleIDs       []string `json:"specifyRoleIds"`
	SpecifyUserIDs       []string `json:"specifyUserIds"`
	IsReply              bool     `json:"isReply"`
	Enter                bool     `json:"enter"`
	Anchor               uint32   `json:"anchor"`
}

type InlineKeyboardRow struct {
	Buttons []InlineKeyboardButton `json:"buttons"`
}

type InlineKeyboardElement struct {
	// BotAppID is decimal text so a uint64 identifier never passes through float64.
	BotAppID string              `json:"botAppid"`
	Rows     []InlineKeyboardRow `json:"rows"`
}

func (*InlineKeyboardElement) Type() ElementType { return ElementInlineKeyboard }
func (*InlineKeyboardElement) snowlumaElement()  {}

type ForwardElement struct {
	ResID          string `json:"resId"`
	ForwardSource  string `json:"forwardSource,omitempty"`
	ForwardSummary string `json:"forwardSummary,omitempty"`
	ForwardPrompt  string `json:"forwardPrompt,omitempty"`
	ForwardTSum    int32  `json:"forwardTSum,omitempty"`
	ForwardUUID    string `json:"forwardUuid,omitempty"`
}

func (*ForwardElement) Type() ElementType { return ElementForward }
func (*ForwardElement) snowlumaElement()  {}

type ImageElement struct {
	ImageURL  string `json:"imageUrl,omitempty"`
	FileID    string `json:"fileId,omitempty"`
	FileName  string `json:"fileName,omitempty"`
	FileSize  uint32 `json:"fileSize,omitempty"`
	URL       string `json:"url,omitempty"`
	SubType   int64  `json:"subType,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Width     int64  `json:"width,omitempty"`
	Height    int64  `json:"height,omitempty"`
	Flash     bool   `json:"flash,omitempty"`
	PicFormat uint32 `json:"picFormat,omitempty"`
	MD5Hex    string `json:"md5Hex,omitempty"`
	SHA1Hex   string `json:"sha1Hex,omitempty"`
}

func (*ImageElement) Type() ElementType { return ElementImage }
func (*ImageElement) snowlumaElement()  {}

type MediaFileType struct {
	Type        uint32 `json:"type,omitempty"`
	PicFormat   uint32 `json:"picFormat,omitempty"`
	VideoFormat int64  `json:"videoFormat,omitempty"`
	VoiceFormat uint32 `json:"voiceFormat,omitempty"`
}

type MediaInfo struct {
	FileSize int64         `json:"fileSize,omitempty"`
	FileHash string        `json:"fileHash,omitempty"`
	FileSHA1 string        `json:"fileSha1,omitempty"`
	FileName string        `json:"fileName,omitempty"`
	Width    int64         `json:"width,omitempty"`
	Height   int64         `json:"height,omitempty"`
	Time     int64         `json:"time,omitempty"`
	Original uint32        `json:"original,omitempty"`
	Type     MediaFileType `json:"type"`
}

type MediaNode struct {
	FileUUID   string    `json:"fileUuid,omitempty"`
	StoreID    uint32    `json:"storeId,omitempty"`
	UploadTime uint32    `json:"uploadTime,omitempty"`
	TTL        uint32    `json:"ttl,omitempty"`
	SubType    uint32    `json:"subType,omitempty"`
	Info       MediaInfo `json:"info"`
}

type RecordElement struct {
	FileName    string     `json:"fileName,omitempty"`
	FileID      string     `json:"fileId,omitempty"`
	FileSize    uint32     `json:"fileSize,omitempty"`
	FileHash    string     `json:"fileHash,omitempty"`
	URL         string     `json:"url,omitempty"`
	Duration    uint32     `json:"duration,omitempty"`
	VoiceFormat uint32     `json:"voiceFormat,omitempty"`
	MediaNode   *MediaNode `json:"mediaNode,omitempty"`
	MD5Hex      string     `json:"md5Hex,omitempty"`
	SHA1Hex     string     `json:"sha1Hex,omitempty"`
}

func (*RecordElement) Type() ElementType { return ElementRecord }
func (*RecordElement) snowlumaElement()  {}

type VideoElement struct {
	FileName    string     `json:"fileName,omitempty"`
	FileID      string     `json:"fileId,omitempty"`
	FileSize    int64      `json:"fileSize,omitempty"`
	FileHash    string     `json:"fileHash,omitempty"`
	URL         string     `json:"url,omitempty"`
	ThumbURL    string     `json:"thumbUrl,omitempty"`
	Duration    int64      `json:"duration,omitempty"`
	Width       int64      `json:"width,omitempty"`
	Height      int64      `json:"height,omitempty"`
	VideoFormat int64      `json:"videoFormat,omitempty"`
	MediaNode   *MediaNode `json:"mediaNode,omitempty"`
	MD5Hex      string     `json:"md5Hex,omitempty"`
	SHA1Hex     string     `json:"sha1Hex,omitempty"`
}

func (*VideoElement) Type() ElementType { return ElementVideo }
func (*VideoElement) snowlumaElement()  {}

type MarketFaceElement struct {
	EmojiID        string `json:"emojiId"`
	EmojiPackageID uint32 `json:"emojiPackageId,omitempty"`
	EmojiKey       string `json:"emojiKey,omitempty"`
	Text           string `json:"text,omitempty"`
}

func (*MarketFaceElement) Type() ElementType { return ElementMarketFace }
func (*MarketFaceElement) snowlumaElement()  {}

type FileElement struct {
	FileID   string `json:"fileId,omitempty"`
	FileName string `json:"fileName,omitempty"`
	FileSize uint64 `json:"fileSize,omitempty"`
	FileHash string `json:"fileHash,omitempty"`
	URL      string `json:"url,omitempty"`
	MD5Hex   string `json:"md5Hex,omitempty"`
	SHA1Hex  string `json:"sha1Hex,omitempty"`
}

func (*FileElement) Type() ElementType { return ElementFile }
func (*FileElement) snowlumaElement()  {}

type PokeElement struct {
	SubType uint32 `json:"subType"`
}

func (*PokeElement) Type() ElementType { return ElementPoke }
func (*PokeElement) snowlumaElement()  {}

type FlashFileElement struct {
	FilesetID string `json:"filesetId"`
	SceneType int64  `json:"sceneType"`
	FileName  string `json:"fileName,omitempty"`
	ThumbURL  string `json:"thumbUrl,omitempty"`
}

func (*FlashFileElement) Type() ElementType { return ElementFlashFile }
func (*FlashFileElement) snowlumaElement()  {}

// Body aliases the generated Proton MessageBody representation.
type Body = wire.Message
