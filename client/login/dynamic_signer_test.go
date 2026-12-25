package login

import (
	"context"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/sign"
)

type signProviderFunc func(context.Context, string, int32, []byte) (*sign.SignResult, error)

func (f signProviderFunc) Sign(ctx context.Context, command string, sequence int32, body []byte) (*sign.SignResult, error) {
	return f(ctx, command, sequence, body)
}

type bareLoaderSignProviderFunc signProviderFunc

func (f bareLoaderSignProviderFunc) Sign(ctx context.Context, command string, sequence int32, body []byte) (*sign.SignResult, error) {
	return signProviderFunc(f)(ctx, command, sequence, body)
}

func (f bareLoaderSignProviderFunc) BareLoaderOnly() bool { return true }

func TestDynamicSignProviderRejectsBareLoaderFactoryResult(t *testing.T) {
	session := testSession(t)
	calls := 0
	provider, err := NewDynamicSignProvider(session, 12345, func(int64, string) (sign.SignProvider, error) {
		return bareLoaderSignProviderFunc(func(context.Context, string, int32, []byte) (*sign.SignResult, error) {
			calls++
			return &sign.SignResult{Sign: []byte{1}}, nil
		}), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := provider.Sign(context.Background(), CommandTransEmp, 1, nil)
	if result != nil || !errors.Is(err, sign.ErrPureSessionUnsupported) {
		t.Fatalf("result = %#v, error = %v; want scoped provider rejection", result, err)
	}
	if calls != 0 {
		t.Fatalf("bare-loader provider was called %d times", calls)
	}
}

func TestDynamicSignProviderRefreshesUINAndGUID(t *testing.T) {
	session := testSession(t)
	var identities []common.SignerIdentity
	provider, err := NewDynamicSignProvider(session, 12345, func(uin int64, guid string) (sign.SignProvider, error) {
		identities = append(identities, common.SignerIdentity{UIN: uin, GUID: guid})
		return signProviderFunc(func(context.Context, string, int32, []byte) (*sign.SignResult, error) {
			return &sign.SignResult{Sign: []byte{1}}, nil
		}), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Sign(context.Background(), CommandTransEmp, 1, []byte{2}); err != nil {
		t.Fatal(err)
	}
	if len(identities) != 1 || identities[0].UIN != 12345 {
		t.Fatalf("initial signer identity = %#v, want configured account instead of UIN zero", identities)
	}
	initialGUID := identities[0].GUID

	// QR confirmation updates UIN before PCLogin. A later device refresh must be
	// visible too, despite the fixed-identity provider constructed per request.
	session.UIN = 12345
	if err := session.RefreshDeviceGUID(); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Sign(context.Background(), CommandWtLogin, 2, []byte{3}); err != nil {
		t.Fatal(err)
	}
	if len(identities) != 2 || identities[1].UIN != 12345 {
		t.Fatalf("second signer identity = %#v", identities)
	}
	if identities[1].GUID == initialGUID || identities[1].GUID != hex.EncodeToString(session.GUID) {
		t.Fatalf("second signer GUID = %q, session %x, initial %q", identities[1].GUID, session.GUID, initialGUID)
	}
}

func TestDynamicSignProviderNoExpectedUINBecomesNonzeroAfterConfirmation(t *testing.T) {
	session := testSession(t)
	var uins []int64
	provider, err := NewDynamicSignProvider(session, 0, func(uin int64, _ string) (sign.SignProvider, error) {
		uins = append(uins, uin)
		return signProviderFunc(func(context.Context, string, int32, []byte) (*sign.SignResult, error) {
			return &sign.SignResult{Sign: []byte{1}}, nil
		}), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Sign(context.Background(), CommandTransEmp, 1, nil); err != nil {
		t.Fatal(err)
	}
	session.UIN = 12345
	if _, err := provider.Sign(context.Background(), CommandWtLogin, 2, nil); err != nil {
		t.Fatal(err)
	}
	if len(uins) != 2 || uins[0] != 0 || uins[1] != 12345 {
		t.Fatalf("signer UIN sequence = %v, want [0 12345]", uins)
	}
}
