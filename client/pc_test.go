package client

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/crypto/tea"
	"github.com/wzaidev/gooq/event"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/retry"
	"github.com/wzaidev/gooq/ticket"
	"github.com/wzaidev/gooq/wire"
)

func TestProfileHelpersAndDynamicParameters(t *testing.T) {
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = 10001
	session.UID = "uid"
	client, err := NewPC(context.Background(), common.AppInfoLinux46494, session, nil, PCOptions{AllowUnsignedCompatibility: true})
	if err != nil {
		t.Fatal(err)
	}
	if client.LoginClient == nil || client.Flash == nil || client.Web == nil {
		t.Fatal("PC login, FlashTransfer or web API was not assembled")
	}
	if client.Transport == nil || client.Dispatcher == nil || client.Tickets() == nil || client.Events() == nil ||
		client.friendCache == nil || client.groupCache == nil || client.mediaUploader() == nil {
		t.Fatal("PC runtime dependencies are incomplete")
	}
	if _, err := client.HighwayUploader(); err == nil {
		t.Fatal("Highway should require online configuration")
	}
	first := client.parameters(false)
	if first.Uin != 10001 || first.Uid != "uid" || first.SubAppId != common.AppInfoLinux46494.SubAppID {
		t.Fatalf("parameters = %#v", first)
	}
	if err := session.UpdateCredentials([]byte{1}, []byte{2}, []byte{3}, bytes.Repeat([]byte{4}, 16)); err != nil {
		t.Fatal(err)
	}
	second := client.parameters(false)
	if !bytes.Equal(second.A2, []byte{2}) || !bytes.Equal(second.D2, []byte{3}) || !bytes.Equal(second.D2Key, bytes.Repeat([]byte{4}, 16)) {
		t.Fatalf("updated parameters = %#v", second)
	}
	if got, err := QUA(common.AppInfoLinux46494); err != nil || got != "V1_LNX_NQ_3.2.26_46494_GW_B" {
		t.Fatalf("QUA = %q, %v", got, err)
	}
	if got, err := QUA(common.AppInfoLinux54395); err != nil || got != "V1_LNX_NQ_3.2.35_54395_GW_B" {
		t.Fatalf("Linux 54395 QUA = %q, %v", got, err)
	}
	if got, err := QUA(common.AppInfoMac52892); err != nil || got != "V1_MAC_NQ_7.0.1_52892_GW_B" {
		t.Fatalf("Mac QUA = %q, %v", got, err)
	}
	for osName, want := range map[string]int32{"LINUX": 7, "macos": 5, "Mac": 5, "Windows": 4} {
		qua, quaErr := QUA(common.AppInfo{OS: osName, CurrentVersion: "1.0-1"})
		platform, platformErr := NTLoginPlatform(common.AppInfo{OS: osName})
		if quaErr != nil || platformErr != nil || platform != want || qua == "" {
			t.Fatalf("OS %q: QUA=%q, %v; platform=%d, %v", osName, qua, quaErr, platform, platformErr)
		}
	}
	if _, err := QUA(common.AppInfo{OS: "Other"}); err == nil {
		t.Fatal("QUA accepted an unknown OS")
	}
	if _, err := NTLoginPlatform(common.AppInfo{OS: "Other"}); err == nil {
		t.Fatal("NTLoginPlatform accepted an unknown OS")
	}
}

func TestCheckedIdentityAccessorsAndDynamicSelfUIN(t *testing.T) {
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = 10001
	session.UID = "uid"
	client, err := NewPC(context.Background(), common.AppInfoLinux, session, nil, PCOptions{AllowUnsignedCompatibility: true})
	if err != nil {
		t.Fatal(err)
	}
	if uin, err := client.UIN(); err != nil || uin != 10001 {
		t.Fatalf("UIN = %d, %v", uin, err)
	}
	if uid, err := client.UID(); err != nil || uid != "uid" {
		t.Fatalf("UID = %q, %v", uid, err)
	}
	session.UIN = 0
	session.UID = ""
	if _, err := client.UIN(); err == nil {
		t.Fatal("UIN accepted zero")
	}
	if _, err := client.UID(); err == nil {
		t.Fatal("UID accepted an empty value")
	}
	if got := client.SelfUIN(); got != 0 {
		t.Fatalf("SelfUIN = %d, want dynamic zero", got)
	}
	session.UIN = 20002
	if got := client.SelfUIN(); got != 20002 {
		t.Fatalf("SelfUIN after update = %d, want 20002", got)
	}
}

func responseBody(sequence int32, payload []byte, command ...string) []byte {
	var plain binaryio.Writer
	if err := plain.Barrier(binaryio.U32Include, 0, func(head *binaryio.Writer) error {
		head.U32(uint32(sequence))
		head.I32(0)
		if err := head.WriteString("", binaryio.U32Include); err != nil {
			return err
		}
		commandName := "response"
		if len(command) != 0 {
			commandName = command[0]
		}
		if err := head.WriteString(commandName, binaryio.U32Include); err != nil {
			return err
		}
		if err := head.WriteBytes(nil, binaryio.U32Include); err != nil {
			return err
		}
		head.I32(0)
		return head.WriteBytes(nil, binaryio.U32)
	}); err != nil {
		panic(err)
	}
	if err := plain.WriteBytes(payload, binaryio.U32Include); err != nil {
		panic(err)
	}
	return plain.Bytes()
}

func writeClientResponse(conn net.Conn, protocol uint32, sequence int32, payload []byte, command ...string) error {
	var body binaryio.Writer
	body.U32(protocol)
	body.U8(byte(system.EncryptNone))
	body.U8(0)
	if err := body.WriteString("10001", binaryio.U32Include); err != nil {
		return err
	}
	_, _ = body.Write(responseBody(sequence, payload, command...))
	var frame binaryio.Writer
	if err := frame.WriteBytes(body.Bytes(), binaryio.U32Include); err != nil {
		return err
	}
	_, err := conn.Write(frame.Bytes())
	return err
}

type rewriteTransport struct{ target *url.URL }

func (t rewriteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.URL.Scheme = t.target.Scheme
	clone.URL.Host = t.target.Host
	clone.Host = t.target.Host
	return http.DefaultTransport.RoundTrip(clone)
}

func TestPCClientOnlineHeartbeatOffline(t *testing.T) {
	ticketServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "skey=abc; Domain=.qq.com; Path=/")
		w.WriteHeader(http.StatusFound)
	}))
	defer ticketServer.Close()
	ticketURL, _ := url.Parse(ticketServer.URL)
	events := make(chan event.Event, 4)
	servers := make(chan net.Conn, 1)
	config := system.TransportConfig{
		RequestTimeout: time.Second,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			client, server := net.Pipe()
			select {
			case servers <- server:
				return client, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{AllowUnsignedCompatibility: true,
		Transport: config,
		OnEvent:   func(value event.Event) { events <- value },
		TicketConfig: &ticket.ManagerConfig{
			HTTPClient: &http.Client{Transport: rewriteTransport{target: ticketURL}},
			Retry:      retry.Policy{MaxAttempts: 5, InitialDelay: 0, MaxDelay: 0, Multiplier: 2, JitterRatio: 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	client.Session.UIN = 10001
	client.Session.UID = "uid"
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	var server net.Conn
	select {
	case server = <-servers:
	case <-time.After(time.Second):
		t.Fatal("client did not dial")
	}
	commands := make(chan string, 16)
	serverErr := make(chan error, 1)
	go func() {
		for {
			frame, err := binaryio.ReadFrame(server, system.DefaultMaxFrame)
			if err != nil {
				serverErr <- nil
				return
			}
			raw := binaryio.NewReader(frame)
			protocol := raw.U32()
			_ = raw.Byte()
			var sequence int32
			var plain []byte
			if protocol == 12 {
				_ = raw.PrefixedBytes(binaryio.U32Include)
				_ = raw.Byte()
				_ = raw.PrefixedString(binaryio.U32Include)
				encrypted := raw.Rest()
				key := make([]byte, 16)
				plain, err = tea.Decrypt(encrypted, key)
				if err != nil {
					serverErr <- err
					return
				}
				if len(plain) < 8 {
					serverErr <- io.ErrUnexpectedEOF
					return
				}
				sequence = int32(binary.BigEndian.Uint32(plain[4:8]))
			} else {
				sequence = int32(raw.U32())
				_ = raw.Byte()
				_ = raw.PrefixedString(binaryio.U32Include)
				plain = raw.Rest()
			}
			payload := []byte(nil)
			switch {
			case bytes.Contains(plain, []byte(system.CommandBotOnline)):
				commands <- "online"
				payload = append([]byte{0x12, 0x10}, []byte("register success")...)
			case bytes.Contains(plain, []byte(system.CommandBotOffline)):
				commands <- "offline"
				payload = append([]byte{0x12, 0x10}, []byte("register success")...)
			case bytes.Contains(plain, []byte(service.OIDBCommand(0x102a, 1))):
				commands <- "clientKey"
				body, err := wire.Marshal(acidifyschemas.OidbFetchClientKeyRespSchema, wire.Message{"clientKey": "client-key", "expireTime": int64(86400)})
				if err != nil {
					serverErr <- err
					return
				}
				payload, err = service.EncodeOIDBEnvelope(0x102a, 1, body, false)
				if err != nil {
					serverErr <- err
					return
				}
			case bytes.Contains(plain, []byte(systemservice.CommandFetchHighwayInfo)):
				commands <- "highway"
				payload, err = wire.Marshal(acidifyschemas.MessageMediaFetchHighwayInfoRespSchema, wire.Message{
					"respBody": wire.Message{
						"sigSession": []byte{1, 2}, "sessionKey": []byte{3},
						"addrs": []wire.Message{{
							"serviceType": int32(1),
							"addrs":       []wire.Message{{"type": int32(0), "ip": uint32(0x0100007f), "port": int32(8080), "area": int32(0)}},
						}},
					},
				})
				if err != nil {
					serverErr <- err
					return
				}
			case bytes.Contains(plain, []byte(system.CommandAlive)):
				commands <- "alive"
			}
			if err := writeClientResponse(server, protocol, sequence, payload); err != nil {
				serverErr <- err
				return
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Online(ctx); err != nil {
		t.Fatal(err)
	}
	if !client.IsLoggedIn() {
		t.Fatal("client is not marked online after completeOnline")
	}
	kickPayload, err := wire.Marshal(acidifyschemas.SystemKickNTSchema, wire.Message{"title": "Kicked", "tip": "reason"})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeClientResponse(server, 12, 701, kickPayload, event.CommandKickNT); err != nil {
		t.Fatal(err)
	}
	select {
	case value := <-events:
		if offline, ok := value.(event.BotOfflineEvent); !ok || offline.Reason != "Kicked: reason" {
			t.Fatalf("event = %#v", value)
		}
	case <-time.After(time.Second):
		t.Fatal("KickNT was not emitted")
	}
	if err := client.Offline(ctx); err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for len(commands) > 0 {
		seen[<-commands]++
	}
	for _, command := range []string{"online", "clientKey", "highway", "alive"} {
		if seen[command] == 0 {
			t.Errorf("missing %s request (seen=%v)", command, seen)
		}
	}
	if seen["offline"] != 1 {
		t.Fatalf("forced offline passive UnRegister count = %d, seen=%v", seen["offline"], seen)
	}
	uploader, err := client.HighwayUploader()
	if err != nil {
		t.Fatal(err)
	}
	if uploader.Host != "127.0.0.1" || uploader.Port != 8080 || !bytes.Equal(uploader.SigSession, []byte{1, 2}) {
		t.Fatalf("Highway configuration = %#v", uploader)
	}
	if skey, err := client.Tickets().GetSKey(context.Background()); err != nil || skey != "abc" {
		t.Fatalf("SKey = %q, %v", skey, err)
	}
	if client.Transport.State() != system.TransportClosed || client.IsLoggedIn() {
		t.Fatalf("state = %v, loggedIn = %v", client.Transport.State(), client.IsLoggedIn())
	}
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
}
