package androidlogin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/common/android"
	androidsign "github.com/wzaidev/gooq/common/sign/android"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/protocol/tlv"
	"github.com/wzaidev/gooq/wire"
)

func zeroWorkChallenge() []byte {
	src := []byte{1}
	target := sha256.Sum256(src)
	var out binaryio.Writer
	out.U8(1)
	out.U8(2)
	out.U8(1)
	out.U8(2)
	out.U16(10)
	_, _ = out.Write([]byte{0, 0})
	_ = out.WriteBytes(src, binaryio.U16)
	_ = out.WriteBytes(target[:], binaryio.U16)
	_ = out.WriteBytes(nil, binaryio.U16)
	return out.Bytes()
}

func TestPasswordLoginSuccessCommitsAllTicketsBeforeOnline(t *testing.T) {
	h := newLoginHarness(t)
	events := []string{}
	h.transport.events = &events
	h.client.onUpdate = func(*android.SessionStore) { events = append(events, "update") }
	h.queueLogin(fullPasswordSuccess(t, h.client, tlv.LoginAndroidTgtgt))
	if err := h.client.PasswordLogin(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	sigs := h.client.Session.WLoginSigs
	checks := map[string][]byte{
		"stWeb": {0x03}, "d2": {0xd2}, "ksid": {0x08}, "a2": {0xa2}, "a1Key": {0x0c},
		"a2Key": {0x0d}, "stKey": {0x0e}, "st": {0x14}, "sKey": {0x20}, "wtSessionTicket": {0x33},
		"wtSessionTicketKey": {0x34}, "d2Key": testSequence(16), "a1": {0xa1}, "noPicSig": {0x6a}, "superKey": {0x6d},
	}
	actual := map[string][]byte{
		"stWeb": sigs.STWeb, "d2": sigs.D2, "ksid": sigs.KSID, "a2": sigs.A2, "a1Key": sigs.A1Key,
		"a2Key": sigs.A2Key, "stKey": sigs.STKey, "st": sigs.ST, "sKey": sigs.SKey,
		"wtSessionTicket": sigs.WTSessionTicket, "wtSessionTicketKey": sigs.WTSessionTicketKey,
		"d2Key": sigs.D2Key, "a1": sigs.A1, "noPicSig": sigs.NoPicSig, "superKey": sigs.SuperKey,
	}
	for name, want := range checks {
		if !bytes.Equal(actual[name], want) {
			t.Errorf("%s = %x, want %x", name, actual[name], want)
		}
	}
	if h.client.Session.UID != "new-uid" || !reflect.DeepEqual(sigs.PSKey, map[string]string{"qzone.qq.com": "qzone-key", "mail.qq.com": "mail-key"}) {
		t.Fatalf("UID/PSKey = %q, %#v", h.client.Session.UID, sigs.PSKey)
	}
	if !reflect.DeepEqual(events, []string{"update", "online"}) {
		t.Fatalf("commit/online order = %v", events)
	}
	if h.transport.onlineCalls != 1 {
		t.Fatalf("online calls = %d", h.transport.onlineCalls)
	}
}

func TestPasswordLoginCaptchaWithProofOfWork(t *testing.T) {
	h := newLoginHarness(t)
	h.queueLogin(
		loginInner(tlv.LoginAndroidTgtgt, 2,
			testRecord(0x104, []byte{0x10, 0x04}), testRecord(0x546, zeroWorkChallenge()), testRecord(0x192, []byte("https://captcha"))),
		fullPasswordSuccess(t, h.client, tlv.LoginCaptchaTicket),
	)
	captchaCalls := 0
	err := h.client.PasswordLogin(context.Background(), func(_ context.Context, url string) (string, error) {
		captchaCalls++
		if url != "https://captcha" {
			t.Fatalf("captcha URL = %q", url)
		}
		return "ticket", nil
	}, func(context.Context, string, string, string) (string, error) {
		t.Fatal("unexpected SMS callback")
		return "", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if captchaCalls != 1 || len(h.client.Session.State.TLV547) == 0 || !bytes.Equal(h.client.Session.State.TLV104, []byte{0x10, 0x04}) {
		t.Fatalf("captcha state = calls %d, 104 %x, 547 %x", captchaCalls, h.client.Session.State.TLV104, h.client.Session.State.TLV547)
	}
	_, _, values := orderedTags(t, h.plaintext[tlv.LoginCaptchaTicket][0])
	if !bytes.Equal(values[0x193], []byte("ticket")) || !bytes.Equal(values[0x547], h.client.Session.State.TLV547) {
		t.Fatal("captcha ticket/PoW was not sent")
	}
	if len(h.plaintext[tlv.LoginAndroidTgtgt]) != 1 || len(h.plaintext[tlv.LoginCaptchaTicket]) != 1 {
		t.Fatal("unexpected operation sequence")
	}
}

func TestPasswordLoginCaptchaThenSMS(t *testing.T) {
	h := newLoginHarness(t)
	h.queueLogin(
		loginInner(tlv.LoginAndroidTgtgt, 2, testRecord(0x104, []byte{1}), testRecord(0x192, []byte("captcha"))),
		loginInner(tlv.LoginCaptchaTicket, 160,
			testRecord(0x104, []byte{2}), testRecord(0x178, smsTLV178("86", "13800000000")), testRecord(0x204, []byte("sms-url"))),
		fullPasswordSuccess(t, h.client, tlv.LoginSubmitSMSCode),
	)
	err := h.client.PasswordLogin(context.Background(), func(context.Context, string) (string, error) {
		return "ticket", nil
	}, func(_ context.Context, country, phone, url string) (string, error) {
		if country != "86" || phone != "13800000000" || url != "sms-url" {
			t.Fatalf("SMS callback = %q %q %q", country, phone, url)
		}
		return "123456", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.plaintext[tlv.LoginSubmitSMSCode]) != 1 || !bytes.Equal(h.client.Session.State.TLV104, []byte{2}) {
		t.Fatal("captcha-to-SMS branch was not followed")
	}
}

func TestPasswordLoginDeviceLockUsesOriginalSMSInfo(t *testing.T) {
	h := newLoginHarness(t)
	h.queueLogin(
		loginInner(tlv.LoginAndroidTgtgt, 239,
			testRecord(0x104, []byte{1}), testRecord(0x174, []byte{0x17, 0x04}),
			testRecord(0x178, smsTLV178("1", "original-phone")), testRecord(0x204, []byte("original-url"))),
		loginInner(tlv.LoginFetchSMSCode, 160,
			testRecord(0x104, []byte{2}), testRecord(0x178, smsTLV178("44", "new-phone")), testRecord(0x204, []byte("new-url"))),
		fullPasswordSuccess(t, h.client, tlv.LoginSubmitSMSCode),
	)
	err := h.client.PasswordLogin(context.Background(), nil, func(_ context.Context, country, phone, url string) (string, error) {
		if country != "1" || phone != "original-phone" || url != "original-url" {
			t.Fatalf("SMS callback = %q %q %q", country, phone, url)
		}
		return "654321", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.plaintext[tlv.LoginAndroidTgtgt]) != 1 || len(h.plaintext[tlv.LoginFetchSMSCode]) != 1 || len(h.plaintext[tlv.LoginSubmitSMSCode]) != 1 {
		t.Fatal("device-lock operation sequence mismatch")
	}
	if !bytes.Equal(h.client.Session.State.TLV104, []byte{2}) || !bytes.Equal(h.client.Session.State.TLV174, []byte{0x17, 0x04}) {
		t.Fatal("device-lock state was not committed")
	}
}

func TestPasswordLoginEmptySMSRestartsTgtgt(t *testing.T) {
	h := newLoginHarness(t)
	h.queueLogin(
		loginInner(tlv.LoginAndroidTgtgt, 239, testRecord(0x178, smsTLV178("86", "phone"))),
		loginInner(tlv.LoginFetchSMSCode, 160),
		fullPasswordSuccess(t, h.client, tlv.LoginAndroidTgtgt),
	)
	if err := h.client.PasswordLogin(context.Background(), nil, func(context.Context, string, string, string) (string, error) {
		return "", nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(h.plaintext[tlv.LoginAndroidTgtgt]) != 2 || len(h.plaintext[tlv.LoginFetchSMSCode]) != 1 || len(h.plaintext[tlv.LoginSubmitSMSCode]) != 0 {
		t.Fatalf("empty-SMS operation sequence mismatch: %d/%d/%d",
			len(h.plaintext[tlv.LoginAndroidTgtgt]), len(h.plaintext[tlv.LoginFetchSMSCode]), len(h.plaintext[tlv.LoginSubmitSMSCode]))
	}
}

func TestPasswordLoginCaptchaCanTransitionToDeviceLock(t *testing.T) {
	h := newLoginHarness(t)
	h.queueLogin(
		loginInner(tlv.LoginAndroidTgtgt, 2, testRecord(0x192, []byte("captcha"))),
		loginInner(tlv.LoginCaptchaTicket, 239, testRecord(0x178, smsTLV178("86", "phone"))),
		fullPasswordSuccess(t, h.client, tlv.LoginFetchSMSCode),
	)
	if err := h.client.PasswordLogin(context.Background(), func(context.Context, string) (string, error) {
		return "ticket", nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	if len(h.plaintext[tlv.LoginFetchSMSCode]) != 1 || len(h.plaintext[tlv.LoginSubmitSMSCode]) != 0 {
		t.Fatal("captcha result 239 did not enter the device-lock branch")
	}
}

func TestPasswordLoginFailureStatesAndErrors(t *testing.T) {
	unstableBody, err := wire.Marshal(acidifyschemas.LoginAndroidTlvBody543Schema, wire.Message{
		"buttonInfo": wire.Message{"actions": []wire.Message{{"url": "https://manual-verify"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		inner      []byte
		wantCode   int32
		unstable   bool
		wantOnline int
	}{
		{name: "initial SMS state is terminal without preceding challenge", inner: loginInner(tlv.LoginAndroidTgtgt, 160), wantCode: 160},
		{name: "fallback nonzero state", inner: loginInner(tlv.LoginAndroidTgtgt, 17), wantCode: 17},
		{name: "TLV146 error", inner: loginInner(tlv.LoginAndroidTgtgt, 1, testRecord(0x146, error146(45, "tag", "message"))), wantCode: 45},
		{name: "TLV146 code 160 remains a state", inner: loginInner(tlv.LoginAndroidTgtgt, 160, testRecord(0x146, error146(160, "", ""))), wantCode: 160},
		{name: "unstable network", inner: loginInner(tlv.LoginAndroidTgtgt, 1, testRecord(0x146, error146(237, "network", "unstable")), testRecord(0x543, unstableBody)), wantCode: 237, unstable: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newLoginHarness(t)
			h.queueLogin(test.inner)
			err := h.client.PasswordLogin(context.Background(), nil, nil)
			var loginErr *WtLoginError
			if !errors.As(err, &loginErr) || loginErr.Code != test.wantCode {
				t.Fatalf("error = %#v, want WtLoginError %d", err, test.wantCode)
			}
			var unstable *UnstableNetworkError
			if got := errors.As(err, &unstable); got != test.unstable {
				t.Fatalf("unstable network match = %v, error %v", got, err)
			}
			if test.unstable && unstable.ManualVerifyURL != "https://manual-verify" {
				t.Fatalf("manual URL = %q", unstable.ManualVerifyURL)
			}
			if h.transport.onlineCalls != 0 {
				t.Fatal("failed login went online")
			}
		})
	}
}

func TestPasswordLoginMissingChallengeDataAndCallbackErrors(t *testing.T) {
	t.Run("missing captcha URL", func(t *testing.T) {
		h := newLoginHarness(t)
		h.queueLogin(loginInner(tlv.LoginAndroidTgtgt, 2))
		if err := h.client.PasswordLogin(context.Background(), nil, nil); err == nil {
			t.Fatal("expected missing TLV192 error")
		}
	})
	t.Run("missing SMS information", func(t *testing.T) {
		h := newLoginHarness(t)
		h.queueLogin(
			loginInner(tlv.LoginAndroidTgtgt, 2, testRecord(0x192, []byte("captcha"))),
			loginInner(tlv.LoginCaptchaTicket, 160),
		)
		if err := h.client.PasswordLogin(context.Background(), func(context.Context, string) (string, error) { return "ticket", nil }, nil); err == nil {
			t.Fatal("expected missing TLV178 error")
		}
	})
	t.Run("captcha callback", func(t *testing.T) {
		h := newLoginHarness(t)
		h.queueLogin(loginInner(tlv.LoginAndroidTgtgt, 2, testRecord(0x192, []byte("captcha"))))
		sentinel := errors.New("captcha failed")
		if err := h.client.PasswordLogin(context.Background(), func(context.Context, string) (string, error) { return "", sentinel }, nil); !errors.Is(err, sentinel) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("SMS callback", func(t *testing.T) {
		h := newLoginHarness(t)
		h.queueLogin(
			loginInner(tlv.LoginAndroidTgtgt, 2, testRecord(0x192, []byte("captcha"))),
			loginInner(tlv.LoginCaptchaTicket, 160, testRecord(0x178, smsTLV178("86", "phone"))),
		)
		sentinel := errors.New("SMS failed")
		err := h.client.PasswordLogin(context.Background(), func(context.Context, string) (string, error) { return "ticket", nil },
			func(context.Context, string, string, string) (string, error) { return "", sentinel })
		if !errors.Is(err, sentinel) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestPasswordLoginDoesNotSimulateSuccess(t *testing.T) {
	t.Run("state zero without TLV119", func(t *testing.T) {
		h := newLoginHarness(t)
		h.queueLogin(loginInner(tlv.LoginAndroidTgtgt, 0))
		if err := h.client.PasswordLogin(context.Background(), nil, nil); err == nil {
			t.Fatal("state zero without credentials unexpectedly succeeded")
		}
		if h.transport.onlineCalls != 0 {
			t.Fatal("online called without credentials")
		}
	})
	t.Run("online failure retains committed tickets", func(t *testing.T) {
		h := newLoginHarness(t)
		sentinel := errors.New("online failed")
		h.transport.onlineErr = sentinel
		updates := 0
		h.client.onUpdate = func(*android.SessionStore) { updates++ }
		h.queueLogin(fullPasswordSuccess(t, h.client, tlv.LoginAndroidTgtgt))
		if err := h.client.PasswordLogin(context.Background(), nil, nil); !errors.Is(err, sentinel) {
			t.Fatalf("error = %v", err)
		}
		if updates != 1 || len(h.client.Session.WLoginSigs.A2) == 0 {
			t.Fatal("fresh tickets were lost after online failure")
		}
	})
}

func TestDispatcherAndProviderErrorsPropagate(t *testing.T) {
	t.Run("energy", func(t *testing.T) {
		h := newLoginHarness(t)
		sentinel := errors.New("energy unavailable")
		h.signer.energyErr = sentinel
		if _, err := h.client.Tgtgt(context.Background()); !errors.Is(err, sentinel) || len(h.transport.requests) != 0 {
			t.Fatalf("error = %v, requests = %d", err, len(h.transport.requests))
		}
	})
	t.Run("critical URL sign", func(t *testing.T) {
		h := newLoginHarness(t)
		h.signer.signErr = &androidsign.UrlSignError{Message: "sign rejected", Code: 403}
		_, err := h.client.Tgtgt(context.Background())
		var signErr *service.UrlSignException
		if !errors.As(err, &signErr) || signErr.Code != 403 || len(h.transport.requests) != 0 {
			t.Fatalf("error = %#v, requests = %d", err, len(h.transport.requests))
		}
	})
	t.Run("SSO return code", func(t *testing.T) {
		h := newLoginHarness(t)
		extra := "server rejected"
		h.transport.handler = func(system.PacketRequest) (system.SsoResponse, error) {
			return system.SsoResponse{RetCode: 900, Extra: &extra}, nil
		}
		_, err := h.client.Tgtgt(context.Background())
		var serviceErr *service.ServiceException
		if !errors.As(err, &serviceErr) || serviceErr.RetCode != 900 || serviceErr.Extra != extra {
			t.Fatalf("error = %#v", err)
		}
	})
}

func TestLoginExistingSessionFallbackAndCancellation(t *testing.T) {
	t.Run("existing session online", func(t *testing.T) {
		h := newLoginHarness(t)
		h.client.Session.WLoginSigs.A2 = []byte{0xa2}
		if err := h.client.Login(context.Background(), nil, nil); err != nil {
			t.Fatal(err)
		}
		if h.transport.onlineCalls != 1 || len(h.transport.requests) != 0 {
			t.Fatal("existing session unexpectedly used password login")
		}
	})
	t.Run("failed online clears and uses password", func(t *testing.T) {
		h := newLoginHarness(t)
		h.client.Session.WLoginSigs.A2 = []byte{0xa2}
		h.transport.onlineErr = errors.New("expired")
		h.client.onUpdate = func(*android.SessionStore) { h.transport.onlineErr = nil }
		h.transport.handler = func(system.PacketRequest) (system.SsoResponse, error) {
			h.transport.currentInner = fullPasswordSuccess(t, h.client, tlv.LoginAndroidTgtgt)
			return loginOuterResponse(h.transport.currentInner), nil
		}
		if err := h.client.Login(context.Background(), nil, nil); err != nil {
			t.Fatal(err)
		}
		if len(h.plaintext[tlv.LoginAndroidTgtgt]) != 1 || h.transport.onlineCalls != 2 {
			t.Fatalf("password/online calls = %d/%d", len(h.plaintext[tlv.LoginAndroidTgtgt]), h.transport.onlineCalls)
		}
	})
	t.Run("cancellation does not clear", func(t *testing.T) {
		h := newLoginHarness(t)
		h.client.Session.WLoginSigs.A2 = []byte{0xa2}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := h.client.Login(ctx, nil, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
		if !bytes.Equal(h.client.Session.WLoginSigs.A2, []byte{0xa2}) || len(h.transport.requests) != 0 {
			t.Fatal("cancelled login cleared credentials or sent password request")
		}
	})
}
