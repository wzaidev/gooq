package livetest

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/protocol/system"
)

func TestPCAdapterTransportAuditIsReadOnlyAndSanitized(t *testing.T) {
	plan := validPlan(t)
	backend := newFakePCBackend(plan)
	hooks := (&lifecycleCallLog{}).hooks()
	hooks.connectionGeneration = func() uint64 { return 7 }
	hooks.dispositions = func() []system.RequestDisposition {
		return []system.RequestDisposition{{
			RequestID: 3, Sequence: 42, Generation: 7, Write: system.RequestWriteComplete,
			Response: system.RequestResponseNone, Outcome: system.RequestOutcomeUnknown,
			Reason: system.RequestReasonResponseLoss,
		}}
	}
	adapter := newPCAdapter(backend, hooks, &fakeQZoneReader{}, plan, liveTestEnv(false, false), nil)
	snapshot := adapter.TransportAudit()
	if snapshot.ConnectionGeneration != 7 || len(snapshot.Requests) != 1 {
		t.Fatalf("transport audit = %+v", snapshot)
	}
	record := snapshot.Requests[0]
	if record.Sequence != 42 || record.Generation != 7 || record.Outcome != system.RequestOutcomeUnknown {
		t.Fatalf("transport record = %+v", record)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{plan.Targets.Private.Text, "secret", "payload", "command", "error"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("audit JSON contains %q: %s", forbidden, encoded)
		}
	}
	snapshot.Requests[0].Sequence = 99
	if again := adapter.TransportAudit(); again.Requests[0].Sequence != 42 {
		t.Fatal("caller mutated the adapter's underlying audit slice")
	}
}

func TestPCFactoryExposesTransportAuditWithoutStartingNetwork(t *testing.T) {
	plan := validPlan(t)
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = plan.ExpectedUIN
	session.UID = "offline-audit-uid"
	session.A2 = []byte{1}
	session.D2 = []byte{2}
	factory := &PCFactory{
		LookupEnv: func(name string) string {
			switch name {
			case EnvLiveNetwork:
				return liveNetworkFlag
			case plan.Signer.URLEnv:
				return "https://signer.invalid"
			case plan.Signer.TokenEnv:
				return "offline-construction-only"
			default:
				return ""
			}
		},
		SessionLoader: func(string) (*common.SessionStore, error) { return session, nil },
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			t.Fatal("factory audit construction dialed a connection")
			return nil, errors.New("unexpected dial")
		},
		HTTPTransport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
			t.Fatal("factory audit construction made an HTTP request")
			return nil, errors.New("unexpected HTTP request")
		}),
	}
	client, err := factory.New(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	auditor, ok := client.(TransportAuditor)
	if !ok {
		t.Fatalf("PCFactory client %T does not expose TransportAuditor", client)
	}
	snapshot := auditor.TransportAudit()
	if snapshot.ConnectionGeneration != 0 || len(snapshot.Requests) != 0 {
		t.Fatalf("unstarted transport audit = %+v", snapshot)
	}
	result := client.Shutdown(context.Background())
	if result.CloseErr != nil || result.UnregisterAttempted {
		t.Fatalf("offline audit cleanup = %+v", result)
	}
}
