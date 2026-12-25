package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/ext"
	"github.com/wzaidev/gooq/protocol/snowpush"
	"github.com/wzaidev/gooq/snowluma/bridge"
	"github.com/wzaidev/gooq/snowluma/extadapter"
	"github.com/wzaidev/gooq/snowluma/identity"
)

func TestProcessRejectsAnotherAccountsPacket(t *testing.T) {
	accountIdentity := identity.NewMemory("10001")
	t.Cleanup(func() { _ = accountIdentity.Close() })
	account := bridge.NewContext(accountIdentity, nil, time.Now())
	pipeline, err := New(account, Options{OnError: func(error) {}})
	if err != nil {
		t.Fatal(err)
	}
	terminal, err := pipeline.Process(context.Background(), snowpush.Packet{
		ServiceCmd: snowpush.MsgPushCmd, Uin: "20002",
	})
	if err == nil || terminal.Outcome != "failed" || terminal.Reason != "account_mismatch" || terminal.Dispatched != 0 {
		t.Fatalf("cross-account terminal = %#v, err=%v", terminal, err)
	}
}

func TestNewRejectsCrossAccountExtensionAdapter(t *testing.T) {
	accountIdentity := identity.NewMemory("10001")
	otherIdentity := identity.NewMemory("20002")
	t.Cleanup(func() {
		_ = accountIdentity.Close()
		_ = otherIdentity.Close()
	})
	adapter, err := extadapter.New(otherIdentity, ext.NewContext(nil))
	if err != nil {
		t.Fatal(err)
	}
	account := bridge.NewContext(accountIdentity, nil, time.Now())
	if _, err := New(account, Options{Extensions: adapter}); err == nil {
		t.Fatal("cross-account extension adapter was accepted")
	}
}
