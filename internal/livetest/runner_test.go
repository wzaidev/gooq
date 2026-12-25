package livetest

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/protocol/system"
)

func validPlan(t *testing.T) Plan {
	t.Helper()
	group := &GroupTarget{UIN: 10003, Operation: GroupOperationSendText, Text: "group-body-do-not-report"}
	return Plan{
		Version: 1, ExpectedUIN: 10001,
		Session: SessionPlan{Path: filepath.Join(t.TempDir(), "session.json")},
		AppInfo: common.AppInfoLinux46494,
		Signer:  SignerPlan{Kind: SignerLagrangeV2, URLEnv: "TEST_SIGN_URL", TokenEnv: "TEST_SIGN_TOKEN"},
		Targets: TargetsPlan{
			Private: PrivateTarget{UIN: 10002, Text: "private-body-do-not-report"},
			Group:   group,
			QZone:   &QZoneTarget{UIN: 10004, Operation: QZoneOperationHomeFeeds},
		},
		Timeouts: TimeoutPlan{LoginMS: 1000, OperationMS: 1000, EventWaitMS: 1, CleanupMS: 1000},
	}
}

func liveTestEnv(private, group bool) func(string) string {
	values := map[string]string{EnvLiveNetwork: liveNetworkFlag}
	if private {
		values[EnvPrivateSend] = privateSendFlag
	}
	if group {
		values[EnvGroupSend] = groupSendFlag
	}
	return func(name string) string { return values[name] }
}

type fakeFactory struct {
	client Client
	err    error
	calls  int
}

func (f *fakeFactory) New(context.Context, Plan) (Client, error) {
	f.calls++
	return f.client, f.err
}

type fakeClient struct {
	calls          []string
	events         chan ObservedEvent
	subscription   *fakeSubscription
	subscribeErr   error
	loginErr       error
	account        AccountSummary
	accountErr     error
	friends        ListSummary
	friendsErr     error
	groups         ListSummary
	groupsErr      error
	privateResult  ProtocolResult
	privateErr     error
	privateTarget  PrivateTarget
	privateCalls   int
	groupResult    ProtocolResult
	groupErr       error
	groupTarget    GroupTarget
	groupCalls     int
	qzoneCount     int
	qzoneErr       error
	qzoneTarget    QZoneTarget
	shutdownResult ShutdownResult
	shutdownCalls  int
	onSend         func()
}

func newFakeClient(plan Plan) *fakeClient {
	events := make(chan ObservedEvent)
	close(events)
	clientSequence := int64(77)
	random := int32(99)
	privateDisposition := livetestDecodedDisposition(1001, 9001, 1)
	groupDisposition := livetestDecodedDisposition(1002, 9002, 1)
	client := &fakeClient{
		events: events, account: AccountSummary{UIN: plan.ExpectedUIN},
		friends: ListSummary{Count: 1, ContainsTarget: true},
		groups:  ListSummary{Count: 1, ContainsTarget: true},
		privateResult: ProtocolResult{
			Sequence: 77, SendTime: 1234, ClientSequence: &clientSequence, Random: &random,
			TransportDisposition: &privateDisposition,
		},
		groupResult: ProtocolResult{TransportDisposition: &groupDisposition},
		qzoneCount:  2, shutdownResult: ShutdownResult{UnregisterAttempted: true},
	}
	client.subscription = &fakeSubscription{events: events}
	return client
}

func (c *fakeClient) Login(context.Context) error {
	c.calls = append(c.calls, "login")
	return c.loginErr
}

func (c *fakeClient) SubscribeEvents() (EventSubscription, error) {
	c.calls = append(c.calls, "subscribe")
	return c.subscription, c.subscribeErr
}

func (c *fakeClient) ReadAccount(context.Context) (AccountSummary, error) {
	c.calls = append(c.calls, "account")
	return c.account, c.accountErr
}

func (c *fakeClient) ReadFriends(context.Context) (ListSummary, error) {
	c.calls = append(c.calls, "friends")
	return c.friends, c.friendsErr
}

func (c *fakeClient) ReadGroups(context.Context) (ListSummary, error) {
	c.calls = append(c.calls, "groups")
	return c.groups, c.groupsErr
}

func (c *fakeClient) SendPrivateText(_ context.Context, target PrivateTarget) (ProtocolResult, error) {
	c.calls = append(c.calls, "private")
	c.privateCalls++
	c.privateTarget = target
	if c.onSend != nil {
		c.onSend()
	}
	return c.privateResult, c.privateErr
}

func (c *fakeClient) OperateGroup(_ context.Context, target GroupTarget) (ProtocolResult, error) {
	c.calls = append(c.calls, "group_operation")
	c.groupCalls++
	c.groupTarget = target
	return c.groupResult, c.groupErr
}

func (c *fakeClient) ReadQZone(_ context.Context, target QZoneTarget) (int, error) {
	c.calls = append(c.calls, "qzone")
	c.qzoneTarget = target
	return c.qzoneCount, c.qzoneErr
}

func (c *fakeClient) Shutdown(context.Context) ShutdownResult {
	c.calls = append(c.calls, "shutdown")
	c.shutdownCalls++
	return c.shutdownResult
}

type fakeSubscription struct {
	events chan ObservedEvent
	closed bool
}

func (s *fakeSubscription) Events() <-chan ObservedEvent { return s.events }
func (s *fakeSubscription) Close()                       { s.closed = true }

type fakeRecipientObserver struct {
	observed bool
	err      error
	query    RecipientQuery
	calls    int
}

func (o *fakeRecipientObserver) ObserveRecipient(_ context.Context, query RecipientQuery) (bool, error) {
	o.calls++
	o.query = query
	return o.observed, o.err
}

func TestRunnerDisabledNeverCallsFactory(t *testing.T) {
	plan := validPlan(t)
	factory := &fakeFactory{client: newFakeClient(plan)}
	runner := Runner{Factory: factory, LookupEnv: func(string) string { return "1" }}
	report, err := runner.Run(context.Background(), plan)
	if !errors.Is(err, ErrNetworkDisabled) || factory.calls != 0 {
		t.Fatalf("disabled run called factory or returned wrong error: calls=%d err=%v", factory.calls, err)
	}
	if report.NetworkEnabled || report.RecipientConfirmation.Status != StatusNotTested {
		t.Fatalf("unexpected disabled report: %+v", report)
	}
}

func TestRunnerActualMethodCallsAndOutcomeSeparation(t *testing.T) {
	plan := validPlan(t)
	client := newFakeClient(plan)
	factory := &fakeFactory{client: client}
	observer := &fakeRecipientObserver{observed: true}
	runner := Runner{Factory: factory, RecipientObserver: observer, LookupEnv: liveTestEnv(true, true)}
	report, err := runner.Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	wantCalls := []string{"subscribe", "login", "account", "friends", "groups", "qzone", "private", "group_operation", "shutdown"}
	if !reflect.DeepEqual(client.calls, wantCalls) {
		t.Fatalf("calls = %#v, want %#v", client.calls, wantCalls)
	}
	if client.privateTarget != plan.Targets.Private || client.groupTarget != *plan.Targets.Group || client.qzoneTarget != *plan.Targets.QZone {
		t.Fatal("runner did not pass exact designated targets")
	}
	if report.Login.Status != StatusPassed || report.Protocol.PrivateText.Status != StatusPassed ||
		report.Protocol.Group.Status != StatusPassed || report.Unregister.Status != StatusPassed || report.Close.Status != StatusPassed {
		t.Fatalf("unexpected outcomes: %+v", report)
	}
	if report.RecipientConfirmation.Status != StatusPassed || report.RecipientConfirmation.Evidence != "recipient_observer" {
		t.Fatalf("recipient observation was not separately recorded: %+v", report.RecipientConfirmation)
	}
	if observer.query.SenderUIN != plan.ExpectedUIN || observer.query.RecipientUIN != plan.Targets.Private.UIN ||
		observer.query.Sequence != 77 || observer.query.SendTime != 1234 ||
		observer.query.ClientSequence == nil || *observer.query.ClientSequence != 77 ||
		observer.query.Random == nil || *observer.query.Random != 99 {
		t.Fatalf("recipient query lost protocol correlation: %+v", observer.query)
	}
	encoded, err := RedactedJSON(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{
		plan.Targets.Private.Text, plan.Targets.Group.Text, "10001", "10002", "10003", "10004", "TEST_SIGN_TOKEN",
	} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("redacted report contains %q:\n%s", forbidden, encoded)
		}
	}
}

func TestRunnerMissingProbeCorrelationCannotConfirmRecipient(t *testing.T) {
	plan := validPlan(t)
	client := newFakeClient(plan)
	client.privateResult.ClientSequence = nil
	observer := &fakeRecipientObserver{observed: true}
	runner := Runner{Factory: &fakeFactory{client: client}, RecipientObserver: observer, LookupEnv: liveTestEnv(true, false)}
	report, err := runner.Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if observer.calls != 0 || report.RecipientConfirmation.Status != StatusNotTested ||
		report.RecipientConfirmation.Code != "RECIPIENT_CORRELATION_UNAVAILABLE" {
		t.Fatalf("missing probe metadata reached observer or produced evidence: calls=%d outcome=%+v", observer.calls, report.RecipientConfirmation)
	}
}

func TestRunnerProtocolSuccessDoesNotConfirmRecipient(t *testing.T) {
	plan := validPlan(t)
	client := newFakeClient(plan)
	events := make(chan ObservedEvent, 2)
	client.events = events
	client.subscription = &fakeSubscription{events: events}
	client.onSend = func() {
		// A sender echo and even a successful protocol result are not recipient evidence.
		events <- ObservedEvent{Kind: EventPrivateMessage, PeerUIN: plan.Targets.Private.UIN, SenderUIN: plan.ExpectedUIN, Sequence: 77}
		events <- ObservedEvent{Kind: EventPrivateMessage, PeerUIN: plan.Targets.Private.UIN, SenderUIN: plan.Targets.Private.UIN, Sequence: 78}
		close(events)
	}
	runner := Runner{Factory: &fakeFactory{client: client}, LookupEnv: liveTestEnv(true, false)}
	report, err := runner.Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if report.Protocol.PrivateText.Status != StatusPassed || report.RecipientConfirmation.Status != StatusNotTested {
		t.Fatalf("send response was misclassified as delivery: %+v", report)
	}
	if report.InboundEvent.Status != StatusPassed || report.InboundEvent.Count != 1 {
		t.Fatalf("self echo should not count as designated inbound: %+v", report.InboundEvent)
	}
}

func TestRunnerUnknownPrivateOutcomeBlocksGroupWithoutReplay(t *testing.T) {
	plan := validPlan(t)
	client := newFakeClient(plan)
	client.privateErr = context.DeadlineExceeded
	unknown := system.RequestDisposition{
		RequestID: 1003, Sequence: 9003, Generation: 1, Write: system.RequestWriteComplete,
		Response: system.RequestResponseNone, Outcome: system.RequestOutcomeUnknown,
		Reason: system.RequestReasonTimeout,
	}
	client.privateResult.TransportDisposition = &unknown
	runner := Runner{Factory: &fakeFactory{client: client}, LookupEnv: liveTestEnv(true, true)}
	report, err := runner.Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if client.privateCalls != 1 || client.groupCalls != 0 {
		t.Fatalf("mutation replay occurred: private=%d group=%d", client.privateCalls, client.groupCalls)
	}
	if report.Protocol.PrivateText.Status != StatusUnknown || report.Protocol.Group.Status != StatusSkipped ||
		report.Protocol.Group.Code != "MUTATION_BARRIER" || report.RecipientConfirmation.Status != StatusNotTested {
		t.Fatalf("unknown outcome was not separated: %+v", report.Protocol)
	}
	if client.shutdownCalls != 1 || report.Unregister.Status != StatusPassed {
		t.Fatalf("cleanup was not independently recorded: %+v", report)
	}
}

func TestRunnerReconnectBlocksBeforePrivateSend(t *testing.T) {
	plan := validPlan(t)
	client := newFakeClient(plan)
	events := make(chan ObservedEvent, 1)
	events <- ObservedEvent{Kind: EventOffline}
	close(events)
	client.events = events
	client.subscription = &fakeSubscription{events: events}
	runner := Runner{Factory: &fakeFactory{client: client}, LookupEnv: liveTestEnv(true, true)}
	report, err := runner.Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if client.privateCalls != 0 || client.groupCalls != 0 || report.Protocol.PrivateText.Code != "RECONNECT_OR_OFFLINE" {
		t.Fatalf("offline event did not close mutation gate: %+v", report.Protocol)
	}
}

func TestRunnerTargetMustAppearInFriendList(t *testing.T) {
	plan := validPlan(t)
	client := newFakeClient(plan)
	client.friends.ContainsTarget = false
	runner := Runner{Factory: &fakeFactory{client: client}, LookupEnv: liveTestEnv(true, true)}
	report, err := runner.Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if client.privateCalls != 0 || report.Protocol.PrivateText.Code != "TARGET_NOT_LISTED" {
		t.Fatalf("unlisted target reached send: %+v", report.Protocol.PrivateText)
	}
}

func TestRedactedJSONDropsRawErrorsAndPayloads(t *testing.T) {
	plan := validPlan(t)
	secret := "https://user:ticket@signer.invalid/private-body-do-not-report?ticket=t&signature=s"
	factory := &fakeFactory{err: errors.New(secret)}
	runner := Runner{Factory: factory, LookupEnv: liveTestEnv(true, true)}
	report, err := runner.Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	report.StartedAt = secret
	report.Login.Code = secret
	report.Plan.ExpectedUIN = secret
	report.RecipientConfirmation = Outcome{Status: StatusPassed, Code: "UNVERIFIED"}
	encoded, err := RedactedJSON(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{secret, "private-body-do-not-report", "ticket=t", "signature=s", "https://"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("redacted JSON leaked %q: %s", forbidden, encoded)
		}
	}
	var decoded Report
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.RecipientConfirmation.Status != StatusNotTested {
		t.Fatal("unverified recipient PASSED survived redaction guard")
	}
}

func TestRunnerUsesIndependentCleanupAfterCancellation(t *testing.T) {
	plan := validPlan(t)
	client := newFakeClient(plan)
	runner := Runner{Factory: &fakeFactory{client: client}, LookupEnv: liveTestEnv(false, false)}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// The fake ignores cancellation and represents a completed protocol run;
	// cleanup must still be invoked exactly once with a non-cancelled context.
	report, err := runner.Run(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	if client.shutdownCalls != 1 || report.Close.Status != StatusPassed {
		t.Fatalf("cleanup did not run after parent cancellation: %+v", report)
	}
}
