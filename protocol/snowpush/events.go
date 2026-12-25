package snowpush

// Common is embedded by every event so time and selfUin have one consistent
// representation across live pushes, history, KickNT and derived events.
type Common struct {
	Kind    string `json:"kind"`
	Time    int64  `json:"time"`
	SelfUin int64  `json:"selfUin"`
}

func (c Common) CommonFields() Common { return c }

// Event is implemented by all decoded and derived events.
type Event interface {
	CommonFields() Common
}

func common(kind string, time, selfUin int64) Common {
	return Common{Kind: kind, Time: time, SelfUin: selfUin}
}

// MessageEvent exposes common message data to filtering and history code.
type MessageEvent interface {
	Event
	messageElements() []Element
}

type FriendMessage struct {
	Common
	AutoReply             bool      `json:"autoReply,omitempty"`
	AutoReplyPresent      bool      `json:"-"`
	SenderUin             int64     `json:"senderUin"`
	SenderUid             string    `json:"senderUid"`
	PeerUin               int64     `json:"peerUin,omitempty"`
	MsgSeq                int64     `json:"msgSeq"`
	NtMsgSeq              int64     `json:"ntMsgSeq"`
	ClientSeq             int64     `json:"clientSeq"`
	SequenceAuthoritative bool      `json:"sequenceAuthoritative"`
	MsgId                 int64     `json:"msgId"`
	Elements              []Element `json:"elements"`
	SenderNick            string    `json:"senderNick"`
	InviteCardGroupUin    int64     `json:"inviteCardGroupUin,omitempty"`
	InviteCardSequence    int64     `json:"inviteCardSequence,omitempty"`
}

func (e *FriendMessage) messageElements() []Element { return e.Elements }

type GroupMessage struct {
	Common
	SenderUin  int64     `json:"senderUin"`
	SenderUid  string    `json:"senderUid,omitempty"`
	MsgSeq     int64     `json:"msgSeq"`
	MsgId      int64     `json:"msgId"`
	Elements   []Element `json:"elements"`
	GroupId    int64     `json:"groupId"`
	GroupName  string    `json:"groupName"`
	SenderNick string    `json:"senderNick"`
	SenderCard string    `json:"senderCard"`
	SenderRole string    `json:"senderRole"`
}

func (e *GroupMessage) messageElements() []Element { return e.Elements }

type TempMessage struct {
	Common
	AutoReply             bool      `json:"autoReply,omitempty"`
	AutoReplyPresent      bool      `json:"-"`
	SenderUin             int64     `json:"senderUin"`
	SenderUid             string    `json:"senderUid,omitempty"`
	MsgSeq                int64     `json:"msgSeq"`
	NtMsgSeq              int64     `json:"ntMsgSeq"`
	ClientSeq             int64     `json:"clientSeq"`
	SequenceAuthoritative bool      `json:"sequenceAuthoritative"`
	Elements              []Element `json:"elements"`
	GroupId               int64     `json:"groupId"`
	SenderNick            string    `json:"senderNick"`
}

func (e *TempMessage) messageElements() []Element { return e.Elements }

type FriendRecall struct {
	Common
	UserUin        int64  `json:"userUin"`
	UserUid        string `json:"userUid,omitempty"`
	MsgSeq         int64  `json:"msgSeq"`
	ClientSeq      int64  `json:"clientSeq"`
	RecalledBySelf bool   `json:"recalledBySelf"`
}

type FriendAdd struct {
	Common
	UserUin int64  `json:"userUin"`
	UserUid string `json:"userUid,omitempty"`
}

type FriendRequest struct {
	Common
	FromUin int64  `json:"fromUin"`
	FromUid string `json:"fromUid"`
	Message string `json:"message"`
	Flag    string `json:"flag"`
}

type FriendPoke struct {
	Common
	PeerUin      int64  `json:"peerUin"`
	SenderUin    int64  `json:"senderUin"`
	TargetUin    int64  `json:"targetUin"`
	Action       string `json:"action"`
	Suffix       string `json:"suffix"`
	ActionImgUrl string `json:"actionImgUrl"`
}

type FriendInputStatus struct {
	Common
	UserUin    int64  `json:"userUin"`
	UserUid    string `json:"userUid"`
	EventType  int64  `json:"eventType"`
	StatusText string `json:"statusText"`
}

type OnlineDevice struct {
	AppId      int64  `json:"appId"`
	InstanceId int64  `json:"instanceId"`
	ClientType int64  `json:"clientType"`
	Platform   int64  `json:"platform"`
	DeviceName string `json:"deviceName"`
	DeviceKind string `json:"deviceKind"`
}

type OnlineDevicesChanged struct {
	Common
	Devices []OnlineDevice `json:"devices"`
}

type FriendRemarkChanged struct {
	Common
	UserUid string `json:"userUid"`
	UserUin int64  `json:"userUin"`
	Remark  string `json:"remark"`
}

type FriendProfileLike struct {
	Common
	OperatorUin  int64  `json:"operatorUin"`
	OperatorNick string `json:"operatorNick"`
	Times        int64  `json:"times"`
}

type PttTransResult struct {
	Common
	MsgId uint64 `json:"msgId"`
	Text  string `json:"text"`
}

type GroupMemberJoin struct {
	Common
	GroupId     int64  `json:"groupId"`
	UserUin     int64  `json:"userUin"`
	UserUid     string `json:"userUid"`
	OperatorUin int64  `json:"operatorUin"`
	OperatorUid string `json:"operatorUid"`
	InvitorUin  int64  `json:"invitorUin,omitempty"`
	InvitorUid  string `json:"invitorUid,omitempty"`
	JoinType    string `json:"joinType,omitempty"`
}

type GroupMemberLeave struct {
	Common
	GroupId     int64  `json:"groupId"`
	UserUin     int64  `json:"userUin"`
	UserUid     string `json:"userUid"`
	OperatorUin int64  `json:"operatorUin"`
	OperatorUid string `json:"operatorUid"`
	LeaveType   string `json:"leaveType"`
}

type GroupAdmin struct {
	Common
	GroupId int64 `json:"groupId"`
	UserUin int64 `json:"userUin"`
	Set     bool  `json:"set"`
}

type GroupInvite struct {
	Common
	GroupId    int64  `json:"groupId"`
	FromUin    int64  `json:"fromUin"`
	FromUid    string `json:"fromUid"`
	InvitedUin int64  `json:"invitedUin,omitempty"`
	InvitedUid string `json:"invitedUid,omitempty"`
	SubType    string `json:"subType"`
	Message    string `json:"message"`
	Flag       string `json:"flag"`
}

type GroupMute struct {
	Common
	GroupId     int64  `json:"groupId"`
	OperatorUin int64  `json:"operatorUin"`
	OperatorUid string `json:"operatorUid,omitempty"`
	UserUin     int64  `json:"userUin"`
	UserUid     string `json:"userUid,omitempty"`
	Duration    int64  `json:"duration"`
}

type GroupRecall struct {
	Common
	GroupId     int64  `json:"groupId"`
	OperatorUin int64  `json:"operatorUin"`
	OperatorUid string `json:"operatorUid,omitempty"`
	AuthorUin   int64  `json:"authorUin"`
	AuthorUid   string `json:"authorUid,omitempty"`
	MsgSeq      int64  `json:"msgSeq"`
}

type GroupMsgEmojiLike struct {
	Common
	GroupId     int64  `json:"groupId"`
	OperatorUin int64  `json:"operatorUin"`
	OperatorUid string `json:"operatorUid"`
	MsgSeq      int64  `json:"msgSeq"`
	EmojiId     string `json:"emojiId"`
	Count       int64  `json:"count"`
	IsAdd       bool   `json:"isAdd"`
}

type GroupPoke struct {
	Common
	GroupId      int64  `json:"groupId"`
	UserUin      int64  `json:"userUin"`
	TargetUin    int64  `json:"targetUin"`
	Action       string `json:"action"`
	Suffix       string `json:"suffix"`
	ActionImgUrl string `json:"actionImgUrl"`
}

type GroupEssence struct {
	Common
	GroupId     int64 `json:"groupId"`
	SenderUin   int64 `json:"senderUin"`
	OperatorUin int64 `json:"operatorUin"`
	MsgSeq      int64 `json:"msgSeq"`
	Random      int64 `json:"random"`
	Set         bool  `json:"set"`
}

type GroupTitleChange struct {
	Common
	GroupId int64  `json:"groupId"`
	UserUin int64  `json:"userUin"`
	Title   string `json:"title"`
}

type GroupNameChange struct {
	Common
	GroupId     int64  `json:"groupId"`
	OperatorUin int64  `json:"operatorUin"`
	OperatorUid string `json:"operatorUid,omitempty"`
	Name        string `json:"name"`
}

// GroupCardChange is derived from a known member's non-empty old card and a
// different non-empty card observed on a group message.
type GroupCardChange struct {
	Common
	GroupId int64  `json:"groupId"`
	UserUin int64  `json:"userUin"`
	CardNew string `json:"cardNew"`
	CardOld string `json:"cardOld"`
}

// BotOffline is the independent KickNT event. Title maps to Tag and Tips maps
// to Message, matching SnowLuma rather than Acidify's BotOfflineEvent.
type BotOffline struct {
	Common
	Tag     string `json:"tag"`
	Message string `json:"message"`
}
