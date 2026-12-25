package livetest

import (
	"context"
	"errors"
	"os"
	"time"
)

const (
	EnvLiveNetwork  = "ACIDIFY_LIVE_ACCEPTANCE"
	EnvPrivateSend  = "ACIDIFY_LIVE_PRIVATE_SEND"
	EnvGroupSend    = "ACIDIFY_LIVE_GROUP_SEND"
	liveNetworkFlag = "I_ACCEPT_LIVE_QQ_NETWORK"
	privateSendFlag = "I_AUTHORIZE_ONE_PRIVATE_TEXT"
	groupSendFlag   = "I_AUTHORIZE_ONE_GROUP_TEXT"
)

// Runner executes one login, the designated reads, at most one private text
// send and at most one optional group operation. It never calls a second arm or
// retries a mutation. Nil LookupEnv and Now use os.Getenv and time.Now.
type Runner struct {
	Factory           Factory
	RecipientObserver RecipientObserver
	LookupEnv         func(string) string
	Now               func() time.Time
}

func NetworkEnabled(getenv func(string) string) bool {
	return envValue(getenv, EnvLiveNetwork) == liveNetworkFlag
}

func PrivateSendEnabled(getenv func(string) string) bool {
	return NetworkEnabled(getenv) && envValue(getenv, EnvPrivateSend) == privateSendFlag
}

func GroupSendEnabled(getenv func(string) string) bool {
	return NetworkEnabled(getenv) && envValue(getenv, EnvGroupSend) == groupSendFlag
}

func envValue(getenv func(string) string, name string) string {
	if getenv == nil {
		getenv = os.Getenv
	}
	return getenv(name)
}

func (r Runner) Run(ctx context.Context, plan Plan) (report Report, resultErr error) {
	if r.Now == nil {
		r.Now = time.Now
	}
	report = NewReport(plan, r.Now())
	defer func() {
		report.CompletedAt = r.Now().UTC().Format(time.RFC3339Nano)
	}()
	if ctx == nil {
		return report, errors.New("livetest: nil run context")
	}
	if err := plan.Validate(); err != nil {
		return report, err
	}
	if !NetworkEnabled(r.LookupEnv) {
		report.Login = Outcome{Status: StatusSkipped, Code: "NETWORK_DISABLED"}
		report.Unregister = Outcome{Status: StatusNotTested, Code: "LOGIN_NOT_CONFIRMED"}
		report.Close = Outcome{Status: StatusSkipped, Code: "NO_CLIENT"}
		return report, ErrNetworkDisabled
	}
	report.NetworkEnabled = true
	var factory Factory
	if r.Factory == nil {
		pcFactory := NewPCFactory()
		pcFactory.LookupEnv = r.LookupEnv
		factory = pcFactory
	} else {
		factory = r.Factory
	}
	client, err := factory.New(ctx, plan)
	if err != nil {
		report.Login = outcomeFromError(err, false)
		var integration *IntegrationError
		if !errors.As(err, &integration) {
			report.Login.Code = "FACTORY_FAILED"
		}
		addIntegrationDependencies(&report, err)
		report.Unregister = Outcome{Status: StatusNotTested, Code: "LOGIN_NOT_CONFIRMED"}
		report.Close = Outcome{Status: StatusSkipped, Code: "NO_CLIENT"}
		if client != nil {
			r.shutdown(ctx, plan, client, &report)
		}
		return report, nil
	}
	if client == nil {
		integrationErr := &IntegrationError{
			Code: "FACTORY_RETURNED_NIL_CLIENT", Operation: "construct live client", Dependency: "P0 factory lifecycle contract",
		}
		report.Login = outcomeFromError(integrationErr, false)
		addIntegrationDependencies(&report, integrationErr)
		report.Close = Outcome{Status: StatusSkipped, Code: "NO_CLIENT"}
		return report, nil
	}

	subscription, subscribeErr := client.SubscribeEvents()
	if subscribeErr != nil || subscription == nil || subscription.Events() == nil {
		report.InboundEvent = Outcome{Status: StatusFailed, Code: "EVENT_SUBSCRIPTION_FAILED"}
		report.Login = Outcome{Status: StatusSkipped, Code: "EVENT_SUBSCRIPTION_REQUIRED"}
		addIntegrationDependencies(&report, subscribeErr)
		r.shutdown(ctx, plan, client, &report)
		return report, nil
	}
	collector := eventCollector{subscription: subscription, plan: plan}
	collector.drain()

	loginCtx, loginCancel := context.WithTimeout(ctx, timeoutDuration(plan.Timeouts.LoginMS, 60*time.Second))
	loginErr := client.Login(loginCtx)
	loginCancel()
	collector.drain()
	if loginErr != nil {
		report.Login = outcomeFromError(loginErr, true)
		addIntegrationDependencies(&report, loginErr)
		subscription.Close()
		r.shutdown(ctx, plan, client, &report)
		return report, nil
	}
	report.Login = Outcome{Status: StatusPassed, Code: "RESUMED_SESSION_ONLINE"}

	accountOK := r.readAccount(ctx, plan, client, &report)
	friends, friendsOK := r.readFriends(ctx, plan, client, &report)
	groups, groupsOK := r.readGroups(ctx, plan, client, &report)
	collector.drain()

	if plan.Targets.QZone != nil {
		r.readQZone(ctx, plan, client, &report)
	}
	correlations := &mutationCorrelationTracker{}
	if plan.Targets.Group != nil && plan.Targets.Group.Operation == GroupOperationFetchInfo {
		r.operateGroup(ctx, plan, client, groupsOK && groups.ContainsTarget, &report, nil)
	}

	mutationUnknown := false
	privateResult := ProtocolResult{}
	if accountOK && friendsOK && friends.ContainsTarget && !collector.offline {
		if !PrivateSendEnabled(r.LookupEnv) {
			report.Protocol.PrivateText = Outcome{Status: StatusSkipped, Code: "MUTATION_DISABLED"}
		} else {
			privateResult = r.sendPrivate(ctx, plan, client, &report, correlations)
			mutationUnknown = report.Protocol.PrivateText.Status == StatusUnknown
		}
	} else {
		code := "PREREQUISITE_FAILED"
		if friendsOK && !friends.ContainsTarget {
			code = "TARGET_NOT_LISTED"
		}
		if collector.offline {
			code = "RECONNECT_OR_OFFLINE"
		}
		report.Protocol.PrivateText = Outcome{Status: StatusSkipped, Code: code}
	}
	collector.drain()
	if collector.offline && report.Protocol.PrivateText.Status == StatusPassed {
		// A protocol response remains a response, never delivery confirmation.
		// The adapter closes its own mutation barrier on the same observation.
		mutationUnknown = true
	}

	if plan.Targets.Group != nil && plan.Targets.Group.Operation == GroupOperationSendText {
		switch {
		case mutationUnknown || collector.offline:
			report.Protocol.Group = Outcome{Status: StatusSkipped, Code: "MUTATION_BARRIER"}
		case !groupsOK || !groups.ContainsTarget:
			report.Protocol.Group = Outcome{Status: StatusSkipped, Code: "TARGET_NOT_LISTED"}
		case !GroupSendEnabled(r.LookupEnv):
			report.Protocol.Group = Outcome{Status: StatusSkipped, Code: "MUTATION_DISABLED"}
		default:
			r.operateGroup(ctx, plan, client, true, &report, correlations)
		}
	}

	if report.Protocol.PrivateText.Status == StatusPassed {
		r.observeRecipient(ctx, plan, privateResult, &report)
	}

	collector.finish(planEventWait(plan.Timeouts.EventWaitMS))
	report.InboundEvent = collector.outcome()
	subscription.Close()
	r.shutdown(ctx, plan, client, &report)
	return report, nil
}

func (r Runner) readAccount(ctx context.Context, plan Plan, client Client, report *Report) bool {
	operationCtx, cancel := context.WithTimeout(ctx, timeoutDuration(plan.Timeouts.OperationMS, 20*time.Second))
	account, err := client.ReadAccount(operationCtx)
	cancel()
	if err != nil {
		report.Protocol.Account = outcomeFromError(err, false)
		addIntegrationDependencies(report, err)
		return false
	}
	if account.UIN != plan.ExpectedUIN {
		report.Protocol.Account = Outcome{Status: StatusFailed, Code: "EXPECTED_UIN_MISMATCH"}
		return false
	}
	report.Protocol.Account = Outcome{Status: StatusPassed, Code: "EXPECTED_UIN_MATCH"}
	return true
}

func (r Runner) readFriends(ctx context.Context, plan Plan, client Client, report *Report) (ListSummary, bool) {
	operationCtx, cancel := context.WithTimeout(ctx, timeoutDuration(plan.Timeouts.OperationMS, 20*time.Second))
	friends, err := client.ReadFriends(operationCtx)
	cancel()
	if err != nil {
		report.Protocol.FriendList = outcomeFromError(err, false)
		addIntegrationDependencies(report, err)
		return friends, false
	}
	if friends.Count < 0 {
		friends.Count = 0
	}
	report.Protocol.FriendList = Outcome{Status: StatusPassed, Code: "OK", Count: friends.Count}
	return friends, true
}

func (r Runner) readGroups(ctx context.Context, plan Plan, client Client, report *Report) (ListSummary, bool) {
	operationCtx, cancel := context.WithTimeout(ctx, timeoutDuration(plan.Timeouts.OperationMS, 20*time.Second))
	groups, err := client.ReadGroups(operationCtx)
	cancel()
	if err != nil {
		report.Protocol.GroupList = outcomeFromError(err, false)
		addIntegrationDependencies(report, err)
		return groups, false
	}
	if groups.Count < 0 {
		groups.Count = 0
	}
	report.Protocol.GroupList = Outcome{Status: StatusPassed, Code: "OK", Count: groups.Count}
	return groups, true
}

func (r Runner) readQZone(ctx context.Context, plan Plan, client Client, report *Report) {
	operationCtx, cancel := context.WithTimeout(ctx, timeoutDuration(plan.Timeouts.OperationMS, 20*time.Second))
	count, err := client.ReadQZone(operationCtx, *plan.Targets.QZone)
	cancel()
	if err != nil {
		report.Protocol.QZone = outcomeFromError(err, false)
		addIntegrationDependencies(report, err)
		return
	}
	if count < 0 {
		count = 0
	}
	report.Protocol.QZone = Outcome{Status: StatusPassed, Code: "COUNT_ONLY", Count: count}
}

func (r Runner) sendPrivate(ctx context.Context, plan Plan, client Client, report *Report, correlations *mutationCorrelationTracker) ProtocolResult {
	operationCtx, cancel := context.WithTimeout(ctx, timeoutDuration(plan.Timeouts.OperationMS, 20*time.Second))
	result, err := client.SendPrivateText(operationCtx, plan.Targets.Private)
	cancel()
	report.Protocol.PrivateText = mutationOutcomeTracked(correlations, result, err)
	addIntegrationDependencies(report, err)
	return result
}

func (r Runner) operateGroup(ctx context.Context, plan Plan, client Client, targetListed bool, report *Report, correlations *mutationCorrelationTracker) {
	if !targetListed {
		report.Protocol.Group = Outcome{Status: StatusSkipped, Code: "TARGET_NOT_LISTED"}
		return
	}
	operationCtx, cancel := context.WithTimeout(ctx, timeoutDuration(plan.Timeouts.OperationMS, 20*time.Second))
	result, err := client.OperateGroup(operationCtx, *plan.Targets.Group)
	cancel()
	if plan.Targets.Group.Operation == GroupOperationSendText {
		report.Protocol.Group = mutationOutcomeTracked(correlations, result, err)
	} else if err != nil {
		report.Protocol.Group = outcomeFromError(err, false)
	} else {
		report.Protocol.Group = Outcome{Status: StatusPassed, Code: "OK"}
	}
	addIntegrationDependencies(report, err)
}

func (r Runner) observeRecipient(ctx context.Context, plan Plan, result ProtocolResult, report *Report) {
	if r.RecipientObserver == nil {
		report.RecipientConfirmation = Outcome{Status: StatusNotTested, Code: "NO_RECIPIENT_OBSERVER"}
		return
	}
	if result.ClientSequence == nil || result.Random == nil {
		report.RecipientConfirmation = Outcome{Status: StatusNotTested, Code: "RECIPIENT_CORRELATION_UNAVAILABLE"}
		return
	}
	operationCtx, cancel := context.WithTimeout(ctx, timeoutDuration(plan.Timeouts.OperationMS, 20*time.Second))
	observed, err := r.RecipientObserver.ObserveRecipient(operationCtx, RecipientQuery{
		SenderUIN: plan.ExpectedUIN, RecipientUIN: plan.Targets.Private.UIN,
		Sequence: result.Sequence, SendTime: result.SendTime,
		ClientSequence: result.ClientSequence, Random: result.Random,
	})
	cancel()
	if err != nil {
		report.RecipientConfirmation = Outcome{Status: StatusUnknown, Code: "RECIPIENT_OBSERVATION_UNKNOWN"}
		return
	}
	if !observed {
		report.RecipientConfirmation = Outcome{Status: StatusNotTested, Code: "RECIPIENT_NOT_OBSERVED"}
		return
	}
	report.RecipientConfirmation = Outcome{Status: StatusPassed, Code: "RECIPIENT_OBSERVED", Evidence: "recipient_observer"}
}

func (r Runner) shutdown(ctx context.Context, plan Plan, client Client, report *Report) {
	cleanupCtx := context.WithoutCancel(ctx)
	shutdownCtx, cancel := context.WithTimeout(cleanupCtx, timeoutDuration(plan.Timeouts.CleanupMS, 20*time.Second))
	result := client.Shutdown(shutdownCtx)
	cancel()
	switch {
	case result.PreOfflineErr != nil:
		report.Unregister = outcomeFromError(result.PreOfflineErr, false)
		report.Unregister.Code = "PRE_OFFLINE_FAILED"
		addIntegrationDependencies(report, result.PreOfflineErr)
	case !result.UnregisterAttempted && result.UnregisterErr == nil:
		report.Unregister = Outcome{Status: StatusNotTested, Code: "LOGIN_NOT_CONFIRMED"}
	case result.UnregisterErr != nil:
		report.Unregister = outcomeFromError(result.UnregisterErr, true)
		addIntegrationDependencies(report, result.UnregisterErr)
	case result.UnregisterAttempted:
		report.Unregister = Outcome{Status: StatusPassed, Code: "UNREGISTER_RESPONSE"}
	default:
		report.Unregister = Outcome{Status: StatusFailed, Code: "UNREGISTER_NOT_ATTEMPTED"}
	}
	if result.CloseErr != nil {
		report.Close = outcomeFromError(result.CloseErr, false)
		report.Close.Code = "CLOSE_FAILED"
		addIntegrationDependencies(report, result.CloseErr)
	} else {
		report.Close = Outcome{Status: StatusPassed, Code: "CLOSED"}
	}
}

func timeoutDuration(milliseconds int, fallback time.Duration) time.Duration {
	if milliseconds <= 0 {
		return fallback
	}
	return time.Duration(milliseconds) * time.Millisecond
}

func planEventWait(milliseconds int) time.Duration {
	return timeoutDuration(milliseconds, 3*time.Second)
}

// eventCollector retains only target/scene/sender metadata and a match count.
type eventCollector struct {
	subscription EventSubscription
	plan         Plan
	closed       bool
	offline      bool
	streamError  bool
	matches      int
}

func (c *eventCollector) record(event ObservedEvent) {
	switch event.Kind {
	case EventOffline:
		c.offline = true
	case EventStreamError:
		c.streamError = true
	case EventPrivateMessage:
		if event.PeerUIN == c.plan.Targets.Private.UIN && event.SenderUIN == c.plan.Targets.Private.UIN && event.SenderUIN != c.plan.ExpectedUIN {
			c.matches++
		}
	case EventGroupMessage:
		if c.plan.Targets.Group != nil && event.PeerUIN == c.plan.Targets.Group.UIN && event.SenderUIN != c.plan.ExpectedUIN {
			c.matches++
		}
	}
}

func (c *eventCollector) drain() {
	if c.closed {
		return
	}
	for {
		select {
		case event, ok := <-c.subscription.Events():
			if !ok {
				c.closed = true
				return
			}
			c.record(event)
		default:
			return
		}
	}
}

func (c *eventCollector) finish(wait time.Duration) {
	c.drain()
	if c.closed || c.matches > 0 || wait <= 0 {
		return
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for !c.closed && c.matches == 0 {
		select {
		case event, ok := <-c.subscription.Events():
			if !ok {
				c.closed = true
				continue
			}
			c.record(event)
		case <-timer.C:
			return
		}
	}
}

func (c *eventCollector) outcome() Outcome {
	if c.matches > 0 {
		return Outcome{Status: StatusPassed, Code: "DESIGNATED_INBOUND_OBSERVED", Count: c.matches}
	}
	if c.streamError {
		return Outcome{Status: StatusUnknown, Code: "EVENT_STREAM_ERROR"}
	}
	return Outcome{Status: StatusNotTested, Code: "NO_MATCHING_EVENT"}
}
