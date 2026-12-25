package event

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/wzaidev/gooq/message"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	"github.com/wzaidev/gooq/wire"
)

func TestGroupGeneral0x2DCCustomFramingAndMalformedInput(t *testing.T) {
	content := testGeneral0x2DC(t, 30003, wire.Message{"type": int32(1), "field13": int32(6)})
	wrapper, err := decodeGroupGeneral0x2DC(content)
	if err != nil {
		t.Fatal(err)
	}
	if wrapper.groupUIN != 30003 || wrapper.flag != 1 || int(wrapper.length) != len(content)-groupGeneral0x2DCHeaderSize || msgPushInt32(wrapper.body, "type") != 1 {
		t.Fatalf("wrapper = %+v", wrapper)
	}
	for size := 0; size < groupGeneral0x2DCHeaderSize; size++ {
		if _, err := decodeGroupGeneral0x2DC(make([]byte, size)); err == nil {
			t.Fatalf("accepted %d-byte header", size)
		}
	}
	malformed := append(make([]byte, groupGeneral0x2DCHeaderSize), 0x0a, 0x05, 0x00)
	if _, err := decodeGroupGeneral0x2DC(malformed); err == nil {
		t.Fatal("accepted malformed body")
	}
}

func TestMsgPushGroupMemberAndWholeMute(t *testing.T) {
	resolver := &fakeIdentityResolver{uinByUID: map[string]int64{"u_operator": 555, "u_target": 444}}
	cache := &fakeEventCache{}
	now := time.Unix(1700000100, 999)
	transformer := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver, Cache: cache, Now: func() time.Time { return now }})
	member := mustEventWire(t, schemas.MessageExtraGroupMuteSchema, wire.Message{
		"groupUin": int64(30003), "operatorUid": "u_operator",
		"info": wire.Message{"state": wire.Message{"targetUid": "u_target", "duration": int32(60)}},
	})
	events, err := transformer.Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 12, member))
	if err != nil || len(events) != 1 {
		t.Fatalf("member mute = %#v, %v", events, err)
	}
	mute := events[0].(GroupMuteEvent)
	if mute.GroupUIN != 30003 || mute.UserUIN != 444 || mute.UserUID != "u_target" || mute.OperatorUIN != 555 || mute.OperatorUID != "u_operator" || mute.Duration != 60 {
		t.Fatalf("member mute = %+v", mute)
	}
	if len(cache.memberPatches) != 1 || cache.memberPatches[0].patch.MutedUntil == nil || *cache.memberPatches[0].patch.MutedUntil != 1700000160 {
		t.Fatalf("mute cache = %#v", cache.memberPatches)
	}

	whole := mustEventWire(t, schemas.MessageExtraGroupMuteSchema, wire.Message{
		"groupUin": int64(30003), "operatorUid": "u_operator",
		"info": wire.Message{"state": wire.Message{"duration": int32(0)}},
	})
	events, err = transformer.Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 12, whole))
	if err != nil || len(events) != 1 {
		t.Fatalf("whole mute = %#v, %v", events, err)
	}
	wholeMute := events[0].(GroupWholeMuteEvent)
	if wholeMute.GroupUIN != 30003 || wholeMute.OperatorUIN != 555 || wholeMute.IsMute {
		t.Fatalf("whole mute = %+v", wholeMute)
	}
}

func TestMsgPushGroupNudgeGrayTip(t *testing.T) {
	resolver := &fakeIdentityResolver{uidByUIN: map[int64]string{111: "u_sender", 222: "u_receiver"}}
	grayTip := wire.Message{
		"bizType": int32(12),
		"templateParams": []wire.Message{
			{"key": "uin_str1", "value": "111"},
			{"key": "uin_str2", "value": "222"},
			{"key": "alt_str1", "value": "poked"},
			{"key": "suffix_str", "value": "hard"},
			{"key": "action_img_url", "value": "https://img.test/nudge"},
		},
	}
	content := testGeneral0x2DC(t, 30003, wire.Message{"generalGrayTip": grayTip})
	events, err := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver}).Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 20, content))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	nudge := events[0].(GroupNudgeEvent)
	if nudge.GroupUIN != 30003 || nudge.SenderUIN != 111 || nudge.SenderUID != "u_sender" || nudge.ReceiverUIN != 222 || nudge.ReceiverUID != "u_receiver" || nudge.DisplayAction != "poked" || nudge.DisplaySuffix != "hard" || nudge.DisplayActionImgURL != "https://img.test/nudge" {
		t.Fatalf("nudge = %+v", nudge)
	}
	if !reflect.DeepEqual(resolver.uidHints, [][]int64{{30003}, {30003}}) {
		t.Fatalf("group hints = %#v", resolver.uidHints)
	}

	wrongBiz := testGeneral0x2DC(t, 30003, wire.Message{"generalGrayTip": wire.Message{"bizType": int32(1)}})
	events, err = NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 20, wrongBiz))
	if err != nil || events != nil {
		t.Fatalf("wrong biz = %#v, %v", events, err)
	}
}

func TestMsgPushGroupEssenceMessageChange(t *testing.T) {
	content := testGeneral0x2DC(t, 1, wire.Message{"essenceMessageChange": wire.Message{
		"groupUin": int64(30003), "msgSequence": int32(765), "operatorUin": int64(555), "setFlag": int32(1),
	}})
	events, err := NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 21, content))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	essence := events[0].(GroupEssenceMessageChangeEvent)
	if essence.GroupUIN != 30003 || essence.MessageSeq != 765 || essence.OperatorUIN != 555 || !essence.IsSet {
		t.Fatalf("essence = %+v", essence)
	}
}

func TestMsgPushGroupRecallResolvesConcurrentlyAndPreservesOrder(t *testing.T) {
	started := make(chan string, 2)
	release := make(chan struct{})
	resolver := &fakeIdentityResolver{uinByUID: map[string]int64{
		"u_operator": 555, "u_author_a": 111, "u_author_b": 222,
	}}
	resolver.uinHook = func(uid string) error {
		if uid == "u_author_a" || uid == "u_author_b" {
			started <- uid
			<-release
		}
		return nil
	}
	content := testGeneral0x2DC(t, 30003, wire.Message{"recall": wire.Message{
		"operatorUid": "u_operator", "tipInfo": wire.Message{"tip": "withdrawn"},
		"recallMessages": []wire.Message{
			{"sequence": int32(20), "authorUid": "u_author_a"},
			{"sequence": int32(10), "authorUid": "u_author_b"},
		},
	}})
	transformer := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver})
	type result struct {
		events []Event
		err    error
	}
	done := make(chan result, 1)
	go func() {
		events, err := transformer.Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 17, content))
		done <- result{events: events, err: err}
	}()
	for range 2 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			close(release)
			t.Fatal("recall author lookups did not run concurrently")
		}
	}
	close(release)
	var parsed result
	select {
	case parsed = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("recall parsing did not finish")
	}
	if parsed.err != nil || len(parsed.events) != 2 {
		t.Fatalf("recalls = %#v, %v", parsed.events, parsed.err)
	}
	first := parsed.events[0].(MessageRecallEvent)
	second := parsed.events[1].(MessageRecallEvent)
	if first.MessageSeq != 20 || first.SenderUIN != 111 || second.MessageSeq != 10 || second.SenderUIN != 222 {
		t.Fatalf("ordered recalls = %+v, %+v", first, second)
	}
	for _, recall := range []MessageRecallEvent{first, second} {
		if recall.Scene != message.MessageSceneGroup || recall.PeerUIN != 30003 || recall.OperatorUIN != 555 || recall.OperatorUID != "u_operator" || recall.DisplaySuffix != "withdrawn" {
			t.Fatalf("recall = %+v", recall)
		}
	}
}

func TestMsgPushGroupSpecialTitleJSONAndCache(t *testing.T) {
	notice := `恭喜<{"cmd":5,"text":"member"}>获得<{"cmd":1,"text":"精英}>冠军","data":"}>inside"}>头衔`
	grant := mustEventWire(t, schemas.MessageExtraGroupSpecialTitleGrantSchema, wire.Message{"notice": notice, "userUin": int64(444)})
	content := testGeneral0x2DC(t, 30003, wire.Message{
		"type": int32(1), "field13": int32(6), "eventParam": grant,
	})
	cache := &fakeEventCache{}
	events, err := NewMsgPushTransformer(MsgPushOptions{Cache: cache}).Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 16, content))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	title := events[0].(GroupSpecialTitleGrantEvent)
	if title.GroupUIN != 30003 || title.UserUIN != 444 || title.SpecialTitle != "精英}>冠军" {
		t.Fatalf("title = %+v", title)
	}
	if len(cache.memberPatches) != 1 || cache.memberPatches[0].patch.SpecialTitle == nil || *cache.memberPatches[0].patch.SpecialTitle != "精英}>冠军" {
		t.Fatalf("title cache = %#v", cache.memberPatches)
	}

	invalid := mustEventWire(t, schemas.MessageExtraGroupSpecialTitleGrantSchema, wire.Message{
		"notice": `<{"cmd":1,"text":""}><{"cmd":2,"text":"wrong"}>`, "userUin": int64(444),
	})
	content = testGeneral0x2DC(t, 30003, wire.Message{"type": int32(1), "field13": int32(6), "eventParam": invalid})
	events, err = NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 16, content))
	if err != nil || events != nil {
		t.Fatalf("invalid title = %#v, %v", events, err)
	}
}

func TestMsgPushGroupNameChange(t *testing.T) {
	resolver := &fakeIdentityResolver{uinByUID: map[string]int64{"u_operator": 555}}
	name := mustEventWire(t, schemas.MessageExtraGroupNameChangeSchema, wire.Message{"name": "new name"})
	content := testGeneral0x2DC(t, 30003, wire.Message{
		"type": int32(1), "field13": int32(12), "eventParam": name, "operatorUid": "u_operator",
	})
	events, err := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver}).Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 16, content))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	change := events[0].(GroupNameChangeEvent)
	if change.GroupUIN != 30003 || change.NewGroupName != "new name" || change.OperatorUIN != 555 || change.OperatorUID != "u_operator" {
		t.Fatalf("name change = %+v", change)
	}
}

func TestMsgPushGroupMessageReaction(t *testing.T) {
	resolver := &fakeIdentityResolver{uinByUID: map[string]int64{"u_operator": 555}}
	content := testGeneral0x2DC(t, 30003, wire.Message{
		"type": int32(36), "field13": int32(35),
		"reaction": wire.Message{"data": wire.Message{"data": wire.Message{
			"target": wire.Message{"sequence": int32(987)},
			"data":   wire.Message{"code": "128077", "reactionType": int32(1), "operatorUid": "u_operator", "type": int32(1)},
		}}},
	})
	events, err := NewMsgPushTransformer(MsgPushOptions{IdentityResolver: resolver}).Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 16, content))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	reaction := events[0].(GroupMessageReactionEvent)
	if reaction.GroupUIN != 30003 || reaction.UserUIN != 555 || reaction.UserUID != "u_operator" || reaction.MessageSeq != 987 || reaction.FaceID != "128077" || reaction.Type != 1 || !reaction.IsAdd {
		t.Fatalf("reaction = %+v", reaction)
	}

	missingData := testGeneral0x2DC(t, 30003, wire.Message{"type": int32(36), "field13": int32(35), "reaction": wire.Message{}})
	events, err = NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 16, missingData))
	if err != nil || events != nil {
		t.Fatalf("missing reaction data = %#v, %v", events, err)
	}
}

func TestMsgPushGroupMessageMaskFetchCompareAndUpdate(t *testing.T) {
	extra := &fakeExtraInfoService{result: groupservice.FetchGroupExtraInfoResult{MsgMask: groupservice.GroupMsgMaskShield}}
	cache := &fakeEventCache{groupFound: true, group: MsgPushGroup{Data: groupservice.GroupData{MsgMask: groupservice.GroupMsgMaskNotify}}}
	content := testGeneral0x2DC(t, 30003, wire.Message{"type": int32(17)})
	transformer := NewMsgPushTransformer(MsgPushOptions{GroupExtraInfo: extra, Cache: cache})
	events, err := transformer.Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 16, content))
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, err = %v", events, err)
	}
	change := events[0].(GroupMsgMaskChangeEvent)
	if change.GroupUIN != 30003 || change.MsgMask != groupservice.GroupMsgMaskShield || cache.group.Data.MsgMask != groupservice.GroupMsgMaskShield || !reflect.DeepEqual(extra.calls, []int64{30003}) {
		t.Fatalf("mask = %+v cache = %+v calls = %#v", change, cache.group, extra.calls)
	}
	events, err = transformer.Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 16, content))
	if err != nil || events != nil {
		t.Fatalf("unchanged mask = %#v, %v", events, err)
	}

	zeroGroup := testGeneral0x2DC(t, 0, wire.Message{"type": int32(17)})
	events, err = NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 16, zeroGroup))
	if err != nil || events != nil {
		t.Fatalf("zero group = %#v, %v", events, err)
	}
}

func TestMsgPushGroupUnknownGeneralBranches(t *testing.T) {
	for _, body := range []wire.Message{
		{"type": int32(1), "field13": int32(999)},
		{"type": int32(36), "field13": int32(999)},
		{"type": int32(999)},
	} {
		content := testGeneral0x2DC(t, 30003, body)
		events, err := NewMsgPushTransformer(MsgPushOptions{}).Parse(context.Background(), testPush(t, msgPushEvent0x2DC, 16, content))
		if err != nil || events != nil {
			t.Fatalf("body %#v = %#v, %v", body, events, err)
		}
	}
}
