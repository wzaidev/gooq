package livetest

import (
	"errors"
	"runtime"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/sign"
	"github.com/wzaidev/gooq/signer"
)

func TestPurePlanUsesEmbeddedProviderWithoutURL(t *testing.T) {
	plan := validPlan(t)
	plan.Signer = SignerPlan{Kind: SignerPure}
	plan.AppInfo = common.AppInfoLinux54395
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = plan.ExpectedUIN
	factory := &PCFactory{LookupEnv: func(name string) string {
		t.Fatalf("pure provider unexpectedly read environment %q", name)
		return ""
	}}
	provider, err := factory.signProvider(plan, session, nil)
	if runtime.GOOS != "linux" {
		if provider != nil || !errors.Is(err, signer.ErrUnsupportedPureEnvironment) {
			t.Fatalf("provider = %T, error = %v; want guarded platform rejection", provider, err)
		}
		return
	}
	if err != nil {
		if errors.Is(err, signer.ErrUnsupportedPureEnvironment) {
			t.Skipf("host has a known unsupported environment modifier: %v", err)
		}
		t.Fatal(err)
	}
	if _, ok := provider.(*sign.PureSignProvider); !ok {
		t.Fatalf("provider = %T, want embedded pure provider", provider)
	}
}

func TestAuthenticatedLegacyPlanRequiresTokenAndUsesNeoLunaProvider(t *testing.T) {
	plan := validPlan(t)
	plan.Signer.Kind = SignerLegacy
	plan.Signer.TokenEnv = ""
	if err := plan.Validate(); err == nil {
		t.Fatal("authenticated legacy plan without token_env was accepted")
	}
	plan.Signer.TokenEnv = "TEST_SIGN_TOKEN"
	if err := plan.Validate(); err != nil {
		t.Fatal(err)
	}
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = plan.ExpectedUIN
	factory := &PCFactory{LookupEnv: func(name string) string {
		if name == plan.Signer.URLEnv {
			return "https://signer.invalid/legacy"
		}
		if name == plan.Signer.TokenEnv {
			return "private-token"
		}
		return ""
	}}
	provider, err := factory.signProvider(plan, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := provider.(*sign.AuthenticatedLegacySignProvider); !ok {
		t.Fatalf("provider = %T, want NeoLuna authenticated legacy", provider)
	}
}
