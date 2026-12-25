package livetest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/common"
)

func TestParsePlanAndOneVariableExperiment(t *testing.T) {
	plan := validPlan(t)
	plan.Experiment = &ExperimentPlan{
		Name: "signer-candidate",
		Changes: []ExperimentChange{{
			Variable: "signer.kind", Baseline: SignerLegacy, Candidate: SignerLagrangeV2,
		}},
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParsePlan(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.ExpectedUIN != plan.ExpectedUIN || parsed.Targets.Private.Text != plan.Targets.Private.Text ||
		parsed.AppInfo != plan.AppInfo || parsed.Experiment == nil {
		t.Fatalf("plan did not round trip: %+v", parsed)
	}
}

func TestPlanPureSignerNeedsNoURLToken(t *testing.T) {
	plan := validPlan(t)
	plan.Signer = SignerPlan{Kind: SignerPure}
	if err := plan.Validate(); err != nil {
		t.Fatalf("pure plan was rejected: %v", err)
	}
	plan.Signer.URLEnv = "SIGNER_URL"
	if err := plan.Validate(); err == nil {
		t.Fatal("pure plan accepted an unused signer URL")
	}
}

func TestPlanRejectsUnsafeOrMultiVariableConfigurations(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Plan)
	}{
		{name: "expected UIN", mutate: func(p *Plan) { p.ExpectedUIN = 0 }},
		{name: "relative session", mutate: func(p *Plan) { p.Session.Path = "session.json" }},
		{name: "self private target", mutate: func(p *Plan) { p.Targets.Private.UIN = p.ExpectedUIN }},
		{name: "empty private text", mutate: func(p *Plan) { p.Targets.Private.Text = "" }},
		{name: "group operation", mutate: func(p *Plan) { p.Targets.Group.Operation = "rename" }},
		{name: "qzone operation", mutate: func(p *Plan) { p.Targets.QZone.Operation = "publish" }},
		{name: "signer URL in plan", mutate: func(p *Plan) { p.Signer.URLEnv = "https://signer.invalid" }},
		{name: "missing app version", mutate: func(p *Plan) { p.AppInfo.CurrentVersion = "" }},
		{name: "candidate not effective", mutate: func(p *Plan) {
			p.Experiment = &ExperimentPlan{Name: "wrong-arm", Changes: []ExperimentChange{{
				Variable: "signer.kind", Baseline: SignerLagrangeV2, Candidate: SignerLegacy,
			}}}
		}},
		{name: "multiple variables", mutate: func(p *Plan) {
			p.Experiment = &ExperimentPlan{Name: "multi", Changes: []ExperimentChange{
				{Variable: "signer.kind", Baseline: SignerLegacy, Candidate: SignerLagrangeV2},
				{Variable: "group.operation", Baseline: GroupOperationFetchInfo, Candidate: GroupOperationSendText},
			}}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plan := validPlan(t)
			test.mutate(&plan)
			if err := plan.Validate(); err == nil {
				t.Fatal("unsafe plan passed validation")
			}
		})
	}
}

func TestParsePlanRejectsUnknownAndTrailingData(t *testing.T) {
	plan := validPlan(t)
	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	withUnknown := append(append([]byte{}, encoded[:len(encoded)-1]...), []byte(",\"unexpected\":true}")...)
	if _, err := ParsePlan(withUnknown); err == nil {
		t.Fatal("unknown field was accepted")
	}
	trailing := append(append([]byte{}, encoded...), []byte(" {}")...)
	if _, err := ParsePlan(trailing); err == nil {
		t.Fatal("trailing JSON value was accepted")
	}
}

func TestProtectedSessionFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows NTFS ACL behavior is covered by session_protection_windows_test.go")
	}
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = 10001
	session.UID = "uid-not-secret-for-test"
	session.A2 = []byte{1}
	session.D2 = []byte{2}
	session.D2Key = make([]byte, 16)
	encoded, err := session.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "session.json")
	if err := os.WriteFile(path, []byte(encoded), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadProtectedSession(path)
	if err != nil || loaded == nil || loaded.UIN != session.UIN {
		t.Fatalf("protected session did not load: loaded=%t err=%v", loaded != nil, err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProtectedSession(path); err == nil {
		t.Fatal("group/other-readable session was accepted")
	}
}

func TestValidateResumedSessionRequiresExpectedIdentityAndTickets(t *testing.T) {
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = 10001
	if err := validateResumedSession(session, 10001); err == nil {
		t.Fatal("incomplete resumed session was accepted")
	}
	session.UID = "uid"
	session.A2 = []byte{1}
	session.D2 = []byte{2}
	if err := validateResumedSession(session, 10002); err == nil {
		t.Fatal("wrong-UIN session was accepted")
	}
	if err := validateResumedSession(session, 10001); err != nil {
		t.Fatalf("complete resumed session rejected: %v", err)
	}
}

func TestPCFactoryDisabledDoesNotLoadSessionOrDial(t *testing.T) {
	plan := validPlan(t)
	loadCalls := 0
	dialCalls := 0
	factory := NewPCFactory()
	factory.LookupEnv = func(string) string { return "" }
	factory.SessionLoader = func(string) (*common.SessionStore, error) {
		loadCalls++
		return nil, errors.New("must not load")
	}
	factory.DialContext = func(context.Context, string, string) (net.Conn, error) {
		dialCalls++
		return nil, errors.New("must not dial")
	}
	client, err := factory.New(context.Background(), plan)
	if !errors.Is(err, ErrNetworkDisabled) || client != nil || loadCalls != 0 || dialCalls != 0 {
		t.Fatalf("disabled factory performed work: client=%t load=%d dial=%d err=%v", client != nil, loadCalls, dialCalls, err)
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestNetworkGuardsDoNotCallTransportUntilEnabled(t *testing.T) {
	calls := 0
	base := roundTripperFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	enabled := false
	getenv := func(name string) string {
		if enabled && name == EnvLiveNetwork {
			return liveNetworkFlag
		}
		return ""
	}
	transport := networkGuard{lookupEnv: getenv}.httpClient(base).Transport
	request, err := http.NewRequest(http.MethodGet, "https://example.invalid", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := transport.RoundTrip(request); !errors.Is(err, ErrNetworkDisabled) || calls != 0 {
		t.Fatalf("disabled HTTP guard called transport: calls=%d err=%v", calls, err)
	}
	enabled = true
	response, err := transport.RoundTrip(request)
	if err != nil || calls != 1 {
		t.Fatalf("enabled fake HTTP guard failed: calls=%d err=%v", calls, err)
	}
	response.Body.Close()

	dialCalls := 0
	dial := networkGuard{lookupEnv: getenv}.dialContext(func(context.Context, string, string) (net.Conn, error) {
		dialCalls++
		return nil, errors.New("fake dial marker")
	})
	enabled = false
	if _, err := dial(context.Background(), "tcp", "example.invalid:80"); !errors.Is(err, ErrNetworkDisabled) || dialCalls != 0 {
		t.Fatalf("disabled dial guard called transport: calls=%d err=%v", dialCalls, err)
	}
	enabled = true
	if _, err := dial(context.Background(), "tcp", "example.invalid:80"); err == nil || dialCalls != 1 {
		t.Fatalf("enabled fake dial guard failed: calls=%d err=%v", dialCalls, err)
	}
	// Constructing the default guarded client is local and must not panic or dial.
	_ = networkGuard{lookupEnv: getenv}.httpClient(nil)
}
