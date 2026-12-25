package androidlogin

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/wzaidev/gooq/common/android"
	"github.com/wzaidev/gooq/crypto/aesgcm"
	"github.com/wzaidev/gooq/crypto/ecdh"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/protocol/tlv"
	"github.com/wzaidev/gooq/wire"
)

type renewalServer struct {
	t             *testing.T
	client        *Client
	serverPair    *ecdh.Provider
	mode          string
	sessionKey    []byte
	sessionTicket []byte
	sawCommands   []string
}

func newRenewalServer(t *testing.T, client *Client, mode string) *renewalServer {
	t.Helper()
	pair, err := ecdh.FromSecret(ecdh.Prime256V1, []byte{0, 0, 0, 1, 2})
	if err != nil {
		t.Fatal(err)
	}
	return &renewalServer{
		t: t, client: client, serverPair: pair, mode: mode,
		sessionKey: testSequence(32), sessionTicket: []byte("session-ticket"),
	}
}

func (s *renewalServer) handle(request system.PacketRequest) (system.SsoResponse, error) {
	s.sawCommands = append(s.sawCommands, request.Command)
	switch request.Command {
	case commandKeyExchange:
		return s.keyExchange(request.Payload), nil
	case commandNTEasyLogin:
		return s.easyLogin(request.Payload), nil
	default:
		s.t.Fatalf("unexpected renewal command %q", request.Command)
		return system.SsoResponse{}, nil
	}
}

func (s *renewalServer) keyExchange(payload []byte) system.SsoResponse {
	request, err := wire.Unmarshal(acidifyschemas.LoginKeyExchangeRequestSchema, payload)
	if err != nil {
		s.t.Fatal(err)
	}
	publicKey, _ := request["publicKey"].([]byte)
	secret, _ := request["secret"].([]byte)
	if typ, _ := request["type"].(uint32); typ != 1 || len(publicKey) != 65 {
		s.t.Fatalf("key exchange request = %#v", request)
	}
	if timestamp, _ := request["timestamp"].(int64); timestamp != 0x55667788 {
		s.t.Fatalf("key exchange timestamp = %d", timestamp)
	}
	shared, err := s.serverPair.KeyExchange(publicKey, false)
	if err != nil {
		s.t.Fatal(err)
	}
	if len(secret) < 28 {
		s.t.Fatal("key exchange request has no AES-GCM secret")
	}
	responseSecret, err := wire.Marshal(acidifyschemas.LoginKeyExchangeResponseSecretSchema, wire.Message{
		"sessionKey": s.sessionKey, "sessionTicket": s.sessionTicket, "expiration": uint32(3600),
	})
	if err != nil {
		s.t.Fatal(err)
	}
	encrypted, err := aesgcm.EncryptWithIV(responseSecret, shared, testSequence(12))
	if err != nil {
		s.t.Fatal(err)
	}
	response, err := wire.Marshal(acidifyschemas.LoginKeyExchangeResponseSchema, wire.Message{
		"publicKey": s.serverPair.PackPublic(false), "secret": encrypted,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return system.SsoResponse{Command: commandKeyExchange, Response: response}
}

func (s *renewalServer) easyLogin(payload []byte) system.SsoResponse {
	forward, err := wire.Unmarshal(acidifyschemas.LoginNTLoginForwardRequestSchema, payload)
	if err != nil {
		s.t.Fatal(err)
	}
	if !bytes.Equal(forward["sessionTicket"].([]byte), s.sessionTicket) {
		s.t.Fatal("NTLogin did not use the key-exchange session ticket")
	}
	decrypted, err := aesgcm.Decrypt(forward["buffer"].([]byte), s.sessionKey)
	if err != nil {
		s.t.Fatal(err)
	}
	common, err := wire.Unmarshal(acidifyschemas.LoginNTLoginCommonSchema, decrypted)
	if err != nil {
		s.t.Fatal(err)
	}
	head := common["head"].(wire.Message)
	userInfo := head["userInfo"].(wire.Message)
	clientInfo := head["clientInfo"].(wire.Message)
	appInfo := head["appInfo"].(wire.Message)
	cookie := head["cookie"].(wire.Message)
	cookieContent, _ := cookie["cookieContent"].(string)
	if userInfo["account"] != "16909060" || clientInfo["deviceType"] != "ANDROID" || clientInfo["platform"] != int32(2) ||
		clientInfo["deviceName"] != "dev" || appInfo["version"] != "pt" || appInfo["appName"] != "pkg" || appInfo["qua"] != "qua" ||
		cookieContent != "" {
		s.t.Fatalf("NTLogin common head = %#v", head)
	}
	easyBody, err := wire.Unmarshal(acidifyschemas.LoginNTLoginEasyLoginReqBodySchema, common["body"].([]byte))
	if err != nil {
		s.t.Fatal(err)
	}
	if !bytes.Equal(easyBody["a1"].([]byte), []byte{0xa1}) {
		s.t.Fatalf("EasyLogin A1 = %x", easyBody["a1"])
	}

	errorInfo := wire.Message{"errCode": uint64(0), "strTipsTitle": "", "strTipsContent": ""}
	var responseBody []byte
	switch s.mode {
	case "success":
		responseBody, err = wire.Marshal(acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, wire.Message{
			"tickets": wire.Message{"a1": []byte{0xb1}, "a2": []byte{0xb2}, "d2": []byte{0xd2}, "d2Key": testSequence(16)},
		})
	case "incomplete":
		responseBody, err = wire.Marshal(acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, wire.Message{
			"tickets": wire.Message{"a1": []byte{0xb1}, "a2": []byte{0xb2}, "d2": []byte{0xd2}, "d2Key": []byte{1}},
		})
	case "unusual":
		errorInfo["errCode"] = uint64(140022011)
		responseBody, err = wire.Marshal(acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, wire.Message{
			"secProtect": wire.Message{"unusualDeviceCheckSig": []byte{0x75, 0x73}},
		})
	case "failure":
		errorInfo = wire.Message{"errCode": uint64(123456), "strTipsTitle": "rejected", "strTipsContent": "try again"}
		responseBody = []byte{}
	default:
		s.t.Fatalf("unknown renewal test mode %q", s.mode)
	}
	if err != nil {
		s.t.Fatal(err)
	}
	responseCommon, err := wire.Marshal(acidifyschemas.LoginNTLoginCommonSchema, wire.Message{
		"head": wire.Message{
			"errorInfo": errorInfo,
			"cookie":    wire.Message{"cookieContent": "fresh-cookie"},
		},
		"body": responseBody,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	encrypted, err := aesgcm.EncryptWithIV(responseCommon, s.sessionKey, testSequence(12))
	if err != nil {
		s.t.Fatal(err)
	}
	response, err := wire.Marshal(acidifyschemas.LoginNTLoginForwardRequestSchema, wire.Message{
		"sessionTicket": s.sessionTicket, "buffer": encrypted, "type": uint32(1),
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return system.SsoResponse{Command: commandNTEasyLogin, Response: response}
}

func prepareRenewal(t *testing.T, mode string) (*loginHarness, *renewalServer) {
	t.Helper()
	h := newLoginHarness(t)
	h.client.Session.WLoginSigs.A1 = []byte{0xa1}
	cookie := "old-cookie"
	h.client.Session.State.Cookie = &cookie
	pair, err := ecdh.FromSecret(ecdh.Prime256V1, []byte{0, 0, 0, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	h.client.keyExchanger, err = tlv.NewKeyExchangeWithKeyPair(pair)
	if err != nil {
		t.Fatal(err)
	}
	server := newRenewalServer(t, h.client, mode)
	h.transport.handler = server.handle
	return h, server
}

func TestRenewSessionRealKeyExchangeAndTicketCommit(t *testing.T) {
	h, server := prepareRenewal(t, "success")
	events := []string{}
	h.transport.events = &events
	h.client.onUpdate = func(*android.SessionStore) { events = append(events, "update") }
	if err := h.client.RenewSession(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(server.sawCommands, []string{commandKeyExchange, commandNTEasyLogin}) {
		t.Fatalf("renewal commands = %v", server.sawCommands)
	}
	if h.transport.reconnectCalls != 1 || h.transport.onlineCalls != 1 || !reflect.DeepEqual(events, []string{"update", "online"}) {
		t.Fatalf("renewal lifecycle = reconnect %d online %d events %v", h.transport.reconnectCalls, h.transport.onlineCalls, events)
	}
	sigs := h.client.Session.WLoginSigs
	if !bytes.Equal(sigs.A1, []byte{0xb1}) || !bytes.Equal(sigs.A2, []byte{0xb2}) ||
		!bytes.Equal(sigs.D2, []byte{0xd2}) || !bytes.Equal(sigs.D2Key, testSequence(16)) {
		t.Fatalf("renewed credentials = %#v", sigs)
	}
	exchange := h.client.Session.State.KeyExchangeSession
	if exchange == nil || !bytes.Equal(exchange.SessionTicket, server.sessionTicket) || !bytes.Equal(exchange.SessionKey, server.sessionKey) {
		t.Fatalf("key exchange state = %#v", exchange)
	}
	if h.client.Session.State.Cookie == nil || *h.client.Session.State.Cookie != "fresh-cookie" {
		t.Fatalf("renewed cookie = %#v", h.client.Session.State.Cookie)
	}
	for i, request := range h.transport.requests {
		if request.EncryptType != system.EncryptWithEmptyKey {
			t.Errorf("request %d encryption = %v", i, request.EncryptType)
		}
	}
}

func TestRenewSessionRejectedAndIncompleteResults(t *testing.T) {
	tests := []struct {
		name        string
		mode        string
		wantCode    int32
		wantTag     string
		wantUnusual []byte
		incomplete  bool
	}{
		{name: "unusual device", mode: "unusual", wantCode: 140022011, wantTag: "UnusualDevice", wantUnusual: []byte{0x75, 0x73}},
		{name: "server failure", mode: "failure", wantCode: 123456, wantTag: "rejected"},
		{name: "incomplete credentials", mode: "incomplete", incomplete: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h, _ := prepareRenewal(t, test.mode)
			err := h.client.RenewSession(context.Background())
			if test.incomplete {
				if !errors.Is(err, ErrIncompleteCredentials) {
					t.Fatalf("error = %v", err)
				}
			} else {
				var renewalErr *SessionRenewalError
				if !errors.As(err, &renewalErr) || renewalErr.Code != test.wantCode || renewalErr.Tag != test.wantTag ||
					!bytes.Equal(renewalErr.UnusualSig, test.wantUnusual) {
					t.Fatalf("error = %#v", err)
				}
			}
			if !bytes.Equal(h.client.Session.WLoginSigs.A1, []byte{0xa1}) || h.transport.onlineCalls != 0 {
				t.Fatal("rejected renewal changed credentials or went online")
			}
			if h.client.Session.State.KeyExchangeSession == nil {
				t.Fatal("successful key exchange was not retained")
			}
		})
	}
}

func TestRenewSessionMissingA1AndTransportFailure(t *testing.T) {
	t.Run("missing A1", func(t *testing.T) {
		h := newLoginHarness(t)
		err := h.client.RenewSession(context.Background())
		var renewalErr *SessionRenewalError
		if !errors.As(err, &renewalErr) || renewalErr.Code != -1 || renewalErr.Tag != "MissingA1" || h.transport.reconnectCalls != 0 {
			t.Fatalf("error = %#v, reconnects = %d", err, h.transport.reconnectCalls)
		}
	})
	t.Run("transport", func(t *testing.T) {
		h, _ := prepareRenewal(t, "success")
		sentinel := errors.New("reconnect failed")
		h.transport.reconnectErr = sentinel
		if err := h.client.RenewSession(context.Background()); !errors.Is(err, sentinel) || len(h.transport.requests) != 0 {
			t.Fatalf("error = %v, requests = %d", err, len(h.transport.requests))
		}
	})
	t.Run("transport skipped authentication", func(t *testing.T) {
		h, _ := prepareRenewal(t, "success")
		h.transport.skipPrepare = true
		if err := h.client.RenewSession(context.Background()); !errors.Is(err, ErrAuthenticationNotPerformed) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestNTLoginPlatformMapping(t *testing.T) {
	for osName, want := range map[string]int32{"Android": 2, "android": 2, "Harmony": 8, "other": 0} {
		if got := ntLoginPlatform(osName); got != want {
			t.Errorf("platform %q = %d, want %d", osName, got, want)
		}
	}
}
