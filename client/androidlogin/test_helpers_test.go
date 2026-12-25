package androidlogin

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/common/android"
	androidsign "github.com/wzaidev/gooq/common/sign/android"
	"github.com/wzaidev/gooq/crypto/ecdh"
	"github.com/wzaidev/gooq/crypto/tea"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/protocol/tlv"
	"github.com/wzaidev/gooq/wire"
)

type providerCall struct {
	kind    string
	uin     int64
	command string
	data    string
	buffer  []byte
	guid    string
	seq     int32
	version string
	qua     string
	ver     string
}

type fakeSignProvider struct {
	calls      []providerCall
	energyErr  error
	debugErr   error
	signErr    error
	signResult *androidsign.SignResult
}

func (p *fakeSignProvider) Sign(_ context.Context, uin int64, cmd string, buffer []byte, guid string, seq int32, version, qua string) (*androidsign.SignResult, error) {
	p.calls = append(p.calls, providerCall{kind: "sign", uin: uin, command: cmd, buffer: cloneBytes(buffer), guid: guid, seq: seq, version: version, qua: qua})
	if p.signErr != nil {
		return nil, p.signErr
	}
	if p.signResult != nil {
		return p.signResult, nil
	}
	return &androidsign.SignResult{Sign: []byte{1}, Token: []byte{2}, Extra: []byte{3}}, nil
}

func (p *fakeSignProvider) Energy(_ context.Context, uin int64, data, guid, ver, version, qua string) ([]byte, error) {
	p.calls = append(p.calls, providerCall{kind: "energy", uin: uin, data: data, guid: guid, ver: ver, version: version, qua: qua})
	if p.energyErr != nil {
		return nil, p.energyErr
	}
	return []byte("energy-" + data), nil
}

func (p *fakeSignProvider) GetDebugXwid(_ context.Context, uin int64, data, guid, version, qua string) ([]byte, error) {
	p.calls = append(p.calls, providerCall{kind: "debug", uin: uin, data: data, guid: guid, version: version, qua: qua})
	if p.debugErr != nil {
		return nil, p.debugErr
	}
	return []byte("debug-" + data), nil
}

type fakeTransport struct {
	mu             sync.Mutex
	requests       []system.PacketRequest
	handler        func(system.PacketRequest) (system.SsoResponse, error)
	currentInner   []byte
	onlineCalls    int
	reconnectCalls int
	onlineErr      error
	reconnectErr   error
	skipPrepare    bool
	events         *[]string
}

func (f *fakeTransport) GoOnline(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.onlineCalls++
	if f.events != nil {
		*f.events = append(*f.events, "online")
	}
	return f.onlineErr
}

func (f *fakeTransport) ReconnectAndAuthenticate(ctx context.Context, prepare func(context.Context) error) error {
	f.reconnectCalls++
	if f.reconnectErr != nil {
		return f.reconnectErr
	}
	if f.skipPrepare {
		return nil
	}
	if err := prepare(ctx); err != nil {
		return err
	}
	return f.GoOnline(ctx)
}

func (f *fakeTransport) sendPacket(request system.PacketRequest) (system.SsoResponse, error) {
	f.mu.Lock()
	request.Payload = cloneBytes(request.Payload)
	f.requests = append(f.requests, request)
	f.mu.Unlock()
	if f.handler == nil {
		return system.SsoResponse{}, errors.New("fake transport: no response handler")
	}
	return f.handler(request)
}

func loginOuterResponse(inner []byte) system.SsoResponse {
	payload := []byte{2}
	payload = append(payload, make([]byte, 15)...)
	payload = append(payload, 0xaa, 3)
	return system.SsoResponse{Command: commandWtLogin, Response: payload, RetCode: 0}
}

type loginHarness struct {
	client    *Client
	transport *fakeTransport
	signer    *fakeSignProvider
	plaintext map[int16][][]byte
	keys      map[int16][]byte
}

func fixedWtLogin(t *testing.T) *tlv.WtLogin {
	t.Helper()
	pair, err := ecdh.FromSecret(ecdh.Secp192K1, []byte{0, 0, 0, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	login, err := tlv.NewWtLoginWithKeyPair(wtLoginCommand, pair)
	if err != nil {
		t.Fatal(err)
	}
	return login
}

func newLoginHarness(t *testing.T, optionSets ...Options) *loginHarness {
	t.Helper()
	transport := &fakeTransport{}
	signer := &fakeSignProvider{}
	session := &android.SessionStore{
		UIN: 16909060, Password: "pw", UID: "old-uid", GUID: testSequence(16),
		AndroidID: "android-id", QIMEI: "qimei", DeviceName: "dev",
		WLoginSigs: android.WLoginSigs{
			TGTGTKey: testSequence(16), D2Key: make([]byte, 16), A1Key: make([]byte, 16),
			PSKey: map[string]string{"old": "old"},
		},
	}
	app := android.AppInfo{
		OS: "Android", VendorOS: "android", QUA: "qua", CurrentVersion: "current", PTVersion: "pt",
		SSOVersion: 22, PackageName: "pkg", APKSignatureMD5: []byte{0xa0, 0xa1, 0xa2, 0xa3},
		SDKInfo: android.WTLoginSDKInfo{SDKVersion: "sdk", MiscBitmap: 0x45464748, SubSigMap: 0x51525354, MainSigMap: 0x41424344},
		AppID:   0x11121314, SubAppID: 0x21222324, AppClientVersion: 0x31323334,
	}
	options := Options{}
	if len(optionSets) != 0 {
		options = optionSets[0]
	}
	client, err := New(context.Background(), app, session, signer, options)
	if err != nil {
		t.Fatal(err)
	}
	client.control = transport
	client.Dispatcher = service.NewDispatcher(packetSenderAdapter{transport}, client.sign, service.WithSequenceAllocator(service.NewSequenceAllocator(0x12345)))
	client.random = bytes.NewReader(testSequence(4096))
	client.now = func() int64 { return 0x55667788 }
	client.pow548 = func() ([]byte, error) { return []byte{0x54, 0x48}, nil }
	h := &loginHarness{client: client, transport: transport, signer: signer, plaintext: make(map[int16][][]byte), keys: make(map[int16][]byte)}
	for _, command := range []int16{tlv.LoginAndroidTgtgt, tlv.LoginCaptchaTicket, tlv.LoginFetchSMSCode, tlv.LoginSubmitSMSCode} {
		op, err := client.operation(command)
		if err != nil {
			t.Fatal(err)
		}
		op.wt = fixedWtLogin(t)
		command := command
		op.wt.Encrypt = func(plain, key []byte) ([]byte, error) {
			h.plaintext[command] = append(h.plaintext[command], cloneBytes(plain))
			h.keys[command] = cloneBytes(key)
			return tea.Encrypt(plain, key)
		}
		op.wt.Decrypt = func(_, _ []byte) ([]byte, error) {
			if transport.currentInner == nil {
				return nil, errors.New("fake transport: no current inner response")
			}
			return cloneBytes(transport.currentInner), nil
		}
	}
	return h
}

// packetSenderAdapter adapts the fake's request recorder to service.PacketSender
// without weakening the production transport interface.
type packetSenderAdapter struct{ fake *fakeTransport }

func (a packetSenderAdapter) SendPacket(_ context.Context, request system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
	return a.fake.sendPacket(request)
}

func (h *loginHarness) queueLogin(inner ...[]byte) {
	index := 0
	h.transport.handler = func(system.PacketRequest) (system.SsoResponse, error) {
		if index >= len(inner) {
			return system.SsoResponse{}, errors.New("fake transport: unexpected login request")
		}
		h.transport.currentInner = inner[index]
		index++
		return loginOuterResponse(h.transport.currentInner), nil
	}
}

func testSequence(size int) []byte {
	result := make([]byte, size)
	for i := range result {
		result[i] = byte(i)
	}
	return result
}

func testPack(records ...[]byte) []byte {
	var out binaryio.Writer
	out.U16(uint16(len(records)))
	for _, record := range records {
		_, _ = out.Write(record)
	}
	return out.Bytes()
}

func testRecord(tag uint16, value []byte) []byte {
	var out binaryio.Writer
	out.U16(tag)
	out.U16(uint16(len(value)))
	_, _ = out.Write(value)
	return out.Bytes()
}

func loginRequestPlain(command int16, records ...[]byte) []byte {
	var out binaryio.Writer
	out.U16(uint16(command))
	_, _ = out.Write(testPack(records...))
	return out.Bytes()
}

func loginInner(command int16, state byte, records ...[]byte) []byte {
	var out binaryio.Writer
	out.U16(uint16(command))
	out.U8(state)
	_, _ = out.Write(testPack(records...))
	return out.Bytes()
}

func error146(code int32, tag, message string) []byte {
	var out binaryio.Writer
	out.I32(code)
	_ = out.WriteString(tag, binaryio.U16)
	_ = out.WriteString(message, binaryio.U16)
	return out.Bytes()
}

func smsTLV178(country, phone string) []byte {
	var out binaryio.Writer
	_ = out.WriteString(country, binaryio.U16)
	_ = out.WriteString(phone, binaryio.U16)
	return out.Bytes()
}

func fullPasswordSuccess(t *testing.T, client *Client, internalCommand int16) []byte {
	t.Helper()
	uidBody, err := wire.Marshal(acidifyschemas.SystemAndroidThirdPartyLoginResponseSchema, wire.Message{
		"commonInfo": wire.Message{"rspNT": wire.Message{"uid": "new-uid"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var pskeys binaryio.Writer
	pskeys.U16(2)
	for _, entry := range [][3]string{{"qzone.qq.com", "qzone-key", "qzone-pt4"}, {"mail.qq.com", "mail-key", "mail-pt4"}} {
		_ = pskeys.WriteString(entry[0], binaryio.U16)
		_ = pskeys.WriteString(entry[1], binaryio.U16)
		_ = pskeys.WriteString(entry[2], binaryio.U16)
	}
	internal := testPack(
		testRecord(0x103, []byte{0x03}), testRecord(0x143, []byte{0xd2}), testRecord(0x108, []byte{0x08}),
		testRecord(0x10a, []byte{0xa2}), testRecord(0x10c, []byte{0x0c}), testRecord(0x10d, []byte{0x0d}),
		testRecord(0x10e, []byte{0x0e}), testRecord(0x114, []byte{0x14}), testRecord(0x120, []byte{0x20}),
		testRecord(0x133, []byte{0x33}), testRecord(0x134, []byte{0x34}), testRecord(0x305, testSequence(16)),
		testRecord(0x106, []byte{0xa1}), testRecord(0x16a, []byte{0x6a}), testRecord(0x16d, []byte{0x6d}),
		testRecord(0x512, pskeys.Bytes()), testRecord(0x543, uidBody),
	)
	client.sessionMu.RLock()
	key := cloneBytes(client.Session.WLoginSigs.TGTGTKey)
	client.sessionMu.RUnlock()
	encrypted, err := tea.Encrypt(internal, key)
	if err != nil {
		t.Fatal(err)
	}
	return loginInner(internalCommand, 0, testRecord(0x119, encrypted))
}

func orderedTags(t *testing.T, plaintext []byte) (int16, []uint16, map[uint16][]byte) {
	t.Helper()
	if len(plaintext) < 4 {
		t.Fatalf("short login plaintext %x", plaintext)
	}
	command := int16(binary.BigEndian.Uint16(plaintext[:2]))
	reader := binaryio.NewReader(plaintext[2:])
	count := int(reader.U16())
	tags := make([]uint16, 0, count)
	values := make(map[uint16][]byte, count)
	for i := 0; i < count; i++ {
		tag := reader.U16()
		length := int(reader.U16())
		value := reader.Bytes(length)
		tags = append(tags, tag)
		values[tag] = value
	}
	if err := reader.Err(); err != nil {
		t.Fatal(err)
	}
	return command, tags, values
}

func requireTags(t *testing.T, got, want []uint16) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("TLV order = %x, want %x", got, want)
	}
}
