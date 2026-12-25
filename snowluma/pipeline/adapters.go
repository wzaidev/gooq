package pipeline

import (
	"context"
	"fmt"
	"math"

	messagesnowluma "github.com/wzaidev/gooq/message/snowluma"
	"github.com/wzaidev/gooq/protocol/dataline"
	"github.com/wzaidev/gooq/protocol/msgpush"
	"github.com/wzaidev/gooq/protocol/snowpush"
	"github.com/wzaidev/gooq/snowluma/identity"
	"github.com/wzaidev/gooq/wire"
)

// RichBodyDecoder connects the generated-schema rich decoder to snowpush while
// retaining each concrete SnowLuma element in Element.Data.
type RichBodyDecoder struct {
	Diagnostics func(messagesnowluma.Diagnostic)
}

func (d RichBodyDecoder) DecodeBody(body wire.Message, group bool) ([]snowpush.Element, error) {
	options := []messagesnowluma.Option{}
	if d.Diagnostics != nil {
		options = append(options, messagesnowluma.WithDiagnosticSink(messagesnowluma.DiagnosticSink(d.Diagnostics)))
	}
	result := messagesnowluma.DecodeRichBodyResult(body, group, options...)
	elements := make([]snowpush.Element, 0, len(result.Elements))
	for _, decoded := range result.Elements {
		elements = append(elements, neutralElement(decoded))
	}
	return elements, nil
}

func neutralElement(decoded messagesnowluma.Element) snowpush.Element {
	element := snowpush.Element{Type: string(decoded.Type()), Data: decoded}
	switch typed := decoded.(type) {
	case *messagesnowluma.TextElement:
		element.Text = typed.Text
	case *messagesnowluma.AtElement:
		element.Text = typed.Text
	case *messagesnowluma.FaceElement:
		element.FaceId = typed.FaceID
	case *messagesnowluma.JSONElement:
		element.Text = typed.Text
	case *messagesnowluma.XMLElement:
		element.Text = typed.Text
	case *messagesnowluma.MarkdownElement:
		element.Text = typed.Text
	case *messagesnowluma.MarketFaceElement:
		element.Text = typed.Text
	case *messagesnowluma.FileElement:
		element.Text = typed.FileName
	case *messagesnowluma.FlashFileElement:
		element.Text = typed.FileName
	}
	return element
}

// NativeDedup applies QQ NT's composite system-message key before any route
// decoder or identity side effect runs.
type NativeDedup struct {
	Tracker *msgpush.SysMsgDedup
}

func (d NativeDedup) Duplicate(ctx *snowpush.Context) (bool, error) {
	if d.Tracker == nil {
		return false, nil
	}
	adapted, err := nativeContext(ctx)
	if err != nil {
		return false, err
	}
	return d.Tracker.SeenContextDuplicate(adapted), nil
}

// NativeFilter applies control and offline-receipt suppression before blank or
// undecoded survival, using the original generated MessageBody.
type NativeFilter struct{}

func (NativeFilter) ClassifyMessage(ctx *snowpush.Context, elements []snowpush.Element) snowpush.MessageDecision {
	adapted, err := nativeContext(ctx)
	if err != nil {
		// BuildContext has already established contentHead. Fail open here so a
		// malformed optional body cannot turn a readable event into a blank drop.
		return snowpush.Keep
	}
	survival := msgpush.ClassifyMessageSurvival(adapted.Head, len(elements), adapted.Body)
	switch survival {
	case msgpush.DropControl:
		return snowpush.DropControl
	case msgpush.DropReceipt:
		return snowpush.DropReceipt
	case msgpush.DropBlank:
		return snowpush.DropBlank
	case msgpush.KeepUndecoded:
		return snowpush.KeepUndecoded
	default:
		return snowpush.Keep
	}
}

func nativeContext(ctx *snowpush.Context) (msgpush.Context, error) {
	if ctx == nil || ctx.Message == nil {
		return msgpush.Context{}, fmt.Errorf("snowluma pipeline: missing generated push message")
	}
	adapted, ok := msgpush.ContextFromWire(ctx.Message, uint32(ctx.SelfUin))
	if !ok {
		return msgpush.Context{}, fmt.Errorf("snowluma pipeline: generated push message has no content head")
	}
	return adapted, nil
}

// DatalineDecoder gives dataline 529/7 messages exclusive ownership of a push
// before the ordinary private-file/body decoder can emit a second event.
type DatalineDecoder struct{}

func (DatalineDecoder) DecodeDatalineFriend(ctx *snowpush.Context) (*snowpush.FriendMessage, bool, error) {
	adapted, err := nativeContext(ctx)
	if err != nil {
		return nil, false, err
	}
	decoded, err := dataline.TryDecodeFriendMessage(adapted)
	if err != nil || decoded == nil {
		return nil, false, err
	}
	event := &snowpush.FriendMessage{
		Common: snowpush.Common{
			Kind: decoded.Kind, Time: int64(decoded.Time), SelfUin: int64(decoded.SelfUIN),
		},
		SenderUin: int64(decoded.SenderUIN), SenderUid: decoded.SenderUID,
		MsgSeq: int64(decoded.MsgSeq), NtMsgSeq: int64(decoded.NTMsgSeq), ClientSeq: int64(decoded.ClientSeq),
		SequenceAuthoritative: decoded.SequenceAuthoritative, MsgId: int64(decoded.MsgID),
		SenderNick: decoded.SenderNick, Elements: make([]snowpush.Element, 0, len(decoded.Elements)),
	}
	if decoded.PeerUIN != nil {
		event.PeerUin = int64(*decoded.PeerUIN)
	}
	for _, item := range decoded.Elements {
		switch item.Type {
		case dataline.ElementText:
			concrete := &messagesnowluma.TextElement{Text: item.Text}
			event.Elements = append(event.Elements, snowpush.Element{Type: string(concrete.Type()), Text: item.Text, Data: concrete})
		case dataline.ElementFile:
			concrete := &messagesnowluma.FileElement{FileID: item.FileID, FileName: item.FileName, MD5Hex: item.MD5Hex}
			if item.FileSize != nil {
				concrete.FileSize = *item.FileSize
			}
			event.Elements = append(event.Elements, snowpush.Element{Type: string(concrete.Type()), Text: item.FileName, Data: concrete})
		}
	}
	return event, true, nil
}

// InviteCardHook decorates a decoded friend message with the authoritative
// group/sequence tuple from its first recognized invitation JSON card.
type InviteCardHook struct{}

func (InviteCardHook) DecorateInviteCard(_ *snowpush.Context, message *snowpush.FriendMessage) error {
	if message == nil {
		return nil
	}
	for _, element := range message.Elements {
		if element.Type != string(messagesnowluma.ElementJSON) {
			continue
		}
		text := element.Text
		if concrete, ok := element.Data.(*messagesnowluma.JSONElement); ok {
			text = concrete.Text
		}
		card, found, err := messagesnowluma.ParseGroupInviteCard(text)
		if err != nil {
			return err
		}
		if found {
			message.InviteCardGroupUin = card.GroupUIN
			message.InviteCardSequence = card.Sequence
			break
		}
	}
	return nil
}

func warnUndecoded(ctx *snowpush.Context, event snowpush.Event, warn func(string)) {
	if warn == nil || ctx == nil || event == nil {
		return
	}
	adapted, err := nativeContext(ctx)
	if err != nil {
		return
	}
	msgpush.WarnUndecodedMessage(msgpush.UndecodedMessageInfo{
		Kind: event.CommonFields().Kind, Head: adapted.Head, FromUIN: adapted.FromUIN, Body: adapted.Body,
	}, warn)
}

type identityView struct {
	service *identity.Service
}

func (v identityView) FindUinByUid(uid string, groupID int64) (int64, bool) {
	if v.service == nil || groupID < 0 {
		return 0, false
	}
	var uin uint64
	var found bool
	if groupID > 0 {
		uin, found = v.service.FindUINByUID(uid, uint64(groupID))
	} else {
		uin, found = v.service.FindUINByUID(uid)
	}
	return signedUIN(uin, found)
}

func (v identityView) FindFriend(uin int64) (snowpush.FriendInfo, bool) {
	if v.service == nil || uin <= 0 {
		return snowpush.FriendInfo{}, false
	}
	friend, found := v.service.FindFriend(uint64(uin))
	if !found {
		return snowpush.FriendInfo{}, false
	}
	return snowpush.FriendInfo{Uin: uin, Uid: friend.UID, Nickname: friend.Nickname}, true
}

func (v identityView) FindGroup(groupID int64) (snowpush.GroupInfo, bool) {
	if v.service == nil || groupID <= 0 {
		return snowpush.GroupInfo{}, false
	}
	group, found := v.service.FindGroup(uint64(groupID))
	if !found {
		return snowpush.GroupInfo{}, false
	}
	return snowpush.GroupInfo{GroupId: groupID, GroupName: group.GroupName}, true
}

func (v identityView) FindGroupMember(groupID, uin int64) (snowpush.GroupMemberInfo, bool) {
	if v.service == nil || groupID <= 0 || uin <= 0 {
		return snowpush.GroupMemberInfo{}, false
	}
	member, found := v.service.FindGroupMember(uint64(groupID), uint64(uin))
	if !found {
		return snowpush.GroupMemberInfo{}, false
	}
	return snowpush.GroupMemberInfo{
		Uin: uin, Uid: member.UID, Nickname: member.Nickname, Card: member.Card, Role: member.Role,
	}, true
}

func signedUIN(uin uint64, found bool) (int64, bool) {
	if !found || uin == 0 || uin > math.MaxInt64 {
		return 0, false
	}
	return int64(uin), true
}

type remoteUINResolver struct {
	service *identity.Service
}

func (r remoteUINResolver) ResolveUin(ctx context.Context, uid string, groupID int64) (int64, error) {
	if r.service == nil || uid == "" || groupID < 0 {
		return 0, nil
	}
	var uin uint64
	var found bool
	if groupID > 0 {
		uin, found = r.service.ResolveUIN(ctx, uid, uint64(groupID))
	} else {
		uin, found = r.service.ResolveUIN(ctx, uid)
	}
	resolved, _ := signedUIN(uin, found)
	return resolved, nil
}
