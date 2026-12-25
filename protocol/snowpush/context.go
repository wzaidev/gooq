package snowpush

import (
	"strconv"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

// Head is the normalized ContentHead used by all decoders.
type Head struct {
	MsgType          int64
	SubType          int64
	C2cCmd           int64
	Sequence         int64
	AutoReply        bool
	AutoReplyPresent bool
	NtMsgSeq         int64
	Timestamp        int64
	MsgId            int64
}

// Context is shared by live pushes and history. Historical contexts must not
// replay live-only identity observations or remark side effects.
type Context struct {
	Head         Head
	FromUin      int64
	FromUid      string
	SelfUin      int64
	Content      []byte
	Body         wire.Message
	ResponseHead wire.Message
	Message      wire.Message
	Historical   bool
	Deps         Dependencies
}

// BuildContext decodes the generated PushMsg schema and constructs a live
// context. Empty packets and packets without message/contentHead return nil.
func BuildContext(pkt Packet, deps Dependencies) (*Context, error) {
	if len(pkt.Body) == 0 {
		return nil, nil
	}
	push, err := decode(schemas.MessagePushMsgSchema, pkt.Body, "PushMsg")
	if err != nil {
		return nil, err
	}
	message, ok := child(push, "message")
	if !ok {
		return nil, nil
	}
	selfUin := deps.SelfUin
	if pkt.Uin != "" {
		if parsed, err := strconv.ParseInt(pkt.Uin, 10, 64); err == nil {
			selfUin = parsed
		}
	}
	return BuildContextFromMessage(message, selfUin, deps, false)
}

// BuildContextFromMessage reuses the live decoder for one extracted history or
// push message. historical defaults are explicit to prevent accidental cache
// side effects when fetching old messages.
func BuildContextFromMessage(msg wire.Message, selfUin int64, deps Dependencies, historical bool) (*Context, error) {
	contentHead, ok := child(msg, "contentHead")
	if !ok {
		return nil, nil
	}
	responseHead, _ := child(msg, "responseHead")
	body, _ := child(msg, "body")
	autoReply := int64Field(contentHead, "autoReply")
	head := Head{
		MsgType:          int64Field(contentHead, "msgType"),
		SubType:          int64Field(contentHead, "subType"),
		C2cCmd:           int64Field(contentHead, "c2cCmd"),
		Sequence:         int64Field(contentHead, "sequence"),
		AutoReply:        autoReply != 0,
		AutoReplyPresent: present(contentHead, "autoReply") && autoReply != 0,
		NtMsgSeq:         int64Field(contentHead, "ntMsgSeq"),
		Timestamp:        int64Field(contentHead, "timestamp"),
		MsgId:            int64Field(contentHead, "msgId"),
	}
	return &Context{
		Head:         head,
		FromUin:      int64Field(responseHead, "fromUin"),
		FromUid:      stringField(responseHead, "fromUid"),
		SelfUin:      selfUin,
		Content:      bytesField(body, "msgContent"),
		Body:         body,
		ResponseHead: responseHead,
		Message:      msg,
		Historical:   historical,
		Deps:         deps,
	}, nil
}

func resolveUid(deps Dependencies, groupId int64, uid string) int64 {
	if uid == "" || deps.Identity == nil {
		return 0
	}
	uin, ok := deps.Identity.FindUinByUid(uid, groupId)
	if !ok || uin <= 0 {
		return 0
	}
	return uin
}

// c2cRoutingUin prefers the UID cache entry on this exact routing hop, then
// uses that hop's own wire UIN. It never borrows an unrelated header UIN.
func c2cRoutingUin(deps Dependencies, uid string, wireUin int64) int64 {
	if resolved := resolveUid(deps, 0, uid); resolved > 0 {
		return resolved
	}
	if wireUin > 0 {
		return wireUin
	}
	return 0
}

func responseGroup(ctx *Context) (wire.Message, bool) {
	return child(ctx.ResponseHead, "grp")
}

func responseForward(ctx *Context) (wire.Message, bool) {
	return child(ctx.ResponseHead, "forward")
}
