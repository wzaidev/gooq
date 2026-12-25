// Package group implements Acidify's group SSO/OIDB services.
package group

import "errors"

// GroupMsgMask is a group's message-notification setting.
type GroupMsgMask int32

const (
	GroupMsgMaskNotify    GroupMsgMask = 1
	GroupMsgMaskAssistant GroupMsgMask = 2
	GroupMsgMaskShield    GroupMsgMask = 3
	GroupMsgMaskReceive   GroupMsgMask = 4
)

// GroupMsgMaskFromValue applies Acidify's fallback for unknown mask values.
func GroupMsgMaskFromValue(value int32) GroupMsgMask {
	switch GroupMsgMask(value) {
	case GroupMsgMaskNotify, GroupMsgMaskAssistant, GroupMsgMaskShield, GroupMsgMaskReceive:
		return GroupMsgMask(value)
	default:
		return GroupMsgMaskNotify
	}
}

// GroupMemberRole is a member's protocol permission level.
type GroupMemberRole int32

const (
	GroupMemberRoleMember GroupMemberRole = 0
	GroupMemberRoleOwner  GroupMemberRole = 1
	GroupMemberRoleAdmin  GroupMemberRole = 2
)

// GroupMemberRoleFromValue applies Acidify's fallback for unknown permissions.
func GroupMemberRoleFromValue(value int32) GroupMemberRole {
	switch GroupMemberRole(value) {
	case GroupMemberRoleMember, GroupMemberRoleOwner, GroupMemberRoleAdmin:
		return GroupMemberRole(value)
	default:
		return GroupMemberRoleMember
	}
}

// RequestState is the state carried by a group join request.
type RequestState int32

const (
	RequestStateDefault  RequestState = 0
	RequestStatePending  RequestState = 1
	RequestStateAccepted RequestState = 2
	RequestStateRejected RequestState = 3
)

// RequestStateFromValue applies Acidify's fallback for unknown request states.
func RequestStateFromValue(value int32) RequestState {
	switch RequestState(value) {
	case RequestStateDefault, RequestStatePending, RequestStateAccepted, RequestStateRejected:
		return RequestState(value)
	default:
		return RequestStateDefault
	}
}

// GroupData is the public group information returned by FetchGroups.
type GroupData struct {
	Uin                 int64
	Name                string
	MemberCount         int32
	Capacity            int32
	Remark              string
	CreatedAt           int64
	Description         string
	Question            string
	AnnouncementPreview string
	MsgMask             GroupMsgMask
}

// GroupMemberData is the public member information returned by FetchGroupMembers.
type GroupMemberData struct {
	Uin          int64
	Uid          string
	Nickname     string
	Card         string
	SpecialTitle string
	Level        int32
	JoinedAt     int64
	LastSpokeAt  int64
	MutedUntil   *int64
	Role         GroupMemberRole
}

// GroupMessageReactionUser describes one user who added a reaction.
type GroupMessageReactionUser struct {
	Uin       int64
	Nickname  string
	AvatarUrl string
}

// GroupNotificationUser is the raw UID-based user form in a notification.
// Resolving a UID to a UIN is deliberately left to the caller, as in Acidify's
// GroupOps layer.
type GroupNotificationUser struct {
	Uid      string
	Nickname string
}

// GroupNotificationGroup is the raw group form in a notification.
type GroupNotificationGroup struct {
	GroupUin  int64
	GroupName string
}

// GroupNotification preserves every field of the OIDB GroupNotification schema.
// RequestState remains numeric here so unknown server values are not discarded;
// RequestStateFromValue provides the public-enum conversion.
type GroupNotification struct {
	Sequence     int64
	NotifyType   int32
	RequestState int32
	Group        GroupNotificationGroup
	User1        GroupNotificationUser
	User2        *GroupNotificationUser
	User3        *GroupNotificationUser
	Time         int32
	Comment      string
}

type FetchGroupMembersInput struct {
	GroupUin int64
	// Cookie is nil for the first page. A non-nil empty cookie remains explicit,
	// matching the nullable protobuf bytes field.
	Cookie []byte
}

type FetchGroupMembersResult struct {
	Cookie         []byte
	MemberDataList []GroupMemberData
}

type FetchGroupExtraInfoInput struct {
	GroupUin int64
}

type FetchGroupExtraInfoResult struct {
	LatestMessageSeq int64
	MsgMask          GroupMsgMask
	IsWholeMuted     bool
}

type FetchGroupNotificationsInput struct {
	StartSequence int64
	Count         int32
}

type FetchGroupNotificationsResult struct {
	NextSequence  int64
	Notifications []GroupNotification
}

// NextPageSequence implements GroupOps' nullable next-token convention: zero
// means that there is no next page.
func (r FetchGroupNotificationsResult) NextPageSequence() *int64 {
	if r.NextSequence == 0 {
		return nil
	}
	next := r.NextSequence
	return &next
}

type FetchGroupMessageReactionUsersInput struct {
	GroupUin int64
	Sequence int64
	Code     string
	Type     int32
	// Count defaults to 50 when nil. A pointer to zero explicitly requests zero,
	// preserving the full Kotlin request API rather than conflating zero with unset.
	Count *int32
	// Cookie is nil for the first page. Empty cookies are omitted on requests.
	Cookie *string
}

type FetchGroupMessageReactionUsersResult struct {
	Users  []GroupMessageReactionUser
	Cookie *string
	IsEnd  bool
}

type SendGroupNudgeInput struct {
	GroupUin  int64
	TargetUin int64
}

type SetGroupEssenceMessageInput struct {
	GroupUin int64
	Sequence int64
	Random   int32
}

type SetGroupMessageReactionInput struct {
	GroupUin int64
	Sequence int64
	Code     string
	Type     int32
}

type SetGroupNameInput struct {
	GroupUin  int64
	GroupName string
}

type SetGroupRequestInput struct {
	GroupUin  int64
	Sequence  int64
	EventType int32
	// Accept is the protocol value: 1 accepts and 2 rejects. GroupOps maps its
	// boolean decision to these values; CallSetGroupRequestDecision does the same.
	Accept int32
	Reason string
}

type SetGroupWholeMuteInput struct {
	GroupUin int64
	IsMute   bool
}

type SetMemberAdminInput struct {
	GroupUin  int64
	MemberUid string
	IsAdmin   bool
}

type SetMemberCardInput struct {
	GroupUin  int64
	MemberUid string
	Card      string
}

type SetMemberMuteInput struct {
	GroupUin  int64
	MemberUid string
	Duration  int32
}

type SetMemberTitleInput struct {
	GroupUin     int64
	MemberUid    string
	SpecialTitle string
}

type QuitGroupInput struct {
	GroupUin int64
}

type KickMemberInput struct {
	GroupUin         int64
	MemberUid        string
	RejectAddRequest bool
	Reason           string
}

var (
	// ErrEmptyReactionCode is GroupOps' code.isNotEmpty validation failure.
	ErrEmptyReactionCode = errors.New("code 不能为空")
	// ErrMemberTitleTooLong is GroupOps' UTF-8 byte-length validation failure.
	ErrMemberTitleTooLong = errors.New("专属头衔长度不能超过 18 个字节")
)
