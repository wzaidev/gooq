package androidlogin

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/wzaidev/gooq/common/android"
	"github.com/wzaidev/gooq/protocol/tlv"
)

func TestAndroidPacketParametersIncludeNTCoreVersion(t *testing.T) {
	h := newLoginHarness(t)
	parameters := h.client.parameters(false)
	if parameters.NtCoreVersion == nil || *parameters.NtCoreVersion != 100 {
		t.Fatalf("NtCoreVersion = %v, want non-nil 100", parameters.NtCoreVersion)
	}
}

func TestPreloadContactsRunsAfterOnlineAndRenewal(t *testing.T) {
	t.Run("password login", func(t *testing.T) {
		h := newLoginHarness(t)
		events := []string{}
		h.transport.events = &events
		h.client.onUpdate = func(*android.SessionStore) { events = append(events, "update") }
		h.client.preload = func(context.Context) error {
			events = append(events, "preload")
			return nil
		}
		h.queueLogin(fullPasswordSuccess(t, h.client, tlv.LoginAndroidTgtgt))
		if err := h.client.PasswordLogin(context.Background(), nil, nil, LoginOptions{PreloadContacts: true}); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(events, []string{"update", "online", "preload"}) {
			t.Fatalf("events = %v", events)
		}
	})

	t.Run("renewal", func(t *testing.T) {
		h, _ := prepareRenewal(t, "success")
		called := 0
		h.client.preload = func(context.Context) error {
			called++
			return nil
		}
		if err := h.client.RenewSession(context.Background(), RenewOptions{PreloadContacts: true}); err != nil {
			t.Fatal(err)
		}
		if called != 1 {
			t.Fatalf("preload calls = %d", called)
		}
	})

	t.Run("preload error is not hidden", func(t *testing.T) {
		h := newLoginHarness(t)
		h.client.Session.WLoginSigs.A2 = []byte{0xa2}
		sentinel := errors.New("preload failed")
		h.client.preload = func(context.Context) error { return sentinel }
		if err := h.client.Online(context.Background(), LoginOptions{PreloadContacts: true}); !errors.Is(err, sentinel) {
			t.Fatalf("error = %v", err)
		}
	})
}
