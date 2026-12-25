package identity

import (
	"context"
	"path/filepath"
	"testing"
)

func TestJSONSnapshotDoesNotResurrectStaleRosterBinding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.json")
	store, _ := NewJSONStore(path)
	service, err := New(context.Background(), "10001", store)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.RememberGroupMembers(99, []GroupMember{{UID: "u_stale_roster", UIN: 22222}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberRequestIdentity(Observation{UID: "u_current", UIN: 22222}); err != nil {
		t.Fatal(err)
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedStore, _ := NewJSONStore(path)
	reopened, err := New(context.Background(), "10001", reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.FindUINByUID("u_stale_roster", 99); ok {
		t.Fatal("stale roster identity became current again after restart")
	}
	if got, ok := reopened.FindUIDByUIN(22222, 99); !ok || got != "u_current" {
		t.Fatalf("current rebind did not win over stale roster: %q, %v", got, ok)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}
