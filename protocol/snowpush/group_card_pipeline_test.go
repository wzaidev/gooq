package snowpush

import (
	"context"
	"encoding/hex"
	"sync"
	"testing"

	"github.com/wzaidev/gooq/wire"
)

func mustHex(t *testing.T, value string) []byte {
	t.Helper()
	data, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func groupMessageFixture(card []byte, cardType int64) wire.Message {
	group := wire.Message{"groupUin": uint32(42), "memberCard": card}
	if cardType != 0 {
		group["memberCardType"] = uint32(cardType)
	}
	return fixtureMessage(82, 0, wire.Message{
		"fromUin": uint32(123), "grp": group,
	}, fixtureTextBody("hello"), nil)
}

func TestGroupMessageSourceFixtureCardAndNicknameHandling(t *testing.T) {
	card := mustHex(t, "10000a051203e794b20a080a01ff1203e581870a070a001203e581870a051203e4b999")
	deps := fixtureDeps()
	identity := deps.Identity.(*fixtureIdentity)
	identity.members[memberKey(42, 123)] = GroupMemberInfo{Uin: 123, Nickname: "nickname", Card: "outdated", Role: "member"}
	event := fixtureEvent(t, deps, groupMessageFixture(card, 0)).(*GroupMessage)
	if event.SenderNick != "nickname" || event.SenderCard != "甲乙" || event.SenderRole != "member" {
		t.Fatalf("cached rich card = %#v", event)
	}

	cold := fixtureEvent(t, fixtureDeps(), groupMessageFixture(card, 0)).(*GroupMessage)
	if cold.SenderNick != "甲乙" || cold.SenderCard != "" {
		t.Fatalf("cold rich card = %#v", cold)
	}

	literal := []byte("\n\t!abcdefgh")
	deps = fixtureDeps()
	identity = deps.Identity.(*fixtureIdentity)
	identity.members[memberKey(42, 123)] = GroupMemberInfo{Uin: 123, Nickname: "nickname", Card: "existing card"}
	nickname := fixtureEvent(t, deps, groupMessageFixture(literal, 2)).(*GroupMessage)
	if nickname.SenderNick != string(literal) || nickname.SenderCard != "existing card" {
		t.Fatalf("memberCardType2 = %#v", nickname)
	}

	damaged := mustHex(t, "0a051202ff00")
	damagedEvent := fixtureEvent(t, deps, groupMessageFixture(damaged, 0)).(*GroupMessage)
	if damagedEvent.SenderNick != "nickname" || damagedEvent.SenderCard != "existing card" || len(damagedEvent.Elements) != 1 {
		t.Fatalf("damaged metadata discarded message = %#v", damagedEvent)
	}
}

type cardUpdate struct {
	groupId int64
	uin     int64
	card    string
}

type cardUpdaterFunc func(context.Context, int64, int64, string) error

func (f cardUpdaterFunc) UpdateGroupMemberCard(ctx context.Context, groupId, uin int64, card string) error {
	return f(ctx, groupId, uin, card)
}

func TestDispatcherDerivesOldNewGroupCardChange(t *testing.T) {
	deps := fixtureDeps()
	identity := deps.Identity.(*fixtureIdentity)
	identity.members[memberKey(42, 123)] = GroupMemberInfo{Uin: 123, Nickname: "nickname", Card: "old"}
	var updates []cardUpdate
	dispatcher := NewDispatcher(deps)
	dispatcher.Cards = cardUpdaterFunc(func(ctx context.Context, groupId, uin int64, card string) error {
		updates = append(updates, cardUpdate{groupId: groupId, uin: uin, card: card})
		return nil
	})
	parser := NewParser(deps)
	events, err := parser.ParseOrThrow(fixturePush(t, groupMessageFixture([]byte("new"), 0)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := dispatcher.Dispatch(context.Background(), events)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Fatalf("dispatch = %#v", out)
	}
	change, ok := out[1].(*GroupCardChange)
	if !ok || change.CardOld != "old" || change.CardNew != "new" || change.GroupId != 42 || change.UserUin != 123 || change.Time != fixtureTime || change.SelfUin != fixtureSelf {
		t.Fatalf("derived change = %#v", out[1])
	}
	if len(updates) != 1 || updates[0].card != "new" {
		t.Fatalf("updates = %#v", updates)
	}

	coldOut, err := NewDispatcher(fixtureDeps()).Dispatch(context.Background(), events)
	if err != nil || len(coldOut) != 1 {
		t.Fatalf("cold cache fabricated change = %#v, %v", coldOut, err)
	}
}

type blockingRoster struct {
	started chan int64
	release chan struct{}

	mu          sync.Mutex
	groupCalls  int
	memberCalls int
}

func (r *blockingRoster) FetchGroupList(ctx context.Context) error {
	r.mu.Lock()
	r.groupCalls++
	r.mu.Unlock()
	return nil
}

func (r *blockingRoster) FetchGroupMemberList(ctx context.Context, groupId int64) error {
	r.mu.Lock()
	r.memberCalls++
	r.mu.Unlock()
	r.started <- groupId
	<-r.release
	return nil
}

func TestRefreshCoalescingAndDispatcherRosterHooks(t *testing.T) {
	roster := &blockingRoster{started: make(chan int64, 2), release: make(chan struct{})}
	deps := fixtureDeps()
	deps.Identity.(*fixtureIdentity).groups[42] = GroupInfo{GroupId: 42, GroupName: "group"}
	coalescer := NewRefreshCoalescer(roster, deps.Groups, func(err error) { t.Error(err) })
	if !coalescer.Trigger(context.Background(), 42, false) {
		t.Fatal("first refresh was not started")
	}
	if coalescer.Trigger(context.Background(), 42, false) {
		t.Fatal("active group refresh was duplicated")
	}
	if groupId := <-roster.started; groupId != 42 {
		t.Fatalf("refresh group = %d", groupId)
	}
	close(roster.release)
	coalescer.Wait()
	roster.mu.Lock()
	if roster.memberCalls != 1 || roster.groupCalls != 0 {
		t.Fatalf("calls = groups:%d members:%d", roster.groupCalls, roster.memberCalls)
	}
	roster.mu.Unlock()

	selfRoster := &blockingRoster{started: make(chan int64, 1), release: make(chan struct{})}
	close(selfRoster.release)
	dispatcher := NewDispatcher(deps)
	dispatcher.Refresher = selfRoster
	join := &GroupMemberJoin{Common: common("group_member_join", fixtureTime, fixtureSelf), GroupId: 42, UserUin: fixtureSelf}
	if _, err := dispatcher.Dispatch(context.Background(), []Event{join}); err != nil {
		t.Fatal(err)
	}
	dispatcher.WaitRefresh()
	selfRoster.mu.Lock()
	defer selfRoster.mu.Unlock()
	if selfRoster.groupCalls != 1 || selfRoster.memberCalls != 1 {
		t.Fatalf("self join calls = groups:%d members:%d", selfRoster.groupCalls, selfRoster.memberCalls)
	}
}
