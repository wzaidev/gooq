package livetest

import (
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/sign"
)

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
