package common

import (
	"bytes"
	"errors"
	"testing"
)

func TestSignerIdentityUsesExpectedUINAndFreshGUID(t *testing.T) {
	random := bytes.Repeat([]byte{0x5a}, 16)
	session, err := emptySessionStoreWithOptions(bytes.NewReader(random), EmptySessionOptions{DeviceName: "Test-Host"}, func() (string, error) {
		return "ignored", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := session.SignerIdentity(12345)
	if err != nil {
		t.Fatal(err)
	}
	if identity.UIN != 12345 {
		t.Fatalf("initial signer UIN = %d, want expected account rather than UIN zero", identity.UIN)
	}
	if identity.GUID != "5a5a5a5a5a5a5a5a5a5a5a5a5a5a5a5a" {
		t.Fatalf("initial signer GUID = %q", identity.GUID)
	}

	newGUID := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 255}
	if err := session.refreshDeviceGUID(bytes.NewReader(newGUID)); err != nil {
		t.Fatal(err)
	}
	updated, err := session.SignerIdentity(12345)
	if err != nil {
		t.Fatal(err)
	}
	if updated.GUID != "000102030405060708090a0b0c0d0eff" || updated.GUID == identity.GUID {
		t.Fatalf("updated signer GUID = %q, initial %q", updated.GUID, identity.GUID)
	}
}

func TestSignerIdentityAndExistingSessionAccountValidation(t *testing.T) {
	session, err := EmptySessionStoreWithOptions(EmptySessionOptions{DeviceName: "Test-Host"})
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = 10001
	for _, check := range []func() error{
		func() error { return session.ValidateExpectedUIN(10002) },
		func() error { _, err := session.SignerIdentity(10002); return err },
	} {
		err := check()
		if !errors.Is(err, ErrAccountMismatch) {
			t.Fatalf("account mismatch = %v", err)
		}
		var mismatch *AccountMismatchError
		if !errors.As(err, &mismatch) || mismatch.Expected != 10002 || mismatch.Actual != 10001 {
			t.Fatalf("account mismatch detail = %#v", err)
		}
	}
	if err := session.ValidateExpectedUIN(10001); err != nil {
		t.Fatal(err)
	}
	if err := session.ValidateExpectedUIN(-1); !errors.Is(err, ErrInvalidExpectedUIN) {
		t.Fatalf("negative expected UIN = %v", err)
	}

	session.GUID = []byte{1, 2, 3}
	if _, err := session.SignerIdentity(10001); !errors.Is(err, ErrInvalidSignerGUID) {
		t.Fatalf("malformed signer GUID = %v", err)
	}
}
