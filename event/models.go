package event

import (
	"fmt"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/android"
	"github.com/wzaidev/gooq/message"
	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	"github.com/wzaidev/gooq/protocol/tlv"
)

// AcidifyEvent is the Kotlin-compatible name for Event.
type AcidifyEvent = Event

type QRCodeGeneratedEvent struct {
	URL string
	PNG []byte
}

func (QRCodeGeneratedEvent) event() {}

// String deliberately excludes the PNG bytes, as Acidify's event does.
func (e QRCodeGeneratedEvent) String() string {
	return fmt.Sprintf("QRCodeGeneratedEvent(url=%s)", e.URL)
}

type QRCodeStateQueryEvent struct {
	State tlv.QRCodeState
}

func (QRCodeStateQueryEvent) event() {}

type SessionStoreUpdatedEvent struct {
	SessionStore *common.SessionStore
}

func (SessionStoreUpdatedEvent) event() {}

type AndroidSessionStoreUpdatedEvent struct {
	SessionStore *android.SessionStore
}

func (AndroidSessionStoreUpdatedEvent) event() {}

type MessageReceiveEvent struct {
	Message *message.BotIncomingMessage
}

func (MessageReceiveEvent) event() {}

// DatalineMessageReceivedEvent is a cross-device Dataline (0x211_0x7,
// chat_type = 8) message received from or echoed to another logged-in device
// of the current account.
type DatalineMessageReceivedEvent struct {
	Message *datalinemodel.DatalineMessage
}

func (DatalineMessageReceivedEvent) event() {}

// VoiceTranscribedEvent is emitted when an asynchronous voice transcription
// push (0x210 subtype 61) completes.
type VoiceTranscribedEvent struct {
	RequestID int64
	SenderUIN int64
	FileID    string
	Text      string
}

func (VoiceTranscribedEvent) event() {}

type MessageRecallEvent struct {
	Scene         message.MessageScene
	PeerUIN       int64
	MessageSeq    int64
	SenderUIN     int64
	SenderUID     string
	OperatorUIN   int64
	OperatorUID   string
	DisplaySuffix string
}

func (MessageRecallEvent) event() {}

type PinChangedEvent struct {
	Scene    message.MessageScene
	PeerUIN  int64
	IsPinned bool
}

func (PinChangedEvent) event() {}

type FriendRequestEvent struct {
	InitiatorUIN int64
	InitiatorUID string
	Comment      string
	Via          string
}

func (FriendRequestEvent) event() {}

type FriendNudgeEvent struct {
	UserUIN             int64
	UserUID             string
	IsSelfSend          bool
	IsSelfReceive       bool
	DisplayAction       string
	DisplaySuffix       string
	DisplayActionImgURL string
}

func (FriendNudgeEvent) event() {}

type FriendFileUploadEvent struct {
	UserUIN  int64
	UserUID  string
	FileID   string
	FileName string
	FileSize int64
	FileHash string
	IsSelf   bool
}

func (FriendFileUploadEvent) event() {}

type FriendDoNotDisturbChangeEvent struct {
	UserUIN        int64
	UserUID        string
	IsDoNotDisturb bool
}

func (FriendDoNotDisturbChangeEvent) event() {}

type FriendSpecialCareChangeEvent struct {
	UserUIN           int64
	UserUID           string
	IsSpecialCare     *bool
	IsSpecialCareZone *bool
	SpecialCareRingID *string
}

func (FriendSpecialCareChangeEvent) event() {}

type FriendDeletedEvent struct {
	UserUIN int64
	UserUID string
}

func (FriendDeletedEvent) event() {}

type FriendCategoriesChangedEvent struct{}

func (FriendCategoriesChangedEvent) event() {}

type GroupJoinRequestEvent struct {
	GroupUIN        int64
	NotificationSeq int64
	IsFiltered      bool
	InitiatorUIN    int64
	InitiatorUID    string
	Comment         string
}

func (GroupJoinRequestEvent) event() {}

type GroupInvitedJoinRequestEvent struct {
	GroupUIN        int64
	NotificationSeq int64
	InitiatorUIN    int64
	InitiatorUID    string
	TargetUserUIN   int64
	TargetUserUID   string
}

func (GroupInvitedJoinRequestEvent) event() {}

type GroupInvitationEvent struct {
	GroupUIN      int64
	InvitationSeq int64
	InitiatorUIN  int64
	InitiatorUID  string
}

func (GroupInvitationEvent) event() {}

type GroupAdminChangeEvent struct {
	GroupUIN    int64
	UserUIN     int64
	UserUID     string
	OperatorUIN int64
	OperatorUID string
	IsSet       bool
}

func (GroupAdminChangeEvent) event() {}

type GroupMemberIncreaseEvent struct {
	GroupUIN    int64
	UserUIN     int64
	UserUID     string
	OperatorUIN *int64
	OperatorUID *string
	InvitorUIN  *int64
	InvitorUID  *string
}

func (GroupMemberIncreaseEvent) event() {}

type GroupMemberDecreaseEvent struct {
	GroupUIN    int64
	UserUIN     int64
	UserUID     string
	OperatorUIN *int64
	OperatorUID *string
}

func (GroupMemberDecreaseEvent) event() {}

type GroupDisbandEvent struct {
	GroupUIN    int64
	OperatorUIN int64
	OperatorUID string
}

func (GroupDisbandEvent) event() {}

type GroupMuteEvent struct {
	GroupUIN    int64
	UserUIN     int64
	UserUID     string
	OperatorUIN int64
	OperatorUID string
	Duration    int32
}

func (GroupMuteEvent) event() {}

type GroupWholeMuteEvent struct {
	GroupUIN    int64
	OperatorUIN int64
	OperatorUID string
	IsMute      bool
}

func (GroupWholeMuteEvent) event() {}

type GroupNudgeEvent struct {
	GroupUIN            int64
	SenderUIN           int64
	SenderUID           string
	ReceiverUIN         int64
	ReceiverUID         string
	DisplayAction       string
	DisplaySuffix       string
	DisplayActionImgURL string
}

func (GroupNudgeEvent) event() {}

type GroupEssenceMessageChangeEvent struct {
	GroupUIN    int64
	MessageSeq  int64
	OperatorUIN int64
	IsSet       bool
}

func (GroupEssenceMessageChangeEvent) event() {}

type GroupSpecialTitleGrantEvent struct {
	GroupUIN     int64
	UserUIN      int64
	SpecialTitle string
}

func (GroupSpecialTitleGrantEvent) event() {}

type GroupMessageReactionEvent struct {
	GroupUIN   int64
	UserUIN    int64
	UserUID    string
	MessageSeq int64
	FaceID     string
	Type       int32
	IsAdd      bool
}

func (GroupMessageReactionEvent) event() {}

type GroupNameChangeEvent struct {
	GroupUIN     int64
	NewGroupName string
	OperatorUIN  int64
	OperatorUID  string
}

func (GroupNameChangeEvent) event() {}

type GroupMsgMaskChangeEvent struct {
	GroupUIN int64
	MsgMask  groupservice.GroupMsgMask
}

func (GroupMsgMaskChangeEvent) event() {}

type GroupFileUploadEvent struct {
	GroupUIN int64
	UserUIN  int64
	UserUID  string
	FileID   string
	FileName string
	FileSize int64
}

func (GroupFileUploadEvent) event() {}
