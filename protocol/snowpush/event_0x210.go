package snowpush

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	SubFriendRequest       = 35
	SubPttTransResult      = 61
	SubFriendRecall        = 138
	SubFriendRecallSelf    = 139
	SubNewFriend           = 179
	SubNewFriendAlt        = 226
	SubProfileLikeOuter    = 39
	SubProfileLikeInner    = 203
	SubInputStatus         = 277
	SubFriendPoke          = 290
	SubOnlineDevices       = 349
	SubFriendRemarkChanged = 364
)

// DecodeEvent0x210 dispatches the independent SnowLuma subtypes. Unknown and
// explicitly client-internal subtypes are acknowledged with no events.
func DecodeEvent0x210(ctx *Context) ([]Event, error) {
	switch ctx.Head.SubType {
	case SubFriendRequest:
		return decodeFriendRequest(ctx)
	case SubPttTransResult:
		return decodePttTransResult(ctx)
	case SubFriendRecall, SubFriendRecallSelf:
		return decodeFriendRecall(ctx)
	case SubNewFriend, SubNewFriendAlt:
		return decodeNewFriend(ctx)
	case SubInputStatus:
		return decodeInputStatus(ctx)
	case SubFriendPoke:
		return decodeFriendPoke(ctx)
	case SubOnlineDevices:
		return decodeOnlineDevices(ctx)
	case SubFriendRemarkChanged:
		return decodeFriendRemarkChanged(ctx)
	case SubProfileLikeOuter:
		return decodeProfileLike(ctx)
	case 38, 380:
		return nil, nil
	default:
		return nil, nil
	}
}

func decodePttTransResult(ctx *Context) ([]Event, error) {
	push, err := decode(schemas.PttTransPttTransPushSchema, ctx.Content, "PttTransPush")
	if err != nil {
		return nil, err
	}
	item, ok := child(push, "item")
	if !ok {
		return nil, nil
	}
	msgId := uint64Field(item, "msgId")
	text := stringField(item, "text")
	if msgId == 0 || text == "" {
		return nil, nil
	}
	return []Event{&PttTransResult{
		Common: common("ptt_trans_result", ctx.Head.Timestamp, ctx.SelfUin),
		MsgId:  msgId,
		Text:   text,
	}}, nil
}

func decodeFriendRecall(ctx *Context) ([]Event, error) {
	recall, err := decode(schemas.NotifyFriendRecallSchema, ctx.Content, "FriendRecall")
	if err != nil {
		return nil, err
	}
	info, ok := child(recall, "info")
	if !ok {
		return nil, nil
	}
	selfRecall := ctx.Head.SubType == SubFriendRecallSelf
	peerUid := stringField(info, "fromUid")
	if selfRecall {
		// 139 is an outgoing recall. The conversation peer is toUid; using
		// fromUid would incorrectly surface the bot itself as userUin.
		peerUid = stringField(info, "toUid")
	}
	time := int64Field(info, "time")
	if !present(info, "time") {
		time = ctx.Head.Timestamp
	}
	sequence := int64Field(info, "clientSequence")
	return []Event{&FriendRecall{
		Common:         common("friend_recall", time, ctx.SelfUin),
		UserUin:        resolveUid(ctx.Deps, 0, peerUid),
		UserUid:        peerUid,
		MsgSeq:         sequence,
		ClientSeq:      sequence,
		RecalledBySelf: selfRecall,
	}}, nil
}

func decodeNewFriend(ctx *Context) ([]Event, error) {
	newFriend, err := decode(schemas.NotifyNewFriendSchema, ctx.Content, "NewFriend")
	if err != nil {
		return nil, err
	}
	info, ok := child(newFriend, "info")
	if !ok {
		return nil, nil
	}
	uid := stringField(info, "uid")
	uin := c2cRoutingUin(ctx.Deps, uid, ctx.FromUin)
	// Unlike OneBot-specific projections, the protocol event remains useful
	// with an unresolved UIN because UserUid preserves the peer identity.
	time := int64Field(info, "time")
	if time <= 0 {
		time = ctx.Head.Timestamp
	}
	return []Event{&FriendAdd{
		Common:  common("friend_add", time, ctx.SelfUin),
		UserUin: uin,
		UserUid: uid,
	}}, nil
}

func decodeInputStatus(ctx *Context) ([]Event, error) {
	notify, err := decode(schemas.NotifyInputStatusNotifySchema, ctx.Content, "InputStatusNotify")
	if err != nil {
		return nil, err
	}
	fromUid := stringField(notify, "fromUid")
	if fromUid == "" {
		return nil, nil
	}
	item, _ := child(notify, "notifyItem")
	eventType := int64Field(item, "eventType")
	if eventType == 0 {
		eventType = 1
	}
	status := "对方正在输入..."
	if eventType == 3 {
		status = "对方正在讲话..."
	}
	return []Event{&FriendInputStatus{
		Common:     common("friend_input_status", ctx.Head.Timestamp, ctx.SelfUin),
		UserUin:    resolveUid(ctx.Deps, 0, fromUid),
		UserUid:    fromUid,
		EventType:  eventType,
		StatusText: status,
	}}, nil
}

func decodeOnlineDevices(ctx *Context) ([]Event, error) {
	notify, err := decode(schemas.NotifyOnlineDeviceNotifySchema, ctx.Content, "OnlineDeviceNotify")
	if err != nil {
		return nil, err
	}
	items := children(notify, "devices")
	devices := make([]OnlineDevice, 0, len(items))
	seen := make(map[string]struct{})
	for index, item := range items {
		appId := int64Field(item, "appId")
		rawClientType := int64Field(item, "clientType")
		if appId <= 0 || rawClientType <= 0 {
			return nil, fmt.Errorf("snowpush: online-device entry %d is missing appId or clientType (appIdPresent=%t clientTypePresent=%t)", index, present(item, "appId"), present(item, "clientType"))
		}
		clientType := rawClientType & 0xff
		kind := onlineDeviceKind(clientType)
		if _, duplicate := seen[kind]; duplicate {
			continue
		}
		seen[kind] = struct{}{}
		devices = append(devices, OnlineDevice{
			AppId:      appId,
			InstanceId: int64Field(item, "instanceId"),
			ClientType: clientType,
			Platform:   int64Field(item, "platform"),
			DeviceName: stringField(item, "deviceName"),
			DeviceKind: kind,
		})
	}
	return []Event{&OnlineDevicesChanged{
		Common:  common("online_devices_changed", ctx.Head.Timestamp, ctx.SelfUin),
		Devices: devices,
	}}, nil
}

func onlineDeviceKind(clientType int64) string {
	switch clientType {
	case 1, 5, 15:
		return "computer"
	case 2, 3, 4, 6, 7, 12:
		return "phone"
	case 8, 9, 10, 11, 13:
		return "pad"
	default:
		return "unknown"
	}
}

func decodeFriendRemarkChanged(ctx *Context) ([]Event, error) {
	notify, err := decode(schemas.NotifyFriendRemarkChangedNotifySchema, ctx.Content, "FriendRemarkChangedNotify")
	if err != nil {
		return nil, err
	}
	change, ok := child(notify, "change")
	if !ok {
		return nil, fmt.Errorf("snowpush: friend remark synchronization is missing change")
	}
	target, _ := child(change, "target")
	uid := strings.TrimSpace(stringField(target, "uid"))
	var uin int64
	if present(target, "uin") {
		raw := uint64Field(target, "uin")
		if raw == 0 || raw > uint64(^uint64(0)>>1) {
			return nil, fmt.Errorf("snowpush: friend remark synchronization has invalid UIN %d", raw)
		}
		uin = int64(raw)
	}
	if uid == "" && uin <= 0 {
		return nil, fmt.Errorf("snowpush: friend remark synchronization is missing both UID and UIN")
	}
	if !present(change, "remark") {
		return nil, fmt.Errorf("snowpush: friend remark synchronization is missing the remark value (uid=%s uin=%d)", uid, uin)
	}
	if ctx.Historical {
		return nil, nil
	}
	return []Event{&FriendRemarkChanged{
		Common:  common("friend_remark_changed", ctx.Head.Timestamp, ctx.SelfUin),
		UserUid: uid,
		UserUin: uin,
		Remark:  stringField(change, "remark"),
	}}, nil
}

var decimalRun = regexp.MustCompile(`[0-9]+`)

func decodeProfileLike(ctx *Context) ([]Event, error) {
	tip, err := decode(schemas.NotifyProfileLikeTipSchema, ctx.Content, "ProfileLikeTip")
	if err != nil {
		return nil, err
	}
	if int64Field(tip, "msgType") != 0 || int64Field(tip, "subType") != SubProfileLikeInner {
		return nil, nil
	}
	content, _ := child(tip, "content")
	msg, _ := child(content, "msg")
	detail, _ := child(msg, "detail")
	operatorUin := int64Field(detail, "uin")
	if operatorUin == 0 {
		return nil, nil
	}
	var times int64
	if match := decimalRun.FindString(stringField(detail, "txt")); match != "" {
		times, _ = strconv.ParseInt(match, 10, 64)
	}
	time := int64Field(msg, "time")
	if time == 0 {
		time = ctx.Head.Timestamp
	}
	return []Event{&FriendProfileLike{
		Common:       common("friend_profile_like", time, ctx.SelfUin),
		OperatorUin:  operatorUin,
		OperatorNick: stringField(detail, "nickname"),
		Times:        times,
	}}, nil
}

func decodeFriendRequest(ctx *Context) ([]Event, error) {
	request, err := decode(schemas.NotifyFriendRequestSchema, ctx.Content, "FriendRequest")
	if err != nil {
		return nil, err
	}
	info, ok := child(request, "info")
	if !ok {
		return nil, nil
	}
	uid := stringField(info, "newSource")
	if uid == "" {
		uid = stringField(info, "sourceUid")
	}
	return []Event{&FriendRequest{
		Common:  common("friend_request", ctx.Head.Timestamp, ctx.SelfUin),
		FromUin: resolveUid(ctx.Deps, 0, uid),
		FromUid: uid,
		Message: stringField(info, "message"),
		Flag:    uid,
	}}, nil
}

func templateValues(params []wire.Message) map[string]string {
	out := make(map[string]string, len(params))
	for _, param := range params {
		if present(param, "name") {
			out[stringField(param, "name")] = stringField(param, "value")
		}
	}
	return out
}

func templateValue(values map[string]string, keys ...string) string {
	for _, key := range keys {
		if value := values[key]; value != "" {
			return value
		}
	}
	return ""
}

func decodeFriendPoke(ctx *Context) ([]Event, error) {
	tip, err := decode(schemas.NotifyGeneralGrayTipInfoSchema, ctx.Content, "GeneralGrayTipInfo")
	if err != nil {
		return nil, err
	}
	if uint64Field(tip, "busiType") != 12 {
		return nil, nil
	}
	values := templateValues(children(tip, "msgTemplParam"))
	routeFromUin := c2cRoutingUin(ctx.Deps, ctx.FromUid, ctx.FromUin)
	sentBySelf := routeFromUin > 0 && routeFromUin == ctx.SelfUin
	peerUin := routeFromUin
	if sentBySelf {
		peerUin = c2cRoutingUin(ctx.Deps, stringField(ctx.ResponseHead, "toUid"), int64Field(ctx.ResponseHead, "toUin"))
	}
	if peerUin <= 0 {
		return nil, fmt.Errorf("snowpush: friend poke conversation peer is missing (fromUin=%d toUin=%d sentBySelf=%t)", ctx.FromUin, int64Field(ctx.ResponseHead, "toUin"), sentBySelf)
	}
	return []Event{&FriendPoke{
		Common:       common("friend_poke", ctx.Head.Timestamp, ctx.SelfUin),
		PeerUin:      peerUin,
		SenderUin:    resolveUid(ctx.Deps, 0, templateValue(values, "uin_str1")),
		TargetUin:    resolveUid(ctx.Deps, 0, templateValue(values, "uin_str2")),
		Action:       templateValue(values, "action_str", "alt_str1"),
		Suffix:       templateValue(values, "suffix_str"),
		ActionImgUrl: templateValue(values, "action_img_url"),
	}}, nil
}
