package login

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wzaidev/gooq/common"
)

func TestQRCodeWrongAccountStopsBeforePCLoginUnusualAndOnline(t *testing.T) {
	for _, unusualFlow := range []bool{false, true} {
		name := "PCLogin"
		if unusualFlow {
			name = "UnusualEasyLogin"
		}
		t.Run(name, func(t *testing.T) {
			order := []string{}
			operations := successfulOperations(&order)
			operations.query = func(context.Context) (QueryQRCodeStateResult, error) {
				order = append(order, "query")
				return QueryQRCodeStateResult{State: QRCodeConfirmed, UIN: 54321, TGTGT: []byte{5}, EncryptedA1: []byte{6}}, nil
			}
			session := testSession(t)
			client := newFakeClient(t, operations, session, &order)
			options := QRCodeOptions{ExpectedUIN: 12345}
			if unusualFlow {
				options.UnusualSig = []byte{}
				operations.pc = nil
			}
			err := client.QRCodeLogin(context.Background(), options)
			if !errors.Is(err, ErrAccountMismatch) {
				t.Fatalf("wrong-account error = %v", err)
			}
			var mismatch *AccountMismatchError
			if !errors.As(err, &mismatch) || mismatch.Expected != 12345 || mismatch.Actual != 54321 {
				t.Fatalf("wrong-account detail = %#v", err)
			}
			for _, forbidden := range []string{"pc", "unusual", "online", "updated"} {
				for _, call := range order {
					if call == forbidden {
						t.Fatalf("wrong account reached %s: %v", forbidden, order)
					}
				}
			}
			if session.UIN != 0 || len(session.TGTGT) != 0 || len(session.EncryptedA1) != 0 {
				t.Fatalf("wrong QR account mutated the session: uin=%d tgtgt=%x a1=%x", session.UIN, session.TGTGT, session.EncryptedA1)
			}
		})
	}
}

func TestExpectedUINRejectsExistingSessionBeforeOnlineOrRenewal(t *testing.T) {
	session := testSession(t)
	session.UIN = 10002
	session.A2 = []byte{2}
	session.EncryptedA1 = []byte{1}
	order := []string{}
	client := newFakeClient(t, &fakeOperations{}, session, &order)
	if err := client.Login(context.Background(), LoginOptions{ExpectedUIN: 10001}); !errors.Is(err, ErrAccountMismatch) {
		t.Fatalf("existing-session mismatch = %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("existing wrong account performed operations: %v", order)
	}
	if err := client.RenewSession(context.Background(), RenewOptions{ExpectedUIN: 10001}); !errors.Is(err, ErrAccountMismatch) {
		t.Fatalf("renewal mismatch = %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("wrong-account renewal performed operations: %v", order)
	}

	_, err := NewWithConfig(Config{
		AppInfo: common.AppInfoLinux54395, Session: session, Operations: &fakeOperations{}, ExpectedUIN: 10001,
	})
	if !errors.Is(err, ErrAccountMismatch) {
		t.Fatalf("constructor accepted mismatched existing session: %v", err)
	}

	zeroSession := testSession(t)
	zeroSession.A2 = []byte{2}
	zeroClient := newFakeClient(t, &fakeOperations{}, zeroSession, &order)
	if err := zeroClient.Login(context.Background(), LoginOptions{ExpectedUIN: 10001}); !errors.Is(err, ErrAccountMismatch) {
		t.Fatalf("credential-bearing UIN-zero session = %v", err)
	}
}

func TestExpectedUINOptionValidation(t *testing.T) {
	order := []string{}
	client := newFakeClient(t, successfulOperations(&order), testSession(t), &order)
	if err := client.SetExpectedUIN(12345); err != nil {
		t.Fatal(err)
	}
	if err := client.Login(context.Background(), LoginOptions{ExpectedUIN: 54321}); !errors.Is(err, ErrConflictingExpectedUIN) {
		t.Fatalf("conflicting expected UIN = %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("conflicting account options performed operations: %v", order)
	}
	if err := client.QRCodeLogin(context.Background(), QRCodeOptions{ExpectedUIN: -1}); !errors.Is(err, ErrInvalidExpectedUIN) {
		t.Fatalf("negative expected UIN = %v", err)
	}
	identity, err := client.SignerIdentity()
	if err != nil || identity.UIN != 12345 {
		t.Fatalf("client signer identity = %#v, %v", identity, err)
	}
}

func TestQRCancelRestartPersistsGUIDDeviceAndAppInfo(t *testing.T) {
	directory := t.TempDir()
	sessionPath := filepath.Join(directory, "session.json")
	profilePath := filepath.Join(directory, "session.appinfo.json")
	persistCalls := 0
	persist := func(snapshot SessionSnapshot) error {
		persistCalls++
		sessionJSON, err := snapshot.Session.ToJSON()
		if err != nil {
			return err
		}
		profileJSON, err := snapshot.AppInfo.ToJSON()
		if err != nil {
			return err
		}
		if strings.Contains(sessionJSON, `"appInfo"`) || strings.Contains(sessionJSON, `"AppInfo"`) {
			t.Fatal("session persistence changed the Kotlin-compatible JSON schema")
		}
		if err := os.WriteFile(sessionPath, []byte(sessionJSON), 0o600); err != nil {
			return err
		}
		return os.WriteFile(profilePath, []byte(profileJSON), 0o600)
	}

	session, err := common.EmptySessionStoreWithOptions(common.EmptySessionOptions{DeviceName: "Fresh-Host"})
	if err != nil {
		t.Fatal(err)
	}
	initialGUID := bytes.Clone(session.GUID)
	initialDeviceName := session.DeviceName
	bound := common.AppInfoLinux54395

	newCancelledClient := func(session *common.SessionStore, checkFetch func()) *Client {
		order := []string{}
		operations := successfulOperations(&order)
		operations.fetch = func(context.Context, []byte) (FetchQRCodeResult, error) {
			if _, err := os.Stat(sessionPath); err != nil {
				t.Fatalf("QR fetch preceded session persistence: %v", err)
			}
			if _, err := os.Stat(profilePath); err != nil {
				t.Fatalf("QR fetch preceded AppInfo persistence: %v", err)
			}
			checkFetch()
			return FetchQRCodeResult{QRSig: []byte{9}, QRCodeURL: "url"}, nil
		}
		operations.query = func(context.Context) (QueryQRCodeStateResult, error) {
			return QueryQRCodeStateResult{State: QRCodeCancelled}, nil
		}
		client, err := NewWithConfig(Config{
			AppInfo: common.AppInfoLinux54395, Session: session, BoundAppInfo: &bound,
			ExpectedUIN: 12345, Operations: operations, PersistSession: persist,
		})
		if err != nil {
			t.Fatal(err)
		}
		return client
	}

	client := newCancelledClient(session, func() {})
	if err := client.QRCodeLogin(context.Background()); !errors.Is(err, ErrQRCodeCancelled) {
		t.Fatalf("first QR cancellation = %v", err)
	}
	sessionJSON, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	profileJSON, err := os.ReadFile(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	restartedSession, err := common.SessionStoreFromJSON(string(sessionJSON))
	if err != nil {
		t.Fatal(err)
	}
	restartedProfile, err := common.AppInfoFromJSON(string(profileJSON))
	if err != nil {
		t.Fatal(err)
	}
	if restartedProfile != common.AppInfoLinux54395 {
		t.Fatalf("persisted profile = %#v", restartedProfile)
	}
	bound = restartedProfile
	restarted := newCancelledClient(restartedSession, func() {
		if !bytes.Equal(restartedSession.GUID, initialGUID) {
			t.Fatalf("restart GUID = %x, want %x", restartedSession.GUID, initialGUID)
		}
		if restartedSession.DeviceName != initialDeviceName {
			t.Fatalf("restart device = %q, want %q", restartedSession.DeviceName, initialDeviceName)
		}
		if restartedProfile != common.AppInfoLinux54395 {
			t.Fatalf("restart AppInfo = %#v", restartedProfile)
		}
	})
	if err := restarted.QRCodeLogin(context.Background()); !errors.Is(err, ErrQRCodeCancelled) {
		t.Fatalf("restarted QR cancellation = %v", err)
	}
	if persistCalls != 2 {
		t.Fatalf("persistence calls = %d, want one before each QR request", persistCalls)
	}
}

func TestSessionPersistenceFailureStopsBeforeQRRequest(t *testing.T) {
	order := []string{}
	sentinel := errors.New("disk full")
	client, err := NewWithConfig(Config{
		AppInfo: common.AppInfoLinux54395, Session: testSession(t), Operations: successfulOperations(&order),
		PersistSession: func(SessionSnapshot) error { return sentinel },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.QRCodeLogin(context.Background()); !errors.Is(err, sentinel) {
		t.Fatalf("persistence failure = %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("persistence failure reached QR operations: %v", order)
	}
}

func TestBoundAppInfoMismatchRejectedBeforeOperations(t *testing.T) {
	bound := common.AppInfoLinux39038
	order := []string{}
	_, err := NewWithConfig(Config{
		AppInfo: common.AppInfoLinux54395, Session: testSession(t), BoundAppInfo: &bound,
		Operations: successfulOperations(&order),
	})
	if !errors.Is(err, ErrProfileMismatch) {
		t.Fatalf("profile mismatch = %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("profile mismatch performed operations: %v", order)
	}
}
