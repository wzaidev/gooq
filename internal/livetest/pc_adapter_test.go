package livetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wzaidev/gooq/client"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/message"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/web"
)

type fakePCBackend struct {
	flow *event.Flow

	onlineErr    error
	onlineCalls  int
	loggedIn     bool
	uin          int64
	uid          string
	accountInfo  systemservice.BotUserInfo
	accountErr   error
	accountCalls int
	friends      []friendservice.BotFriendData
	friendsErr   error
	friendCalls  int
	groups       []groupservice.GroupData
	groupsErr    error
	groupCalls   int

	friendMessageResult message.BotOutgoingMessageResult
	friendMessageErr    error
	friendMessageCalls  int
	friendMessageUIN    int64
	friendSegments      []message.OutgoingSegment
	friendDisposition   system.RequestDisposition
	groupMessageResult  message.BotOutgoingMessageResult
	groupMessageErr     error
	groupMessageCalls   int
	groupMessageUIN     int64
	groupSegments       []message.OutgoingSegment
	groupDisposition    system.RequestDisposition
	extraInfoCalls      int
}

func newFakePCBackend(plan Plan) *fakePCBackend {
	friendSequence, groupSequence := int64(88), int64(89)
	friendRandom, groupRandom := int32(98), int32(97)
	return &fakePCBackend{
		flow: event.NewFlow(), loggedIn: false, uin: plan.ExpectedUIN, uid: "test-uid",
		accountInfo: systemservice.BotUserInfo{Uin: plan.ExpectedUIN},
		friends:     []friendservice.BotFriendData{{UIN: plan.Targets.Private.UIN, UID: "friend-uid"}},
		groups:      []groupservice.GroupData{{Uin: plan.Targets.Group.UIN}},
		friendMessageResult: message.BotOutgoingMessageResult{
			Sequence: 88, SendTime: 456, ClientSequence: &friendSequence, Random: &friendRandom,
		},
		groupMessageResult: message.BotOutgoingMessageResult{
			Sequence: 89, SendTime: 457, ClientSequence: &groupSequence, Random: &groupRandom,
		},
		friendDisposition: livetestDecodedDisposition(2001, 9101, 1),
		groupDisposition:  livetestDecodedDisposition(2002, 9102, 1),
	}
}

func (b *fakePCBackend) Online(context.Context) error {
	b.onlineCalls++
	if b.onlineErr == nil {
		b.loggedIn = true
	}
	return b.onlineErr
}
func (b *fakePCBackend) IsLoggedIn() bool     { return b.loggedIn }
func (b *fakePCBackend) UIN() (int64, error)  { return b.uin, nil }
func (b *fakePCBackend) UID() (string, error) { return b.uid, nil }
func (b *fakePCBackend) FetchUserInfoByUin(context.Context, int64) (systemservice.BotUserInfo, error) {
	b.accountCalls++
	return b.accountInfo, b.accountErr
}
func (b *fakePCBackend) FetchFriends(context.Context) ([]friendservice.BotFriendData, error) {
	b.friendCalls++
	return b.friends, b.friendsErr
}
func (b *fakePCBackend) FetchGroups(context.Context) ([]groupservice.GroupData, error) {
	b.groupCalls++
	return b.groups, b.groupsErr
}
func (b *fakePCBackend) SendFriendMessage(_ context.Context, uin int64, segments []message.OutgoingSegment, options client.MessageSendOptions) (message.BotOutgoingMessageResult, error) {
	b.friendMessageCalls++
	b.friendMessageUIN = uin
	b.friendSegments = segments
	if options.Disposition != nil {
		*options.Disposition = b.friendDisposition
	}
	return b.friendMessageResult, b.friendMessageErr
}
func (b *fakePCBackend) SendGroupMessage(_ context.Context, uin int64, segments []message.OutgoingSegment, options client.MessageSendOptions) (message.BotOutgoingMessageResult, error) {
	b.groupMessageCalls++
	b.groupMessageUIN = uin
	b.groupSegments = segments
	if options.Disposition != nil {
		*options.Disposition = b.groupDisposition
	}
	return b.groupMessageResult, b.groupMessageErr
}
func (b *fakePCBackend) FetchGroupExtraInfo(context.Context, int64) (groupservice.FetchGroupExtraInfoResult, error) {
	b.extraInfoCalls++
	return groupservice.FetchGroupExtraInfoResult{LatestMessageSeq: 9}, nil
}
func (b *fakePCBackend) SubscribeEvents() *event.Subscription { return b.flow.Subscribe() }

type fakeQZoneReader struct {
	calls  int
	self   string
	target string
	result web.JSONObject
	err    error
}

func (r *fakeQZoneReader) GetQzoneHomeFeeds(_ context.Context, self, target string, _ *string) (web.JSONObject, error) {
	r.calls++
	r.self = self
	r.target = target
	return r.result, r.err
}

type lifecycleCallLog struct {
	preOffline int
	unregister int
	close      int
	preErr     error
	unregErr   error
	closeErr   error
}

func (l *lifecycleCallLog) hooks() pcLifecycleHooks {
	return pcLifecycleHooks{
		preOffline:     func(context.Context) error { l.preOffline++; return l.preErr },
		unregister:     func(context.Context) error { l.unregister++; return l.unregErr },
		close:          func(context.Context) error { l.close++; return l.closeErr },
		transportState: func() system.TransportState { return system.TransportConnected },
	}
}

func TestPCAdapterActualMethodCallsAndCleanUnregister(t *testing.T) {
	plan := validPlan(t)
	backend := newFakePCBackend(plan)
	qzone := &fakeQZoneReader{result: web.JSONObject{"feeds": []any{
		map[string]any{"html": "message body and https://url.invalid must be discarded"},
	}}}
	lifecycle := &lifecycleCallLog{}
	adapter := newPCAdapter(backend, lifecycle.hooks(), qzone, plan, liveTestEnv(true, true), nil)
	subscription, err := adapter.SubscribeEvents()
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.Login(context.Background()); err != nil {
		t.Fatal(err)
	}
	account, err := adapter.ReadAccount(context.Background())
	if err != nil || account.UIN != plan.ExpectedUIN {
		t.Fatalf("account read failed: %+v %v", account, err)
	}
	friends, err := adapter.ReadFriends(context.Background())
	if err != nil || !friends.ContainsTarget || friends.Count != 1 {
		t.Fatalf("friend read failed: %+v %v", friends, err)
	}
	groups, err := adapter.ReadGroups(context.Background())
	if err != nil || !groups.ContainsTarget || groups.Count != 1 {
		t.Fatalf("group read failed: %+v %v", groups, err)
	}
	privateResult, err := adapter.SendPrivateText(context.Background(), plan.Targets.Private)
	if err != nil || privateResult.Sequence != 88 || backend.friendMessageCalls != 1 ||
		privateResult.ClientSequence == nil || *privateResult.ClientSequence != 88 ||
		privateResult.Random == nil || *privateResult.Random != 98 {
		t.Fatalf("private adapter call failed: %+v %v", privateResult, err)
	}
	groupResult, err := adapter.OperateGroup(context.Background(), *plan.Targets.Group)
	if err != nil || groupResult.Sequence != 89 || backend.groupMessageCalls != 1 ||
		groupResult.ClientSequence == nil || *groupResult.ClientSequence != 89 ||
		groupResult.Random == nil || *groupResult.Random != 97 {
		t.Fatalf("group adapter call failed: %+v %v", groupResult, err)
	}
	if backend.friendMessageUIN != plan.Targets.Private.UIN || backend.groupMessageUIN != plan.Targets.Group.UIN ||
		len(backend.friendSegments) != 1 || len(backend.groupSegments) != 1 {
		t.Fatal("adapter did not call concrete send methods with one segment")
	}
	if text, ok := backend.friendSegments[0].(message.OutgoingText); !ok || text.Text != plan.Targets.Private.Text {
		t.Fatal("adapter changed the approved private payload")
	}
	if text, ok := backend.groupSegments[0].(message.OutgoingText); !ok || text.Text != plan.Targets.Group.Text {
		t.Fatal("adapter changed the approved group payload")
	}
	count, err := adapter.ReadQZone(context.Background(), *plan.Targets.QZone)
	if err != nil || count != 1 || qzone.calls != 1 || qzone.self != "10001" || qzone.target != "10004" {
		t.Fatalf("QZone adapter call failed: count=%d err=%v reader=%+v", count, err, qzone)
	}

	backend.flow.Publish(event.QRCodeGeneratedEvent{URL: "https://secret.invalid", PNG: []byte("not retained")})
	backend.flow.Publish(event.MessageReceiveEvent{Message: &message.BotIncomingMessage{
		Scene: message.MessageSceneFriend, PeerUIN: plan.Targets.Private.UIN, SenderUIN: plan.Targets.Private.UIN,
		Sequence: 90, Segments: []message.IncomingSegment{message.IncomingText{Text: "do not retain"}},
	}})
	var observed []ObservedEvent
	deadline := time.After(time.Second)
	for len(observed) < 2 {
		select {
		case value := <-subscription.Events():
			observed = append(observed, value)
		case <-deadline:
			t.Fatal("timed out waiting for sanitized events")
		}
	}
	if observed[0].Kind != EventOther || observed[1].Kind != EventPrivateMessage || observed[1].Sequence != 90 {
		t.Fatalf("unexpected sanitized events: %+v", observed)
	}

	result := adapter.Shutdown(context.Background())
	if result.PreOfflineErr != nil || result.UnregisterErr != nil || result.CloseErr != nil || !result.UnregisterAttempted {
		t.Fatalf("clean shutdown failed: %+v", result)
	}
	if lifecycle.preOffline != 1 || lifecycle.unregister != 1 || lifecycle.close != 1 {
		t.Fatalf("wrong lifecycle calls: %+v", lifecycle)
	}
	second := adapter.Shutdown(context.Background())
	if lifecycle.preOffline != 1 || lifecycle.unregister != 1 || lifecycle.close != 1 || second != result {
		t.Fatal("shutdown replayed lifecycle operations")
	}
}

func TestPCAdapterTargetAllowlistRunsBeforeBackend(t *testing.T) {
	plan := validPlan(t)
	backend := newFakePCBackend(plan)
	adapter := newPCAdapter(backend, (&lifecycleCallLog{}).hooks(), &fakeQZoneReader{}, plan, liveTestEnv(true, true), nil)
	if err := adapter.Login(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer adapter.Shutdown(context.Background())
	wrong := plan.Targets.Private
	wrong.UIN++
	if _, err := adapter.SendPrivateText(context.Background(), wrong); !errors.Is(err, ErrTargetNotAllowed) {
		t.Fatalf("wrong UIN was not rejected: %v", err)
	}
	wrong = plan.Targets.Private
	wrong.Text = "unapproved body"
	if _, err := adapter.SendPrivateText(context.Background(), wrong); !errors.Is(err, ErrTargetNotAllowed) {
		t.Fatalf("wrong body was not rejected: %v", err)
	}
	wrongGroup := *plan.Targets.Group
	wrongGroup.UIN++
	if _, err := adapter.OperateGroup(context.Background(), wrongGroup); !errors.Is(err, ErrTargetNotAllowed) {
		t.Fatalf("wrong group was not rejected: %v", err)
	}
	wrongQZone := *plan.Targets.QZone
	wrongQZone.UIN++
	if _, err := adapter.ReadQZone(context.Background(), wrongQZone); !errors.Is(err, ErrTargetNotAllowed) {
		t.Fatalf("wrong QZone target was not rejected: %v", err)
	}
	if backend.friendMessageCalls != 0 || backend.groupMessageCalls != 0 {
		t.Fatal("allowlist rejection reached message backend")
	}
	if _, err := adapter.SendPrivateText(context.Background(), plan.Targets.Private); err != nil || backend.friendMessageCalls != 1 {
		t.Fatalf("approved target did not reach backend exactly once: calls=%d err=%v", backend.friendMessageCalls, err)
	}
}

func TestPCAdapterNoReplayAfterUnknownOrReconnect(t *testing.T) {
	t.Run("unknown outcome", func(t *testing.T) {
		plan := validPlan(t)
		backend := newFakePCBackend(plan)
		backend.friendMessageErr = context.DeadlineExceeded
		backend.friendDisposition = system.RequestDisposition{
			RequestID: 2003, Sequence: 9103, Generation: 1, Write: system.RequestWriteComplete,
			Response: system.RequestResponseNone, Outcome: system.RequestOutcomeUnknown,
			Reason: system.RequestReasonTimeout,
		}
		adapter := newPCAdapter(backend, (&lifecycleCallLog{}).hooks(), &fakeQZoneReader{}, plan, liveTestEnv(true, true), nil)
		if err := adapter.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		defer adapter.Shutdown(context.Background())
		if _, err := adapter.SendPrivateText(context.Background(), plan.Targets.Private); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("first attempt did not return backend error: %v", err)
		}
		if _, err := adapter.SendPrivateText(context.Background(), plan.Targets.Private); !errors.Is(err, ErrNoReplay) {
			t.Fatalf("second attempt was not blocked as replay: %v", err)
		}
		if _, err := adapter.OperateGroup(context.Background(), *plan.Targets.Group); !errors.Is(err, ErrMutationBarrier) {
			t.Fatalf("group mutation crossed unknown-outcome barrier: %v", err)
		}
		if backend.friendMessageCalls != 1 || backend.groupMessageCalls != 0 {
			t.Fatalf("backend replay occurred: private=%d group=%d", backend.friendMessageCalls, backend.groupMessageCalls)
		}
	})
	t.Run("reconnect signal", func(t *testing.T) {
		plan := validPlan(t)
		backend := newFakePCBackend(plan)
		state := &adapterState{}
		adapter := newPCAdapter(backend, (&lifecycleCallLog{}).hooks(), &fakeQZoneReader{}, plan, liveTestEnv(true, true), state)
		if err := adapter.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		defer adapter.Shutdown(context.Background())
		state.transportError()
		if _, err := adapter.SendPrivateText(context.Background(), plan.Targets.Private); !errors.Is(err, ErrMutationBarrier) {
			t.Fatalf("reconnect did not block mutation: %v", err)
		}
		if backend.friendMessageCalls != 0 {
			t.Fatal("message was sent after reconnect signal")
		}
	})
}

func TestPCAdapterGroupFetchDoesNotConsumeMessageAttempt(t *testing.T) {
	plan := validPlan(t)
	plan.Targets.Group.Operation = GroupOperationFetchInfo
	plan.Targets.Group.Text = ""
	backend := newFakePCBackend(plan)
	adapter := newPCAdapter(backend, (&lifecycleCallLog{}).hooks(), &fakeQZoneReader{}, plan, liveTestEnv(false, false), nil)
	if err := adapter.Login(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer adapter.Shutdown(context.Background())
	if _, err := adapter.OperateGroup(context.Background(), *plan.Targets.Group); err != nil {
		t.Fatal(err)
	}
	if backend.extraInfoCalls != 1 || backend.groupMessageCalls != 0 {
		t.Fatalf("fetch_info was not a read-only operation: extra=%d send=%d", backend.extraInfoCalls, backend.groupMessageCalls)
	}
}

func TestPCAdapterLoginIsSingleAttempt(t *testing.T) {
	plan := validPlan(t)
	backend := newFakePCBackend(plan)
	backend.onlineErr = context.DeadlineExceeded
	lifecycle := &lifecycleCallLog{}
	adapter := newPCAdapter(backend, lifecycle.hooks(), &fakeQZoneReader{}, plan, liveTestEnv(false, false), nil)
	if err := adapter.Login(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first login did not return backend error: %v", err)
	}
	if err := adapter.Login(context.Background()); !errors.Is(err, ErrNoReplay) {
		t.Fatalf("second login was not blocked: %v", err)
	}
	if backend.onlineCalls != 1 {
		t.Fatalf("login was replayed %d times", backend.onlineCalls)
	}
	result := adapter.Shutdown(context.Background())
	if result.UnregisterAttempted || lifecycle.unregister != 0 || lifecycle.close != 1 {
		t.Fatalf("unconfirmed login was unregistered or not closed: %+v %+v", result, lifecycle)
	}
}

func TestPCAdapterPreOfflineFailureSkipsUnregisterButCloses(t *testing.T) {
	plan := validPlan(t)
	backend := newFakePCBackend(plan)
	lifecycle := &lifecycleCallLog{preErr: errors.New("raw pre-offline detail is not reportable")}
	adapter := newPCAdapter(backend, lifecycle.hooks(), &fakeQZoneReader{}, plan, liveTestEnv(false, false), nil)
	if err := adapter.Login(context.Background()); err != nil {
		t.Fatal(err)
	}
	result := adapter.Shutdown(context.Background())
	if result.PreOfflineErr == nil || result.UnregisterAttempted || lifecycle.unregister != 0 || lifecycle.close != 1 {
		t.Fatalf("pre-offline failure lifecycle was incorrect: result=%+v calls=%+v", result, lifecycle)
	}
}
