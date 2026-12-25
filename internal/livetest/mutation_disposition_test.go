package livetest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/client"
	"github.com/wzaidev/gooq/protocol/system"
)

func livetestDecodedDisposition(id uint64, sequence int32, generation uint64) system.RequestDisposition {
	return system.RequestDisposition{
		RequestID: id, Sequence: sequence, Generation: generation,
		Write: system.RequestWriteComplete, Response: system.RequestResponseDecoded,
		Outcome: system.RequestOutcomeResponseDecoded, Reason: system.RequestReasonNone,
	}
}

func mutationProtocolResult(disposition system.RequestDisposition) ProtocolResult {
	return ProtocolResult{TransportDisposition: &disposition}
}

func TestMutationOutcomeUsesExactDispositionNotMessageMetadata(t *testing.T) {
	clientSequence := int64(999999)
	random := int32(123456)
	base := ProtocolResult{ClientSequence: &clientSequence, Random: &random}

	t.Run("decoded business success is response only", func(t *testing.T) {
		result := base
		disposition := livetestDecodedDisposition(1, 100, 1)
		result.TransportDisposition = &disposition
		outcome := mutationOutcome(result, nil)
		if outcome.Status != StatusPassed || outcome.Code != "PROTOCOL_RESPONSE_ONLY" {
			t.Fatalf("decoded business result = %+v", outcome)
		}
	})

	t.Run("decoded business rejection is not transport unknown", func(t *testing.T) {
		result := base
		disposition := livetestDecodedDisposition(2, 101, 1)
		result.TransportDisposition = &disposition
		outcome := mutationOutcome(result, &clientMessageSendErrorForTest{})
		if outcome.Status != StatusFailed {
			t.Fatalf("decoded business rejection = %+v", outcome)
		}
	})

	t.Run("not written does not manufacture failure", func(t *testing.T) {
		disposition := system.RequestDisposition{
			RequestID: 3, Sequence: 102, Write: system.RequestPreWrite,
			Response: system.RequestResponseNone, Outcome: system.RequestOutcomeNotWritten,
			Reason: system.RequestReasonCanceled,
		}
		result := mutationProtocolResult(disposition)
		result.ClientSequence = base.ClientSequence
		result.Random = base.Random
		outcome := mutationOutcome(result, context.Canceled)
		if outcome.Status != StatusNotTested || outcome.Code != "NOT_WRITTEN" {
			t.Fatalf("not-written outcome = %+v", outcome)
		}
	})

	for _, test := range []struct {
		name        string
		disposition *system.RequestDisposition
	}{
		{name: "missing"},
		{name: "zero request ID", disposition: &system.RequestDisposition{}},
		{name: "wrong outcome", disposition: &system.RequestDisposition{
			RequestID: 4, Sequence: 103, Generation: 1, Write: system.RequestWriteComplete,
			Outcome: system.RequestOutcomePending,
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := base
			result.TransportDisposition = test.disposition
			outcome := mutationOutcome(result, nil)
			if outcome.Status != StatusUnknown || outcome.Code != "TRANSPORT_DISPOSITION_UNAVAILABLE" {
				t.Fatalf("missing/ambiguous outcome = %+v", outcome)
			}
		})
	}
}

func TestMutationOutcomePreservesPreMutationGuardErrors(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want Outcome
	}{
		{name: "network disabled", err: ErrNetworkDisabled, want: Outcome{Status: StatusSkipped, Code: "NETWORK_DISABLED"}},
		{name: "mutation disabled", err: ErrMutationDisabled, want: Outcome{Status: StatusSkipped, Code: "MUTATION_DISABLED"}},
		{name: "no replay", err: ErrNoReplay, want: Outcome{Status: StatusSkipped, Code: "NO_REPLAY"}},
		{name: "barrier", err: ErrMutationBarrier, want: Outcome{Status: StatusSkipped, Code: "MUTATION_BARRIER"}},
		{name: "target not allowed", err: ErrTargetNotAllowed, want: Outcome{Status: StatusFailed, Code: "TARGET_NOT_ALLOWED"}},
		{name: "target not listed", err: ErrTargetNotListed, want: Outcome{Status: StatusFailed, Code: "TARGET_NOT_LISTED"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := mutationOutcome(ProtocolResult{}, test.err); got != test.want {
				t.Fatalf("guard outcome = %+v, want %+v", got, test.want)
			}
		})
	}
	joined := errors.Join(ErrNoReplay, ErrTransportDispositionUnavailable)
	if got := mutationOutcome(ProtocolResult{}, joined); got.Status != StatusUnknown || got.Code != "TRANSPORT_DISPOSITION_UNAVAILABLE" {
		t.Fatalf("joined audit/guard error = %+v; correlation failure must win", got)
	}
}

type clientMessageSendErrorForTest struct{}

func (*clientMessageSendErrorForTest) Error() string { return "business rejection" }

func TestMutationOutcomePostWriteUnknownAndReconnectGeneration(t *testing.T) {
	for _, reason := range []system.RequestDispositionReason{
		system.RequestReasonWrite, system.RequestReasonResponseLoss, system.RequestReasonReconnect,
		system.RequestReasonTransportClose, system.RequestReasonCanceled, system.RequestReasonTimeout,
	} {
		t.Run(string(reason), func(t *testing.T) {
			disposition := system.RequestDisposition{
				RequestID: 10, Sequence: 200, Generation: 8, Write: system.RequestWriteComplete,
				Response: system.RequestResponseNone, Outcome: system.RequestOutcomeUnknown, Reason: reason,
			}
			outcome := mutationOutcome(mutationProtocolResult(disposition), errors.New("raw error must not be reported"))
			if outcome.Status != StatusUnknown || outcome.Code != "OUTCOME_UNKNOWN_NO_REPLAY" {
				t.Fatalf("post-write outcome = %+v", outcome)
			}
		})
	}

	first := system.RequestDisposition{
		RequestID: 11, Sequence: 201, Generation: 8, Write: system.RequestWriteComplete,
		Outcome: system.RequestOutcomeUnknown, Reason: system.RequestReasonReconnect,
	}
	second := livetestDecodedDisposition(12, 201, 9)
	if first.Generation >= second.Generation || first.RequestID == second.RequestID {
		t.Fatal("test fixture reused generation or request identity")
	}
	if outcome := mutationOutcome(mutationProtocolResult(first), context.Canceled); outcome.Status != StatusUnknown {
		t.Fatalf("abandoned generation outcome = %+v", outcome)
	}
	if outcome := mutationOutcome(mutationProtocolResult(second), nil); outcome.Status != StatusPassed {
		t.Fatalf("new generation business outcome = %+v", outcome)
	}
}

func TestRunnerMutationDispositionBarrierMatrix(t *testing.T) {
	t.Run("not written blocks replay but not independent group", func(t *testing.T) {
		plan := validPlan(t)
		fake := newFakeClient(plan)
		disposition := system.RequestDisposition{
			RequestID: 3001, Sequence: 9201, Generation: 1, Write: system.RequestPreWrite,
			Response: system.RequestResponseNone, Outcome: system.RequestOutcomeNotWritten,
			Reason: system.RequestReasonCanceled,
		}
		fake.privateResult.TransportDisposition = &disposition
		fake.privateErr = context.Canceled
		runner := Runner{Factory: &fakeFactory{client: fake}, LookupEnv: liveTestEnv(true, true)}
		report, err := runner.Run(context.Background(), plan)
		if err != nil {
			t.Fatal(err)
		}
		if report.Protocol.PrivateText.Status != StatusNotTested || report.Protocol.PrivateText.Code != "NOT_WRITTEN" ||
			report.Protocol.Group.Status != StatusPassed || fake.privateCalls != 1 || fake.groupCalls != 1 {
			t.Fatalf("not-written runner barrier = %+v, private=%d group=%d", report.Protocol, fake.privateCalls, fake.groupCalls)
		}
	})

	for _, test := range []struct {
		name        string
		disposition *system.RequestDisposition
	}{
		{name: "missing"},
		{name: "ambiguous pending", disposition: &system.RequestDisposition{
			RequestID: 3002, Sequence: 9202, Generation: 1, Write: system.RequestWriteComplete,
			Outcome: system.RequestOutcomePending,
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			plan := validPlan(t)
			fake := newFakeClient(plan)
			fake.privateResult.TransportDisposition = test.disposition
			fake.privateErr = errors.New("raw-secret-must-not-be-reported")
			runner := Runner{Factory: &fakeFactory{client: fake}, LookupEnv: liveTestEnv(true, true)}
			report, err := runner.Run(context.Background(), plan)
			if err != nil {
				t.Fatal(err)
			}
			if report.Protocol.PrivateText.Status != StatusUnknown ||
				report.Protocol.PrivateText.Code != "TRANSPORT_DISPOSITION_UNAVAILABLE" ||
				report.Protocol.Group.Code != "MUTATION_BARRIER" || fake.groupCalls != 0 {
				t.Fatalf("missing/ambiguous runner barrier = %+v, group=%d", report.Protocol, fake.groupCalls)
			}
			encoded, err := RedactedJSON(report)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(encoded), "raw-secret") {
				t.Fatalf("raw mutation error leaked into report: %s", encoded)
			}
		})
	}

	t.Run("decoded business rejection does not close group barrier", func(t *testing.T) {
		plan := validPlan(t)
		fake := newFakeClient(plan)
		fake.privateErr = &client.MessageSendError{ResultCode: 1001, ErrorMessage: "raw business detail"}
		runner := Runner{Factory: &fakeFactory{client: fake}, LookupEnv: liveTestEnv(true, true)}
		report, err := runner.Run(context.Background(), plan)
		if err != nil {
			t.Fatal(err)
		}
		if report.Protocol.PrivateText.Status != StatusFailed || report.Protocol.PrivateText.Code != "PROTOCOL_REJECTED" ||
			report.Protocol.Group.Status != StatusPassed || fake.groupCalls != 1 {
			t.Fatalf("decoded business rejection = %+v, group=%d", report.Protocol, fake.groupCalls)
		}
	})

	t.Run("reconnect generation remains unknown and blocks group", func(t *testing.T) {
		plan := validPlan(t)
		fake := newFakeClient(plan)
		disposition := system.RequestDisposition{
			RequestID: 3003, Sequence: 9203, Generation: 4, Write: system.RequestWriteComplete,
			Response: system.RequestResponseNone, Outcome: system.RequestOutcomeUnknown,
			Reason: system.RequestReasonReconnect,
		}
		fake.privateResult.TransportDisposition = &disposition
		fake.privateErr = context.Canceled
		runner := Runner{Factory: &fakeFactory{client: fake}, LookupEnv: liveTestEnv(true, true)}
		report, err := runner.Run(context.Background(), plan)
		if err != nil {
			t.Fatal(err)
		}
		if report.Protocol.PrivateText.Status != StatusUnknown || report.Protocol.Group.Code != "MUTATION_BARRIER" || fake.groupCalls != 0 {
			t.Fatalf("reconnect runner barrier = %+v, group=%d", report.Protocol, fake.groupCalls)
		}
	})

	t.Run("duplicate request ID is rejected on second mutation", func(t *testing.T) {
		plan := validPlan(t)
		fake := newFakeClient(plan)
		duplicate := livetestDecodedDisposition(1001, 9999, 2)
		fake.groupResult.TransportDisposition = &duplicate
		runner := Runner{Factory: &fakeFactory{client: fake}, LookupEnv: liveTestEnv(true, true)}
		report, err := runner.Run(context.Background(), plan)
		if err != nil {
			t.Fatal(err)
		}
		if report.Protocol.PrivateText.Status != StatusPassed ||
			report.Protocol.Group.Status != StatusUnknown || report.Protocol.Group.Code != "TRANSPORT_DISPOSITION_UNAVAILABLE" {
			t.Fatalf("duplicate RequestID was not rejected: %+v", report.Protocol)
		}
	})
}

func TestPCAdapterMutationDispositionBarrierMatrix(t *testing.T) {
	t.Run("not written preserves exact metadata and allows group", func(t *testing.T) {
		plan := validPlan(t)
		backend := newFakePCBackend(plan)
		backend.friendMessageErr = context.Canceled
		backend.friendDisposition = system.RequestDisposition{
			RequestID: 4001, Sequence: 9301, Generation: 2, Write: system.RequestPreWrite,
			Response: system.RequestResponseNone, Outcome: system.RequestOutcomeNotWritten,
			Reason: system.RequestReasonCanceled,
		}
		adapter := newPCAdapter(backend, (&lifecycleCallLog{}).hooks(), &fakeQZoneReader{}, plan, liveTestEnv(true, true), nil)
		if err := adapter.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		defer adapter.Shutdown(context.Background())
		result, err := adapter.SendPrivateText(context.Background(), plan.Targets.Private)
		if !errors.Is(err, context.Canceled) || result.TransportDisposition == nil ||
			result.TransportDisposition.RequestID != 4001 || result.TransportDisposition.Generation != 2 {
			t.Fatalf("adapter not-written result = %+v, %v", result, err)
		}
		if _, err := adapter.OperateGroup(context.Background(), *plan.Targets.Group); err != nil || backend.groupMessageCalls != 1 {
			t.Fatalf("not-written incorrectly closed adapter group barrier: calls=%d err=%v", backend.groupMessageCalls, err)
		}
	})

	t.Run("missing disposition closes group barrier", func(t *testing.T) {
		plan := validPlan(t)
		backend := newFakePCBackend(plan)
		backend.friendDisposition = system.RequestDisposition{}
		hooks := (&lifecycleCallLog{}).hooks()
		hooks.dispositions = func() []system.RequestDisposition {
			// A plausible latest journal entry must never substitute for the
			// disposition missing from this exact mutation call.
			return []system.RequestDisposition{livetestDecodedDisposition(4999, 9999, 99)}
		}
		adapter := newPCAdapter(backend, hooks, &fakeQZoneReader{}, plan, liveTestEnv(true, true), nil)
		if err := adapter.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		defer adapter.Shutdown(context.Background())
		result, err := adapter.SendPrivateText(context.Background(), plan.Targets.Private)
		if !errors.Is(err, ErrTransportDispositionUnavailable) || result.TransportDisposition != nil {
			t.Fatalf("adapter missing disposition = %+v, %v", result, err)
		}
		if _, err := adapter.OperateGroup(context.Background(), *plan.Targets.Group); !errors.Is(err, ErrMutationBarrier) || backend.groupMessageCalls != 0 {
			t.Fatalf("missing disposition did not close adapter barrier: calls=%d err=%v", backend.groupMessageCalls, err)
		}
	})

	t.Run("decoded business rejection allows independent group", func(t *testing.T) {
		plan := validPlan(t)
		backend := newFakePCBackend(plan)
		backend.friendMessageErr = &client.MessageSendError{ResultCode: 1001}
		adapter := newPCAdapter(backend, (&lifecycleCallLog{}).hooks(), &fakeQZoneReader{}, plan, liveTestEnv(true, true), nil)
		if err := adapter.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		defer adapter.Shutdown(context.Background())
		if _, err := adapter.SendPrivateText(context.Background(), plan.Targets.Private); err == nil {
			t.Fatal("business rejection was discarded")
		}
		if _, err := adapter.OperateGroup(context.Background(), *plan.Targets.Group); err != nil || backend.groupMessageCalls != 1 {
			t.Fatalf("decoded rejection incorrectly closed adapter barrier: calls=%d err=%v", backend.groupMessageCalls, err)
		}
	})

	t.Run("duplicate request ID closes second mutation", func(t *testing.T) {
		plan := validPlan(t)
		backend := newFakePCBackend(plan)
		backend.groupDisposition = backend.friendDisposition
		backend.groupDisposition.Sequence++
		adapter := newPCAdapter(backend, (&lifecycleCallLog{}).hooks(), &fakeQZoneReader{}, plan, liveTestEnv(true, true), nil)
		if err := adapter.Login(context.Background()); err != nil {
			t.Fatal(err)
		}
		defer adapter.Shutdown(context.Background())
		if _, err := adapter.SendPrivateText(context.Background(), plan.Targets.Private); err != nil {
			t.Fatal(err)
		}
		result, err := adapter.OperateGroup(context.Background(), *plan.Targets.Group)
		if !errors.Is(err, ErrTransportDispositionUnavailable) || result.TransportDisposition != nil || backend.groupMessageCalls != 1 {
			t.Fatalf("duplicate adapter disposition = %+v, %v, calls=%d", result, err, backend.groupMessageCalls)
		}
	})
}
