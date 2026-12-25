package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"

	messagesnowluma "github.com/wzaidev/gooq/message/snowluma"
	"github.com/wzaidev/gooq/protocol/dataline"
	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/snowpush"
	"github.com/wzaidev/gooq/snowluma/eventbus"
	"github.com/wzaidev/gooq/snowluma/identity"
	"github.com/wzaidev/gooq/wire"
)

func TestRawGroupMessageDecodesEmitsAndSelfHealsCache(t *testing.T) {
	formatted := 0
	pipeline, service, capture, busErrors, pipelineErrors := newTestPipeline(t, Options{
		Formatter: func(event snowpush.Event) (string, bool) {
			return "formatted " + event.CommonFields().Kind, false
		},
		OnFormatted: func(_ context.Context, event FormattedEvent) {
			if !strings.HasPrefix(event.Message, "formatted ") {
				t.Errorf("formatted event = %#v", event)
			}
			formatted++
		},
	})
	if err := service.RememberGroups([]identity.Group{{GroupID: uint64(testGroupID), GroupName: "group"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberGroupMembers(uint64(testGroupID), []identity.GroupMember{{
		UID: "u_member", UIN: 222, Nickname: "nick", Card: "old", Role: "member",
	}}); err != nil {
		t.Fatal(err)
	}
	pipeline.Events.OnAny(eventbus.NewHandler(func(context.Context, any) error {
		return errors.New("subscriber failed")
	}))
	pipeline.Events.OnAny(eventbus.NewHandler(func(context.Context, any) error {
		panic("subscriber panicked")
	}))

	packet := rawPush(t, snowpush.PkgGroupMessage, 0, wire.Message{
		"fromUin": uint32(222), "fromUid": "u_member",
		"grp": wire.Message{
			"groupUin": uint32(testGroupID), "groupName": "group", "memberName": "nick", "memberCard": []byte("fresh"),
		},
	}, textBody("hello raw"), nil)
	terminal, err := pipeline.Process(context.Background(), packet)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if terminal.Outcome != "completed" || terminal.Reason != "dispatch_complete" || terminal.Events != 1 || terminal.Dispatched != 2 {
		t.Fatalf("terminal = %#v", terminal)
	}
	if formatted != 2 {
		t.Fatalf("formatting hooks = %d, want original and derived events", formatted)
	}
	member, found := service.FindGroupMember(uint64(testGroupID), 222)
	if !found || member.Card != "fresh" {
		t.Fatalf("self-healed member = %#v, found=%v", member, found)
	}
	events := capture.snapshot()
	if len(events) != 2 {
		t.Fatalf("events = %#v", events)
	}
	message, ok := events[0].(*snowpush.GroupMessage)
	if !ok || message.SenderCard != "fresh" || len(message.Elements) != 1 || message.Elements[0].Text != "hello raw" {
		t.Fatalf("group message = %#v", events[0])
	}
	if _, ok := message.Elements[0].Data.(*messagesnowluma.TextElement); !ok {
		t.Fatalf("rich element data = %T", message.Elements[0].Data)
	}
	change, ok := events[1].(*snowpush.GroupCardChange)
	if !ok || change.CardOld != "old" || change.CardNew != "fresh" {
		t.Fatalf("derived card change = %#v", events[1])
	}
	if got := len(busErrors.snapshot()); got != 4 {
		t.Fatalf("isolated subscriber errors = %d, want error and panic for both events", got)
	}
	if got := len(pipelineErrors.snapshot()); got != 0 {
		t.Fatalf("subscriber failures leaked into packet errors: %v", pipelineErrors.snapshot())
	}
}

func TestNativeDuplicateSystemPushSuppressesDecodeAndEffects(t *testing.T) {
	pipeline, service, capture, _, _ := newTestPipeline(t, Options{})
	if err := service.RememberGroups([]identity.Group{{GroupID: 42, GroupName: "group"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberGroupMembers(42, nil); err != nil {
		t.Fatal(err)
	}
	content := wire.MustMarshal(schemas.NotifyGroupChangeSchema, wire.Message{
		"groupUin": uint32(42), "memberUid": "222", "decreaseType": uint32(2),
	})
	packet := rawPush(t, snowpush.PkgGroupMemberJoin, 0, wire.Message{
		"fromUin": uint32(42),
	}, nil, content)
	first, err := pipeline.Process(context.Background(), packet)
	if err != nil || first.Dispatched != 1 {
		t.Fatalf("first terminal = %#v, err=%v", first, err)
	}
	second, err := pipeline.Process(context.Background(), packet)
	if err != nil {
		t.Fatalf("duplicate Process: %v", err)
	}
	if second.Outcome != "dropped" || second.Reason != "no_events" || second.Events != 0 || second.Dispatched != 0 {
		t.Fatalf("duplicate terminal = %#v", second)
	}
	if got := len(capture.ofKind("group_member_join")); got != 1 {
		t.Fatalf("join events = %d, want 1", got)
	}
	if _, found := service.FindGroupMember(42, 222); !found {
		t.Fatal("first join did not update the live roster")
	}
}

func TestOfflineReceiptIsSuppressedBeforeBlankSurvivalAndIdentityEffects(t *testing.T) {
	pipeline, service, capture, _, _ := newTestPipeline(t, Options{})
	packet := rawPush(t, snowpush.PkgPrivateMessage, 7, wire.Message{
		"fromUin": uint32(222), "fromUid": "u_receipt_peer",
	}, wire.Message{"richText": wire.Message{
		"notOnlineFile": wire.Message{
			"fileType": uint32(1), "fileUuid": "file-1", "fileName": "already-downloaded",
			"fileSize": uint64(10), "downloadFlag": uint32(2),
		},
	}}, nil)
	terminal, err := pipeline.Process(context.Background(), packet)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if terminal.Outcome != "dropped" || terminal.Reason != "no_events" || terminal.Dispatched != 0 {
		t.Fatalf("receipt terminal = %#v", terminal)
	}
	if len(capture.snapshot()) != 0 {
		t.Fatalf("receipt emitted events: %#v", capture.snapshot())
	}
	if _, found := service.FindUINByUID("u_receipt_peer"); found {
		t.Fatal("suppressed receipt performed an identity observation")
	}
}

func TestDatalineWinsBeforeOrdinaryPrivateBodyDecode(t *testing.T) {
	pipeline, _, capture, _, _ := newTestPipeline(t, Options{})
	sourceTerminal := dataline.TerPad
	sessionID := uint64(123)
	content, err := dataline.EncodeText(dataline.TextParams{
		SelfUIN: 10001, SrcTerType: &sourceTerminal, DstTerType: dataline.TerPC,
		Text: "from pad", SessionID: &sessionID,
	})
	if err != nil {
		t.Fatal(err)
	}
	packet := rawPush(t, snowpush.PkgPrivateFileMessage, 7, wire.Message{
		"fromUin": uint32(10001), "fromUid": "u_self",
	}, nil, content)
	terminal, err := pipeline.Process(context.Background(), packet)
	if err != nil || terminal.Dispatched != 1 {
		t.Fatalf("dataline terminal = %#v, err=%v", terminal, err)
	}
	events := capture.ofKind("friend_message")
	if len(events) != 1 {
		t.Fatalf("friend events = %#v", capture.snapshot())
	}
	message := events[0].(*snowpush.FriendMessage)
	if message.SenderUin != int64(dataline.UINPad) || message.PeerUin != int64(dataline.UINPad) || message.SenderNick != "我的Pad" {
		t.Fatalf("dataline sender = %#v", message)
	}
	if len(message.Elements) != 1 || message.Elements[0].Text != "from pad" {
		t.Fatalf("dataline elements = %#v", message.Elements)
	}
	if _, ok := message.Elements[0].Data.(*messagesnowluma.TextElement); !ok {
		t.Fatalf("dataline concrete element = %T", message.Elements[0].Data)
	}
}

func TestUnregisteredPacketHasOneDroppedTerminal(t *testing.T) {
	var terminals []Terminal
	pipeline, _, capture, _, _ := newTestPipeline(t, Options{
		OnTerminal: func(_ context.Context, terminal Terminal) { terminals = append(terminals, terminal) },
	})
	terminal, err := pipeline.Process(context.Background(), snowpush.Packet{ServiceCmd: "unknown.command", SeqId: 88})
	if err != nil || terminal.Outcome != "dropped" || terminal.Reason != "parser_unregistered" {
		t.Fatalf("terminal = %#v, err=%v", terminal, err)
	}
	if len(terminals) != 1 || terminals[0].SeqID != 88 || terminals[0].Dispatched != 0 {
		t.Fatalf("terminal hooks = %#v", terminals)
	}
	if len(capture.snapshot()) != 0 {
		t.Fatal("unregistered command emitted an event")
	}
}
