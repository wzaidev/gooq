package client

import (
	"context"
	"net"
	"testing"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/crypto/tea"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/protocol/system"
)

func TestPCEventTransformerParseCloseDoesNotSelfWait(t *testing.T) {
	closeDone := make(chan error, 1)
	runPCEventCallbackClose(t, func(client *PCClient) event.TransformerFunc {
		return event.TransformerFunc{Cmd: "test.pc.event.callback", Build: func(context.Context, []byte) ([]event.Event, error) {
			closeDone <- client.Close(context.Background())
			return nil, nil
		}}
	}, closeDone)
}

func TestPCEventEmitCloseDoesNotSelfWait(t *testing.T) {
	closeDone := make(chan error, 1)
	runPCEventCallbackClose(t, func(*PCClient) event.TransformerFunc {
		return event.TransformerFunc{Cmd: "test.pc.event.callback", Build: func(context.Context, []byte) ([]event.Event, error) {
			return []event.Event{event.SessionStoreUpdatedEvent{}}, nil
		}}
	}, closeDone)
}

func runPCEventCallbackClose(t *testing.T, transformer func(*PCClient) event.TransformerFunc, closeDone chan error) {
	t.Helper()
	serverConnections := make(chan net.Conn, 1)
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{
		Transport: system.TransportConfig{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			clientSide, serverSide := net.Pipe()
			select {
			case serverConnections <- serverSide:
				return clientSide, nil
			case <-ctx.Done():
				_ = clientSide.Close()
				_ = serverSide.Close()
				return nil, ctx.Err()
			}
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	client.events = event.NewRegistry(transformer(client))
	client.eventFlow = nil
	client.eventEmitter = func(event.Event) { closeDone <- client.Close(context.Background()) }
	if err := client.Transport.Start(); err != nil {
		t.Fatal(err)
	}
	var server net.Conn
	select {
	case server = <-serverConnections:
	case <-time.After(3 * time.Second):
		t.Fatal("PC event callback transport did not dial")
	}
	defer server.Close()
	client.startEvents()
	packet := makePCEventResponsePacket(t, 101, "test.pc.event.callback")
	var framed binaryio.Writer
	if err := framed.Barrier(binaryio.U32Include, 0, func(w *binaryio.Writer) error {
		_, err := w.Write(packet)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Write(framed.Bytes()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("PC Transformer.Parse/emit Close waited for its own eventDone")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Close(ctx); err != nil {
		t.Fatalf("second PC Close after event callback: %v", err)
	}
}

func makePCEventResponsePacket(t *testing.T, sequence int32, command string) []byte {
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
	if err := plain.WriteBytes(nil, binaryio.U32Include); err != nil {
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
