package livetest

import (
	"context"
	"errors"
	"strconv"
	"sync"

	"github.com/wzaidev/gooq/client"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/message"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/web"
)

var (
	errIdentityMismatch             = errors.New("livetest: account identity mismatch")
	_                   Client      = (*PCAdapter)(nil)
	_                   pcBackend   = (*client.PCClient)(nil)
	_                   qzoneReader = (*web.Client)(nil)
)

type pcBackend interface {
	Online(context.Context) error
	IsLoggedIn() bool
	UIN() (int64, error)
	UID() (string, error)
	FetchUserInfoByUin(context.Context, int64) (systemservice.BotUserInfo, error)
	FetchFriends(context.Context) ([]friendservice.BotFriendData, error)
	FetchGroups(context.Context) ([]groupservice.GroupData, error)
	SendFriendMessage(context.Context, int64, []message.OutgoingSegment, client.MessageSendOptions) (message.BotOutgoingMessageResult, error)
	SendGroupMessage(context.Context, int64, []message.OutgoingSegment, client.MessageSendOptions) (message.BotOutgoingMessageResult, error)
	FetchGroupExtraInfo(context.Context, int64) (groupservice.FetchGroupExtraInfoResult, error)
	SubscribeEvents() *event.Subscription
}

type qzoneReader interface {
	GetQzoneHomeFeeds(context.Context, string, string, *string) (web.JSONObject, error)
}

type pcLifecycleHooks struct {
	preOffline           func(context.Context) error
	unregister           func(context.Context) error
	close                func(context.Context) error
	transportState       func() system.TransportState
	connectionGeneration func() uint64
	dispositions         func() []system.RequestDisposition
}

type adapterState struct {
	mu               sync.Mutex
	loginComplete    bool
	closed           bool
	mutationBarrier  bool
	streamFailed     bool
	nextErrorSubID   uint64
	errorSubscribers map[uint64]chan ObservedEvent
}

func (s *adapterState) transportError() {
	s.mu.Lock()
	if s.loginComplete && !s.closed {
		s.mutationBarrier = true
	}
	s.mu.Unlock()
}

func (s *adapterState) streamError() {
	s.mu.Lock()
	s.streamFailed = true
	for _, subscriber := range s.errorSubscribers {
		select {
		case subscriber <- ObservedEvent{Kind: EventStreamError}:
		default:
		}
	}
	s.mu.Unlock()
}

func (s *adapterState) registerErrorSubscriber(events chan ObservedEvent) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.errorSubscribers == nil {
		s.errorSubscribers = make(map[uint64]chan ObservedEvent)
	}
	s.nextErrorSubID++
	id := s.nextErrorSubID
	s.errorSubscribers[id] = events
	if s.streamFailed {
		select {
		case events <- ObservedEvent{Kind: EventStreamError}:
		default:
		}
	}
	return id
}

func (s *adapterState) unregisterErrorSubscriber(id uint64) {
	s.mu.Lock()
	delete(s.errorSubscribers, id)
	s.mu.Unlock()
}

func (s *adapterState) barrier() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed || !s.loginComplete || s.mutationBarrier
}

func (s *adapterState) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

func (s *adapterState) loggedIn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loginComplete && !s.closed
}

func (s *adapterState) needsUnregister() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loginComplete
}

// PCAdapter is the real target-allowlisted, no-replay PC acceptance client.
type PCAdapter struct {
	backend pcBackend
	hooks   pcLifecycleHooks
	qzone   qzoneReader
	plan    Plan
	getenv  func(string) string
	state   *adapterState

	mutationMu       sync.Mutex
	loginAttempted   bool
	privateAttempted bool
	groupAttempted   bool
	correlations     mutationCorrelationTracker
	shutdownDone     bool
	shutdownResult   ShutdownResult

	monitorMu   sync.Mutex
	monitor     *event.Subscription
	monitorDone chan struct{}

	subscriptionsMu sync.Mutex
	subscriptions   map[*pcEventSubscription]struct{}
}

func newPCAdapter(
	backend pcBackend,
	hooks pcLifecycleHooks,
	qzone qzoneReader,
	plan Plan,
	getenv func(string) string,
	state *adapterState,
) *PCAdapter {
	if state == nil {
		state = &adapterState{}
	}
	return &PCAdapter{
		backend: backend, hooks: hooks, qzone: qzone, plan: plan, getenv: getenv, state: state,
		subscriptions: make(map[*pcEventSubscription]struct{}),
	}
}

func (a *PCAdapter) Login(ctx context.Context) error {
	if !NetworkEnabled(a.getenv) {
		return ErrNetworkDisabled
	}
	if a.backend == nil {
		return &IntegrationError{Code: "PC_BACKEND_REQUIRED", Operation: "resumed-session login", Dependency: "P0 PCClient backend"}
	}
	if err := a.startLifecycleMonitor(); err != nil {
		return err
	}
	a.mutationMu.Lock()
	defer a.mutationMu.Unlock()
	if a.loginAttempted || a.state.loggedIn() {
		return ErrNoReplay
	}
	a.loginAttempted = true
	if err := a.backend.Online(ctx); err != nil {
		a.state.mu.Lock()
		a.state.mutationBarrier = true
		a.state.mu.Unlock()
		return err
	}
	loggedIn := a.backend.IsLoggedIn()
	a.state.mu.Lock()
	a.state.loginComplete = loggedIn
	if !loggedIn {
		a.state.mutationBarrier = true
	}
	a.state.mu.Unlock()
	if !loggedIn {
		return &IntegrationError{Code: "ONLINE_WITHOUT_LOGGED_IN_STATE", Operation: "resumed-session login", Dependency: "P0 PCClient online completion contract"}
	}
	uin, err := a.backend.UIN()
	if err != nil || uin != a.plan.ExpectedUIN {
		a.state.mu.Lock()
		a.state.mutationBarrier = true
		a.state.mu.Unlock()
		return errIdentityMismatch
	}
	if a.hooks.transportState == nil {
		return &IntegrationError{Code: "TRANSPORT_STATE_REQUIRED", Operation: "post-login lifecycle validation", Dependency: "P0 transport state accessor"}
	}
	if state := a.hooks.transportState(); state != system.TransportConnected {
		a.state.mu.Lock()
		a.state.mutationBarrier = true
		a.state.mu.Unlock()
		return &IntegrationError{Code: "ONLINE_WITHOUT_CONNECTED_TRANSPORT", Operation: "post-login lifecycle validation", Dependency: "P0 connected transport generation"}
	}
	return nil
}

func (a *PCAdapter) requireOnlineRead() error {
	if !NetworkEnabled(a.getenv) {
		return ErrNetworkDisabled
	}
	if !a.state.loggedIn() {
		return errors.New("livetest: login is not confirmed")
	}
	return nil
}

func (a *PCAdapter) ReadAccount(ctx context.Context) (AccountSummary, error) {
	if err := a.requireOnlineRead(); err != nil {
		return AccountSummary{}, err
	}
	uin, err := a.backend.UIN()
	if err != nil {
		return AccountSummary{}, err
	}
	uid, err := a.backend.UID()
	if err != nil || uid == "" || uin != a.plan.ExpectedUIN {
		return AccountSummary{}, errIdentityMismatch
	}
	info, err := a.backend.FetchUserInfoByUin(ctx, uin)
	if err != nil {
		return AccountSummary{}, err
	}
	if info.Uin != a.plan.ExpectedUIN {
		return AccountSummary{}, errIdentityMismatch
	}
	return AccountSummary{UIN: uin}, nil
}

func (a *PCAdapter) ReadFriends(ctx context.Context) (ListSummary, error) {
	if err := a.requireOnlineRead(); err != nil {
		return ListSummary{}, err
	}
	friends, err := a.backend.FetchFriends(ctx)
	if err != nil {
		return ListSummary{}, err
	}
	summary := ListSummary{Count: len(friends)}
	for _, friend := range friends {
		if friend.UIN == a.plan.Targets.Private.UIN {
			summary.ContainsTarget = true
			break
		}
	}
	return summary, nil
}

func (a *PCAdapter) ReadGroups(ctx context.Context) (ListSummary, error) {
	if err := a.requireOnlineRead(); err != nil {
		return ListSummary{}, err
	}
	groups, err := a.backend.FetchGroups(ctx)
	if err != nil {
		return ListSummary{}, err
	}
	summary := ListSummary{Count: len(groups)}
	if a.plan.Targets.Group != nil {
		for _, group := range groups {
			if group.Uin == a.plan.Targets.Group.UIN {
				summary.ContainsTarget = true
				break
			}
		}
	}
	return summary, nil
}

func (a *PCAdapter) SendPrivateText(ctx context.Context, target PrivateTarget) (ProtocolResult, error) {
	if target.UIN != a.plan.Targets.Private.UIN || target.Text != a.plan.Targets.Private.Text {
		return ProtocolResult{}, ErrTargetNotAllowed
	}
	if !PrivateSendEnabled(a.getenv) {
		return ProtocolResult{}, ErrMutationDisabled
	}
	a.mutationMu.Lock()
	defer a.mutationMu.Unlock()
	if a.privateAttempted {
		return ProtocolResult{}, ErrNoReplay
	}
	if a.state.barrier() {
		return ProtocolResult{}, ErrMutationBarrier
	}
	if a.hooks.transportState == nil || a.hooks.transportState() != system.TransportConnected {
		return ProtocolResult{}, ErrMutationBarrier
	}
	// Mark before any UID resolution, message construction or network call. Even
	// a local error consumes the one approved attempt; this is deliberately
	// conservative and makes replay impossible at this boundary.
	a.privateAttempted = true
	disposition := system.RequestDisposition{}
	result, callErr := a.backend.SendFriendMessage(ctx, target.UIN, []message.OutgoingSegment{
		message.OutgoingText{Text: target.Text},
	}, client.MessageSendOptions{Disposition: &disposition})
	protocolResult, barrier, err := completeMutation(&a.correlations, ProtocolResult{
		Sequence: result.Sequence, SendTime: result.SendTime,
		ClientSequence: result.ClientSequence, Random: result.Random,
	}, disposition, callErr)
	if barrier {
		a.state.mu.Lock()
		a.state.mutationBarrier = true
		a.state.mu.Unlock()
	}
	return protocolResult, err
}

func (a *PCAdapter) OperateGroup(ctx context.Context, target GroupTarget) (ProtocolResult, error) {
	if a.plan.Targets.Group == nil || target.UIN != a.plan.Targets.Group.UIN ||
		target.Operation != a.plan.Targets.Group.Operation || target.Text != a.plan.Targets.Group.Text {
		return ProtocolResult{}, ErrTargetNotAllowed
	}
	if target.Operation == GroupOperationFetchInfo {
		if err := a.requireOnlineRead(); err != nil {
			return ProtocolResult{}, err
		}
		_, err := a.backend.FetchGroupExtraInfo(ctx, target.UIN)
		return ProtocolResult{}, err
	}
	if target.Operation != GroupOperationSendText {
		return ProtocolResult{}, ErrTargetNotAllowed
	}
	if !GroupSendEnabled(a.getenv) {
		return ProtocolResult{}, ErrMutationDisabled
	}
	a.mutationMu.Lock()
	defer a.mutationMu.Unlock()
	if a.groupAttempted {
		return ProtocolResult{}, ErrNoReplay
	}
	if a.state.barrier() {
		return ProtocolResult{}, ErrMutationBarrier
	}
	if a.hooks.transportState == nil || a.hooks.transportState() != system.TransportConnected {
		return ProtocolResult{}, ErrMutationBarrier
	}
	a.groupAttempted = true
	disposition := system.RequestDisposition{}
	result, callErr := a.backend.SendGroupMessage(ctx, target.UIN, []message.OutgoingSegment{
		message.OutgoingText{Text: target.Text},
	}, client.MessageSendOptions{Disposition: &disposition})
	protocolResult, barrier, err := completeMutation(&a.correlations, ProtocolResult{
		Sequence: result.Sequence, SendTime: result.SendTime,
		ClientSequence: result.ClientSequence, Random: result.Random,
	}, disposition, callErr)
	if barrier {
		a.state.mu.Lock()
		a.state.mutationBarrier = true
		a.state.mu.Unlock()
	}
	return protocolResult, err
}

func (a *PCAdapter) ReadQZone(ctx context.Context, target QZoneTarget) (int, error) {
	if a.plan.Targets.QZone == nil || target.UIN != a.plan.Targets.QZone.UIN || target.Operation != a.plan.Targets.QZone.Operation {
		return 0, ErrTargetNotAllowed
	}
	if err := a.requireOnlineRead(); err != nil {
		return 0, err
	}
	if a.qzone == nil {
		return 0, &IntegrationError{Code: "QZONE_READER_REQUIRED", Operation: "read designated QZone homepage", Dependency: "P0 PCClient web reader"}
	}
	result, err := a.qzone.GetQzoneHomeFeeds(ctx,
		strconv.FormatInt(a.plan.ExpectedUIN, 10), strconv.FormatInt(target.UIN, 10), nil)
	if err != nil {
		return 0, err
	}
	feeds, ok := result["feeds"].([]any)
	if !ok {
		return 0, &IntegrationError{Code: "QZONE_COUNT_UNAVAILABLE", Operation: "count designated QZone homepage feeds", Dependency: "P0 QZone feed-page count contract"}
	}
	return len(feeds), nil
}

func (a *PCAdapter) SubscribeEvents() (EventSubscription, error) {
	if err := a.startLifecycleMonitor(); err != nil {
		return nil, err
	}
	if a.backend == nil {
		return nil, &IntegrationError{Code: "PC_BACKEND_REQUIRED", Operation: "subscribe events", Dependency: "P0 PCClient backend"}
	}
	raw := a.backend.SubscribeEvents()
	if raw == nil || raw.Events() == nil {
		return nil, &IntegrationError{Code: "EVENT_SUBSCRIPTION_UNAVAILABLE", Operation: "subscribe inbound events", Dependency: "P0 PCClient EventFlow subscription"}
	}
	events := make(chan ObservedEvent, 100)
	subscription := &pcEventSubscription{raw: raw, events: events, owner: a}
	subscription.errorSubID = a.state.registerErrorSubscriber(events)
	subscription.done = make(chan struct{})
	a.subscriptionsMu.Lock()
	a.subscriptions[subscription] = struct{}{}
	a.subscriptionsMu.Unlock()
	go func() {
		defer close(subscription.done)
		defer close(events)
		for value := range raw.Events() {
			observed := sanitizeEvent(value)
			select {
			case events <- observed:
			default:
				// Preserve the latest lifecycle signal without ever retaining a
				// payload or blocking the protocol event goroutine.
				select {
				case <-events:
				default:
				}
				select {
				case events <- observed:
				default:
				}
			}
		}
	}()
	return subscription, nil
}

func sanitizeEvent(value event.Event) ObservedEvent {
	switch typed := value.(type) {
	case event.MessageReceiveEvent:
		if typed.Message == nil {
			return ObservedEvent{Kind: EventOther}
		}
		observed := ObservedEvent{
			Kind: EventOther, PeerUIN: typed.Message.PeerUIN, SenderUIN: typed.Message.SenderUIN,
			Sequence: typed.Message.Sequence,
		}
		switch typed.Message.Scene {
		case message.MessageSceneFriend:
			observed.Kind = EventPrivateMessage
		case message.MessageSceneGroup:
			observed.Kind = EventGroupMessage
		}
		return observed
	case event.BotOfflineEvent:
		return ObservedEvent{Kind: EventOffline}
	default:
		return ObservedEvent{Kind: EventOther}
	}
}

func (a *PCAdapter) startLifecycleMonitor() error {
	a.monitorMu.Lock()
	defer a.monitorMu.Unlock()
	if a.monitor != nil {
		return nil
	}
	if a.backend == nil {
		return &IntegrationError{Code: "PC_BACKEND_REQUIRED", Operation: "monitor lifecycle", Dependency: "P0 PCClient backend"}
	}
	raw := a.backend.SubscribeEvents()
	if raw == nil || raw.Events() == nil {
		return &IntegrationError{Code: "LIFECYCLE_SUBSCRIPTION_UNAVAILABLE", Operation: "monitor reconnect/offline events", Dependency: "P0 PCClient EventFlow subscription"}
	}
	done := make(chan struct{})
	a.monitor = raw
	a.monitorDone = done
	go func() {
		defer close(done)
		for value := range raw.Events() {
			switch value.(type) {
			case event.BotOfflineEvent:
				a.state.transportError()
			}
		}
	}()
	return nil
}

func (a *PCAdapter) stopLifecycleMonitor() {
	a.monitorMu.Lock()
	raw := a.monitor
	done := a.monitorDone
	a.monitor = nil
	a.monitorDone = nil
	a.monitorMu.Unlock()
	if raw != nil {
		raw.Close()
	}
	if done != nil {
		<-done
	}
}

func (a *PCAdapter) removeSubscription(subscription *pcEventSubscription) {
	a.subscriptionsMu.Lock()
	delete(a.subscriptions, subscription)
	a.subscriptionsMu.Unlock()
	a.state.unregisterErrorSubscriber(subscription.errorSubID)
}

func (a *PCAdapter) closeSubscriptions() {
	a.subscriptionsMu.Lock()
	subscriptions := make([]*pcEventSubscription, 0, len(a.subscriptions))
	for subscription := range a.subscriptions {
		subscriptions = append(subscriptions, subscription)
	}
	a.subscriptionsMu.Unlock()
	for _, subscription := range subscriptions {
		subscription.Close()
	}
}

func (a *PCAdapter) Shutdown(ctx context.Context) ShutdownResult {
	a.mutationMu.Lock()
	defer a.mutationMu.Unlock()
	if a.shutdownDone {
		return a.shutdownResult
	}
	a.shutdownDone = true
	a.state.close()
	a.closeSubscriptions()
	a.stopLifecycleMonitor()

	result := ShutdownResult{}
	if a.state.needsUnregister() {
		switch {
		case !NetworkEnabled(a.getenv):
			result.UnregisterErr = ErrNetworkDisabled
		case a.hooks.preOffline == nil:
			result.PreOfflineErr = &IntegrationError{Code: "PREOFFLINE_HOOK_REQUIRED", Operation: "clean unregister", Dependency: "P0 PCClient PreOffline lifecycle hook"}
		default:
			result.PreOfflineErr = a.hooks.preOffline(ctx)
			if result.PreOfflineErr == nil {
				if a.hooks.unregister == nil {
					result.UnregisterErr = &IntegrationError{Code: "UNREGISTER_HOOK_REQUIRED", Operation: "clean unregister", Dependency: "P0 BotOffline service adapter"}
				} else {
					result.UnregisterAttempted = true
					result.UnregisterErr = a.hooks.unregister(ctx)
				}
			}
		}
	}
	if a.hooks.close == nil {
		result.CloseErr = &IntegrationError{Code: "CLOSE_HOOK_REQUIRED", Operation: "close live client", Dependency: "P0 PCClient Close lifecycle hook"}
	} else {
		result.CloseErr = a.hooks.close(ctx)
	}
	a.shutdownResult = result
	return result
}

type pcEventSubscription struct {
	raw        *event.Subscription
	events     chan ObservedEvent
	done       chan struct{}
	owner      *PCAdapter
	errorSubID uint64
	closeOnce  sync.Once
}

func (s *pcEventSubscription) Events() <-chan ObservedEvent { return s.events }

func (s *pcEventSubscription) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		if s.raw != nil {
			s.raw.Close()
		}
		if s.done != nil {
			<-s.done
		}
		if s.owner != nil {
			s.owner.removeSubscription(s)
		}
	})
}
