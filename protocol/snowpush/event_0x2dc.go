package snowpush

import (
	"encoding/json"
	"fmt"
	"regexp"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	SubGroupMute     = 12
	SubGroupReaction = 16
	SubGroupRecall   = 17
	SubGroupGreyTip  = 20
	SubGroupEssence  = 21
)

func DecodeEvent0x2dc(ctx *Context) ([]Event, error) {
	switch ctx.Head.SubType {
	case SubGroupMute:
		return decodeGroupMute(ctx)
	case SubGroupReaction:
		return decodeSubType16(ctx)
	case SubGroupRecall:
		return decodeGroupRecall(ctx)
	case SubGroupGreyTip:
		return decodeGroupGreyTip(ctx)
	case SubGroupEssence:
		return decodeGroupEssence(ctx)
	default:
		return nil, nil
	}
}

func decodeGroupMute(ctx *Context) ([]Event, error) {
	mute, err := decode(schemas.NotifyGroupMuteSchema, ctx.Content, "GroupMute")
	if err != nil {
		return nil, err
	}
	data, ok := child(mute, "data")
	if !ok {
		return nil, nil
	}
	state, ok := child(data, "state")
	if !ok {
		return nil, nil
	}
	duration := int64Field(state, "duration")
	if uint64Field(state, "duration") == 0xffffffff {
		duration = 0x7fffffff
	}
	time := int64Field(data, "timestamp")
	if !present(data, "timestamp") {
		time = ctx.Head.Timestamp
	}
	groupId := int64Field(mute, "groupUin")
	operatorUid := stringField(mute, "operatorUid")
	targetUid := stringField(state, "targetUid")
	return []Event{&GroupMute{
		Common:      common("group_mute", time, ctx.SelfUin),
		GroupId:     groupId,
		OperatorUin: resolveUid(ctx.Deps, groupId, operatorUid),
		OperatorUid: operatorUid,
		UserUin:     resolveUid(ctx.Deps, groupId, targetUid),
		UserUid:     targetUid,
		Duration:    duration,
	}}, nil
}

func unwrapGroupNotifyPayload(content []byte) []byte {
	if len(content) <= 7 {
		return nil
	}
	lenBE := int(content[5])<<8 | int(content[6])
	lenLE := int(content[5]) | int(content[6])<<8
	if 7+lenBE <= len(content) {
		return content[7 : 7+lenBE]
	}
	if 7+lenLE <= len(content) {
		return content[7 : 7+lenLE]
	}
	return content[7:]
}

func decodeGroupNotify(ctx *Context) (wire.Message, error) {
	payload := unwrapGroupNotifyPayload(ctx.Content)
	if payload == nil {
		return nil, nil
	}
	return decode(schemas.NotifyNotifyMessageBodySchema, payload, "NotifyMessageBody")
}

func decodeGroupRecall(ctx *Context) ([]Event, error) {
	notify, err := decodeGroupNotify(ctx)
	if err != nil || notify == nil {
		return nil, err
	}
	recall, ok := child(notify, "recall")
	if !ok {
		return nil, nil
	}
	messages := children(recall, "recallMessages")
	if len(messages) == 0 {
		return nil, nil
	}
	// QQ exposes the first recalled message. Later entries are separate wire
	// metadata and must not replace its sequence/author/time.
	recalled := messages[0]
	groupId := int64Field(notify, "groupUin")
	operatorUid := stringField(recall, "operatorUid")
	if operatorUid == "" {
		operatorUid = stringField(notify, "operatorUid")
	}
	authorUid := stringField(recalled, "authorUid")
	time := int64Field(recalled, "time")
	if !present(recalled, "time") {
		time = ctx.Head.Timestamp
	}
	return []Event{&GroupRecall{
		Common:      common("group_recall", time, ctx.SelfUin),
		GroupId:     groupId,
		OperatorUin: resolveUid(ctx.Deps, groupId, operatorUid),
		OperatorUid: operatorUid,
		AuthorUin:   resolveUid(ctx.Deps, groupId, authorUid),
		AuthorUid:   authorUid,
		MsgSeq:      int64Field(recalled, "sequence"),
	}}, nil
}

func decodeGroupGreyTip(ctx *Context) ([]Event, error) {
	notify, err := decodeGroupNotify(ctx)
	if err != nil || notify == nil {
		return nil, err
	}
	tip, ok := child(notify, "generalGrayTip")
	if !ok || uint64Field(tip, "busiType") != 12 {
		return nil, nil
	}
	values := templateValues(children(tip, "msgTemplParam"))
	groupId := int64Field(notify, "groupUin")
	return []Event{&GroupPoke{
		Common:       common("group_poke", ctx.Head.Timestamp, ctx.SelfUin),
		GroupId:      groupId,
		UserUin:      resolveUid(ctx.Deps, groupId, templateValue(values, "uin_str1")),
		TargetUin:    resolveUid(ctx.Deps, groupId, templateValue(values, "uin_str2")),
		Action:       templateValue(values, "action_str", "alt_str1"),
		Suffix:       templateValue(values, "suffix_str"),
		ActionImgUrl: templateValue(values, "action_img_url"),
	}}, nil
}

func decodeGroupEssence(ctx *Context) ([]Event, error) {
	notify, err := decodeGroupNotify(ctx)
	if err != nil || notify == nil {
		return nil, err
	}
	essence, ok := child(notify, "essenceMessage")
	if !ok {
		return nil, nil
	}
	setFlag := int64Field(essence, "setFlag")
	if !present(essence, "setFlag") {
		setFlag = int64Field(essence, "setFlag2")
	}
	groupId := int64Field(essence, "groupUin")
	if !present(essence, "groupUin") {
		groupId = int64Field(notify, "groupUin")
	}
	msgSeq := int64Field(essence, "msgSequence")
	if !present(essence, "msgSequence") {
		msgSeq = int64Field(essence, "msgSequence2")
	}
	if !present(essence, "msgSequence") && !present(essence, "msgSequence2") {
		msgSeq = int64Field(notify, "msgSequence")
	}
	time := int64Field(essence, "timestamp")
	if !present(essence, "timestamp") {
		time = ctx.Head.Timestamp
	}
	return []Event{&GroupEssence{
		Common:      common("group_essence", time, ctx.SelfUin),
		GroupId:     groupId,
		SenderUin:   int64Field(essence, "memberUin"),
		OperatorUin: int64Field(essence, "operatorUin"),
		MsgSeq:      msgSeq,
		Random:      int64Field(essence, "random"),
		Set:         setFlag == 1,
	}}, nil
}

const groupReactionPrefixBytes = 7

func decodeSubType16(ctx *Context) ([]Event, error) {
	if len(ctx.Content) <= groupReactionPrefixBytes {
		return nil, nil
	}
	payload := ctx.Content[groupReactionPrefixBytes:]
	notify, err := decode(schemas.NotifyNotifyMessageBodySchema, payload, "NotifyMessageBody subtype16")
	if err != nil {
		return nil, err
	}
	switch int64Field(notify, "field13") {
	case 6:
		return decodeGroupTitle(ctx, payload)
	case 12:
		return decodeGroupName(ctx, payload)
	case 35:
		return decodeGroupMsgEmojiLike(ctx, payload)
	default:
		return nil, nil
	}
}

var richTipToken = regexp.MustCompile(`<\{[^<>]*\}>`)

func extractTitleFromTip(text string) string {
	tokens := richTipToken.FindAllString(text, -1)
	if len(tokens) == 0 {
		return ""
	}
	last := tokens[len(tokens)-1]
	var value struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(last[1:len(last)-1]), &value); err != nil {
		return ""
	}
	return value.Text
}

func decodeGroupTitle(ctx *Context, payload []byte) ([]Event, error) {
	notify, err := decode(schemas.NotifyNotifyMessageBodySchema, payload, "NotifyMessageBody title")
	if err != nil {
		return nil, err
	}
	paramBytes := bytesField(notify, "eventParam")
	if len(paramBytes) == 0 {
		return nil, nil
	}
	param, err := decode(schemas.NotifyGroupSpecialTitleChangeSchema, paramBytes, "GroupSpecialTitleChange")
	if err != nil {
		return nil, err
	}
	userUin := int64Field(param, "memberUin")
	title := extractTitleFromTip(stringField(param, "tipText"))
	if userUin == 0 || title == "" {
		return nil, nil
	}
	return []Event{&GroupTitleChange{
		Common:  common("group_title_change", ctx.Head.Timestamp, ctx.SelfUin),
		GroupId: int64Field(notify, "groupUin"),
		UserUin: userUin,
		Title:   title,
	}}, nil
}

func decodeGroupName(ctx *Context, payload []byte) ([]Event, error) {
	notify, err := decode(schemas.NotifyNotifyMessageBodySchema, payload, "NotifyMessageBody name")
	if err != nil {
		return nil, err
	}
	paramBytes := bytesField(notify, "eventParam")
	if len(paramBytes) == 0 {
		return nil, nil
	}
	param, err := decode(schemas.NotifyGroupNameChangeSchema, paramBytes, "GroupNameChange")
	if err != nil {
		return nil, err
	}
	name := stringField(param, "name")
	if name == "" {
		return nil, nil
	}
	groupId := int64Field(notify, "groupUin")
	operatorUid := stringField(notify, "operatorUid")
	return []Event{&GroupNameChange{
		Common:      common("group_name_change", ctx.Head.Timestamp, ctx.SelfUin),
		GroupId:     groupId,
		OperatorUin: resolveUid(ctx.Deps, groupId, operatorUid),
		OperatorUid: operatorUid,
		Name:        name,
	}}, nil
}

func decodeGroupMsgEmojiLike(ctx *Context, payload []byte) ([]Event, error) {
	notify, err := decode(schemas.NotifyGroupReactNotifySchema, payload, "GroupReactNotify")
	if err != nil {
		return nil, err
	}
	if int64Field(notify, "field13") != 35 {
		return nil, nil
	}
	outer, _ := child(notify, "groupReactionData")
	inner, _ := child(outer, "data")
	data, _ := child(inner, "data")
	content, ok := child(data, "groupReactionDataContent")
	if !ok {
		return nil, nil
	}
	target, _ := child(data, "groupReactionTarget")
	groupId := int64Field(notify, "groupUin")
	operatorUid := stringField(content, "operatorUid")
	count := int64Field(content, "count")
	if !present(content, "count") {
		count = 1
	}
	reactionType := int64Field(content, "type")
	if !present(content, "type") {
		reactionType = 1
	}
	if groupId < 0 {
		return nil, fmt.Errorf("snowpush: reaction has invalid group")
	}
	return []Event{&GroupMsgEmojiLike{
		Common:      common("group_msg_emoji_like", ctx.Head.Timestamp, ctx.SelfUin),
		GroupId:     groupId,
		OperatorUin: resolveUid(ctx.Deps, groupId, operatorUid),
		OperatorUid: operatorUid,
		MsgSeq:      int64Field(target, "seq"),
		EmojiId:     stringField(content, "code"),
		Count:       count,
		IsAdd:       reactionType == 1,
	}}, nil
}
