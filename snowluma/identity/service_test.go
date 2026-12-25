package identity

import (
	"context"
	"errors"
	"testing"
)

type fakeFetcher struct {
	profile      func(context.Context, uint64) (Profile, error)
	profileByUID func(context.Context, string) (Profile, error)
	roster       func(context.Context, uint64) ([]GroupMember, error)
	profileCalls int
	byUIDCalls   int
	rosterCalls  int
}

func (f *fakeFetcher) FetchProfile(ctx context.Context, uin uint64) (Profile, error) {
	f.profileCalls++
	if f.profile == nil {
		return Profile{}, errors.New("profile unavailable")
	}
	return f.profile(ctx, uin)
}

func (f *fakeFetcher) FetchProfileByUID(ctx context.Context, uid string) (Profile, error) {
	f.byUIDCalls++
	if f.profileByUID == nil {
		return Profile{}, errors.New("UID profile unavailable")
	}
	return f.profileByUID(ctx, uid)
}

func (f *fakeFetcher) FetchGroupMemberList(ctx context.Context, groupID uint64) ([]GroupMember, error) {
	f.rosterCalls++
	if f.roster == nil {
		return nil, errors.New("roster unavailable")
	}
	return f.roster(ctx, groupID)
}

func TestMappingNormalizationAndNumericUIDFastPath(t *testing.T) {
	if got, ok := NormalizeUIN(" 123.9 "); !ok || got != 123 {
		t.Fatalf("NormalizeUIN(string) = %d, %v; want 123, true", got, ok)
	}
	if got, ok := NormalizeUIN("1e3"); !ok || got != 1000 {
		t.Fatalf("NormalizeUIN(exponent) = %d, %v; want 1000, true", got, ok)
	}
	if got, ok := NormalizeUIN("0x10"); !ok || got != 16 {
		t.Fatalf("NormalizeUIN(hex) = %d, %v; want 16, true", got, ok)
	}
	for _, invalid := range []any{"", "not-a-number", 0, -4, 0.5} {
		if got, ok := NormalizeUIN(invalid); ok || got != 0 {
			t.Errorf("NormalizeUIN(%v) = %d, %v; want miss", invalid, got, ok)
		}
	}
	if _, ok := NumericUIDAsUIN("1e3"); ok {
		t.Fatal("numeric UID fast path accepted exponent syntax")
	}
	if got, ok := NumericUIDAsUIN(" 00022999 "); !ok || got != 22999 {
		t.Fatalf("NumericUIDAsUIN = %d, %v; want 22999, true", got, ok)
	}

	service := NewMemory("10001")
	if err := service.RememberRequestIdentity(Observation{UID: " \t u_request \n", UIN: 12345}); err != nil {
		t.Fatal(err)
	}
	if got, ok := service.FindUINByUID("u_request"); !ok || got != 12345 {
		t.Fatalf("trimmed UID lookup = %d, %v", got, ok)
	}
	if got, ok := service.FindUIDByUIN(12345); !ok || got != "u_request" {
		t.Fatalf("reverse lookup = %q, %v", got, ok)
	}

	fetcher := &fakeFetcher{}
	service.SetFetcher(fetcher)
	if err := service.Remember("22999", 11111, "conflicting-fixture"); err != nil {
		t.Fatal(err)
	}
	if got, ok := service.ResolveUIN(context.Background(), "22999"); !ok || got != 22999 {
		t.Fatalf("numeric ResolveUIN = %d, %v; want protocol UID value", got, ok)
	}
	if fetcher.byUIDCalls != 0 || fetcher.rosterCalls != 0 {
		t.Fatalf("numeric fast path made network calls: %#v", fetcher)
	}
}

func TestStaleReverseRebindingRemoval(t *testing.T) {
	service := NewMemory("10001")
	observations := []Observation{
		{UID: "u_old_for_uin", UIN: 22001},
		{UID: "u_stable", UIN: 22002},
		{UID: "u_new_for_uin", UIN: 22001},
		{UID: "u_stable", UIN: 22999},
	}
	for _, observation := range observations {
		if err := service.RememberIncomingIdentity(observation); err != nil {
			t.Fatal(err)
		}
	}
	checks := []struct {
		uid  string
		uin  uint64
		want bool
	}{
		{"u_old_for_uin", 0, false},
		{"u_new_for_uin", 22001, true},
		{"u_stable", 22999, true},
	}
	for _, check := range checks {
		got, ok := service.FindUINByUID(check.uid)
		if ok != check.want || got != check.uin {
			t.Errorf("FindUINByUID(%q) = %d, %v; want %d, %v", check.uid, got, ok, check.uin, check.want)
		}
	}
	if _, ok := service.FindUIDByUIN(22002); ok {
		t.Fatal("stale UID -> new UIN rebind left the old reverse mapping")
	}

	err := service.RememberGroupRequests([]GroupRequest{{
		GroupID:  99,
		Target:   Observation{UID: "u_target", UIN: 30001},
		Invitor:  Observation{UID: "u_invitor", UIN: 30002},
		Operator: Observation{UID: "u_operator", UIN: 30003},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for uid, want := range map[string]uint64{"u_target": 30001, "u_invitor": 30002, "u_operator": 30003} {
		if got, ok := service.FindUINByUID(uid); !ok || got != want {
			t.Errorf("group request %s = %d, %v; want %d", uid, got, ok, want)
		}
	}
}

func TestResolveUIDUsesGroupRosterBeforeProfile(t *testing.T) {
	service := NewMemory("10001")
	fetcher := &fakeFetcher{
		roster: func(context.Context, uint64) ([]GroupMember, error) {
			return []GroupMember{{UID: " u_via_roster ", UIN: 77777}}, nil
		},
		profile: func(_ context.Context, uin uint64) (Profile, error) {
			return Profile{UID: "u_via_profile", UIN: uin}, nil
		},
	}
	service.SetFetcher(fetcher)

	uid, err := service.ResolveUID(context.Background(), 77777, 123456)
	if err != nil || uid != "u_via_roster" {
		t.Fatalf("ResolveUID roster = %q, %v", uid, err)
	}
	if fetcher.rosterCalls != 1 || fetcher.profileCalls != 0 {
		t.Fatalf("roster was not preferred: roster=%d profile=%d", fetcher.rosterCalls, fetcher.profileCalls)
	}
	uid, err = service.ResolveUID(context.Background(), 88888, 123456)
	if err != nil || uid != "u_via_profile" {
		t.Fatalf("ResolveUID profile fallback = %q, %v", uid, err)
	}
	if fetcher.rosterCalls != 2 || fetcher.profileCalls != 1 {
		t.Fatalf("unexpected fallback calls: roster=%d profile=%d", fetcher.rosterCalls, fetcher.profileCalls)
	}

	// Inbound UID resolution must never pull a whole roster.
	_, _ = service.ResolveUIN(context.Background(), "u_missing", 123456)
	if fetcher.rosterCalls != 2 {
		t.Fatal("ResolveUIN unexpectedly fetched a group roster")
	}
}

func TestResolveUINGracefulMissAndRememberedError(t *testing.T) {
	service := NewMemory("10001")
	if uin, ok := service.ResolveUIN(context.Background(), "u_none"); ok || uin != 0 {
		t.Fatalf("missing fetcher resolved %d, %v", uin, ok)
	}
	service.SetFetcher(&fakeFetcher{})
	if uin, ok := service.ResolveUIN(context.Background(), "u_none", 42); ok || uin != 0 {
		t.Fatalf("fetch error resolved %d, %v", uin, ok)
	}

	service.SetFetcher(&fakeFetcher{
		profileByUID: func(_ context.Context, uid string) (Profile, error) {
			if err := service.RememberUserProfile(Profile{UID: uid, UIN: 55555}); err != nil {
				return Profile{}, err
			}
			return Profile{}, errors.New("transport reset after observation")
		},
	})
	if uin, ok := service.ResolveUIN(context.Background(), "u_remembered"); !ok || uin != 55555 {
		t.Fatalf("remembered-before-error = %d, %v", uin, ok)
	}

	service.SetFetcher(&fakeFetcher{
		profileByUID: func(_ context.Context, uid string) (Profile, error) {
			return Profile{UID: uid, UIN: 77777}, nil
		},
	})
	if uin, ok := service.ResolveUIN(context.Background(), "u_forgetful"); !ok || uin != 77777 {
		t.Fatalf("returned profile without side effect = %d, %v", uin, ok)
	}
	if got, ok := service.FindUINByUID("u_forgetful"); !ok || got != 77777 {
		t.Fatalf("service did not remember returned profile: %d, %v", got, ok)
	}
}

func TestObservationInputsAreCopied(t *testing.T) {
	service := NewMemory("10001")
	isRobot := false
	members := []GroupMember{{UID: "u_member", UIN: 33333, Card: "accepted", IsRobot: &isRobot}}
	if err := service.RememberGroupMembers(1, members); err != nil {
		t.Fatal(err)
	}
	members[0].Card = "caller-mutated"
	isRobot = true
	member, ok := service.FindGroupMember(1, 33333)
	if !ok || member.Card != "accepted" || member.IsRobot == nil || *member.IsRobot {
		t.Fatalf("stored member changed through caller input: %#v", member)
	}
	*member.IsRobot = true
	again, _ := service.FindGroupMember(1, 33333)
	if again.IsRobot == nil || *again.IsRobot {
		t.Fatal("FindGroupMember exposed the cached robot classification pointer")
	}
}
