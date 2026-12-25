package event

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"sync"

	"github.com/wzaidev/gooq/message"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func (t *MsgPushTransformer) parseGroup0x2DC(ctx context.Context, subType int32, data []byte) ([]Event, error) {
	switch subType {
	case 12:
		return t.parseGroupMute(ctx, data)
	case 20:
		return t.parseGroupGrayTip(ctx, data)
	case 21:
		return parseGroupEssenceMessageChange(data)
	case 17:
		return t.parseGroupRecall(ctx, data)
	case 16:
		wrapper, err := decodeGroupGeneral0x2DC(data)
		if err != nil {
			return nil, err
		}
		body := wrapper.body
		switch msgPushInt32(body, "type") {
		case 1:
			switch msgPushInt32(body, "field13") {
			case 6:
				return t.parseGroupSpecialTitleGrant(ctx, wrapper)
			case 12:
				return t.parseGroupNameChange(ctx, wrapper)
			default:
				return nil, nil
			}
		case 17:
			return t.parseGroupMsgMaskChange(ctx, wrapper)
		case 36:
			if msgPushInt32(body, "field13") == 35 {
				return t.parseGroupReaction(ctx, wrapper)
			}
			return nil, nil
		default:
			return nil, nil
		}
	default:
		return nil, nil
	}
}

func (t *MsgPushTransformer) parseGroupMute(ctx context.Context, data []byte) ([]Event, error) {
	content, err := wire.Unmarshal(schemas.MessageExtraGroupMuteSchema, data)
	if err != nil {
		return nil, fmt.Errorf("event: decode GroupMute: %w", err)
	}
	groupUIN := msgPushInt64(content, "groupUin")
	operatorUID := msgPushString(content, "operatorUid")
	operatorUIN, err := t.uinByUID(ctx, operatorUID)
	if err != nil {
		return nil, err
	}
	if _, present := content["info"]; !present {
		return nil, nil
	}
	info := msgPushChild(content, "info")
	if _, present := info["state"]; !present {
		return nil, nil
	}
	state := msgPushChild(info, "state")
	duration := msgPushInt32(state, "duration")
	if targetUID, present := msgPushOptionalString(state, "targetUid"); present {
		targetUIN, err := t.uinByUID(ctx, *targetUID)
		if err != nil {
			return nil, err
		}
		mutedUntil := t.options.now().Unix() + int64(duration)
		if err := t.updateGroupMember(ctx, groupUIN, targetUIN, MsgPushGroupMemberPatch{MutedUntil: &mutedUntil}); err != nil {
			return nil, err
		}
		return []Event{GroupMuteEvent{
			GroupUIN: groupUIN, UserUIN: targetUIN, UserUID: *targetUID,
			OperatorUIN: operatorUIN, OperatorUID: operatorUID, Duration: duration,
		}}, nil
	}
	return []Event{GroupWholeMuteEvent{
		GroupUIN: groupUIN, OperatorUIN: operatorUIN, OperatorUID: operatorUID, IsMute: duration != 0,
	}}, nil
}

func (t *MsgPushTransformer) parseGroupGrayTip(ctx context.Context, data []byte) ([]Event, error) {
	wrapper, err := decodeGroupGeneral0x2DC(data)
	if err != nil {
		return nil, err
	}
	body := wrapper.body
	if _, present := body["generalGrayTip"]; !present {
		return nil, nil
	}
	content := msgPushChild(body, "generalGrayTip")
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
	groupUIN := msgPushInt64(body, "groupUin")
	if groupUIN == 0 {
		groupUIN = wrapper.groupUIN
	}
	senderUID, err := t.uidByUIN(ctx, uin1, groupUIN)
	if err != nil {
		return nil, err
	}
	receiverUID, err := t.uidByUIN(ctx, uin2, groupUIN)
	if err != nil {
		return nil, err
	}
	action, present := params["action_str"]
	if !present {
		action = params["alt_str1"]
	}
	return []Event{GroupNudgeEvent{
		GroupUIN:  groupUIN,
		SenderUIN: uin1, SenderUID: senderUID, ReceiverUIN: uin2, ReceiverUID: receiverUID,
		DisplayAction: action, DisplaySuffix: params["suffix_str"], DisplayActionImgURL: params["action_img_url"],
	}}, nil
}

func parseGroupEssenceMessageChange(data []byte) ([]Event, error) {
	wrapper, err := decodeGroupGeneral0x2DC(data)
	if err != nil {
		return nil, err
	}
	if _, present := wrapper.body["essenceMessageChange"]; !present {
		return nil, nil
	}
	content := msgPushChild(wrapper.body, "essenceMessageChange")
	return []Event{GroupEssenceMessageChangeEvent{
		GroupUIN:    msgPushInt64(content, "groupUin"),
		MessageSeq:  int64(msgPushInt32(content, "msgSequence")),
		OperatorUIN: msgPushInt64(content, "operatorUin"),
		IsSet:       msgPushInt32(content, "setFlag") == 1,
	}}, nil
}

func (t *MsgPushTransformer) parseGroupRecall(ctx context.Context, data []byte) ([]Event, error) {
	wrapper, err := decodeGroupGeneral0x2DC(data)
	if err != nil {
		return nil, err
	}
	body := wrapper.body
	if _, present := body["recall"]; !present {
		return nil, nil
	}
	content := msgPushChild(body, "recall")
	groupUIN := msgPushInt64(body, "groupUin")
	if groupUIN == 0 {
		groupUIN = wrapper.groupUIN
	}
	operatorUID := msgPushString(content, "operatorUid")
	operatorUIN, err := t.uinByUID(ctx, operatorUID)
	if err != nil {
		return nil, err
	}
	displaySuffix := msgPushString(msgPushChild(content, "tipInfo"), "tip")
	recalled := msgPushChildren(content, "recallMessages")

	// Kotlin maps each recalled message in bot.async and awaits all of them.
	// Resolve concurrently while retaining the original protobuf list order.
	events := make([]Event, len(recalled))
	errs := make([]error, len(recalled))
	var wait sync.WaitGroup
	wait.Add(len(recalled))
	for index, recall := range recalled {
		go func() {
			defer wait.Done()
			authorUID := msgPushString(recall, "authorUid")
			authorUIN, err := t.uinByUID(ctx, authorUID)
			if err != nil {
				errs[index] = err
				return
			}
			events[index] = MessageRecallEvent{
				Scene: message.MessageSceneGroup, PeerUIN: groupUIN,
				MessageSeq: int64(msgPushInt32(recall, "sequence")), SenderUIN: authorUIN, SenderUID: authorUID,
				OperatorUIN: operatorUIN, OperatorUID: operatorUID, DisplaySuffix: displaySuffix,
			}
		}()
	}
	wait.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return events, nil
}

var groupSpecialTitleNoticeTag = regexp.MustCompile(`<(\{([^{}"\\]|"(\\.|[^"\\])*")*\})>`)

func (t *MsgPushTransformer) parseGroupSpecialTitleGrant(ctx context.Context, wrapper groupGeneral0x2DC) ([]Event, error) {
	eventParam, present := msgPushOptionalBytes(wrapper.body, "eventParam")
	if !present {
		return nil, nil
	}
	grant, err := wire.Unmarshal(schemas.MessageExtraGroupSpecialTitleGrantSchema, eventParam)
	if err != nil {
		return nil, fmt.Errorf("event: decode GroupSpecialTitleGrant: %w", err)
	}
	userUIN := msgPushInt64(grant, "userUin")
	if userUIN <= 0 {
		return nil, nil
	}
	title := ""
	for _, match := range groupSpecialTitleNoticeTag.FindAllStringSubmatch(msgPushString(grant, "notice"), -1) {
		var tag map[string]any
		decoder := json.NewDecoder(bytes.NewBufferString(match[1]))
		decoder.UseNumber()
		if err := decoder.Decode(&tag); err != nil {
			continue
		}
		var trailing any
		if err := decoder.Decode(&trailing); err != io.EOF {
			continue
		}
		if !specialTitleCommandIsOne(tag["cmd"]) {
			continue
		}
		candidate, ok := tag["text"].(string)
		if ok && candidate != "" {
			title = candidate
			break
		}
	}
	if title == "" {
		return nil, nil
	}
	if err := t.updateGroupMember(ctx, wrapper.groupUIN, userUIN, MsgPushGroupMemberPatch{SpecialTitle: &title}); err != nil {
		return nil, err
	}
	return []Event{GroupSpecialTitleGrantEvent{GroupUIN: wrapper.groupUIN, UserUIN: userUIN, SpecialTitle: title}}, nil
}

func specialTitleCommandIsOne(value any) bool {
	var text string
	switch command := value.(type) {
	case json.Number:
		text = command.String()
	case string:
		text = command
	default:
		return false
	}
	parsed, err := strconv.ParseInt(text, 10, 32)
	return err == nil && parsed == 1
}

func (t *MsgPushTransformer) parseGroupReaction(ctx context.Context, wrapper groupGeneral0x2DC) ([]Event, error) {
	body := wrapper.body
	if _, present := body["reaction"]; !present {
		return nil, nil
	}
	content := msgPushChild(body, "reaction")
	if _, present := content["data"]; !present {
		return nil, nil
	}
	data := msgPushChild(content, "data")
	if _, present := data["data"]; !present {
		return nil, nil
	}
	dataMiddle := msgPushChild(data, "data")
	if _, present := dataMiddle["target"]; !present {
		return nil, nil
	}
	if _, present := dataMiddle["data"]; !present {
		return nil, nil
	}
	target := msgPushChild(dataMiddle, "target")
	dataInner := msgPushChild(dataMiddle, "data")
	groupUIN := msgPushInt64(body, "groupUin")
	if groupUIN == 0 {
		groupUIN = wrapper.groupUIN
	}
	operatorUID := msgPushString(dataInner, "operatorUid")
	operatorUIN, err := t.uinByUID(ctx, operatorUID)
	if err != nil {
		return nil, err
	}
	return []Event{GroupMessageReactionEvent{
		GroupUIN: groupUIN, UserUIN: operatorUIN, UserUID: operatorUID,
		MessageSeq: int64(msgPushInt32(target, "sequence")), FaceID: msgPushString(dataInner, "code"),
		Type: msgPushInt32(dataInner, "reactionType"), IsAdd: msgPushInt32(dataInner, "type") == 1,
	}}, nil
}

func (t *MsgPushTransformer) parseGroupNameChange(ctx context.Context, wrapper groupGeneral0x2DC) ([]Event, error) {
	eventParam, present := msgPushOptionalBytes(wrapper.body, "eventParam")
	if !present {
		return nil, nil
	}
	content, err := wire.Unmarshal(schemas.MessageExtraGroupNameChangeSchema, eventParam)
	if err != nil {
		return nil, fmt.Errorf("event: decode GroupNameChange: %w", err)
	}
	operatorUID, present := msgPushOptionalString(wrapper.body, "operatorUid")
	if !present {
		return nil, nil
	}
	operatorUIN, err := t.uinByUID(ctx, *operatorUID)
	if err != nil {
		return nil, err
	}
	groupUIN := msgPushInt64(wrapper.body, "groupUin")
	if groupUIN == 0 {
		groupUIN = wrapper.groupUIN
	}
	return []Event{GroupNameChangeEvent{
		GroupUIN: groupUIN, NewGroupName: msgPushString(content, "name"),
		OperatorUIN: operatorUIN, OperatorUID: *operatorUID,
	}}, nil
}

func (t *MsgPushTransformer) parseGroupMsgMaskChange(ctx context.Context, wrapper groupGeneral0x2DC) ([]Event, error) {
	groupUIN := msgPushInt64(wrapper.body, "groupUin")
	if groupUIN == 0 {
		groupUIN = wrapper.groupUIN
	}
	if groupUIN == 0 {
		return nil, nil
	}
	if t.options.GroupExtraInfo == nil {
		return nil, ErrMsgPushGroupExtraInfoRequired
	}
	extra, err := t.options.GroupExtraInfo.FetchGroupExtraInfo(ctx, groupUIN)
	if err != nil {
		return nil, fmt.Errorf("event: fetch group %d extra info: %w", groupUIN, err)
	}
	cached, found, err := t.cachedGroup(ctx, groupUIN)
	if err != nil {
		return nil, err
	}
	if found {
		if cached.Data.MsgMask == extra.MsgMask {
			return nil, nil
		}
		if t.options.Cache != nil {
			if err := t.options.Cache.UpdateCachedGroup(ctx, groupUIN, MsgPushGroupPatch{MsgMask: &extra.MsgMask}); err != nil {
				return nil, fmt.Errorf("event: update group %d message mask: %w", groupUIN, err)
			}
		}
	}
	return []Event{GroupMsgMaskChangeEvent{GroupUIN: groupUIN, MsgMask: extra.MsgMask}}, nil
}
