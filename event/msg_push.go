package event

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"

	"github.com/wzaidev/gooq/message"
	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	protonschemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	"github.com/wzaidev/gooq/wire"
)

const CommandMsgPush = "trpc.msg.olpush.OlPushService.MsgPush"

const (
	msgPushGroupMessage            int32 = 82
	msgPushFriendMessage           int32 = 166
	msgPushFriendRecordMessage     int32 = 208
	msgPushFriendFileMessage       int32 = 529
	msgPushEvent0x210              int32 = 0x210
	msgPushEvent0x2DC              int32 = 0x2dc
	msgPushGroupInvitedJoinRequest int32 = 525
	msgPushGroupJoinRequest        int32 = 84
	msgPushGroupAdminChange        int32 = 44
	msgPushGroupMemberIncrease     int32 = 33
	msgPushGroupMemberDecrease     int32 = 34
)

// MsgPushTransformer converts OlPushService.MsgPush into Acidify's public
// events. It reuses message.ParseMessage for chat messages and keeps network,
// identity and cache effects behind MsgPushOptions interfaces.
type MsgPushTransformer struct {
	options MsgPushOptions
}

func NewMsgPushTransformer(options MsgPushOptions) *MsgPushTransformer {
	return &MsgPushTransformer{options: options}
}

func (t *MsgPushTransformer) Command() string { return CommandMsgPush }

type msgPushSelfUINProvider interface {
	SelfUIN() int64
}

type msgPushFaceDetailsProvider interface {
	FaceDetails() map[string]message.BotFaceDetail
}

func (t *MsgPushTransformer) selfUIN() int64 {
	if provider, ok := t.options.IdentityResolver.(msgPushSelfUINProvider); ok {
		return provider.SelfUIN()
	}
	return t.options.selfUIN()
}

func (t *MsgPushTransformer) messageParseOptions() message.ParseOptions {
	options := t.options.messageParseOptions()
	if provider, ok := t.options.IdentityResolver.(msgPushSelfUINProvider); ok {
		options.SelfUIN = provider.SelfUIN()
	}
	if provider, ok := t.options.IdentityResolver.(msgPushFaceDetailsProvider); ok {
		options.FaceDetails = provider.FaceDetails()
	}
	return options
}

func (t *MsgPushTransformer) Parse(ctx context.Context, payload []byte) ([]Event, error) {
	push, err := wire.Unmarshal(schemas.MessagePushMsgSchema, payload)
	if err != nil {
		return nil, fmt.Errorf("event: decode PushMsg: %w", err)
	}
	common := msgPushChild(push, "message")
	contentHead := msgPushChild(common, "contentHead")
	routingHead := msgPushChild(common, "routingHead")
	msgContent := msgPushBytes(msgPushChild(common, "messageBody"), "msgContent")
	pushType := msgPushInt32(contentHead, "type")

	if datalinemodel.IsDatalineMessage(common) {
		return t.parseDatalineMessage(common)
	}

	switch pushType {
	case msgPushFriendMessage, msgPushFriendRecordMessage, msgPushFriendFileMessage, msgPushGroupMessage:
		return t.parseChatMessage(ctx, common)
	}
	if len(msgContent) == 0 {
		return nil, nil
	}

	switch pushType {
	case msgPushGroupJoinRequest:
		return t.parseGroupJoinRequest(ctx, msgContent)
	case msgPushGroupInvitedJoinRequest:
		return t.parseGroupInvitedJoinRequest(ctx, msgContent)
	case msgPushGroupAdminChange:
		return t.parseGroupAdminChange(ctx, msgContent)
	case msgPushGroupMemberIncrease:
		return t.parseGroupMemberIncrease(ctx, msgContent)
	case msgPushGroupMemberDecrease:
		return t.parseGroupMemberDecrease(ctx, msgContent)
	case msgPushEvent0x210:
		switch msgPushInt32(contentHead, "subType") {
		case 35:
			return t.parseFriendRequest(routingHead, msgContent)
		case 61:
			return t.parseVoiceTranscribed(msgContent)
		case 290:
			return t.parseFriendNudge(ctx, routingHead, msgContent)
		case 138, 139:
			return t.parseFriendRecall(ctx, msgPushInt32(contentHead, "subType"), msgContent)
		case 39:
			return t.parseExtSnsFlagChange(ctx, msgContent)
		default:
			return nil, nil
		}
	case msgPushEvent0x2DC:
		return t.parseGroup0x2DC(ctx, msgPushInt32(contentHead, "subType"), msgContent)
	default:
		return nil, nil
	}
}

func (t *MsgPushTransformer) parseVoiceTranscribed(data []byte) ([]Event, error) {
	push, err := wire.Unmarshal(protonschemas.PttTransPttTransPushSchema, data)
	if err != nil {
		return nil, fmt.Errorf("event: decode PttTransPush: %w", err)
	}
	item, ok := push["item"].(wire.Message)
	if !ok || item == nil {
		return nil, nil
	}
	return []Event{VoiceTranscribedEvent{
		RequestID: msgPushInt64(item, "msgId"), SenderUIN: msgPushInt64(item, "senderUin"),
		FileID: msgPushString(item, "uuid"), Text: msgPushString(item, "text"),
	}}, nil
}

func (t *MsgPushTransformer) parseDatalineMessage(common wire.Message) ([]Event, error) {
	parseOptions := t.messageParseOptions()
	parsed, err := datalinemodel.ParseDatalineMessage(common, datalinemodel.ParseOptions{
		SelfDevice:  t.options.DatalineSelfDevice,
		FaceDetails: parseOptions.FaceDetails,
		Context:     t.options.DatalineContext,
	})
	if err != nil {
		return nil, fmt.Errorf("event: parse Dataline message: %w", err)
	}
	if parsed == nil {
		return nil, nil
	}
	return []Event{DatalineMessageReceivedEvent{Message: parsed}}, nil
}

func (t *MsgPushTransformer) uinByUID(ctx context.Context, uid string) (int64, error) {
	if t.options.IdentityResolver == nil {
		return 0, ErrMsgPushIdentityResolverRequired
	}
	uin, err := t.options.IdentityResolver.GetUinByUid(ctx, uid)
	if err != nil {
		return 0, fmt.Errorf("event: resolve UID %q: %w", uid, err)
	}
	return uin, nil
}

func (t *MsgPushTransformer) uidByUIN(ctx context.Context, uin int64, groupUIN ...int64) (string, error) {
	if t.options.IdentityResolver == nil {
		return "", ErrMsgPushIdentityResolverRequired
	}
	uid, err := t.options.IdentityResolver.GetUidByUin(ctx, uin, groupUIN...)
	if err != nil {
		return "", fmt.Errorf("event: resolve UIN %d: %w", uin, err)
	}
	return uid, nil
}

func (t *MsgPushTransformer) cachedGroup(ctx context.Context, groupUIN int64) (MsgPushGroup, bool, error) {
	if t.options.Cache == nil {
		return MsgPushGroup{}, false, nil
	}
	group, found, err := t.options.Cache.CachedGroup(ctx, groupUIN)
	if err != nil {
		return MsgPushGroup{}, false, fmt.Errorf("event: read cached group %d: %w", groupUIN, err)
	}
	return group, found, nil
}

func (t *MsgPushTransformer) updateGroupMember(ctx context.Context, groupUIN, memberUIN int64, patch MsgPushGroupMemberPatch) error {
	if t.options.Cache == nil {
		return nil
	}
	if err := t.options.Cache.UpdateCachedGroupMember(ctx, groupUIN, memberUIN, patch); err != nil {
		return fmt.Errorf("event: update cached group member %d/%d: %w", groupUIN, memberUIN, err)
	}
	return nil
}

func (t *MsgPushTransformer) parseChatMessage(ctx context.Context, common wire.Message) ([]Event, error) {
	parseOptions := t.messageParseOptions()
	msg, err := message.ParseMessage(common, parseOptions)
	if err != nil {
		return nil, fmt.Errorf("event: parse pushed message: %w", err)
	}
	if msg == nil {
		return nil, nil
	}

	if msg.Scene == message.MessageSceneGroup && msg.ExtraInfo != nil {
		patch := MsgPushGroupMemberPatch{
			Card:         msgPushPtr(msg.ExtraInfo.GroupCard),
			Role:         msgPushPtr(msg.ExtraInfo.Role),
			SpecialTitle: msgPushPtr(msg.ExtraInfo.SpecialTitle),
			Level:        msgPushPtr(msg.ExtraInfo.Level),
			LastSpokeAt:  msgPushPtr(msg.Timestamp),
		}
		if msg.ExtraInfo.Nick != "" {
			patch.Nickname = msgPushPtr(msg.ExtraInfo.Nick)
		}
		if err := t.updateGroupMember(ctx, msg.PeerUIN, msg.SenderUIN, patch); err != nil {
			return nil, err
		}
	}

	events := []Event{MessageReceiveEvent{Message: msg}}
	invitation, err := groupInvitationFromMessage(msg)
	if err != nil {
		return nil, err
	}
	if invitation != nil {
		events = append(events, *invitation)
	}

	if file := firstIncomingFile(msg.Segments); file != nil {
		switch msg.Scene {
		case message.MessageSceneFriend:
			if file.FileHash == nil {
				return nil, ErrMsgPushFriendFileHashRequired
			}
			events = append(events, FriendFileUploadEvent{
				UserUIN: msg.SenderUIN, UserUID: msg.SenderUID, IsSelf: msg.SenderUIN == parseOptions.SelfUIN,
				FileName: file.FileName, FileSize: file.FileSize, FileID: file.FileID, FileHash: *file.FileHash,
			})
		case message.MessageSceneGroup:
			events = append(events, GroupFileUploadEvent{
				GroupUIN: msg.PeerUIN, UserUIN: msg.SenderUIN, UserUID: msg.SenderUID,
				FileName: file.FileName, FileSize: file.FileSize, FileID: file.FileID,
			})
		}
	}
	return events, nil
}

func firstIncomingLightApp(segments []message.IncomingSegment) *message.IncomingLightApp {
	for _, segment := range segments {
		switch lightApp := segment.(type) {
		case *message.IncomingLightApp:
			return lightApp
		case message.IncomingLightApp:
			copy := lightApp
			return &copy
		}
	}
	return nil
}

func firstIncomingFile(segments []message.IncomingSegment) *message.IncomingFile {
	for _, segment := range segments {
		switch file := segment.(type) {
		case *message.IncomingFile:
			return file
		case message.IncomingFile:
			copy := file
			return &copy
		}
	}
	return nil
}

func groupInvitationFromMessage(msg *message.BotIncomingMessage) (*GroupInvitationEvent, error) {
	lightApp := firstIncomingLightApp(msg.Segments)
	if lightApp == nil || (lightApp.AppName != "com.tencent.qun.invite" && lightApp.AppName != "com.tencent.tuwen.lua") {
		return nil, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(lightApp.JSONPayload), &root); err != nil {
		return nil, fmt.Errorf("event: decode group-invitation LightApp JSON: %w", err)
	}
	if root == nil {
		return nil, nil
	}
	if bizsrc, present := root["bizsrc"]; present {
		text, ok := bizsrc.(string)
		if !ok {
			return nil, fmt.Errorf("event: group-invitation bizsrc is not a string")
		}
		if text != "qun.invite" {
			return nil, nil
		}
	} else {
		return nil, nil
	}

	meta, err := msgPushJSONObject(root, "meta")
	if err != nil || meta == nil {
		return nil, err
	}
	news, err := msgPushJSONObject(meta, "news")
	if err != nil || news == nil {
		return nil, err
	}
	rawJumpURL, present := news["jumpUrl"]
	if !present {
		return nil, nil
	}
	jumpURL, ok := rawJumpURL.(string)
	if !ok {
		return nil, fmt.Errorf("event: group-invitation jumpUrl is not a string")
	}
	parsed, err := url.Parse(jumpURL)
	if err != nil {
		return nil, fmt.Errorf("event: parse group-invitation jumpUrl: %w", err)
	}
	parameters, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return nil, fmt.Errorf("event: parse group-invitation query: %w", err)
	}
	if !parameters.Has("groupcode") || !parameters.Has("msgseq") {
		return nil, nil
	}
	groupUIN, err := strconv.ParseInt(parameters.Get("groupcode"), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("event: invalid group-invitation groupcode: %w", err)
	}
	invitationSeq, err := strconv.ParseInt(parameters.Get("msgseq"), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("event: invalid group-invitation msgseq: %w", err)
	}
	return &GroupInvitationEvent{
		GroupUIN: groupUIN, InvitationSeq: invitationSeq,
		InitiatorUIN: msg.SenderUIN, InitiatorUID: msg.SenderUID,
	}, nil
}

func msgPushJSONObject(object map[string]any, name string) (map[string]any, error) {
	value, present := object[name]
	if !present {
		return nil, nil
	}
	child, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("event: group-invitation %s is not an object", name)
	}
	return child, nil
}

type recentGroupNotification struct {
	raw        groupservice.GroupNotification
	isFiltered bool
}

func (t *MsgPushTransformer) recentGroupNotifications(ctx context.Context) ([]recentGroupNotification, error) {
	if t.options.Notifications == nil {
		return nil, ErrMsgPushNotificationsRequired
	}
	normal, err := t.options.Notifications.FetchGroupNotifications(ctx, false, 0, 30)
	if err != nil {
		return nil, fmt.Errorf("event: fetch normal group notifications: %w", err)
	}
	filtered, err := t.options.Notifications.FetchGroupNotifications(ctx, true, 0, 10)
	if err != nil {
		return nil, fmt.Errorf("event: fetch filtered group notifications: %w", err)
	}
	result := make([]recentGroupNotification, 0, len(normal)+len(filtered))
	for _, notification := range normal {
		result = append(result, recentGroupNotification{raw: notification})
	}
	for _, notification := range filtered {
		result = append(result, recentGroupNotification{raw: notification, isFiltered: true})
	}
	return result, nil
}

func (t *MsgPushTransformer) parseGroupJoinRequest(ctx context.Context, data []byte) ([]Event, error) {
	content, err := wire.Unmarshal(schemas.MessageExtraGroupJoinRequestSchema, data)
	if err != nil {
		return nil, fmt.Errorf("event: decode GroupJoinRequest: %w", err)
	}
	groupUIN := msgPushInt64(content, "groupUin")
	memberUID := msgPushString(content, "memberUid")
	memberUIN, err := t.uinByUID(ctx, memberUID)
	if err != nil {
		return nil, err
	}
	notifications, err := t.recentGroupNotifications(ctx)
	if err != nil {
		return nil, err
	}
	for _, notification := range notifications {
		raw := notification.raw
		if raw.NotifyType != 1 || raw.Group.GroupUin != groupUIN || raw.User1.Uid != memberUID || raw.RequestState != int32(groupservice.RequestStatePending) {
			continue
		}
		return []Event{GroupJoinRequestEvent{
			GroupUIN: groupUIN, NotificationSeq: raw.Sequence, IsFiltered: notification.isFiltered,
			InitiatorUIN: memberUIN, InitiatorUID: memberUID, Comment: raw.Comment,
		}}, nil
	}
	return nil, nil
}

func (t *MsgPushTransformer) parseGroupInvitedJoinRequest(ctx context.Context, data []byte) ([]Event, error) {
	content, err := wire.Unmarshal(schemas.MessageExtraGroupInvitedJoinRequestSchema, data)
	if err != nil {
		return nil, fmt.Errorf("event: decode GroupInvitedJoinRequest: %w", err)
	}
	if msgPushInt32(content, "command") != 87 {
		return nil, nil
	}
	if _, present := content["info"]; !present {
		return nil, nil
	}
	infoMessage := msgPushChild(content, "info")
	if _, present := infoMessage["inner"]; !present {
		return nil, nil
	}
	innerMessage := msgPushChild(infoMessage, "inner")
	groupUIN := msgPushInt64(innerMessage, "groupUin")
	targetUID := msgPushString(innerMessage, "targetUid")
	invitorUID := msgPushString(innerMessage, "invitorUid")
	targetUIN, err := t.uinByUID(ctx, targetUID)
	if err != nil {
		return nil, err
	}
	invitorUIN, err := t.uinByUID(ctx, invitorUID)
	if err != nil {
		return nil, err
	}
	notifications, err := t.recentGroupNotifications(ctx)
	if err != nil {
		return nil, err
	}
	for _, notification := range notifications {
		raw := notification.raw
		if raw.NotifyType != 22 || raw.Group.GroupUin != groupUIN || raw.User1.Uid != targetUID || raw.User2 == nil || raw.User2.Uid != invitorUID || raw.RequestState != int32(groupservice.RequestStatePending) {
			continue
		}
		return []Event{GroupInvitedJoinRequestEvent{
			GroupUIN: groupUIN, NotificationSeq: raw.Sequence,
			InitiatorUIN: invitorUIN, InitiatorUID: invitorUID,
			TargetUserUIN: targetUIN, TargetUserUID: targetUID,
		}}, nil
	}
	return nil, nil
}

func (t *MsgPushTransformer) parseGroupAdminChange(ctx context.Context, data []byte) ([]Event, error) {
	content, err := wire.Unmarshal(schemas.MessageExtraGroupAdminChangeSchema, data)
	if err != nil {
		return nil, fmt.Errorf("event: decode GroupAdminChange: %w", err)
	}
	groupUIN := msgPushInt64(content, "groupUin")
	group, found, err := t.cachedGroup(ctx, groupUIN)
	if err != nil || !found {
		return nil, err
	}
	if t.options.Cache != nil {
		if err := t.options.Cache.EnsureGroupMembers(ctx, groupUIN); err != nil {
			return nil, fmt.Errorf("event: load group %d members: %w", groupUIN, err)
		}
		// The owner is initialized while members are loaded; refresh the snapshot
		// so adapters may populate it lazily in EnsureGroupMembers.
		group, found, err = t.cachedGroup(ctx, groupUIN)
		if err != nil || !found {
			return nil, err
		}
	}
	if _, present := content["body"]; !present {
		return nil, nil
	}
	body := msgPushChild(content, "body")
	var targetUID string
	var isSet bool
	if _, present := body["set"]; present {
		targetUID = msgPushString(msgPushChild(body, "set"), "targetUid")
		isSet = true
	} else if _, present := body["unset"]; present {
		targetUID = msgPushString(msgPushChild(body, "unset"), "targetUid")
	} else {
		return nil, nil
	}
	targetUIN, err := t.uinByUID(ctx, targetUID)
	if err != nil {
		return nil, err
	}
	role := groupservice.GroupMemberRoleMember
	if isSet {
		role = groupservice.GroupMemberRoleAdmin
	}
	if err := t.updateGroupMember(ctx, groupUIN, targetUIN, MsgPushGroupMemberPatch{Role: &role}); err != nil {
		return nil, err
	}
	if group.Owner == nil {
		return nil, fmt.Errorf("event: group %d owner is unavailable after loading members", groupUIN)
	}
	return []Event{GroupAdminChangeEvent{
		GroupUIN: groupUIN, UserUIN: targetUIN, UserUID: targetUID,
		OperatorUIN: group.Owner.Uin, OperatorUID: group.Owner.Uid, IsSet: isSet,
	}}, nil
}

func (t *MsgPushTransformer) adjustGroupMemberCount(ctx context.Context, groupUIN int64, delta int32) error {
	group, found, err := t.cachedGroup(ctx, groupUIN)
	if err != nil || !found {
		return err
	}
	count := group.Data.MemberCount + delta
	if t.options.Cache != nil {
		if err := t.options.Cache.UpdateCachedGroup(ctx, groupUIN, MsgPushGroupPatch{MemberCount: &count}); err != nil {
			return fmt.Errorf("event: update group %d member count: %w", groupUIN, err)
		}
		if err := t.options.Cache.RefreshGroupMembers(ctx, groupUIN); err != nil {
			return fmt.Errorf("event: refresh group %d members: %w", groupUIN, err)
		}
	}
	return nil
}

func (t *MsgPushTransformer) parseGroupMemberIncrease(ctx context.Context, data []byte) ([]Event, error) {
	content, err := wire.Unmarshal(schemas.MessageExtraGroupMemberChangeSchema, data)
	if err != nil {
		return nil, fmt.Errorf("event: decode GroupMemberIncrease: %w", err)
	}
	groupUIN := msgPushInt64(content, "groupUin")
	memberUID := msgPushString(content, "memberUid")
	memberUIN, err := t.uinByUID(ctx, memberUID)
	if err != nil {
		return nil, err
	}
	operatorInfo, present := msgPushOptionalBytes(content, "operatorInfo")
	if !present {
		return nil, nil
	}
	operatorUID := string(operatorInfo)
	operatorUIN, err := t.uinByUID(ctx, operatorUID)
	if err != nil {
		return nil, err
	}
	if err := t.adjustGroupMemberCount(ctx, groupUIN, 1); err != nil {
		return nil, err
	}

	switch msgPushInt32(content, "type") {
	case 130:
		return []Event{GroupMemberIncreaseEvent{
			GroupUIN: groupUIN, UserUIN: memberUIN, UserUID: memberUID,
			OperatorUIN: &operatorUIN, OperatorUID: &operatorUID,
		}}, nil
	case 131:
		return []Event{GroupMemberIncreaseEvent{
			GroupUIN: groupUIN, UserUIN: memberUIN, UserUID: memberUID,
			InvitorUIN: &operatorUIN, InvitorUID: &operatorUID,
		}}, nil
	default:
		return nil, nil
	}
}

func (t *MsgPushTransformer) parseGroupMemberDecrease(ctx context.Context, data []byte) ([]Event, error) {
	content, err := wire.Unmarshal(schemas.MessageExtraGroupMemberChangeSchema, data)
	if err != nil {
		return nil, fmt.Errorf("event: decode GroupMemberDecrease: %w", err)
	}
	groupUIN := msgPushInt64(content, "groupUin")
	memberUID := msgPushString(content, "memberUid")
	memberUIN, err := t.uinByUID(ctx, memberUID)
	if err != nil {
		return nil, err
	}
	var operatorUID *string
	if operatorInfo, present := msgPushOptionalBytes(content, "operatorInfo"); present {
		operator, err := wire.Unmarshal(schemas.MessageExtraGroupMemberChangeOperatorInfoSchema, operatorInfo)
		if err != nil {
			return nil, fmt.Errorf("event: decode GroupMemberDecrease operator: %w", err)
		}
		if _, present := operator["body"]; present {
			uid := msgPushString(msgPushChild(operator, "body"), "uid")
			operatorUID = &uid
		}
	}
	var operatorUIN *int64
	if operatorUID != nil {
		uin, err := t.uinByUID(ctx, *operatorUID)
		if err != nil {
			return nil, err
		}
		operatorUIN = &uin
	}
	if err := t.adjustGroupMemberCount(ctx, groupUIN, -1); err != nil {
		return nil, err
	}

	if msgPushInt32(content, "type") == 129 && operatorUIN != nil {
		if t.options.Cache != nil {
			if err := t.options.Cache.RefreshGroups(ctx); err != nil {
				return nil, fmt.Errorf("event: refresh groups after disband: %w", err)
			}
		}
		return []Event{GroupDisbandEvent{
			GroupUIN: groupUIN, OperatorUIN: *operatorUIN, OperatorUID: *operatorUID,
		}}, nil
	}
	return []Event{GroupMemberDecreaseEvent{
		GroupUIN: groupUIN, UserUIN: memberUIN, UserUID: memberUID,
		OperatorUIN: operatorUIN, OperatorUID: operatorUID,
	}}, nil
}

func (t *MsgPushTransformer) parseFriendRequest(routingHead wire.Message, data []byte) ([]Event, error) {
	content, err := wire.Unmarshal(schemas.MessageExtraFriendRequestSchema, data)
	if err != nil {
		return nil, fmt.Errorf("event: decode FriendRequest: %w", err)
	}
	if _, present := content["body"]; !present {
		return nil, nil
	}
	body := msgPushChild(content, "body")
	via := ""
	if value, present := msgPushOptionalString(body, "via"); present {
		via = *value
	} else {
		extracted, err := wire.Unmarshal(schemas.MessageExtraFriendRequestExtractViaSchema, data)
		if err != nil {
			return nil, fmt.Errorf("event: decode FriendRequestExtractVia: %w", err)
		}
		via = msgPushString(msgPushChild(extracted, "body"), "via")
	}
	return []Event{FriendRequestEvent{
		InitiatorUIN: msgPushInt64(routingHead, "fromUin"),
		InitiatorUID: msgPushString(body, "fromUid"),
		Comment:      msgPushString(body, "message"), Via: via,
	}}, nil
}

func (t *MsgPushTransformer) parseFriendNudge(ctx context.Context, routingHead wire.Message, data []byte) ([]Event, error) {
	content, err := wire.Unmarshal(schemas.MessageExtraGeneralGrayTipSchema, data)
	if err != nil {
		return nil, fmt.Errorf("event: decode friend GeneralGrayTip: %w", err)
	}
	if msgPushInt32(content, "bizType") != 12 {
		return nil, nil
	}
	params := msgPushTemplateParams(content)
	uin1, err := strconv.ParseInt(params["uin_str1"], 10, 64)
	if err != nil {
		return nil, nil
	}
	uin2, err := strconv.ParseInt(params["uin_str2"], 10, 64)
	if err != nil {
		return nil, nil
	}
	fromUIN := msgPushInt64(routingHead, "fromUin")
	fromUID, err := t.uidByUIN(ctx, fromUIN)
	if err != nil {
		return nil, err
	}
	action, present := params["action_str"]
	if !present {
		action = params["alt_str1"]
	}
	selfUIN := t.selfUIN()
	return []Event{FriendNudgeEvent{
		UserUIN: fromUIN, UserUID: fromUID,
		IsSelfSend: uin1 == selfUIN, IsSelfReceive: uin2 == selfUIN,
		DisplayAction: action, DisplaySuffix: params["suffix_str"], DisplayActionImgURL: params["action_img_url"],
	}}, nil
}

func (t *MsgPushTransformer) parseFriendRecall(ctx context.Context, subType int32, data []byte) ([]Event, error) {
	content, err := wire.Unmarshal(schemas.MessageExtraFriendRecallSchema, data)
	if err != nil {
		return nil, fmt.Errorf("event: decode FriendRecall: %w", err)
	}
	if _, present := content["body"]; !present {
		return nil, nil
	}
	body := msgPushChild(content, "body")
	fromUID := msgPushString(body, "fromUid")
	toUID := msgPushString(body, "toUid")
	fromUIN, err := t.uinByUID(ctx, fromUID)
	if err != nil {
		return nil, err
	}
	toUIN, err := t.uinByUID(ctx, toUID)
	if err != nil {
		return nil, err
	}
	peerUIN := fromUIN
	// Preserve Acidify's direction discriminator literally. The currently
	// dispatched subtypes are 138/139; 0x122 selects the to-UID peer.
	if subType == 0x122 {
		peerUIN = toUIN
	}
	return []Event{MessageRecallEvent{
		Scene: message.MessageSceneFriend, PeerUIN: peerUIN,
		MessageSeq: int64(msgPushInt32(body, "sequence")), SenderUIN: fromUIN, SenderUID: fromUID,
		OperatorUIN: fromUIN, OperatorUID: fromUID,
		DisplaySuffix: msgPushString(msgPushChild(body, "tipInfo"), "tip"),
	}}, nil
}

func decodeSpecialCareRingID(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	if len(raw) < 4 {
		return "0"
	}
	value := uint32(raw[0])<<24 | uint32(raw[1])<<16 | uint32(raw[2])<<8 | uint32(raw[3])
	return strconv.FormatUint(uint64(value), 10)
}

func (t *MsgPushTransformer) parseExtSnsFlagChange(ctx context.Context, data []byte) ([]Event, error) {
	content, err := wire.Unmarshal(schemas.MessageExtraExtSnsFlagChangeSchema, data)
	if err != nil {
		return nil, fmt.Errorf("event: decode ExtSnsFlagChange: %w", err)
	}
	var events []Event
	categoryChanged := false
	for _, body := range msgPushChildren(content, "bodies") {
		bodyType := msgPushInt32(body, "type")
		if bodyType >= 0 && bodyType <= 4 && body["configuration"] == nil {
			categoryChanged = true
			continue
		}
		if bodyType == 5 {
			seen := map[string]bool{}
			for _, uid := range msgPushStrings(body, "delFriend", "uids") {
				if uid == "" || seen[uid] {
					continue
				}
				seen[uid] = true
				uin, _ := t.uinByUID(ctx, uid)
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				events = append(events, FriendDeletedEvent{UserUIN: uin, UserUID: uid})
			}
			continue
		}
		configuration := msgPushChild(body, "configuration")
		if configuration == nil {
			continue
		}
		for _, configBody := range msgPushChildren(configuration, "bodies") {
			if msgPushInt32(configBody, "result") != 0 {
				continue
			}
			uid := msgPushString(configBody, "uid")
			resolved := false
			var friendUIN int64
			getFriendUIN := func() int64 {
				if !resolved {
					resolved = true
					if uid != "" {
						friendUIN, _ = t.uinByUID(ctx, uid)
					}
				}
				return friendUIN
			}
			var careOpen, careZone *bool
			var careRing *string
			for _, info := range msgPushChildren(configBody, "infos") {
				value := msgPushBytes(info, "value")
				isTrue := len(value) > 0
				switch msgPushInt32(info, "extSnsFlagKey") {
				case 13569:
					if _, present := configBody["groupUin"]; present {
						events = append(events, PinChangedEvent{Scene: message.MessageSceneGroup, PeerUIN: msgPushInt64(configBody, "groupUin"), IsPinned: isTrue})
					}
				case 13578:
					if uid == "" {
						continue
					}
					uin := getFriendUIN()
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					if uin != 0 {
						events = append(events, PinChangedEvent{Scene: message.MessageSceneFriend, PeerUIN: uin, IsPinned: isTrue})
					}
				case 13579:
					if uid == "" {
						continue
					}
					uin := getFriendUIN()
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					if uin == 0 {
						continue
					}
					if t.options.Cache != nil {
						if err := t.options.Cache.UpdateCachedFriend(ctx, uin, MsgPushFriendPatch{IsDoNotDisturb: &isTrue}); err != nil {
							return nil, fmt.Errorf("event: update friend %d do-not-disturb state: %w", uin, err)
						}
					}
					events = append(events, FriendDoNotDisturbChangeEvent{UserUIN: uin, UserUID: uid, IsDoNotDisturb: isTrue})
				case 13572:
					valueCopy := isTrue
					careZone = &valueCopy
				case 13573:
					valueCopy := isTrue
					careOpen = &valueCopy
				case 13580:
					ring := decodeSpecialCareRingID(value)
					careRing = &ring
				}
			}
			if uid != "" && (careOpen != nil || careZone != nil || careRing != nil) {
				if careZone != nil && *careZone {
					verified := true
					careOpen = &verified
				}
				events = append(events, FriendSpecialCareChangeEvent{
					UserUIN: getFriendUIN(), UserUID: uid,
					IsSpecialCare: careOpen, IsSpecialCareZone: careZone, SpecialCareRingID: careRing,
				})
			}
		}
	}
	if categoryChanged {
		events = append(events, FriendCategoriesChangedEvent{})
	}
	return events, nil
}

func msgPushStrings(message wire.Message, child, key string) []string {
	values, _ := msgPushChild(message, child)[key].([]string)
	return values
}
