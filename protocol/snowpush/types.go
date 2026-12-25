package snowpush

import (
	"context"
	"time"

	"github.com/wzaidev/gooq/wire"
)

const (
	MsgPushCmd              = "trpc.msg.olpush.OlPushService.MsgPush"
	KickNTCmd               = "trpc.qq_new_tech.status_svc.StatusService.KickNT"
	ClientMessageReceiptCmd = "ClientMessageReceipt"
	SsoGetGroupMsgCmd       = "trpc.msg.register_proxy.RegisterProxy.SsoGetGroupMsg"
	SsoGetC2cMsgCmd         = "trpc.msg.register_proxy.RegisterProxy.SsoGetC2cMsg"
	SsoGetRoamMsgCmd        = "trpc.msg.register_proxy.RegisterProxy.SsoGetRoamMsg"
)

const (
	PkgForwardFakePrivateMessage = 9
	PkgGroupMemberJoin           = 33
	PkgGroupMemberLeave          = 34
	PkgGroupAdmin                = 44
	PkgGroupMessage              = 82
	PkgGroupJoinRequest          = 84
	PkgGroupSelfJoined           = 85
	PkgGroupInvite               = 87
	PkgTempMessage               = 141
	PkgPrivateMessage            = 166
	PkgPrivateRecordMessage      = 208
	PkgGroupRequestInvitation    = 525
	PkgEvent0x210                = 528
	PkgPrivateFileMessage        = 529
	PkgEvent0x2dc                = 732
)

// Packet is the transport-neutral subset of packet metadata used by SnowLuma.
type Packet struct {
	ServiceCmd string
	Source     string
	Uin        string
	SeqId      int64
	RetCode    int32
	Body       []byte
}

// Element is a decoder-neutral rich-message element. Data retains the concrete
// value supplied by an application's BodyDecoder; Type and Text cover the
// common textual representation used by history and filtering code.
type Element struct {
	Type   string `json:"type"`
	Text   string `json:"text,omitempty"`
	FaceId int64  `json:"faceId,omitempty"`
	Data   any    `json:"-"`
}

// FriendInfo, GroupInfo and GroupMemberInfo are read-only identity snapshots.
type FriendInfo struct {
	Uin      int64
	Uid      string
	Nickname string
}

type GroupInfo struct {
	GroupId   int64
	GroupName string
}

type GroupMemberInfo struct {
	Uin      int64
	Uid      string
	Nickname string
	Card     string
	Role     string
}

// IdentityResolver performs only cache lookups. A miss is not an error and is
// represented by ok=false; decoders then publish a graceful zero UIN.
type IdentityResolver interface {
	FindUinByUid(uid string, groupId int64) (uin int64, ok bool)
}

type FriendFinder interface {
	FindFriend(uin int64) (FriendInfo, bool)
}

type GroupFinder interface {
	FindGroup(groupId int64) (GroupInfo, bool)
}

type GroupMemberFinder interface {
	FindGroupMember(groupId, uin int64) (GroupMemberInfo, bool)
}

// BodyDecoder converts a generated MessageBody value to application elements.
type BodyDecoder interface {
	DecodeBody(body wire.Message, group bool) ([]Element, error)
}

type BodyDecoderFunc func(body wire.Message, group bool) ([]Element, error)

func (f BodyDecoderFunc) DecodeBody(body wire.Message, group bool) ([]Element, error) {
	return f(body, group)
}

// DatalineDecoder is tried before ordinary friend-message body decoding.
type DatalineDecoder interface {
	DecodeDatalineFriend(ctx *Context) (event *FriendMessage, handled bool, err error)
}

type DatalineDecoderFunc func(ctx *Context) (event *FriendMessage, handled bool, err error)

func (f DatalineDecoderFunc) DecodeDatalineFriend(ctx *Context) (*FriendMessage, bool, error) {
	return f(ctx)
}

// MessageDecision mirrors SnowLuma's post-decode survival states.
type MessageDecision string

const (
	DropControl   MessageDecision = "drop-control"
	DropReceipt   MessageDecision = "drop-receipt"
	DropBlank     MessageDecision = "drop-blank"
	KeepUndecoded MessageDecision = "keep-undecoded"
	Keep          MessageDecision = "keep"
)

// MessageFilter owns blank/control/offline-receipt policy. Keeping it here as
// an interface avoids a second, subtly different blank-message implementation.
type MessageFilter interface {
	ClassifyMessage(ctx *Context, elements []Element) MessageDecision
}

type MessageFilterFunc func(ctx *Context, elements []Element) MessageDecision

func (f MessageFilterFunc) ClassifyMessage(ctx *Context, elements []Element) MessageDecision {
	return f(ctx, elements)
}

// SystemPushDedup runs before registry dispatch. Identity derivation and the
// native route table belong to the injected implementation.
type SystemPushDedup interface {
	Duplicate(ctx *Context) (bool, error)
}

type SystemPushDedupFunc func(ctx *Context) (bool, error)

func (f SystemPushDedupFunc) Duplicate(ctx *Context) (bool, error) { return f(ctx) }

// InviteCardHook extracts invitation-card facts from already decoded elements.
// It must not mutate Identity or dispatch an invitation itself.
type InviteCardHook interface {
	DecorateInviteCard(ctx *Context, message *FriendMessage) error
}

type InviteCardHookFunc func(ctx *Context, message *FriendMessage) error

func (f InviteCardHookFunc) DecorateInviteCard(ctx *Context, message *FriendMessage) error {
	return f(ctx, message)
}

// Dependencies are optional except where an operation explicitly needs a
// sender. Nil policy hooks fail open; nil lookups simply leave IDs unresolved.
type Dependencies struct {
	SelfUin int64
	SelfUid string

	Identity IdentityResolver
	Friends  FriendFinder
	Groups   GroupFinder
	Members  GroupMemberFinder

	BodyDecoder BodyDecoder
	Dataline    DatalineDecoder
	Filter      MessageFilter
	Dedup       SystemPushDedup
	InviteCards InviteCardHook

	// OnError receives errors swallowed by Decode/Parse. DecodeOrThrow and all
	// network methods return those errors directly instead.
	OnError func(error)
	// OnUndecoded is called for KeepUndecoded message events.
	OnUndecoded func(*Context, Event)
}

// PacketResult is the transport response required by history operations.
type PacketResult struct {
	Success      bool
	GotResponse  bool
	ResponseData []byte
	ErrorMessage string
}

// PacketSender is shared by raw history calls and client-message lookups.
type PacketSender interface {
	SendPacket(ctx context.Context, serviceCmd string, body []byte, timeout time.Duration) (PacketResult, error)
}

type PacketSenderFunc func(ctx context.Context, serviceCmd string, body []byte, timeout time.Duration) (PacketResult, error)

func (f PacketSenderFunc) SendPacket(ctx context.Context, serviceCmd string, body []byte, timeout time.Duration) (PacketResult, error) {
	return f(ctx, serviceCmd, body, timeout)
}
