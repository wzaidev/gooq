package dataline

import "github.com/wzaidev/gooq/protocol/msgpush"

const FriendMessageKind = "friend_message"

// FriendMessage is SnowLuma's dataline friend-message result. PeerUIN points
// to the stable virtual device contact and differs from SenderUIN for messages
// sent by the logged-in account.
type FriendMessage struct {
	Kind                  string
	Time                  uint32
	SelfUIN               uint32
	SenderUIN             uint32
	SenderUID             string
	PeerUIN               *uint32
	MsgSeq                uint32
	NTMsgSeq              uint32
	ClientSeq             uint32
	SequenceAuthoritative bool
	MsgID                 uint32
	Elements              []Element
	SenderNick            string
}

// TryDecodeFriendMessage decodes the private-file push shape used by my-device
// chats. Non-dataline routes, empty bodies, and bodies without any dataline
// slots return (nil, nil). The caller can therefore try this before its legacy
// 529/7 decoder without changing unrelated file-message behavior. A non-nil
// result must be dispatched instead of invoking that legacy decoder, so one
// push cannot produce both dataline and private-file messages.
func TryDecodeFriendMessage(ctx msgpush.Context) (*FriendMessage, error) {
	if ctx.Head.MsgType != 529 || ctx.Head.SubType != 7 || ctx.Body == nil || len(ctx.Body.MsgContent) == 0 {
		return nil, nil
	}
	body, err := DecodeMsgBody(ctx.Body.MsgContent)
	if err != nil {
		return nil, err
	}
	if body.SubCmd == nil && body.Header == nil && body.Generic == nil && len(body.FTN) == 0 {
		return nil, nil
	}
	elements, err := ElementsFromBody(body)
	if err != nil {
		return nil, err
	}

	srcTerType := uint32(0)
	dstTerType := uint32(0)
	if body.Header != nil {
		srcTerType = body.Header.SrcTerType
		dstTerType = body.Header.DstTerType
	}
	sentBySelf := srcTerType == SelfTerType
	peerTerType := peerTerminal(srcTerType, dstTerType)
	peer, knownPeer := FindDeviceByTerType(peerTerType)

	message := &FriendMessage{
		Kind: FriendMessageKind, Time: ctx.Head.Timestamp, SelfUIN: ctx.SelfUIN,
		SenderUIN: ctx.FromUIN, SenderUID: ctx.FromUID,
		MsgSeq: ctx.Head.Sequence, NTMsgSeq: ctx.Head.NTMsgSeq, ClientSeq: ctx.Head.Sequence,
		SequenceAuthoritative: ctx.Head.NTMsgSeq > 0,
		MsgID:                 ctx.Head.MsgID & 0x7fffffff, Elements: elements,
	}
	if sentBySelf {
		message.SenderUIN = ctx.SelfUIN
	} else if knownPeer {
		message.SenderUIN = peer.UIN
		message.SenderUID = peer.UID
		message.SenderNick = peer.Name
	}
	if knownPeer {
		peerUIN := peer.UIN
		message.PeerUIN = &peerUIN
	}
	return message, nil
}

func peerTerminal(srcTerType, dstTerType uint32) uint32 {
	if srcTerType != SelfTerType && srcTerType > 0 {
		return srcTerType
	}
	if dstTerType != SelfTerType && dstTerType > 0 {
		return dstTerType
	}
	if dstTerType != 0 {
		return dstTerType
	}
	if srcTerType != 0 {
		return srcTerType
	}
	return SelfTerType
}
