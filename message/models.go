package message

import (
	"fmt"
	"strings"
	"time"

	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/wire"
)

// GroupMemberRole and BotFaceDetail are aliases of the existing public service
// models, so callers can pass fetched values without conversions.
type GroupMemberRole = groupservice.GroupMemberRole
type BotFaceDetail = systemservice.BotFaceDetail

const (
	GroupMemberRoleMember = groupservice.GroupMemberRoleMember
	GroupMemberRoleOwner  = groupservice.GroupMemberRoleOwner
	GroupMemberRoleAdmin  = groupservice.GroupMemberRoleAdmin
)

// OutgoingSegment is one variant of an outgoing Acidify message.
type OutgoingSegment interface {
	fmt.Stringer
	outgoingSegment()
}

// IncomingSegment is one variant of an incoming Acidify message.
type IncomingSegment interface {
	fmt.Stringer
	incomingSegment()
}

// EssenceSegment is one variant returned by QQ's group-essence web API.
type EssenceSegment interface {
	fmt.Stringer
	essenceSegment()
}

// Kotlin-compatible names for the sealed segment bases.
type BotOutgoingSegment = OutgoingSegment
type BotIncomingSegment = IncomingSegment
type BotEssenceSegment = EssenceSegment

type OutgoingText struct{ Text string }

func (OutgoingText) outgoingSegment() {}
func (s OutgoingText) String() string { return s.Text }

type OutgoingMention struct {
	// UIN is nil for @全体成员.
	UIN  *int64
	Name string
}

func (OutgoingMention) outgoingSegment() {}
func (s OutgoingMention) String() string { return s.Name }

type OutgoingFace struct {
	FaceID  int32
	IsLarge bool
}

func (OutgoingFace) outgoingSegment() {}
func (OutgoingFace) String() string   { return "[表情]" }

type OutgoingReply struct{ Sequence int64 }

func (OutgoingReply) outgoingSegment() {}
func (OutgoingReply) String() string   { return "[引用消息]" }

type OutgoingImage struct {
	Raw     MediaSource
	Format  ImageFormat
	Width   int32
	Height  int32
	SubType ImageSubType
	Summary string
}

func (OutgoingImage) outgoingSegment() {}
func (s OutgoingImage) String() string { return s.Summary }

type OutgoingRecord struct {
	RawSilk  MediaSource
	Duration int64
}

func (OutgoingRecord) outgoingSegment() {}
func (s OutgoingRecord) String() string {
	return fmt.Sprintf("[语音 %ds]", s.Duration)
}

type OutgoingVideo struct {
	Raw         MediaSource
	Width       int32
	Height      int32
	Duration    int64
	Thumb       MediaSource
	ThumbFormat ImageFormat
}

func (OutgoingVideo) outgoingSegment() {}
func (s OutgoingVideo) String() string {
	return fmt.Sprintf("[视频 %dx%d %ds]", s.Width, s.Height, s.Duration)
}

// OutgoingForwardNode is one forged message in a merged-forward card.
type OutgoingForwardNode struct {
	SenderUIN  int64
	SenderName string
	Segments   []OutgoingSegment
	Timestamp  int64
}

// NewOutgoingForwardNode applies Acidify's default timestamp (the current Unix
// time). A struct literal can be used when an explicit zero timestamp is needed.
func NewOutgoingForwardNode(senderUIN int64, senderName string, segments []OutgoingSegment) OutgoingForwardNode {
	return OutgoingForwardNode{
		SenderUIN: senderUIN, SenderName: senderName, Segments: segments, Timestamp: time.Now().Unix(),
	}
}

type OutgoingForward struct {
	Nodes   []OutgoingForwardNode
	Title   string
	Preview []string
	Summary string
	Prompt  string
}

func (OutgoingForward) outgoingSegment() {}
func (s OutgoingForward) String() string { return s.Prompt }

// NewOutgoingForward applies all defaults from BotOutgoingSegment.Forward. A
// nil Preview derives up to four entries; a non-nil empty Preview stays empty.
func NewOutgoingForward(nodes []OutgoingForwardNode) OutgoingForward {
	preview := make([]string, 0, min(4, len(nodes)))
	for _, node := range nodes[:min(4, len(nodes))] {
		var text strings.Builder
		text.WriteString(node.SenderName)
		text.WriteByte(':')
		text.WriteByte(' ')
		for _, segment := range node.Segments {
			text.WriteString(segment.String())
		}
		preview = append(preview, text.String())
	}
	return OutgoingForward{
		Nodes: nodes, Title: "群聊的聊天记录", Preview: preview,
		Summary: fmt.Sprintf("查看%d条转发消息", len(nodes)), Prompt: "[聊天记录]",
	}
}

type OutgoingLightApp struct{ JSONPayload string }

func (OutgoingLightApp) outgoingSegment() {}
func (s OutgoingLightApp) String() string {
	// BotOutgoingSegment.LightApp does not override Kotlin data-class toString.
	return "LightApp(jsonPayload=" + s.JSONPayload + ")"
}

type IncomingText struct{ Text string }

func (IncomingText) incomingSegment() {}
func (s IncomingText) String() string { return s.Text }

type IncomingMention struct {
	// UIN and UID are both nil for @全体成员. For a user mention they preserve
	// the numeric and string values from TextResvAttr, including zero values.
	UIN  *int64
	UID  *string
	Name string
}

func (IncomingMention) incomingSegment() {}
func (s IncomingMention) String() string { return s.Name }

type IncomingFace struct {
	FaceID  int32
	Summary string
	IsLarge bool
}

func (IncomingFace) incomingSegment() {}
func (s IncomingFace) String() string { return s.Summary }

type IncomingReply struct {
	Sequence   int64
	SenderUIN  int64
	SenderName *string
	Timestamp  int64
	Segments   []IncomingSegment
}

func (IncomingReply) incomingSegment() {}
func (IncomingReply) String() string   { return "[引用消息]" }

type IncomingImage struct {
	FileID  string
	Width   int32
	Height  int32
	SubType ImageSubType
	Summary string
}

func (IncomingImage) incomingSegment() {}
func (s IncomingImage) String() string { return s.Summary }

type IncomingRecord struct {
	FileID      string
	Duration    int32
	FileHash    string
	FileSize    int64
	VoiceFormat int32
}

func (IncomingRecord) incomingSegment() {}
func (s IncomingRecord) String() string {
	return fmt.Sprintf("[语音 %ds]", s.Duration)
}

type IncomingVideo struct {
	FileID   string
	Duration int32
	Width    int32
	Height   int32
}

func (IncomingVideo) incomingSegment() {}
func (s IncomingVideo) String() string {
	return fmt.Sprintf("[视频 %dx%d %ds]", s.Width, s.Height, s.Duration)
}

type IncomingFile struct {
	FileID   string
	FileName string
	FileSize int64
	// FileHash is present only for private-chat files.
	FileHash *string
}

func (IncomingFile) incomingSegment() {}
func (s IncomingFile) String() string {
	return "[文件 " + s.FileName + "]"
}

type IncomingForward struct {
	ResID   string
	Title   string
	Preview []string
	Summary string
}

func (IncomingForward) incomingSegment() {}
func (IncomingForward) String() string   { return "[转发消息]" }

type IncomingMarketFace struct {
	URL            string
	Summary        string
	EmojiID        string
	EmojiPackageID int32
	Key            string
}

func (IncomingMarketFace) incomingSegment() {}
func (s IncomingMarketFace) String() string { return s.Summary }

type IncomingLightApp struct {
	AppName     string
	JSONPayload string
}

func (IncomingLightApp) incomingSegment() {}
func (s IncomingLightApp) String() string {
	return "[卡片消息 " + s.AppName + "]"
}

type IncomingMarkdown struct{ Content string }

func (IncomingMarkdown) incomingSegment() {}
func (s IncomingMarkdown) String() string { return s.Content }

// BotIncomingMessage is Acidify's complete public incoming-message model.
type BotIncomingMessage struct {
	Scene          MessageScene
	PeerUIN        int64
	PeerUID        string
	Sequence       int64
	Timestamp      int64
	SenderUIN      int64
	SenderUID      string
	ClientSequence int64
	Random         int32
	MessageUID     int64
	Segments       []IncomingSegment
	ExtraInfo      *ExtraInfo
	Reactions      []Reaction

	raw wire.Message
}

// RawMessage returns a deep copy of the source CommonMessage. Reply resolvers
// should return values produced by ParseMessage so BuildOptions can embed the
// original source elements exactly.
func (m *BotIncomingMessage) RawMessage() wire.Message {
	if m == nil || m.raw == nil {
		return nil
	}
	return wire.Clone(m.raw).(wire.Message)
}

type ExtraInfo struct {
	Nick         string
	GroupCard    string
	Role         GroupMemberRole
	SpecialTitle string
	Level        int32
}

type Reaction struct {
	FaceID  string
	Type    int32
	Count   int32
	IsAdded bool
}

type BotOutgoingMessageResult struct {
	Sequence int64
	SendTime int64
	// ClientSequence and Random are the exact correlation values serialized in
	// the successful send request. Pointers preserve presence even when a value
	// is legitimately zero; Sequence remains the parsed server response value.
	ClientSequence *int64
	Random         *int32
}

type BotHistoryMessages struct {
	Messages          []BotIncomingMessage
	NextStartSequence *int64
}

type BotForwardedMessage struct {
	Sequence   int64
	SenderName string
	AvatarURL  string
	Timestamp  int64
	Segments   []IncomingSegment
}

type EssenceText struct{ Text string }

func (EssenceText) essenceSegment()  {}
func (s EssenceText) String() string { return s.Text }

type EssenceFace struct{ FaceID int32 }

func (EssenceFace) essenceSegment() {}
func (s EssenceFace) String() string {
	return fmt.Sprintf("[表情 %d]", s.FaceID)
}

type EssenceImage struct{ ImageURL string }

func (EssenceImage) essenceSegment() {}
func (EssenceImage) String() string  { return "[图片]" }

type EssenceVideo struct{ ThumbnailURL string }

func (EssenceVideo) essenceSegment() {}
func (EssenceVideo) String() string  { return "[视频]" }

type BotEssenceMessage struct {
	GroupUIN      int64
	MessageSeq    int64
	MessageTime   int64
	SenderUIN     int64
	SenderName    string
	OperatorUIN   int64
	OperatorName  string
	OperationTime int64
	Segments      []EssenceSegment
}

type BotEssenceMessageResult struct {
	Messages []BotEssenceMessage
	IsEnd    bool
}
