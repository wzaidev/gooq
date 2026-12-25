package login

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/crypto/aesgcm"
	"github.com/wzaidev/gooq/crypto/ecdh"
	"github.com/wzaidev/gooq/crypto/tea"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/protocol/tlv"
	"github.com/wzaidev/gooq/wire"
)

type packetHandler func(context.Context, system.PacketRequest) (system.SsoResponse, error)

type fakePacketSender struct {
	t       *testing.T
	handler packetHandler
	calls   []system.PacketRequest
}

func (f *fakePacketSender) SendPacket(ctx context.Context, request system.PacketRequest, timeout ...time.Duration) (system.SsoResponse, error) {
	f.t.Helper()
	if request.EncryptType != system.EncryptWithEmptyKey || request.RequestType != system.RequestD2Auth || request.SsoReservedMsgType != 32 {
		f.t.Fatalf("login metadata = %+v", request)
	}
	if len(timeout) != 1 || timeout[0] != service.DefaultTimeout {
		f.t.Fatalf("timeout = %v", timeout)
	}
	request.Payload = append([]byte(nil), request.Payload...)
	f.calls = append(f.calls, request)
	return f.handler(ctx, request)
}

func testTLV(t *testing.T, records ...any) []byte {
	t.Helper()
	builder := &tlv.TlvBuilder{}
	if len(records)%2 != 0 {
		t.Fatal("odd TLV arguments")
	}
	for index := 0; index < len(records); index += 2 {
		builder.Add(records[index].(uint16), records[index+1].([]byte))
	}
	pack, err := builder.Build()
	if err != nil {
		t.Fatal(err)
	}
	return pack
}

func wtResponse(t *testing.T, key, inner []byte) []byte {
	t.Helper()
	encrypted, err := tea.Encrypt(inner, key)
	if err != nil {
		t.Fatal(err)
	}
	response := append([]byte{2}, make([]byte, 15)...)
	response = append(response, encrypted...)
	return append(response, 3)
}

func transEmpResponse(code2D []byte) []byte {
	response := make([]byte, 54)
	return append(response, code2D...)
}

func fetchCode2D(t *testing.T) []byte {
	t.Helper()
	d1, err := wire.Marshal(acidifyschemas.LoginTlvQRCodeBodyD1RespSchema, wire.Message{"qrCodeUrl": "url", "qrCodeString": "qr-string"})
	if err != nil {
		t.Fatal(err)
	}
	pack := testTLV(t, uint16(0xd1), d1, uint16(0x17), []byte{0x89, 0x50})
	response := []byte{0, 0, 2, 0xaa, 0xbb}
	return append(response, pack...)
}

func queryCode2D(t *testing.T, state byte, uin uint32) []byte {
	if state != 0 {
		return []byte{state}
	}
	pack := testTLV(t, uint16(0x1e), bytes.Repeat([]byte{5}, 16), uint16(0x18), []byte{1}, uint16(0x19), []byte{7})
	response := make([]byte, 13)
	response[0] = state
	binary.BigEndian.PutUint32(response[5:9], uin)
	return append(response, pack...)
}

func pcLoginInner(t *testing.T, tgtgt []byte) []byte {
	t.Helper()
	uid, err := wire.Marshal(acidifyschemas.LoginTlvBody543Schema, wire.Message{
		"layer1": wire.Message{"layer2": wire.Message{"uid": "uid"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tickets := testTickets()
	internal := testTLV(t,
		uint16(0x305), tickets.D2Key, uint16(0x543), uid, uint16(0x10a), tickets.A2,
		uint16(0x143), tickets.D2, uint16(0x106), tickets.A1,
	)
	encrypted, err := tea.Encrypt(internal, tgtgt)
	if err != nil {
		t.Fatal(err)
	}
	pack := testTLV(t, uint16(0x119), encrypted)
	var writer binaryio.Writer
	writer.U16(9)
	writer.U8(0)
	_, _ = writer.Write(pack)
	return writer.Bytes()
}

func useTestTEA(services *Services, key []byte) {
	for _, codec := range []*tlv.WtLogin{services.fetchQRCode.Codec, services.queryQRCode.Codec, services.pcLogin.Codec} {
		codec.Encrypt = func(plain, _ []byte) ([]byte, error) { return tea.Encrypt(plain, key) }
		codec.Decrypt = func(ciphertext, _ []byte) ([]byte, error) { return tea.Decrypt(ciphertext, key) }
	}
}

func TestQRCodeServicesThroughFakeTransportWithRealTEA(t *testing.T) {
	session := testSession(t)
	key := bytes.Repeat([]byte{0x42}, 16)
	queryCount := 0
	sender := &fakePacketSender{t: t}
	sender.handler = func(_ context.Context, request system.PacketRequest) (system.SsoResponse, error) {
		var inner []byte
		switch request.Command {
		case CommandTransEmp:
			queryCount++
			switch queryCount {
			case 1:
				inner = transEmpResponse(fetchCode2D(t))
			case 2:
				inner = transEmpResponse(queryCode2D(t, byte(QRCodeWaitingForScan), 0))
			case 3:
				inner = transEmpResponse(queryCode2D(t, 0, 12345))
			default:
				return system.SsoResponse{}, errors.New("unexpected extra trans_emp request")
			}
		case CommandWtLogin:
			inner = pcLoginInner(t, session.TGTGT)
		default:
			return system.SsoResponse{}, errors.New("unexpected command " + request.Command)
		}
		return system.SsoResponse{Response: wtResponse(t, key, inner)}, nil
	}
	dispatcher := service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility(), service.WithSequenceAllocator(service.NewSequenceAllocator(100)))
	services, err := NewServices(dispatcher, common.AppInfoLinux46494, session)
	if err != nil {
		t.Fatal(err)
	}
	useTestTEA(services, key)
	order := []string{}
	client, err := NewWithConfig(Config{
		AppInfo: common.AppInfoLinux46494, Session: session, Operations: services,
		Online: func(context.Context) error { order = append(order, "online"); return nil },
		Sleep:  func(context.Context, time.Duration) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.QRCodeLogin(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(sender.calls) != 4 || !reflectDeepEqual(order, []string{"online"}) {
		t.Fatalf("calls=%d order=%v", len(sender.calls), order)
	}
	if session.UIN != 12345 || session.UID != "uid" || !bytes.Equal(session.A2, testTickets().A2) || !bytes.Equal(session.D2Key, testTickets().D2Key) {
		t.Fatalf("real-codec login did not commit credentials: %+v", session)
	}
}

func makeNTResponse(t *testing.T, key []byte, errorInfo wire.Message, bodySchema *wire.Schema, body wire.Message, cookie string) []byte {
	t.Helper()
	encodedBody, err := wire.Marshal(bodySchema, body)
	if err != nil {
		t.Fatal(err)
	}
	head := wire.Message{"cookie": wire.Message{"cookieContent": cookie}}
	if errorInfo != nil {
		head["errorInfo"] = errorInfo
	}
	commonBody, err := wire.Marshal(acidifyschemas.LoginNTLoginCommonSchema, wire.Message{"head": head, "body": encodedBody})
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := aesgcm.Encrypt(commonBody, key)
	if err != nil {
		t.Fatal(err)
	}
	forward, err := wire.Marshal(acidifyschemas.LoginNTLoginForwardRequestSchema, wire.Message{"buffer": encrypted, "type": uint32(1)})
	if err != nil {
		t.Fatal(err)
	}
	return forward
}

func TestNTLoginServicesAllResultsWithRealAESGCM(t *testing.T) {
	tickets := testTickets()
	ticketMessage := wire.Message{"a1": tickets.A1, "a2": tickets.A2, "d2": tickets.D2, "d2Key": tickets.D2Key}
	for _, test := range []struct {
		name           string
		unusualService bool
		errorInfo      wire.Message
		bodySchema     *wire.Schema
		body           wire.Message
		kind           NTLoginResultKind
	}{
		{"easy success", false, nil, acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, wire.Message{"tickets": ticketMessage}, NTLoginSuccess},
		{"easy unusual", false, wire.Message{"errCode": NTLoginUnusualDevice}, acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, wire.Message{"secProtect": wire.Message{"unusualDeviceCheckSig": []byte{8}}}, NTLoginUnusual},
		{"easy unusual without sig is failure", false, wire.Message{"errCode": NTLoginUnusualDevice}, acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, wire.Message{}, NTLoginFailure},
		{"easy failure", false, wire.Message{"errCode": uint64(9), "strTipsTitle": "t", "strTipsContent": "m"}, acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, wire.Message{}, NTLoginFailure},
		{"unusual success", true, nil, acidifyschemas.LoginNTLoginEasyLoginUnusualDeviceRspBodySchema, wire.Message{"tickets": ticketMessage}, NTLoginSuccess},
		{"unusual failure", true, wire.Message{"errCode": uint64(10)}, acidifyschemas.LoginNTLoginEasyLoginUnusualDeviceRspBodySchema, wire.Message{}, NTLoginFailure},
	} {
		t.Run(test.name, func(t *testing.T) {
			session := testSession(t)
			session.UIN = 12345
			session.EncryptedA1 = []byte{1}
			session.KeySig = []byte{10}
			session.ExchangeKey = bytes.Repeat([]byte{11}, 16)
			sender := &fakePacketSender{t: t}
			sender.handler = func(_ context.Context, request system.PacketRequest) (system.SsoResponse, error) {
				parsed, err := tlv.ParseNTLogin(request.Payload, session.ExchangeKey)
				if err != nil {
					return system.SsoResponse{}, err
				}
				body, _ := parsed.Common["body"].([]byte)
				wantBody, err := tlv.BuildNTEasyLoginBody(session.EncryptedA1)
				if test.unusualService {
					wantBody, err = tlv.BuildNTUnusualEasyLoginBody(session.EncryptedA1)
				}
				if err != nil || !bytes.Equal(body, wantBody) {
					t.Fatalf("NT request body = %x, want %x (%v)", body, wantBody, err)
				}
				return system.SsoResponse{Response: makeNTResponse(t, session.ExchangeKey, test.errorInfo, test.bodySchema, test.body, "new-cookie")}, nil
			}
			dispatcher := service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility())
			var result NTLoginResult
			var err error
			if test.unusualService {
				result, err = service.CallNoInput(context.Background(), dispatcher, NewUnusualEasyLoginService(common.AppInfoLinux46494, session))
			} else {
				result, err = service.CallNoInput(context.Background(), dispatcher, NewEasyLoginService(common.AppInfoLinux46494, session))
			}
			if err != nil || result.Kind != test.kind {
				t.Fatalf("result = %+v, %v", result, err)
			}
			if result.Kind == NTLoginSuccess && !bytes.Equal(result.Tickets.D2Key, tickets.D2Key) {
				t.Fatalf("tickets = %+v", result.Tickets)
			}
			if result.Kind == NTLoginUnusual && !bytes.Equal(result.UnusualSig, []byte{8}) {
				t.Fatalf("unusual sig = %x", result.UnusualSig)
			}
			if session.UnusualCookies == nil || *session.UnusualCookies != "new-cookie" {
				t.Fatalf("cookie = %v", session.UnusualCookies)
			}
		})
	}
}

func TestKeyExchangeServiceWithRealECDHAndAESGCM(t *testing.T) {
	pair, err := ecdh.FromSecret(ecdh.Prime256V1, []byte{0, 0, 0, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	serverPublic, err := hex.DecodeString("049d1423332735980edabe7e9ea451b3395b6f35250db8fc56f25889f628cbae3e8e73077914071eeebc108f4e0170057792bb17aa303af652313d17c1ac815e79")
	if err != nil {
		t.Fatal(err)
	}
	shared, err := pair.KeyExchange(serverPublic, false)
	if err != nil {
		t.Fatal(err)
	}
	session := testSession(t)
	session.UIN = 12345
	sender := &fakePacketSender{t: t}
	sender.handler = func(_ context.Context, request system.PacketRequest) (system.SsoResponse, error) {
		decoded, err := wire.Unmarshal(acidifyschemas.LoginKeyExchangeRequestSchema, request.Payload)
		if err != nil {
			return system.SsoResponse{}, err
		}
		if public, _ := decoded["publicKey"].([]byte); !bytes.Equal(public, pair.PackPublic(false)) {
			t.Fatal("wrong key-exchange public key")
		}
		secret, err := wire.Marshal(acidifyschemas.LoginKeyExchangeResponseSecretSchema, wire.Message{
			"sessionKey": bytes.Repeat([]byte{1}, 16), "sessionTicket": []byte{2}, "expiration": uint32(99),
		})
		if err != nil {
			return system.SsoResponse{}, err
		}
		encrypted, err := aesgcm.Encrypt(secret, shared)
		if err != nil {
			return system.SsoResponse{}, err
		}
		response, err := wire.Marshal(acidifyschemas.LoginKeyExchangeResponseSchema, wire.Message{"publicKey": serverPublic, "secret": encrypted})
		return system.SsoResponse{Response: response}, err
	}
	dispatcher := service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility())
	svc, err := NewKeyExchangeService(common.AppInfoLinux46494, session)
	if err != nil {
		t.Fatal(err)
	}
	svc.Codec, err = tlv.NewKeyExchangeWithKeyPair(pair)
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Unix(1234, 0) }
	result, err := service.CallNoInput(context.Background(), dispatcher, svc)
	if err != nil || !bytes.Equal(result.SessionKey, bytes.Repeat([]byte{1}, 16)) || !bytes.Equal(result.SessionTicket, []byte{2}) || result.Expiration != 99 {
		t.Fatalf("key exchange = %+v, %v", result, err)
	}
}

func reflectDeepEqual(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
