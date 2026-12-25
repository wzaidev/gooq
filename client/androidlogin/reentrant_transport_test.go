package androidlogin

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/common/android"
	"github.com/wzaidev/gooq/crypto/ecdh"
	"github.com/wzaidev/gooq/crypto/tea"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/protocol/tlv"
)

func TestRenewSessionReentrantCloseWithRealTransport(t *testing.T) {
	serverConnections := make(chan net.Conn, 1)
	h := newLoginHarness(t, Options{Transport: system.TransportConfig{
		RequestTimeout: time.Second,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			client, server := net.Pipe()
			select {
			case serverConnections <- server:
				return client, nil
			case <-ctx.Done():
				_ = client.Close()
				_ = server.Close()
				return nil, ctx.Err()
			}
		},
	}})
	h.client.Session.WLoginSigs.A1 = []byte{0xa1}
	pair, err := ecdh.FromSecret(ecdh.Prime256V1, []byte{0, 0, 0, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	h.client.keyExchanger, err = tlv.NewKeyExchangeWithKeyPair(pair)
	if err != nil {
		t.Fatal(err)
	}
	renewalServer := newRenewalServer(t, h.client, "success")
	h.client.control = h.client.Transport
	h.client.Dispatcher = service.NewDispatcher(h.client.Transport, h.client.sign,
		service.WithSequenceAllocator(service.NewSequenceAllocator(0x12345)))
	closeDone := make(chan error, 1)
	h.client.onUpdate = func(*android.SessionStore) {
		closeDone <- h.client.Close(context.Background())
	}
	renewalDone := make(chan error, 1)
	go func() { renewalDone <- h.client.RenewSession(context.Background()) }()

	var serverConn net.Conn
	select {
	case serverConn = <-serverConnections:
	case <-time.After(3 * time.Second):
		t.Fatal("real transport did not dial the local pipe")
	}
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		serveRenewalPipe(t, serverConn, renewalServer)
	}()
	defer func() {
		_ = serverConn.Close()
		select {
		case <-serverDone:
		case <-time.After(3 * time.Second):
			t.Error("local renewal server did not stop")
		}
	}()

	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("reentrant Close: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("real RenewSession deadlocked in OnSessionUpdated -> Client.Close -> Transport.Close")
	}
	select {
	case <-renewalDone:
		// Closing from the update callback intentionally aborts the subsequent
		// online stage. The assertion here is that prepare and Close both return.
	case <-time.After(3 * time.Second):
		t.Fatal("real RenewSession did not return after reentrant Close")
	}
	if len(renewalServer.sawCommands) != 2 || renewalServer.sawCommands[0] != commandKeyExchange || renewalServer.sawCommands[1] != commandNTEasyLogin {
		t.Fatalf("real renewal commands = %v", renewalServer.sawCommands)
	}
	if got := h.client.Session.WLoginSigs.A2; len(got) != 1 || got[0] != 0xb2 {
		t.Fatalf("credentials were not committed before update/Close: %x", got)
	}
}

func serveRenewalPipe(t *testing.T, conn net.Conn, renewalServer *renewalServer) {
	t.Helper()
	for {
		frame, err := binaryio.ReadFrame(conn, system.DefaultMaxFrame)
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) && !errors.Is(err, io.ErrClosedPipe) {
				return
			}
			return
		}
		decoded, err := decodeRenewalRequest(frame)
		if err != nil {
			t.Errorf("decode local request frame: %v", err)
			return
		}
		result, handleErr := renewalServer.handle(system.PacketRequest{
			Command: decoded.Command, Sequence: decoded.Sequence, Payload: decoded.Response,
		})
		if handleErr != nil {
			t.Error(handleErr)
			return
		}
		packet := makeRenewalResponsePacket(t, decoded.Sequence, result.Command, result.Response)
		var framed binaryio.Writer
		if err := framed.Barrier(binaryio.U32Include, 0, func(w *binaryio.Writer) error {
			_, err := w.Write(packet)
			return err
		}); err != nil {
			t.Error(err)
			return
		}
		if _, err := conn.Write(framed.Bytes()); err != nil {
			return
		}
	}
}

func decodeRenewalRequest(frame []byte) (system.SsoResponse, error) {
	outer := binaryio.NewReader(frame)
	if protocol := outer.U32(); protocol != 12 {
		return system.SsoResponse{}, errors.New("local server: unexpected protocol")
	}
	if authFlag := outer.Byte(); system.EncryptType(authFlag) != system.EncryptWithEmptyKey {
		return system.SsoResponse{}, errors.New("local server: unexpected auth flag")
	}
	_ = outer.PrefixedBytes(binaryio.U32Include) // empty D2
	_ = outer.Byte()
	_ = outer.PrefixedString(binaryio.U32Include) // UIN
	if err := outer.Err(); err != nil {
		return system.SsoResponse{}, err
	}
	plain, err := tea.Decrypt(outer.Rest(), make([]byte, 16))
	if err != nil {
		return system.SsoResponse{}, err
	}
	headLength := int(binaryio.NewReader(plain).U32())
	if headLength < 4 || headLength > len(plain) {
		return system.SsoResponse{}, errors.New("local server: invalid request head length")
	}
	head := binaryio.NewReader(plain[4:headLength])
	sequence := int32(head.I32())
	_ = head.I32() // subAppID
	_ = head.I32() // 2052
	head.Skip(12)
	_ = head.PrefixedBytes(binaryio.U32Include) // A2
	command := head.PrefixedString(binaryio.U32Include)
	if err := head.Err(); err != nil {
		return system.SsoResponse{}, err
	}
	body := binaryio.NewReader(plain[headLength:])
	payload := body.PrefixedBytes(binaryio.U32Include)
	if err := body.Err(); err != nil {
		return system.SsoResponse{}, err
	}
	return system.SsoResponse{Command: command, Sequence: sequence, Response: payload}, nil
}

func makeRenewalResponsePacket(t *testing.T, sequence int32, command string, payload []byte) []byte {
	t.Helper()
	var plain binaryio.Writer
	if err := plain.Barrier(binaryio.U32Include, 0, func(head *binaryio.Writer) error {
		head.U32(uint32(sequence))
		head.I32(0)
		if err := head.WriteString("", binaryio.U32Include); err != nil {
			return err
		}
		if err := head.WriteString(command, binaryio.U32Include); err != nil {
			return err
		}
		if err := head.WriteBytes([]byte{9, 8}, binaryio.U32Include); err != nil {
			return err
		}
		head.I32(0)
		return head.WriteBytes(nil, binaryio.U32)
	}); err != nil {
		t.Fatal(err)
	}
	if err := plain.WriteBytes(payload, binaryio.U32Include); err != nil {
		t.Fatal(err)
	}
	encrypted, err := tea.Encrypt(plain.Bytes(), make([]byte, 16))
	if err != nil {
		t.Fatal(err)
	}
	var packet binaryio.Writer
	packet.U32(12)
	packet.U8(byte(system.EncryptWithEmptyKey))
	packet.U8(0)
	if err := packet.WriteString("123456", binaryio.U32Include); err != nil {
		t.Fatal(err)
	}
	_, _ = packet.Write(encrypted)
	return packet.Bytes()
}

func TestClosePublishesCodecClosedBeforeTransportWait(t *testing.T) {
	dialStarted := make(chan struct{})
	releaseDial := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseDial) }) }
	h := newLoginHarness(t, Options{Transport: system.TransportConfig{
		DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			close(dialStarted)
			<-releaseDial
			return nil, errors.New("local dial released")
		},
	}})
	defer release()
	if err := h.client.Transport.Start(); err != nil {
		t.Fatal(err)
	}
	<-dialStarted
	closeCtx, cancelClose := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancelClose()
	closeDone := make(chan error, 1)
	go func() { closeDone <- h.client.Close(closeCtx) }()
	deadline := time.Now().Add(3 * time.Second)
	for h.client.Transport.State() != system.TransportClosed {
		if time.Now().After(deadline) {
			t.Fatal("Close did not initiate transport shutdown")
		}
		time.Sleep(time.Millisecond)
	}

	// Transport is now blocked waiting for loopDone. Lazy registration must
	// already be forbidden even though Close has not returned yet.
	registrationErr := h.client.ensureKeyExchange()
	if !errors.Is(registrationErr, ecdh.ErrProviderCleared) {
		t.Errorf("lazy key exchange registered while Close waited: %v", registrationErr)
	}
	select {
	case err := <-closeDone:
		if err != nil {
			t.Errorf("first Close during Dial callback = %v, want initiation without waiting", err)
		}
		select {
		case <-h.client.Transport.Done():
			t.Error("first Close implied reaping while Dial was still blocked")
		default:
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close ignored its context while Dial remained blocked")
	}
	release()
	secondCtx, cancelSecond := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelSecond()
	if err := h.client.Close(secondCtx); err != nil {
		t.Fatalf("second Close did not use its own context: %v", err)
	}
}
