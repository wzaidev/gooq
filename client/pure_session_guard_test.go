package client

import (
	"context"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/sign"
)

type bareLoaderOnlyStub struct{ calls int }

func (s *bareLoaderOnlyStub) Sign(context.Context, string, int32, []byte) (*sign.SignResult, error) {
	s.calls++
	return nil, errors.New("must not be called for a QQ session")
}

func (s *bareLoaderOnlyStub) BareLoaderOnly() bool { return true }

func TestBareLoaderHTTPProvidersRejectedByNewPC(t *testing.T) {
	qua, err := QUA(common.AppInfoLinux54395)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		new  func() (sign.SignProvider, error)
	}{
		{
			name: "legacy",
			new: func() (sign.SignProvider, error) {
				return sign.NewBareLoaderUrlSignProvider("http://127.0.0.1:1")
			},
		},
		{
			name: "authenticated-legacy",
			new: func() (sign.SignProvider, error) {
				return sign.NewBareLoaderAuthenticatedLegacySignProvider("http://127.0.0.1:1", "token", common.AppInfoLinux54395.CurrentVersion, qua)
			},
		},
		{
			name: "lagrange",
			new: func() (sign.SignProvider, error) {
				return sign.NewBareLoaderLagrangeUrlSignProvider("http://127.0.0.1:1", "", 1, "00112233445566778899aabbccddeeff", qua)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			provider, err := test.new()
			if err != nil {
				t.Fatal(err)
			}
			bot, err := NewPC(context.Background(), common.AppInfoLinux54395, nil, provider, PCOptions{})
			if bot != nil || !errors.Is(err, sign.ErrPureSessionUnsupported) {
				t.Fatalf("client = %t, error = %v; want scoped HTTP provider rejection", bot != nil, err)
			}
		})
	}
}

func TestBareLoaderOnlyProviderRejectedByNewPC(t *testing.T) {
	for _, withTickets := range []bool{false, true} {
		t.Run("tickets="+map[bool]string{false: "absent", true: "present"}[withTickets], func(t *testing.T) {
			session, err := common.EmptySessionStore()
			if err != nil {
				t.Fatal(err)
			}
			if withTickets {
				if err := session.UpdateCredentials([]byte{1}, []byte{2}, []byte{3}, make([]byte, 16)); err != nil {
					t.Fatal(err)
				}
			}
			provider := &bareLoaderOnlyStub{}
			client, err := NewPC(context.Background(), common.AppInfoLinux54395, session, provider, PCOptions{AllowUnsignedCompatibility: true})
			if client != nil || !errors.Is(err, sign.ErrPureSessionUnsupported) {
				t.Fatalf("client = %t, error = %v; want pure session rejection", client != nil, err)
			}
			if provider.calls != 0 {
				t.Fatalf("provider was called %d times", provider.calls)
			}
		})
	}
}
